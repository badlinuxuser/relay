package provider

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	keyCooldown     = 2 * time.Minute  // after a rate limit
	billingCooldown = 10 * time.Minute // no credit: it will not fix itself in a minute
	authCooldown    = 10 * time.Minute // invalid/revoked key; avoid retrying it on every request
)

// Source поставляет сохранённые ключи провайдера (хранилище ключей).
type Source interface {
	Values(provider string) []string
}

// Keys управляет ключами одного провайдера: сохранённые в хранилище плюс
// (необязательно) переменные окружения из конфигурации. Ключ, упёршийся в лимит,
// отдыхает keyCooldown, пока используется следующий.
type Keys struct {
	name     string
	envs     []string
	src      Source
	needsKey bool

	mu    sync.Mutex
	until map[string]time.Time
	last  string
}

func NewKeys(name string, envs []string, src Source, needsKey bool) *Keys {
	return &Keys{name: name, envs: envs, src: src, needsKey: needsKey, until: map[string]time.Time{}}
}

func (k *Keys) list() []string {
	var out []string
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	if k.src != nil {
		for _, v := range k.src.Values(k.name) {
			add(v)
		}
	}
	for _, e := range k.envs {
		add(os.Getenv(e))
	}
	return out
}

func (k *Keys) NeedsKey() bool { return k.needsKey }

func (k *Keys) Count() int { return len(k.list()) }

// Available возвращает число ключей, которые сейчас не на паузе.
func (k *Keys) Available() int {
	list := k.list()
	k.mu.Lock()
	defer k.mu.Unlock()
	n := 0
	now := time.Now()
	for _, v := range list {
		if !now.Before(k.until[v]) {
			n++
		}
	}
	return n
}

// Get returns a key for a request that is not tied to a model (see GetFor).
func (k *Keys) Get() (string, bool) { return k.GetFor("") }

