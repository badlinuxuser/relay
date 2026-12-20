package tui

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

const (
	sidebarW   = 48
	transTicks = 14 // длительность анимации смены режима, тиков по 120 мс
)

var spin = []string{"·", "✢", "✳", "✶", "✻", "✽", "✻", "✶", "✳", "✢"}

func (m model) showSidebar() bool {
	if m.selecting { // the terminal selects whole rows: with the panel beside the chat it would be copied too
		return false
	}
	return m.width >= 104 && m.appSettings().Sidebar != "hidden"
}

// transition возвращает прогресс анимации смены режима (0..1) и признак «идёт».
func (m model) transition() (float64, bool) {
	if m.transFrom == "" {
		return 1, false
	}
	d := m.frame - m.transStart
	if d >= transTicks {
		return 1, false
	}
	x := float64(d) / transTicks
	return 1 - math.Pow(1-x, 3), true
}

// currentTheme это тема режима; во время смены режима цвета плавно перетекают.
func (m model) currentTheme() theme {
	to := themeFor(m.mode, m.frame)
	if p, on := m.transition(); on {
		return blendTheme(themeFor(m.transFrom, m.frame), to, p)
	}
	return to
}

func (m model) mainWidth() int {
	if m.showSidebar() {
		return m.width - sidebarW - 3
	}
	return m.width
}

