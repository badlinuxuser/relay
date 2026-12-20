package agent

// Context handoff: when the conversation of a session grows too big for the model, the agent does not
// throw the old part away (see fitContext, which is only the last resort). It
//
//  1. saves the whole earlier transcript to the session's scratch folder (context/segment-NNN.md),
//  2. asks the model for a summary of it (or, if the model cannot answer, writes a plain digest itself),
//  3. starts a new internal session ("segment"): from now on the model gets the summary and the newest
//     messages instead of the whole history, and may read the saved transcript for the exact details.
//
// The user sees one session: sess.Messages keeps every message, only what the model receives changes
// (see segmentMessages). Deleting the session deletes the scratch folder with everything saved there.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"relay/internal/config"
	"relay/internal/proto"
	"relay/internal/provider"
	"relay/internal/session"
)

// ContextPolicy is what the user chose on the settings page (see settings.ContextSwitch).
type ContextPolicy struct {
	Enabled bool
	Auto    bool // switch by the window of the model; otherwise at Tokens
	Tokens  int
}

const (
	// autoShare is the share of the model's window (percent) at which "auto" switches. It is below the
	// 70% at which fitContext starts to cut, so nothing is cut before the context is saved.
	autoShare = 60
	// tailDivisor: the newest messages that stay as they were are at most limit/tailDivisor tokens.
	tailDivisor = 4
	// maxHandoffsPerRun stops a loop: a handoff that does not make the conversation shorter is not repeated forever.
	maxHandoffsPerRun = 3
	// minRoom is how many tokens above the system prompt a limit must leave, or a handoff would not help.
	minRoom = 6000
	// summaryMaxChars bounds the summary that goes into every later request.
	summaryMaxChars = 12000
	// maxOverflowRetries is how many times one request reacts to "the prompt is too long" from the provider.
	maxOverflowRetries = 2
)

func (a *Agent) policy(sess *session.Session) ContextPolicy {
	if a.Context == nil || sess.TeamMember {
		return ContextPolicy{}
	}
	return a.Context()
}

// tmpDir is the scratch folder of the session ("" when the agent has none: team members, tests).
func (a *Agent) tmpDir(sess *session.Session) string {
	if a.TmpDir == nil || sess.TeamMember {
		return ""
	}
	return a.TmpDir(sess)
}

// learnedWindows holds the context windows that providers reported in their errors. It is shared by
// all copies of an Agent (the team members are copies) and keyed by the config, so that two
// configurations (as in tests) do not see each other's.
var learnedWindows sync.Map

type windowKey struct {
	cfg   *config.Config
	model string
}

func (a *Agent) learnWindow(model string, tokens int) {
	learnedWindows.Store(windowKey{a.Cfg, model}, tokens)
}

// windowOf is the context window of a model, in tokens, and whether it is really known: reported by
// the provider in an error, or set as "context" in config.toml. Otherwise defaultContext is assumed.
func (a *Agent) windowOf(model string) (int, bool) {
	if v, ok := learnedWindows.Load(windowKey{a.Cfg, model}); ok {
		return v.(int), true
	}
	if m, ok := a.Cfg.ModelByID(model); ok && m.Context > 0 {
		return m.Context, true
	}
	return defaultContext, false
}

// limitFor is the size of the conversation (in tokens) at which the context is handed over.
func (a *Agent) limitFor(model string, p ContextPolicy) int {
	w, known := a.windowOf(model)
	if p.Auto {
		return w * autoShare / 100
	}
	lim := p.Tokens
	if known { // a window the provider reported (or config.toml states) is a hard cap
		lim = min(lim, w*85/100)
	}
	return lim
}

// requestSize estimates what the request weighs: the messages, the tool list, and (if it is bigger) the
// size the provider reported for the previous request, which is exact.
func requestSize(sess *session.Session, req provider.Request) int {
	n := estimateTokens(req.Messages)
	if len(req.Tools) > 0 {
		if b, err := json.Marshal(req.Tools); err == nil {
			n += len(b) / 4
		}
	}
	return max(n, sess.LastIn)
}

// handoffDue tells whether the conversation has reached the limit and a handoff would help.
func handoffDue(sess *session.Session, req provider.Request, limit int) bool {
	if len(sess.Messages)-min(max(sess.SegStart, 0), len(sess.Messages)) < 3 {
		return false
	}
	sys := 0
	if len(req.Messages) > 0 && req.Messages[0].Role == "system" {
		sys = sizeOf(req.Messages[0])
	}
	if limit < sys+minRoom {
		return false // the limit is so low that even a fresh segment would be over it
	}
	return requestSize(sess, req) >= limit
}

