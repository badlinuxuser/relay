package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// OpenAI работает с любым сервером, совместимым с /chat/completions.
type OpenAI struct {
	name    string
	baseURL string
	keys    *Keys
	headers map[string]string
	http    *http.Client
	// effortSubst remembers what a model accepts instead of a level it refused: key model + "\x00" + level,
	// value the level to send instead ("" = none); the key model + "\x00*" with "" means the model has no
	// such setting at all.
	effortSubst sync.Map
	// noTemperature holds the models that refused a temperature: it is not sent to them again.
	noTemperature sync.Map
}

func NewOpenAI(name, baseURL string, keys *Keys, headers map[string]string) *OpenAI {
	return &OpenAI{
		name:    name,
		baseURL: strings.TrimRight(baseURL, "/"),
		keys:    keys,
		headers: headers,
		http:    &http.Client{},
	}
}

func (c *OpenAI) Name() string { return c.name }

type oaToolCall struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Extra    json.RawMessage `json:"extra_content,omitempty"` // Gemini: thought_signature
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type oaMsg struct {
	Role       string       `json:"role"`
	Content    any          `json:"content"`
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type oaChunk struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Delta        struct {
			Content   string `json:"content"`
			Reasoning string `json:"reasoning_content"` // DeepSeek, Qwen, Ollama
			Thinking  string `json:"reasoning"`         // OpenRouter, some Ollama versions
			ToolCalls []struct {
				Index    int             `json:"index"`
				ID       string          `json:"id"`
				Extra    json.RawMessage `json:"extra_content"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Code    any    `json:"code"`
		Type    string `json:"type"`
	} `json:"error"`
}

func (c *OpenAI) buildBody(req Request) ([]byte, error) {
	msgs := make([]oaMsg, 0, len(req.Messages))
	for _, m := range req.Messages {
		om := oaMsg{Role: m.Role, ToolCallID: m.ToolCallID}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			if m.Content != "" {
				om.Content = m.Content
			}
			for _, tc := range m.ToolCalls {
				var o oaToolCall
				o.ID = tc.ID
				o.Extra = tc.Extra
				o.Type = "function"
				o.Function.Name = tc.Name
				o.Function.Arguments = tc.Args
				if o.Function.Arguments == "" {
					o.Function.Arguments = "{}"
				}
				om.ToolCalls = append(om.ToolCalls, o)
			}
		} else {
			om.Content = m.Content
		}
		msgs = append(msgs, om)
	}
	body := map[string]any{
		"model":          req.Model,
		"messages":       msgs,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		if _, refused := c.noTemperature.Load(req.Model); !refused {
			body["temperature"] = *req.Temperature
		}
	}
	if req.Effort != "" {
		body["reasoning_effort"] = req.Effort
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.Schema
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  cleanSchema(schema),
				},
			})
		}
		body["tools"] = tools
	}
	return json.Marshal(body)
}

// cleanSchema drops "$schema" from the top of a tool's parameters: Claude Code and others write it, and
// several providers behind OpenAI-style APIs (Gemini, some free models) answer 400 to the unknown key.
func cleanSchema(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	if _, ok := m["$schema"]; !ok {
		return raw
	}
	delete(m, "$schema")
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

// effortFor is the level to send to the model for the level the mode asks: what is known about the model's
// refusals is applied (a model that refused "xhigh" gets "high", one with no setting gets none).
func (c *OpenAI) effortFor(model, want string) string {
	if want == "" {
		return ""
	}
	if _, none := c.effortSubst.Load(model + "\x00*"); none {
		return ""
	}
	for i := 0; i < 4 && want != ""; i++ {
		v, ok := c.effortSubst.Load(model + "\x00" + want)
		if !ok {
			break
		}
		want = v.(string)
	}
	return want
}

// lowerEffort is the level to try after a model refused one: the extra levels step down to the ones
// every reasoning model has; refusing those means the model has no such setting.
func lowerEffort(level string) string {
	switch level {
	case "xhigh", "max":
		return "high"
	case "minimal":
		return "low"
	}
	return ""
}

// refusedEffort: the server answered 400 or 422 and names the reasoning setting as the reason.
func refusedEffort(err error) bool {
	var pe *Error
	if !errors.As(err, &pe) || pe.Started || (pe.Status != http.StatusBadRequest && pe.Status != http.StatusUnprocessableEntity) {
		return false
	}
	msg := strings.ToLower(pe.Msg)
	return strings.Contains(msg, "reasoning") || strings.Contains(msg, "effort") || strings.Contains(msg, "think")
}

// Stream asks for the depth of reasoning the request names. Not every model has that setting: one that
// refuses it is asked again without it, once, and not asked with it again. Nothing has been sent to the
// caller when the server refuses, so the second try cannot repeat anything.
func (c *OpenAI) Stream(ctx context.Context, req Request, emit func(Event) error) error {
	model := req.Model
	req.Effort = c.effortFor(model, req.Effort)
	err := c.stream(ctx, req, emit)
	for i := 0; i < 3 && req.Effort != "" && refusedEffort(err); i++ {
		next := lowerEffort(req.Effort)
		c.effortSubst.Store(model+"\x00"+req.Effort, next)
		if next == "" {
			c.effortSubst.Store(model+"\x00*", "")
		}
		req.Effort = next
		err = c.stream(ctx, req, emit)
	}
	// Some models (OpenAI's reasoning models) accept only their default temperature.
	if req.Temperature != nil && refusedTemperature(err) {
		c.noTemperature.Store(model, true)
		err = c.stream(ctx, req, emit)
	}
	// Claude Code and other programs ask for a very long answer (max_tokens 32000 or more). A model with a
	// smaller window refuses the request because prompt + answer do not fit: ask again once with a
	// smaller limit instead of failing.
	if err != nil && req.MaxTokens > retryMaxTokens && refusedMaxTokens(err) {
		req.MaxTokens = retryMaxTokens
		err = c.stream(ctx, req, emit)
	}
	return err
}

// refusedTemperature: the server answered 400 or 422 before any output and names the temperature.
func refusedTemperature(err error) bool {
	var pe *Error
	if !errors.As(err, &pe) || pe.Started || (pe.Status != http.StatusBadRequest && pe.Status != http.StatusUnprocessableEntity) {
		return false
	}
	return strings.Contains(strings.ToLower(pe.Msg), "temperature")
}

// retryMaxTokens is the answer limit of the second try after a refusal because of the size.
const retryMaxTokens = 8192

// refusedMaxTokens: the server answered 400 or 422 before any output and names the size of the answer
// or of the window as the reason.
func refusedMaxTokens(err error) bool {
	var pe *Error
	if !errors.As(err, &pe) || pe.Started || (pe.Status != http.StatusBadRequest && pe.Status != http.StatusUnprocessableEntity) {
		return false
	}
	msg := strings.ToLower(pe.Msg)
	return strings.Contains(msg, "max_tokens") || strings.Contains(msg, "max_completion_tokens") ||
		strings.Contains(msg, "maximum context") || strings.Contains(msg, "context length") ||
		strings.Contains(msg, "context window") || strings.Contains(msg, "max tokens")
}

func (c *OpenAI) stream(ctx context.Context, req Request, emit func(Event) error) error {
	body, err := c.buildBody(req)
	if err != nil {
		return err
	}
	return DoWithKeysFor(c.keys, c.name, req.Model, emit, func(key string) error {
		return c.once(ctx, key, body, emit)
	})
}

func (c *OpenAI) once(ctx context.Context, key string, body []byte, emit func(Event) error) error {
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return err
	}
	hreq.Header.Set("Content-Type", "application/json")
	if key != "" {
		hreq.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range c.headers {
		hreq.Header.Set(k, v)
	}
	resp, err := c.http.Do(hreq)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &Error{Provider: c.name, Msg: err.Error(), Retryable: true, Transient: true}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return httpError(c.name, resp)
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	calls := map[int]*ToolCall{}
	var order []int
	var usage Usage
	var sp splitter
	var finish string
	done := false
	sawAnything := false
	// Once response content/tool data has escaped to the caller, retrying another
	// credential would replay a partial answer and could duplicate side effects.
	responseStarted := false
	send := func(text, think string) error {
		if think != "" {
			responseStarted = true
			if err := emit(Event{Kind: EvThinking, Text: think}); err != nil {
				return err
			}
		}
		if text != "" {
			responseStarted = true
			return emit(Event{Kind: EvText, Text: text})
		}
		return nil
	}
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			done = true
			break
		}
		var ch oaChunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			continue
		}
		if ch.Error != nil && ch.Error.Message != "" {
			msg := ch.Error.Message
			if ch.Error.Type != "" {
				msg = ch.Error.Type + ": " + msg
			}
			if ch.Error.Code != nil {
				msg += " (code " + fmt.Sprint(ch.Error.Code) + ")"
			}
			// The real status of an error inside a stream is in its "code" (429, 402, 502, ...).
			pe := classifyError(c.name, codeStatus(ch.Error.Code), msg)
			// A mid-stream failure after emitted content is not safe to replay.
			if responseStarted {
				pe.Retryable = false
				pe.Started = true
				pe.RateLimited, pe.Billing, pe.Auth = false, false, false
			}
			return pe
		}
		if ch.Usage != nil {
			usage = Usage{In: ch.Usage.PromptTokens, Out: ch.Usage.CompletionTokens}
		}
		for _, choice := range ch.Choices {
			if choice.FinishReason != "" {
				finish = choice.FinishReason
			}
			d := choice.Delta
			sawAnything = true
			if r := d.Reasoning + d.Thinking; r != "" {
				responseStarted = true
				if err := emit(Event{Kind: EvThinking, Text: r}); err != nil {
					return err
				}
			}
			if d.Content != "" {
				text, think := sp.feed(d.Content)
				if err := send(text, think); err != nil {
					return err
				}
			}
			for _, tc := range d.ToolCalls {
				responseStarted = true
				cur, ok := calls[tc.Index]
				if !ok {
					cur = &ToolCall{}
					calls[tc.Index] = cur
					order = append(order, tc.Index)
				}
				if tc.ID != "" {
					cur.ID = tc.ID
				}
				if tc.Function.Name != "" {
					cur.Name = tc.Function.Name
				}
				if len(tc.Extra) > 0 && string(tc.Extra) != "null" {
					cur.Extra = tc.Extra
				}
				cur.Args += tc.Function.Arguments
			}
		}
	}
	if streamErr := sc.Err(); streamErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if finish == "" {
			if !responseStarted {
				return &Error{Provider: c.name, Msg: "the connection broke before the answer started: " + streamErr.Error(), Retryable: true, Transient: true}
			}
			_ = emit(Event{Kind: EvNotice, Tag: "info", Text: c.name + ": the connection broke during the answer; continuing from the last complete part"})
			if err := emit(Event{Kind: EvFinish, Text: "interrupted"}); err != nil {
				return err
			}
			finish = "interrupted"
		}
	}
	if err := send(sp.flush()); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// The stream ended without [DONE] and without a finish reason: the answer is cut off.
	if !done && finish == "" && sawAnything {
		_ = emit(Event{Kind: EvNotice, Tag: "info", Text: c.name + ": the answer may be incomplete (the connection closed early)"})
		if err := emit(Event{Kind: EvFinish, Text: "interrupted"}); err != nil {
			return err
		}
	}
	if finish == "length" {
		if err := emit(Event{Kind: EvFinish, Text: "length"}); err != nil {
			return err
		}
	}

	sort.Ints(order)
	for _, idx := range order {
		tc := calls[idx]
		if tc.ID == "" {
			tc.ID = fmt.Sprintf("call_%d", idx)
		}
		if tc.Args == "" {
			tc.Args = "{}"
		}
		if err := emit(Event{Kind: EvToolCall, Call: tc}); err != nil {
			return err
		}
	}
	if usage.In > 0 || usage.Out > 0 {
		return emit(Event{Kind: EvUsage, Usage: usage})
	}
	return nil
}
