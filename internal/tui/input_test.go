package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"relay/internal/proto"
)

func TestInputWrapsLongTextAndGrowsTheBox(t *testing.T) {
	m := testModel()
	m.width, m.height = 60, 24
	h1 := m.bodyHeight()
	m.input.SetValue(strings.Repeat("слово ", 30)) // 180 characters
	if got := m.inputHeight(); got < 3 || got > inputMaxLines {
		t.Fatalf("input height %d", got)
	}
	if m.bodyHeight() >= h1 {
		t.Error("the feed gets shorter when the input grows")
	}
	out := m.View()
	if n := len(strings.Split(out, "\n")); n != m.height {
		t.Errorf("screen height %d, want %d", n, m.height)
	}
	for _, l := range strings.Split(out, "\n") {
		if runeLen(stripANSI(l)) > m.width {
			t.Errorf("line wider than the screen: %q", stripANSI(l))
		}
	}
	// words are not cut in two
	r := []rune(m.input.Value())
	for _, l := range wrapInput(r, 20) {
		if l.e < len(r) && r[l.e-1] != ' ' && r[l.e] != ' ' {
			t.Errorf("a word was cut at %d", l.e)
		}
	}
	// one very long word is cut by force
	if ls := wrapInput([]rune(strings.Repeat("x", 50)), 20); len(ls) != 3 {
		t.Errorf("long word: %v", ls)
	}
}

func TestCommandHints(t *testing.T) {
	m := testModel()
	if g := m.commandGhost("/mod"); !strings.HasPrefix(g, "els") || !strings.Contains(g, "choose a model") {
		t.Errorf("ghost for /mod: %q", g)
	}
	if g := m.commandGhost("/mode "); !strings.Contains(g, "small|medium|hard|maximum") {
		t.Errorf("args hint: %q", g)
	}
	if m.commandGhost("hello") != "" || m.commandGhost("/zzz") != "" || m.commandGhost("/mode small") != "" {
		t.Error("no hint for plain text, unknown commands or finished arguments")
	}
	m.input.SetValue("/mod")
	if !strings.Contains(m.View(), "choose a model") {
		t.Error("the hint is drawn after the text")
	}
	if done, ok := m.completeCommand("/llama"); !ok || done != "/llamacpp " {
		t.Errorf("complete: %q %v", done, ok)
	}
	if done, ok := m.completeCommand("/new"); ok || done != "/new" {
		t.Errorf("a finished command stays: %q %v", done, ok)
	}
	m.input.SetValue("/ollam")
	next, _ := m.handleKey(keyS("tab"))
	if got := next.(model).input.Value(); got != "/ollama" {
		t.Errorf("tab: %q", got)
	}
	m.status = &proto.StatusResp{Processes: []proto.ProcInfo{{Name: "lmstudio"}}}
	if g := m.commandGhost("/lmst"); !strings.Contains(g, "start lmstudio") {
		t.Errorf("config processes get a command: %q", g)
	}
}

func TestHistoryWithArrows(t *testing.T) {
	m := testModel()
	m.remember("first")
	m.remember("/new")
	m.remember("/new") // not repeated
	if len(m.hist) != 2 {
		t.Fatalf("history: %v", m.hist)
	}
	m.historyKey("up")
	if m.input.Value() != "/new" {
		t.Errorf("up: %q", m.input.Value())
	}
	m.historyKey("up")
	m.historyKey("up") // stays on the oldest
	if m.input.Value() != "first" {
		t.Errorf("oldest: %q", m.input.Value())
	}
	m.historyKey("down")
	m.historyKey("down")
	if m.input.Value() != "" || m.histPos != -1 {
		t.Errorf("down past the newest empties the line: %q", m.input.Value())
	}
	m.input.SetValue("typing")
	if m.historyKey("up") {
		t.Error("with text typed the arrows are not history")
	}
	// pgup / pgdn only scroll
	m.input.SetValue("")
	m.scrollKey("pgup")
	if m.input.Value() != "" {
		t.Error("pgup must not touch the input")
	}
}

