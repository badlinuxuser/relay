package tui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

// Markdown for the answers of the assistant and for the model's thoughts.
//
// It is written by hand, with no regular expressions: Go's regexp has no look-behind, and a
// scanner is also easier to keep safe on text that is still being typed (an unclosed ``` or **
// simply stays as it is until its closing mark arrives). Each line of the text is one block
// (the model's own line breaks are kept), and the lines are wrapped to the given width in
// terminal cells, not in bytes or runes, so Cyrillic and wide characters wrap correctly.
//
// Supported: # headings, - * + and 1. lists (nested, with [ ] and [x] tasks), > quotes, ---
// rules, ``` and ~~~ code blocks, | table rows (kept as they are), and inside a line: **bold**,
// *italic*, _italic_, ***both***, ~~strike~~, `code`, [text](url) and \ escapes.

type mdFrag struct {
	text  string
	style lipgloss.Style
}

type mdWord struct {
	frags []mdFrag
	width int
}

type mdFlags struct{ bold, italic, strike bool }

// mdStyler holds the styles of one rendering: base is the style of the plain text.
type mdStyler struct {
	base, code, link, dim lipgloss.Style
}

func (s mdStyler) withBase(b lipgloss.Style) mdStyler {
	s.base = b
	return s
}

func (s mdStyler) style(f mdFlags) lipgloss.Style {
	st := s.base
	if f.bold {
		st = st.Bold(true)
	}
	if f.italic {
		st = st.Italic(true)
	}
	if f.strike {
		st = st.Strikethrough(true)
	}
	return st
}

func isMdPunct(c rune) bool {
	return strings.ContainsRune("\\`*_{}[]()#+-.!~|>", c)
}

func indexRune(r []rune, c rune, from int) int {
	for i := from; i < len(r); i++ {
		if r[i] == c {
			return i
		}
	}
	return -1
}

func isWordRune(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) }

// mdOpens: a mark of n runes at i can open emphasis. The rune after it is not a space, and an
// underscore inside a word (snake_case) is not a mark.
func mdOpens(r []rune, i, n int) bool {
	if i+n >= len(r) || unicode.IsSpace(r[i+n]) {
		return false
	}
	if r[i] == '_' && i > 0 && isWordRune(r[i-1]) {
		return false
	}
	return true
}

// mdClose finds the mark (n runes of c) that closes emphasis opened just before from, or -1.
// The rune before a closing mark is not a space; a closing underscore is not followed by a
// letter or a digit; code spans and escaped runes are skipped.
func mdClose(r []rune, from int, c rune, n int) int {
	for j := from; j+n <= len(r); j++ {
		switch r[j] {
		case '\\':
			j++
			continue
		case '`':
			if k := indexRune(r, '`', j+1); k > j {
				j = k
			}
			continue
		}
		if r[j] != c {
			continue
		}
		run := true
		for k := 1; k < n; k++ {
			if r[j+k] != c {
				run = false
				break
			}
		}
		if !run || j == from || unicode.IsSpace(r[j-1]) {
			continue
		}
		if n == 1 && j+1 < len(r) && r[j+1] == c { // the first half of a double mark: not ours
			j++
			continue
		}
		if c == '_' && j+n < len(r) && isWordRune(r[j+n]) {
			continue
		}
		if n == 2 { // ***both***: the closing pair is the last two of the run
			for j+n < len(r) && r[j+n] == c {
				j++
			}
		}
		return j
	}
	return -1
}

// mdLink reads [text](url) at i: the text, the address and the index of the closing bracket.
func mdLink(r []rune, i int) (text, url string, end int, ok bool) {
	j := indexRune(r, ']', i+1)
	if j < 0 || j+1 >= len(r) || r[j+1] != '(' || j == i+1 {
		return "", "", 0, false
	}
	k := indexRune(r, ')', j+2)
	if k < 0 {
		return "", "", 0, false
	}
	url = strings.TrimSpace(string(r[j+2 : k]))
	if sp := strings.IndexByte(url, ' '); sp > 0 { // [text](url "title")
		url = url[:sp]
	}
	return string(r[i+1 : j]), url, k, true
}

