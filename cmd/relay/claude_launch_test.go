package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeContextIsTheSmallestKnownWindow(t *testing.T) {
	models := []gwModelInfo{{ID: "a", Context: 262144}, {ID: "b", Context: 32768}, {ID: "c"}}
	slots := map[string]string{"default": "a", "opus": "a", "sonnet": "b", "haiku": "c"}
	if got := claudeContext(models, slots); got != 32768 {
		t.Errorf("got %d", got)
	}
	if got := claudeContext(models, map[string]string{"default": "c"}); got != defaultClaudeContext {
		t.Errorf("no known window: %d", got)
	}
}

func TestClaudeSettingsFileCarriesTheGatewayAndTheModels(t *testing.T) {
	home := t.TempDir()
	slots := map[string]string{"default": "ollama/a", "opus": "ollama/b", "sonnet": "ollama/c", "haiku": "ollama/d"}
	path, err := writeClaudeSettings(home, claudeEnvBlock("http://127.0.0.1:8787", "tok", slots, 65536))
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("the file holds the token: %v", st.Mode())
	}
	b, _ := os.ReadFile(path)
	var v struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if v.Env["ANTHROPIC_BASE_URL"] != "http://127.0.0.1:8787" || v.Env["ANTHROPIC_AUTH_TOKEN"] != "tok" ||
		v.Env["ANTHROPIC_MODEL"] != "ollama/a" || v.Env["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "ollama/d" ||
		v.Env["CLAUDE_CODE_MAX_CONTEXT_TOKENS"] != "65536" || v.Env["ANTHROPIC_API_KEY"] != "" ||
		!strings.Contains(v.Env["NO_PROXY"], "127.0.0.1") {
		t.Errorf("%v", v.Env)
	}
}

func TestClaudeArgsAddSettingsAndModelUnlessTheUserGaveOne(t *testing.T) {
	got := strings.Join(claudeArgs("/s.json", "m", []string{"-p", "hi"}), " ")
	if got != "--settings /s.json --model m -p hi" {
		t.Errorf("%s", got)
	}
	got = strings.Join(claudeArgs("/s.json", "m", []string{"--model", "x"}), " ")
	if got != "--settings /s.json --model x" {
		t.Errorf("the user's model stays: %s", got)
	}
}

func TestOtherBaseURLInClaudeSettingsIsReported(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://llm-api.fun"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := claudeSettingsConflicts(cwd, "http://127.0.0.1:8787")
	if len(got) != 1 || !strings.Contains(got[0], "llm-api.fun") {
		t.Fatalf("%v", got)
	}
	if err := os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(`{"env":{"ANTHROPIC_BASE_URL":"http://127.0.0.1:8787/"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := claudeSettingsConflicts(cwd, "http://127.0.0.1:8787"); len(got) != 0 {
		t.Errorf("the same address is no conflict: %v", got)
	}
}