// maxScroll это максимальная прокрутка вверх (в строках) для текущей ленты.
func (m model) maxScroll() int {
	st := newStyles(themeFor(m.mode, 0))
	return max(0, countLines(m.transcriptParts(m.mainWidth()-1, st))-m.bodyHeight())
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// wrapText переносит текст по словам; короткие строки сохраняются как есть
// (чтобы не ломать отступы в коде).
func wrapText(s string, w int) []string {
	if w < 8 {
		w = 8
	}
	s = strings.ReplaceAll(s, "\t", "    ")
	var out []string
	for _, para := range strings.Split(s, "\n") {
		para = strings.TrimRight(para, " \r")
		if runeLen(para) <= w {
			out = append(out, para)
			continue
		}
		cur, curLen := "", 0
		for _, word := range strings.Fields(para) {
			wl := runeLen(word)
			for wl > w {
				if curLen > 0 {
					out = append(out, cur)
					cur, curLen = "", 0
				}
				r := []rune(word)
				out = append(out, string(r[:w]))
				word = string(r[w:])
				wl = len(r) - w
			}
			switch {
			case curLen == 0:
				cur, curLen = word, wl
			case curLen+1+wl <= w:
				cur += " " + word
				curLen += 1 + wl
			default:
				out = append(out, cur)
				cur, curLen = word, wl
			}
		}
		if curLen > 0 {
			out = append(out, cur)
		}
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

func padRight(s string, w int) string {
	n := lipgloss.Width(s)
	if n > w {
		return lipgloss.NewStyle().MaxWidth(w).Render(s)
	}
	return s + strings.Repeat(" ", w-n)
}

// paintLine обрезает строку по ширине и заливает фоном темы: после каждого сброса
// стиля фон включается заново, а хвост добивается пробелами.
func paintLine(line string, width int, bgSeq string) string {
	line = lipgloss.NewStyle().MaxWidth(width).Render(line)
	if bgSeq == "" {
		return line
	}
	pad := max(0, width-lipgloss.Width(line))
	line = strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+bgSeq)
	return bgSeq + line + strings.Repeat(" ", pad) + "\x1b[0m"
}

// ---- лента -------------------------------------------------------------------

func renderEntry(e entry, w int, st styles) []string {
	e.text, e.result = cleanText(e.text), cleanText(e.result)
	body := max(8, w-2)
	var out []string
	switch e.kind {
	case eUser:
		for i, l := range wrapText(e.text, body) {
			p := "  "
			if i == 0 {
				p = st.accentBold.Render("❯ ")
			}
			out = append(out, p+st.bold.Render(l))
		}
		out = append(out, "")

	case eAssistant:
		for i, l := range renderMarkdown(e.text, body, st.text, false, st) {
			p := "  "
			if i == 0 {
				p = st.accent.Render("● ")
			}
			out = append(out, p+l)
		}
		if e.model != "" {
			out = append(out, "  "+st.dim.Render("↳ "+e.model))
		}
		out = append(out, "")

	case eTool:
		who := ""
		if e.team && e.model != "" { // Ultra-Coding: which model acts
			who = " · " + e.model
		}
		head := st.soft.Render("⚙ ") + st.gray.Render(e.tool) + st.dim.Render(who) + " " + st.dim.Render(shorten(e.text, max(8, body-runeLen(e.tool)-runeLen(who)-2)))
		out = append(out, head)
		if e.result != "" {
			rs := st.dim
			if e.isErr {
				rs = st.red
			}
			rl := strings.Split(strings.TrimRight(strings.ReplaceAll(e.result, "\t", "    "), "\n"), "\n")
			for i, l := range rl {
				if i >= 6 {
					out = append(out, "    "+st.dim.Render(fmt.Sprintf("… %d more lines", len(rl)-i)))
					break
				}
				out = append(out, "    "+rs.Render(shorten(l, max(8, w-6))))
			}
		}

	case eTeamActivity:
		label, style := "TEAM", st.soft
		switch e.activity {
		case "member":
			label, style = "MEMBER", st.accentBold
		case "plan":
			label, style = "PLAN", st.accentBold
		case "task":
			label, style = "TASK", lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")).Bold(true)
		case "call":
			label, style = "CALL", lipgloss.NewStyle().Foreground(lipgloss.Color("#60A5FA"))
		case "working":
			label, style = "WORKING", lipgloss.NewStyle().Foreground(lipgloss.Color("#9CA3AF"))
		case "retry":
			label, style = "RETRY", lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A524")).Bold(true)
		case "result":
			label, style = "RESULT", lipgloss.NewStyle().Foreground(lipgloss.Color("#67DD8A"))
		case "review":
			label, style = "REVIEW", lipgloss.NewStyle().Foreground(lipgloss.Color("#45C7C7")).Bold(true)
		case "failed":
			label, style = "FAILED", st.red
		}
		who := ""
		if e.model != "" {
			who = " · " + e.model
		}
		out = append(out, "  "+style.Render("◆ "+label)+st.dim.Render(who))
		for _, l := range wrapText(e.text, body) {
			out = append(out, "    "+st.text.Render(l))
		}
		out = append(out, "")
	case eNotice:
		for _, l := range wrapText(e.text, body) {
			out = append(out, st.dim.Render("· "+l))
		}

	case eError:
		for i, l := range wrapText(e.text, body) {
			p := "  "
			if i == 0 {
				p = "✗ "
			}
			out = append(out, st.red.Render(p+l))
		}
	}
	return out
}

func (m model) transcript(w int, st styles) []string {
	var lines []string
	for _, p := range m.transcriptParts(w, st) {
		lines = append(lines, p...)
	}
	return lines
}

// ---- боковая панель ----------------------------------------------------------

func (m model) modelLabel() string {
	if m.streaming && m.curModel != "" {
		return m.curModel
	}
	if m.mode == "ultra" && m.sess != nil && m.sess.Model != "" {
		return m.sess.Model
	}
	if m.mode == "ultra" && m.curModel != "" {
		return m.curModel // keep the resolved Team Leader visible after the stream ends
	}
	if m.sess != nil && m.sess.Model != "" {
		return m.sess.Model
	}
	if m.status != nil && m.status.DefaultModel != "" { // what is really used: installed, with a key
		return m.status.DefaultModel
	}
	return "—"
}

type runRow struct{ name, note, dot string }

// runningList is what the side panel shows under "processes": the processes that
// run now, plus local servers that answer but are not in the config (LM Studio, ...).
func (m model) runningList() []runRow {
	if m.status == nil {
		return nil
	}
	var out []runRow
	seen := map[string]bool{}
	models := map[string]int{}
	for _, sv := range m.status.Servers {
		models[sv.Name] = sv.Models
	}
	count := func(n int) string { // the servers listed here run on this computer
		if n == 1 {
			return "1 local model"
		}
		return fmt.Sprintf("%d local models", n)
	}
	for _, p := range procsRunning(m.status) {
		seen[p.Name] = true
		r := runRow{name: p.Name, dot: "●"}
		switch {
		case p.State == "starting":
			r.dot, r.note = "○", "starting…"
		case models[p.Name] > 0:
			r.note = count(models[p.Name])
		case p.External:
			r.note = "running"
		default:
			r.note = "ready"
		}
		out = append(out, r)
	}
	for _, sv := range m.status.Servers {
		if !seen[sv.Name] {
			out = append(out, runRow{name: sv.Name, dot: "●", note: count(sv.Models)})
		}
	}
	return out
}

func shortLeft(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n+1:])
}

