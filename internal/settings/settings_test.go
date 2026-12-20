package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultsAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st := Open(dir)
	d := st.Get()
	if !d.ShowThoughts || d.StreamSpeed != "normal" || !d.Mouse || !d.Mascot || d.Sidebar != "auto" {
		t.Fatalf("defaults: %+v", d)
	}
	d.ShowThoughts = false
	d.StreamSpeed = "bogus"
	d.TextWidth = 5
	d.ProcessArgs = map[string]string{"llamacpp": "-m /m/q.gguf", "x": "  "}
	d.Autostart = map[string]bool{"ollama": true}
	got, err := st.Set(d)
	if err != nil {
		t.Fatal(err)
	}
	if got.StreamSpeed != "normal" || got.TextWidth != 40 || len(got.ProcessArgs) != 1 {
		t.Errorf("cleaned: %+v", got)
	}
	again := Open(dir).Get()
	if again.ShowThoughts || again.ProcessArgs["llamacpp"] != "-m /m/q.gguf" || !again.Autostart["ollama"] {
		t.Errorf("not persisted: %+v", again)
	}

	// a file with only some fields keeps the defaults for the others
	_ = os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"stream_speed":"fast"}`), 0o600)
	p := Open(dir).Get()
	if p.StreamSpeed != "fast" || !p.ShowThoughts || !p.Mouse {
		t.Errorf("partial file: %+v", p)
	}
	// a broken file gives the defaults
	_ = os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{broken`), 0o600)
	if !Open(dir).Get().ShowThoughts {
		t.Error("broken file")
	}
	if SpeedCPS("instant") != 0 || SpeedCPS("slow") >= SpeedCPS("normal") || SpeedCPS("normal") >= SpeedCPS("fast") {
		t.Error("speeds")
	}
}

func TestMascotArtIsBoundedAndTerminalSafe(t *testing.T) {
	s := Default()
	s.MascotArt = " /\\_/\\\\\n( o.o )\x1b[31m\n" + strings.Repeat("x", 120)
	s.Clean()
	if !strings.Contains(s.MascotArt, "\n") {
		t.Fatalf("newlines should be preserved: %q", s.MascotArt)
	}
	if strings.ContainsRune(s.MascotArt, 27) {
		t.Fatalf("escape sequences must be removed: %q", s.MascotArt)
	}
	for _, line := range strings.Split(s.MascotArt, "\n") {
		if len([]rune(line)) > 100 {
			t.Fatalf("line was not bounded: %d", len([]rune(line)))
		}
	}
}

func TestOldFileGetsTheMascotKeysAndLosesTheDuplicateSwitch(t *testing.T) {
	dir := t.TempDir()
	old := `{"mascot": true, "sidebar_sections": {"mascot": false, "overview": true, "processes": true, "extensions": true}}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Open(dir).Get()
	if s.Mascot {
		t.Error("the old \"sidebar_sections.mascot: false\" switched the mascot off: that must still be so")
	}
	if s.MascotName != "relay" {
		t.Errorf("new keys take their defaults: %+v", s)
	}
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if !strings.Contains(text, `"mascot_name": "relay"`) {
		t.Errorf("the file must show the new keys:\n%s", text)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	sec, _ := raw["sidebar_sections"].(map[string]any)
	if _, still := sec["mascot"]; still {
		t.Errorf("the duplicate switch must be gone from sidebar_sections:\n%s", text)
	}
}

func TestMascotNameIsCleaned(t *testing.T) {
	s := Default()
	s.MascotName = "  cat\x1b[2J \n"
	s.Clean()
	if s.MascotName != "cat[2J" {
		t.Errorf("control characters go, spaces at the ends go: %q", s.MascotName)
	}
	s.MascotName = "   "
	s.Clean()
	if s.MascotName != "relay" {
		t.Errorf("an empty name is the built-in mascot: %q", s.MascotName)
	}
	s.MascotName = strings.Repeat("a", 1000)
	s.Clean()
	if len([]rune(s.MascotName)) != 400 {
		t.Errorf("the name is limited: %d", len([]rune(s.MascotName)))
	}
}

func TestContextSwitchDefaultsAndBounds(t *testing.T) {
	dir := t.TempDir()
	d := Open(dir).Get().ContextSwitch
	if !d.Enabled || !d.Auto || d.Tokens != DefaultContextTokens {
		t.Fatalf("defaults: %+v", d)
	}
	// the new key is written into an older file so that it can be seen and edited
	_ = os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"stream_speed":"fast"}`), 0o600)
	_ = Open(dir)
	if b, _ := os.ReadFile(filepath.Join(dir, "settings.json")); !strings.Contains(string(b), `"context_switch"`) {
		t.Errorf("the file must get the new key: %s", b)
	}
	// a partial block keeps the other defaults
	_ = os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"context_switch":{"auto":false}}`), 0o600)
	p := Open(dir).Get().ContextSwitch
	if !p.Enabled || p.Auto || p.Tokens != DefaultContextTokens {
		t.Errorf("partial block: %+v", p)
	}
	for in, want := range map[int]int{0: DefaultContextTokens, 10: MinContextTokens, 90000: 90000, 1 << 30: MaxContextTokens, -5: MinContextTokens} {
		s := Default()
		s.ContextSwitch.Tokens = in
		s.Clean()
		if s.ContextSwitch.Tokens != want {
			t.Errorf("tokens %d -> %d, want %d", in, s.ContextSwitch.Tokens, want)
		}
	}
	// it is saved and read back
	st := Open(dir)
	s := st.Get()
	s.ContextSwitch = ContextSwitch{Enabled: false, Auto: false, Tokens: 50000}
	if _, err := st.Set(s); err != nil {
		t.Fatal(err)
	}
	if got := Open(dir).Get().ContextSwitch; got != (ContextSwitch{Enabled: false, Auto: false, Tokens: 50000}) {
		t.Errorf("round trip: %+v", got)
	}
}
