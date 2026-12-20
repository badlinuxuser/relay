// Package tui это терминальный интерфейс Relay (Bubble Tea). Он ничего не знает
// о провайдерах: всё делает бэкенд, интерфейс общается с ним по HTTP.
package tui

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"relay/internal/client"
	"relay/internal/proto"
	"relay/internal/provider"
)

type entryKind int

const (
	eUser entryKind = iota
	eAssistant
	eTool
	eThought
	eNotice
	eError
	eTeamActivity
)

type entry struct {
	kind     entryKind
	text     string
	model    string
	tool     string
	result   string
	isErr    bool
	hidden   bool   // a tool call made while the agent builds something: not shown (see build.go)
	team     bool   // made in Ultra-Coding: the heading says which model thought or acted
	activity string // typed UltraCode activity: plan, task, call, result, review, failed
}

type model struct {
	width, height int

	cl     *client.Client
	spawn  bool
	keep   bool
	status *proto.StatusResp
	sess   *proto.SessionInfo
	mode   string
	cwd    string

	entries []entry
	cache   *feedCache // the drawn lines of the entries (see perf.go)
	build   buildState // the progress of a tool or skill that the agent builds
	hold    string     // the model's text during a build: shown at the end only if it is the final answer
	input   textinput.Model
	scroll  int

	streaming bool
	cancel    context.CancelFunc
	events    chan proto.Event
	openAsst  int
	slots     map[int]int
	approval  *proto.Event
	runErr    bool

	frame      int
	mc         mascot
	mv         *mascotHolder // the mascot chosen in the settings (mascotview.go)
	sprites    map[string]*spriteSet
	statusBusy bool

	curModel      string
	totIn, totOut int
	ctxTokens     int // prompt size of the newest request
	totCost       float64

	// model picker (/models): the full list from the backend and the picker's state
	models       *proto.ModelsResp
	catAt        time.Time
	catBusy      bool
	pickSel      int
	pickClosedAt string // input text at which esc closed the picker

	appSel          int  // selected line of the approval list (see approval.go)
	approvalCompose bool // the user is adding a replacement instruction while denying a pending action

	openThink int         // index of the thoughts block being filled, -1 = none
	pend      []pendPiece // text waiting to be typed out (stream.go)
	mouseOn   bool        // mouse reporting is switched on

	hist    []string // messages sent before (up / down)
	histPos int      // position while browsing the history, -1 = not browsing

	selecting bool      // select mode: the screen is frozen so the terminal keeps a text selection
	frozenAt  time.Time // the moment the screen was frozen (animations are drawn as of then)

	ov          overlay         // list opened by /sessions or /stop (overlay.go)
	statusBurst int             // ticks left of fast status polling after a start
	failSeen    map[string]bool // failed processes that were already reported

	transFrom  string // предыдущий режим во время анимации смены ("" = нет)
	transStart int    // кадр, на котором началась анимация

	uflow       *ultraFlow // the buttons that choose the Ultra-Coding team, while they are open
	btnSel      int        // the button under the answer that the arrow keys have chosen: 0 none, 1 Writing the tools or skills, 2 ULTRA-CODE
	pendingSend string     // text to send when the agent is on (the "Writing the tools or skills" button)
	pendingAsk  bool       // that text is answered without tools, so the model asks first
}

// New создаёт интерфейс. spawn: запускать бэкенд, если он не запущен.
// keep: не останавливать бэкенд при выходе.
func New(spawn, keep bool) tea.Model {
	ti := textinput.New()
	ti.Placeholder = "Message or /help"
	ti.CharLimit = 8000
	ti.Focus()
	cwd, _ := os.Getwd()
	return model{
		spawn:     spawn,
		keep:      keep,
		mode:      "small",
		cwd:       cwd,
		input:     ti,
		openAsst:  -1,
		openThink: -1,
		histPos:   -1,
		mouseOn:   true,
		slots:     map[int]int{},
		mc:        newMascot(),
		mv:        &mascotHolder{},
		sprites:   loadSprites(),
		entries:   []entry{{kind: eNotice, text: "Connecting to the backend…"}},
		cache:     &feedCache{},
	}
}

