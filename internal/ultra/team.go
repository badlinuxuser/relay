package ultra

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"relay/internal/proto"
	"relay/internal/provider"
)

// Limits bound everything the team may do in one request. All of them are enforced for the
// whole team together, not per model.
type Limits struct {
	MaxDelegations  int           // calls to members in one request
	MaxParallel     int           // members working at the same moment
	MaxTokens       int           // in + out tokens of all members together
	MaxCostUSD      float64       // 0: no limit. Only the cost that is known counts (models with a price)
	Timeout         time.Duration // the whole request
	MaxContextChars int           // what the leader may send to a member in one call
	MaxResultChars  int           // what comes back from a member
	MaxOutputTokens int           // the answer of one member
	// MaxRetries is how many extra times a member is called again after a non-critical
	// failure (a bad connection, a provider hiccup) before it counts as down. 0: no retry.
	MaxRetries int
	// RetryBackoff is the wait before the first retry; it grows a little with each one.
	RetryBackoff time.Duration
}

// DefaultLimits are the limits used when config.toml says nothing.
func DefaultLimits() Limits {
	return Limits{
		MaxDelegations: 12, MaxParallel: 3, MaxTokens: 400000, MaxCostUSD: 5,
		Timeout: 20 * time.Minute, MaxContextChars: 24000, MaxResultChars: 12000, MaxOutputTokens: 4096,
		MaxRetries: 2, RetryBackoff: 2 * time.Second,
	}
}

// transient reports whether err is worth trying again with the same member: a bad connection,
// a timeout, a provider hiccup ("overloaded"). It is false for anything that will not go away by
// itself — a rate limit, a missing key, a billing problem, a bad key — so Ultra-Coding stops at
// once for those instead of burning the budget on retries that cannot succeed.
func transient(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var pe *provider.Error
	if !errors.As(err, &pe) {
		return false // an error with no classification (e.g. "the model sent no answer") is not retried
	}
	if pe.RateLimited || pe.NoKey || pe.Auth || pe.Billing {
		return false // critical: stop the whole request, do not spend retries on it
	}
	return pe.Retryable
}

// retryWait grows the wait a little with each attempt (1x, 1.6x, 2.2x, ...), capped at 30s.
func retryWait(base time.Duration, attempt int) time.Duration {
	if base <= 0 {
		base = 2 * time.Second
	}
	w := time.Duration(float64(base) * (1 + float64(attempt-1)*0.6))
	if maxWait := 30 * time.Second; w > maxWait {
		w = maxWait
	}
	return w
}

// CallResult is the answer of one member.
type CallResult struct {
	Text    string
	In, Out int
	Cost    float64 // 0 when the price is not known
}

// Caller asks one model. The server implements it with the router.
type Caller func(ctx context.Context, modelID, system, user string) (CallResult, error)

// State is what the team knows about one member during the request.
type State struct {
	Calls, Successes, Failures int
	Down                       bool // any failed or unavailable response stops this request
	In, Out                    int
	Cost                       float64
	LastError                  string
}

// Usage is the total of the team, for the final report.
type Usage struct {
	Delegations int
	In, Out     int
	Cost        float64
	BudgetHit   string // which limit stopped the work, "" if none
	Failed      int    // members that went down
}

// Team runs the members. The leader uses it through tools (see tools.go).
type Team struct {
	Leader       string
	Members      []Member
	Limits       Limits
	Call         Caller
	MemberPrompt string // template with {{role}} and {{model}}; empty: DefaultMemberPrompt
	// Emit shows progress in the conversation (may be nil). OnUsage adds the usage of a member to
	// the session; it is called one at a time.
	Emit       func(proto.Event)
	OnUsage    func(model string, in, out int, cost float64)
	OnActivity func(kind, model, detail string)

	mu    sync.Mutex
	state map[string]*State
	usage Usage

	nudges int // how many times the leader was reminded to use the team
}

// NewTeam makes a team for one request.
func NewTeam(leader string, members []Member, lim Limits, call Caller) *Team {
	return &Team{Leader: leader, Members: members, Limits: lim, Call: call,
		state: map[string]*State{}}
}

func (t *Team) emit(kind, text string) {
	if t.Emit != nil {
		t.Emit(proto.Event{Type: "notice", Kind: "team", Text: kind + ": " + text})
	}
}

// Status is a short line for the progress display: "Working · a, b".
func (t *Team) Status(s string) { t.emit("Status", s) }

// find resolves "model-id", a unique prefix of it, or "2" (the number in the roster).
func (t *Team) find(ref string) (Member, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Member{}, errors.New("member is required")
	}
	if ref == t.Leader {
		return Member{}, errors.New("the leader is the coordinator, not a team member; assign this task to a selected member")
	}
	var match []Member
	for i, m := range t.Members {
		if m.ID == ref || ref == fmt.Sprint(i+1) {
			return m, nil
		}
		if strings.HasPrefix(strings.ToLower(m.ID), strings.ToLower(ref)) {
			match = append(match, m)
		}
	}
	if len(match) == 1 {
		return match[0], nil
	}
	return Member{}, fmt.Errorf("no such member %q (see team_roster)", ref)
}

