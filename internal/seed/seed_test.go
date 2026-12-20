package seed

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSeedFollowsTheRulesOfDefaultFiles(t *testing.T) {
	home := t.TempDir()
	v1 := []File{{"prompts/a.md", []byte("one")}, {"skills/s/SKILL.md", []byte("skill one")}, {"tools/t.json", []byte("{}")}}
	res, err := RunFiles(home, v1)
	if err != nil || len(res.Created) != 3 {
		t.Fatalf("first run: %+v %v", res, err)
	}
	pa := filepath.Join(home, "prompts", "a.md")
	if read(t, pa) != "one" || read(t, filepath.Join(home, "skills", "s", "SKILL.md")) != "skill one" {
		t.Fatal("files were not written")
	}

	// nothing changes when nothing is new
	if res, _ := RunFiles(home, v1); len(res.Created)+len(res.Updated) != 0 {
		t.Errorf("second run changed something: %+v", res)
	}

	// a file that is still as Relay wrote it is updated; a file the user changed is not
	if err := os.WriteFile(filepath.Join(home, "skills", "s", "SKILL.md"), []byte("my own skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	v2 := []File{{"prompts/a.md", []byte("two")}, {"skills/s/SKILL.md", []byte("skill two")}, {"tools/t.json", []byte("{}")}}
	res, err = RunFiles(home, v2)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, pa) != "two" || len(res.Updated) != 1 {
		t.Errorf("an unchanged default must be updated: %q %+v", read(t, pa), res)
	}
	if got := read(t, filepath.Join(home, "skills", "s", "SKILL.md")); got != "my own skill" {
		t.Errorf("the user's change was overwritten: %q", got)
	}

	// a file that the user deleted is not made again
	if err := os.Remove(filepath.Join(home, "tools", "t.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := RunFiles(home, v2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "tools", "t.json")); !os.IsNotExist(err) {
		t.Error("a deleted default came back")
	}
}

func TestDefaultsAreSkillsAndPromptsOnly(t *testing.T) {
	files := Defaults(nil)
	have := map[string]string{}
	for _, f := range files {
		have[f.Rel] = string(f.Data)
		if strings.HasPrefix(f.Rel, "tools/") {
			t.Errorf("no tools are seeded as files: %s", f.Rel)
		}
	}
	for _, rel := range []string{"prompts/ultra-leader.md", "prompts/ultra-member.md"} {
		if strings.TrimSpace(have[rel]) == "" {
			t.Errorf("missing default %s", rel)
		}
	}
	if !strings.Contains(have["prompts/ultra-leader.md"], "{{roster}}") {
		t.Error("the leader prompt keeps its placeholders")
	}
}

func TestOldDefaultsAreRemovedUnlessTheUserChangedThem(t *testing.T) {
	home := t.TempDir()
	old := []File{{"tools/git_status.json", []byte("{}")}, {"tools/mine.json", []byte("{}")}, {"prompts/keep.md", []byte("k")}}
	if _, err := RunFiles(home, old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "tools", "mine.json"), []byte(`{"edited":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := RunFiles(home, []File{{"prompts/keep.md", []byte("k")}}) // a new version without the tools
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 1 || res.Removed[0] != "tools/git_status.json" {
		t.Errorf("removed = %v", res.Removed)
	}
	if _, err := os.Stat(filepath.Join(home, "tools", "git_status.json")); !os.IsNotExist(err) {
		t.Error("an unchanged old default must be removed")
	}
	if got := read(t, filepath.Join(home, "tools", "mine.json")); got != `{"edited":true}` {
		t.Errorf("a file the user changed must stay: %q", got)
	}
	if read(t, filepath.Join(home, "prompts", "keep.md")) != "k" {
		t.Error("current defaults stay")
	}
}

func TestBaseMascotsAreSeededAsFiles(t *testing.T) {
	have := map[string]bool{}
	for _, f := range Defaults(nil) {
		have[f.Rel] = true
	}
	for _, rel := range []string{"mascots/claude/mascot.json", "mascots/claude/1.png", "mascots/claude/2.png", "mascots/linux/1.png", "mascots/linux/2.png"} {
		if !have[rel] {
			t.Errorf("missing base mascot file %s", rel)
		}
	}
}

func TestMissingBundledMascotIsRestoredDespiteOldManifest(t *testing.T) {
	home := t.TempDir()
	linux := File{"mascots/linux/1.png", []byte("frame")}
	if _, err := RunFiles(home, []File{linux}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, filepath.FromSlash(linux.Rel))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	res, err := RunFiles(home, []File{linux})
	if err != nil {
		t.Fatal(err)
	}
	if read(t, path) != "frame" || len(res.Created) != 1 {
		t.Fatalf("missing built-in mascot frame was not restored: result=%+v", res)
	}
}
