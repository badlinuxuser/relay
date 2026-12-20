package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScratchToolsStayInTheirFolderAndNeedNoApproval(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s.tmp")
	reg := NewRegistry(t.TempDir())
	for _, tl := range ScratchTools(dir) {
		reg.Add(tl)
	}
	run := func(name string, args map[string]any) (string, error) {
		tl, ok := reg.Get(name)
		if !ok {
			t.Fatalf("no tool %s", name)
		}
		if tl.NeedsApproval() {
			t.Errorf("%s must not ask for approval", name)
		}
		b, _ := json.Marshal(args)
		return tl.Run(context.Background(), b)
	}
	if _, err := run("scratch_write", map[string]any{"path": "notes/a.md", "content": "one\ntwo"}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "notes", "a.md")); err != nil || string(b) != "one\ntwo" {
		t.Fatalf("file not in the scratch folder: %q %v", b, err)
	}
	out, err := run("scratch_read", map[string]any{"path": filepath.Join(dir, "notes", "a.md")}) // an absolute path inside is fine
	if err != nil || !strings.Contains(out, "two") {
		t.Fatalf("read: %q %v", out, err)
	}
	if out, err := run("scratch_list", map[string]any{}); err != nil || !strings.Contains(out, "notes/") {
		t.Fatalf("list: %q %v", out, err)
	}
	if _, err := run("scratch_edit", map[string]any{"path": "notes/a.md", "old_text": "one", "new_text": "1"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../escape.txt", filepath.Join(filepath.Dir(dir), "escape.txt")} {
		if _, err := run("scratch_write", map[string]any{"path": bad, "content": "x"}); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	// the workspace tools are still there and still ask
	if tl, _ := reg.Get("write_file"); tl == nil || !tl.NeedsApproval() {
		t.Error("write_file must still need approval")
	}
	if ScratchTools("") != nil {
		t.Error("no folder, no tools")
	}
}