// ---- сообщения ---------------------------------------------------------------

type connectedMsg struct {
	cl     *client.Client
	status *proto.StatusResp
	sess   *proto.SessionInfo
}
type errMsg struct{ err error }
type statusMsg struct{ st *proto.StatusResp }
type sessionMsg struct {
	sess  *proto.SessionInfo
	reset bool
	note  string
}
type sessionsMsg struct{ list []proto.SessionInfo }
type evMsg proto.Event
type streamEndMsg struct{}
type tickMsg struct{}
type infoMsg struct{ text string }

// frameDur is the time of one animation frame of the interface.
const frameDur = 120 * time.Millisecond

func tick() tea.Cmd {
	return tea.Tick(frameDur, func(time.Time) tea.Msg { return tickMsg{} })
}

func waitEvent(ch <-chan proto.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return streamEndMsg{}
		}
		return evMsg(ev)
	}
}

func connectCmd(spawn bool, cwd string) tea.Cmd {
	return func() tea.Msg {
		cl, err := client.Connect(spawn)
		if err != nil {
			return errMsg{err}
		}
		st, err := cl.Status()
		if err != nil {
			return errMsg{err}
		}
		sess, err := cl.CreateSession(st.DefaultMode, cwd)
		if err != nil {
			return errMsg{err}
		}
		return connectedMsg{cl: cl, status: st, sess: sess}
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, tick(), connectCmd(m.spawn, m.cwd))
}

// ---- Update ------------------------------------------------------------------

// Update handles a message. A panic is caught, written to crash.log, and the interface goes on
// with the state it had before the message.
func (m model) Update(msg tea.Msg) (res tea.Model, cmd tea.Cmd) {
	before := m
	defer func() {
		if r := recover(); r != nil {
			logCrash("Update", r)
			before.addNotice("An internal error was caught and written to crash.log in the Relay folder; the interface goes on.")
			res, cmd = before, nil
		}
	}()
	return m.update(msg)
}

