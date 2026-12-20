package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"relay/internal/provider"
	"relay/internal/router"
)

type responsesRequest struct {
	Model        string          `json:"model"`
	Input        json.RawMessage `json:"input"`
	Instructions string          `json:"instructions"`
	Tools        []struct {
		Type        string          `json:"type"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"tools"`
	Stream          bool     `json:"stream"`
	MaxOutputTokens int      `json:"max_output_tokens"`
	Temperature     *float64 `json:"temperature"`
	Reasoning       struct {
		Effort string `json:"effort"`
	} `json:"reasoning"`
}

type responseInputItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	Name      string          `json:"name"`
	CallID    string          `json:"call_id"`
	Arguments string          `json:"arguments"`
	Output    json.RawMessage `json:"output"`
}

func responsesText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Type == "input_text" || p.Type == "text" || p.Type == "output_text" {
				b.WriteString(p.Text)
			}
		}
		return b.String()
	}
	return ""
}

func responsesMessages(req responsesRequest) ([]provider.Message, []provider.ToolSpec, error) {
	var messages []provider.Message
	if strings.TrimSpace(req.Instructions) != "" {
		messages = append(messages, provider.Message{Role: "system", Content: req.Instructions})
	}
	var inputText string
	if json.Unmarshal(req.Input, &inputText) == nil {
		messages = append(messages, provider.Message{Role: "user", Content: inputText})
	} else {
		var items []responseInputItem
		if err := json.Unmarshal(req.Input, &items); err != nil {
			return nil, nil, fmt.Errorf("input must be a string or an array of Responses input items: %w", err)
		}
		for _, item := range items {
			switch item.Type {
			case "message", "":
				role := item.Role
				if role == "" {
					role = "user"
				}
				switch role {
				case "system", "developer":
					role = "system"
				case "assistant", "user":
				default:
					return nil, nil, fmt.Errorf("unsupported input role %q", role)
				}
				messages = append(messages, provider.Message{Role: role, Content: responsesText(item.Content)})
			case "function_call":
				if item.Name == "" || item.CallID == "" {
					return nil, nil, fmt.Errorf("function_call requires name and call_id")
				}
				args := item.Arguments
				if strings.TrimSpace(args) == "" {
					args = "{}"
				}
				messages = append(messages, provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: item.CallID, Name: item.Name, Args: args}}})
			case "function_call_output":
				messages = append(messages, provider.Message{Role: "tool", ToolCallID: item.CallID, Content: responsesText(item.Output)})
			case "reasoning", "web_search_call", "image_generation_call", "compaction", "compaction_summary",
				"ghost_snapshot", "custom_tool_call", "custom_tool_call_output", "local_shell_call", "local_shell_call_output", "other":
				// What Codex keeps in its history besides the conversation itself: the model's earlier reasoning
				// (opaque to any other model), the calls of the tools that Anthropic and OpenAI run themselves, and
				// notes of its own. None of it means anything to the model that answers here, and Relay never
				// offered the tools they belong to, so they are left out instead of failing the whole request.
			default:
				return nil, nil, fmt.Errorf("unsupported Responses input item type %q", item.Type)
			}
		}
	}
	var tools []provider.ToolSpec
	for _, t := range req.Tools {
		if t.Type != "function" {
			continue
		}
		if t.Name == "" {
			return nil, nil, fmt.Errorf("function tool requires a name")
		}
		schema := t.Parameters
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		tools = append(tools, provider.ToolSpec{Name: t.Name, Description: t.Description, Schema: schema})
	}
	return messages, tools, nil
}

// mergeSystem puts every system message in one, first. Codex sends its instructions, and then more
// "developer" messages between the turns; many chat templates (Qwen, Llama, Gemma on Ollama and llama.cpp) refuse
// a system message that is not the first one, and that failed the request before any model saw it.
func mergeSystem(in []provider.Message) []provider.Message {
	var sys []string
	rest := make([]provider.Message, 0, len(in))
	for _, m := range in {
		if m.Role == "system" {
			if strings.TrimSpace(m.Content) != "" {
				sys = append(sys, m.Content)
			}
			continue
		}
		rest = append(rest, m)
	}
	if len(sys) == 0 {
		return rest
	}
	return append([]provider.Message{{Role: "system", Content: strings.Join(sys, "\n\n")}}, rest...)
}

