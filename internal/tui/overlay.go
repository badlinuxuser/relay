package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"relay/internal/client"
	"relay/internal/proto"
)

// Lists above the input line, used for everything you choose from: the model list
// (/models), saved sessions (/sessions), running servers (/stop) and the agent's
// questions (allow / always / deny). Each row is a "button": move with ↑ ↓ and press
// enter, or click it with the mouse.

type ovKind int

const (
	ovNone ovKind = iota
	ovSessions
	ovStop
	ovUltraWarn     // Ultra-Coding: the warning, with the buttons Agree and Cancel
	ovUltraSize     // Ultra-Coding: how many models (2 to 8)
	ovUltraModel    // Ultra-Coding: choose one model of the team
	ovDeleteSession // /sessions, key d: "are you sure?" with the buttons No and Yes
)

func (k ovKind) isUltra() bool { return k == ovUltraWarn || k == ovUltraSize || k == ovUltraModel }

// overlay is a list opened by a command (the model list is driven by the input line instead).
type overlay struct {
	kind  ovKind
	items []pickItem
	sel   int
	head  string // the heading of the Ultra-Coding lists
	text  string // a paragraph under the heading (the warning)
	// target is the session that the confirmation of ovDeleteSession is about.
	target, targetTitle string
}

// activeList is the list that is on screen now.
type activeList struct {
	kind  string // "overlay" | "models"
	head  string
	note  []string // lines between the head and the rows
	items []pickItem
	sel   int
	empty string
}

// listDraw is a drawn list and where its rows are (for mouse clicks).
type listDraw struct {
	lines []string
	first int // index in lines of the first visible row
	start int // index in items of the first visible row
	rows  int // number of visible rows
}

func listStart(n, sel, rows int) int {
	if sel >= rows {
		return sel - rows + 1
	}
	return 0
}

func drawList(a activeList, w, maxH int, st styles) listDraw {
	n := len(a.items)
	lines := []string{st.dim.Render(a.head)}
	lines = append(lines, a.note...)
	rows := min(n, pickMaxRows, max(1, maxH-len(lines)-1))
	if n == 0 && a.empty != "" {
		lines = append(lines, st.dim.Render("  "+a.empty))
	}
	d := listDraw{first: len(lines), rows: rows}
	d.start = listStart(n, a.sel, rows)
	idW := 0
	for _, it := range a.items {
		idW = max(idW, runeLen(it.label()))
	}
	idW = min(idW, max(12, w/2))
	for i := d.start; i < d.start+rows && i < n; i++ {
		it := a.items[i]
		id := padRight(shorten(it.label(), idW), idW)
		label := "  " + id
		detail := strings.TrimSpace(it.desc)
		if detail != "" {
			label += "  " + detail
		}
		if i == a.sel {
			// OpenCode-inspired row selection: a quiet, full-width highlight rather
			// than a bright button or a boxed card.
			row := lipgloss.NewStyle().
				Foreground(lipgloss.Color("#F1F4F6")).
				Background(lipgloss.Color(st.sel)).
				Bold(true).Width(max(1, w-2)).MaxWidth(max(1, w-2)).Render("❯ " + label[2:])
			lines = append(lines, row)
		} else {
			lines = append(lines, "  "+st.text.Render(id)+"  "+st.dim.Render(detail))
		}
	}
	d.lines = lines
	return d
}