func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tickMsg:
		if m.selecting { // nothing may change on screen, or the terminal drops the selection
			return m, tick()
		}
		m.frame++
		m.mv.sync(m.appSettings().MascotName, time.Now())
		every := 20            // about every 2.4 s, so changes on the settings page show up quickly
		if m.statusBurst > 0 { // a server was just started: watch it come up
			m.statusBurst--
			every = 8
		}
		if m.cl != nil && !m.statusBusy && m.frame%every == 0 {
			m.statusBusy = true
			return m, tea.Batch(tick(), statusCmd(m.cl))
		}
		return m, tick()

	case connectedMsg:
		m.cl, m.status, m.sess = msg.cl, msg.status, msg.sess
		m.mode = msg.sess.Mode
		m.totIn, m.totOut, m.totCost, m.ctxTokens = msg.sess.TokensIn, msg.sess.TokensOut, msg.sess.Cost, msg.sess.Context
		m.entries = []entry{{kind: eNotice, text: fmt.Sprintf("Relay %s · folder: %s", msg.status.Version, shortPath(msg.sess.Workspace))}}
		if miss := missingKeys(msg.status); len(miss) > 0 {
			m.addNotice("No API keys for: " + strings.Join(miss, ", ") + ". Run /keys to open a page where you can add them (keys are saved).")
		}
		for _, h := range mcpHints(msg.status) {
			m.addNotice(h)
		}
		m.mc.react("joy", 2500*time.Millisecond, "Relay is here.")
		m.catBusy = true // look for models (Ollama, Gemini, ...) in the background
		return m, catalogCmd(msg.cl, false)

	case catalogMsg:
		m.catBusy = false
		if msg.err == nil && msg.resp != nil {
			m.models, m.catAt = msg.resp, time.Now()
		}
		return m, nil

	case errMsg:
		m.pendingSend, m.pendingAsk = "", false
		m.addError(msg.err.Error())
		m.statusBusy = false
		m.mc.react("surprise", 4*time.Second, "Something went wrong")
		return m, nil

	case statusMsg:
		if msg.st != nil {
			m.status = msg.st
			m.reportFailed(msg.st)
			c := m.noteSettingsChange(msg.st)
			m.statusBusy = false
			return m, c
		}
		m.statusBusy = false
		return m, nil

	case procMsg:
		switch {
		case msg.action == "stop":
			m.addNotice("Stopped " + msg.name)
		case msg.already:
			m.addNotice(msg.name + " is already running")
		default:
			m.addNotice("Starting " + msg.name + "…")
			m.statusBurst = 125 // about 15 s of quick polling
		}
		if msg.st != nil {
			m.status = msg.st
		}
		return m, nil

	case stopListMsg:
		m.openStopList(msg.procs)
		return m, nil

	case sessionMsg:
		m.sess = msg.sess
		if (msg.sess.Mode == "ultra") != (m.mode == "ultra") && m.mode != "" {
			// Keep only the smooth colour blend between the previous and new themes.
			m.transFrom, m.transStart = m.mode, m.frame
		}
		m.mode = msg.sess.Mode
		if msg.reset {
			m.entries = entriesFromSession(msg.sess)
			m.scroll = 0
			m.curModel = ""
		}
		if msg.note != "" {
			m.addNotice(msg.note)
		}
		// tokens and cost belong to the session: show the ones of the session that is open
		m.totIn, m.totOut, m.totCost, m.ctxTokens = msg.sess.TokensIn, msg.sess.TokensOut, msg.sess.Cost, msg.sess.Context
		if t := m.pendingSend; t != "" { // the button needed the agent: it is on now
			ask := m.pendingAsk
			m.pendingSend, m.pendingAsk = "", false
			return m.sendWith(t, ask)
		}
		return m, nil

	case sendPendingMsg:
		if t := m.pendingSend; t != "" {
			ask := m.pendingAsk
			m.pendingSend, m.pendingAsk = "", false
			return m.sendWith(t, ask)
		}
		return m, nil

	case sessionsMsg:
		m.openSessions(msg.list)
		return m, nil

	case sessionDeletedMsg:
		if msg.err != nil {
			m.addError("Could not delete the session: " + msg.err.Error())
			return m, sessionsCmd(m.cl)
		}
		m.addNotice("Session deleted: " + shorten(msg.title, 60))
		cmds := []tea.Cmd{sessionsCmd(m.cl)}      // the list comes back, so several sessions can be deleted in a row
		if m.sess != nil && m.sess.ID == msg.id { // the open session is gone: go on in a new one
			cmds = append(cmds, m.newSession())
		}
		return m, tea.Batch(cmds...)

	case infoMsg:
		m.addNotice(msg.text)
		return m, nil

	case extMsg:
		lines := toolsLines(msg.tools)
		if msg.which == "connectors" {
			lines = connectorLines(msg.tools)
		}
		for _, l := range lines {
			m.addNotice(l)
		}
		return m, nil

	case authConsentMsg:
		m.approval = &proto.Event{Type: "approval", Tool: "oauth_connect", CallID: "oauth:" + msg.id, Desc: msg.description}
		m.appSel = 0
		return m, nil

	case authURLMsg:
		m.addNotice("Opening the sign-in page for " + msg.id + " in your browser…")
		m.openSignIn(msg.url)
		return m, nil

	case evMsg:
		m.handleEvent(proto.Event(msg))
		return m, waitEvent(m.events)

	case typeMsg:
		m.drain()
		if m.streaming || len(m.pend) > 0 {
			return m, typeTick()
		}
		return m, nil

	case streamEndMsg:
		if strings.TrimSpace(m.hold) != "" { // the text after the last tool call is the answer
			m.entries = append(m.entries, entry{kind: eAssistant, text: strings.TrimSpace(m.hold)})
			m.openAsst = -1
		}
		m.hold = ""
		m.build = buildState{}
		m.streaming = false
		m.cancel = nil
		m.approval = nil
		// text still waiting in the queue keeps being typed out; openAsst is closed when it is empty
		if len(m.pend) == 0 {
			m.openAsst, m.openThink = -1, -1
		}
		if !m.runErr {
			m.mc.base = "calm"
			m.mc.react("joy", 3*time.Second, "")
		}
		return m, nil

	case ultraInfoMsg:
		m.ultraGotInfo(msg)
		return m, nil

	case tea.MouseMsg:
		if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress {
			if ok, c := m.click(msg.X, msg.Y); ok { // a row of an open list
				return m, c
			}
			return m, nil
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scroll = min(m.scroll+3, m.maxScroll())
		case tea.MouseButtonWheelDown:
			m.scroll -= 3
			if m.scroll < 0 {
				m.scroll = 0
			}
		}
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	if m.selecting {
		return m, nil // cursor blinking and the like would redraw the input line
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) quit() (tea.Model, tea.Cmd) {
	if m.cancel != nil {
		m.cancel()
	}
	if m.cl != nil && m.cl.Spawned && !m.keep && !m.appSettings().KeepBackend {
		m.cl.Shutdown()
	}
	return m, tea.Quit
}

