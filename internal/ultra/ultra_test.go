package ultra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"relay/internal/proto"
)

func TestCostClassNeverCallsAnUnpricedCloudModelFree(t *testing.T) {
	if (Candidate{Local: true}).CostClass() != CostFree {
		t.Error("a local model is free")
	}
	if (Candidate{PriceIn: 1}).CostClass() != CostPaid {
		t.Error("a model with a price is paid")
	}
	if (Candidate{Provider: "gemini"}).CostClass() != CostUnknown {
		t.Error("a cloud model without a price is unknown, not free")
	}
	if CostUnknown.String() != "price unknown" || CostFree.String() != "free" || CostPaid.String() != "paid" {
		t.Error("cost words")
	}
}

func TestTeamSizeLimits(t *testing.T) {
	if MinTeam != 2 || MaxTeam != 8 {
		t.Errorf("a team has 2 to 8 members besides the leader, got %d to %d", MinTeam, MaxTeam)
	}
}

func okCaller(in, out int) Caller {
	return func(ctx context.Context, id, system, user string) (CallResult, error) {
		return CallResult{Text: "answer of " + id, In: in, Out: out}, nil
	}
}

func oneMember() []Member {
	return []Member{{Candidate: Candidate{ID: "a/one"}}, {Candidate: Candidate{ID: "b/two", Local: true}}}
}

func TestDelegationBudgetIsEnforcedForTheWholeTeam(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxDelegations = 2
	tm := NewTeam("leader", oneMember(), lim, okCaller(10, 10))
	if _, err := tm.Delegate(context.Background(), "a/one", "", "task 1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := tm.Delegate(context.Background(), "b/two", "", "task 2", ""); err != nil {
		t.Fatal(err)
	}
	_, err := tm.Delegate(context.Background(), "a/one", "", "task 3", "")
	if err == nil || !strings.Contains(err.Error(), "budget") || tm.Usage().BudgetHit == "" {
		t.Fatalf("the third delegation must be refused: %v", err)
	}
	if st, text := tm.Report(false); st != "Partially completed" || !strings.Contains(text, "delegations") {
		t.Errorf("report = %q %q", st, text)
	}
}

func TestTokenAndSpendBudgets(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxTokens = 150
	tm := NewTeam("leader", oneMember(), lim, okCaller(100, 100))
	if _, err := tm.Delegate(context.Background(), "a/one", "", "one", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := tm.Delegate(context.Background(), "b/two", "", "two", ""); err == nil || !strings.Contains(tm.Usage().BudgetHit, "tokens") {
		t.Errorf("the token budget must stop the team: %v", err)
	}

	lim = DefaultLimits()
	lim.MaxCostUSD = 0.01
	paid := func(ctx context.Context, id, s, u string) (CallResult, error) {
		return CallResult{Text: "x", In: 1, Out: 1, Cost: 0.02}, nil
	}
	tm = NewTeam("leader", oneMember(), lim, paid)
	_, _ = tm.Delegate(context.Background(), "a/one", "", "one", "")
	if _, err := tm.Delegate(context.Background(), "a/one", "", "two", ""); err == nil || !strings.Contains(tm.Usage().BudgetHit, "spending") {
		t.Errorf("the spending limit must stop the team: %v", err)
	}
}

func TestFailingMemberGoesDownAndTheLeaderIsTold(t *testing.T) {
	bad := func(ctx context.Context, id, s, u string) (CallResult, error) { return CallResult{}, errors.New("boom") }
	tm := NewTeam("leader", oneMember(), DefaultLimits(), bad)
	for i := 0; i < 2; i++ {
		if _, err := tm.Delegate(context.Background(), "a/one", "", fmt.Sprint("task ", i), ""); err == nil || !strings.Contains(err.Error(), "failed") {
			t.Fatalf("a failure must come back as an error: %v", err)
		}
	}
	if _, err := tm.Delegate(context.Background(), "a/one", "", "again", ""); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Errorf("a member that failed twice is down: %v", err)
	}
	if !strings.Contains(tm.Roster(), "down") {
		t.Error("the roster shows the member is down")
	}
	if u := tm.Usage(); u.Failed != 1 {
		t.Errorf("failed = %d", u.Failed)
	}
}

