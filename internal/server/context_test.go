package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"relay/internal/config"
	"relay/internal/proto"
	"relay/internal/provider"
)

// contextServer is a Relay server whose only model is a fake OpenAI-compatible endpoint. It answers
// the request for a summary with a fixed text and everything else with "ok", and keeps the bodies.
func contextServer(t *testing.T) (*Server, func(method, path, body string) *httptest.ResponseRecorder, *[]string) {
	t.Helper()
	var bodies []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		w.Header().Set("Content-Type", "text/event-stream")
		text := "ok"
		if strings.Contains(string(b), "Conversation to summarize") {
			text = "The user is porting a parser to Go. Done: the lexer in src/lexer.go. Left: the parser itself and the tests. No external dependencies."
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
	}))
	t.Cleanup(fake.Close)
	cfg := &config.Config{
		Listen: "127.0.0.1:0", DefaultMode: "small", DefaultModel: "m",
		Providers: []config.Provider{{Name: "p", Kind: "openai", BaseURL: fake.URL + "/v1", Discover: "none"}},
		Models:    []config.Model{{ID: "m", Provider: "p", Name: "m", Tools: true}},
		Modes:     map[string]config.Mode{"small": {MaxSteps: 1}},
	}
	s := New(cfg, t.TempDir(), "tok")
	h := s.Handler()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:8787"
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	return s, call, &bodies
}

func TestTheContextBlockOfTheSettingsPage(t *testing.T) {
	_, call := newTestServer(t)
	var v settingsView
	_ = json.Unmarshal(call("GET", "/api/settings", "").Body.Bytes(), &v)
	if c := v.Settings.ContextSwitch; !c.Enabled || !c.Auto {
		t.Fatalf("by default the switch is on and automatic: %+v", c)
	}
	rec := call("POST", "/api/settings", `{"context_switch":{"enabled":true,"auto":false,"tokens":50000}}`)
	if rec.Code != 200 {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if c := v.Settings.ContextSwitch; c.Auto || c.Tokens != 50000 {
		t.Errorf("saved: %+v", c)
	}
	rec = call("POST", "/api/settings", `{"context_switch":{"enabled":false,"auto":false,"tokens":1}}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if c := v.Settings.ContextSwitch; c.Enabled || c.Tokens < 4000 {
		t.Errorf("off, and a silly size is brought into range: %+v", c)
	}
	// other settings sent without the block keep it
	rec = call("POST", "/api/settings", `{"show_thoughts":false}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if v.Settings.ContextSwitch.Enabled {
		t.Error("a request that does not mention the block must not reset it")
	}
	if !strings.Contains(string(settingsHTML), "context_switch") {
		t.Error("the settings page must have the block")
	}
}

func TestALongSessionContinuesAsTheSameSessionAndDeletingItRemovesTheSavedContext(t *testing.T) {
	s, call, bodies := contextServer(t)
	if rec := call("POST", "/api/settings", `{"context_switch":{"enabled":true,"auto":false,"tokens":20000}}`); rec.Code != 200 {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	var si proto.SessionInfo
	_ = json.Unmarshal(call("POST", "/api/sessions", `{"mode":"small"}`).Body.Bytes(), &si)
	tmp := s.store.TmpDir(si.ID)
	if fi, err := os.Stat(tmp); err != nil || !fi.IsDir() {
		t.Fatalf("a new session has its scratch folder: %v", err)
	}

	sess, _ := s.store.Get(si.ID)
	sess.Title = "porting a parser"
	for i := 0; i < 10; i++ {
		sess.Messages = append(sess.Messages,
			provider.Message{Role: "user", Content: fmt.Sprintf("QUESTION-%d %s", i, strings.Repeat("q", 8000))},
			provider.Message{Role: "assistant", Content: fmt.Sprintf("ANSWER-%d %s", i, strings.Repeat("a", 8000))})
	}
	_ = s.store.Save(sess)
	before := len(sess.Messages)

	rec := call("POST", "/api/sessions/"+si.ID+"/messages", `{"text":"continue with the parser"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "new internal session") {
		t.Fatalf("send: %d\n%s", rec.Code, rec.Body)
	}
	last := ""
	for _, b := range *bodies { // the request that carried the user's message on
		if strings.Contains(b, "continue with the parser") && !strings.Contains(b, "Conversation to summarize") {
			last = b
		}
	}
	if !strings.Contains(last, "CONTEXT HANDOFF #1") || !strings.Contains(last, "continue with the parser") || strings.Contains(last, "QUESTION-0") {
		t.Fatalf("the model gets the summary and the new message, not the old part: handoff=%v new=%v old=%v\n%s", strings.Contains(last, "CONTEXT HANDOFF #1"), strings.Contains(last, "continue with the parser"), strings.Contains(last, "QUESTION-0"), last[max(0, len(last)-1500):])
	}

	// still one session, with the whole history
	var got proto.SessionInfo
	_ = json.Unmarshal(call("GET", "/api/sessions/"+si.ID, "").Body.Bytes(), &got)
	if got.ID != si.ID || len(got.Messages) < before || got.Segment != 1 {
		t.Fatalf("the same session, whole history, segment 1: id=%s msgs=%d (was %d) segment=%d", got.ID, len(got.Messages), before, got.Segment)
	}
	var list []proto.SessionInfo
	_ = json.Unmarshal(call("GET", "/api/sessions", "").Body.Bytes(), &list)
	if len(list) != 1 || list[0].ID != si.ID || list[0].Segment != 1 {
		t.Fatalf("one entry in the list: %+v", list)
	}
	// the saved context is on disk, in the folder of the session
	seg := filepath.Join(tmp, "context", "segment-001.md")
	if b, err := os.ReadFile(seg); err != nil || !strings.Contains(string(b), "QUESTION-0") {
		t.Fatalf("the transcript must be saved: %v", err)
	}
	// it is still there after a restart of the backend (a new store reads the session file)
	if again, err := s.store.Get(si.ID); err != nil || again.Handoff == "" || again.SegStart == 0 {
		t.Fatalf("the handoff is part of the saved session: %+v", again)
	}

	// deleting the session deletes the saved context
	if rec := call("DELETE", "/api/sessions/"+si.ID, ""); rec.Code != 200 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Error("the scratch folder must go with the session")
	}

	// and so does "delete all"
	var other proto.SessionInfo
	_ = json.Unmarshal(call("POST", "/api/sessions", `{"mode":"small"}`).Body.Bytes(), &other)
	otmp := s.store.TmpDir(other.ID)
	_ = os.WriteFile(filepath.Join(otmp, "notes.md"), []byte("x"), 0o600)
	if rec := call("POST", "/api/sessions/prune", `{"which":"all"}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if _, err := os.Stat(otmp); !os.IsNotExist(err) {
		t.Error("prune must remove the scratch folders as well")
	}
}
