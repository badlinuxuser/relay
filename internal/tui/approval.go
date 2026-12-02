package tui

import "strings"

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

// approvalKey handles a key while the list is open and returns the decision
// ("allow", "always", "deny") once there is one, otherwise "".
func (m *model) approvalKey(key string) string {
	n := len(approvalOptions)
	if m.approval != nil && (m.approval.Tool == "oauth_connect" || m.approval.Tool == "switch_model") {
		n = 3
		if m.appSel >= n {
			m.appSel = n - 1
		}
	}
	switch key {
	case "up":
		m.appSel = (m.appSel + n - 1) % n
	case "down":
		m.appSel = (m.appSel + 1) % n
	case "enter":
		return approvalOptions[m.appSel].decision
	default:
		if m.scrollKey(key) {
			return ""
		}
		for i, o := range approvalOptions {
			if m.approval != nil && (m.approval.Tool == "oauth_connect" || m.approval.Tool == "switch_model") && i >= 3 {
				continue
			}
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
		return "Deny"
	case 3:
		return "Deny + add instruction"
	}
	return "Deny"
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
	hint := "↑↓ select · enter confirm · y once · a always · n deny · i add instruction"
	if ev.Tool == "oauth_connect" {
		hint = "↑↓ select · enter confirm · y/a approve once · n deny"
	}
	head := st.red.Render("⚠ approval needed") + st.dim.Render(" · "+toolLabel+" · "+hint)

	what := ev.Desc
	if what == "" {
		what = ev.Args
	}
	lines := []string{head}
	options := approvalOptions
	if ev.Tool == "oauth_connect" || ev.Tool == "switch_model" {
		options = approvalOptions[:3]
	}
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
		labelW = max(labelW, runeLen(approvalLabel(i, ev.Tool)))
	}
	labelW = min(labelW, max(14, w-8))
	for i, o := range options {
		label := padRight(shorten(approvalLabel(i, ev.Tool), labelW), labelW)
		if i == m.appSel {
			lines = append(lines, st.accentBold.Render("❯ "+label)+"  "+st.dim.Render(o.hint))
		} else {
			lines = append(lines, "  "+st.text.Render(label)+"  "+st.dim.Render(o.hint))
		}
	}
	return lines
}