// mouseJunk matches terminal mouse reports ("\x1b[<64;101;29M") that were split while the
// screen was busy and ended up in the input line as plain text, e.g. "[<64;101;29M".
var mouseJunk = regexp.MustCompile(`(?:\x1b)?\[?<\d{1,3};\d{1,4};\d{1,4}[Mm]`)

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.mc.touch(time.Now())
	key := msg.String()

	if key == "ctrl+c" {
		return m.quit()
	}
	if key == "f2" && !m.selecting {
		c := m.enterSelect()
		return m, c
	}
	if m.selecting { // any key leaves select mode
		c := m.leaveSelect()
		return m, c
	}

	// the agent's question or a list (sessions, running processes) takes the keys first
	if handled, c := m.overlayKey(key); handled {
		return m, c
	}

	// the model list is open above the input line: it takes ↑ ↓ tab enter esc
	if m.pickerOpen() {
		handled, c := m.pickerKey(key)
		if handled {
			return m, c
		}
	}

	// the two buttons under the answer: ← → choose, enter presses, esc lets go (only when the input is empty)
	if handled, c := m.buttonKey(key); handled {
		return m, c
	}
	if m.scrollKey(key) {
		return m, nil
	}
	if m.inputLineKey(key) {
		return m, nil
	}
	if m.historyKey(key) {
		return m, nil
	}
	if key == "tab" {
		if done, ok := m.completeCommand(m.input.Value()); ok {
			prev := m.input.Value()
			m.input.SetValue(done)
			m.input.CursorEnd()
			return m, m.syncPicker(prev)
		}
		return m, nil
	}

	switch key {
	case "alt+1":
		if m.answerButtonsVisible() {
			cmd := m.writeToolsButton()
			return m, cmd
		}
	case "alt+2":
		if m.answerButtonsVisible() {
			cmd := m.startUltra(false)
			return m, cmd
		}
	case "ctrl+t":
		c := m.cycleMode()
		return m, c
	case "ctrl+a":
		c := m.toggleAgent()
		return m, c
	case "ctrl+n":
		c := m.newSession()
		return m, c
	case "esc":
		if m.streaming && m.cancel != nil {
			m.cancel()
			m.addNotice("Stopped")
		}
		return m, nil
	case "enter":
		text := strings.TrimSpace(m.input.Value())
		if text == "" {
			return m, nil
		}
		m.input.SetValue("")
		if m.approvalCompose && m.approval != nil {
			m.remember(text)
			m.approvalCompose = false
			if m.approval.Tool == "ask_user" {
				return m, m.decide("answer_text:" + text)
			}
			return m, m.decide("deny_with_context:" + text)
		}
		m.remember(text)
		if strings.HasPrefix(text, "/") {
			return m.command(text)
		}
		return m.send(text)
	}

	prev := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != prev {
		m.histPos = -1 // the text was edited: stop browsing the history
	}
	if v := m.input.Value(); mouseJunk.MatchString(v) {
		// Mouse wheel events that reached the input as text (see mouseJunk).
		m.input.SetValue(mouseJunk.ReplaceAllString(v, ""))
		m.input.CursorEnd()
	}
	pc := m.syncPicker(prev)
	return m, tea.Batch(cmd, pc)
}

