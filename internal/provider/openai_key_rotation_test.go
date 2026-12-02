package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenRouterSSEKeyLimitRotatesToNextKey(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Authorization")
		seen = append(seen, key)
		w.Header().Set("Content-Type", "text/event-stream")
		if key == "Bearer exhausted" {
			fmt.Fprintln(w, `data: {"error":{"message":"Key limit exceeded for this API key","code":"key_limit_exceeded","type":"rate_limit"}}`)
			fmt.Fprintln(w)
			return
		}
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"ok"}}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, `data: [DONE]`)
		fmt.Fprintln(w)
	}))
	defer srv.Close()

	keys := NewKeys("openrouter", nil, fixedKeys{"exhausted", "working"}, true)
	client := NewOpenAI("openrouter", srv.URL, keys, nil)
	var answer string
	err := client.Stream(context.Background(), Request{
		Model:    "provider/model",
		Messages: []Message{{Role: "user", Content: "hello"}},
	}, func(ev Event) error {
		if ev.Kind == EvText {
			answer += ev.Text
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected fallback key to complete the request, got %v", err)
	}
	if answer != "ok" {
		t.Fatalf("unexpected answer %q", answer)
	}
	if len(seen) != 2 || seen[0] != "Bearer exhausted" || seen[1] != "Bearer working" {
		t.Fatalf("expected exhausted key then working key, got %#v", seen)
	}
}

func TestContextWindowErrorDoesNotRotateKeys(t *testing.T) {
	e := classifyError("openrouter", http.StatusOK, "maximum context length is 128000 tokens")
	if e.Billing || e.RateLimited || e.Auth || e.Retryable {
		t.Fatalf("model context overflow must not be classified as key exhaustion: %#v", e)
	}
}

func TestSSEKeyLimitAfterPartialOutputIsNotReplayed(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"partial"}}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, `data: {"error":{"message":"Key limit exceeded"}}`)
		fmt.Fprintln(w)
	}))
	defer srv.Close()

	keys := NewKeys("openrouter", nil, fixedKeys{"first", "second"}, true)
	client := NewOpenAI("openrouter", srv.URL, keys, nil)
	err := client.Stream(context.Background(), Request{Model: "provider/model"}, func(Event) error { return nil })
	if err == nil {
		t.Fatal("expected mid-stream error")
	}
	if len(seen) != 1 {
		t.Fatalf("must not replay a partially emitted response; requests=%d", len(seen))
	}
}
