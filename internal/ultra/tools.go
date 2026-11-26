package ultra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"relay/internal/provider"
	"relay/internal/tools"
)

// Task is one piece of work for a member.
type Task struct {
	Member  string `json:"member"`
	Role    string `json:"role"`
	Task    string `json:"task"`
	Context string `json:"context"`
}

// Outcome is what came back for a Task.
type Outcome struct {
	Member string
	Text   string
	Err    error
}

// DelegateMany runs tasks at the same time, at most Limits.MaxParallel of them, and returns the
// outcomes in the order of the tasks.
func (t *Team) DelegateMany(ctx context.Context, list []Task) []Outcome {
	out := make([]Outcome, len(list))
	par := t.Limits.MaxParallel
	if par <= 0 {
		par = 1
	}
	sem := make(chan struct{}, par)
	var wg sync.WaitGroup
	groupCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var failOnce sync.Once
	for i, tk := range list {
		wg.Add(1)
		go func(i int, tk Task) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-groupCtx.Done():
				out[i] = Outcome{Member: tk.Member, Err: groupCtx.Err()}
				return
			}
			defer func() { <-sem }()
			text, err := t.Delegate(groupCtx, tk.Member, tk.Role, tk.Task, tk.Context)
			out[i] = Outcome{Member: tk.Member, Text: text, Err: err}
			if err != nil && !errors.Is(err, context.Canceled) {
				failOnce.Do(cancel)
			}
		}(i, tk)
	}
	wg.Wait()
	return out
}

// Tools returns the tools of the Team Leader. They need no approval: the members were approved
// one by one, they cannot touch the computer, and the budget bounds their work.
func (t *Team) Tools() []tools.Tool {
	return []tools.Tool{&rosterTool{t}, &delegateTool{t}, &parallelTool{t}}
}

type rosterTool struct{ t *Team }

func (x *rosterTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{Name: "team_roster",
		Description: "Show your team: the members with their numbers, roles and state, and how much of the team budget is used.",
		Schema:      json.RawMessage(`{"type":"object","properties":{}}`)}
}
func (x *rosterTool) NeedsApproval() bool               { return false }
func (x *rosterTool) Describe(_ json.RawMessage) string { return "Show the team" }
func (x *rosterTool) Run(_ context.Context, _ json.RawMessage) (string, error) {
	return x.t.Roster(), nil
}

type delegateTool struct{ t *Team }

func (x *delegateTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{Name: "team_delegate",
		Description: "Give one task to one member and wait for its answer. The member cannot use tools or see the conversation: put everything it needs in task and context. If the member fails, returns no usable answer, or responds with the `UNABLE:` marker, the entire Ultra-Coding request stops; do not replace it or reassign its work.",
		Schema: json.RawMessage(`{"type":"object","properties":{
"member":{"type":"string","description":"The id of the member or its number from team_roster"},
"role":{"type":"string","description":"What the member should be for this task, for example code review or tests (optional)"},
"task":{"type":"string","description":"What the member must do, and in what form to answer"},
"context":{"type":"string","description":"The text the member needs: code, error messages, requirements. Keep it short and relevant"}},
"required":["member","task"]}`)}
}
func (x *delegateTool) NeedsApproval() bool { return false }
func (x *delegateTool) AbortOnError() bool  { return true }
func (x *delegateTool) Describe(args json.RawMessage) string {
	var a Task
	_ = json.Unmarshal(args, &a)
	return "Delegate to " + a.Member + ": " + short(a.Task, 80)
}
func (x *delegateTool) Run(ctx context.Context, args json.RawMessage) (string, error) {
	var a Task
	if err := json.Unmarshal(args, &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	return x.t.Delegate(ctx, a.Member, a.Role, a.Task, a.Context)
}

type parallelTool struct{ t *Team }

func (x *parallelTool) Spec() provider.ToolSpec {
	return provider.ToolSpec{Name: "team_delegate_parallel",
		Description: "Give independent tasks to several members at the same time and wait for all answers. If any member fails, returns no usable answer, or responds with the `UNABLE:` marker, cancel the remaining calls and stop the entire Ultra-Coding request; do not continue with fewer members.",
		Schema: json.RawMessage(`{"type":"object","properties":{"tasks":{"type":"array","items":{"type":"object","properties":{
"member":{"type":"string"},"role":{"type":"string"},"task":{"type":"string"},"context":{"type":"string"}},"required":["member","task"]}}},"required":["tasks"]}`)}
}
func (x *parallelTool) NeedsApproval() bool { return false }
func (x *parallelTool) AbortOnError() bool  { return true }
func (x *parallelTool) Describe(args json.RawMessage) string {
	var a struct{ Tasks []Task }
	_ = json.Unmarshal(args, &a)
	var names []string
	for _, tk := range a.Tasks {
		names = append(names, tk.Member)
	}
	return "Delegate in parallel to " + strings.Join(names, ", ")
}
func (x *parallelTool) Run(ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		Tasks []Task `json:"tasks"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if len(a.Tasks) == 0 {
		return "", fmt.Errorf("tasks is empty")
	}
	if len(a.Tasks) > 8 {
		return "", fmt.Errorf("at most 8 tasks at a time")
	}
	var b strings.Builder
	for i, o := range x.t.DelegateMany(ctx, a.Tasks) {
		if o.Err != nil {
			if errors.Is(o.Err, context.Canceled) && ctx.Err() == nil {
				continue // another member failed; this call was cancelled as part of fail-fast shutdown
			}
			return "", fmt.Errorf("Ultra-Coding stopped: %w", o.Err)
		}
		fmt.Fprintf(&b, "### %d. %s\n%s\n\n", i+1, o.Member, o.Text)
	}
	if strings.TrimSpace(b.String()) == "" {
		return "", fmt.Errorf("Ultra-Coding stopped: no team member returned a usable answer")
	}
	return strings.TrimSpace(b.String()), nil
}
