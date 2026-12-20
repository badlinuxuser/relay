package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"relay/internal/provider"
	"relay/internal/router"
)

// The Anthropic Messages API of the gateway (POST /v1/messages) for the clients that speak it:
// Claude Code (ANTHROPIC_BASE_URL), Cline, and any program built on an Anthropic SDK. It is the same
// bridge as /v1/chat/completions: the model in the request is the model that answers, and again the
// tools are not run here: tool_use blocks go back to the client, which sends tool_result blocks.

type anBlockIn struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type anMessageIn struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type anToolIn struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anRequest struct {
	Model       string          `json:"model"`
	System      json.RawMessage `json:"system"`
	Messages    []anMessageIn   `json:"messages"`
	Tools       []anToolIn      `json:"tools"`
	ToolChoice  json.RawMessage `json:"tool_choice"`
	MaxTokens   int             `json:"max_tokens"`
	Temperature *float64        `json:"temperature"`
	Stream      bool            `json:"stream"`
}

// gwCORS answers the preflight request of a web client and allows it to read the answers of /v1.
// The token is still required; it reports whether the request is finished.
func gwCORS(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", origin)
	h.Add("Vary", "Origin")
	if r.Method != http.MethodOptions {
		return false
	}
	h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	allow := "Authorization, Content-Type, x-api-key, api-key, anthropic-version, anthropic-beta"
	if rh := r.Header.Get("Access-Control-Request-Headers"); rh != "" {
		allow = rh
	}
	h.Set("Access-Control-Allow-Headers", allow)
	h.Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
	return true
}

func anArgs(raw json.RawMessage) string {
	t := strings.TrimSpace(string(raw))
	if t == "" || t == "null" {
		return "{}"
	}
	return t
}

// anConvert turns an Anthropic request into Relay messages. The tool_result blocks of a user
// message become messages of the role tool and come before the text of that message.
func anConvert(system json.RawMessage, in []anMessageIn) ([]provider.Message, int) {
	var out []provider.Message
	chars := 0
	if t := contentText(system); t != "" {
		out = append(out, provider.Message{Role: "system", Content: t})
		chars += len(t)
	}
	for _, m := range in {
		role := "user"
		if m.Role == "assistant" {
			role = "assistant"
		}
		var plain string
		if json.Unmarshal(m.Content, &plain) == nil {
			out = append(out, provider.Message{Role: role, Content: plain})
			chars += len(plain)
			continue
		}
		var blocks []anBlockIn
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		var text strings.Builder
		var calls []provider.ToolCall
		var results []provider.Message
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if text.Len() > 0 {
					text.WriteString("\n\n")
				}
				text.WriteString(b.Text)
			case "tool_use":
				calls = append(calls, provider.ToolCall{ID: b.ID, Name: b.Name, Args: anArgs(b.Input)})
			case "tool_result":
				body := contentText(b.Content)
				if b.IsError {
					body = "Error: " + body
				}
				results = append(results, provider.Message{Role: "tool", ToolCallID: b.ToolUseID, Content: body})
			}
		}
		chars += text.Len()
		if role == "assistant" {
			if text.Len() > 0 || len(calls) > 0 {
				out = append(out, provider.Message{Role: "assistant", Content: text.String(), ToolCalls: calls})
			}
			continue
		}
		for _, r := range results {
			chars += len(r.Content)
		}
		out = append(out, results...)
		if text.Len() > 0 {
			out = append(out, provider.Message{Role: "user", Content: text.String()})
		}
	}
	return out, chars
}

// anToolSpecs: the client's own tools. The tools that Anthropic runs itself (web search, ...)
// have a type and no schema: they cannot be offered to another model and are left out.
func anToolSpecs(tools []anToolIn, choice json.RawMessage) []provider.ToolSpec {
	var c struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(choice, &c) == nil && c.Type == "none" {
		return nil
	}
	var out []provider.ToolSpec
	for _, t := range tools {
		if t.Name == "" || (t.Type != "" && t.Type != "custom") {
			continue
		}
		schema := t.InputSchema
		if strings.TrimSpace(string(schema)) == "null" {
			schema = nil
		}
		out = append(out, provider.ToolSpec{Name: t.Name, Description: t.Description, Schema: schema})
	}
	return out
}

// anModelProblem is the answer to a request whose model cannot be used. Claude Code and other
// clients must be told which model to use (relay start claude does it); Relay does not guess a model
// from a Claude name, because the model that answers is the one the program asked for.
func anModelProblem(w http.ResponseWriter, err error) {
	var unknown *router.UnknownModelError
	if errors.As(err, &unknown) {
		anError(w, http.StatusNotFound, "not_found_error",
			fmt.Sprintf("the model %q is not available through Relay: use an id from GET /v1/models (relay gateway lists them)", unknown.Model))
		return
	}
	anError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
}

func anError(w http.ResponseWriter, status int, typ, msg string) {
	writeJSON(w, status, map[string]any{"type": "error", "error": map[string]any{"type": typ, "message": msg}})
}

func anErrorType(status int) string {
	switch status {
	case http.StatusTooManyRequests:
		return "rate_limit_error"
	case http.StatusBadRequest:
		return "invalid_request_error"
	}
	return "api_error"
}

func anStopReason(finish string, calls int) string {
	switch {
	case finish == "length":
		return "max_tokens"
	case calls > 0:
		return "tool_use"
	}
	return "end_turn"
}