// inline splits one line of Markdown into styled pieces.
func (s mdStyler) inline(line string) []mdFrag {
	return s.inlineRunes([]rune(line), mdFlags{}, 0)
}

func (s mdStyler) inlineRunes(r []rune, f mdFlags, depth int) []mdFrag {
	var out []mdFrag
	var buf []rune
	flush := func() {
		if len(buf) > 0 {
			out = append(out, mdFrag{string(buf), s.style(f)})
			buf = buf[:0]
		}
	}
	for i := 0; i < len(r); i++ {
		c := r[i]
		switch {
		case c == '\\' && i+1 < len(r) && isMdPunct(r[i+1]):
			buf = append(buf, r[i+1])
			i++

		case c == '`':
			if j := indexRune(r, '`', i+1); j > i+1 {
				flush()
				out = append(out, mdFrag{string(r[i+1 : j]), s.code})
				i = j
			} else {
				buf = append(buf, c)
			}

		case (c == '*' || c == '_') && i+1 < len(r) && r[i+1] == c && depth < 4:
			end := -1
			if mdOpens(r, i, 2) {
				end = mdClose(r, i+2, c, 2)
			}
			if end < 0 {
				buf = append(buf, c, c)
				i++
				break
			}
			flush()
			nf := f
			nf.bold = true
			out = append(out, s.inlineRunes(r[i+2:end], nf, depth+1)...)
			i = end + 1

		case (c == '*' || c == '_') && depth < 4:
			end := -1
			if mdOpens(r, i, 1) {
				end = mdClose(r, i+1, c, 1)
			}
			if end < 0 {
				buf = append(buf, c)
				break
			}
			flush()
			nf := f
			nf.italic = true
			out = append(out, s.inlineRunes(r[i+1:end], nf, depth+1)...)
			i = end

		case c == '~' && i+1 < len(r) && r[i+1] == '~' && depth < 4:
			end := -1
			if mdOpens(r, i, 2) {
				end = mdClose(r, i+2, '~', 2)
			}
			if end < 0 {
				buf = append(buf, c, c)
				i++
				break
			}
			flush()
			nf := f
			nf.strike = true
			out = append(out, s.inlineRunes(r[i+2:end], nf, depth+1)...)
			i = end + 1

		case c == '[':
			text, url, end, ok := mdLink(r, i)
			if !ok {
				buf = append(buf, c)
				break
			}
			flush()
			out = append(out, mdFrag{text, s.link})
			if url != "" && url != text {
				out = append(out, mdFrag{" (" + url + ")", s.dim})
			}
			i = end

		default:
			buf = append(buf, c)
		}
	}
	flush()
	return out
}

// mdWords cuts styled pieces into words; the pieces that touch each other (**bold**,) stay one word.
func mdWords(frags []mdFrag) []mdWord {
	var words []mdWord
	var cur []mdFrag
	curW := 0
	endWord := func() {
		if len(cur) > 0 {
			words = append(words, mdWord{frags: cur, width: curW})
			cur, curW = nil, 0
		}
	}
	for _, f := range frags {
		var buf []rune
		flushBuf := func() {
			if len(buf) > 0 {
				t := string(buf)
				cur = append(cur, mdFrag{t, f.style})
				curW += lipgloss.Width(t)
				buf = nil
			}
		}
		for _, c := range f.text {
			if c == ' ' || c == '\t' || c == '\n' {
				flushBuf()
				endWord()
				continue
			}
			buf = append(buf, c)
		}
		flushBuf()
	}
	endWord()
	return words
}