func (t *Team) st(id string) *State {
	s := t.state[id]
	if s == nil {
		s = &State{}
		t.state[id] = s
	}
	return s
}

// reserve checks every limit before a call starts.
func (t *Team) reserve(ctx context.Context, m Member) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s := t.st(m.ID); s.Down {
		return fmt.Errorf("member %s is not available any more (%s)", m.ID, s.LastError)
	}
	lim := t.Limits
	switch {
	case lim.MaxDelegations > 0 && t.usage.Delegations >= lim.MaxDelegations:
		t.usage.BudgetHit = fmt.Sprintf("the limit of %d delegations", lim.MaxDelegations)
	case lim.MaxTokens > 0 && t.usage.In+t.usage.Out >= lim.MaxTokens:
		t.usage.BudgetHit = fmt.Sprintf("the limit of %d tokens for the team", lim.MaxTokens)
	case lim.MaxCostUSD > 0 && t.usage.Cost >= lim.MaxCostUSD:
		t.usage.BudgetHit = fmt.Sprintf("the spending limit of $%.2f for the team", lim.MaxCostUSD)
	}
	if t.usage.BudgetHit != "" {
		return fmt.Errorf("the team budget is used up: %s. Ultra-Coding is stopping; the leader must not replace the team", t.usage.BudgetHit)
	}
	t.usage.Delegations++
	return nil
}

func clip(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	cut := s[:n]
	for len(cut) > 0 && !utf8.ValidString(cut) { // do not cut a character in half
		cut = cut[:len(cut)-1]
	}
	return cut + "\n[cut: the text was longer than the limit]"
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n] + "…"
	}
	return s
}

// Delegate gives one task to one member and returns its answer. role is what the leader wants
// the member to be for this task ("code review", "tests"); it may be empty.
func (t *Team) Delegate(ctx context.Context, ref, role, task, extra string) (string, error) {
	m, err := t.find(ref)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(task) == "" {
		return "", errors.New("task is required")
	}
	if err := t.reserve(ctx, m); err != nil {
		return "", err
	}

	system := renderMemberPrompt(t.MemberPrompt, m.ID, role)
	if t.OnActivity != nil {
		t.OnActivity("call", m.ID, short(task, 180))
	}
	user := clip(strings.TrimSpace(task), t.Limits.MaxContextChars)
	if strings.TrimSpace(extra) != "" {
		user += "\n\n## Context from the leader\n" + clip(strings.TrimSpace(extra), t.Limits.MaxContextChars)
	}
	cctx := ctx
	if t.Limits.Timeout > 0 {
		var cancel context.CancelFunc
		cctx, cancel = context.WithTimeout(ctx, t.Limits.Timeout)
		defer cancel()
	}

	attempts := 1 + max(0, t.Limits.MaxRetries)
	var res CallResult
	for attempt := 1; attempt <= attempts; attempt++ {
		res, err = t.Call(cctx, m.ID, system, user)
		if err == nil && strings.TrimSpace(res.Text) == "" {
			err = errors.New("the model sent no answer")
		}
		if err == nil && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(res.Text)), "UNABLE:") {
			err = fmt.Errorf("the member reported that it could not complete the task: %s", short(res.Text, 180))
		}
		if err == nil || attempt >= attempts || ctx.Err() != nil || !transient(err) {
			break
		}
		// A connection hiccup or a provider overload is not the member's fault and is not a
		// reason to stop Ultra-Coding: wait a little and try the same member again. A rate
		// limit, a missing key or an auth problem is not retried (see transient): it falls
		// through and the member goes down below, as before.
		wait := retryWait(t.Limits.RetryBackoff, attempt)
		if t.OnActivity != nil {
			t.OnActivity("retry", m.ID, fmt.Sprintf("Connection hiccup (%s); retrying in %s (attempt %d of %d)",
				shortErr(err), wait.Round(time.Second), attempt+1, attempts))
		}
		select {
		case <-time.After(wait):
		case <-cctx.Done():
			err = cctx.Err()
		}
	}

	t.record(m, res, err)
	if t.OnActivity != nil {
		if err != nil {
			t.OnActivity("failed", m.ID, shortErr(err))
		} else {
			t.OnActivity("result", m.ID, "Ответ получен · "+short(res.Text, 180))
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("member %s did not return a usable answer: %s. The whole Ultra-Coding request must stop; do not reassign this work and do not let the leader replace the member", m.ID, shortErr(err))
	}
	return clip(strings.TrimSpace(res.Text), t.Limits.MaxResultChars), nil
}

