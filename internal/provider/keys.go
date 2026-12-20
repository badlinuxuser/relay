package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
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
		rest := rateLimitRest(pe)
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
			k.restModel(key, model, rest)
		default:
			k.restFor(key, rest)
		}
		tried++
		if tried < total {
			_ = emit(Event{Kind: EvNotice, Tag: "key_switch",
				Text: fmt.Sprintf("%s: key %d/%d was rejected (HTTP %d); trying the next key", name, tried, total, pe.Status)})
		}
	}
	return lastErr
}

// rateLimitRest is how long a key rests after a rate limit: as long as the provider asked (Retry-After,
// Gemini's retryDelay) and a second more, not less than 5 seconds; a daily quota rests for half an hour,
// and without any hint it is the default of two minutes.
func rateLimitRest(pe *Error) time.Duration {
	switch {
	case pe.RetryAfter > 0:
		return min(max(pe.RetryAfter+time.Second, 5*time.Second), 30*time.Minute)
	case pe.DailyLimit:
		return 30 * time.Minute
	}
	return keyCooldown
}

// classifyError turns the status and the message of a failed answer into an *Error.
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
		strings.Contains(low, "input is too long") ||
		strings.Contains(low, "context window") ||
		strings.Contains(low, "context_length_exceeded") ||
		strings.Contains(low, "exceeds the context")
	e.ContextOverflow = contextOverflow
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
	e.DailyLimit = e.RateLimited && (strings.Contains(low, "perday") || strings.Contains(low, "per day") ||
		strings.Contains(low, "daily") || strings.Contains(low, "free-models-per-day"))
	// A failure on the provider's side that passes by itself: the server is overloaded or down (500, 502,
	// 503, 504, 529, Gemini's "high demand"), or the request timed out. Not for a client mistake (400...).
	e.Transient = !e.RateLimited && !e.Billing && !e.Auth && !contextOverflow &&
		(status >= 500 || status == http.StatusRequestTimeout || status == 425 ||
			((status == 0 || status == http.StatusOK) && overloadedText(low)))
	e.Retryable = e.RateLimited || e.Billing || e.Auth || e.Transient
	return e
}

// overloadedText recognises the words providers use for "try again in a moment".
func overloadedText(low string) bool {
	for _, w := range []string{"overloaded", "high demand", "unavailable", "try again later", "temporarily",
		"internal error", "internal server error", "bad gateway", "gateway timeout", "timed out", "timeout",
		"capacity", "busy", "connection reset", "unexpected eof"} {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// httpError converts an unsuccessful HTTP response into a classified provider error.
func httpError(name string, resp *http.Response) *Error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	body := strings.TrimSpace(string(b))
	e := classifyError(name, resp.StatusCode, errorText(body))
	e.RetryAfter = retryAfterOf(resp.Header.Get("Retry-After"), body)
	return e
}

var (
	retryDelayJSON = regexp.MustCompile(`"retryDelay"\s*:\s*"([0-9.]+)s"`)
	retryInText    = regexp.MustCompile(`(?i)retry (?:in|after) ([0-9.]+) ?s`)
)

// retryAfterOf reads how long the provider asks to wait: the Retry-After header (seconds or a date) or the
// text of the body (Gemini: "retryDelay": "34s", "Please retry in 34.08s").
func retryAfterOf(header, body string) time.Duration {
	if h := strings.TrimSpace(header); h != "" {
		if n, err := strconv.ParseFloat(h, 64); err == nil && n >= 0 {
			return time.Duration(n * float64(time.Second))
		}
		if t, err := http.ParseTime(h); err == nil {
			if d := time.Until(t); d > 0 {
				return d
			}
		}
	}
	for _, re := range []*regexp.Regexp{retryDelayJSON, retryInText} {
		if m := re.FindStringSubmatch(body); m != nil {
			if n, err := strconv.ParseFloat(m[1], 64); err == nil && n >= 0 {
				return time.Duration(n * float64(time.Second))
			}
		}
	}
	return 0
}

// errorText takes the message out of the body of an error answer: {"error":{"message":...}} (OpenAI and
// most others, also OpenRouter with the provider's own text in metadata.raw), {"error":"..."} (Ollama),
// {"message":"..."}. The client that asked sees this text, so it should be the reason and not a pile of JSON.
// A body that is not JSON is returned as it is.
func errorText(body string) string {
	if body != "" && body[0] == '[' { // Gemini answers [{"error": {...}}]
		var list []json.RawMessage
		if json.Unmarshal([]byte(body), &list) == nil && len(list) > 0 {
			return errorText(strings.TrimSpace(string(list[0])))
		}
	}
	if body == "" || body[0] != '{' {
		return clip(body, 800)
	}
	var v struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal([]byte(body), &v) != nil {
		return clip(body, 800)
	}
	if len(v.Error) > 0 {
		var plain string
		if json.Unmarshal(v.Error, &plain) == nil && plain != "" {
			return clip(plain, 800)
		}
		var obj struct {
			Message  string `json:"message"`
			Metadata struct {
				Raw      json.RawMessage `json:"raw"`
				Provider string          `json:"provider_name"`
			} `json:"metadata"`
		}
		if json.Unmarshal(v.Error, &obj) == nil && obj.Message != "" {
			msg := obj.Message
			if raw := rawText(obj.Metadata.Raw); raw != "" {
				who := obj.Metadata.Provider
				if who == "" {
					who = "provider"
				}
				msg += " [" + who + ": " + clip(raw, 400) + "]"
			}
			return clip(msg, 900)
		}
	}
	if v.Message != "" {
		return clip(v.Message, 800)
	}
	return clip(body, 800)
}

// rawText is a JSON value as text: a string as it is, anything else compact.
func rawText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// codeStatus reads the "code" of an error that came inside a stream (OpenRouter and others answer 200
// and put the real status there: 429, 402, 502, ...). 0 when it is not an HTTP status.
func codeStatus(code any) int {
	n := 0
	switch v := code.(type) {
	case float64:
		n = int(v)
	case string:
		n, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if n >= 400 && n < 600 {
		return n
	}
	return 0
}