// active returns the list to show (the agent question has its own drawing, see approval.go).
func (m model) active(w int, st styles) (activeList, bool) {
	switch {
	case m.ov.kind != ovNone:
		items := m.overlayItems()
		a := activeList{kind: "overlay", items: items, sel: min(m.ov.sel, max(0, len(items)-1))}
		switch m.ov.kind {
		case ovSessions:
			a.head = fmt.Sprintf("sessions %d/%d · ↑↓ select · enter open · d delete · click a row · esc close", a.sel+1, len(a.items))
		case ovStop:
			a.head = fmt.Sprintf("running %d/%d · ↑↓ select · enter stop · click a row · esc close", a.sel+1, len(a.items))
		case ovUltraWarn, ovUltraSize, ovUltraModel, ovDeleteSession:
			a.head = m.ov.head
			if m.ov.kind == ovUltraModel {
				a.empty = "no models match"
			}
			if m.ov.text != "" {
				for _, l := range wrapText(m.ov.text, max(20, w-2)) {
					a.note = append(a.note, st.dim.Render("  "+l))
				}
			}
		}
		return a, true
	case m.pickerOpen():
		items := m.pickerItems()
		sel := m.pickSelected(items)
		pos := 0
		if len(items) > 0 {
			pos = sel + 1
		}
		a := activeList{
			kind: "models", sel: sel, items: items,
			head: fmt.Sprintf("models %d/%d · ↑↓ select · tab fill · enter use · esc close", pos, len(items)),
		}
		if m.catBusy && m.models == nil {
			a.empty = "loading models…"
		} else {
			a.empty = "no models match"
		}
		return a, true
	}
	return activeList{}, false
}

// overlayItems is the list of the open overlay, filtered by whatever is typed in the input line.
// Only the Ultra-Coding model step supports this (like /models); the short warning and size
// lists do not need it and keep taking every key for navigation.
func (m model) overlayItems() []pickItem {
	if m.ov.kind != ovUltraModel {
		return m.ov.items
	}
	words := strings.Fields(strings.ToLower(strings.TrimSpace(m.input.Value())))
	if len(words) == 0 {
		return m.ov.items
	}
	match := func(text string) bool {
		text = strings.ToLower(text)
		for _, w := range words {
			if !strings.Contains(text, w) {
				return false
			}
		}
		return true
	}
	var out []pickItem
	for _, it := range m.ov.items {
		if match(it.label() + " " + it.desc) {
			out = append(out, it)
		}
	}
	return out
}

// overlayLines draws the active list for the view; nil if there is none.
func (m model) overlayLines(w, maxH int, st styles) []string {
	a, ok := m.active(w, st)
	if !ok {
		return nil
	}
	return drawList(a, w, maxH, st).lines
}

// ---- keys --------------------------------------------------------------------

// overlayKey handles a key while an agent question or a list is open.
// handled=false lets the key go on (typing into the input line).
func (m *model) overlayKey(key string) (handled bool, cmd tea.Cmd) {
	if m.approval != nil {
		if m.approvalCompose {
			if key == "esc" {
				m.approvalCompose = false
				m.input.SetValue("")
				return true, nil
			}
			return false, nil // type the replacement instruction into the normal input line
		}
		if decision := m.approvalKey(key); decision != "" {
			if decision == "steer" || decision == "other" {
				m.approvalCompose = true
				m.input.SetValue("")
				m.input.CursorEnd()
				return true, nil
			}
			return true, m.decide(decision)
		}
		return true, nil // nothing else works while the agent waits
	}
	if m.ov.kind == ovNone {
		return false, nil
	}
	searchable := m.ov.kind == ovUltraModel // like /models: typing filters the list
	n := len(m.overlayItems())
	switch key {
	case "up":
		if n > 0 {
			m.ov.sel = (m.ov.sel + n - 1) % n
		}
		return true, nil
	case "down":
		if n > 0 {
			m.ov.sel = (m.ov.sel + 1) % n
		}
		return true, nil
	case "enter":
		return true, m.chooseOverlay()
	case "d":
		if m.ov.kind == ovSessions {
			return true, m.askDeleteSession()
		}
	case "esc":
		if m.ov.kind.isUltra() {
			m.ultraCancel("Ultra-Coding cancelled. Nothing was changed.")
		}
		if m.ov.kind == ovDeleteSession { // backing out of the question goes back to the list
			m.ov = overlay{}
			if m.cl != nil {
				return true, sessionsCmd(m.cl)
			}
			return true, nil
		}
		m.ov = overlay{}
		if searchable {
			m.input.SetValue("") // the search text belongs to this step only
		}
		return true, nil
	}
	if searchable {
		return false, nil // let the key reach the input line below: typing filters the list
	}
	return true, nil
}