// splitWord cuts a word that is wider than a line (a long address, a path) into lines of w cells.
func splitWord(wd mdWord, w int) []mdWord {
	var out []mdWord
	var cur []mdFrag
	curW := 0
	for _, f := range wd.frags {
		var buf []rune
		for _, c := range f.text {
			cw := lipgloss.Width(string(c))
			if curW+cw > w && curW > 0 {
				if len(buf) > 0 {
					cur = append(cur, mdFrag{string(buf), f.style})
					buf = nil
				}
				out = append(out, mdWord{cur, curW})
				cur, curW = nil, 0
			}
			buf = append(buf, c)
			curW += cw
		}
		if len(buf) > 0 {
			cur = append(cur, mdFrag{string(buf), f.style})
		}
	}
	if len(cur) > 0 {
		out = append(out, mdWord{cur, curW})
	}
	return out
}

// mdLayout puts the words into lines of at most w cells and draws them.
func mdLayout(words []mdWord, w int) []string {
	var lines []string
	var cur strings.Builder
	curW := 0
	flush := func() {
		lines = append(lines, cur.String())
		cur.Reset()
		curW = 0
	}
	put := func(wd mdWord) {
		for _, f := range wd.frags {
			cur.WriteString(f.style.Render(f.text))
		}
		curW += wd.width
	}
	for _, wd := range words {
		if wd.width > w {
			if curW > 0 {
				flush()
			}
			parts := splitWord(wd, w)
			for i, p := range parts {
				put(p)
				if i < len(parts)-1 {
					flush()
				}
			}
			continue
		}
		switch {
		case curW == 0:
			put(wd)
		case curW+1+wd.width <= w:
			cur.WriteByte(' ')
			curW++
			put(wd)
		default:
			flush()
			put(wd)
		}
	}
	if curW > 0 || len(lines) == 0 {
		flush()
	}
	return lines
}

// hardWrap cuts a line of code or of a table at w cells, whatever is there.
func hardWrap(s string, w int) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	var cur []rune
	curW := 0
	for _, c := range s {
		cw := lipgloss.Width(string(c))
		if curW+cw > w && curW > 0 {
			out = append(out, string(cur))
			cur, curW = nil, 0
		}
		cur = append(cur, c)
		curW += cw
	}
	return append(out, string(cur))
}

// ---- blocks ------------------------------------------------------------------

