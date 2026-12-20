package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestParseStart(t *testing.T) {
	o, err := parseStart([]string{"opencode", "--", "--model", "relay/relay-hard"})
	if err != nil || o.launcher != "opencode" || len(o.args) != 2 || o.args[0] != "--model" {
		t.Fatalf("opencode: %+v %v", o, err)
	}
	o, err = parseStart([]string{"openclaw", "--configure", "--", "dashboard"})
	if err != nil || !o.configure || len(o.args) != 1 || o.args[0] != "dashboard" {
		t.Fatalf("openclaw: %+v %v", o, err)
	}
	if o, _ := parseStart(nil); !o.help {
		t.Error("no arguments: help")
	}
	if o, _ := parseStart([]string{"opencode", "--help"}); !o.help {
		t.Error("--help")
	}
	o, err = parseStart([]string{"claude", "--model", "gemini/x"})
	if err != nil || o.model != "gemini/x" || o.launcher != "claude" {
		t.Errorf("Claude Relay model option: %+v %v", o, err)
	}
	o, err = parseStart([]string{"claude", "--default-model", "a/default", "--opus-model", "b/opus", "--sonnet-model", "c/sonnet", "--haiku-model", "d/haiku"})
	if err != nil || o.defaultModel != "a/default" || o.opusModel != "b/opus" || o.sonnetModel != "c/sonnet" || o.haikuModel != "d/haiku" {
		t.Errorf("Claude role model options: %+v %v", o, err)
	}
	o, err = parseStart([]string{"codex", "--model", "openrouter/openai/gpt-5", "--", "--full-auto"})
	if err != nil || o.launcher != "codex" || o.model != "openrouter/openai/gpt-5" || len(o.args) != 1 || o.args[0] != "--full-auto" {
		t.Errorf("Codex options: %+v %v", o, err)
	}
	o, err = parseStart([]string{"claude", "--model", "gemini/x", "--", "--verbose"})
	if err != nil || o.model != "gemini/x" || len(o.args) != 1 || o.args[0] != "--verbose" {
		t.Errorf("Claude options split: %+v %v", o, err)
	}
	o, err = parseStart([]string{"--list"})
	if err != nil || !o.list {
		t.Errorf("list option: %+v %v", o, err)
	}
	if _, err := parseStart([]string{"claude", "--model"}); err == nil {
		t.Error("missing model value must fail")
	}
}

func TestStartHelpDescribesLaunchersAndProblems(t *testing.T) {
	for _, want := range []string{"opencode", "openclaw", "--configure", "OPENCODE_CONFIG_CONTENT", "daemon.json",
		"Examples:", "Common problems:", "relay keys", "Requirements:", "model_not_found", "do not exist any more", "four role slots", "--list", "codex", "Responses API", "--default-model"} {
		if !strings.Contains(startHelp, want) {
			t.Errorf("the help of relay start lacks %q", want)
		}
	}
	if strings.Contains(startHelp, `\n`) {
		t.Error("the help has a literal backslash-n")
	}
}

func testModels() []gwModelInfo {
	return []gwModelInfo{{ID: "ollama/granite4.1:3b", Context: 32768}, {ID: "gemini/gemini-2.5-flash"}}
}

