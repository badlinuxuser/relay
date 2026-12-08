// Package provider содержит единый интерфейс к LLM-бэкендам и два адаптера:
// openai (все OpenAI-совместимые серверы) и anthropic.
package provider

import (
	"context"
	"encoding/json"
	"fmt"
)

// ToolCall это вызов инструмента, запрошенный моделью. Args это JSON-строка.
type ToolCall struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Args string `json:"args"`
	// Extra is provider-specific data that must go back with the call as it came
	// (Gemini's thought_signature lives here).
	Extra json.RawMessage `json:"extra,omitempty"`
}

// Message это сообщение диалога во внутреннем формате.
// Role: system | user | assistant | tool.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
}

type Request struct {
	Model       string
	Messages    []Message
	Tools       []ToolSpec
	MaxTokens   int
	Temperature *float64
	// Effort is how deeply the model should reason: "low", "medium" or "high" ("minimal" and "none"
	// are passed as they are). Empty: the model's own default. The OpenAI adapter sends it as
	// reasoning_effort and stops sending it to a model that refuses the setting. The Anthropic
	// adapter does not use it: extended thinking needs the thinking blocks of every earlier turn
	// sent back with their signatures, which Relay does not keep.
	Effort string
}

type Usage struct {
	In  int
	Out int
}

type EventKind int

const (
	EvText     EventKind = iota // Text
	EvToolCall                  // Call
	EvUsage                     // Usage
	EvModel                     // Text = id модели, начавшей ответ
	EvNotice                    // Text, Tag
	EvThinking                  // Text = a piece of the model's reasoning (not part of the answer)
	EvFinish                    // Text = why the model stopped; "length": the output limit cut the answer off
)

// InternalPrefix starts the text of a message that Relay adds to the conversation for the model
// ("continue", "the step budget is used up"). Such a message is not shown to the user.
const InternalPrefix = "[relay] "

type Event struct {
	Kind  EventKind
	Text  string
	Call  *ToolCall
	Usage Usage
	Cost  float64
	Tag   string // для EvNotice: fallback | rate_limit | key_switch
}

// Error это ошибка провайдера с классификацией для роутера.
type Error struct {
	Provider    string
	Status      int
	Msg         string
	RateLimited bool // 429, исчерпана квота
	Billing     bool // no credit / balance / plan does not include the model (402, "credit balance")
	Auth        bool // the key is wrong or has no access (401, 403)
	Retryable   bool // имеет смысл попробовать другой ключ или модель
	NoKey       bool // для провайдера не задан ни один ключ
}

func (e *Error) Error() string {
	if e.Provider == "" {
		return e.Msg
	}
	return fmt.Sprintf("%s: %s", e.Provider, e.Msg)
}

// Client это один бэкенд. Stream блокируется до конца ответа и вызывает emit
// для каждого события; если emit вернул ошибку, поток прерывается.
type Client interface {
	Name() string
	Stream(ctx context.Context, req Request, emit func(Event) error) error
}
