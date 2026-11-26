package tui

import (
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"relay/internal/proto"
)

func plainText(s string) string { return stripANSI(s) }

func TestUltraUsesTheMaximumSpritesAndStandsStillWithoutMotion(t *testing.T) {
	if spriteKey("ultra") != "maximum" || spriteKey("small") != "small" {
		t.Error("ultra is drawn with the maximum sprites")
	}
	t.Setenv("RELAY_REDUCED_MOTION", "1")
	if !reducedMotion() {
		t.Fatal("RELAY_REDUCED_MOTION=1 must turn the motion off")
	}
	if a, b := ultraTheme(1), ultraTheme(500); a.accent != b.accent {
		t.Error("with reduced motion the colours stand still")
	}
	m := testModel()
	m.boomStart, m.frame = 5, 8
	if m.boomActive() {
		t.Error("no BOOM with reduced motion")
	}
	t.Setenv("RELAY_REDUCED_MOTION", "0")
	t.Setenv("NO_MOTION", "")
	if reducedMotion() || !m.boomActive() {
		t.Error("0 and empty mean motion is on")
	}
	if ultraTheme(1).accent == ultraTheme(40).accent {
		t.Error("the spectrum must move")
	}
}

func TestBoomFliesOutWhenSwitchedOnAndInWhenSwitchedOff(t *testing.T) {
	out, in := boomCells(80, 20, 3, true), boomCells(80, 20, 3, false)
	if len(out) == 0 || len(in) == 0 {
		t.Fatal("the burst has particles")
	}
	for pos := range out {
		if pos[0] < 0 || pos[0] >= 80 || pos[1] < 0 || pos[1] >= 20 {
			t.Fatalf("a particle is outside the screen: %v", pos)
		}
	}
	if reflect.DeepEqual(out, in) {
		t.Error("switching off must look different from switching on")
	}
	if len(boomCells(5, 2, 3, true)) != 0 {
		t.Error("a tiny screen has no effect")
	}
	m := testModel()
	m.frame, m.boomStart, m.boomOn = 10, 6, true
	st := newStyles(themeFor("small", 0))
	rows, ok := m.boomRows(80, 20, st)
	if !ok || len(rows) != 20 {
		t.Fatalf("rows = %d ok = %v", len(rows), ok)
	}
	if text := plainText(strings.Join(rows, "\n")); !strings.Contains(text, "B O O M !") || !strings.Contains(text, "ULTRA-CODING") {
		t.Errorf("the words of the effect are missing:\n%s", text)
	}
	m.boomOn = false
	rows, _ = m.boomRows(80, 20, st)
	if text := plainText(strings.Join(rows, "\n")); !strings.Contains(text, "o f f") {
		t.Errorf("the switch-off effect says so:\n%s", text)
	}
	m.frame = m.boomStart + boomTicks
	if _, ok := m.boomRows(80, 20, st); ok {
		t.Error("the effect ends")
	}
}

func answered(m model) model {
	m.entries = append(m.entries, entry{kind: eAssistant, text: "an answer"})
	return m
}