// respWriter builds a Responses API answer out of what the model produces and, when the client asked for a
// stream, sends the events as they happen (text and reasoning while the model is still writing). Without
// stream it only builds the answer. The first thing the client gets is held back until something is
// there to say (so an error can still be an HTTP status), but not for long: after a few seconds with
// nothing from the model the stream is opened anyway, so the client sees that the request arrived.
type respWriter struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	f       http.Flusher
	stream  bool
	id      string
	model   string
	created int64
	opened  bool
	closed  bool
	output  []any
	next    int
	reason  *respItem
	message *respItem
}

type respItem struct {
	id    string
	index int
	text  strings.Builder
}

func newRespWriter(w http.ResponseWriter, stream bool, model string) *respWriter {
	rw := &respWriter{w: w, stream: stream, id: "resp_" + randHex(12), model: model, created: time.Now().Unix()}
	rw.f, _ = w.(http.Flusher)
	return rw
}

func (rw *respWriter) send(kind string, data map[string]any) {
	if !rw.stream {
		return
	}
	data["type"] = kind
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	fmt.Fprintf(rw.w, "event: %s\ndata: %s\n\n", kind, b)
	if rw.f != nil {
		rw.f.Flush()
	}
}

func (rw *respWriter) shell(status string) map[string]any {
	return map[string]any{"id": rw.id, "object": "response", "created_at": rw.created, "status": status, "model": rw.model, "output": []any{}}
}

func (rw *respWriter) openLocked() {
	if rw.opened || rw.closed {
		return
	}
	rw.opened = true
	if !rw.stream {
		return
	}
	h := rw.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	rw.w.WriteHeader(http.StatusOK)
	rw.send("response.created", map[string]any{"response": rw.shell("in_progress")})
	rw.send("response.in_progress", map[string]any{"response": rw.shell("in_progress")})
}

// Open starts the stream now (called by the timer).
func (rw *respWriter) Open() {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	rw.openLocked()
}

func (rw *respWriter) setModel(m string) {
	rw.mu.Lock()
	rw.model = m
	rw.mu.Unlock()
}

func (rw *respWriter) startReasoning() {
	it := &respItem{id: "rs_" + randHex(8), index: rw.next}
	rw.next++
	rw.reason = it
	rw.send("response.output_item.added", map[string]any{"output_index": it.index,
		"item": map[string]any{"id": it.id, "type": "reasoning", "summary": []any{}}})
	rw.send("response.reasoning_summary_part.added", map[string]any{"item_id": it.id, "output_index": it.index, "summary_index": 0,
		"part": map[string]any{"type": "summary_text", "text": ""}})
}

func (rw *respWriter) closeReasoning() {
	it := rw.reason
	if it == nil {
		return
	}
	rw.reason = nil
	text := it.text.String()
	part := map[string]any{"type": "summary_text", "text": text}
	rw.send("response.reasoning_summary_text.done", map[string]any{"item_id": it.id, "output_index": it.index, "summary_index": 0, "text": text})
	rw.send("response.reasoning_summary_part.done", map[string]any{"item_id": it.id, "output_index": it.index, "summary_index": 0, "part": part})
	item := map[string]any{"id": it.id, "type": "reasoning", "summary": []any{part}}
	rw.send("response.output_item.done", map[string]any{"output_index": it.index, "item": item})
	rw.output = append(rw.output, item)
}

