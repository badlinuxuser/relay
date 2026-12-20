package agent

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"relay/internal/provider"
	"relay/internal/session"
)

func TestParseWindowReadsTheSizeFromProviderErrors(t *testing.T) {
	for msg, want := range map[string]int{
		"HTTP 400: This model's maximum context length is 32768 tokens. However, you requested 40012 tokens": 32768,
		"HTTP 400: prompt is too long: 215000 tokens > 200000 maximum":                                       200000,
		"HTTP 400: the context window of this model is 131,072 tokens":                                       131072,
		"HTTP 400: input is too long for requested model":                                                    0,
		"HTTP 400: context length exceeded":                                                                  0,
		"HTTP 400: maximum context length is 12 tokens":                                                      0, // not a plausible window
	} {
		if got := parseWindow(msg); got != want {
			t.Errorf("%q: got %d, want %d", msg, got, want)
		}
	}
}

func msgs(roles ...string) []provider.Message {
	var out []provider.Message
	for i, r := range roles {
		m := provider.Message{Role: r, Content: strings.Repeat("x", 400)}
		if r == "assistant" {
			m.ToolCalls = []provider.ToolCall{{ID: fmt.Sprint("c", i), Name: "read_file", Args: `{"path":"a"}`}}
		}
		if r == "tool" {
			m.ToolCallID, m.Name = fmt.Sprint("c", i-1), "read_file"
		}
		out = append(out, m)
	}
	return out
}

func TestTheCutNeverSplitsAToolCallFromItsResult(t *testing.T) {
	live := msgs("user", "assistant", "tool", "assistant", "tool", "assistant", "tool")
	for keep := 50; keep < 900; keep += 25 {
		cut := chooseCut(live, keep)
		if cut < len(live) && live[cut].Role == "tool" {
			t.Fatalf("keep=%d: the kept part starts at a tool result (cut=%d)", keep, cut)
		}
		if cut < len(live) && estimateTokens(live[cut:]) > keep {
			t.Fatalf("keep=%d: the kept part is too big", keep)
		}
	}
	if cut := chooseCut(live, 1); cut != len(live) {
		t.Errorf("nothing fits, nothing is kept: %d", cut)
	}
	if cut := chooseCut(live, 1<<20); cut != 0 {
		t.Errorf("everything fits, so there is nothing to summarize: %d", cut)
	}
}

func TestSegmentMessagesHidesTheOldPartButKeepsTheSession(t *testing.T) {
	s := &session.Session{ID: "x", Segment: 1, SegStart: 2, Handoff: "SUMMARY",
		Messages: []provider.Message{{Role: "user", Content: "old"}, {Role: "assistant", Content: "old answer"},
			{Role: "user", Content: "new question"}, {Role: "assistant", Content: "new answer"}}}
	got := segmentMessages(s, "", true)
	if len(got) != 2 || got[0].Role != "user" || !strings.Contains(got[0].Content, "SUMMARY") || !strings.Contains(got[0].Content, "new question") {
		t.Fatalf("the summary goes into the first user message: %+v", got)
	}
	if strings.Contains(got[0].Content+got[1].Content, "old") {
		t.Errorf("the old part must not reach the model: %+v", got)
	}
	if len(s.Messages) != 4 || s.Messages[0].Content != "old" || s.Messages[2].Content != "new question" {
		t.Errorf("the session itself must stay whole: %+v", s.Messages)
	}
	// a part that starts with the assistant gets the summary as a message of its own
	s.SegStart = 3
	got = segmentMessages(s, "", true)
	if len(got) != 2 || got[0].Role != "user" || got[1].Role != "assistant" {
		t.Fatalf("roles must alternate: %+v", got)
	}
	// no handoff: the model gets everything
	s.Handoff, s.SegStart = "", 0
	if got = segmentMessages(s, "", true); len(got) != 4 {
		t.Errorf("without a handoff all messages go: %d", len(got))
	}
}

// bigSession is a session whose conversation weighs roughly n*chunkTokens tokens.
func bigSession(s *session.Session, n int) {
	for i := 0; i < n; i++ {
		s.Messages = append(s.Messages,
			provider.Message{Role: "user", Content: fmt.Sprintf("OLD-QUESTION-%d %s", i, strings.Repeat("q", 8000))},
			provider.Message{Role: "assistant", Content: fmt.Sprintf("OLD-ANSWER-%d %s", i, strings.Repeat("a", 8000))})
	}
}

const summaryText = "The user is building a parser. Done: lexer in src/lexer.go. To do: the parser itself and the tests. Decision: no external dependencies."

