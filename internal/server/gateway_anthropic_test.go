package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnthropicConvertToolUseAndResults(t *testing.T) {
	var in []anMessageIn
	if err := json.Unmarshal([]byte(`[
		{"role":"user","content":"read a.txt"},
		{"role":"assistant","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"Reading."},
			{"type":"tool_use","id":"toolu_1","name":"read_file","input":{"path":"a.txt"}}]},
		{"role":"user","content":[{"type":"text","text":"and then?"},
			{"type":"tool_result","tool_use_id":"toolu_1","content":[{"type":"text","text":"hello"}]}]}
	]`), &in); err != nil {
		t.Fatal(err)
	}
	msgs, _ := anConvert(json.RawMessage(`[{"type":"text","text":"be brief"}]`), in)
	if len(msgs) != 5 {
		t.Fatalf("messages: %+v", msgs)
	}
	if msgs[0].Role != "system" || msgs[0].Content != "be brief" || msgs[1].Content != "read a.txt" {
		t.Errorf("system and user: %+v %+v", msgs[0], msgs[1])
	}
	a := msgs[2]
	if a.Role != "assistant" || a.Content != "Reading." || len(a.ToolCalls) != 1 || a.ToolCalls[0].Args != `{"path":"a.txt"}` {
		t.Errorf("assistant: %+v", a)
	}
	if msgs[3].Role != "tool" || msgs[3].ToolCallID != "toolu_1" || msgs[3].Content != "hello" {
		t.Errorf("the tool result comes before the text of its message: %+v", msgs[3])
	}
	if msgs[4].Role != "user" || msgs[4].Content != "and then?" {
		t.Errorf("text after the result: %+v", msgs[4])
	}
}

func TestAnthropicToolSpecs(t *testing.T) {
	var tools []anToolIn
	if err := json.Unmarshal([]byte(`[
		{"name":"read_file","description":"read","input_schema":{"type":"object"}},
		{"type":"web_search_20250305","name":"web_search"},
		{"type":"custom","name":"mine","input_schema":null}]`), &tools); err != nil {
		t.Fatal(err)
	}
	got := anToolSpecs(tools, nil)
	if len(got) != 2 || got[0].Name != "read_file" || got[1].Name != "mine" {
		t.Errorf("tools that Anthropic runs itself are left out: %+v", got)
	}
	if anToolSpecs(tools, json.RawMessage(`{"type":"none"}`)) != nil {
		t.Error("tool_choice none offers no tools")
	}
}

