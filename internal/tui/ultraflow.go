package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"relay/internal/client"
	"relay/internal/proto"
)

// Ultra-Coding is switched on with buttons, one list after another (the same lists as /models and
// /sessions): the warning (Agree / Cancel), how many models (2 to 8), and then each model of the team.
// Relay does not suggest or rank models: the user chooses. Esc in any list stops the whole thing and
// nothing is changed; the server is asked only at the end, with the finished team.

type ultraFlow struct {
	retake bool // /team: the mode is on already, only the team changes
	size   int  // the members besides the leader (2 to 8)
	chosen []string
	info   *proto.UltraInfo
}

type ultraInfoMsg struct {
	info *proto.UltraInfo
	err  error
}

func ultraInfoCmd(cl *client.Client, id string) tea.Cmd {
	return func() tea.Msg {
		info, err := cl.UltraInfo(id)
		return ultraInfoMsg{info: info, err: err}
	}
}

// startUltra begins the flow: from /mode ultracode, the ULTRA-CODE button, or /team (retake).
func (m *model) startUltra(retake bool) tea.Cmd {
	if m.cl == nil || m.sess == nil {
		m.addNotice("Not connected to the backend yet")
		return nil
	}
	if m.streaming {
		m.addNotice("Wait, the previous request is still running (esc to stop)")
		return nil
	}
	if !retake && m.mode == "ultra" {
		m.addNotice("Ultra-Coding is already on. /team changes the team; /mode small|medium|hard|maximum leaves it.")
		return nil
	}
	m.uflow = &ultraFlow{retake: retake}
	if retake {
		return ultraInfoCmd(m.cl, m.sess.ID)
	}
	text := proto.UltraWarning
	if !m.sess.Agent {
		text += " The agent will be switched on."
	}
	m.ov = overlay{
		kind: ovUltraWarn,
		head: "Ultra-Coding · warning · ↑↓ select · enter confirm · click a row · esc cancel",
		text: text,
		items: []pickItem{
			{id: "agree", title: "Agree", desc: "I understand that it can use many tokens and money; go on to choose the team"},
			{id: "cancel", title: "Cancel", desc: "do not switch Ultra-Coding on"},
		},
	}
	return nil
}

func (m *model) ultraCancel(note string) {
	m.uflow = nil
	m.ov = overlay{}
	if note != "" {
		m.addNotice(note)
	}
}

// ultraAfterWarning: the user agreed. Ask the backend for the leader and the models.
func (m *model) ultraAfterWarning() tea.Cmd {
	if m.uflow == nil || m.cl == nil || m.sess == nil {
		return nil
	}
	return ultraInfoCmd(m.cl, m.sess.ID)
}

// ultraGotInfo continues when the backend has answered: the number of models.
func (m *model) ultraGotInfo(msg ultraInfoMsg) {
	if m.uflow == nil {
		return
	}
	if msg.err != nil || msg.info == nil {
		err := "no answer"
		if msg.err != nil {
			err = msg.err.Error()
		}
		m.ultraCancel("Ultra-Coding cancelled: " + err)
		return
	}
	m.uflow.info = msg.info
	avail := 0
	for _, md := range msg.info.Models {
		if md.Available {
			avail++
		}
	}
	top := min(msg.info.Max, avail)
	if top < msg.info.Min {
		m.ultraCancel(fmt.Sprintf("Ultra-Coding cancelled: a team needs at least %d usable models besides the leader. Add keys (/keys) or start Ollama, then try again.", msg.info.Min))
		return
	}
	var items []pickItem
	for n := msg.info.Min; n <= top; n++ {
		items = append(items, pickItem{id: fmt.Sprint(n), title: fmt.Sprintf("%d models", n), desc: fmt.Sprintf("the leader and %d more", n)})
	}
	lead := msg.info.Leader
	if lead == "" {
		lead = "the model of the mode"
	}
	m.ov = overlay{
		kind:  ovUltraSize,
		head:  "Ultra-Coding · how many models help the leader? · ↑↓ select · enter choose · click a row · esc cancel",
		text:  "The leader (" + lead + ") is not counted: 2 means the leader and 2 more models. You choose each of them in the next steps.",
		items: items,
	}
}

func (m *model) ultraAfterSize(n int) tea.Cmd {
	if m.uflow == nil || m.uflow.info == nil || n < m.uflow.info.Min {
		m.ultraCancel("")
		return nil
	}
	m.uflow.size = n
	m.uflow.chosen = nil
	return m.ultraAskModel()
}

// ultraAskModel opens the list of models for the next place in the team.
func (m *model) ultraAskModel() tea.Cmd {
	f := m.uflow
	if f == nil || f.info == nil {
		return nil
	}
	taken := map[string]bool{}
	for _, id := range f.chosen {
		taken[id] = true
	}
	var items []pickItem
	for _, md := range f.info.Models {
		if !md.Available || taken[md.ID] {
			continue
		}
		items = append(items, pickItem{id: md.ID, title: md.ID, desc: providerLabel(md.Provider) + " · " + md.Cost})
	}
	if len(items) == 0 {
		m.ultraCancel("Ultra-Coding cancelled: no more models to choose from.")
		return nil
	}
	lead := f.info.Leader
	if lead == "" {
		lead = "auto"
	}
	m.ov = overlay{
		kind:  ovUltraModel,
		head:  fmt.Sprintf("Ultra-Coding · model %d of %d · type to search · ↑↓ select · enter choose · esc cancel", len(f.chosen)+1, f.size),
		text:  "Leader: " + lead + ". Already in the team: " + listOrNone(f.chosen),
		items: items,
	}
	return nil
}

func listOrNone(ids []string) string {
	if len(ids) == 0 {
		return "nobody yet."
	}
	return strings.Join(ids, ", ") + "."
}

// ultraAfterModel adds the chosen model; when the team is complete it asks the backend to switch on.
func (m *model) ultraAfterModel(id string) tea.Cmd {
	f := m.uflow
	if f == nil || m.cl == nil || m.sess == nil {
		return nil
	}
	f.chosen = append(f.chosen, id)
	if len(f.chosen) < f.size {
		return m.ultraAskModel()
	}
	team := append([]string(nil), f.chosen...)
	retake := f.retake
	m.uflow = nil
	lead := "the leader"
	if f.info != nil && f.info.Leader != "" {
		lead = f.info.Leader
	}
	m.addNotice("Ultra-Coding team: " + lead + " leads " + strings.Join(team, ", ") + ".")
	req := proto.SettingsReq{Team: team}
	if !retake {
		mode, yes, agent := "ultra", true, true
		req.Mode, req.ConfirmUltra, req.Agent = &mode, &yes, &agent
	}
	return settingsCmd(m.cl, m.sess.ID, req)
}