// decide answers the agent's question.
func (m *model) decide(decision string) tea.Cmd {
	if m.approval == nil || m.cl == nil {
		return nil
	}
	ev := m.approval
	id := ev.CallID
	m.approval, m.appSel, m.approvalCompose = nil, 0, false
	m.mc.react("noticed", 1500*time.Millisecond, "")
	if ev.Tool == "oauth_connect" && strings.HasPrefix(id, "oauth:") {
		server := strings.TrimPrefix(id, "oauth:")
		if decision != "allow" && decision != "always" {
			m.addNotice("OAuth connection cancelled.")
			return nil
		}
		return authStartCmd(m.cl, server)
	}
	return approveCmd(m.cl, id, decision)
}

// chooseOverlay acts on the selected row of a list opened by a command.
func (m *model) chooseOverlay() tea.Cmd {
	items := m.overlayItems() // compute before the overlay (and its filter) is cleared
	o := m.ov
	m.ov = overlay{}
	if o.kind == ovUltraModel {
		m.input.SetValue("") // the search text belongs to this step only
	}
	if o.sel < 0 || o.sel >= len(items) || m.cl == nil {
		return nil
	}
	it := items[o.sel]
	switch o.kind {
	case ovSessions:
		return loadCmd(m.cl, it.id, m.cwd)
	case ovStop:
		return procCmd(m.cl, it.id, "stop")
	case ovDeleteSession:
		if it.id != "yes" {
			return sessionsCmd(m.cl) // "No": back to the list, nothing was changed
		}
		return deleteSessionCmd(m.cl, o.target, o.targetTitle)
	case ovUltraWarn:
		if it.id != "agree" {
			m.ultraCancel("Ultra-Coding cancelled. Nothing was changed.")
			return nil
		}
		return m.ultraAfterWarning()
	case ovUltraSize:
		n, _ := strconv.Atoi(it.id)
		return m.ultraAfterSize(n)
	case ovUltraModel:
		return m.ultraAfterModel(it.id)
	}
	return nil
}

// ---- mouse -------------------------------------------------------------------

// click handles a left click at screen cell (x, y). It returns false if the click
// was not on a row of the open list.
func (m *model) click(x, y int) (bool, tea.Cmd) {
	w := m.mainWidth() - 1
	st := newStyles(themeFor(m.mode, 0))
	if x >= m.mainWidth() {
		return false, nil
	}
	bodyH := m.bodyHeight()
	if m.approval != nil {
		lines := m.approvalLines(w, bodyH, st)
		options := approvalOptionsFor(m.approval)
		n := len(options)
		i := y - 1 - (bodyH - len(lines)) - (len(lines) - n) // the options are the last n lines
		if i < 0 || i >= n {
			return true, nil // clicks elsewhere do nothing while the agent waits
		}
		if options[i].decision == "steer" || options[i].decision == "other" {
			m.approvalCompose = true
			m.input.SetValue("")
			m.input.CursorEnd()
			return true, nil
		}
		return true, m.decide(options[i].decision)
	}
	a, ok := m.active(w, st)
	if !ok {
		return m.clickAnswerButtons(x, y, w, bodyH, st)
	}
	d := drawList(a, w, bodyH, st)
	k := y - 1 - (bodyH - len(d.lines)) // line of the list under the click (row 0 of the screen is the header)
	i := k - d.first
	if i < 0 || i >= d.rows || d.start+i >= len(a.items) {
		return false, nil
	}
	idx := d.start + i
	if a.kind == "overlay" {
		m.ov.sel = idx
		return true, m.chooseOverlay()
	}
	m.pickSel = idx // models
	m.input.SetValue("")
	return true, m.useModel(a.items[idx].id)
}