// ---- запуск запросов ---------------------------------------------------------

func (m *model) beginStream(run func(ctx context.Context, emit func(proto.Event)) error) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan proto.Event, 256)
	m.cancel, m.events, m.streaming = cancel, ch, true
	m.build, m.hold = buildState{}, ""
	m.flushPending()
	m.openAsst, m.openThink, m.slots, m.runErr = -1, -1, map[int]int{}, false
	m.scroll = 0
	go func() {
		err := run(ctx, func(ev proto.Event) { ch <- ev })
		if err != nil && ctx.Err() == nil {
			ch <- proto.Event{Type: "error", Kind: "internal", Text: err.Error()}
		}
		close(ch)
	}()
	return tea.Batch(waitEvent(ch), typeTick())
}

func (m model) send(text string) (tea.Model, tea.Cmd) { return m.sendWith(text, false) }

// sendWith sends a message. askOnly: the model answers it without tools (see proto.SendReq.AskOnly).
func (m model) sendWith(text string, askOnly bool) (tea.Model, tea.Cmd) {
	if m.cl == nil || m.sess == nil {
		m.addNotice("Not connected to the backend yet")
		return m, nil
	}
	if m.streaming {
		m.addNotice("Wait, the previous request is still running (esc to stop)")
		return m, nil
	}
	m.btnSel = 0
	m.entries = append(m.entries, entry{kind: eUser, text: text})
	cl, id := m.cl, m.sess.ID
	cmd := m.beginStream(func(ctx context.Context, emit func(proto.Event)) error {
		if askOnly {
			return cl.SendAskOnly(ctx, id, text, emit)
		}
		return cl.Send(ctx, id, text, emit)
	})
	return m, cmd
}

