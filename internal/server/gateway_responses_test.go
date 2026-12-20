package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"relay/internal/provider"
)

func TestResponsesMessagesConvertsTextAndFunctionCalls(t *testing.T) {
	req := responsesRequest{
		Instructions: "system instructions",
		Input: json.RawMessage(`[
			{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]},
			{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{}"},
			{"type":"function_call_output","call_id":"call_1","output":"found"}
		]`),
		Tools: []struct {
			Type        string          `json:"type"`
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
		}{{Type: "function", Name: "lookup", Description: "search", Parameters: json.RawMessage(`{"type":"object"}`)}},
	}
	messages, tools, err := responsesMessages(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 4 || messages[0].Role != "system" || messages[1].Content != "hello" ||
		len(messages[2].ToolCalls) != 1 || messages[2].ToolCalls[0].ID != "call_1" ||
		messages[3].Role != "tool" || messages[3].ToolCallID != "call_1" || messages[3].Content != "found" {
		t.Fatalf("messages: %#v", messages)
	}
	if len(tools) != 1 || tools[0].Name != "lookup" {
		t.Fatalf("tools: %#v", tools)
	}
}

func TestResponsesMessagesRejectsUnknownInputItem(t *testing.T) {
	_, _, err := responsesMessages(responsesRequest{Input: json.RawMessage(`[{"type":"computer_call"}]`)})
	if err == nil {
		t.Fatal("unknown item type should be rejected")
	}
}

func TestResponsesMessagesSkipsWhatOnlyCodexUnderstands(t *testing.T) {
	msgs, _, err := responsesMessages(responsesRequest{Input: json.RawMessage(`[
		{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},
		{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"thinking"}],"encrypted_content":null},
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]},
		{"type":"web_search_call","id":"ws_1"},
		{"type":"message","role":"user","content":[{"type":"input_text","text":"again"}]}
	]`)})
	if err != nil {
		t.Fatalf("an old reasoning item in the history must not fail the request: %v", err)
	}
	if len(msgs) != 3 || msgs[1].Role != "assistant" || msgs[2].Content != "again" {
		t.Fatalf("messages: %#v", msgs)
	}
}

func TestMergeSystemPutsOneSystemMessageFirst(t *testing.T) {
	got := mergeSystem([]provider.Message{
		{Role: "system", Content: "a"}, {Role: "user", Content: "u1"},
		{Role: "system", Content: "b"}, {Role: "assistant", Content: "x"}, {Role: "user", Content: "u2"},
	})
	if len(got) != 4 || got[0].Role != "system" || got[0].Content != "a\n\nb" || got[1].Content != "u1" || got[3].Content != "u2" {
		t.Fatalf("%#v", got)
	}
}

const responsesToolsBody = `"tools":[{"type":"function","name":"read_file","description":"read","parameters":{"type":"object","properties":{}}}]`

func replyThinkingThenText(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, `data: {"choices":[{"delta":{"reasoning_content":"let me think"}}]}`+"\n\n")
	io.WriteString(w, `data: {"choices":[{"delta":{"content":"Hel"}}]}`+"\n\n")
	io.WriteString(w, `data: {"choices":[{"delta":{"content":"lo"}}]}`+"\n\n")
	io.WriteString(w, `data: {"choices":[{"finish_reason":"stop","delta":{}}],"usage":{"prompt_tokens":4,"completion_tokens":2}}`+"\n\n")
	io.WriteString(w, "data: [DONE]\n\n")
}

// kinds lists the "type" of every event of a Responses stream, in order.
func responseEventKinds(t *testing.T, body string) []string {
	t.Helper()
	var kinds []string
	for _, data := range sseEvents(body) {
		var ev struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatalf("an event is not JSON: %q", data)
		}
		kinds = append(kinds, ev.Type)
	}
	return kinds
}

func TestResponsesStreamSendsReasoningAndTextAsTheyComeInOrder(t *testing.T) {
	h := newGatewayHarness(t, replyThinkingThenText)
	rec := h.post("/v1/responses", `{"model":"ollama/fake","stream":true,"instructions":"be brief","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]}`, "tok")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	kinds := responseEventKinds(t, rec.Body.String())
	want := []string{
		"response.created", "response.in_progress",
		"response.output_item.added", "response.reasoning_summary_part.added", "response.reasoning_summary_text.delta",
		"response.reasoning_summary_text.done", "response.reasoning_summary_part.done", "response.output_item.done",
		"response.output_item.added", "response.content_part.added", "response.output_text.delta", "response.output_text.delta",
		"response.output_text.done", "response.content_part.done", "response.output_item.done",
		"response.completed",
	}
	if strings.Join(kinds, " ") != strings.Join(want, " ") {
		t.Fatalf("events:\n got %v\nwant %v", kinds, want)
	}
	if !strings.Contains(rec.Body.String(), `"text":"Hello"`) || !strings.Contains(rec.Body.String(), `"total_tokens":6`) {
		t.Errorf("the finished answer carries the whole text and the usage:\n%s", rec.Body)
	}
}

func TestResponsesStreamSendsFunctionCalls(t *testing.T) {
	h := newGatewayHarness(t, replyWithToolCalls)
	rec := h.post("/v1/responses", `{"model":"ollama/fake","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"go"}]}],`+responsesToolsBody+`}`, "tok")
	body := rec.Body.String()
	for _, need := range []string{`"type":"function_call"`, `"call_id":"call_a"`, `"name":"read_file"`, `"name":"list_dir"`, `response.function_call_arguments.done`, `response.completed`} {
		if !strings.Contains(body, need) {
			t.Errorf("missing %s in:\n%s", need, body)
		}
	}
}

func TestResponsesWithoutStreamReturnsOneObject(t *testing.T) {
	h := newGatewayHarness(t, replyThinkingThenText)
	rec := h.post("/v1/responses", `{"model":"ollama/fake","input":"hi"}`, "tok")
	var resp struct {
		Status     string `json:"status"`
		OutputText string `json:"output_text"`
		Output     []struct {
			Type string `json:"type"`
		} `json:"output"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if resp.Status != "completed" || resp.OutputText != "Hello" || len(resp.Output) != 2 || resp.Output[0].Type != "reasoning" || resp.Output[1].Type != "message" {
		t.Errorf("%+v", resp)
	}
}

func TestResponsesProviderRefusalBeforeAnyOutputIsAnHTTPError(t *testing.T) {
	h := newGatewayHarness(t, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":{"message":"No endpoints found that support tool use"}}`)
	})
	rec := h.post("/v1/responses", `{"model":"ollama/fake","stream":true,"input":"hi"}`, "tok")
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "No endpoints found that support tool use") {
		t.Fatalf("the reason must reach the client with a status it does not retry: %d %s", rec.Code, rec.Body)
	}
}

func TestResponsesUnknownModelExplainsCodexPicker(t *testing.T) {
	h := newGatewayHarness(t, replyThinkingThenText)
	rec := h.post("/v1/responses", `{"model":"gpt-5.5","input":"hi"}`, "tok")
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "relay start codex") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
