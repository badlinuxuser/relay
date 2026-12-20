package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"relay/internal/config"
	"relay/internal/provider"
)

// ---- conversion of requests --------------------------------------------------

func TestGatewayConvertKeepsToolCallsAndResults(t *testing.T) {
	var in []gwMessage
	err := json.Unmarshal([]byte(`[
		{"role":"developer","content":"be brief"},
		{"role":"user","content":[{"type":"text","text":"read "},{"type":"text","text":"a.txt"}]},
		{"role":"assistant","content":null,"tool_calls":[
			{"id":"call_a","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"a.txt\"}"}},
			{"id":"","type":"function","function":{"name":"list_dir","arguments":{"dir":"."}}}]},
		{"role":"tool","tool_call_id":"call_a","content":"hello"},
		{"role":"tool","content":"a.txt b.txt"}
	]`), &in)
	if err != nil {
		t.Fatal(err)
	}
	msgs, chars := gwConvert(in)
	if len(msgs) != 5 {
		t.Fatalf("messages: %d", len(msgs))
	}
	if msgs[0].Role != "system" || msgs[1].Role != "user" || msgs[1].Content != "read a.txt" {
		t.Errorf("system/user: %+v %+v", msgs[0], msgs[1])
	}
	asst := msgs[2]
	if asst.Role != "assistant" || len(asst.ToolCalls) != 2 {
		t.Fatalf("assistant: %+v", asst)
	}
	if asst.ToolCalls[0].ID != "call_a" || asst.ToolCalls[0].Args != `{"path":"a.txt"}` {
		t.Errorf("first call: %+v", asst.ToolCalls[0])
	}
	second := asst.ToolCalls[1]
	if second.ID == "" || second.Args != `{"dir":"."}` {
		t.Errorf("a call without an id gets one, an object stays an object: %+v", second)
	}
	if msgs[3].Role != "tool" || msgs[3].ToolCallID != "call_a" || msgs[3].Content != "hello" {
		t.Errorf("first result: %+v", msgs[3])
	}
	if msgs[4].Role != "tool" || msgs[4].ToolCallID != second.ID {
		t.Errorf("a result without an id belongs to the next call that has no result: %+v", msgs[4])
	}
	if chars != len("be brief")+len("read a.txt")+len("hello")+len("a.txt b.txt") {
		t.Errorf("chars: %d", chars)
	}
}

func TestGatewayToolSpecs(t *testing.T) {
	var tools []gwTool
	if err := json.Unmarshal([]byte(`[
		{"type":"function","function":{"name":"read_file","description":"read","parameters":{"type":"object"}}},
		{"type":"function","function":{"name":"noargs","parameters":null}},
		{"type":"web_search"},
		{"type":"function","function":{"description":"no name"}}
	]`), &tools); err != nil {
		t.Fatal(err)
	}
	specs := gwToolSpecs(tools, nil)
	if len(specs) != 2 || specs[0].Name != "read_file" || specs[1].Name != "noargs" {
		t.Fatalf("specs: %+v", specs)
	}
	if len(specs[1].Schema) != 0 {
		t.Errorf("a null schema becomes an empty one: %q", specs[1].Schema)
	}
	if got := gwToolSpecs(tools, json.RawMessage(`"none"`)); len(got) != 0 {
		t.Errorf(`tool_choice "none" offers no tools: %+v`, got)
	}
	if got := gwToolSpecs(tools, json.RawMessage(`"auto"`)); len(got) != 2 {
		t.Errorf(`tool_choice "auto" keeps them: %+v`, got)
	}
}

func TestGatewayFinishReason(t *testing.T) {
	cases := []struct {
		finish string
		calls  int
		want   string
	}{{"", 0, "stop"}, {"", 2, "tool_calls"}, {"length", 0, "length"}, {"length", 1, "length"}}
	for _, c := range cases {
		if got := gwFinishReason(c.finish, c.calls); got != c.want {
			t.Errorf("finish %q calls %d: got %q, want %q", c.finish, c.calls, got, c.want)
		}
	}
}

func TestGatewayFailureStatuses(t *testing.T) {
	cases := []struct {
		err    error
		status int
	}{
		{&provider.Error{RateLimited: true}, 429},
		{&provider.Error{NoKey: true}, 503},
		{&provider.Error{Billing: true}, 402},
		{&provider.Error{Auth: true}, 502}, // never 401: that is the status for the Relay token
		{&provider.Error{Msg: "boom"}, 502},
	}
	for _, c := range cases {
		if got, _ := gwFailure(c.err); got != c.status {
			t.Errorf("%+v: %d, want %d", c.err, got, c.status)
		}
	}
}