func mdIndent(line string) int {
	n := 0
	for _, c := range line {
		switch c {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// mdHeading reads "# title" (up to six #): the level and the title, or 0.
func mdHeading(trim string) (int, string) {
	n := 0
	for n < len(trim) && trim[n] == '#' {
		n++
	}
	if n == 0 || n > 6 || n >= len(trim) || trim[n] != ' ' {
		return 0, ""
	}
	title := strings.TrimSpace(trim[n:])
	title = strings.TrimSpace(strings.TrimRight(title, "#"))
	return n, title
}

// mdIsRule: "---", "***", "___" (spaces allowed between the marks).
func mdIsRule(trim string) bool {
	s := strings.ReplaceAll(trim, " ", "")
	if len(s) < 3 {
		return false
	}
	c := s[0]
	if c != '-' && c != '*' && c != '_' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] != c {
			return false
		}
	}
	return true
}

// mdListItem reads "- item", "* item", "+ item" and "12. item". For a bullet the marker is
// empty (the level of the item chooses it), except for the task boxes.
func mdListItem(trim string) (marker, rest string, ok bool) {
	if len(trim) >= 2 && (trim[0] == '-' || trim[0] == '*' || trim[0] == '+') && trim[1] == ' ' {
		rest = strings.TrimSpace(trim[2:])
		switch {
		case strings.HasPrefix(rest, "[ ] "):
			return "☐", strings.TrimSpace(rest[4:]), true
		case strings.HasPrefix(rest, "[x] "), strings.HasPrefix(rest, "[X] "):
			return "☑", strings.TrimSpace(rest[4:]), true
		}
		return "", rest, true
	}
	i := 0
	for i < len(trim) && trim[i] >= '0' && trim[i] <= '9' {
		i++
	}
	if i > 0 && i <= 9 && i+1 < len(trim) && (trim[i] == '.' || trim[i] == ')') && trim[i+1] == ' ' {
		return trim[:i+1], strings.TrimSpace(trim[i+2:]), true
	}
	return "", "", false
}

func mdIsTableRule(trim string) bool {
	return strings.Trim(trim, "|-: ") == ""
}

// renderMarkdown draws text as lines no wider than w cells. base is the style of plain text;
// muted is for the model's thoughts: everything keeps the dim base colour.
func renderMarkdown(text string, w int, base lipgloss.Style, muted bool, st styles) []string {
	w = max(w, 8)
	sty := mdStyler{base: base, code: base, link: base.Underline(true), dim: st.dim}
	fence := base
	marker := base
	if !muted {
		sty.code = lipgloss.NewStyle().Foreground(lipgloss.Color("#E5C07B"))
		sty.link = st.accent.Underline(true)
		fence = st.gray
		marker = st.accent
	}
	var heading lipgloss.Style
	if muted {
		heading = base.Bold(true)
	} else {
		heading = st.accentBold
	}

	var out []string
	blank := func() {
		if len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
	}
	inFence := false
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \r")
		trim := strings.TrimLeft(line, " \t")

		if len(trim) >= 3 && (strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~")) &&
			(inFence || strings.Count(trim, trim[:3]) == 1) {
			if inFence {
				inFence = false
				continue
			}
			inFence = true
			if lang := strings.TrimSpace(strings.TrimLeft(trim, "`~")); lang != "" {
				out = append(out, "  "+st.dim.Render(lang))
			}
			continue
		}
		if inFence {
			for _, l := range hardWrap(strings.ReplaceAll(line, "\t", "    "), max(4, w-4)) {
				out = append(out, "  "+st.dim.Render("│ ")+fence.Render(l))
			}
			continue
		}

		if trim == "" {
			blank()
			continue
		}
		indent := min(mdIndent(line), 8)
		pad := strings.Repeat(" ", indent)

		if lvl, title := mdHeading(trim); lvl > 0 {
			hs := sty.withBase(heading)
			if lvl >= 3 && !muted {
				hs = sty.withBase(st.bold)
			}
			out = append(out, mdLayout(mdWords(hs.inline(title)), w)...)
			continue
		}
		if mdIsRule(trim) {
			out = append(out, st.dim.Render(strings.Repeat("─", min(w, 60))))
			continue
		}
		if strings.HasPrefix(trim, ">") {
			quote := strings.TrimSpace(strings.TrimLeft(trim, "> "))
			qs := sty.withBase(base.Italic(true))
			for _, l := range mdLayout(mdWords(qs.inline(quote)), max(8, w-2)) {
				out = append(out, st.soft.Render("▎ ")+l)
			}
			continue
		}
		if mk, rest, ok := mdListItem(trim); ok {
			if mk == "" {
				mk = []string{"•", "◦", "▪", "▪"}[min(indent/2, 3)]
			}
			hw := indent + lipgloss.Width(mk) + 1
			for i, l := range mdLayout(mdWords(sty.inline(rest)), max(8, w-hw)) {
				if i == 0 {
					out = append(out, pad+marker.Render(mk)+" "+l)
				} else {
					out = append(out, strings.Repeat(" ", hw)+l)
				}
			}
			continue
		}
		if strings.HasPrefix(trim, "|") && strings.Count(trim, "|") >= 2 {
			style := base
			if mdIsTableRule(trim) {
				style = st.dim
			}
			for _, l := range hardWrap(line, w) {
				out = append(out, style.Render(l))
			}
			continue
		}
		for _, l := range mdLayout(mdWords(sty.inline(trim)), max(8, w-indent)) {
			out = append(out, pad+l)
		}
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}
