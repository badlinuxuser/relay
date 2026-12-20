package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// What Relay does when a provider fails for a moment (an overloaded model, a 503, a broken connection):
// it does not give up and does not hand the user a raw error. It waits a little and asks the same model
// again, up to MaxTransientRetries times, and only then does the router try another model. Nothing is
// retried once part of the answer has been sent (the answer would be repeated).
const maxRetryWait = 20 * time.Second

// MaxTransientRetries is how many times a transient failure is retried on the same model (0: never).
// It is a variable so that tests of other packages can switch the pauses off.
var MaxTransientRetries = 3

// Retrying wraps a client with the retries above.
func Retrying(c Client) Client { return &retrying{inner: c, sleep: sleepCtx} }

type retrying struct {
	inner Client
	sleep func(ctx context.Context, d time.Duration) error
}

func (r *retrying) Name() string { return r.inner.Name() }

func (r *retrying) Stream(ctx context.Context, req Request, emit func(Event) error) error {
	sent := false
	wrapped := func(ev Event) error {
		if ev.Kind == EvText || ev.Kind == EvToolCall {
			sent = true
		}
		return emit(ev)
	}
	for attempt := 0; ; attempt++ {
		err := r.inner.Stream(ctx, req, wrapped)
		if err == nil || sent || ctx.Err() != nil {
			return err
		}
		var pe *Error
		if !errors.As(err, &pe) || !pe.Transient || pe.Started || attempt >= MaxTransientRetries {
			return err
		}
		if pe.RetryAfter > maxRetryWait {
			return err // the provider asks for a long wait: another model is the better answer
		}
		wait := retryWait(attempt, pe.RetryAfter)
		_ = emit(Event{Kind: EvNotice, Tag: "retry", Text: fmt.Sprintf("%s: %s. Trying again in %s (%d/%d)",
			req.Model, briefReason(pe), wait.Round(100*time.Millisecond), attempt+1, MaxTransientRetries)})
		if serr := r.sleep(ctx, wait); serr != nil {
			return serr
		}
	}
}

// retryWait is the pause before try number attempt+1: 1, 2, 4 seconds, or what the provider asked for.
func retryWait(attempt int, asked time.Duration) time.Duration {
	d := time.Second << uint(attempt)
	if asked > d {
		d = asked
	}
	return min(d, maxRetryWait)
}

// briefReason is the cause of a failure in a few words.
func briefReason(pe *Error) string {
	msg := strings.Join(strings.Fields(pe.Msg), " ")
	if r := []rune(msg); len(r) > 90 {
		msg = string(r[:90]) + "…"
	}
	return msg
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
