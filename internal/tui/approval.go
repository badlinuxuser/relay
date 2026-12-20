package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"relay/internal/proto"
)

// When the agent wants to do something that needs permission (write a file, run a
// command, use an MCP tool), a list opens above the input line, like the model list:
// ↑ ↓ and enter, or one key.

type approvalOption struct {
	decision string   // allow | always | deny (what the backend expects)
	keys     []string // keys that choose it (Latin and the same physical keys on a Russian layout)
	hint     string   // shown at the right
}

var approvalOptions = []approvalOption{
	{"allow", []string{"y", "Y", "н", "Н"}, "y"},
	{"always", []string{"a", "A", "ф", "Ф"}, "a"},
	{"deny", []string{"n", "N", "т", "Т", "esc"}, "n"},
	{"steer", []string{"i", "I", "ш", "Ш"}, "i"},
}

func approvalOptionsFor(ev *proto.Event) []approvalOption {
	if ev != nil && ev.Tool == "ask_user" {
		var q struct {
			Options    []string `json:"options"`
			AllowOther bool     `json:"allow_other"`
		}
		_ = json.Unmarshal([]byte(ev.Args), &q)
		out := make([]approvalOption, 0, len(q.Options)+2)
		for i, option := range q.Options {
			out = append(out, approvalOption{decision: fmt.Sprintf("answer_index:%d", i), keys: []string{fmt.Sprint(i + 1)}, hint: option})
		}
		if q.AllowOther {
			out = append(out, approvalOption{decision: "other", keys: []string{"o", "O"}, hint: "Type another answer"})
		}
		out = append(out, approvalOption{decision: "skip", keys: []string{"esc"}, hint: "Skip question"})
		return out
	}
	if ev != nil && (ev.Tool == "oauth_connect" || ev.Tool == "switch_model") {
		return approvalOptions[:3]
	}
	return approvalOptions
}

func approvalOptionLabel(i int, tool string, option approvalOption) string {
	if tool == "ask_user" {
		return option.hint
	}
	return approvalLabel(i, tool)
}

func questionPrompt(ev *proto.Event) string {
	if ev == nil || ev.Tool != "ask_user" {
		return ""
	}
	var q struct {
		Question string `json:"question"`
	}
	_ = json.Unmarshal([]byte(ev.Args), &q)
	return strings.TrimSpace(q.Question)
}

// approvalKey handles a key while the list is open and returns the decision
// ("allow", "always", "deny") once there is one, otherwise "".
func (m *model) approvalKey(key string) string {
	options := approvalOptionsFor(m.approval)
	n := len(options)
	if m.appSel >= n {
		m.appSel = max(0, n-1)
	}
	switch key {
	case "up":
		m.appSel = (m.appSel + n - 1) % n
	case "down":
		m.appSel = (m.appSel + 1) % n
	case "enter":
		return options[m.appSel].decision
	default:
		if m.scrollKey(key) {
			return ""
		}
		for _, o := range options {
			for _, k := range o.keys {
				if k == key {
					return o.decision
				}
			}
		}
	}
	return ""
}

func approvalLabel(i int, tool string) string {
	if tool == "oauth_connect" {
		return "Allow this connection once (not remembered)"
	}
	if tool == "switch_model" { // the router asks before it moves to another model
		return [...]string{"Switch to the other model", "Switch, and do not ask again in this session", "Do not switch (show the error)"}[i]
	}
	switch i {
	case 0:
		return "Allow once"
	case 1:
		if strings.HasPrefix(tool, "mcp__") {
			return "Always allow this tool in this session"
		}
		return "Always allow " + tool + " in this session"
	case 2:
		return "Decline"
	case 3:
		return "Decline + add instruction"
	}
	return "Decline"
}

// approvalLines draws the list; the lines replace the bottom of the feed.
func (m model) approvalLines(w, maxH int, st styles) []string {
	ev := m.approval
	if ev == nil {
		return nil
	}
	toolLabel := ev.Tool
	// Builder/MCP implementation names are not useful to someone approving a
	// capability. Keep the actual tool name in events/logs, but present a plain label.
	if strings.HasPrefix(toolLabel, "mcp__") || toolLabel == "create_mcp_server" || toolLabel == "validate_mcp_server" || toolLabel == "create_skill" {
		toolLabel = "Relay capability"
	}
	hint := "↑↓ choose · enter confirm · y allow · n decline · i add instruction"
	if ev.Tool == "oauth_connect" {
		hint = "↑↓ choose · enter confirm · y approve · n cancel"
	} else if ev.Tool == "ask_user" {
		hint = "↑↓ choose · 1-6 quick select · enter answer · o other · esc skip"
	}
	headText := "◆ Your confirmation"
	if ev.Tool == "ask_user" {
		headText = "◆ A quick question"
	}
	head := st.accentBold.Render(headText) + st.dim.Render(" · "+toolLabel+" · "+hint)

	what := ev.Desc
	if q := questionPrompt(ev); q != "" {
		what = q
	}
	if what == "" {
		what = ev.Args
	}
	lines := []string{head}
	options := approvalOptionsFor(ev)
	descMax := min(4, max(0, maxH-1-len(options)))
	shown := wrapText(what, max(10, w-4))
	truncated := len(shown) > descMax
	if truncated {
		shown = shown[:descMax]
	}
	for i, l := range shown {
		if truncated && i == len(shown)-1 {
			l = shorten(l, max(8, w-8)) + " …"
		}
		lines = append(lines, "  "+st.text.Render(l))
	}

	labelW := 0
	for i := range options {
		labelW = max(labelW, runeLen(approvalOptionLabel(i, ev.Tool, options[i])))
	}
	labelW = min(labelW, max(14, w-8))
	for i, o := range options {
		label := padRight(shorten(approvalOptionLabel(i, ev.Tool, o), labelW), labelW)
		rightHint := o.hint
		if ev.Tool == "ask_user" && len(o.keys) > 0 {
			rightHint = o.keys[0]
		}
		if i == m.appSel {
			row := lipgloss.NewStyle().Foreground(lipgloss.Color("#F1F4F6")).
				Background(lipgloss.Color(st.sel)).Bold(true).
				Width(max(1, w-2)).MaxWidth(max(1, w-2)).
				Render("❯ " + label + "  " + rightHint)
			lines = append(lines, row)
		} else {
			lines = append(lines, "  "+st.text.Render(label)+"  "+st.dim.Render(rightHint))
		}
	}
	return lines
}
