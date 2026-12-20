package launcherui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func feed(m pickerModel, msgs ...tea.Msg) pickerModel {
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(pickerModel)
	}
	return m
}

func typed(s string) tea.Msg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func testPicker() pickerModel {
	m := newPicker(Options{
		Title: "Claude Code · Default model", Step: "1/4", Current: "ollama/b",
		Models: []string{"ollama/a", "ollama/b", "openrouter/openrouter/free", "gemini/gemini-2.5-flash"},
	})
	return feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
}

func TestPickerStartsOnTheCurrentModelAndFilters(t *testing.T) {
	m := testPicker()
	if m.shown[m.sel] != "ollama/b" {
		t.Errorf("starts on the default model, got %q", m.shown[m.sel])
	}
	m = feed(m, typed("open"))
	if len(m.shown) != 1 || m.shown[0] != "openrouter/openrouter/free" {
		t.Errorf("filter: %v", m.shown)
	}
	m = feed(m, tea.KeyMsg{Type: tea.KeyBackspace}, tea.KeyMsg{Type: tea.KeyBackspace}, tea.KeyMsg{Type: tea.KeyBackspace}, tea.KeyMsg{Type: tea.KeyBackspace})
	if len(m.shown) != 4 {
		t.Errorf("an empty filter shows everything: %v", m.shown)
	}
}

func TestPickerChoosesWithEnterAndCancelsWithEsc(t *testing.T) {
	m := feed(testPicker(), tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEnter})
	if m.selected != "openrouter/openrouter/free" {
		t.Errorf("selected %q", m.selected)
	}
	m = feed(testPicker(), tea.KeyMsg{Type: tea.KeyEsc})
	if !m.cancelled || m.selected != "" {
		t.Error("esc cancels")
	}
	m = feed(testPicker(), typed("zzz"), tea.KeyMsg{Type: tea.KeyEnter})
	if m.selected != "" || m.cancelled {
		t.Error("enter with no match does nothing")
	}
}

func TestPickerIsCentredAndFitsTheScreen(t *testing.T) {
	m := testPicker()
	out := m.View()
	lines := strings.Split(out, "\n")
	if len(lines) > 30 {
		t.Errorf("taller than the screen: %d", len(lines))
	}
	first, last := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "╭") {
			first = i
			if x := strings.Index(l, "╭"); x < 5 {
				t.Errorf("the box is pressed to the left edge (column %d)", x)
			}
		}
		if strings.Contains(l, "╰") {
			last = i
		}
	}
	if first < 3 || 30-1-last < 3 {
		t.Errorf("the box is not in the middle vertically: top %d, bottom gap %d", first, 30-1-last)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > 100 {
			t.Fatalf("a line is wider than the screen: %d", lipgloss.Width(l))
		}
	}
	small := feed(testPicker(), tea.WindowSizeMsg{Width: 40, Height: 14})
	for _, l := range strings.Split(small.View(), "\n") {
		if lipgloss.Width(l) > 40 {
			t.Fatalf("on a narrow screen a line is %d wide", lipgloss.Width(l))
		}
	}
}

func TestHighlightFollowsTheColourOfTheMode(t *testing.T) {
	seen := map[string]string{}
	for _, mode := range []string{"small", "medium", "hard", "maximum"} {
		th := ThemeFor(mode)
		h := th.Highlight()
		if h == "#27343a" || len(h) != 7 {
			t.Errorf("%s: the highlight must be a tint of the accent, not the old grey: %s", mode, h)
		}
		if other, dup := seen[h]; dup {
			t.Errorf("%s and %s have the same highlight %s", mode, other, h)
		}
		seen[h] = mode
	}
	if got := ThemeFor("small").Highlight(); got != "#1e3d1f" {
		t.Errorf("green mode: %s", got)
	}
	if ThemeFor("whatever").Accent != ThemeFor("small").Accent {
		t.Error("an unknown mode is the green one")
	}
	if Mix("#000000", "#ffffff", 0) != "#000000" || Mix("#000000", "#ffffff", 1) != "#ffffff" {
		t.Error("Mix ends")
	}
}

func TestSmallModeIsOrangeWithTheClaudeMascot(t *testing.T) {
	if got := ThemeForMascot("small", "claude").Accent; got != ClaudeSmall().Accent || got == ThemeFor("small").Accent {
		t.Errorf("small + claude is orange: %s", got)
	}
	if ThemeForMascot("", "Claude").Accent != ClaudeSmall().Accent {
		t.Error("an empty mode is small")
	}
	if ThemeForMascot("hard", "claude").Accent != ThemeFor("hard").Accent {
		t.Error("only the small mode changes")
	}
	if ThemeForMascot("small", "linux").Accent != ThemeFor("small").Accent {
		t.Error("another mascot keeps green")
	}
	if h := ClaudeSmall().Highlight(); h == "#27343a" {
		t.Error("the highlight is a tint of the orange, not grey")
	}
}
