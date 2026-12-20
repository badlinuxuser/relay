package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"relay/internal/provider"
	"relay/internal/router"
)

// The gateway is a bridge between a program and the models Relay can reach (local ones, and those
// with a key). The program, not Relay, chooses the model: model is the id that GET /v1/models lists
// ("ollama/granite4.1:3b", "gemini/gemini-2.5-flash", or the short name of a [[models]] entry).
// Nothing else of Relay is in the way: no depth of thinking, no other model that takes the place of
// the one asked for when it fails, no tools or skills of Relay's own interface. A client that sends
// reasoning_effort gets it passed to the model. Keys of one provider are still rotated on a limit.
//
// Tools. The gateway never runs a tool itself. The client sends the tool definitions ("tools"), the
// model answers with tool calls, the gateway hands them back unchanged (finish_reason "tool_calls")
// and the client runs them and sends the results back in messages with the role "tool". Because
// nothing is executed here, a repeated request can never repeat a side effect.

type gwToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name string `json:"name"`
		// Arguments is a JSON string in the OpenAI format; some clients send an object.
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

type gwMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCalls  []gwToolCall    `json:"tool_calls"`
	ToolCallID string          `json:"tool_call_id"`
	Name       string          `json:"name"`
}

type gwTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type gwStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type gwRequest struct {
	Model               string           `json:"model"`
	Messages            []gwMessage      `json:"messages"`
	Tools               []gwTool         `json:"tools"`
	ToolChoice          json.RawMessage  `json:"tool_choice"`
	Stream              bool             `json:"stream"`
	StreamOptions       *gwStreamOptions `json:"stream_options"`
	MaxTokens           int              `json:"max_tokens"`
	MaxCompletionTokens int              `json:"max_completion_tokens"`
	Temperature         *float64         `json:"temperature"`
	ReasoningEffort     string           `json:"reasoning_effort"`
}

// contentText extracts the text of content: a string, or an array of parts [{type:text,text}].
func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var sb strings.Builder
		for _, p := range parts {
			if p.Type == "text" || p.Type == "" {
				sb.WriteString(p.Text)
			}
		}
		return sb.String()
	}
	return ""
}

// gwArguments turns the "arguments" of a tool call into the JSON string Relay keeps internally.
func gwArguments(raw json.RawMessage) string {
	t := strings.TrimSpace(string(raw))
	if t == "" || t == "null" {
		return "{}"
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if strings.TrimSpace(s) == "" {
			return "{}"
		}
		return s
	}
	return t // an object sent as an object
}

// gwConvert turns the messages of the request into Relay messages. It returns the number of
// characters of text too (the router uses it to choose a mode).
func gwConvert(in []gwMessage) ([]provider.Message, int) {
	var out []provider.Message
	var pending []string // ids of the tool calls of the last assistant message that have no result yet
	chars := 0
	for i, m := range in {
		text := contentText(m.Content)
		chars += len(text)
		switch m.Role {
		case "tool":
			id := m.ToolCallID
			if id == "" && len(pending) > 0 { // a client that does not send ids: results come in call order
				id = pending[0]
			}
			if id != "" {
				for j, p := range pending {
					if p == id {
						pending = append(pending[:j], pending[j+1:]...)
						break
					}
				}
			}
			out = append(out, provider.Message{Role: "tool", Content: text, ToolCallID: id, Name: m.Name})
		case "assistant":
			msg := provider.Message{Role: "assistant", Content: text}
			pending = pending[:0]
			for j, tc := range m.ToolCalls {
				if tc.Function.Name == "" {
					continue
				}
				id := tc.ID
				if id == "" {
					id = fmt.Sprintf("call_%d_%d", i, j)
				}
				pending = append(pending, id)
				msg.ToolCalls = append(msg.ToolCalls, provider.ToolCall{ID: id, Name: tc.Function.Name, Args: gwArguments(tc.Function.Arguments)})
			}
			out = append(out, msg)
		case "developer", "system":
			out = append(out, provider.Message{Role: "system", Content: text})
		default:
			out = append(out, provider.Message{Role: "user", Content: text})
		}
	}
	return out, chars
}

// gwToolSpecs turns the "tools" of the request into Relay tool descriptions.
// tool_choice "none" means the model must not call tools, so none are offered.
func gwToolSpecs(tools []gwTool, choice json.RawMessage) []provider.ToolSpec {
	var c string
	if json.Unmarshal(choice, &c) == nil && c == "none" {
		return nil
	}
	var out []provider.ToolSpec
	for _, t := range tools {
		if (t.Type != "" && t.Type != "function") || t.Function.Name == "" {
			continue
		}
		schema := t.Function.Parameters
		if strings.TrimSpace(string(schema)) == "null" {
			schema = nil
		}
		out = append(out, provider.ToolSpec{Name: t.Function.Name, Description: t.Function.Description, Schema: schema})
	}
	return out
}

// gwEffort passes on the reasoning level a client asks for; anything unknown is left out.
func gwEffort(v string) string {
	switch v = strings.ToLower(strings.TrimSpace(v)); v {
	case "minimal", "low", "medium", "high", "none":
		return v
	}
	return ""
}

