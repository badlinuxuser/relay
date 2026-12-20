package tui

import (
	"strings"
	"testing"

	"relay/internal/proto"
)

func approvalModel() model {
	m := testModel()
	m.approval = &proto.Event{Type: "approval", Tool: "run_shell", CallID: "c1", Desc: "run: go test ./... && go vet ./..."}
	return m
}

func TestApprovalHotkeys(t *testing.T) {
	for key, want := range map[string]string{
		"y": "allow", "Y": "allow", "н": "allow",
		"a": "always", "A": "always", "ф": "always",
		"n": "deny", "N": "deny", "т": "deny", "esc": "deny",
		"i": "steer", "I": "steer", "ш": "steer",
		// other keys must do nothing; in particular letters of the word "esc"
		"e": "", "s": "", "c": "", "x": "", "ctrl+a": "", "tab": "", " ": "",
	} {
		m := approvalModel()
		if got := m.approvalKey(key); got != want {
			t.Errorf("key %q -> %q, want %q", key, got, want)
		}
	}
}

func TestApprovalListNavigation(t *testing.T) {
	m := approvalModel()
	if m.appSel != 0 {
		t.Fatal("starts on Allow once")
	}
	m.approvalKey("down")
	m.approvalKey("down")
	if got := m.approvalKey("enter"); got != "deny" {
		t.Errorf("enter on the third line: %q", got)
	}
	m.approvalKey("down") // fourth row
	m.approvalKey("down") // wraps to the first
	if got := m.approvalKey("enter"); got != "allow" {
		t.Errorf("after wrapping: %q", got)
	}
	m.approvalKey("up") // wraps to the last
	if got := m.approvalKey("enter"); got != "steer" {
		t.Errorf("up from the first line: %q", got)
	}
	m.approvalKey("up")
	if got := m.approvalKey("enter"); got != "deny" {
		t.Errorf("third line: %q", got)
	}
	m.approvalKey("up")
	if got := m.approvalKey("enter"); got != "always" {
		t.Errorf("second line: %q", got)
	}
}

func TestApprovalListIsDrawnAboveInput(t *testing.T) {
	m := approvalModel()
	m.input.SetValue("half typed message")
	out := m.View()
	for _, want := range []string{"Your confirmation", "run_shell", "run: go test ./... && go vet ./...",
		"❯ Allow once", "Always allow run_shell in this session", "Decline", "Decline + add instruction", "Choose an action in the list above"} {
		if !strings.Contains(out, want) {
			t.Errorf("view lacks %q", want)
		}
	}
	if strings.Contains(out, "[y] once") {
		t.Error("the old one-line prompt must be gone")
	}
	if strings.Contains(out, "half typed message") {
		t.Error("the input line is not editable while waiting for a decision")
	}
	if n := len(strings.Split(out, "\n")); n != m.height {
		t.Errorf("height %d, want %d", n, m.height)
	}
	// the typed text comes back after the decision
	m.approval = nil
	if !strings.Contains(m.View(), "half typed message") {
		t.Error("typed text lost")
	}
}

func TestApprovalLongDescriptionIsCut(t *testing.T) {
	m := approvalModel()
	m.approval.Desc = strings.Repeat("very long command ", 80)
	lines := m.approvalLines(60, 20, newStyles(themeFor("small", 0)))
	if len(lines) > 1+4+4 {
		t.Errorf("list too tall: %d lines", len(lines))
	}
	if !strings.Contains(strings.Join(lines, "\n"), "…") {
		t.Error("a cut description must end with …")
	}
	small := m.approvalLines(60, 6, newStyles(themeFor("small", 0)))
	if len(small) > 6 {
		t.Errorf("must fit in 6 lines, got %d", len(small))
	}
}