func (rw *respWriter) startMessage() {
	it := &respItem{id: "msg_" + randHex(8), index: rw.next}
	rw.next++
	rw.message = it
	rw.send("response.output_item.added", map[string]any{"output_index": it.index,
		"item": map[string]any{"id": it.id, "type": "message", "status": "in_progress", "role": "assistant", "content": []any{}}})
	rw.send("response.content_part.added", map[string]any{"item_id": it.id, "output_index": it.index, "content_index": 0,
		"part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}}})
}

func (rw *respWriter) closeMessage() {
	it := rw.message
	if it == nil {
		return
	}
	rw.message = nil
	text := it.text.String()
	part := map[string]any{"type": "output_text", "text": text, "annotations": []any{}}
	rw.send("response.output_text.done", map[string]any{"item_id": it.id, "output_index": it.index, "content_index": 0, "text": text})
	rw.send("response.content_part.done", map[string]any{"item_id": it.id, "output_index": it.index, "content_index": 0, "part": part})
	item := map[string]any{"id": it.id, "type": "message", "status": "completed", "role": "assistant", "content": []any{part}}
	rw.send("response.output_item.done", map[string]any{"output_index": it.index, "item": item})
	rw.output = append(rw.output, item)
}

// Thinking adds a piece of the model's reasoning (shown by Codex as the reasoning summary).
func (rw *respWriter) Thinking(s string) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	rw.openLocked()
	if rw.reason == nil {
		rw.closeMessage()
		rw.startReasoning()
	}
	rw.reason.text.WriteString(s)
	rw.send("response.reasoning_summary_text.delta", map[string]any{"item_id": rw.reason.id, "output_index": rw.reason.index, "summary_index": 0, "delta": s})
}

// Text adds a piece of the answer.
func (rw *respWriter) Text(s string) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	rw.openLocked()
	if rw.message == nil {
		rw.closeReasoning()
		rw.startMessage()
	}
	rw.message.text.WriteString(s)
	rw.send("response.output_text.delta", map[string]any{"item_id": rw.message.id, "output_index": rw.message.index, "content_index": 0, "delta": s})
}

// Tool adds a call of one of the client's functions.
func (rw *respWriter) Tool(c provider.ToolCall) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	rw.openLocked()
	rw.closeReasoning()
	rw.closeMessage()
	idx := rw.next
	rw.next++
	args := c.Args
	if strings.TrimSpace(args) == "" {
		args = "{}"
	}
	itemID := "fc_" + c.ID
	item := map[string]any{"id": itemID, "type": "function_call", "status": "in_progress", "call_id": c.ID, "name": c.Name, "arguments": ""}
	rw.send("response.output_item.added", map[string]any{"output_index": idx, "item": item})
	rw.send("response.function_call_arguments.delta", map[string]any{"item_id": itemID, "output_index": idx, "delta": args})
	rw.send("response.function_call_arguments.done", map[string]any{"item_id": itemID, "output_index": idx, "arguments": args})
	done := map[string]any{"id": itemID, "type": "function_call", "status": "completed", "call_id": c.ID, "name": c.Name, "arguments": args}
	rw.send("response.output_item.done", map[string]any{"output_index": idx, "item": done})
	rw.output = append(rw.output, done)
}

// shut ends the writer: the timer can no longer open the stream. It says whether the stream was open.
func (rw *respWriter) shut() bool {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	rw.closed = true
	return rw.opened && rw.stream
}

// Fail ends an open stream with the event that Codex reads as a failed request.
func (rw *respWriter) Fail(typ, msg string) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	code := "server_error"
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "context length") || strings.Contains(low, "too long") || strings.Contains(low, "maximum context"):
		code = "context_length_exceeded"
	case typ == "rate_limit_error":
		code = "rate_limit_exceeded"
	case typ == "provider_billing_error":
		code = "insufficient_quota"
	case typ == "invalid_request_error":
		code = "invalid_request_error"
	}
	resp := rw.shell("failed")
	resp["error"] = map[string]any{"code": code, "message": msg}
	rw.send("response.failed", map[string]any{"response": resp})
}