// summarizerServer answers the summary request with summaryText (or fails it) and everything else with "ok".
func summarizerServer(failSummary bool, seen *[]string) func(w http.ResponseWriter, body string, n int) {
	return func(w http.ResponseWriter, body string, n int) {
		*seen = append(*seen, body)
		if strings.Contains(body, "Conversation to summarize") {
			if failSummary {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"message":"bad request"}}`)
				return
			}
			chunk(w, `{"content":`+fmt.Sprintf("%q", summaryText)+`}`, "stop")
			done(w)
			return
		}
		chunk(w, `{"content":"ok"}`, "stop")
		done(w)
	}
}

func TestALargeConversationIsHandedOverToANewInternalSession(t *testing.T) {
	var seen []string
	a, s := newAgent(t, 1, summarizerServer(false, &seen))
	tmp := filepath.Join(t.TempDir(), "s.tmp")
	a.TmpDir = func(*session.Session) string { _ = os.MkdirAll(tmp, 0o700); return tmp }
	a.Context = func() ContextPolicy { return ContextPolicy{Enabled: true, Auto: false, Tokens: 20000} }
	var saved int32
	a.Save = func(*session.Session) { atomic.AddInt32(&saved, 1) }
	s.ID = "s1"
	bigSession(s, 10) // about 40000 tokens: over the 20000 that were chosen
	before := len(s.Messages)

	evs, err := run(t, a, s, false)
	if err != nil {
		t.Fatal(err)
	}
	if s.Segment != 1 || s.SegStart <= 0 || !strings.Contains(s.Handoff, "lexer in src/lexer.go") {
		t.Fatalf("the session must move to a new segment with the summary: seg=%d start=%d handoff=%q", s.Segment, s.SegStart, s.Handoff)
	}
	if len(s.Messages) < before { // one user message and one answer are added; nothing is removed
		t.Fatalf("the user's history must stay whole: %d -> %d", before, len(s.Messages))
	}
	if !strings.Contains(s.Messages[0].Content, "OLD-QUESTION-0") {
		t.Error("the first message is still there")
	}
	if !strings.Contains(notices(evs), "saving it and continuing in a new internal session") {
		t.Errorf("the user is told: %q", notices(evs))
	}
	if saved == 0 {
		t.Error("the session must be saved right after the handoff")
	}
	// the files on disk
	seg, err := os.ReadFile(filepath.Join(tmp, "context", "segment-001.md"))
	if err != nil || !strings.Contains(string(seg), "OLD-QUESTION-0") || !strings.Contains(string(seg), "OLD-ANSWER-0") {
		t.Fatalf("the transcript must be saved in full: %v", err)
	}
	if h, err := os.ReadFile(filepath.Join(tmp, "context", "handoff-001.md")); err != nil || !strings.Contains(string(h), "lexer") {
		t.Fatalf("the summary must be saved: %v", err)
	}
	// the request that carried the work on: the summary, the newest message ("go"), not the old part
	last := seen[len(seen)-1]
	if !strings.Contains(last, "CONTEXT HANDOFF #1") || !strings.Contains(last, "lexer in src/lexer.go") {
		t.Fatalf("the model must get the summary: %s", last)
	}
	if strings.Contains(last, "OLD-QUESTION-0") || strings.Contains(last, "OLD-ANSWER-0") {
		t.Fatalf("the old part must not be sent again: %.300s", last)
	}
	if !strings.Contains(last, "go") || !strings.Contains(last, "latest request") {
		t.Errorf("the current request must survive: %.400s", last)
	}
	if strings.Contains(last, "scratch_read") { // chat mode has no file tools: the note must not send the model to them
		t.Error("a session without the agent has no scratch tools to read the transcript with")
	}
}

func TestTheAgentCanReadTheSavedContextAndIsToldWhere(t *testing.T) {
	var seen []string
	a, s := newAgent(t, 1, summarizerServer(false, &seen))
	tmp := filepath.Join(t.TempDir(), "s.tmp")
	a.TmpDir = func(*session.Session) string { _ = os.MkdirAll(tmp, 0o700); return tmp }
	a.Context = func() ContextPolicy { return ContextPolicy{Enabled: true, Tokens: 20000} }
	s.ID = "s1"
	bigSession(s, 10)
	if _, err := run(t, a, s, true); err != nil {
		t.Fatal(err)
	}
	last := seen[len(seen)-1]
	for _, want := range []string{"scratch_read", "context/segment-001.md", tmp, `"scratch_write"`, "Your scratch folder"} {
		if !strings.Contains(last, want) {
			t.Errorf("the agent's request must mention %q", want)
		}
	}
}

func TestWithTheSwitchOffTheOldBehaviourStays(t *testing.T) {
	var seen []string
	a, s := newAgent(t, 1, summarizerServer(false, &seen))
	a.Context = func() ContextPolicy { return ContextPolicy{Enabled: false, Auto: false, Tokens: 20000} }
	bigSession(s, 10)
	if _, err := run(t, a, s, false); err != nil {
		t.Fatal(err)
	}
	if s.Segment != 0 || s.Handoff != "" || len(seen) != 1 {
		t.Fatalf("no handoff when it is off: seg=%d requests=%d", s.Segment, len(seen))
	}
}

func TestAConversationUnderTheLimitIsLeftAlone(t *testing.T) {
	var seen []string
	a, s := newAgent(t, 1, summarizerServer(false, &seen))
	a.Context = func() ContextPolicy { return ContextPolicy{Enabled: true, Auto: true} } // 60% of the default 128k
	bigSession(s, 10)
	if _, err := run(t, a, s, false); err != nil {
		t.Fatal(err)
	}
	if s.Segment != 0 || len(seen) != 1 {
		t.Fatalf("40k tokens is far below 60%% of 128k: seg=%d requests=%d", s.Segment, len(seen))
	}
}

func TestWhenTheModelCannotSummarizeRelayWritesADigest(t *testing.T) {
	var seen []string
	a, s := newAgent(t, 1, summarizerServer(true, &seen))
	a.Context = func() ContextPolicy { return ContextPolicy{Enabled: true, Tokens: 20000} }
	bigSession(s, 10)
	if _, err := run(t, a, s, false); err != nil {
		t.Fatal(err)
	}
	if s.Segment != 1 || !strings.Contains(s.Handoff, "plain digest") || !strings.Contains(s.Handoff, "OLD-QUESTION-0") {
		t.Fatalf("a failed summary must not stop the switch: %q", s.Handoff)
	}
}

func TestTheProviderLimitIsLearnedFromTheErrorAndTheRequestIsRepeated(t *testing.T) {
	var seen []string
	a, s := newAgent(t, 1, func(w http.ResponseWriter, body string, n int) {
		seen = append(seen, body)
		switch {
		case strings.Contains(body, "Conversation to summarize"):
			chunk(w, `{"content":`+fmt.Sprintf("%q", summaryText)+`}`, "stop")
			done(w)
		case strings.Contains(body, "OLD-QUESTION-0"): // the long conversation: the provider refuses it
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"This model's maximum context length is 32768 tokens. However, you requested 41000 tokens"}}`)
		default:
			chunk(w, `{"content":"ok"}`, "stop")
			done(w)
		}
	})
	a.Context = func() ContextPolicy { return ContextPolicy{Enabled: true, Auto: true} }
	bigSession(s, 10) // 40k tokens: under 60% of the assumed 128k, over what the provider accepts
	evs, err := run(t, a, s, false)
	if err != nil {
		t.Fatalf("the refusal must be turned into a handoff, not shown: %v\n%s", err, notices(evs))
	}
	if w, known := a.windowOf("m"); !known || w != 32768 {
		t.Errorf("the window must be remembered from the provider's words: %d %v", w, known)
	}
	if s.Segment != 1 || texts(evs) != "ok" {
		t.Fatalf("the repeated request must succeed: seg=%d text=%q", s.Segment, texts(evs))
	}
	if !strings.Contains(notices(evs), "accepts about 32k tokens") {
		t.Errorf("the user is told why: %q", notices(evs))
	}
	// the learned window also guides the next requests of any session
	if got := a.contextBudget("m"); got != 32768*70/100 {
		t.Errorf("budget: %d", got)
	}
}

func TestAnOverflowWithTheSwitchOffIsStillAnError(t *testing.T) {
	a, s := newAgent(t, 1, func(w http.ResponseWriter, body string, n int) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":{"message":"maximum context length is 32768 tokens"}}`)
	})
	a.Context = func() ContextPolicy { return ContextPolicy{} }
	bigSession(s, 2)
	if _, err := run(t, a, s, false); err == nil {
		t.Fatal("with the switch off the error is shown as before")
	}
	if s.Segment != 0 {
		t.Error("no handoff")
	}
}

func TestHandoffsDoNotRepeatForeverWhenTheLimitIsTiny(t *testing.T) {
	var seen []string
	a, s := newAgent(t, 1, summarizerServer(false, &seen))
	a.Context = func() ContextPolicy { return ContextPolicy{Enabled: true, Tokens: 4000} } // below system prompt + room
	bigSession(s, 10)
	if _, err := run(t, a, s, false); err != nil {
		t.Fatal(err)
	}
	if s.Segment > maxHandoffsPerRun {
		t.Fatalf("segments: %d", s.Segment)
	}
}