// anJSONInput: the input of a tool_use block must be an object.
func anJSONInput(args string) json.RawMessage {
	var v map[string]any
	if json.Unmarshal([]byte(args), &v) != nil || v == nil {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(args)
}

// anWriter writes the events of a streamed message. The headers and message_start go out with
// the first thing that is written.
type anWriter struct {
	w        http.ResponseWriter
	f        http.Flusher
	id       string
	model    string
	opened   bool
	index    int
	textOpen bool
}

func (a *anWriter) event(name string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	fmt.Fprintf(a.w, "event: %s\ndata: %s\n\n", name, b)
	if a.f != nil {
		a.f.Flush()
	}
}

func (a *anWriter) open() {
	if a.opened {
		return
	}
	a.opened = true
	h := a.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	a.w.WriteHeader(http.StatusOK)
	a.event("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": a.id, "type": "message", "role": "assistant", "model": a.model, "content": []any{},
		"stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0},
	}})
}

func (a *anWriter) closeText() {
	if !a.textOpen {
		return
	}
	a.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": a.index})
	a.index++
	a.textOpen = false
}

func (a *anWriter) text(s string) {
	a.open()
	if !a.textOpen {
		a.event("content_block_start", map[string]any{"type": "content_block_start", "index": a.index,
			"content_block": map[string]any{"type": "text", "text": ""}})
		a.textOpen = true
	}
	a.event("content_block_delta", map[string]any{"type": "content_block_delta", "index": a.index,
		"delta": map[string]any{"type": "text_delta", "text": s}})
}

func (a *anWriter) tool(c provider.ToolCall) {
	a.open()
	a.closeText()
	a.event("content_block_start", map[string]any{"type": "content_block_start", "index": a.index,
		"content_block": map[string]any{"type": "tool_use", "id": c.ID, "name": c.Name, "input": map[string]any{}}})
	a.event("content_block_delta", map[string]any{"type": "content_block_delta", "index": a.index,
		"delta": map[string]any{"type": "input_json_delta", "partial_json": string(anJSONInput(c.Args))}})
	a.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": a.index})
	a.index++
}

func (a *anWriter) finish(reason string, in, out int) {
	a.open()
	a.closeText()
	a.event("message_delta", map[string]any{"type": "message_delta",
		"delta": map[string]any{"stop_reason": reason, "stop_sequence": nil},
		"usage": map[string]any{"input_tokens": in, "output_tokens": out}})
	a.event("message_stop", map[string]any{"type": "message_stop"})
}

func (s *Server) handleAnthropicMessages(w http.ResponseWriter, r *http.Request) {
	var req anRequest
	if err := readJSON(r, &req); err != nil {
		anError(w, 400, "invalid_request_error", "invalid JSON: "+err.Error())
		return
	}
	if len(req.Messages) == 0 {
		anError(w, 400, "invalid_request_error", "messages is required")
		return
	}
	msgs, _ := anConvert(req.System, req.Messages)
	tools := anToolSpecs(req.Tools, req.ToolChoice)
	chain, err := s.gwChain(req.Model)
	if err != nil {
		anModelProblem(w, err)
		return
	}
	preq := provider.Request{Messages: msgs, Tools: tools, MaxTokens: req.MaxTokens, Temperature: req.Temperature}

	aw := &anWriter{w: w, id: "msg_relay_" + randHex(8)}
	aw.f, _ = w.(http.Flusher)
	var (
		full   strings.Builder
		calls  []provider.ToolCall
		finish string
		in     int
		out    int
	)
	_, err = s.router.Stream(r.Context(), chain, preq, func(ev provider.Event) error {
		switch ev.Kind {
		case provider.EvModel:
			aw.model = ev.Text
		case provider.EvText:
			full.WriteString(ev.Text)
			if req.Stream {
				aw.text(ev.Text)
			}
		case provider.EvToolCall:
			if ev.Call == nil || ev.Call.Name == "" {
				break
			}
			c := *ev.Call
			if c.ID == "" {
				c.ID = "toolu_relay_" + randHex(6)
			}
			calls = append(calls, c)
			if req.Stream {
				aw.tool(c)
			}
		case provider.EvFinish:
			finish = ev.Text
		case provider.EvUsage:
			in, out = ev.Usage.In, ev.Usage.Out
		}
		return r.Context().Err()
	})
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		status, _ := gwFailure(err)
		gwLog(r, req.Model, status, err)
		if aw.opened {
			aw.event("error", map[string]any{"type": "error", "error": map[string]any{"type": anErrorType(status), "message": err.Error()}})
			return
		}
		anError(w, status, anErrorType(status), err.Error())
		return
	}

	reason := anStopReason(finish, len(calls))
	if req.Stream {
		aw.finish(reason, in, out)
		return
	}
	content := []any{}
	if full.Len() > 0 {
		content = append(content, map[string]any{"type": "text", "text": full.String()})
	}
	for _, c := range calls {
		content = append(content, map[string]any{"type": "tool_use", "id": c.ID, "name": c.Name, "input": anJSONInput(c.Args)})
	}
	writeJSON(w, 200, map[string]any{
		"id": aw.id, "type": "message", "role": "assistant", "model": aw.model, "content": content,
		"stop_reason": reason, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": in, "output_tokens": out},
	})
}

// handleAnthropicCount answers /v1/messages/count_tokens with an estimate (the length divided by 4).
func (s *Server) handleAnthropicCount(w http.ResponseWriter, r *http.Request) {
	var req anRequest
	if err := readJSON(r, &req); err != nil {
		anError(w, 400, "invalid_request_error", "invalid JSON: "+err.Error())
		return
	}
	_, chars := anConvert(req.System, req.Messages)
	for _, t := range req.Tools {
		chars += len(t.Name) + len(t.Description) + len(t.InputSchema)
	}
	writeJSON(w, 200, map[string]any{"input_tokens": chars/4 + 1})
}