// segmentMessages is the conversation as the model gets it: the saved summary (if the context was
// handed over) and the messages from the start of the current internal session.
func segmentMessages(sess *session.Session, tmp string, agentMode bool) []provider.Message {
	start := min(max(sess.SegStart, 0), len(sess.Messages))
	live := sess.Messages[start:]
	if sess.Handoff == "" {
		return live
	}
	note := handoffMessage(sess, tmp, agentMode)
	out := make([]provider.Message, 0, len(live)+1)
	if len(live) > 0 && live[0].Role == "user" {
		first := live[0]
		first.Content = note + "\n\n---\n\n" + first.Content
		return append(append(out, first), live[1:]...)
	}
	return append(append(out, provider.Message{Role: "user", Content: note}), live...)
}

// handoffMessage is what the model is told at the start of an internal session.
func handoffMessage(sess *session.Session, tmp string, agentMode bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%sCONTEXT HANDOFF #%d\n", provider.InternalPrefix, sess.Segment)
	b.WriteString("The earlier part of this session no longer fits in the context window of the model, so Relay started a new internal session and hands the work over to you. " +
		"The user sees one continuous session and does not know about the switch: carry on as if nothing happened. Do not greet again and do not retell this summary.\n")
	if agentMode && tmp != "" {
		var files []string
		for i := 1; i <= sess.Segment; i++ {
			rel := segmentFile(i)
			if _, err := os.Stat(filepath.Join(tmp, rel)); err == nil {
				files = append(files, rel)
			}
		}
		if len(files) > 0 {
			fmt.Fprintf(&b, "\nThe full transcript of what came before is saved in your scratch folder %s:\n", tmp)
			for _, f := range files {
				fmt.Fprintf(&b, " - %s\n", f)
			}
			b.WriteString("Read a part with scratch_read (offset and limit) only when you need an exact detail that the summary lacks: code, command output, an error text, a decision. Never read the whole file at once.\n")
		}
	}
	b.WriteString("\n## Summary of the work so far\n")
	b.WriteString(sess.Handoff)
	return b.String()
}

func segmentFile(n int) string { return fmt.Sprintf("context/segment-%03d.md", n) }
func handoffFile(n int) string { return fmt.Sprintf("context/handoff-%03d.md", n) }

// chooseCut picks where the old part ends: live[:cut] is summarized, live[cut:] stays as it is. The
// newest messages are kept while they weigh at most keep tokens, but never starting at a tool result
// (it would lose the call it answers). cut == len(live) means that nothing can be kept.
func chooseCut(live []provider.Message, keep int) int {
	total, cut := 0, len(live)
	for p := len(live) - 1; p >= 0; p-- {
		total += sizeOf(live[p])
		if total > keep {
			break
		}
		if live[p].Role != "tool" {
			cut = p
		}
	}
	return cut
}

// lastUserText is the newest message that the person really wrote (not a note of Relay).
func lastUserText(msgs []provider.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && !strings.HasPrefix(msgs[i].Content, provider.InternalPrefix) {
			return msgs[i].Content
		}
	}
	return ""
}

func clip(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 { // do not cut a character in half
		n--
	}
	return s[:n] + fmt.Sprintf(" […%d more bytes]", len(s)-n)
}

// renderMessages writes a conversation as readable text. resultClip and argClip shorten tool results
// and tool arguments (0 = as they are).
func renderMessages(msgs []provider.Message, resultClip, argClip int) string {
	var b strings.Builder
	for _, m := range msgs {
		switch m.Role {
		case "user":
			if strings.HasPrefix(m.Content, provider.InternalPrefix) {
				fmt.Fprintf(&b, "### Note of Relay\n%s\n\n", clip(strings.TrimPrefix(m.Content, provider.InternalPrefix), resultClip))
			} else {
				fmt.Fprintf(&b, "### User\n%s\n\n", clip(m.Content, resultClip))
			}
		case "assistant":
			b.WriteString("### Assistant\n")
			if m.Content != "" {
				b.WriteString(clip(m.Content, resultClip) + "\n")
			}
			for _, c := range m.ToolCalls {
				fmt.Fprintf(&b, "→ %s(%s)\n", c.Name, clip(c.Args, argClip))
			}
			b.WriteString("\n")
		case "tool":
			fmt.Fprintf(&b, "← %s result:\n%s\n\n", m.Name, clip(m.Content, resultClip))
		}
	}
	return b.String()
}