// GetFor возвращает ключ для запроса к модели. Для локального провайдера без ключей
// возвращает пустую строку и ok = true. Пока ключ не упёрся в лимит, используется один и
// тот же. Ключ, который отдыхает целиком (нет кредита) или только для этой модели
// (лимит запросов), пропускается.
func (k *Keys) GetFor(model string) (string, bool) {
	list := k.list()
	if len(list) == 0 {
		return "", !k.needsKey
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	start := 0
	for i, v := range list {
		if v == k.last {
			start = i
			break
		}
	}
	now := time.Now()
	for off := 0; off < len(list); off++ {
		v := list[(start+off)%len(list)]
		if now.Before(k.until[v]) {
			continue
		}
		if model != "" && now.Before(k.until[modelKey(v, model)]) {
			continue
		}
		k.last = v
		return v, true
	}
	return "", false
}

// modelKey names the pause of one key for one model.
func modelKey(key, model string) string { return key + "\x00" + model }

// All returns every key (saved ones first, then from environment variables),
// including those resting after a rate limit. Used for requests that are not
// chats, such as listing models.
func (k *Keys) All() []string { return k.list() }

func (k *Keys) Cooldown(key string) { k.restFor(key, keyCooldown) }

// restModel pauses a key for one model only: a rate limit is normally counted per model,
// so the key still works for the provider's other models.
func (k *Keys) restModel(key, model string, d time.Duration) {
	k.restFor(modelKey(key, model), d)
}

func (k *Keys) restFor(key string, d time.Duration) {
	k.mu.Lock()
	k.until[key] = time.Now().Add(d)
	k.mu.Unlock()
}

// Exhausted: the provider has keys, but none can be used right now.
func (k *Keys) Exhausted() bool { return k.Count() > 0 && k.Available() == 0 }

// DoWithKeys is DoWithKeysFor for a request that is not tied to a model.
func DoWithKeys(k *Keys, name string, emit func(Event) error, attempt func(key string) error) error {
	return DoWithKeysFor(k, name, "", emit, attempt)
}

// DoWithKeysFor выполняет запрос с последовательной ротацией ключей.
// 429 действует для конкретной модели; billing и 401 — для всего ключа;
// 403 обычно означает отсутствие доступа к конкретной модели, поэтому
// такой ключ временно пропускается только для неё.
func DoWithKeysFor(k *Keys, name, model string, emit func(Event) error, attempt func(key string) error) error {
	tried := 0
	total := k.Count()
	// A provider with no keys is still asked once: a local server needs none, and a provider that
	// needs a key gets the "no key" error below. (The loop used to run `total` times, so with
	// zero keys the request was never sent at all.)
	limit := max(total, 1)
	var lastErr error
	for tried < limit {
		key, ok := k.GetFor(model)
		if !ok {
			if lastErr != nil {
				return lastErr
			}
			if total == 0 {
				return &Error{Provider: name, NoKey: true, Retryable: true,
					Msg: "no API key for " + name + ". Add one: run `relay keys`"}
			}
			return &Error{Provider: name, RateLimited: true, Retryable: true,
				Msg: "no key can be used right now (rate limit, authentication cooldown or no credit on every key); try later or add another key"}
		}
		err := attempt(key)
		if err == nil {
			return nil
		}
		var pe *Error
		if !errors.As(err, &pe) || !(pe.RateLimited || pe.Billing || pe.Auth) {
			return err
		}

		lastErr = err
		switch {
		case pe.Billing:
			k.restFor(key, billingCooldown)
		case pe.Auth && pe.Status == http.StatusUnauthorized:
			k.restFor(key, authCooldown)
		case pe.Auth && model != "":
			// A 403 can be model/entitlement-specific, not a globally invalid key.
			k.restModel(key, model, authCooldown)
		case pe.Auth:
			k.restFor(key, authCooldown)
		case model != "":
			k.restModel(key, model, keyCooldown)
		default:
			k.Cooldown(key)
		}
		tried++
		if tried < total {
			_ = emit(Event{Kind: EvNotice, Tag: "key_switch",
				Text: fmt.Sprintf("%s: key %d/%d was rejected (HTTP %d); trying the next key", name, tried, total, pe.Status)})
		}
	}
	return lastErr
}

// httpError превращает неуспешный HTTP-ответ в *Error.
func classifyError(name string, status int, msg string) *Error {
	low := strings.ToLower(msg)
	e := &Error{Provider: name, Status: status,
		Msg: fmt.Sprintf("HTTP %d: %s", status, msg)}
	if status == 0 || status == http.StatusOK {
		e.Msg = msg
	}
	// A model context-window overflow cannot be fixed by changing API keys.
	contextOverflow := strings.Contains(low, "context length") ||
		strings.Contains(low, "maximum context") ||
		strings.Contains(low, "too many tokens") ||
		strings.Contains(low, "prompt is too long") ||
		strings.Contains(low, "input is too long")
	e.Billing = !contextOverflow && (status == 402 ||
		strings.Contains(low, "credit balance") ||
		strings.Contains(low, "insufficient") ||
		strings.Contains(low, "billing") ||
		strings.Contains(low, "not included in your") ||
		strings.Contains(low, "requires more credits") ||
		strings.Contains(low, "key limit exceeded") ||
		strings.Contains(low, "key_limit_exceeded") ||
		strings.Contains(low, "key's limit") ||
		strings.Contains(low, "spending limit") ||
		strings.Contains(low, "monthly limit") ||
		strings.Contains(low, "usage limit") ||
		strings.Contains(low, "limit has been reached"))
	e.RateLimited = !e.Billing && (status == http.StatusTooManyRequests ||
		strings.Contains(low, "rate limit") ||
		strings.Contains(low, "rate_limit") ||
		strings.Contains(low, "quota exceeded"))
	e.Auth = status == http.StatusUnauthorized || status == http.StatusForbidden
	e.Retryable = e.RateLimited || e.Billing || e.Auth
	return e
}

// httpError converts an unsuccessful HTTP response into a classified provider error.
func httpError(name string, resp *http.Response) *Error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return classifyError(name, resp.StatusCode, strings.TrimSpace(string(b)))
}