// Relay does not guess a model from a Claude name: the program is told which model to use.
func TestAnthropicNeedsARealModel(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	rec := h.post("/v1/messages", `{"model":"claude-sonnet-4-5","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`, "tok")
	var e struct {
		Type  string `json:"type"`
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if rec.Code != 404 || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Type != "error" || e.Error.Type != "not_found_error" || !strings.Contains(e.Error.Message, "/v1/models") {
		t.Errorf("status %d body %s", rec.Code, rec.Body)
	}
	if n := len(h.upstream()); n != 0 {
		t.Errorf("%d requests reached a provider", n)
	}
}

func TestAnthropicMessagesWithToolUse(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	body := `{"model":"ollama/fake","max_tokens":100,"system":"s","messages":[{"role":"user","content":"go"}],
		"tools":[{"name":"read_file","description":"r","input_schema":{"type":"object"}},{"name":"list_dir","input_schema":{"type":"object"}}]}`
	rec := h.post("/v1/messages", body, "tok")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var resp struct {
		Type       string `json:"type"`
		Role       string `json:"role"`
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type  string          `json:"type"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		Usage struct {
			In  int `json:"input_tokens"`
			Out int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Type != "message" || resp.Role != "assistant" || resp.StopReason != "tool_use" || len(resp.Content) != 2 {
		t.Fatalf("response: %s", rec.Body)
	}
	if c := resp.Content[0]; c.Type != "tool_use" || c.ID != "call_a" || c.Name != "read_file" || string(c.Input) != `{"path":"a.txt"}` {
		t.Errorf("first block: %+v", c)
	}
	if resp.Usage.In != 5 || resp.Usage.Out != 7 {
		t.Errorf("usage: %+v", resp.Usage)
	}
}

func TestAnthropicMessagesStream(t *testing.T) {
	h := newGatewayHarness(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"Hel"}}]}`+"\n\n")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"lo"}}]}`+"\n\n")
		io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","function":{"name":"read_file","arguments":"{}"}}]}}]}`+"\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	})
	rec := h.post("/v1/messages", `{"model":"ollama/fake","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"hi"}],
		"tools":[{"name":"read_file","input_schema":{"type":"object"}}]}`, "tok")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	var names []string
	var text string
	var blocks []string
	for _, block := range strings.Split(rec.Body.String(), "\n\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) != 2 || !strings.HasPrefix(lines[0], "event: ") || !strings.HasPrefix(lines[1], "data: ") {
			continue
		}
		name := strings.TrimPrefix(lines[0], "event: ")
		names = append(names, name)
		var ev struct {
			Type  string `json:"type"`
			Index int    `json:"index"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Block struct {
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"content_block"`
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "data: ")), &ev); err != nil {
			t.Fatalf("event %s is not JSON: %v", name, err)
		}
		if ev.Type != name {
			t.Errorf("the event name %q and its type %q differ", name, ev.Type)
		}
		text += ev.Delta.Text
		if name == "content_block_start" {
			blocks = append(blocks, ev.Block.Type+":"+ev.Block.Name)
		}
		if name == "message_delta" && ev.Delta.StopReason != "tool_use" {
			t.Errorf("stop reason %q", ev.Delta.StopReason)
		}
	}
	want := "message_start,content_block_start,content_block_delta,content_block_delta,content_block_stop," +
		"content_block_start,content_block_delta,content_block_stop,message_delta,message_stop"
	if strings.Join(names, ",") != want {
		t.Errorf("events:\n got %s\nwant %s", strings.Join(names, ","), want)
	}
	if text != "Hello" || strings.Join(blocks, ",") != "text:,tool_use:read_file" {
		t.Errorf("text %q blocks %v", text, blocks)
	}
}

func TestAnthropicErrorsUseTheAnthropicFormat(t *testing.T) {
	h := newGatewayHarness(t, func(w http.ResponseWriter) { w.WriteHeader(http.StatusTooManyRequests) })
	rec := h.post("/v1/messages", `{"model":"ollama/fake","messages":[{"role":"user","content":"hi"}]}`, "tok")
	var e struct {
		Type  string `json:"type"`
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if rec.Code != 429 || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Type != "error" || e.Error.Type != "rate_limit_error" {
		t.Errorf("status %d body %s", rec.Code, rec.Body)
	}
	if rec := h.post("/v1/messages", `{"messages":[]}`, "tok"); rec.Code != 400 {
		t.Errorf("no messages: %d", rec.Code)
	}
}

func TestGatewayAcceptsTheKeyInAnthropicAndAzureHeaders(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	for _, header := range []string{"x-api-key", "api-key"} {
		req := httptest.NewRequest("POST", "/v1/messages/count_tokens", strings.NewReader(`{"messages":[{"role":"user","content":"hello world"}]}`))
		req.Host = "127.0.0.1:8787"
		req.Header.Set(header, "tok")
		rec := httptest.NewRecorder()
		h.handler.ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "input_tokens") {
			t.Errorf("%s: %d %s", header, rec.Code, rec.Body)
		}
	}
	req := httptest.NewRequest("POST", "/v1/messages/count_tokens", strings.NewReader(`{}`))
	req.Host = "127.0.0.1:8787"
	req.Header.Set("x-api-key", "wrong")
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Errorf("a wrong key in x-api-key: %d", rec.Code)
	}
}

func TestGatewayAnswersBrowserPreflight(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	req := httptest.NewRequest("OPTIONS", "/v1/chat/completions", nil)
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" ||
		!strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "authorization") {
		t.Errorf("preflight: %d %v", rec.Code, rec.Header())
	}
	// an ordinary request from a page still needs the key
	req = httptest.NewRequest("GET", "/v1/models", nil)
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Origin", "http://localhost:3000")
	rec = httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Errorf("no key: %d", rec.Code)
	}
}
