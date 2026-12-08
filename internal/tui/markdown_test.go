package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func testStyler() (mdStyler, styles) {
	st := newStyles(themeFor("small", 0))
	base := lipgloss.NewStyle()
	return mdStyler{base: base, code: base.Italic(false).Underline(false).Foreground(lipgloss.Color("#E5C07B")), link: base.Underline(true), dim: st.dim}, st
}

func plain(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = stripANSI(l)
	}
	return out
}

func styleFlags(s lipgloss.Style) string {
	var f string
	if s.GetBold() {
		f += "b"
	}
	if s.GetItalic() {
		f += "i"
	}
	if s.GetStrikethrough() {
		f += "s"
	}
	if s.GetUnderline() {
		f += "u"
	}
	return f
}

func TestMarkdownInlineStyles(t *testing.T) {
	sty, _ := testStyler()
	frags := sty.inline("a **bold** and *it* `co*de` ~~gone~~ [site](https://x.io) ***both***")
	find := func(text string) (mdFrag, bool) {
		for _, f := range frags {
			if f.text == text {
				return f, true
			}
		}
		return mdFrag{}, false
	}
	// text -> flags: b bold, i italic, s strikethrough, u underline
	for text, flags := range map[string]string{
		"bold":  "b",
		"it":    "i",
		"gone":  "s",
		"site":  "u",
		"co*de": "", // inside a code span nothing is emphasis
		"both":  "bi",
	} {
		f, ok := find(text)
		if !ok {
			t.Errorf("no fragment %q in %+v", text, frags)
			continue
		}
		if got := styleFlags(f.style); got != flags {
			t.Errorf("%q: flags %q, want %q", text, got, flags)
		}
	}
	if _, ok := find(" (https://x.io)"); !ok {
		t.Error("a link keeps its address, so it can be copied")
	}
}

func TestMarkdownLeavesWhatIsNotMarkup(t *testing.T) {
	sty, _ := testStyler()
	for _, in := range []string{
		"use my_var_name and snake_case_words",
		"2 * 3 * 4 = 24",
		"an unclosed **bold stays",
		"an unclosed `code stays",
		"a [bracket] and (paren) alone",
		"path *.go and *.md",
		"price is 5 * and ~ done",
	} {
		var sb strings.Builder
		for _, f := range sty.inline(in) {
			sb.WriteString(f.text)
		}
		if got := sb.String(); got != in {
			t.Errorf("%q became %q", in, got)
		}
	}
	// an escaped mark is text
	var sb strings.Builder
	for _, f := range sty.inline(`\*not italic\*`) {
		sb.WriteString(f.text)
	}
	if sb.String() != "*not italic*" {
		t.Errorf("escape: %q", sb.String())
	}
}