func TestEmptyAnswerCountsAsAFailure(t *testing.T) {
	empty := func(ctx context.Context, id, s, u string) (CallResult, error) { return CallResult{Text: "  "}, nil }
	tm := NewTeam("leader", oneMember(), DefaultLimits(), empty)
	if _, err := tm.Delegate(context.Background(), "a/one", "", "x", ""); err != nil {
		t.Logf("first call: %v", err)
	}
	st := tm.state["a/one"]
	if st == nil || st.Failures != 1 {
		t.Errorf("an empty answer is a failure: %+v", st)
	}
}

func TestLeaderCannotBeGivenATask(t *testing.T) {
	tm := NewTeam("leader/m", oneMember(), DefaultLimits(), okCaller(1, 1))
	if _, err := tm.Delegate(context.Background(), "leader/m", "", "x", ""); err == nil {
		t.Error("the leader works itself")
	}
	if _, err := tm.Delegate(context.Background(), "nobody", "", "x", ""); err == nil {
		t.Error("unknown member")
	}
	if got, err := tm.Delegate(context.Background(), "2", "", "x", ""); err != nil || !strings.Contains(got, "b/two") {
		t.Errorf("a member can be named by number: %q %v", got, err)
	}
}

func TestParallelDelegationIsBounded(t *testing.T) {
	var cur, peak int32
	call := func(ctx context.Context, id, s, u string) (CallResult, error) {
		n := atomic.AddInt32(&cur, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return CallResult{Text: "ok " + id, In: 1, Out: 1}, nil
	}
	lim := DefaultLimits()
	lim.MaxParallel = 2
	tm := NewTeam("leader", oneMember(), lim, call)
	var list []Task
	for i := 0; i < 6; i++ {
		list = append(list, Task{Member: oneMember()[i%2].ID, Task: fmt.Sprint("t", i)})
	}
	out := tm.DelegateMany(context.Background(), list)
	if len(out) != 6 {
		t.Fatalf("outcomes = %d", len(out))
	}
	for i, o := range out {
		if o.Err != nil || o.Member != list[i].Member {
			t.Errorf("outcome %d = %+v", i, o)
		}
	}
	if peak > 2 {
		t.Errorf("%d members worked at once, the limit is 2", peak)
	}
}

func TestCancellationStopsTheCall(t *testing.T) {
	block := func(ctx context.Context, id, s, u string) (CallResult, error) {
		<-ctx.Done()
		return CallResult{}, ctx.Err()
	}
	tm := NewTeam("leader", oneMember(), DefaultLimits(), block)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := tm.Delegate(ctx, "a/one", "", "x", ""); done <- err }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the call did not stop")
	}
	if st, _ := tm.Report(true); st != "Stopped" {
		t.Errorf("status = %s", st)
	}
}

func TestUsageIsReportedAndContextIsBounded(t *testing.T) {
	var seen string
	call := func(ctx context.Context, id, system, user string) (CallResult, error) {
		seen = user
		return CallResult{Text: strings.Repeat("z", 50000), In: 5, Out: 7, Cost: 0.001}, nil
	}
	lim := DefaultLimits()
	lim.MaxContextChars = 100
	lim.MaxResultChars = 200
	tm := NewTeam("leader", oneMember(), lim, call)
	var in, out int
	tm.OnUsage = func(model string, i, o int, cost float64) { in += i; out += o }
	got, err := tm.Delegate(context.Background(), "a/one", "", strings.Repeat("q", 5000), strings.Repeat("c", 5000))
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) > 500 || len(got) > 300 {
		t.Errorf("sizes are not bounded: sent %d, got %d", len(seen), len(got))
	}
	if in != 5 || out != 7 {
		t.Errorf("usage callback: %d %d", in, out)
	}
}