func (m *model) handleEvent(ev proto.Event) {
	m.trackBuild(ev)
	if ev.Type != "text" && ev.Type != "thinking" && ev.Type != "usage" {
		m.flushPending() // keep the order: what was said before a tool call is on screen before it
		m.openThink = -1
	}
	switch ev.Type {
	case "model":
		m.curModel = ev.Model
		if ev.Slot > 0 {
			m.entries = append(m.entries, entry{kind: eAssistant, model: ev.Model})
			m.slots[ev.Slot] = len(m.entries) - 1
		}

	case "text", "thinking":
		if ev.Slot > 0 { // compare mode: each model has its own block, no queue
			if i, ok := m.slots[ev.Slot]; ok && ev.Type == "text" {
				m.entries[i].text += ev.Text
			}
			return
		}
		if ev.Type == "thinking" && m.mode == "ultra" && ev.Model != "" {
			// Worker thoughts carry their own model identity; never attribute them to the lead.
			if m.openThink >= 0 && m.openThink < len(m.entries) &&
				m.entries[m.openThink].kind == eThought && m.entries[m.openThink].model == ev.Model {
				m.entries[m.openThink].text = clipThought(m.entries[m.openThink].text + ev.Text)
			} else {
				m.entries = append(m.entries, entry{kind: eThought, model: ev.Model, team: true, text: ev.Text})
				m.openThink = len(m.entries) - 1
			}
			m.openAsst = -1
			return
		}
		m.queue(ev.Type == "thinking", ev.Text)
		return

	case "team_activity":
		m.entries = append(m.entries, entry{kind: eTeamActivity, activity: ev.Kind, model: ev.Model, text: ev.Text})
		m.scroll = 0
		if ev.Kind == "retry" {
			m.mc.react("noticed", 2*time.Second, "Network hiccup, retrying")
		}

	case "notice":
		m.addNotice(ev.Text)
		switch ev.Kind {
		case "rate_limit":
			m.mc.react("tired", 8*time.Second, "Limit reached, switching")
		case "retry":
			m.mc.react("noticed", 3*time.Second, "Provider busy, retrying")
		case "key_switch":
			m.mc.react("noticed", 4*time.Second, "Switching key")
		case "fallback":
			m.mc.react("surprise", 3*time.Second, "Fallback model")
		case "no_key":
			m.mc.react("surprise", 5*time.Second, "No key: /keys")
		}

	case "tool_call":
		m.openAsst = -1
		desc := ev.Desc
		if desc == "" {
			desc = shorten(ev.Args, 100)
		}
		m.hold = "" // what the model said before a tool call was not an answer
		m.entries = append(m.entries, entry{kind: eTool, tool: ev.Tool, text: desc, hidden: m.buildProgressOn(), model: ev.Model, team: m.mode == "ultra"})
		m.mc.react("noticed", 2*time.Second, "")

	case "auth":
		// the agent waits until the user has signed in to a connector
		m.addNotice(ev.Desc)
		m.openSignIn(ev.Text)

	case "approval", "question":
		e := ev
		m.approval = &e
		m.approvalCompose = false
		m.appSel = 0
		m.ov = overlay{}
		if ev.Type == "question" {
			m.mc.react("noticed", 3*time.Second, "A quick question")
		} else {
			m.mc.react("noticed", 3*time.Second, "Your confirmation")
		}

	case "tool_result":
		for i := len(m.entries) - 1; i >= 0; i-- {
			if m.entries[i].kind == eTool && m.entries[i].tool == ev.Tool && m.entries[i].result == "" {
				m.entries[i].result = clipResult(ev.Result)
				m.entries[i].isErr = ev.IsError
				break
			}
		}
		if ev.IsError {
			m.mc.react("surprise", 2*time.Second, "")
		}

	case "usage":
		m.totIn += ev.In
		m.ctxTokens = ev.Context
		if m.ctxTokens == 0 {
			m.ctxTokens = ev.In
		} // compatibility with older daemons
		m.totOut += ev.Out
		m.totCost += ev.Cost

	case "team_usage":
		m.totIn += ev.In
		m.totOut += ev.Out
		m.totCost += ev.Cost
		if ev.Context > 0 {
			m.ctxTokens = ev.Context
		}

	case "error":
		m.runErr = true
		m.addError(ev.Text)
		if ev.Kind == "rate_limit" {
			m.mc.base = "tired"
			m.mc.react("tired", 10*time.Second, "Key limit reached")
		} else if ev.Kind == "no_key" {
			m.addNotice("Add a key with /keys (opens a page in your browser).")
			m.mc.react("surprise", 6*time.Second, "No key: /keys")
		} else {
			m.mc.react("surprise", 4*time.Second, "Something went wrong")
		}
	}
}

// ---- вспомогательные ---------------------------------------------------------

func (m *model) addNotice(text string) {
	m.entries = append(m.entries, entry{kind: eNotice, text: text})
}

func (m *model) addError(text string) {
	m.entries = append(m.entries, entry{kind: eError, text: text})
}

func displayModeName(mode string) string {
	if mode == "ultra" {
		return "ultracode"
	}
	return mode
}

func (m model) modeNames() []string {
	if m.status != nil && len(m.status.Modes) > 0 {
		var out []string
		for _, md := range m.status.Modes {
			// Ultra is entered only through its confirmation/team-selection flow.
			if md.Name == "ultra" {
				continue
			}
			out = append(out, md.Name)
		}
		return out
	}
	return []string{"small", "medium", "hard", "maximum"}
}