func TestMarkdownBlocks(t *testing.T) {
	_, st := testStyler()
	text := "# Title\n\n- one\n- two with a very long line that has to wrap around the narrow width\n  - nested\n1. first\n2. second\n- [x] done\n\n> quoted\n\n---\n\n```go\nfmt.Println(\"hi\")\n\tindented()\n```\n\nLast **line**"
	lines := plain(renderMarkdown(text, 30, st.text, false, st))
	all := strings.Join(lines, "\n")
	for _, want := range []string{
		"Title", "• one", "• two with", "◦ nested", "1. first", "2. second", "☑ done",
		"▎ quoted", "────", "go", "│ fmt.Println(\"hi\")", "│     indented()", "Last line",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	for _, bad := range []string{"```", "**", "# Title", "[x]"} {
		if strings.Contains(all, bad) {
			t.Errorf("markup %q must not be shown:\n%s", bad, all)
		}
	}
	// the wrapped continuation of a list item stands under its text, not under the bullet
	if !strings.Contains(all, "\n  that has to") {
		t.Errorf("continuation of a list item:\n%s", all)
	}
	for _, l := range lines {
		if w := lipgloss.Width(l); w > 30 {
			t.Errorf("line of %d cells in a width of 30: %q", w, l)
		}
	}
}

func TestMarkdownWrapsByCellsAndKeepsEveryWord(t *testing.T) {
	_, st := testStyler()
	words := strings.Repeat("привет мир, это длинное сообщение ", 12)
	url := "https://example.com/" + strings.Repeat("a-very-long-path/", 6)
	text := words + url + "\n全角文字の行はセルの幅で折り返される全角文字の行はセルの幅で折り返される"
	for _, w := range []int{12, 20, 33, 80} {
		lines := plain(renderMarkdown(text, w, st.text, false, st))
		for _, l := range lines {
			if lipgloss.Width(l) > max(w, 8) {
				t.Fatalf("width %d: line of %d cells: %q", w, lipgloss.Width(l), l)
			}
		}
		joined := strings.Join(strings.Fields(strings.Join(lines, " ")), "")
		want := strings.Join(strings.Fields(strings.ReplaceAll(text, "\n", " ")), "")
		if joined != want {
			t.Errorf("width %d: text lost or changed\n got %q\nwant %q", w, joined, want)
		}
	}
}

// The answer is drawn while it is still being typed: a mark that is not closed yet must not
// swallow the rest, and nothing may panic at any prefix of the text.
func TestMarkdownIsSafeOnEveryPrefix(t *testing.T) {
	_, st := testStyler()
	text := "# Head\n**bold *both* text** and `code` [link](http://x.y) ~~s~~\n```go\nx := 1\n```\n- a\n  - b\n> q\n| a | b |\n|---|---|\n\\*"
	for n := 0; n <= len(text); n++ {
		prefix := text[:n] // the text is ASCII: every prefix is valid
		if len(renderMarkdown(prefix, 24, st.text, false, st)) == 0 {
			t.Fatalf("no lines for %q", prefix)
		}
		renderMarkdown(prefix, 24, st.dim, true, st)
	}
	lines := plain(renderMarkdown("intro\n```python\nprint(1)", 40, st.text, false, st))
	if !strings.Contains(strings.Join(lines, "\n"), "│ print(1)") {
		t.Errorf("an unclosed code block is still code: %q", lines)
	}
	lines = plain(renderMarkdown("**not closed yet and more text", 40, st.text, false, st))
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "**not closed") {
		t.Errorf("an unclosed mark stays as typed: %q", lines)
	}
}

func TestMarkdownInlineTripleBackticksAreNotABlock(t *testing.T) {
	_, st := testStyler()
	lines := plain(renderMarkdown("run ```ls -la``` now\nnext line", 40, st.text, false, st))
	if len(lines) != 2 || !strings.HasPrefix(lines[1], "next line") {
		t.Errorf("one-line triple backticks are not a fence: %q", lines)
	}
}

func TestMarkdownTableRowsKeepTheirColumns(t *testing.T) {
	_, st := testStyler()
	lines := plain(renderMarkdown("| name  | size |\n|-------|------|\n| a     | 1    |", 60, st.text, false, st))
	if len(lines) != 3 || lines[0] != "| name  | size |" || lines[2] != "| a     | 1    |" {
		t.Errorf("table rows: %q", lines)
	}
}

func TestAnswersAndThoughtsAreDrawnAsMarkdown(t *testing.T) {
	_, st := testStyler()
	lines := plain(renderEntry(entry{kind: eAssistant, text: "## Plan\n- **first** step\nuse `go test`", model: "m"}, 60, st))
	all := strings.Join(lines, "\n")
	for _, want := range []string{"● Plan", "• first step", "use go test", "↳ m"} {
		if !strings.Contains(all, want) {
			t.Errorf("answer lacks %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "**") || strings.Contains(all, "##") || strings.Contains(all, "`") {
		t.Errorf("markup is shown:\n%s", all)
	}
	th := plain(renderThought(entry{kind: eThought, text: "step one\n- **maybe** this\n1. or that"}, 60, st, true))
	all = strings.Join(th, "\n")
	for _, want := range []string{"thinking", "┊ step one", "┊ • maybe this", "┊ 1. or that"} {
		if !strings.Contains(all, want) {
			t.Errorf("thought lacks %q:\n%s", want, all)
		}
	}
}