// digest is the summary that Relay writes itself when the model cannot: what the user asked, which
// files were touched, how the last answer ended. Less than a real summary, but never nothing.
func digest(older []provider.Message, previous string) string {
	var b strings.Builder
	if previous != "" {
		b.WriteString("Carried over from the previous internal session:\n" + clip(previous, 4000) + "\n\n")
	}
	var asks []string
	files := map[string]bool{}
	lastAnswer := ""
	for _, m := range older {
		switch m.Role {
		case "user":
			if !strings.HasPrefix(m.Content, provider.InternalPrefix) {
				asks = append(asks, clip(strings.Join(strings.Fields(m.Content), " "), 400))
			}
		case "assistant":
			if strings.TrimSpace(m.Content) != "" {
				lastAnswer = m.Content
			}
			for _, c := range m.ToolCalls {
				if c.Name != "write_file" && c.Name != "edit_file" {
					continue
				}
				var v struct {
					Path string `json:"path"`
				}
				if json.Unmarshal([]byte(c.Args), &v) == nil && v.Path != "" {
					files[v.Path] = true
				}
			}
		}
	}
	if len(asks) > 0 {
		b.WriteString("What the user asked, in order:\n")
		for _, s := range asks[max(0, len(asks)-12):] {
			b.WriteString("- " + s + "\n")
		}
	}
	if len(files) > 0 {
		var names []string
		for f := range files {
			names = append(names, f)
		}
		sort.Strings(names)
		b.WriteString("\nFiles written or edited: " + strings.Join(names, ", ") + "\n")
	}
	if lastAnswer != "" {
		b.WriteString("\nThe last thing you said before the switch:\n" + clip(lastAnswer, 1500) + "\n")
	}
	b.WriteString("\n(This is a plain digest: the model could not write a summary. The saved transcript has the details.)")
	return b.String()
}

const summarizerPrompt = `You compress a long working conversation between a user and a coding agent into a handoff note for the SAME agent, who continues in a fresh context window and remembers nothing else.
Write the note in the language the user writes in. Be concrete and complete, not chatty. Cover, as far as they apply:
- the goal and what the user wants in the end, with their preferences and constraints
- decisions made and why, and what was rejected
- the state of the work: done, in progress, still to do
- files created or changed (exact paths) and the key facts about each; commands that worked or failed; error messages and their causes
- facts learned about the project, the environment, the tools
- open questions and anything promised to the user
Keep exact names, paths, commands and numbers. Do not invent anything. No preamble, no closing remarks. At most about 1200 words.`

// summarize asks the model for the summary; if it fails, the digest is used.
func (a *Agent) summarize(ctx context.Context, sess *session.Session, chain []string, older []provider.Message) string {
	w, _ := a.windowOf(chain[0])
	budget := w * 45 / 100 * 4 // characters of transcript that safely fit the window
	var text string
	for _, c := range []int{3000, 1200, 400, 150} {
		if text = renderMessages(older, c, c/2); len(text) <= budget {
			break
		}
	}
	if len(text) > budget { // still too big: keep the beginning and the end
		text = text[:budget/4] + "\n\n[… the middle is left out …]\n\n" + text[len(text)-budget*3/4:]
	}
	var prompt strings.Builder
	if sess.Handoff != "" {
		prompt.WriteString("Summary of the work before this conversation (from an earlier handoff). Keep what still matters:\n" + clip(sess.Handoff, summaryMaxChars) + "\n\n")
	}
	prompt.WriteString("Conversation to summarize:\n\n" + text)

	sctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var out strings.Builder
	req := provider.Request{
		Messages: []provider.Message{{Role: "system", Content: summarizerPrompt}, {Role: "user", Content: prompt.String()}},
		Effort:   config.EffortFor("small"),
	}
	_, err := a.Router.StreamAsk(sctx, chain[:1], req, func(ev provider.Event) error {
		switch ev.Kind {
		case provider.EvText:
			out.WriteString(ev.Text)
		case provider.EvUsage:
			sess.TokensIn += ev.Usage.In
			sess.TokensOut += ev.Usage.Out
			sess.Cost += ev.Cost
		}
		return sctx.Err()
	}, func(_, _, _ string) string { return "deny" })
	summary := strings.TrimSpace(out.String())
	if err != nil || len(summary) < 80 {
		return digest(older, sess.Handoff)
	}
	return clip(summary, summaryMaxChars)
}