func TestAnswerButtonsAreInTheFeedRightUnderTheLastAnswer(t *testing.T) {
	m := testModel()
	if m.answerButtonsVisible() {
		t.Fatal("no answer, no buttons")
	}
	m = answered(m)
	if !m.answerButtonsVisible() {
		t.Fatal("the buttons belong under an answer")
	}
	st := newStyles(themeFor("small", 0))
	lines := m.answerButtonLines(st)
	if len(lines) != 2 {
		t.Fatalf("the buttons are a list of two rows, got %d", len(lines))
	}
	if !strings.Contains(plainText(lines[0]), "Writing the tools or skills") || strings.Contains(plainText(lines[0]), "ULTRA-CODE") {
		t.Errorf("the first row is Writing the tools or skills: %q", plainText(lines[0]))
	}
	if !strings.Contains(plainText(lines[1]), "ULTRA-CODE") || strings.Contains(plainText(lines[1]), "Writing") {
		t.Errorf("the second row is ULTRA-CODE: %q", plainText(lines[1]))
	}
	for _, l := range lines {
		if strings.Contains(l, "\x1b[48;") || strings.ContainsAny(plainText(l), "[]│┃▐▌") {
			t.Errorf("the buttons have no frame, no filled background and no broken colour codes: %q", l)
		}
	}
	for sel := 0; sel <= 2; sel++ { // chosen or not, the rows are clean
		c := m
		c.btnSel = sel
		for _, l := range c.answerButtonLines(st) {
			if strings.ContainsAny(plainText(l), "[]") || !strings.Contains(plainText(l), "") {
				t.Errorf("choice %d broke the colours: %q", sel, l)
			}
		}
	}
	parts := m.transcriptParts(m.mainWidth()-1, st)
	last := parts[len(parts)-1]
	if len(last) != 2 || !strings.Contains(plainText(last[1]), "ULTRA-CODE") {
		t.Errorf("the buttons must be the last lines of the feed: %q", last)
	}
	if prev := parts[len(parts)-2]; strings.Contains(plainText(strings.Join(prev, "")), "ULTRA-CODE") {
		t.Error("only once")
	}

	// they stay after the first use: the agent being on does not hide them
	agent := m
	agent.sess = &proto.SessionInfo{ID: "s1", Mode: "small", Agent: true}
	if !agent.answerButtonsVisible() {
		t.Error("the buttons must not disappear when the agent is on")
	}
	ultra := m
	ultra.mode = "ultra"
	busy := m
	busy.streaming = true
	user := m
	user.entries = append(append([]entry(nil), m.entries...), entry{kind: eUser, text: "next"})
	off := m
	off.status = &proto.StatusResp{}
	off.status.Settings.StreamSpeed = "normal"
	off.status.Settings.Suggestions = false
	for name, mm := range map[string]model{"ultra mode": ultra, "streaming": busy, "last entry is the user": user, "setting off": off} {
		if mm.answerButtonsVisible() {
			t.Errorf("no buttons: %s", name)
		}
	}
}

func TestClickingTheButtons(t *testing.T) {
	m := answered(testModel())
	bodyH := m.bodyHeight()
	wr, ul := buttonSpans()
	row, found := m.buttonRow(m.mainWidth(), bodyH, newStyles(themeFor("small", 0)))
	if !found {
		t.Fatal("the buttons are on the screen")
	}
	y := row + 1 // the header is the first row of the screen
	if ok, _ := m.click(0, y); ok {
		t.Error("a click beside the buttons is not a click on a button")
	}
	if ok, _ := m.click(wr[0]+2, y+2); ok {
		t.Error("a click on another row is not a click on a button")
	}
	if ok, _ := m.click(wr[0]+wr[1]+3, y); ok {
		t.Error("a click right of the text is not a click on a button")
	}
	ok, cmd := m.click(ul[0]+2, y+1) // the second row of the list
	if !ok || cmd != nil || m.ov.kind != ovUltraWarn || m.uflow == nil {
		t.Fatalf("ULTRA-CODE: ok=%v cmd=%v ov=%v", ok, cmd, m.ov.kind)
	}
	m.ultraCancel("")

	// Writing the tools or skills, agent off: the agent is switched on, the request waits for it
	ok, cmd = m.click(wr[0]+2, y) // the first row
	if !ok || cmd == nil || !m.sess.Agent || m.pendingSend != writeToolsAsk || !m.pendingAsk {
		t.Fatalf("Writing the tools: ok=%v agent=%v pending=%q ask=%v", ok, m.sess.Agent, m.pendingSend, m.pendingAsk)
	}
	for _, want := range []string{"ask me one short question", "Do not build anything", "do not use any tool"} {
		if !strings.Contains(writeToolsAsk, want) {
			t.Errorf("the request must make the model ask first: missing %q", want)
		}
	}
}

func TestWritingButtonWorksAgainWhenTheAgentIsAlreadyOn(t *testing.T) {
	m := answered(testModel())
	m.sess = &proto.SessionInfo{ID: "s1", Mode: "small", Agent: true}
	cmd := m.writeToolsButton()
	if cmd == nil {
		t.Fatal("a command that sends the request is expected")
	}
	msg := cmd()
	if _, ok := msg.(sendPendingMsg); !ok {
		t.Fatalf("message = %T", msg)
	}
	next, c := m.Update(msg)
	m = next.(model)
	if c == nil || m.pendingSend != "" || m.pendingAsk {
		t.Errorf("the request is sent and no longer pending: cmd=%v pending=%q", c, m.pendingSend)
	}
	if last := m.entries[len(m.entries)-1]; last.kind != eUser || last.text != writeToolsAsk {
		t.Errorf("the request is shown as sent: %+v", last)
	}
}