func shortErr(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

func (t *Team) record(m Member, res CallResult, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.st(m.ID)
	s.Calls++
	s.In += res.In
	s.Out += res.Out
	s.Cost += res.Cost
	t.usage.In += res.In
	t.usage.Out += res.Out
	t.usage.Cost += res.Cost
	if res.In > 0 || res.Out > 0 || res.Cost > 0 {
		if t.OnUsage != nil {
			t.OnUsage(m.ID, res.In, res.Out, res.Cost)
		}
	}
	if err == nil && strings.TrimSpace(res.Text) == "" {
		err = errors.New("the model sent no answer")
	}
	if err == nil {
		s.Successes++
		s.Failures = 0
		return
	}
	if errors.Is(err, context.Canceled) {
		return // a sibling or the user cancelled this call; it is not a member failure
	}
	s.Failures++
	s.LastError = shortErr(err)
	if !s.Down {
		s.Down = true
		t.usage.Failed++
	}
}

// MissingMembers returns selected members that have not yet returned a successful result.
func (t *Team) MissingMembers() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var missing []string
	for _, m := range t.Members {
		s := t.st(m.ID)
		if s.Successes == 0 {
			missing = append(missing, m.ID)
		}
	}
	return missing
}

// Nudge reminds the leader to use every selected member before producing a final answer.
// A member counts only after returning a usable result; merely issuing a CALL is not enough.
// The leader may explain that a member has no meaningful independent work, but the run will
// then be reported as partial rather than silently claiming that the whole team completed it.
func (t *Team) Nudge() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.Members) == 0 || t.nudges >= 2 {
		return ""
	}
	var missing []string
	for _, m := range t.Members {
		if t.st(m.ID).Successes == 0 {
			missing = append(missing, m.ID)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	t.nudges++
	if t.nudges == 1 {
		if t.usage.Delegations == 0 {
			return fmt.Sprintf("Do not answer the user yet. The user selected %d team members. Make a short internal plan and assign substantive work to every selected member using team_delegate or team_delegate_parallel. You are only the planner, reviewer and final integrator; do not perform their deliverables yourself.", len(t.Members))
		}
		return "Before the final answer, assign a meaningful independent task to each member who has not yet returned a successful result: " + strings.Join(missing, ", ") + ". Use team_delegate or team_delegate_parallel. Do not invent busywork; if a member genuinely has no useful independent task, explain that limitation explicitly in your final response."
	}
	return "Team coverage is still incomplete. Missing successful results from: " + strings.Join(missing, ", ") + ". Do not claim that all selected models participated. If their work cannot be usefully separated, explain why clearly; the run will be marked partially completed."
}

// Usage returns the totals so far.
func (t *Team) Usage() Usage {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.usage
}

// Roster describes the team for the leader.
func (t *Team) Roster() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "Leader: %s (you).\n", t.Leader)
	if len(t.Members) == 0 {
		b.WriteString("There are no team members: Ultra-Coding cannot proceed without the selected team.\n")
		return b.String()
	}
	for i, m := range t.Members {
		s := t.st(m.ID)
		status := "available"
		if s.Down {
			status = "failed: " + s.LastError
		}
		fmt.Fprintf(&b, "%d. %s · %s · %s · calls: %d\n", i+1, m.ID, m.CostClass(), status, s.Calls)
	}
	u := t.usage
	fmt.Fprintf(&b, "Used so far: %d delegations of %d, %d tokens of %d.\n", u.Delegations, t.Limits.MaxDelegations, u.In+u.Out, t.Limits.MaxTokens)
	return b.String()
}

// Report is the closing line of the request: what the team did and whether it finished.
func (t *Team) Report(stopped bool) (status, text string) {
	u := t.Usage()
	var parts []string
	t.mu.Lock()
	missing := 0
	for _, m := range t.Members {
		s := t.st(m.ID)
		part := fmt.Sprintf("%s: %d calls, %d successful, %d in / %d out tokens", m.ID, s.Calls, s.Successes, s.In, s.Out)
		switch {
		case s.Down && s.LastError != "":
			part += " · failed: " + s.LastError
		case s.Successes == 0 && s.Calls == 0:
			part += " · not assigned"
			missing++
		case s.Successes == 0:
			part += " · no successful result"
			missing++
		}
		parts = append(parts, part)
	}
	t.mu.Unlock()
	unused := len(t.Members) > 0 && missing > 0
	switch {
	case stopped:
		status = "Stopped"
	case u.BudgetHit != "" || u.Failed > 0 || unused:
		status = "Partially completed"
	default:
		status = "Completed"
	}
	text = fmt.Sprintf("%d delegations, %d tokens", u.Delegations, u.In+u.Out)
	if u.Cost > 0 {
		text += fmt.Sprintf(", about $%.4f (only models with a price are counted)", u.Cost)
	}
	if len(parts) > 0 {
		text += ". " + strings.Join(parts, "; ")
	}
	if u.BudgetHit != "" {
		text += ". Stopped by " + u.BudgetHit
	}
	if u.Failed > 0 {
		text += fmt.Sprintf(". %d member(s) went down", u.Failed)
	}
	if unused {
		text += fmt.Sprintf(". %d selected member(s) did not return a successful result; team coverage is incomplete", missing)
	}
	return status, text
}