// gwChain is the model a request asks for, and no other.
func (s *Server) gwChain(name string) ([]string, error) {
	return s.router.ResolveExact(strings.TrimPrefix(name, gatewayPrefix))
}

// gwModelProblem is the answer to a request whose model cannot be used.
func gwModelProblem(w http.ResponseWriter, err error) {
	var unknown *router.UnknownModelError
	if errors.As(err, &unknown) {
		gwError(w, http.StatusNotFound, "model_not_found",
			fmt.Sprintf("the model %q is not available through Relay: use an id from GET /v1/models (relay gateway lists them)", unknown.Model))
		return
	}
	gwError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
}

// gatewayPrefix: some clients send the name of the provider with the model ("relay/ollama/granite4.1:3b").
const gatewayPrefix = "relay/"

func gwError(w http.ResponseWriter, status int, typ, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"message": msg, "type": typ}})
}

// gwFailure maps an error of the router or of a provider to an HTTP status and an error type.
// An upstream authentication problem is never 401: that status is for the Relay token.
func gwFailure(err error) (int, string) {
	var pe *provider.Error
	if errors.As(err, &pe) {
		switch {
		case pe.RateLimited:
			return http.StatusTooManyRequests, "rate_limit_error"
		case pe.NoKey:
			return http.StatusServiceUnavailable, "provider_key_missing"
		case pe.Billing:
			return http.StatusPaymentRequired, "provider_billing_error"
		case pe.Auth:
			return http.StatusBadGateway, "provider_auth_error"
		case pe.Status == http.StatusBadRequest || pe.Status == http.StatusNotFound ||
			pe.Status == http.StatusRequestEntityTooLarge || pe.Status == http.StatusUnprocessableEntity:
			// The provider refused the request itself (a bad parameter, a prompt that is too long, a model
			// with no endpoint for tools). Asking again will not change that, so the client must not
			// see a 502 (Claude Code and others retry those ten times and show nothing of the reason):
			// it gets a 400 with the provider's own words.
			return http.StatusBadRequest, "invalid_request_error"
		}
	}
	return http.StatusBadGateway, "upstream_error"
}

// gwLog writes a failed gateway request to relayd.log: which endpoint, which model, what went wrong.
// The client sees the message too, but only the log tells what happened when the client hides it.
func gwLog(r *http.Request, model string, status int, err error) {
	log.Printf("gateway %s %s model=%q -> %d: %v", r.Method, r.URL.Path, model, status, err)
}

func (s *Server) handleGatewayModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"object": "list", "data": s.gwModelList(r), "has_more": false})
}

// gwModel is a model as OpenAI-style and Anthropic-style clients read it: id, object/type, name.
type gwModel struct {
	ID            string `json:"id"`
	Object        string `json:"object"`
	Type          string `json:"type"`
	DisplayName   string `json:"display_name"`
	OwnedBy       string `json:"owned_by"`
	ContextLength int    `json:"context_length,omitempty"`
}

// gwModelList is every model a program can use now: the models of the providers that have a key (or
// need none) and that really have the model. The model Relay uses by default is first, so a client
// that takes the first one gets it. There are no modes and no automatic choice here: only models.
// A short name from [[models]] stands for its model, which is then not listed a second time.
func (s *Server) gwModelList(r *http.Request) []gwModel {
	snap := s.cat.Get(r.Context(), false)
	if r.URL.Query().Get("complete") != "" {
		// a program that takes the list once at its start: do not hand it a list with holes
		snap = s.cat.Complete(r.Context(), 10*time.Second)
	}
	var data []gwModel
	seen := map[string]bool{}
	covered := map[string]bool{}
	add := func(id, prov, name string, ctx int) {
		if seen[id] || !s.router.ProviderReady(prov) || snap.Missing(prov, name) {
			return
		}
		seen[id] = true
		covered[prov+"/"+name] = true
		data = append(data, gwModel{ID: id, Object: "model", Type: "model", DisplayName: id, OwnedBy: prov, ContextLength: ctx})
	}
	if d, ok := s.cfg.ModelByID(s.cfg.DefaultModel); ok && s.cfg.DefaultModel != "" {
		add(d.ID, d.Provider, d.Name, d.Context)
	}
	for _, m := range s.cfg.Models {
		add(m.ID, m.Provider, m.Name, m.Context)
	}
	for _, m := range snap.Models {
		if !covered[m.Provider+"/"+m.Name] {
			add(m.ID, m.Provider, m.Name, 0)
		}
	}
	return data
}

func (s *Server) handleGatewayModel(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.PathValue("id"), gatewayPrefix)
	for _, m := range s.gwModelList(r) {
		if m.ID == id {
			writeJSON(w, 200, m)
			return
		}
	}
	gwError(w, 404, "invalid_request_error", "the model "+id+" does not exist")
}