// keyS builds the key message for the name of a key ("tab", "up", ...) or for typed text.
func keyS(s string) tea.KeyMsg {
	switch s {
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// A message of 100 characters in a box of 31 cells: the lines are [0,30) [30,60) [60,90) [90,100).
func longInputModel() model {
	m := testModel()
	m.width, m.height = 40, 24
	m.input.SetValue(strings.Repeat("abcd ", 20))
	m.input.CursorEnd()
	return m
}

func TestArrowsMoveTheCursorBetweenWrappedLines(t *testing.T) {
	m := longInputModel()
	lines, cur, _ := m.inputLayout()
	if len(lines) != 4 || cur != 3 || m.input.Position() != 100 {
		t.Fatalf("layout: %v cur=%d pos=%d", lines, cur, m.input.Position())
	}
	for _, want := range []int{70, 40, 10, 10} { // the last up stays on the first line
		if !m.inputLineKey("up") {
			t.Fatal("up is taken by the text while it has lines")
		}
		if got := m.input.Position(); got != want {
			t.Fatalf("after up: position %d, want %d", got, want)
		}
	}
	for _, want := range []int{40, 70, 100, 100} { // the last line is shorter: the end of the text
		if !m.inputLineKey("down") {
			t.Fatal("down is taken by the text")
		}
		if got := m.input.Position(); got != want {
			t.Fatalf("after down: position %d, want %d", got, want)
		}
	}
	if m.input.Value() != strings.Repeat("abcd ", 20) {
		t.Error("moving the cursor must not change the text")
	}
}

func TestArrowsKeepTheEdgesOfWrappedLines(t *testing.T) {
	m := longInputModel()
	m.input.SetCursor(59) // the last position of the second line, on its space
	m.inputLineKey("up")
	if got := m.input.Position(); got != 29 {
		t.Errorf("up from 59: %d, want 29 (the same column)", got)
	}
	m.input.SetCursor(89)
	m.inputLineKey("down")
	if got := m.input.Position(); got != 100 {
		t.Errorf("down into a shorter last line: %d, want its end 100", got)
	}
}

func TestArrowsStillBrowseTheHistory(t *testing.T) {
	m := longInputModel()
	long := m.input.Value()
	m.input.SetValue("")
	m.remember("older")
	m.remember(long)

	// an empty line: up is the history, and the newest message comes first
	next, _ := m.handleKey(keyS("up"))
	m = next.(model)
	if m.input.Value() != long || m.input.Position() != 100 {
		t.Fatalf("up on an empty line recalls the last message: %q", m.input.Value())
	}
	// a recalled message of several lines: up walks up its lines first
	next, _ = m.handleKey(keyS("up"))
	m = next.(model)
	if m.input.Value() != long || m.input.Position() != 70 {
		t.Fatalf("up inside the recalled message: pos %d", m.input.Position())
	}
	for i := 0; i < 2; i++ {
		next, _ = m.handleKey(keyS("up"))
		m = next.(model)
	}
	if m.input.Position() != 10 {
		t.Fatalf("first line reached: pos %d", m.input.Position())
	}
	// on the first line the next up goes on to the older message
	next, _ = m.handleKey(keyS("up"))
	m = next.(model)
	if m.input.Value() != "older" {
		t.Fatalf("up on the first line goes to the older message: %q", m.input.Value())
	}
	// and down comes back to the newer one, then to the empty line
	next, _ = m.handleKey(keyS("down"))
	m = next.(model)
	if m.input.Value() != long {
		t.Fatalf("down returns to the newer message: %q", m.input.Value())
	}
	m.input.CursorEnd()
	next, _ = m.handleKey(keyS("down"))
	m = next.(model)
	if m.input.Value() != "" || m.histPos != -1 {
		t.Errorf("down past the newest empties the line: %q", m.input.Value())
	}
}

func TestArrowsDoNotLeaveTypedTextForTheHistory(t *testing.T) {
	m := longInputModel()
	m.remember("older")
	m.input.SetCursor(5) // first line of text that is being typed
	m.inputLineKey("up")
	if !m.inputLineKey("up") || m.input.Value() != strings.Repeat("abcd ", 20) || m.histPos != -1 {
		t.Error("typed text keeps its arrows: up on the first line does nothing")
	}
	// a single-line text: nothing to move across, still not the history
	m.input.SetValue("short")
	m.input.CursorEnd()
	if !m.inputLineKey("down") || m.input.Value() != "short" {
		t.Error("down on typed single-line text does nothing")
	}
	// an empty line is not for this function at all
	m.input.SetValue("")
	if m.inputLineKey("up") {
		t.Error("an empty line leaves up to the history")
	}
}
