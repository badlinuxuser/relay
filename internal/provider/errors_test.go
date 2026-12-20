package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestErrorTextTakesTheReasonOutOfTheBody(t *testing.T) {
	cases := map[string]string{
		`{"error":{"message":"No endpoints found that support tool use","code":404}}`: "No endpoints found that support tool use",
		`{"error":"model \"x\" not found"}`:                                           `model "x" not found`,
		`{"message":"bad things"}`:                                                    "bad things",
		`plain text from a proxy`:                                                     "plain text from a proxy",
	}
	for body, want := range cases {
		if got := errorText(body); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
	or := errorText(`{"error":{"message":"Provider returned error","code":429,"metadata":{"raw":"free-models-per-day exceeded","provider_name":"Venice"}}}`)
	if !strings.Contains(or, "Provider returned error") || !strings.Contains(or, "Venice") || !strings.Contains(or, "free-models-per-day") {
		t.Errorf("the provider's own words must be kept: %q", or)
	}
}

func TestErrorInsideAStreamKeepsItsStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"error\":{\"message\":\"Provider returned error\",\"code\":429}}\n\n")
	}))
	defer srv.Close()
	c := NewOpenAI("p", srv.URL, NewKeys("p", nil, nil, false), nil)
	err := c.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}}, noEmit)
	pe, ok := err.(*Error)
	if !ok || pe.Status != 429 || !pe.RateLimited {
		t.Fatalf("an error with code 429 inside the stream is a rate limit: %#v", err)
	}
}

func TestTooLongAnswerLimitIsRetriedOnce(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 1<<16)
		n, _ := r.Body.Read(b)
		body := string(b[:n])
		bodies = append(bodies, body)
		if strings.Contains(body, `"max_tokens":32000`) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"This endpoint's maximum context length is 32768 tokens. However, you requested about 52000 tokens"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := NewOpenAI("p", srv.URL, NewKeys("p", nil, nil, false), nil)
	var text strings.Builder
	err := c.Stream(context.Background(), Request{Model: "m", MaxTokens: 32000, Messages: []Message{{Role: "user", Content: "hi"}}},
		func(ev Event) error {
			if ev.Kind == EvText {
				text.WriteString(ev.Text)
			}
			return nil
		})
	if err != nil || text.String() != "ok" {
		t.Fatalf("err=%v text=%q", err, text.String())
	}
	if len(bodies) != 2 || !strings.Contains(bodies[1], `"max_tokens":8192`) {
		t.Errorf("the second try must ask for 8192 tokens: %v", bodies)
	}
}

func TestSchemaKeyIsDroppedFromToolParameters(t *testing.T) {
	got := string(cleanSchema([]byte(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object"}`)))
	if strings.Contains(got, "$schema") || !strings.Contains(got, `"type":"object"`) {
		t.Errorf("%s", got)
	}
	same := `{"type":"object"}`
	if string(cleanSchema([]byte(same))) != same {
		t.Error("a schema without the key is left as it is")
	}
}