func TestSidebarListsRunningServers(t *testing.T) {
	m := testModel()
	m.width, m.height = 120, 40
	m.status = &proto.StatusResp{Servers: []proto.ServerInfo{{Name: "ollama", Models: 6}, {Name: "lmstudio", Models: 1}}}
	out := m.View()
	for _, want := range []string{"processes", "● ollama 6 local models", "● lmstudio 1 local model"} {
		if !strings.Contains(out, want) {
			t.Errorf("view lacks %q", want)
		}
	}
	if strings.Contains(out, "Nothing running") {
		t.Error("unexpected empty text")
	}

	m.status = &proto.StatusResp{Servers: []proto.ServerInfo{}}
	out = m.View()
	if !strings.Contains(out, "processes") || !strings.Contains(out, "Nothing running :)") {
		t.Errorf("empty block:\n%s", out)
	}
	m.status = nil
	if strings.Contains(m.View(), "processes") {
		t.Error("nothing to show before the first status")
	}
}

func TestApprovalHidesInternalCapabilityNames(t *testing.T) {
	m := approvalModel()
	m.approval.Tool = "mcp__telegram__send_message"
	lines := strings.Join(m.approvalLines(100, 20, newStyles(themeFor("small", 0))), "\n")
	if strings.Contains(lines, "mcp__telegram__send_message") || !strings.Contains(lines, "Relay capability") {
		t.Fatalf("internal tool name leaked into approval UI: %s", lines)
	}
	if !strings.Contains(lines, "Always allow this tool in this session") {
		t.Fatalf("approval option should use a user-facing label: %s", lines)
	}
}

func TestApprovalHidesMCPBuilderToolNames(t *testing.T) {
	m := approvalModel()
	m.approval.Tool = "validate_mcp_server"
	lines := strings.Join(m.approvalLines(100, 20, newStyles(themeFor("small", 0))), "\n")
	if strings.Contains(lines, "validate_mcp_server") || !strings.Contains(lines, "Relay capability") {
		t.Fatalf("internal builder tool name leaked into approval UI: %s", lines)
	}
	if !strings.Contains(lines, "Allow once") {
		t.Fatalf("approval option should use a user-facing label: %s", lines)
	}
}

func TestApprovalCanEnterInstructionComposeMode(t *testing.T) {
	m := approvalModel()
	m.approvalCompose = true
	m.input.SetValue("Use the GitHub connector instead")
	out := m.View()
	if !strings.Contains(out, "Use the GitHub connector instead") {
		t.Fatal("instruction text should be editable while approval remains pending")
	}
	if m.approval == nil {
		t.Fatal("pending approval must remain open until the instruction is submitted")
	}
}

func TestSpecialApprovalsDoNotExposeSteeringRowOrPanic(t *testing.T) {
	for _, tool := range []string{"oauth_connect", "switch_model"} {
		m := approvalModel()
		m.approval.Tool = tool
		lines := m.approvalLines(100, 20, newStyles(themeFor("small", 0)))
		if strings.Contains(strings.Join(lines, "\\n"), "Deny + add instruction") {
			t.Fatalf("%s must keep its dedicated three-choice approval flow", tool)
		}
		m.approvalKey("down")
		m.approvalKey("down")
		if got := m.approvalKey("enter"); got != "deny" && tool == "oauth_connect" {
			t.Fatalf("%s: expected deny on third row, got %q", tool, got)
		}
	}
}

func TestStructuredQuestionOptionsAndCustomAnswer(t *testing.T) {
	m := testModel()
	m.approval = &proto.Event{Type: "question", Tool: "ask_user", CallID: "q1",
		Args: `{"question":"Which output format?","options":["JSON","YAML","Markdown"],"allow_other":true}`}
	if got := m.approvalKey("2"); got != "answer_index:1" {
		t.Fatalf("number shortcut: %q", got)
	}
	m.appSel = 0
	if got := m.approvalKey("o"); got != "other" {
		t.Fatalf("custom answer shortcut: %q", got)
	}
	lines := strings.Join(m.approvalLines(80, 20, newStyles(themeFor("small", 0))), "\n")
	for _, want := range []string{"A quick question", "Which output format?", "JSON", "YAML", "Markdown", "Type another answer", "Skip question"} {
		if !strings.Contains(lines, want) {
			t.Errorf("question UI lacks %q: %s", want, lines)
		}
	}
}
