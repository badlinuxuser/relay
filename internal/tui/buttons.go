package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"relay/internal/proto"
)

// Two buttons under the answers of the model in the ordinary chat, in the text itself, with no frame:
//
//	❯ ✎ Writing the tools or skills
//	  ULTRA-CODE
//
// Both switch the agent on. The first sends a request that tells the model that the user wants to write
// a tool or a skill, and the model asks which one. The second works like /mode ultra: the warning with
// buttons, then the number of models, then the models, and after that the user says what to do.
// They are a list of two rows at the end of the feed, right under the answer, and scroll with it; click a row, choose with ↑ ↓ and enter, or press alt+1 / alt+2.
// They are not shown with the agent, in Ultra-Coding, or when the setting is off.

const (
	btnWriteLabel = "✎ Writing the tools or skills"
	btnUltraLabel = "ULTRA-CODE"
	writeToolsAsk = "I want to write a tool or a skill for Relay. First ask me one short question: what should it do? Do not build anything and do not use any tool until I answer."
)

// buttonKey lets the arrow keys control the buttons, which are a list of two rows. It works only while
// they are shown and the input line is empty, so typing is never disturbed: ↓ chooses the first button,
// ↑ ↓ move, ↑ on the first lets go (and a new ↑ recalls the history as usual), enter presses the
// chosen one, esc lets go. Any other key lets go of the choice and is handled as usual.
func (m *model) buttonKey(key string) (bool, tea.Cmd) {
	if !m.answerButtonsVisible() || m.input.Value() != "" {
		m.btnSel = 0
		return false, nil
	}
	switch key {
	case "down":
		if m.btnSel == 0 {
			m.btnSel = 1
		} else {
			m.btnSel = min(2, m.btnSel+1)
		}
		return true, nil
	case "up":
		if m.btnSel == 0 {
			return false, nil // nothing chosen: ↑ is the history of the input line
		}
		m.btnSel--
		return true, nil
	case "enter":
		if m.btnSel == 0 {
			return false, nil
		}
		sel := m.btnSel
		m.btnSel = 0
		if sel == 1 {
			return true, m.writeToolsButton()
		}
		return true, m.startUltra(false)
	case "esc":
		if m.btnSel != 0 {
			m.btnSel = 0
			return true, nil
		}
	}
	m.btnSel = 0
	return false, nil
}

// answerButtonsVisible: the buttons are under the last answer of the model.
func (m model) answerButtonsVisible() bool {
	if m.cl == nil || m.sess == nil || m.streaming || m.approval != nil || m.ov.kind != ovNone || m.uflow != nil {
		return false
	}
	if m.mode == "ultra" || m.boomActive() || m.pickerOpen() || m.selecting {
		return false
	}
	if !m.appSettings().Suggestions || len(m.entries) == 0 {
		return false
	}
	return m.entries[len(m.entries)-1].kind == eAssistant
}

// buttonSpans: the width of each row of the list (both start at x = 2), for clicks. Each row starts
// with a two-cell marker (❯ when the arrow keys have chosen it).
func buttonSpans() (write, ultra [2]int) {
	write = [2]int{2, 2 + runeLen(btnWriteLabel)}
	ultra = [2]int{2, 2 + runeLen(btnUltraLabel)}
	return
}

// answerButtonLines: the two buttons as a list, one under the other, without any frame or fill, as the
// last lines of the feed, right under the answer (and its model line). Only the words have colour: the
// first in the colour of the mode, ULTRA-CODE in the moving spectrum. nil when they are not shown.
func (m model) answerButtonLines(st styles) []string {
	if !m.answerButtonsVisible() {
		return nil
	}
	mark := func(on bool) string {
		if on {
			return st.accentBold.Render("❯ ")
		}
		return "  "
	}
	ws := st.accentBold
	if m.btnSel == 1 {
		ws = ws.Underline(true)
	}
	write := ws.Render(btnWriteLabel)
	ultra := spectrumTextU(btnUltraLabel, m.frame, 0.05, true, m.btnSel == 2)
	hint := st.dim.Render("   ↑↓ · enter · click")
	return []string{
		"  " + mark(m.btnSel == 1) + write,
		"  " + mark(m.btnSel == 2) + ultra + hint,
	}
}

// buttonRow is the row of the feed (0 = the first row under the header) of the first button: the two
// rows of the list are the last two lines of the whole feed, wherever the window shows them.
func (m model) buttonRow(mainW, bodyH int, st styles) (int, bool) {
	if !m.answerButtonsVisible() {
		return 0, false
	}
	total := countLines(m.transcriptParts(mainW-1, st))
	scroll := min(m.scroll, max(0, total-bodyH))
	start := max(0, total-bodyH-scroll)
	row := total - 2 - start
	if row < 0 || row+1 >= bodyH {
		return 0, false
	}
	return row, true
}

// clickAnswerButtons handles a click when no list is open: a click on a row of the list presses it.
func (m *model) clickAnswerButtons(x, y, w, bodyH int, st styles) (bool, tea.Cmd) {
	row, ok := m.buttonRow(m.mainWidth(), bodyH, st)
	if !ok {
		return false, nil
	}
	wr, ul := buttonSpans()
	switch y - 1 {
	case row:
		if x >= wr[0] && x < wr[0]+wr[1] {
			return true, m.writeToolsButton()
		}
	case row + 1:
		if x >= ul[0] && x < ul[0]+ul[1] {
			return true, m.startUltra(false)
		}
	}
	return false, nil
}

// sendPendingMsg tells the model that the agent is on and the text that waits can be sent.
type sendPendingMsg struct{}

// writeToolsButton switches the agent on (when it is off) and sends the request. The request is
// answered without tools for this one turn, so the model asks which tool or skill the user wants; the
// user answers, and the next turn is a normal agent turn that builds it.
func (m *model) writeToolsButton() tea.Cmd {
	if m.cl == nil || m.sess == nil {
		return nil
	}
	m.pendingSend, m.pendingAsk = writeToolsAsk, true
	if m.sess.Agent {
		return func() tea.Msg { return sendPendingMsg{} }
	}
	m.sess.Agent = true
	m.addNotice("Agent mode is on: the agent builds tools and skills.")
	on := true
	return settingsCmd(m.cl, m.sess.ID, proto.SettingsReq{Agent: &on})
}