// ---- the stream writer -------------------------------------------------------

func TestGatewayWriterSendsHeadersAndFirstEventOnce(t *testing.T) {
	rec := httptest.NewRecorder()
	g := &gwWriter{w: rec, id: "chatcmpl-x", created: 1, model: "m"}
	g.f, _ = interface{}(rec).(http.Flusher)
	g.open()
	g.open() // the second call changes nothing
	g.chunk(map[string]any{"content": "hi"}, nil)
	g.chunk(map[string]any{}, "stop")
	g.done()

	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content type %q", ct)
	}
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Error("Cache-Control must be no-cache")
	}
	data := sseEvents(rec.Body.String())
	if len(data) != 4 || data[3] != "[DONE]" {
		t.Fatalf("events: %q", data)
	}
	if !strings.Contains(data[0], `"role":"assistant"`) {
		t.Errorf("the first event carries the role: %s", data[0])
	}
	if strings.Count(rec.Body.String(), `"role":"assistant"`) != 1 {
		t.Error("the role is sent once")
	}
}

func sseEvents(body string) []string {
	var out []string
	for _, block := range strings.Split(body, "\n\n") {
		block = strings.TrimSpace(block)
		if strings.HasPrefix(block, "data: ") {
			out = append(out, strings.TrimPrefix(block, "data: "))
		}
	}
	return out
}

// ---- the whole gateway against a fake provider --------------------------------

type gwHarness struct {
	mu      sync.Mutex
	bodies  []string // requests that reached the fake provider
	handler http.Handler
	post    func(path, body, token string) *httptest.ResponseRecorder
}

func (h *gwHarness) upstream() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.bodies...)
}

func newGatewayHarness(t *testing.T, reply func(w http.ResponseWriter)) *gwHarness {
	t.Helper()
	h := &gwHarness{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.bodies = append(h.bodies, string(b))
		h.mu.Unlock()
		reply(w)
	}))
	t.Cleanup(up.Close)
	cfg := &config.Config{
		Listen: "127.0.0.1:0", DefaultMode: "small",
		Providers:    []config.Provider{{Name: "ollama", Kind: "openai", BaseURL: up.URL + "/v1", Discover: "none"}},
		Models:       []config.Model{{ID: "fake", Provider: "ollama", Name: "fake", Tools: true}},
		DefaultModel: "fake",
		Modes:        map[string]config.Mode{"small": {}},
	}
	s := New(cfg, t.TempDir(), "tok")
	handler := s.Handler()
	h.handler = handler
	h.post = func(path, body, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Host = "127.0.0.1:8787"
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	return h
}

const gwToolsBody = `"tools":[
	{"type":"function","function":{"name":"read_file","description":"read a file","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}},
	{"type":"function","function":{"name":"list_dir","description":"list a folder","parameters":{"type":"object","properties":{}}}}]`

// The model answers with two tool calls and no text, the arguments of the first arriving in two pieces.
func replyWithToolCalls(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","function":{"name":"read_file","arguments":"{\"path\":"}}]}}]}`+"\n\n")
	io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"a.txt\"}"}},{"index":1,"id":"call_b","function":{"name":"list_dir","arguments":"{}"}}]}}]}`+"\n\n")
	io.WriteString(w, `data: {"choices":[{"finish_reason":"tool_calls","delta":{}}],"usage":{"prompt_tokens":5,"completion_tokens":7}}`+"\n\n")
	io.WriteString(w, "data: [DONE]\n\n")
}