// gwWriter writes the chunks of a streamed answer. The headers and the first event
// (the role of the assistant) are sent once, when the first thing is written: the first piece
// of text, the first tool call, or the end of an answer that has neither.
type gwWriter struct {
	w       http.ResponseWriter
	f       http.Flusher
	id      string
	created int64
	model   string
	opened  bool
}

func (g *gwWriter) flush() {
	if g.f != nil {
		g.f.Flush()
	}
}

func (g *gwWriter) open() {
	if g.opened {
		return
	}
	g.opened = true
	h := g.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // a proxy in front of Relay must not hold the events back
	g.w.WriteHeader(http.StatusOK)
	g.chunk(map[string]any{"role": "assistant", "content": ""}, nil)
}

func (g *gwWriter) raw(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	fmt.Fprintf(g.w, "data: %s\n\n", b)
	g.flush()
}

func (g *gwWriter) chunk(delta map[string]any, finish any) {
	g.raw(map[string]any{
		"id": g.id, "object": "chat.completion.chunk", "created": g.created, "model": g.model,
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
	})
}

func (g *gwWriter) usage(in, out int) {
	g.raw(map[string]any{
		"id": g.id, "object": "chat.completion.chunk", "created": g.created, "model": g.model,
		"choices": []any{},
		"usage":   map[string]any{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out},
	})
}

func (g *gwWriter) done() {
	fmt.Fprint(g.w, "data: [DONE]\n\n")
	g.flush()
}

// gwToolJSON is the tool call as it appears in an answer.
func gwToolJSON(c provider.ToolCall) map[string]any {
	return map[string]any{
		"id": c.ID, "type": "function",
		"function": map[string]any{"name": c.Name, "arguments": c.Args},
	}
}

// gwFinishReason: "length" when the model ran out of output tokens (a cut tool call is not
// valid JSON, so it must not be called a finished tool call), "tool_calls" when the model
// asks the client to run tools, otherwise "stop".
func gwFinishReason(finish string, calls int) string {
	switch {
	case finish == "length":
		return "length"
	case calls > 0:
		return "tool_calls"
	}
	return "stop"
}

func (s *Server) handleGatewayChat(w http.ResponseWriter, r *http.Request) {
	var req gwRequest
	if err := readJSON(r, &req); err != nil {
		gwError(w, 400, "invalid_request_error", "invalid JSON: "+err.Error())
		return
	}
	if len(req.Messages) == 0 {
		gwError(w, 400, "invalid_request_error", "messages is required")
		return
	}

	msgs, _ := gwConvert(req.Messages)
	tools := gwToolSpecs(req.Tools, req.ToolChoice)
	chain, err := s.gwChain(req.Model)
	if err != nil {
		gwModelProblem(w, err)
		return
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = req.MaxCompletionTokens
	}
	preq := provider.Request{Messages: msgs, Tools: tools, MaxTokens: maxTokens, Temperature: req.Temperature, Effort: gwEffort(req.ReasoningEffort)}

	gw := &gwWriter{w: w, id: "chatcmpl-relay-" + randHex(4), created: time.Now().Unix()}
	gw.f, _ = w.(http.Flusher)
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
			gw.model = ev.Text
		case provider.EvText:
			full.WriteString(ev.Text)
			if req.Stream {
				gw.open()
				gw.chunk(map[string]any{"content": ev.Text}, nil)
			}
		case provider.EvToolCall:
			if ev.Call == nil || ev.Call.Name == "" {
				break
			}
			c := *ev.Call
			if c.ID == "" {
				c.ID = "call_" + randHex(6)
			}
			if strings.TrimSpace(c.Args) == "" {
				c.Args = "{}"
			}
			idx := len(calls)
			calls = append(calls, c)
			if req.Stream {
				gw.open()
				d := gwToolJSON(c)
				d["index"] = idx
				gw.chunk(map[string]any{"tool_calls": []any{d}}, nil)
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
			return // the client went away: nobody is left to answer
		}
		status, typ := gwFailure(err)
		gwLog(r, req.Model, status, err)
		if gw.opened { // the headers are gone already: the error goes into the stream
			gw.raw(map[string]any{"error": map[string]any{"message": err.Error(), "type": typ}})
			gw.done()
			return
		}
		gwError(w, status, typ, err.Error())
		return
	}

	reason := gwFinishReason(finish, len(calls))
	if req.Stream {
		gw.open() // an answer with no text and no tool call still gets the headers and the first event
		gw.chunk(map[string]any{}, reason)
		if req.StreamOptions != nil && req.StreamOptions.IncludeUsage {
			gw.usage(in, out)
		}
		gw.done()
		return
	}

	msg := map[string]any{"role": "assistant", "content": full.String()}
	if full.Len() == 0 && len(calls) > 0 {
		msg["content"] = nil
	}
	if len(calls) > 0 {
		tcs := make([]any, 0, len(calls))
		for _, c := range calls {
			tcs = append(tcs, gwToolJSON(c))
		}
		msg["tool_calls"] = tcs
	}
	writeJSON(w, 200, map[string]any{
		"id": gw.id, "object": "chat.completion", "created": gw.created, "model": gw.model,
		"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": reason}},
		"usage":   map[string]any{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out},
	})
}