func TestLeaderToolsAndPrompts(t *testing.T) {
	tm := NewTeam("leader", oneMember(), DefaultLimits(), okCaller(1, 1))
	names := map[string]bool{}
	for _, tl := range tm.Tools() {
		names[tl.Spec().Name] = true
		if tl.NeedsApproval() {
			t.Errorf("%s: members were approved one by one, the tools need no approval", tl.Spec().Name)
		}
		if !json.Valid(tl.Spec().Schema) {
			t.Errorf("%s has an invalid schema", tl.Spec().Name)
		}
	}
	for _, n := range []string{"team_roster", "team_delegate", "team_delegate_parallel"} {
		if !names[n] {
			t.Errorf("missing tool %s", n)
		}
	}
	p := LeaderPrompt("", tm)
	if !strings.Contains(p, "a/one") || strings.Contains(p, "{{") {
		t.Errorf("leader prompt not filled in: %q", p)
	}
	if mp := renderMemberPrompt("", "a/one", "testing"); !strings.Contains(mp, "a/one") || !strings.Contains(mp, "testing") || strings.Contains(mp, "{{") {
		t.Errorf("member prompt: %q", mp)
	}
}

func TestParallelToolFormatsErrors(t *testing.T) {
	tm := NewTeam("leader", oneMember(), DefaultLimits(), okCaller(1, 1))
	var par interface {
		Run(context.Context, json.RawMessage) (string, error)
	}
	for _, tl := range tm.Tools() {
		if tl.Spec().Name == "team_delegate_parallel" {
			par = tl
		}
	}
	out, err := par.Run(context.Background(), json.RawMessage(`{"tasks":[{"member":"a/one","task":"x"},{"member":"zzz","task":"y"}]}`))
	if err != nil || !strings.Contains(out, "answer of a/one") || !strings.Contains(out, "ERROR") {
		t.Errorf("out = %q err = %v", out, err)
	}
	if _, err := par.Run(context.Background(), json.RawMessage(`{"tasks":[]}`)); err == nil {
		t.Error("empty task list")
	}
}

func TestTheLeaderIsRemindedToUseTheTeam(t *testing.T) {
	tm := NewTeam("leader", oneMember(), DefaultLimits(), okCaller(1, 1))
	first := tm.Nudge()
	if first == "" || !strings.Contains(first, "team_delegate") || !strings.Contains(first, "2 models") {
		t.Fatalf("the first reminder: %q", first)
	}
	if second := tm.Nudge(); second == "" || second == first || !strings.Contains(second, "at least one member") {
		t.Errorf("the second reminder is stronger: %q", second)
	}
	if third := tm.Nudge(); third != "" {
		t.Errorf("a leader is reminded twice, not forever: %q", third)
	}
	if st, text := tm.Report(false); st != "Partially completed" || !strings.Contains(text, "did not give the team any work") {
		t.Errorf("a team that did nothing is not a completed one: %q %q", st, text)
	}

	used := NewTeam("leader", oneMember(), DefaultLimits(), okCaller(1, 1))
	if _, err := used.Delegate(context.Background(), "a/one", "review", "check this", ""); err != nil {
		t.Fatal(err)
	}
	if used.Nudge() != "" {
		t.Error("no reminder once the team has worked")
	}
	if st, _ := used.Report(false); st != "Completed" {
		t.Errorf("status = %s", st)
	}
	if alone := NewTeam("leader", nil, DefaultLimits(), okCaller(1, 1)); alone.Nudge() != "" {
		t.Error("a leader without members has nobody to use")
	}
}

func TestMemberAnswersAreShownWithTheModelName(t *testing.T) {
	tm := NewTeam("leader", oneMember(), DefaultLimits(), okCaller(1, 1))
	var lines []string
	tm.Emit = func(ev proto.Event) { lines = append(lines, ev.Text) }
	if _, err := tm.Delegate(context.Background(), "a/one", "code review", "check this", ""); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{"Working: a/one", "Answer of a/one", "answer of a/one"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
}