func TestGatewayStreamsToolCallsWithoutText(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	rec := h.post("/v1/chat/completions", `{"model":"ollama/fake","stream":true,"stream_options":{"include_usage":true},
		"messages":[{"role":"user","content":"read a.txt and list the folder"}],`+gwToolsBody+`}`, "tok")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("content type %q", ct)
	}
	events := sseEvents(rec.Body.String())
	if len(events) < 4 || events[len(events)-1] != "[DONE]" {
		t.Fatalf("events: %q", events)
	}

	type chunk struct {
		Choices []struct {
			Delta struct {
				Role      string `json:"role"`
				Content   string `json:"content"`
				ToolCalls []struct {
					Index    int    `json:"index"`
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
			FinishReason *string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			Total int `json:"total_tokens"`
		} `json:"usage"`
	}
	var names, ids []string
	var args []string
	var finish string
	var total int
	for i, e := range events[:len(events)-1] {
		var c chunk
		if err := json.Unmarshal([]byte(e), &c); err != nil {
			t.Fatalf("event %d is not JSON: %v: %s", i, err, e)
		}
		if c.Usage != nil {
			total = c.Usage.Total
		}
		for _, ch := range c.Choices {
			if i == 0 && ch.Delta.Role != "assistant" {
				t.Errorf("the first event must carry the role: %s", e)
			}
			if ch.Delta.Content != "" {
				t.Errorf("an answer made only of tool calls has no text: %s", e)
			}
			for _, tc := range ch.Delta.ToolCalls {
				if tc.Index != len(names) || tc.Type != "function" {
					t.Errorf("tool call chunk: %+v", tc)
				}
				names = append(names, tc.Function.Name)
				ids = append(ids, tc.ID)
				args = append(args, tc.Function.Arguments)
			}
			if ch.FinishReason != nil {
				finish = *ch.FinishReason
			}
		}
	}
	if strings.Join(names, ",") != "read_file,list_dir" || strings.Join(ids, ",") != "call_a,call_b" {
		t.Errorf("calls: %v %v", names, ids)
	}
	if len(args) == 2 && (args[0] != `{"path":"a.txt"}` || args[1] != `{}`) {
		t.Errorf("arguments: %q", args)
	}
	if finish != "tool_calls" {
		t.Errorf("finish_reason %q", finish)
	}
	if total != 12 {
		t.Errorf("usage total %d, want 12", total)
	}
	up := h.upstream()
	if len(up) != 1 || !strings.Contains(up[0], `"read_file"`) || !strings.Contains(up[0], `"tools"`) {
		t.Errorf("the tool definitions must reach the model once: %v", up)
	}
}

func TestGatewayAnswersWithToolCallsWithoutStreaming(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	rec := h.post("/v1/chat/completions", `{"model":"ollama/fake","messages":[{"role":"user","content":"go"}],`+gwToolsBody+`}`, "tok")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var resp struct {
		Choices []struct {
			Message struct {
				Content   *string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Choices) != 1 {
		t.Fatalf("response: %v %s", err, rec.Body)
	}
	c := resp.Choices[0]
	if c.FinishReason != "tool_calls" || c.Message.Content != nil || len(c.Message.ToolCalls) != 2 {
		t.Fatalf("choice: %+v", c)
	}
	if c.Message.ToolCalls[0].Function.Arguments != `{"path":"a.txt"}` || c.Message.ToolCalls[1].ID != "call_b" {
		t.Errorf("calls: %+v", c.Message.ToolCalls)
	}
}

// The client ran the tool and sends the result back: the model gets the whole exchange and answers.
func TestGatewayPassesToolResultsToTheModel(t *testing.T) {
	h := newGatewayHarness(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"The file says hello"}}]}`+"\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	})
	rec := h.post("/v1/chat/completions", `{"model":"ollama/fake","messages":[
		{"role":"user","content":"read a.txt"},
		{"role":"assistant","content":null,"tool_calls":[{"id":"call_a","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"a.txt\"}"}}]},
		{"role":"tool","tool_call_id":"call_a","content":"hello"}],`+gwToolsBody+`}`, "tok")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "The file says hello") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	up := h.upstream()
	if len(up) != 1 {
		t.Fatalf("upstream requests: %d", len(up))
	}
	for _, want := range []string{`"role":"tool"`, `"tool_call_id":"call_a"`, `"tool_calls"`, `hello`} {
		if !strings.Contains(up[0], want) {
			t.Errorf("the request to the model lacks %s: %s", want, up[0])
		}
	}
}

func TestGatewayRequiresTheToken(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	body := `{"model":"ollama/fake","messages":[{"role":"user","content":"hi"}]}`
	for _, tok := range []string{"", "wrong"} {
		if rec := h.post("/v1/chat/completions", body, tok); rec.Code != 401 {
			t.Errorf("token %q: status %d, want 401", tok, rec.Code)
		}
	}
	if n := len(h.upstream()); n != 0 {
		t.Errorf("a request without the token must not reach the provider (%d did)", n)
	}
}

func TestGatewayReportsProviderErrorsInTheOpenAIFormat(t *testing.T) {
	h := newGatewayHarness(t, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":{"message":"slow down"}}`)
	})
	rec := h.post("/v1/chat/completions", `{"model":"ollama/fake","stream":true,"messages":[{"role":"user","content":"hi"}]}`, "tok")
	if rec.Code != 429 {
		t.Fatalf("status %d, want 429: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("an error before the first byte is a normal JSON response, not a stream: %q", ct)
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Message == "" || e.Error.Type != "rate_limit_error" {
		t.Errorf("error body: %v %s", err, rec.Body)
	}
	if n := len(h.upstream()); n != 1 {
		t.Errorf("the provider was asked %d times, want 1 (no silent repeat)", n)
	}
}

func TestGatewayEmptyAnswerStillGetsHeadersAndAnEnd(t *testing.T) {
	h := newGatewayHarness(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: [DONE]\n\n")
	})
	rec := h.post("/v1/chat/completions", `{"model":"ollama/fake","stream":true,"messages":[{"role":"user","content":"hi"}]}`, "tok")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d, type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	events := sseEvents(rec.Body.String())
	if len(events) != 3 || !strings.Contains(events[0], `"role":"assistant"`) || !strings.Contains(events[1], `"finish_reason":"stop"`) || events[2] != "[DONE]" {
		t.Errorf("events: %q", events)
	}
}