func TestOpenCodeConfigListsTheRealModels(t *testing.T) {
	text, err := opencodeConfig("http://127.0.0.1:8787/v1", testModels())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "secret") || strings.Contains(text, "relay-") {
		t.Errorf("the token is read from the environment and there are no modes: %s", text)
	}
	var cfg struct {
		Model     string `json:"model"`
		Providers map[string]struct {
			Package   string            `json:"package"`
			Settings  map[string]string `json:"settings"`
			Discovery map[string]string `json:"discovery"`
			Models    map[string]struct {
				Name         string `json:"name"`
				Capabilities struct {
					Tools bool `json:"tools"`
				} `json:"capabilities"`
			} `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal([]byte(text), &cfg); err != nil {
		t.Fatal(err)
	}
	p := cfg.Providers["relay"]
	if p.Package != "@opencode/ai/providers/openai-compatible" || p.Settings["baseURL"] != "http://127.0.0.1:8787/v1" ||
		p.Settings["apiKey"] != "{env:RELAY_GATEWAY_TOKEN}" || p.Discovery["format"] != "openai" || len(p.Models) != 2 {
		t.Errorf("config: %+v", cfg)
	}
	if m := p.Models["ollama/granite4.1:3b"]; m.Name != "ollama/granite4.1:3b" || !m.Capabilities.Tools {
		t.Errorf("model: %+v", m)
	}
	if cfg.Model != "" {
		t.Errorf("the default model of OpenCode is not changed by default: %q", cfg.Model)
	}
	selected, err := opencodeConfigSelected("http://127.0.0.1:8787/v1", testModels(), "gemini/gemini-2.5-flash")
	if err != nil || !strings.Contains(selected, `"model":"relay/gemini/gemini-2.5-flash"`) {
		t.Errorf("selected OpenCode model: %s (%v)", selected, err)
	}
}

func TestOpenCodeLaunchEnvironmentReplacesStaleRelayValues(t *testing.T) {
	env := withEnv(
		[]string{"PATH=/bin", "OPENCODE_CONFIG_CONTENT={}", "RELAY_GATEWAY_TOKEN=old", "RELAY_GATEWAY_URL=http://old"},
		`OPENCODE_CONFIG_CONTENT={"provider":{}}`,
		"RELAY_GATEWAY_TOKEN=new",
		"RELAY_GATEWAY_URL=http://127.0.0.1:8787/v1",
	)
	got := map[string][]string{}
	for _, item := range env {
		k, v, ok := strings.Cut(item, "=")
		if ok {
			got[k] = append(got[k], v)
		}
	}
	for key, want := range map[string]string{
		`OPENCODE_CONFIG_CONTENT`: `{"provider":{}}`,
		"RELAY_GATEWAY_TOKEN":     "new",
		"RELAY_GATEWAY_URL":       "http://127.0.0.1:8787/v1",
	} {
		if len(got[key]) != 1 || got[key][0] != want {
			t.Errorf("%s = %v, want exactly %q", key, got[key], want)
		}
	}
	if got["PATH"][0] != "/bin" {
		t.Errorf("PATH was not preserved: %v", got["PATH"])
	}
}

func TestOpenCodeConfigEnablesLiveGatewayDiscovery(t *testing.T) {
	models := make([]gwModelInfo, 444)
	for i := range models {
		models[i] = gwModelInfo{ID: fmt.Sprintf("openrouter/vendor/model-%03d", i)}
	}
	text, err := opencodeConfig("http://127.0.0.1:8787/v1", models)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(text), &cfg); err != nil {
		t.Fatal(err)
	}
	providers := cfg["providers"].(map[string]any)
	relay := providers["relay"].(map[string]any)
	discovery := relay["discovery"].(map[string]any)
	if discovery["format"] != "openai" {
		t.Fatalf("OpenCode must refresh the provider catalog from the OpenAI-compatible /v1/models endpoint: %v", discovery)
	}
	listed := relay["models"].(map[string]any)
	if len(listed) != 444 || listed["openrouter/vendor/model-443"] == nil {
		t.Fatalf("startup fallback must include all 444 models, got %d", len(listed))
	}
}

func TestParseGatewayModels(t *testing.T) {
	got := parseGatewayModels([]byte(`{"data":[{"id":"a/b","context_length":4096},{"id":""},{"id":"c"}]}`))
	if len(got) != 2 || got[0].ID != "a/b" || got[0].Context != 4096 || got[1].ID != "c" {
		t.Errorf("models: %+v", got)
	}
	if got := parseGatewayModels([]byte(`not json`)); len(got) != 0 {
		t.Errorf("broken answer: %v", got)
	}
}

func TestMergeOpenClawKeepsTheRestOfTheConfig(t *testing.T) {
	old := `{
  "gateway": {"port": 18789},
  "models": {"providers": {"lmstudio": {"baseUrl": "http://127.0.0.1:1234/v1", "api": "openai-completions"}}},
  "agents": {"defaults": {"model": {"primary": "lmstudio/qwen"}, "workspace": "~/w"}}
}`
	out, err := mergeOpenClaw([]byte(old), "http://127.0.0.1:8787/v1", "tok", testModels())
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	provs := cfg["models"].(map[string]any)["providers"].(map[string]any)
	if provs["lmstudio"] == nil || provs["relay"] == nil {
		t.Fatalf("providers: %v", provs)
	}
	models := provs["relay"].(map[string]any)["models"].([]any)
	if len(models) != 2 || models[0].(map[string]any)["id"] != "ollama/granite4.1:3b" || models[0].(map[string]any)["contextWindow"] != float64(32768) {
		t.Errorf("every model, with its context window when known: %v", models)
	}
	if cfg["gateway"].(map[string]any)["port"] != float64(18789) {
		t.Error("other sections are kept")
	}
	defs := cfg["agents"].(map[string]any)["defaults"].(map[string]any)
	if defs["model"].(map[string]any)["primary"] != "lmstudio/qwen" || defs["workspace"] != "~/w" {
		t.Errorf("the default model of the user stays: %v", defs)
	}
	if !relayInOpenClaw(cfg, "http://127.0.0.1:8787/v1", "tok") || relayInOpenClaw(cfg, "http://127.0.0.1:8787/v1", "other") {
		t.Error("relayInOpenClaw must match the address and the token")
	}
}

func TestMergeOpenClawIntoAnEmptyOrBrokenConfig(t *testing.T) {
	out, err := mergeOpenClaw(nil, "http://127.0.0.1:1/v1", "tok", testModels())
	if err != nil || !strings.Contains(string(out), `"primary": "relay/ollama/granite4.1:3b"`) {
		t.Fatalf("new config: %v %s", err, out)
	}
	if _, err := mergeOpenClaw([]byte("{ // comment\n \"a\": 1,\n}"), "u", "t", nil); err != errNotPlainJSON {
		t.Errorf("JSON5 must not be rewritten: %v", err)
	}
	if _, err := mergeOpenClaw([]byte(`{"models": 5}`), "u", "t", nil); err == nil {
		t.Error("a section of the wrong type is reported, not overwritten")
	}
}

func TestParseStartPassesAnyOtherProgramAsItIs(t *testing.T) {
	o, err := parseStart([]string{"aider", "--model", "x", "--help"})
	if err != nil || o.launcher != "aider" || o.help || o.configure || strings.Join(o.args, " ") != "--model x --help" {
		t.Fatalf("aider: %+v %v", o, err)
	}
	o, _ = parseStart([]string{"python", "--", "script.py"})
	if strings.Join(o.args, " ") != "script.py" {
		t.Errorf("a leading -- is dropped: %v", o.args)
	}
}

func TestGatewayEnvironmentForOtherPrograms(t *testing.T) {
	base := []string{"PATH=/bin", "OPENAI_API_KEY=real-key", "ANTHROPIC_API_KEY=real-anthropic"}
	env := gatewayEnv(base, "http://127.0.0.1:8787", "tok", "aider", "ollama/x:1b")
	get := func(env []string, key string) (string, int) {
		v, n := "", 0
		for _, e := range env {
			if strings.HasPrefix(e, key+"=") {
				v, n = strings.TrimPrefix(e, key+"="), n+1
			}
		}
		return v, n
	}
	for key, want := range map[string]string{
		"OPENAI_BASE_URL": "http://127.0.0.1:8787/v1", "OPENAI_API_BASE": "http://127.0.0.1:8787/v1", "OPENAI_API_KEY": "tok",
		"ANTHROPIC_BASE_URL": "http://127.0.0.1:8787", "ANTHROPIC_API_KEY": "tok", "RELAY_GATEWAY_TOKEN": "tok", "PATH": "/bin",
	} {
		if v, n := get(env, key); v != want || n != 1 {
			t.Errorf("%s = %q (%d times), want %q once", key, v, n, want)
		}
	}
	claude := gatewayEnv(base, "http://127.0.0.1:8787", "tok", "/usr/bin/claude", "ollama/x:1b")
	if v, _ := get(claude, "ANTHROPIC_AUTH_TOKEN"); v != "tok" {
		t.Errorf("Claude Code gets a token: %q", v)
	}
	if v, _ := get(claude, "ANTHROPIC_API_KEY"); v != "" {
		t.Errorf("the real Anthropic key must not stay for Claude Code: %q", v)
	}
	for _, key := range []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_SMALL_FAST_MODEL"} {
		if v, _ := get(claude, key); v != "ollama/x:1b" {
			t.Errorf("%s = %q: every kind of request goes to the model that was chosen", key, v)
		}
	}
}

func TestPresetArgs(t *testing.T) {
	if got := presetArgs("aider", []string{"file.py"}, "ollama/x:1b"); strings.Join(got, " ") != "--model openai/ollama/x:1b file.py" {
		t.Errorf("aider: %v", got)
	}
	if got := presetArgs("aider", []string{"--model=gpt-4o"}, "m"); len(got) != 1 {
		t.Errorf("the user's own model stays: %v", got)
	}
	if got := presetArgs("other", []string{"a"}, "m"); len(got) != 1 {
		t.Errorf("other programs: %v", got)
	}
}

func TestGatewayRecipesCarryTheRealAddressAndKey(t *testing.T) {
	list := recipes("http://127.0.0.1:8787", "secret-token", "ollama/x:1b")
	ids := map[string]bool{}
	for _, r := range list {
		ids[r.id] = true
		if r.id != "cursor" && r.id != "codex" && r.id != "opencode" && r.id != "openclaw" && r.id != "aider" && r.id != "claude" {
			if !strings.Contains(r.text, "secret-token") || !strings.Contains(r.text, "127.0.0.1:8787") {
				t.Errorf("%s lacks the address or the key:\n%s", r.id, r.text)
			}
		}
	}
	for _, id := range []string{"env", "curl", "continue", "cline", "zed", "openwebui", "librechat", "gui", "claude", "aider"} {
		if !ids[id] {
			t.Errorf("no setup for %s", id)
		}
	}
	if !strings.HasPrefix(list[0].text, "export OPENAI_BASE_URL=http://127.0.0.1:8787/v1") {
		t.Errorf("the first recipe is the environment: %q", list[0].text)
	}
	for _, r := range list {
		if strings.Contains(r.text, "relay-auto") || strings.Contains(r.text, "relay-small") || strings.Contains(r.text, "<model>") {
			t.Errorf("%s: no modes, and the placeholder is filled in:\n%s", r.id, r.text)
		}
	}
	if !strings.Contains(list[2].text+list[3].text, "ollama/x:1b") {
		t.Error("the setup names a real model")
	}
}