func (m model) sidebar(w, h int, th theme, st styles) []string {
	var lines []string
	now := m.now()

	set := m.sprites[spriteKey(m.mode)]
	if set == nil {
		set = m.sprites["small"]
	}
	mood := m.mc.frame(now)
	if m.appSettings().Mascot {
		// room is the number of rows the picture may take: what is left below the blocks that follow it
		room := h - 14 - max(1, len(m.runningList())) - m.extHeight()
		var art []string
		switch {
		case m.mv.pack != nil:
			art = m.packArt(min(w-2, 44), min(room, 18), w-2, mood, th.card)
		case strings.TrimSpace(m.legacyArt()) != "":
			art = strings.Split(m.legacyArt(), "\n")
		default:
			if cols, rows := set.size(mood); rows > 0 && room >= rows {
				var drawn string
				if p, on := m.transition(); on {
					scan := mixHex(th.accent, "#FFFFFF", 0.6)
					drawn = renderSprite(set, m.sprites[spriteKey(m.transFrom)], mood, m.frame, th.card, int(p*float64(cols)), scan)
				} else {
					drawn = renderSprite(set, nil, mood, m.frame, th.card, -1, "")
				}
				art = strings.Split(drawn, "\n")
			}
		}
		if len(art) > 0 {
			lines = append(lines, "")
			for _, l := range art {
				lines = append(lines, " "+st.accent.Render(lipgloss.NewStyle().MaxWidth(w-2).Render(l)))
			}
			lines = append(lines, "")
		}

		label, say := m.mc.caption(now)
		lines = append(lines, " "+st.accentBold.Render("◆ "+label))
		if say != "" {
			for i, l := range wrapText(say, w-2) {
				if i >= 2 {
					break
				}
				lines = append(lines, " "+st.dim.Render(l))
			}
		}
		if m.mv.err != "" {
			lines = append(lines, " "+st.dim.Render(shorten("mascot: "+m.mv.err, w-2)))
		}
	}

	sep := st.dim.Render(strings.Repeat("─", w))
	kv := func(k, v string) string {
		return " " + st.dim.Render(fmt.Sprintf("%-9s", k)) + v
	}
	agent := "off"
	if m.sess != nil && m.sess.Agent {
		agent = "on"
	}
	leadKey, teamKey, teamValue := "model", "agent", agent
	if m.mode == "ultra" {
		teamKey = "team"
		leadKey = "lead"
		teamSize := 1 // the leader is part of the team count
		if m.sess != nil {
			teamSize += len(m.sess.Team)
		}
		unit := "models"
		if teamSize == 1 {
			unit = "model"
		}
		teamValue = fmt.Sprintf("%d %s", teamSize, unit)
	}
	if m.appSettings().SidebarSections.Overview {
		lines = append(lines, sep,
			kv("mode", st.accentBold.Render(displayModeName(m.mode))),
			kv(leadKey, st.text.Render(shorten(m.modelLabel(), w-11))),
			kv(teamKey, st.text.Render(teamValue)),
			kv("folder", st.text.Render(shortLeft(shortPath(m.folder()), w-11))),
			kv("tokens", st.text.Render(humanTokens(m.totIn)+" / "+humanTokens(m.totOut))),
			kv("context", st.text.Render(humanTokens(m.ctxTokens))),
			kv("cost", st.text.Render(fmt.Sprintf("$%.4f", m.totCost))),
		)
	}

	// processes that are running now (started by Relay or by you): Ollama, llama.cpp, LM Studio, ...
	if m.status != nil && m.appSettings().SidebarSections.Processes {
		lines = append(lines, sep, " "+st.gray.Render("processes"))
		run := m.runningList()
		if len(run) == 0 {
			lines = append(lines, " "+st.dim.Render("Nothing running :)"))
		}
		for _, r := range run {
			lines = append(lines, " "+st.accent.Render(r.dot)+" "+st.text.Render(r.name)+" "+st.dim.Render(r.note))
		}
	}

	// MCP servers and skills
	if rows := m.extRows(); len(rows) > 0 && m.appSettings().SidebarSections.Extensions {
		lines = append(lines, sep, " "+st.gray.Render("extensions"))
		for _, r := range rows {
			lines = append(lines, " "+st.accent.Render(r.dot)+" "+st.text.Render(shorten(r.name, max(6, w-16)))+" "+st.dim.Render(r.note))
		}
	}

	if len(lines) > h {
		lines = lines[:h]
	}
	return lines
}

// ---- шапка, ввод, подсказки --------------------------------------------------

func (m model) header(st styles) string {
	agent := "off"
	if m.sess != nil && m.sess.Agent {
		agent = "on"
	}
	modeLabel := st.accent.Render(displayModeName(m.mode))
	if m.mode == "ultra" {
		modeLabel = m.ultraLabel()
	}
	if _, on := m.transition(); on {
		modeLabel = st.dim.Render(displayModeName(m.transFrom)) + st.dim.Render(" → ") + st.accentBold.Render(displayModeName(m.mode))
	}
	teamLabel, teamValue := "agent ", agent
	if m.mode == "ultra" {
		teamLabel = "team "
		teamSize := 1
		if m.sess != nil {
			teamSize += len(m.sess.Team)
		}
		unit := "models"
		if teamSize == 1 {
			unit = "model"
		}
		teamValue = fmt.Sprintf("%d %s", teamSize, unit)
	}
	s := " " + st.accentBold.Render("◆ Relay") + "  " +
		st.dim.Render("mode ") + modeLabel + "  " +
		st.dim.Render(teamLabel) + st.text.Render(teamValue)
	if m.cl == nil {
		s += st.dim.Render("  connecting…")
	}
	if !m.showSidebar() && m.appSettings().Mascot {
		label, _ := m.mc.caption(m.now())
		s += "  " + st.dim.Render("· "+label)
	}
	return s
}

