package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAnthropicStreamMarksEarlyEOFAsInterrupted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: content_block_delta\n")
		fmt.Fprint(w, "data: "+`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}`+"\n\n")
	}))
	defer srv.Close()

	c := NewAnthropic("anthropic-test", srv.URL, NewKeys("anthropic-test", nil, nil, false), nil)
	var interrupted bool
	var text string
	err := c.Stream(context.Background(), Request{Model: "test-model", Messages: []Message{{Role: "user", Content: "hello"}}},
		func(ev Event) error {
			if ev.Kind == EvText {
				text += ev.Text
			}
			if ev.Kind == EvFinish && ev.Text == "interrupted" {
				interrupted = true
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if text != "partial" || !interrupted {
		t.Fatalf("text=%q interrupted=%v", text, interrupted)
	}
}

func TestAnthropicMessageStopIsNotMarkedInterrupted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: "+`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"complete"}}`+"\n\n")
		fmt.Fprint(w, "data: "+`{"type":"message_stop"}`+"\n\n")
	}))
	defer srv.Close()

	c := NewAnthropic("anthropic-test", srv.URL, NewKeys("anthropic-test", nil, nil, false), nil)
	var interrupted bool
	err := c.Stream(context.Background(), Request{Model: "test-model", Messages: []Message{{Role: "user", Content: "hello"}}},
		func(ev Event) error {
			if ev.Kind == EvFinish && ev.Text == "interrupted" {
				interrupted = true
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if interrupted {
		t.Fatal("a normal message_stop must not be marked interrupted")
	}
}
