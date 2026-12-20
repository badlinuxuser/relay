package config

import (
	"os"
	"path/filepath"
)

// The files and folders that make up the extensions: plain files, no database.
//
//	<home>/mcp.json     MCP servers (the source of truth, edit by hand or with `relay mcp`)
//	<home>/skills/      one folder per skill, each with a SKILL.md
//	<home>/auth/        OAuth tokens and other credentials (owner only)
//	<home>/mascots/     mascots of the side panel (base ones are written, yours are picked up)

func MCPPath(home string) string      { return filepath.Join(home, "mcp.json") }
func SkillsDir(home string) string    { return filepath.Join(home, "skills") }
func AuthDir(home string) string      { return filepath.Join(home, "auth") }
func SkillsState(home string) string  { return filepath.Join(home, "skills.json") }
func MCPTrustPath(home string) string { return filepath.Join(home, "mcp-trust.json") }

// MascotsDir holds the mascots of the side panel: Relay writes a few base ones on the first start and
// picks up any you add (see internal/mascot).
func MascotsDir(home string) string { return filepath.Join(home, "mascots") }

// PromptsDir holds the prompts that Relay uses itself (the Ultra-Coding leader and members, the
// suggestions). They are plain text files made on first start; edit them freely.
func PromptsDir(home string) string { return filepath.Join(home, "prompts") }

// ToolsDir is where a user may put tools written as files (one JSON file per tool, see
// docs/FILE_TOOLS.md). Relay creates nothing there: it has no tools of its own as files.
func ToolsDir(home string) string { return filepath.Join(home, "tools") }

const emptyMCP = "{\n  \"servers\": {}\n}\n"

// EnsureLayout creates what is missing: mcp.json (empty), skills/ and auth/ (owner only).
func EnsureLayout(home string) error {
	if err := os.MkdirAll(SkillsDir(home), 0o755); err != nil {
		return err
	}
	for _, d := range []string{PromptsDir(home), MascotsDir(home)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(AuthDir(home), 0o700); err != nil {
		return err
	}
	_ = os.Chmod(AuthDir(home), 0o700) // no effect on Windows, which is fine
	p := MCPPath(home)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return os.WriteFile(p, []byte(emptyMCP), 0o600)
	}
	return nil
}