func (m model) footer(th theme, st styles) []string {
	w := m.width - 2
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1).Width(w)
	border := th.accent
	if m.streaming {
		border = th.soft
	}
	if m.approval != nil {
		border = colRed
	}
	box = box.BorderForeground(lipgloss.Color(border))
	return strings.Split(box.Render(strings.Join(m.inputRows(st), "\n")), "\n")
}

func (m model) hint(st styles) string {
	if m.selecting {
		return " " + st.accent.Render("▌") + " " + st.gray.Render("select mode") +
			st.dim.Render(": select with the mouse and copy as usual; any key to leave")
	}
	if m.approval != nil {
		return " " + st.red.Render("⚠") + " " + st.gray.Render("waiting for your decision") + st.dim.Render("  ↑↓ choose · enter confirm")
	}
	if m.scroll > 0 {
		return " " + st.soft.Render("↑") + " " + st.gray.Render(fmt.Sprintf("scrolled up %d lines", min(m.scroll, m.maxScroll()))) +
			st.dim.Render("  end to go back down")
	}
	if m.streaming {
		return " " + st.accent.Render(spin[m.frame%len(spin)]) + " " + st.gray.Render("working…") + st.dim.Render("  esc to stop")
	}
	return " " + st.dim.Render("enter send · ctrl+t mode · ctrl+a agent · f2 select text · /help")
}

// ---- сборка экрана -----------------------------------------------------------

// View draws the interface. A panic while drawing is caught: it is written to crash.log and the
// interface goes on, instead of the whole program ending.
func (m model) View() (out string) {
	defer func() {
		if r := recover(); r != nil {
			logCrash("View", r)
			out = "Relay caught an error while drawing and wrote it to crash.log in the Relay folder.\nPress ctrl+c to quit, or any key to go on."
		}
	}()
	return m.view()
}

func (m model) view() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	th := m.currentTheme()
	st := newStyles(th)
	bgSeq := bgSequence(th.bg)

	bodyH := m.bodyHeight()
	mainW := m.mainWidth()

	rows := m.feedRows(mainW, bodyH, st)

	var side []string
	if m.showSidebar() {
		side = m.sidebar(sidebarW-1, bodyH, th, st)
	}

	out := make([]string, 0, m.height)
	out = append(out, paintLine(m.header(st), m.width, bgSeq))
	for i := 0; i < bodyH; i++ {
		left := rows[i]
		row := padRight(left, mainW)
		if m.showSidebar() {
			right := ""
			if i < len(side) {
				right = side[i]
			}
			row += " " + st.dim.Render("│") + " " + padRight(right, sidebarW)
		}
		out = append(out, paintLine(row, m.width, bgSeq))
	}
	for _, l := range m.footer(th, st) {
		out = append(out, paintLine(l, m.width, bgSeq))
	}
	out = append(out, paintLine(m.hint(st), m.width, bgSeq))
	return strings.Join(out, "\n")
}

// humanTokens writes a token count short: 950, 12.3k, 7.66M.
func humanTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprintf("%d", n)
}

// feedRows is what the left column shows: the end of the conversation (or the part you scrolled to),
// with a list (sessions, models, agent question) covering the bottom when one is open.
// One string per screen row, not yet padded.
func (m model) feedRows(mainW, bodyH int, st styles) []string {
	parts := m.transcriptParts(mainW-1, st) // the progress line of a build is its last part
	total := countLines(parts)
	maxScroll := max(0, total-bodyH)
	scroll := min(m.scroll, maxScroll)
	start := max(0, total-bodyH-scroll)
	end := min(total, start+bodyH)
	visible := windowOf(parts, start, end)

	var pick []string
	if m.approval != nil {
		pick = m.approvalLines(mainW-1, bodyH, st)
	} else {
		pick = m.overlayLines(mainW-1, bodyH, st) // sessions, running processes, models, the Ultra-Coding lists
	}
	rows := make([]string, bodyH)
	for i := range rows {
		if i < len(visible) {
			rows[i] = visible[i]
		}
		if k := i - (bodyH - len(pick)); pick != nil && k >= 0 {
			rows[i] = pick[k]
		}
	}
	return rows
}
