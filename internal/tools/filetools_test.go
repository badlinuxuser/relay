package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeTool(t *testing.T, dir, file, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFileToolsLoadValidateAndSkipBadOnes(t *testing.T) {
	dir := t.TempDir()
	writeTool(t, dir, "good.json", `{"name":"say","description":"Say a word","command":["echo","{{word}}"],"parameters":[{"name":"word","type":"string","required":true}]}`)
	writeTool(t, dir, "bad_json.json", `{not json`)
	writeTool(t, dir, "reserved.json", `{"name":"run_shell","description":"x","command":["echo"]}`)
	writeTool(t, dir, "noparam.json", `{"name":"oops","description":"x","command":["echo","{{missing}}"]}`)
	writeTool(t, dir, "nodesc.json", `{"name":"nodesc","command":["echo"]}`)
	writeTool(t, dir, "zdup.json", `{"name":"say","description":"again","command":["echo"]}`)
	writeTool(t, dir, "notes.txt", `ignored`)
	list, problems := LoadFileTools(dir, dir)
	if len(list) != 1 || list[0].Spec().Name != "say" {
		t.Fatalf("tools = %d", len(list))
	}
	if len(problems) != 5 {
		t.Errorf("problems = %d: %v", len(problems), problems)
	}
	if !list[0].NeedsApproval() {
		t.Error("a file tool always asks first")
	}
	if !json.Valid(list[0].Spec().Schema) {
		t.Error("schema")
	}
	if l, p := LoadFileTools(filepath.Join(dir, "none"), dir); l != nil || p != nil {
		t.Error("a missing folder is not an error")
	}
}

func TestFileToolArgumentsAreSubstitutedWithoutAShell(t *testing.T) {
	dir := t.TempDir()
	writeTool(t, dir, "t.json", `{"name":"demo","description":"d","command":["echo","a-{{x}}","{{opt}}","{{n}}"],
"parameters":[{"name":"x","type":"string","required":true},{"name":"opt","type":"string"},{"name":"n","type":"integer","default":7},
{"name":"mode","type":"string","enum":["fast","slow"]}]}`)
	list, _ := LoadFileTools(dir, dir)
	tl := list[0].(*fileTool)
	argv, err := tl.argv(json.RawMessage(`{"x":"1; rm -rf /"}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"echo", "a-1; rm -rf /", "7"} // the optional whole-argument parameter is left out; the default is used
	if strings.Join(argv, "|") != strings.Join(want, "|") {
		t.Errorf("argv = %q", argv)
	}
	if d := tl.Describe(json.RawMessage(`{"x":"v"}`)); !strings.HasPrefix(d, "$ echo a-v") {
		t.Errorf("the approval must show the command line: %q", d)
	}
	for _, bad := range []string{`{}`, `{"x":1}`, `{"x":"a","n":1.5}`, `{"x":"a","mode":"medium"}`} {
		if _, err := tl.argv(json.RawMessage(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}

func TestFileToolRunsAProgramInTheWorkspace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses ls")
	}
	dir := t.TempDir()
	ws := t.TempDir()
	writeTool(t, dir, "t.json", `{"name":"lsws","description":"d","command":["ls"],"timeout_seconds":10}`)
	if err := os.WriteFile(filepath.Join(ws, "marker.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	list, _ := LoadFileTools(dir, ws)
	out, err := list[0].Run(context.Background(), nil)
	if err != nil || !strings.Contains(out, "marker.txt") || !strings.Contains(out, "[exit code 0]") {
		t.Errorf("out=%q err=%v", out, err)
	}
	writeTool(t, dir, "f.json", `{"name":"fails","description":"d","command":["ls","/definitely/not/here"]}`)
	list, _ = LoadFileTools(dir, ws)
	for _, tl := range list {
		if tl.Spec().Name == "fails" {
			if _, err := tl.Run(context.Background(), nil); err == nil {
				t.Error("a failing program is an error")
			}
		}
	}
}