// handoff moves the work to a new internal session. limit is the size the conversation is brought
// under (the newest messages that stay as they were are a quarter of it). It reports whether it did.
func (a *Agent) handoff(ctx context.Context, sess *session.Session, chain []string, limit int, why string, emit func(proto.Event)) bool {
	start := min(max(sess.SegStart, 0), len(sess.Messages))
	live := sess.Messages[start:]
	if len(live) < 3 || len(chain) == 0 {
		return false
	}
	cut := chooseCut(live, max(limit/tailDivisor, 1000))
	if cut == 0 {
		return false // everything fits in the part that stays: a handoff would change nothing
	}
	older := live[:cut]
	n := sess.Segment + 1
	tmp := a.tmpDir(sess)

	emit(proto.Event{Type: "notice", Kind: "info",
		Text: "The context is large (" + why + "): saving it and continuing in a new internal session. It is still the same session for you."})

	saved := false
	if tmp != "" {
		var head strings.Builder
		fmt.Fprintf(&head, "# Session %s, internal session %d (saved %s)\n\n", sess.ID, n-1, time.Now().Format(time.RFC3339))
		if sess.Handoff != "" {
			head.WriteString("## Summary this part started from\n" + sess.Handoff + "\n\n")
		}
		head.WriteString("## Transcript\n\n" + renderMessages(older, 0, 4000))
		saved = writeFile(filepath.Join(tmp, segmentFile(n)), head.String()) == nil
		if !saved {
			emit(proto.Event{Type: "notice", Kind: "info", Text: "The earlier transcript could not be saved to " + tmp + "; the summary is all that is kept."})
		}
	}
	summary := a.summarize(ctx, sess, chain, older)
	if ctx.Err() != nil {
		return false
	}
	body := summary
	if req := lastUserText(live); req != "" {
		body += "\n\n## The user's latest request\n" + clip(req, 4000)
	}
	if saved {
		_ = writeFile(filepath.Join(tmp, handoffFile(n)), body+"\n")
	}
	sess.Segment, sess.SegStart, sess.Handoff, sess.LastIn = n, start+cut, body, 0
	if a.Save != nil {
		a.Save(sess)
	}
	emit(proto.Event{Type: "notice", Kind: "info",
		Text: fmt.Sprintf("Context saved (%d messages summarized, %d kept). Continuing.", cut, len(live)-cut)})
	return true
}

func writeFile(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o600)
}

// scratchPrompt tells the agent about its scratch folder.
func scratchPrompt(dir string, handoffOn bool) string {
	s := "## Your scratch folder\nThis session has a private scratch folder: " + dir + "\n" +
		"Use scratch_write, scratch_read, scratch_list and scratch_edit (they work outside the workspace and need no approval) for notes, plans, checklists and intermediate data that you may need later. " +
		"It is not part of the user's project, so never put results there that the user should get. The folder is deleted together with the session."
	if handoffOn {
		s += " When the conversation grows too long, Relay moves the work to a new internal session, saves the earlier transcript in context/ inside this folder and gives you a summary; " +
			"what you keep in this folder is still there after that switch, so write down what you must not lose."
	}
	return s
}

var windowPatterns = []*regexp.Regexp{
	regexp.MustCompile(`maximum context length is (\d[\d,]*)`),
	regexp.MustCompile(`context (?:length|window|limit)[^0-9]{0,40}?(\d[\d,]{3,})`),
	regexp.MustCompile(`>\s*(\d[\d,]{3,})\s*(?:tokens\s*)?maximum`),
	regexp.MustCompile(`(?:max(?:imum)?|limit)[^0-9]{0,30}?(\d[\d,]{3,})\s*tokens`),
}

// parseWindow reads the size of the context window from the text of a provider's error ("This model's
// maximum context length is 32768 tokens", "prompt is too long: 215000 tokens > 200000 maximum"). 0 if
// the text does not say.
func parseWindow(msg string) int {
	low := strings.ToLower(msg)
	for _, re := range windowPatterns {
		if m := re.FindStringSubmatch(low); m != nil {
			if n, err := strconv.Atoi(strings.ReplaceAll(m[1], ",", "")); err == nil && n >= 1000 {
				return n
			}
		}
	}
	return 0
}