func TestUltraFlowUsesButtonsForTheWarningTheSizeAndEveryModel(t *testing.T) {
	m := testModel()
	m.startUltra(false)
	if m.ov.kind != ovUltraWarn || len(m.ov.items) != 2 || !strings.Contains(m.ov.text, "tokens") || !strings.Contains(m.ov.text, "agent will be switched on") {
		t.Fatalf("the warning must be buttons Agree / Cancel: %+v", m.ov)
	}
	m.ov.sel = 1
	m.chooseOverlay()
	if m.uflow != nil || m.ov.kind != ovNone {
		t.Fatal("cancel stops the flow")
	}

	m.startUltra(false)
	m.ov.sel = 0
	if cmd := m.chooseOverlay(); cmd == nil || m.uflow == nil {
		t.Fatal("agreeing asks the backend for the models")
	}
	info := &proto.UltraInfo{Leader: "lead/x", Min: 2, Max: 8, Models: []proto.UltraModel{
		{ID: "a/1", Provider: "a", Name: "1", Cost: "free", Available: true},
		{ID: "b/2", Provider: "b", Name: "2", Cost: "paid", Available: true},
		{ID: "c/3", Provider: "c", Name: "3", Cost: "price unknown", Available: false},
		{ID: "d/4", Provider: "d", Name: "4", Cost: "free", Available: true},
	}}
	m.ultraGotInfo(ultraInfoMsg{info: info})
	if m.ov.kind != ovUltraSize || len(m.ov.items) != 2 || m.ov.items[0].id != "2" || m.ov.items[1].id != "3" {
		t.Fatalf("2 to the number of usable models besides the leader (3): %+v", m.ov.items)
	}
	if !strings.Contains(m.ov.items[0].desc, "the leader and 2 more") {
		t.Errorf("2 means the leader and 2 more models: %q", m.ov.items[0].desc)
	}
	m.ov.sel = 0 // 2 models besides the leader
	m.chooseOverlay()
	if m.ov.kind != ovUltraModel || len(m.ov.items) != 3 || !strings.Contains(m.ov.head, "model 1 of 2") {
		t.Fatalf("first model: %+v", m.ov)
	}
	if strings.Contains(ids(m.ov.items), "c/3") || strings.Contains(ids(m.ov.items), "lead/x") {
		t.Errorf("unusable models and the leader are not offered: %s", ids(m.ov.items))
	}
	m.ov.sel = 0
	m.chooseOverlay()
	if m.ov.kind != ovUltraModel || len(m.ov.items) != 2 || strings.Contains(ids(m.ov.items), "a/1") || !strings.Contains(m.ov.head, "model 2 of 2") {
		t.Fatalf("second model (a/1 is taken): %+v", m.ov)
	}
	m.ov.sel = 0
	cmd := m.chooseOverlay()
	if cmd == nil || m.uflow != nil || m.ov.kind != ovNone {
		t.Fatalf("the finished team goes to the backend: cmd=%v", cmd)
	}
}

func TestUltraFlowCanBeStoppedAtEveryStep(t *testing.T) {
	two := &proto.UltraInfo{Min: 2, Max: 8, Models: []proto.UltraModel{{ID: "a/1", Available: true}, {ID: "a/2", Available: true}}}
	m := testModel()
	m.startUltra(false)
	m.overlayKey("esc")
	if m.uflow != nil || m.ov.kind != ovNone {
		t.Error("esc at the warning")
	}
	m.startUltra(true)
	m.ultraGotInfo(ultraInfoMsg{info: two})
	if m.ov.kind != ovUltraSize {
		t.Fatalf("size list expected, got %v", m.ov.kind)
	}
	m.overlayKey("esc")
	if m.uflow != nil || m.ov.kind != ovNone {
		t.Error("esc at the size")
	}
	// one usable model is not a team of 2: the flow says so instead of an empty list
	m.startUltra(true)
	m.ultraGotInfo(ultraInfoMsg{info: &proto.UltraInfo{Min: 2, Max: 8, Models: []proto.UltraModel{{ID: "a/1", Available: true}}}})
	if m.ov.kind != ovNone || m.uflow != nil {
		t.Error("fewer usable models than the minimum: no list")
	}
}

