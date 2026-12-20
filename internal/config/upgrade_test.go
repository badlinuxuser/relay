package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const legacyConfig = `
listen = "127.0.0.1:9999"
default_mode = "hard"

[[providers]]
name = "ollama"
kind = "openai"
base_url = "http://127.0.0.1:11434/v1"

[[models]]
id = "small-a"
provider = "ollama"
model = "granite4.1:3b"
tier = "small"
tools = true

[[models]]
id = "big-b"
provider = "ollama"
model = "qwen3:32b"
tools = true

[modes.small]
models = ["small-a"]
max_steps = 8

[modes.hard]
models = ["big-b", "small-a"]
max_steps = 30

[[presets]]
name = "mine"
prompt = "Be nice."
`

func TestLegacyConfigIsRewrittenInTheCurrentForm(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.toml")
	if err := os.WriteFile(path, []byte(legacyConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Ensure(home)
	if err != nil || got != path {
		t.Fatalf("Ensure: %q %v", got, err)
	}
	text, _ := os.ReadFile(path)
	if strings.Contains(string(text), "models = [") {
		t.Errorf("the modes must not list models any more:\n%s", text)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatalf("the upgraded file must load: %v\n%s", err, text)
	}
	if c.DefaultModel != "big-b" || len(c.Fallback) != 1 || c.Fallback[0] != "small-a" {
		t.Errorf("default_model and fallback come from the chain of the default mode: %q %v", c.DefaultModel, c.Fallback)
	}
	if c.Listen != "127.0.0.1:9999" || c.DefaultMode != "hard" || c.Modes["hard"].MaxSteps != 30 || c.Modes["small"].MaxSteps != 8 {
		t.Errorf("settings are kept: %+v", c)
	}
	if len(c.Presets) != 1 || c.Presets[0].Prompt != "Be nice." {
		t.Errorf("presets are kept: %+v", c.Presets)
	}
	if _, ok := c.ModelByID("small-a"); !ok {
		t.Error("models are kept")
	}
	backups, _ := filepath.Glob(path + ".bak-*")
	if len(backups) != 1 {
		t.Fatalf("the old file is saved: %v", backups)
	}
	if old, _ := os.ReadFile(backups[0]); string(old) != legacyConfig {
		t.Error("the backup is the old file")
	}
	if _, err := os.Stat(filepath.Join(home, ExampleFile)); err != nil {
		t.Error("the documented example is written next to the config")
	}
	// a second start finds a file of the current form and leaves it alone
	if _, upgraded, err := UpgradeLegacy(path); err != nil || upgraded {
		t.Errorf("upgraded again: %v %v", upgraded, err)
	}
}

func TestCurrentConfigIsNotTouched(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.toml")
	mine := ExampleTOML + "\n# my comment\n"
	if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Ensure(home); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(path); string(now) != mine {
		t.Error("a file of the current form, with the user's comments, must stay as it is")
	}
	if backups, _ := filepath.Glob(path + ".bak-*"); len(backups) != 0 {
		t.Errorf("no backup is needed: %v", backups)
	}
}

func TestOpenCodeProvidersAreThereForNewAndOldFiles(t *testing.T) {
	check := func(c *Config) {
		t.Helper()
		zen, ok := c.ProviderByName("opencode")
		if !ok || zen.BaseURL != "https://opencode.ai/zen/v1" || len(zen.APIKeyEnv) != 1 || zen.APIKeyEnv[0] != "OPENCODE_API_KEY" || !zen.NeedsKey() {
			t.Errorf("opencode: %+v", zen)
		}
		gop, ok := c.ProviderByName("opencode-go")
		if !ok || gop.BaseURL != "https://opencode.ai/zen/go/v1" || gop.KeyName() != "opencode" {
			t.Errorf("opencode-go uses the key of opencode: %+v (key %q)", gop, gop.KeyName())
		}
	}
	c, err := Load(write(t, ExampleTOML))
	if err != nil {
		t.Fatal(err)
	}
	check(c)
	old, err := Load(write(t, legacyConfig))
	if err != nil {
		t.Fatal(err)
	}
	check(old) // a file written before they existed gets them too
}