// Complete closes what is open and sends the end of the answer (or, without stream, returns it).
func (rw *respWriter) Complete(incomplete bool, in, out int, text string) map[string]any {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	rw.openLocked()
	rw.closeReasoning()
	rw.closeMessage()
	if len(rw.output) == 0 { // an answer with no text and no call still has one (empty) message
		rw.startMessage()
		rw.closeMessage()
	}
	status := "completed"
	var details any
	if incomplete {
		status = "incomplete"
		details = map[string]any{"reason": "max_output_tokens"}
	}
	resp := rw.shell(status)
	resp["output"] = rw.output
	resp["output_text"] = text
	resp["usage"] = map[string]any{
		"input_tokens": in, "input_tokens_details": map[string]any{"cached_tokens": 0},
		"output_tokens": out, "output_tokens_details": map[string]any{"reasoning_tokens": 0},
		"total_tokens": in + out,
	}
	resp["incomplete_details"] = details
	resp["error"] = nil
	kind := "response.completed"
	if incomplete {
		kind = "response.incomplete"
	}
	rw.send(kind, map[string]any{"response": resp})
	rw.closed = true
	return resp
}

func (s *Server) handleGatewayResponses(w http.ResponseWriter, r *http.Request) {
	var req responsesRequest
	if err := readJSON(r, &req); err != nil {
		gwError(w, 400, "invalid_request_error", "invalid JSON: "+err.Error())
		return
	}
	if req.Model == "" {
		gwError(w, 400, "invalid_request_error", "model is required")
		return
	}
	msgs, tools, err := responsesMessages(req)
	if err != nil {
		gwError(w, 400, "invalid_request_error", err.Error())
		return
	}
	if len(msgs) == 0 {
		gwError(w, 400, "invalid_request_error", "input is required")
		return
	}
	msgs = mergeSystem(msgs)
	chain, err := s.gwChain(req.Model)
	if err != nil {
		var unknown *router.UnknownModelError
		if errors.As(err, &unknown) {
			gwError(w, http.StatusNotFound, "model_not_found", fmt.Sprintf(
				"the model %q is not available through Relay. Codex's own /model list is OpenAI's: leave it alone and choose the model in Relay's picker (restart with: relay start codex). The ids that work are listed by: relay models",
				unknown.Model))
			return
		}
		gwModelProblem(w, err)
		return
	}
	preq := provider.Request{Messages: msgs, Tools: tools, MaxTokens: req.MaxOutputTokens, Temperature: req.Temperature, Effort: gwEffort(req.Reasoning.Effort)}

	rw := newRespWriter(w, req.Stream, req.Model)
	var timer *time.Timer
	if req.Stream {
		timer = time.AfterFunc(8*time.Second, rw.Open)
	}
	var (
		text    strings.Builder
		in, out int
		finish  string
	)
	_, err = s.router.Stream(r.Context(), chain, preq, func(ev provider.Event) error {
		switch ev.Kind {
		case provider.EvModel:
			rw.setModel(ev.Text)
		case provider.EvThinking:
			rw.Thinking(ev.Text)
		case provider.EvText:
			text.WriteString(ev.Text)
			rw.Text(ev.Text)
		case provider.EvToolCall:
			if ev.Call != nil && ev.Call.Name != "" {
				c := *ev.Call
				if c.ID == "" {
					c.ID = "call_" + randHex(6)
				}
				rw.Tool(c)
			}
		case provider.EvUsage:
			in, out = ev.Usage.In, ev.Usage.Out
		case provider.EvFinish:
			finish = ev.Text
		}
		return r.Context().Err()
	})
	if timer != nil {
		timer.Stop()
	}
	if err != nil {
		wasOpen := rw.shut()
		if r.Context().Err() != nil {
			return
		}
		status, typ := gwFailure(err)
		gwLog(r, req.Model, status, err)
		if wasOpen {
			rw.Fail(typ, err.Error())
			return
		}
		gwError(w, status, typ, err.Error())
		return
	}
	resp := rw.Complete(finish == "length", in, out, text.String())
	if !req.Stream {
		writeJSON(w, http.StatusOK, resp)
	}
}

