package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mpkg "relay/internal/mascot"
	"relay/internal/settings"
)

func seededHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("RELAY_HOME", home)
	for _, f := range mpkg.Defaults() {
		p := filepath.Join(home, filepath.FromSlash(f.Rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestChosenMascotIsDrawnInTheSidebar(t *testing.T) {
	home := seededHome(t)
	if err := os.WriteFile(filepath.Join(home, "mascots", "mine.txt"), []byte(" /\\_/\\\n( o.o )"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := testModel()
	m.width, m.height = 160, 40
	m = withSettings(m, func(s *settings.Settings) { s.MascotName = "mine" })
	m.mv.sync("mine", time.Now())
	if m.mv.pack == nil || m.mv.err != "" {
		t.Fatalf("the mascot did not load: %q", m.mv.err)
	}
	out := m.View()
	if !strings.Contains(out, "( o.o )") {
		t.Errorf("the chosen mascot must be on screen:\n%s", out)
	}
	if strings.Contains(out, "▀") {
		t.Error("the pixel mascot must not be drawn when another one is chosen")
	}
}

func TestSmallModeIsOrangeWithTheClaudeMascot(t *testing.T) {
	seededHome(t)
	t.Cleanup(func() { claudeTint = false })
	m := testModel()
	m.mv.sync("claude", time.Now())
	if got := themeFor("small", 0).accent; got != "#E8845F" {
		t.Errorf("small with claude: %s", got)
	}
	if themeFor("medium", 0).accent != "#A07CFF" || themeFor("hard", 0).accent != "#FF4D6A" {
		t.Error("the other modes keep their colours")
	}
	m.mv.sync("relay", time.Now().Add(time.Hour))
	if got := themeFor("small", 0).accent; got != "#67DD5D" {
		t.Errorf("small without it is green: %s", got)
	}
}

func TestClaudeMascotIsDrawnAsPixels(t *testing.T) {
	seededHome(t)
	t.Cleanup(func() { claudeTint = false })
	m := testModel()
	m.width, m.height = 160, 44
	m = withSettings(m, func(s *settings.Settings) { s.MascotName = "claude" })
	m.mv.sync("claude", time.Now())
	if m.mv.pack == nil {
		t.Fatalf("claude did not load: %s", m.mv.err)
	}
	if !strings.Contains(m.View(), "▀") {
		t.Error("a picture mascot is drawn with half blocks")
	}
}

func TestMissingMascotFallsBackToThePixelOne(t *testing.T) {
	seededHome(t)
	m := testModel()
	m.width, m.height = 160, 40
	m = withSettings(m, func(s *settings.Settings) { s.MascotName = "nobody" })
	m.mv.sync("nobody", time.Now())
	if m.mv.pack != nil || m.mv.err == "" {
		t.Fatal("an unknown mascot is an error, not a pack")
	}
	if out := m.View(); !strings.Contains(out, "▀") || !strings.Contains(out, "mascot:") {
		t.Error("the pixel mascot stays, with a note why the chosen one is not shown")
	}
}

func TestMascotFolderIsPickedUpWithoutRestart(t *testing.T) {
	home := seededHome(t)
	m := testModel()
	t0 := time.Now()
	m.mv.sync("fresh", t0)
	if m.mv.pack != nil {
		t.Fatal("not there yet")
	}
	if err := os.WriteFile(filepath.Join(home, "mascots", "fresh.txt"), []byte("(^_^)"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.mv.sync("fresh", t0.Add(mascotRecheck+time.Second))
	if m.mv.pack == nil {
		t.Fatalf("the new file must be found: %s", m.mv.err)
	}
}
