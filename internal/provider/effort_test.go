package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeServer answers like an OpenAI-compatible server. refuse: the answer to a request that has
// reasoning_effort (empty: the setting is accepted).
type fakeServer struct {
	mu     sync.Mutex
	bodies []string
	srv    *httptest.Server
}

func newFakeServer(t *testing.T, refuse string) *fakeServer {
	f := &fakeServer{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.bodies = append(f.bodies, string(b))
		f.mu.Unlock()
		if refuse != "" && strings.Contains(string(b), "reasoning_effort") {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"error":{"message":%q}}`, refuse)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeServer) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.bodies...)
}

func askWithEffort(t *testing.T, c *OpenAI, effort string) (string, error) {
	t.Helper()
	var text strings.Builder
	err := c.Stream(context.Background(), Request{Model: "m", Effort: effort, Messages: []Message{{Role: "user", Content: "hi"}}},
		func(ev Event) error {
			if ev.Kind == EvText {
				text.WriteString(ev.Text)
			}
			return nil
		})
	return text.String(), err
}

func TestEffortIsSentAsReasoningEffort(t *testing.T) {
	f := newFakeServer(t, "")
	c := NewOpenAI("p", f.srv.URL, NewKeys("p", nil, fixedKeys{}, false), nil)
	if got, err := askWithEffort(t, c, "low"); err != nil || got != "ok" {
		t.Fatalf("%q %v", got, err)
	}
	if reqs := f.requests(); len(reqs) != 1 || !strings.Contains(reqs[0], `"reasoning_effort":"low"`) {
		t.Errorf("requests: %v", reqs)
	}
	if _, err := askWithEffort(t, c, ""); err != nil {
		t.Fatal(err)
	}
	if reqs := f.requests(); strings.Contains(reqs[1], "reasoning_effort") {
		t.Errorf("no effort asked, none sent: %s", reqs[1])
	}
}

func TestAModelWithoutTheSettingIsAskedAgainWithoutIt(t *testing.T) {
	f := newFakeServer(t, "Unsupported parameter: 'reasoning_effort' is not supported with this model.")
	c := NewOpenAI("p", f.srv.URL, NewKeys("p", nil, fixedKeys{}, false), nil)
	got, err := askWithEffort(t, c, "high")
	if err != nil || got != "ok" {
		t.Fatalf("the answer must come anyway: %q %v", got, err)
	}
	if reqs := f.requests(); len(reqs) != 2 || strings.Contains(reqs[1], "reasoning_effort") {
		t.Fatalf("one refused try, one try without the setting: %v", reqs)
	}
	// and the model is not asked with the setting again
	if _, err := askWithEffort(t, c, "high"); err != nil {
		t.Fatal(err)
	}
	if reqs := f.requests(); len(reqs) != 3 || strings.Contains(reqs[2], "reasoning_effort") {
		t.Errorf("the refusal is remembered: %v", reqs)
	}
}

func TestAnUnrelatedBadRequestIsNotRetried(t *testing.T) {
	f := newFakeServer(t, "context length exceeded")
	c := NewOpenAI("p", f.srv.URL, NewKeys("p", nil, fixedKeys{}, false), nil)
	if _, err := askWithEffort(t, c, "high"); err == nil {
		t.Fatal("a 400 about something else is an error")
	}
	if n := len(f.requests()); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

// A server that has the levels low, medium and high but not xhigh.
func TestTheHighestLevelStepsDownToWhatTheModelHas(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		if strings.Contains(string(b), `"reasoning_effort":"xhigh"`) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"Invalid value for reasoning_effort: xhigh"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := NewOpenAI("p", srv.URL, NewKeys("p", nil, fixedKeys{}, false), nil)
	if got, err := askWithEffort(t, c, "xhigh"); err != nil || got != "ok" {
		t.Fatalf("%q %v", got, err)
	}
	if len(bodies) != 2 || !strings.Contains(bodies[1], `"reasoning_effort":"high"`) {
		t.Fatalf("maximum falls back to high, not to nothing: %v", bodies)
	}
	if _, err := askWithEffort(t, c, "xhigh"); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 3 || !strings.Contains(bodies[2], `"reasoning_effort":"high"`) {
		t.Fatalf("and the model is asked for high at once the next time: %v", bodies)
	}
	if _, err := askWithEffort(t, c, "low"); err != nil || !strings.Contains(bodies[len(bodies)-1], `"reasoning_effort":"low"`) {
		t.Fatalf("other levels are untouched: %v", bodies)
	}
}

func TestATemperatureTheModelRefusesIsDroppedOnce(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		if strings.Contains(string(b), `"temperature"`) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"Unsupported value: 'temperature' does not support 0.2 with this model."}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := NewOpenAI("p", srv.URL, NewKeys("p", nil, fixedKeys{}, false), nil)
	temp := 0.2
	ask := func() (string, error) {
		var text strings.Builder
		err := c.Stream(context.Background(), Request{Model: "m", Temperature: &temp, Messages: []Message{{Role: "user", Content: "hi"}}},
			func(ev Event) error {
				if ev.Kind == EvText {
					text.WriteString(ev.Text)
				}
				return nil
			})
		return text.String(), err
	}
	if got, err := ask(); err != nil || got != "ok" || len(bodies) != 2 {
		t.Fatalf("%q %v %d", got, err, len(bodies))
	}
	if _, err := ask(); err != nil || len(bodies) != 3 || strings.Contains(bodies[2], "temperature") {
		t.Fatalf("not asked with it again: %v", bodies)
	}
}