func gatewayGet(h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func gatewayIDs(t *testing.T, h http.Handler) []string {
	t.Helper()
	rec := gatewayGet(h, "/v1/models")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var list struct {
		Data []struct {
			ID            string `json:"id"`
			ContextLength int    `json:"context_length"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range list.Data {
		ids = append(ids, m.ID)
	}
	return ids
}

// The gateway offers models and nothing else: no modes, no "auto". The default model is first, a model
// of a provider that needs a key and has none is not offered, and a short name is not listed twice.
func TestGatewayListsRealModelsOnly(t *testing.T) {
	cfg := &config.Config{
		Listen: "127.0.0.1:0", DefaultMode: "small", DefaultModel: "local",
		Providers: []config.Provider{
			{Name: "ollama", Kind: "openai", BaseURL: "http://127.0.0.1:1/v1", Discover: "none"},
			{Name: "anthropic", Kind: "anthropic", BaseURL: "https://api.anthropic.com", Discover: "none"},
		},
		Models: []config.Model{
			{ID: "haiku", Provider: "anthropic", Name: "claude-haiku", Tools: true},
			{ID: "local", Provider: "ollama", Name: "qwen:7b", Tools: true, Context: 32768},
		},
		Modes: map[string]config.Mode{"small": {}, "medium": {}, "hard": {}, "maximum": {}},
	}
	s := New(cfg, t.TempDir(), "tok")
	ids := gatewayIDs(t, s.Handler())
	if len(ids) != 1 || ids[0] != "local" {
		t.Errorf("only the model that can be used now (haiku has no key): %v", ids)
	}
	for _, id := range ids {
		if strings.HasPrefix(id, "relay-") || id == "auto" {
			t.Errorf("%q is not a model", id)
		}
	}
	if body := gatewayGet(s.Handler(), "/v1/models").Body.String(); !strings.Contains(body, `"context_length":32768`) {
		t.Errorf("the context size is passed on when it is known: %s", body)
	}
}

func TestGatewayModelByID(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	for path, want := range map[string]int{"/v1/models/fake": 200, "/v1/models/relay/fake": 200, "/v1/models/relay-auto": 404, "/v1/models/nope": 404} {
		if rec := gatewayGet(h.handler, path); rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
	}
}

// The program names the model. A name Relay does not know (including the old relay-auto and
// relay-small) is an error with the way out, and nothing is sent to any provider.
func TestGatewayRefusesAnUnknownModel(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	for _, name := range []string{"relay-auto", "relay-small", "auto", "gpt-4o", "nope/x", "claude-sonnet-4-5"} {
		rec := h.post("/v1/chat/completions", `{"model":"`+name+`","messages":[{"role":"user","content":"hi"}]}`, "tok")
		var e struct {
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if rec.Code != 404 || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Type != "model_not_found" || !strings.Contains(e.Error.Message, "/v1/models") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if n := len(h.upstream()); n != 0 {
		t.Errorf("%d requests reached a provider", n)
	}
}

func TestGatewayUsesTheNamedModelAndTheDefaultWhenNoneIsNamed(t *testing.T) {
	h := newGatewayHarness(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"ok"}}]}`+"\n\n"+"data: [DONE]\n\n")
	})
	for _, name := range []string{"ollama/fake", "fake", "relay/fake", ""} {
		rec := h.post("/v1/chat/completions", `{"model":"`+name+`","messages":[{"role":"user","content":"hi"}]}`, "tok")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"model":"fake"`) && !strings.Contains(rec.Body.String(), `"model":"ollama/fake"`) {
			t.Errorf("%q: %d %s", name, rec.Code, rec.Body)
		}
	}
}

// Relay's own chain of models is Relay's business. A program that asked for a model gets that model
// or the error: a failure is not covered by another model.
func TestGatewayNeverSubstitutesAnotherModel(t *testing.T) {
	var second, first int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&second, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"from the other model"}}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(other.Close)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&first, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(up.Close)
	cfg := &config.Config{
		Listen: "127.0.0.1:0", DefaultMode: "small", DefaultModel: "a", Fallback: []string{"b"},
		Providers: []config.Provider{
			{Name: "p", Kind: "openai", BaseURL: up.URL + "/v1", Discover: "none"},
			{Name: "q", Kind: "openai", BaseURL: other.URL + "/v1", Discover: "none"},
		},
		Models: []config.Model{{ID: "a", Provider: "p", Name: "a", Tools: true}, {ID: "b", Provider: "q", Name: "b", Tools: true}},
		Modes:  map[string]config.Mode{"small": {}},
	}
	s := New(cfg, t.TempDir(), "tok")
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"a","messages":[{"role":"user","content":"hi"}]}`))
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code == 200 || strings.Contains(rec.Body.String(), "from the other model") || atomic.LoadInt32(&second) != 0 {
		t.Fatalf("status %d, the other model was asked %d times: %s", rec.Code, atomic.LoadInt32(&second), rec.Body)
	}
	if atomic.LoadInt32(&first) == 0 {
		t.Error("the model that was asked for was not asked")
	}
}