func (m *model) setMode(mode string) tea.Cmd {
	if mode != m.mode {
		m.transFrom, m.transStart = m.mode, m.frame
	}
	m.mode = mode
	if mode != "ultra" {
		m.mc.react("joy", 1500*time.Millisecond, "")
	}
	if m.cl == nil || m.sess == nil {
		return nil
	}
	return settingsCmd(m.cl, m.sess.ID, proto.SettingsReq{Mode: &mode})
}

func (m *model) cycleMode() tea.Cmd {
	names := m.modeNames()
	next := names[0]
	for i, n := range names {
		if n == m.mode {
			next = names[(i+1)%len(names)]
			break
		}
	}
	return m.setMode(next)
}

func (m *model) toggleAgent() tea.Cmd {
	if m.cl == nil || m.sess == nil {
		return nil
	}
	on := !m.sess.Agent
	m.sess.Agent = on
	if on {
		m.mc.react("noticed", 2*time.Second, "")
	} else {
		m.mc.react("calm", time.Second, "")
	}
	return settingsCmd(m.cl, m.sess.ID, proto.SettingsReq{Agent: &on})
}

func (m *model) newSession() tea.Cmd {
	if m.cl == nil {
		return nil
	}
	m.entries = []entry{{kind: eNotice, text: "New session"}}
	m.scroll = 0
	return newSessionCmd(m.cl, m.mode, m.cwd)
}

// bodyHeight is the number of rows of the feed: the screen minus the header, the input box and the hint line.
func (m model) bodyHeight() int { return max(3, m.height-4-m.inputHeight()) }

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func shortPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// entriesFromSession восстанавливает ленту из сохранённых сообщений сессии.
func entriesFromSession(s *proto.SessionInfo) []entry {
	out := []entry{{kind: eNotice, text: "Session: " + s.Title}}
	for _, pm := range s.Messages {
		switch pm.Role {
		case "user":
			if strings.HasPrefix(pm.Content, provider.InternalPrefix) {
				continue // a line that Relay added for the model ("continue"): not the user's
			}
			out = append(out, entry{kind: eUser, text: pm.Content})
		case "assistant":
			if pm.Content != "" {
				out = append(out, entry{kind: eAssistant, text: pm.Content})
			}
			for _, tc := range pm.ToolCalls {
				out = append(out, entry{kind: eTool, tool: tc.Name, text: shorten(tc.Args, 100)})
			}
		case "tool":
			for i := len(out) - 1; i >= 0; i-- {
				if out[i].kind == eTool && out[i].tool == pm.Name && out[i].result == "" {
					out[i].result = clipResult(pm.Content)
					break
				}
			}
		}
	}
	return out
}

// missingKeys возвращает провайдеров, которым нужен ключ (и которые используются
// моделями), но ключей нет.
func missingKeys(st *proto.StatusResp) []string {
	used := map[string]bool{}
	for _, md := range st.Models {
		used[md.Provider] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range st.Providers {
		if used[p.Name] && p.NeedsKey && p.Keys == 0 {
			name := p.Name
			if p.KeyFrom != "" {
				name = p.KeyFrom // the keys are added under the provider that owns them
			}
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out
}

// reportFailed tells once when a process Relay started has died, with the last line of its log.
func (m *model) reportFailed(st *proto.StatusResp) {
	if m.failSeen == nil {
		m.failSeen = map[string]bool{}
	}
	for _, p := range st.Processes {
		if p.State != "failed" {
			m.failSeen[p.Name] = false
			continue
		}
		if m.failSeen[p.Name] {
			continue
		}
		m.failSeen[p.Name] = true
		why := p.Error
		if n := len(p.Log); n > 0 {
			why = p.Log[n-1]
		}
		m.addError(p.Name + " did not start: " + shorten(why, 200))
	}
}

// folder is where the agent works: the folder of the open session.
func (m model) folder() string {
	if m.sess != nil && m.sess.Workspace != "" {
		return m.sess.Workspace
	}
	return m.cwd
}
