package builder

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"relay/internal/provider"
	"relay/internal/tools"
)

// ToolPropose is the name of the tool with which the agent offers to build what it lacks.
const ToolPropose = "propose_extension"

type propose struct{ b *Builder }

// Propose returns the offer tool. It is not among Tools(): the user can switch the offers off.
func (b *Builder) Propose() tools.Tool { return &propose{b} }

type proposeArgs struct {
	What string `json:"what"`
	Kind string `json:"kind"`
}

func (t *propose) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name: ToolPropose,
		Description: "Use this only when the user explicitly asks for a reusable capability inside Relay, or when Relay itself must perform an operation and no existing tool or connector can do it. Do NOT use this just because the user's project (such as a Telegram bot, website or script) integrates with an external service. Check existing connectors first. " +
			"Ask about the user-visible result, not the implementation. Nothing is created before the user agrees. If they agree, load relay-builder and implement the requested Relay capability, reusing existing components. If they decline, do not build it; continue the original task using an available alternative or explain the remaining limitation.",
		Schema: mkSchema(map[string]any{
			"what": str("What is missing, in one short sentence, from the user's point of view (e.g. \"send messages to your Telegram\", \"read your Google Calendar\")."),
			"kind": map[string]any{"type": "string", "enum": []string{"tool", "connector", "skill", "fix"},
				"description": "tool: works on this computer; connector: works with an outside service; skill: a written procedure; fix: an existing tool that you built does not work and needs to be repaired."},
		}, "what", "kind"),
	}
}

func (t *propose) NeedsApproval() bool { return true }

// "Always allow" is remembered for the session like for any other tool.
func (t *propose) OnceOnly() bool { return false }

// IsBuildOffer: once the user agreed, building is allowed in this request.
func (t *propose) IsBuildOffer() bool { return true }

// Declining an optional Relay extension does not cancel the user's original task.
func (t *propose) CancelsRequest() bool { return false }

func (t *propose) DeniedMessage() string {
	return "The user declined this Relay extension. Do not build it. Continue the original task using existing tools, connectors or another allowed approach; explain any remaining limitation."
}

func (t *propose) Describe(a json.RawMessage) string {
	var v proposeArgs
	_ = json.Unmarshal(a, &v)
	kind := strings.TrimSpace(v.Kind)
	if kind == "fix" {
		return fmt.Sprintf("A Relay capability does not work: %s. Let the agent repair it? (Declining leaves it unchanged.)", oneLine(v.What, 160))
	}
	if kind == "" {
		kind = "tool"
	}
	return fmt.Sprintf("Relay has no %s for this: %s. Build one now? (Declining will not cancel your original task.)", kind, oneLine(v.What, 160))
}

func (t *propose) Run(ctx context.Context, a json.RawMessage) (string, error) {
	return "The user agreed. Now: (1) load the skill relay-builder (load_skill) and read references/sdk.md (read_skill_file) before you write anything; " +
		"(2) call list_extensions to see what exists and what this computer has; (3) for a fix, read the code with read_server; " +
		"(4) for a local Python MCP, design the project and use validate_mcp_server to syntax-check, launch it temporarily through Relay, and verify tool discovery; fix and validate again until it passes (remote MCPs go directly to connection setup); " +
		"(5) only then call create_mcp_server to install and register it, and write the linked skill. Ask the user at most one or two short questions if something decides the design. " +
		"When it works, finish the task that the user originally asked for.", nil
}
