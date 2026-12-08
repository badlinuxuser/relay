package provider

import "testing"

import "net/http"

type fixedKeys []string

func (f fixedKeys) Values(string) []string { return f }

func noEmit(Event) error { return nil }

func TestRateLimitPausesTheKeyOnlyForThatModel(t *testing.T) {
	k := NewKeys("p", nil, fixedKeys{"k1"}, true)
	err := DoWithKeysFor(k, "p", "m1", noEmit, func(string) error {
		return &Error{RateLimited: true, Retryable: true}
	})
	if err == nil {
		t.Fatal("the limit must be reported")
	}
	if _, ok := k.GetFor("m1"); ok {
		t.Fatal("the key must rest for m1")
	}
	if _, ok := k.GetFor("m2"); !ok {
		t.Fatal("another model of the provider must still be able to use the key")
	}
	if k.Available() != 1 {
		t.Fatal("a limit on one model does not take the key away from the provider")
	}
}

func TestNoCreditPausesTheWholeKey(t *testing.T) {
	k := NewKeys("p", nil, fixedKeys{"k1"}, true)
	_ = DoWithKeysFor(k, "p", "m1", noEmit, func(string) error {
		return &Error{Billing: true, Retryable: true}
	})
	if _, ok := k.GetFor("m2"); ok {
		t.Fatal("no credit: no model can use the key")
	}
	if !k.Exhausted() {
		t.Fatal("the provider must count as exhausted")
	}
}

func TestUnauthorizedKeySwitchesToNextKey(t *testing.T) {
	k := NewKeys("p", nil, fixedKeys{"bad", "good"}, true)
	var tried []string
	err := DoWithKeysFor(k, "p", "m1", noEmit, func(key string) error {
		tried = append(tried, key)
		if key == "bad" {
			return &Error{Provider: "p", Status: http.StatusUnauthorized, Auth: true, Retryable: true, Msg: "invalid key"}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected second key to succeed, got %v", err)
	}
	if len(tried) != 2 || tried[0] != "bad" || tried[1] != "good" {
		t.Fatalf("unexpected key order: %#v", tried)
	}
}

func TestAllUnauthorizedKeysReturnLastAuthError(t *testing.T) {
	k := NewKeys("p", nil, fixedKeys{"bad1", "bad2"}, true)
	calls := 0
	err := DoWithKeysFor(k, "p", "m1", noEmit, func(key string) error {
		calls++
		return &Error{Provider: "p", Status: http.StatusUnauthorized, Auth: true, Retryable: true, Msg: "invalid " + key}
	})
	if err == nil || calls != 2 {
		t.Fatalf("expected both keys to be tried and final error returned; calls=%d err=%v", calls, err)
	}
	if got := err.Error(); got == "" || got[len(got)-len("invalid bad2"):] != "invalid bad2" {
		t.Fatalf("expected last concrete auth error, got %q", got)
	}
}

func TestForbiddenKeyIsPausedOnlyForThatModel(t *testing.T) {
	k := NewKeys("p", nil, fixedKeys{"k1", "k2"}, true)
	var tried []string
	err := DoWithKeysFor(k, "p", "m1", noEmit, func(key string) error {
		tried = append(tried, key)
		if key == "k1" {
			return &Error{Provider: "p", Status: http.StatusForbidden, Auth: true, Retryable: true, Msg: "model access denied"}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected second key to succeed, got %v", err)
	}
	if len(tried) != 2 || tried[1] != "k2" {
		t.Fatalf("expected fallback to second key, got %#v", tried)
	}
	if _, ok := k.GetFor("m2"); !ok {
		t.Fatal("403 for one model must not disable the key for other models")
	}
}

func TestServerErrorDoesNotRotateKeys(t *testing.T) {
	k := NewKeys("p", nil, fixedKeys{"k1", "k2"}, true)
	calls := 0
	err := DoWithKeysFor(k, "p", "m1", noEmit, func(key string) error {
		calls++
		return &Error{Provider: "p", Status: http.StatusInternalServerError, Retryable: true, Msg: "upstream failure"}
	})
	if err == nil || calls != 1 {
		t.Fatalf("server error should be returned without key rotation; calls=%d err=%v", calls, err)
	}
}

// A local provider has no keys and needs none: the request must still be sent, once.
func TestKeylessProviderIsStillAsked(t *testing.T) {
	k := NewKeys("local", nil, fixedKeys{}, false)
	calls := 0
	err := DoWithKeysFor(k, "local", "m", noEmit, func(key string) error {
		calls++
		if key != "" {
			t.Errorf("a keyless provider gets an empty key, got %q", key)
		}
		return nil
	})
	if err != nil || calls != 1 {
		t.Fatalf("err=%v calls=%d, want one call", err, calls)
	}
}

// A provider that needs a key and has none reports it and sends nothing.
func TestMissingKeyIsReportedWithoutARequest(t *testing.T) {
	k := NewKeys("cloud", nil, fixedKeys{}, true)
	calls := 0
	err := DoWithKeysFor(k, "cloud", "m", noEmit, func(string) error {
		calls++
		return nil
	})
	pe, ok := err.(*Error)
	if !ok || !pe.NoKey || calls != 0 {
		t.Fatalf("err=%v calls=%d, want a NoKey error and no request", err, calls)
	}
}