func TestInUltraCodingEveryThoughtAndActionSaysWhichModel(t *testing.T) {
	m := testModel()
	m.mode = "ultra"
	m.curModel = "lead/x"
	m.handleEvent(proto.Event{Type: "thinking", Text: "let me plan"})
	m.flushPending()
	m.handleEvent(proto.Event{Type: "tool_call", Tool: "run_shell", Desc: "ls", Model: "lead/x"})
	st := newStyles(themeFor("small", 0))
	var think, tool string
	for i, e := range m.entries {
		switch e.kind {
		case eThought:
			think = plainText(strings.Join(m.renderOne(i, 80, st), "\n"))
		case eTool:
			tool = plainText(strings.Join(m.renderOne(i, 80, st), "\n"))
		}
	}
	if !strings.Contains(think, "thinking · lead/x") {
		t.Errorf("the thought says who thinks: %q", think)
	}
	if !strings.Contains(tool, "run_shell · lead/x") {
		t.Errorf("the action says who acts: %q", tool)
	}

	// outside Ultra-Coding nothing changes
	o := testModel()
	o.curModel = "lead/x"
	o.handleEvent(proto.Event{Type: "thinking", Text: "hm"})
	o.flushPending()
	for i, e := range o.entries {
		if e.kind == eThought && strings.Contains(plainText(strings.Join(o.renderOne(i, 80, st), "\n")), "lead/x") {
			t.Error("no model name in the thoughts of the other modes")
		}
	}
}

func press(t *testing.T, m model, k tea.KeyType) (model, tea.Cmd) {
	t.Helper()
	next, cmd := m.handleKey(tea.KeyMsg{Type: k})
	return next.(model), cmd
}

func TestArrowKeysControlTheButtonsUnderTheAnswer(t *testing.T) {
	m := answered(testModel())
	if m.btnSel != 0 {
		t.Fatal("nothing is chosen at first")
	}
	m, _ = press(t, m, tea.KeyUp)
	if m.btnSel != 0 {
		t.Error("↑ with nothing chosen is the history of the input line, not a button")
	}
	m, _ = press(t, m, tea.KeyDown)
	if m.btnSel != 1 {
		t.Fatalf("↓ chooses the first button, got %d", m.btnSel)
	}
	lines := m.answerButtonLines(newStyles(themeFor("small", 0)))
	if row := plainText(lines[0]); !strings.Contains(row, "❯ ✎ Writing the tools or skills") {
		t.Errorf("the chosen row is marked: %q", row)
	}
	if strings.Contains(plainText(lines[1]), "❯") {
		t.Error("only the chosen row is marked")
	}
	m, _ = press(t, m, tea.KeyDown)
	m, _ = press(t, m, tea.KeyDown)
	if m.btnSel != 2 {
		t.Errorf("↓ stops at the last row, got %d", m.btnSel)
	}
	m, _ = press(t, m, tea.KeyUp)
	if m.btnSel != 1 {
		t.Errorf("↑ goes back, got %d", m.btnSel)
	}
	m, _ = press(t, m, tea.KeyUp)
	if m.btnSel != 0 {
		t.Errorf("↑ on the first row lets go, got %d", m.btnSel)
	}
	m, _ = press(t, m, tea.KeyDown)
	m, _ = press(t, m, tea.KeyEsc)
	if m.btnSel != 0 {
		t.Error("esc lets go of the choice")
	}

	m, _ = press(t, m, tea.KeyDown)
	m, _ = press(t, m, tea.KeyDown)
	m, cmd := press(t, m, tea.KeyEnter)
	if m.ov.kind != ovUltraWarn || m.uflow == nil || cmd != nil || m.btnSel != 0 {
		t.Fatalf("enter on ULTRA-CODE: ov=%v flow=%v", m.ov.kind, m.uflow)
	}
	m.ultraCancel("")

	m, _ = press(t, m, tea.KeyDown)
	m, cmd = press(t, m, tea.KeyEnter)
	if cmd == nil || !m.sess.Agent || m.pendingSend != writeToolsAsk {
		t.Fatalf("enter on Writing: agent=%v pending=%q", m.sess.Agent, m.pendingSend)
	}
}

func TestArrowKeysLeaveTheInputAloneWhenTheUserIsTyping(t *testing.T) {
	m := answered(testModel())
	m.input.SetValue("hello")
	m, _ = press(t, m, tea.KeyDown)
	if m.btnSel != 0 {
		t.Error("with text in the input the arrows belong to the input")
	}
	m.input.SetValue("")
	m, _ = press(t, m, tea.KeyEnter) // enter with nothing chosen is not a button
	if m.ov.kind != ovNone || m.uflow != nil {
		t.Error("enter without a chosen button does nothing here")
	}
	ultra := m
	ultra.mode = "ultra"
	ultra, _ = press(t, ultra, tea.KeyDown)
	if ultra.btnSel != 0 {
		t.Error("no buttons in Ultra-Coding: the arrows are not taken")
	}
}
