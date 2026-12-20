package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type scripted struct {
	errs  []error // the error of each call; nil = success (sends "ok")
	calls int
}

func (s *scripted) Name() string { return "p" }
func (s *scripted) Stream(ctx context.Context, req Request, emit func(Event) error) error {
	i := s.calls
	s.calls++
	if i < len(s.errs) && s.errs[i] != nil {
		return s.errs[i]
	}
	return emit(Event{Kind: EvText, Text: "ok"})
}

func noWait() *retrying { return &retrying{sleep: func(context.Context, time.Duration) error { return nil }} }

func TestTransientFailureIsRetriedOnTheSameModel(t *testing.T) {
	old := MaxTransientRetries
	MaxTransientRetries = 3
	defer func() { MaxTransientRetries = old }()

	busy := &Error{Provider: "gemini", Status: 503, Msg: "HTTP 503: high demand", Retryable: true, Transient: true}
	in := &scripted{errs: []error{busy, busy}}
	r := noWait()
	r.inner = in
	var text strings.Builder
	var notices []string
	err := r.Stream(context.Background(), Request{Model: "m"}, func(ev Event) error {
		switch ev.Kind {
		case EvText:
			text.WriteString(ev.Text)
		case EvNotice:
			notices = append(notices, ev.Tag)
		}
		return nil
	})
	if err != nil || text.String() != "ok" || in.calls != 3 {
		t.Fatalf("err=%v text=%q calls=%d", err, text.String(), in.calls)
	}
	if len(notices) != 2 || notices[0] != "retry" {
		t.Errorf("each pause is announced: %v", notices)
	}
}

func TestRetriesStopAndTheErrorGoesOnForFallback(t *testing.T) {
	old := MaxTransientRetries
	MaxTransientRetries = 2
	defer func() { MaxTransientRetries = old }()
	busy := &Error{Provider: "g", Status: 503, Msg: "down", Retryable: true, Transient: true}
	in := &scripted{errs: []error{busy, busy, busy, busy}}
	r := noWait()
	r.inner = in
	err := r.Stream(context.Background(), Request{Model: "m"}, func(Event) error { return nil })
	var pe *Error
	if !errors.As(err, &pe) || !pe.Retryable || in.calls != 3 {
		t.Fatalf("after 2 retries the error is returned, still retryable: %v calls=%d", err, in.calls)
	}
}

func TestNothingIsRetriedAfterTheAnswerStarted(t *testing.T) {
	old := MaxTransientRetries
	MaxTransientRetries = 3
	defer func() { MaxTransientRetries = old }()
	calls := 0
	r := noWait()
	r.inner = clientFunc(func(ctx context.Context, req Request, emit func(Event) error) error {
		calls++
		_ = emit(Event{Kind: EvText, Text: "half"})
		return &Error{Provider: "p", Msg: "reset", Retryable: true, Transient: true}
	})
	if err := r.Stream(context.Background(), Request{}, func(Event) error { return nil }); err == nil || calls != 1 {
		t.Fatalf("a repeated answer would be shown twice: err=%v calls=%d", err, calls)
	}
}

func TestAClientMistakeIsNotRetriedAndALongWaitGoesToAnotherModel(t *testing.T) {
	old := MaxTransientRetries
	MaxTransientRetries = 3
	defer func() { MaxTransientRetries = old }()
	in := &scripted{errs: []error{&Error{Provider: "p", Status: 400, Msg: "bad", Transient: false}}}
	r := noWait()
	r.inner = in
	_ = r.Stream(context.Background(), Request{}, func(Event) error { return nil })
	if in.calls != 1 {
		t.Errorf("a 400 is not retried: %d", in.calls)
	}
	in = &scripted{errs: []error{&Error{Provider: "p", Status: 503, Transient: true, Retryable: true, RetryAfter: time.Minute}}}
	r.inner = in
	_ = r.Stream(context.Background(), Request{}, func(Event) error { return nil })
	if in.calls != 1 {
		t.Errorf("a wait of a minute is not waited for: %d", in.calls)
	}
}

type clientFunc func(ctx context.Context, req Request, emit func(Event) error) error

func (f clientFunc) Name() string { return "f" }
func (f clientFunc) Stream(ctx context.Context, req Request, emit func(Event) error) error {
	return f(ctx, req, emit)
}

func TestRetryWaitGrowsAndHonoursTheProvider(t *testing.T) {
	if retryWait(0, 0) != time.Second || retryWait(1, 0) != 2*time.Second || retryWait(2, 0) != 4*time.Second {
		t.Error("1, 2, 4 seconds")
	}
	if retryWait(0, 7*time.Second) != 7*time.Second {
		t.Error("the provider's wish wins when longer")
	}
	if retryWait(5, 0) != maxRetryWait {
		t.Error("capped")
	}
}

func TestServerErrorsAreTransientAndClientErrorsAreNot(t *testing.T) {
	for _, st := range []int{500, 502, 503, 504, 529} {
		e := classifyError("g", st, "whatever")
		if !e.Transient || !e.Retryable {
			t.Errorf("%d must be transient: %+v", st, e)
		}
	}
	for _, st := range []int{400, 404, 422} {
		if e := classifyError("g", st, "bad parameter"); e.Transient || e.Retryable {
			t.Errorf("%d must not be retried: %+v", st, e)
		}
	}
	if e := classifyError("g", 429, "slow down"); e.Transient || !e.RateLimited {
		t.Errorf("a limit is a limit, not an outage: %+v", e)
	}
	if e := classifyError("g", 200, "Provider returned error: overloaded"); !e.Transient {
		t.Errorf("an overloaded model inside a stream: %+v", e)
	}
	if e := classifyError("o", 400, "maximum context length is 10 tokens"); e.Retryable {
		t.Errorf("a window overflow is nobody's outage: %+v", e)
	}
}

func TestGeminiHighDemandAnswerIsReadableAndRetryDelayIsKept(t *testing.T) {
	body := `[{"error":{"code":503,"message":"This model is currently experiencing high demand. Spikes in demand are usually temporary. Please try again later.","status":"UNAVAILABLE"}}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(503)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	e := httpError("gemini", resp)
	resp.Body.Close()
	if strings.Contains(e.Msg, "[{") || !strings.Contains(e.Msg, "high demand") || !e.Transient || e.RetryAfter != 3*time.Second {
		t.Fatalf("%+v", e)
	}
	if d := retryAfterOf("", `{"error":{"details":[{"retryDelay":"34s"}]}}`); d != 34*time.Second {
		t.Errorf("retryDelay: %v", d)
	}
	if d := retryAfterOf("", "Please retry in 12.5s."); d != 12500*time.Millisecond {
		t.Errorf("text: %v", d)
	}
}

func TestRateLimitRestFollowsTheProvider(t *testing.T) {
	if rateLimitRest(&Error{RetryAfter: 34 * time.Second}) != 35*time.Second {
		t.Error("as long as asked, and a second more")
	}
	if rateLimitRest(&Error{}) != keyCooldown {
		t.Error("default")
	}
	if rateLimitRest(&Error{DailyLimit: true}) != 30*time.Minute {
		t.Error("a daily quota rests long")
	}
	if rateLimitRest(&Error{RetryAfter: time.Hour * 5}) != 30*time.Minute {
		t.Error("capped")
	}
}
