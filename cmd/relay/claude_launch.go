package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// What `relay start claude` hands to Claude Code.
//
// Claude Code reads its settings files (~/.claude/settings.json, .claude/settings.json in the folder)
// and a value in their "env" block overrides the same variable exported by the shell. So a base URL or a
// model left there by an earlier setup beat the variables Relay exports, and Claude Code talked to some
// other server ("502 Bad Gateway ... check your inference gateway (other-host)") or to a pinned model.
// Settings given on the command line (--settings) come before those files, so Relay puts everything
// Claude Code needs in a settings file of its own and passes it with --settings, together with --model.

const defaultClaudeContext = 131072

// claudeContext is the window to declare for Claude Code, which does not know the ids of other models and
// assumes 200K or 1M: the smallest known window of the four chosen models, else a middle value.
func claudeContext(models []gwModelInfo, slots map[string]string) int {
	known := map[string]int{}
	for _, m := range models {
		if m.Context > 0 {
			known[m.ID] = m.Context
		}
	}
	best := 0
	for _, id := range slots {
		if c := known[id]; c > 0 && (best == 0 || c < best) {
			best = c
		}
	}
	if best == 0 {
		return defaultClaudeContext
	}
	return best
}

// claudeEnvBlock is the "env" of the settings file for Claude Code.
func claudeEnvBlock(base, token string, slots map[string]string, ctx int) map[string]string {
	noProxy := "127.0.0.1,localhost,::1"
	if have := os.Getenv("NO_PROXY"); have != "" {
		noProxy = have + "," + noProxy
	}
	return map[string]string{
		"ANTHROPIC_BASE_URL":             base,
		"ANTHROPIC_AUTH_TOKEN":           token,
		"ANTHROPIC_API_KEY":              "", // a real key of the user must not be sent to Relay
		"ANTHROPIC_MODEL":                slots["default"],
		"ANTHROPIC_DEFAULT_OPUS_MODEL":   slots["opus"],
		"ANTHROPIC_DEFAULT_SONNET_MODEL": slots["sonnet"],
		"ANTHROPIC_DEFAULT_HAIKU_MODEL":  slots["haiku"],
		"ANTHROPIC_SMALL_FAST_MODEL":     slots["haiku"],
		// the window of models Claude Code does not know (it warns "isn't recognized" otherwise)
		"CLAUDE_CODE_MAX_CONTEXT_TOKENS": strconv.Itoa(ctx),
		"NO_PROXY":                       noProxy,
		"no_proxy":                       noProxy,
	}
}

// writeClaudeSettings writes <home>/claude-settings.json (only the owner can read it: it holds the token
// of the gateway) and returns its path.
func writeClaudeSettings(home string, env map[string]string) (string, error) {
	b, err := json.MarshalIndent(map[string]any{"env": env}, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(home, "claude-settings.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// claudeArgs puts --settings and (unless the user gave one) --model in front of the user's arguments.
func claudeArgs(settingsPath, model string, args []string) []string {
	out := []string{"--settings", settingsPath}
	hasModel := false
	for _, a := range args {
		if a == "--model" || strings.HasPrefix(a, "--model=") {
			hasModel = true
		}
	}
	if !hasModel {
		out = append(out, "--model", model)
	}
	return append(out, args...)
}

// claudeSettingsConflicts lists the settings files of Claude Code that set a base URL other than Relay's.
// They are overridden for the session, but the user should know about them (and about a Claude Code that
// is also used without Relay).
func claudeSettingsConflicts(cwd, base string) []string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(h, ".claude")
		}
	}
	var files []string
	if dir != "" {
		files = append(files, filepath.Join(dir, "settings.json"))
	}
	if cwd != "" {
		files = append(files, filepath.Join(cwd, ".claude", "settings.json"), filepath.Join(cwd, ".claude", "settings.local.json"))
	}
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var v struct {
			Env map[string]any `json:"env"`
		}
		if json.Unmarshal(b, &v) != nil {
			continue
		}
		if u, ok := v.Env["ANTHROPIC_BASE_URL"]; ok {
			s := strings.TrimSpace(fmt.Sprint(u))
			if s != "" && strings.TrimRight(s, "/") != strings.TrimRight(base, "/") {
				out = append(out, fmt.Sprintf("%s sets ANTHROPIC_BASE_URL=%s", f, s))
			}
		}
	}
	return out
}
