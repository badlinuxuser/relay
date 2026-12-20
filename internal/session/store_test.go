package session

import (
	"os"
	"path/filepath"
	"testing"

	"relay/internal/provider"
)

func TestTotalsSurviveReload(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	s := st.Create("small", "/w")
	s.TokensIn, s.TokensOut, s.Cost = 120, 30, 0.004
	s.Messages = append(s.Messages, providerMsg("hi"))
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	again := NewStore(dir) // a fresh process reads it from disk
	got, err := again.Get(s.ID)
	if err != nil || got.TokensIn != 120 || got.TokensOut != 30 || got.Cost != 0.004 {
		t.Fatalf("reload: %+v %v", got, err)
	}
	list := again.List()
	if len(list) != 1 || list[0].TokensIn != 120 || list[0].Messages != 1 {
		t.Errorf("list: %+v", list)
	}
	if err := again.Delete(s.ID); err != nil {
		t.Fatal(err)
	}
	if len(NewStore(dir).List()) != 0 {
		t.Error("deleted session is gone from disk")
	}
	if again.Delete("../x") == nil || again.Delete(s.ID) == nil {
		t.Error("bad or missing ids are errors")
	}
}

func providerMsg(text string) provider.Message { return provider.Message{Role: "user", Content: text} }

func TestTheScratchFolderLivesAndDiesWithTheSession(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	sess := st.Create("small", "/w")
	tmp := st.TmpDir(sess.ID)
	if fi, err := os.Stat(tmp); err != nil || !fi.IsDir() {
		t.Fatalf("a new session has a scratch folder: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, "context"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "context", "segment-001.md"), []byte("saved"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := st.List(); len(got) != 1 {
		t.Fatalf("the scratch folder must not show up as a session: %+v", got)
	}
	if err := st.Delete(sess.ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{tmp, filepath.Join(dir, sess.ID+".json")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s must be gone", p)
		}
	}
	if err := st.Delete(sess.ID); err == nil {
		t.Error("deleting twice is an error")
	}
	if st.TmpDir("../x") != "" || st.TmpDir("") != "" {
		t.Error("a bad id has no folder")
	}
	// a session whose file is already gone but whose folder is left is cleaned up
	orphan, _ := st.EnsureTmp("20200101-000000-aaaaaa")
	if err := st.Delete("20200101-000000-aaaaaa"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Error("the orphan folder must be removed")
	}
}

func TestTheSegmentSurvivesAReload(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	sess := st.Create("small", "/w")
	sess.Segment, sess.SegStart, sess.Handoff = 2, 5, "summary"
	if err := st.Save(sess); err != nil {
		t.Fatal(err)
	}
	again, err := NewStore(dir).Get(sess.ID)
	if err != nil || again.Segment != 2 || again.SegStart != 5 || again.Handoff != "summary" {
		t.Fatalf("%+v %v", again, err)
	}
	if got := NewStore(dir).List(); len(got) != 1 || got[0].Segment != 2 {
		t.Errorf("the list knows the segment: %+v", got)
	}
}