// ---- opening lists -----------------------------------------------------------

type stopListMsg struct{ procs []proto.ProcInfo }

func stopListCmd(m model) tea.Cmd {
	cl := m.cl
	return func() tea.Msg {
		st, err := cl.Status()
		if err != nil {
			return errMsg{err}
		}
		return stopListMsg{procs: st.Processes}
	}
}

func isRunning(p proto.ProcInfo) bool { return p.State == "ready" || p.State == "starting" }

func (m *model) openStopList(procs []proto.ProcInfo) {
	var items []pickItem
	for _, p := range procs {
		if !isRunning(p) {
			continue
		}
		desc := p.State
		if p.External {
			desc = "running outside Relay"
		}
		items = append(items, pickItem{id: p.Name, title: p.Name, desc: desc})
	}
	if len(items) == 0 {
		m.addNotice("Nothing is running :)")
		return
	}
	m.ov = overlay{kind: ovStop, items: items}
}

func (m *model) openSessions(list []proto.SessionInfo) {
	var items []pickItem
	for _, s := range list {
		current := m.sess != nil && s.ID == m.sess.ID
		if (s.Title == "" || s.Title == "New session") && !current {
			continue // empty sessions are only noise
		}
		if len(items) >= 30 {
			break
		}
		desc := s.Updated.Local().Format("Jan 2 15:04") + " · " + s.Mode
		if n := s.TokensIn + s.TokensOut; n > 0 {
			desc += fmt.Sprintf(" · %d tok · $%.4f", n, s.Cost)
		}
		if current {
			desc += " · current"
		}
		title := s.Title
		if title == "" || title == "New session" {
			title = "(empty)"
		}
		items = append(items, pickItem{id: s.ID, title: title, desc: desc})
	}
	if len(items) == 0 {
		m.addNotice("No saved sessions")
		return
	}
	m.ov = overlay{kind: ovSessions, items: items}
}

// askDeleteSession opens the confirmation for the selected row of the sessions list. The answer that
// is selected at first is "No": a stray enter must not delete anything.
func (m *model) askDeleteSession() tea.Cmd {
	items := m.overlayItems()
	if m.ov.sel < 0 || m.ov.sel >= len(items) {
		return nil
	}
	it := items[m.ov.sel]
	title := it.label()
	extra := ""
	if m.sess != nil && it.id == m.sess.ID {
		extra = " It is the session that is open now: a new one will be started."
	}
	m.ov = overlay{
		kind: ovDeleteSession,
		head: "delete this session? ↑↓ select · enter confirm · esc back",
		text: fmt.Sprintf("Are you sure you want to delete \u201c%s\u201d? The conversation and the files that the agent saved for it (the context of earlier internal sessions, notes) will be removed for good. This cannot be undone.%s",
			shorten(title, 60), extra),
		items:       []pickItem{{id: "no", title: "No, keep it"}, {id: "yes", title: "Yes, delete it"}},
		target:      it.id,
		targetTitle: title,
	}
	return nil
}

// sessionDeletedMsg is the answer of the backend to a deletion asked for with the d key.
type sessionDeletedMsg struct {
	id, title string
	err       error
}

func deleteSessionCmd(cl *client.Client, id, title string) tea.Cmd {
	return func() tea.Msg {
		return sessionDeletedMsg{id: id, title: title, err: cl.DeleteSession(id)}
	}
}

// procsRunning is the text for the side panel: names of the running servers.
func procsRunning(st *proto.StatusResp) []proto.ProcInfo {
	var out []proto.ProcInfo
	if st == nil {
		return nil
	}
	for _, p := range st.Processes {
		if isRunning(p) {
			out = append(out, p)
		}
	}
	return out
}