func TestGatewayPassesReasoningEffortFromTheClient(t *testing.T) {
	h := newGatewayHarness(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"ok"}}]}`+"\n\ndata: [DONE]\n\n")
	})
	h.post("/v1/chat/completions", `{"model":"fake","reasoning_effort":"HIGH","messages":[{"role":"user","content":"hi"}]}`, "tok")
	h.post("/v1/chat/completions", `{"model":"fake","reasoning_effort":"bogus","messages":[{"role":"user","content":"hi"}]}`, "tok")
	h.post("/v1/chat/completions", `{"model":"fake","messages":[{"role":"user","content":"hi"}]}`, "tok")
	up := h.upstream()
	if len(up) != 3 || !strings.Contains(up[0], `"reasoning_effort":"high"`) {
		t.Fatalf("a level the client asks for is passed on: %v", up)
	}
	if strings.Contains(up[1], "reasoning_effort") || strings.Contains(up[2], "reasoning_effort") {
		t.Errorf("Relay sets no depth of its own for a program, and drops a level it does not know: %v", up[1:])
	}
}

func TestGatewayPassesOnARequestThatTheProviderRefused(t *testing.T) {
	for _, status := range []int{400, 404, 413, 422} {
		got, typ := gwFailure(&provider.Error{Status: status, Msg: "HTTP " + http.StatusText(status)})
		if got != http.StatusBadRequest || typ != "invalid_request_error" {
			t.Errorf("provider %d: gateway %d %s; a refused request is a 400, not a 502 that clients retry", status, got, typ)
		}
	}
	if got, _ := gwFailure(&provider.Error{Status: 500}); got != http.StatusBadGateway {
		t.Errorf("a provider server error stays a 502, got %d", got)
	}
	if got, _ := gwFailure(&provider.Error{Status: 404, RateLimited: true}); got != http.StatusTooManyRequests {
		t.Errorf("a rate limit wins over the status: %d", got)
	}
}

// Some tests make the upstream fail with a 500 and count the requests; the pauses of provider.Retrying
// would change the counts and slow them down.
func init() { provider.MaxTransientRetries = 0 }
