package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"relay/internal/provider"
)

// askUser lets the model pause and ask the user a structured clarification question.
// The UI owns the interaction; this tool's Run method is never used directly.
type askUser struct{}

func (t *askUser) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name:        "ask_user",
		Description: "Ask the user a short clarification question when a decision or missing detail blocks the task. Provide 2-6 concise options. Do not use for information you can safely infer or discover yourself.",
		Schema: schema(map[string]any{
			"question":    prop("string", "One concise question for the user."),
			"options":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 2, "maxItems": 6},
			"allow_other": prop("boolean", "Whether the user may type a custom answer."),
		}, "question", "options"),
	}
}
func (t *askUser) NeedsApproval() bool { return false }
func (t *askUser) Describe(raw json.RawMessage) string {
	var v struct {
		Question string `json:"question"`
	}
	_ = json.Unmarshal(raw, &v)
	return strings.TrimSpace(v.Question)
}
func (t *askUser) Run(context.Context, json.RawMessage) (string, error) {
	return "", fmt.Errorf("ask_user must be handled by Relay's interactive question interface")
}
