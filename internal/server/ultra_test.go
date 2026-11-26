package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"relay/internal/config"
	"relay/internal/proto"
)

func newUltraTestServer(t *testing.T) (*Server, func(method, path, body string) *httptest.ResponseRecorder) {
	t.Helper()
	cfg := &config.Config{
		Listen: "127.0.0.1:0", DefaultMode: "small",
		Providers: []config.Provider{{Name: "ollama", Kind: "openai", BaseURL: "http://127.0.0.1:1/v1", Discover: "none"}},
		Models: []config.Model{
			{ID: "m1", Provider: "ollama", Name: "m1"}, {ID: "m2", Provider: "ollama", Name: "m2"}, {ID: "m3", Provider: "ollama", Name: "m3"}, {ID: "m4", Provider: "ollama", Name: "m4"},
		},
		Modes: map[string]config.Mode{"small": {}, "medium": {}, "ultra": {Models: []string{"m1"}}},
	}
	cfg.Ultra = config.Ultra{}
	s := New(cfg, t.TempDir(), "tok")
	s.cfg.Ultra.MaxTeam = 8
	h := s.Handler()
	return s, func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:8787"
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
}

func sessionOf(t *testing.T, rec *httptest.ResponseRecorder) proto.SessionInfo {
	t.Helper()
	var si proto.SessionInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &si); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return si
}

func TestUltraCodingNeedsTheAgentAConfirmationAndATeam(t *testing.T) {
	_, call := newUltraTestServer(t)
	si := sessionOf(t, call("POST", "/api/sessions", `{"mode":"small"}`))
	url := "/api/sessions/" + si.ID + "/settings"

	if rec := call("POST", url, `{"mode":"ultra","confirm_ultra":true,"team":["m2","m3"]}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), "only with the agent") {
		t.Fatalf("without the agent: %d %s", rec.Code, rec.Body)
	}
	if got := sessionOf(t, call("GET", "/api/sessions/"+si.ID, "")); got.Mode != "small" {
		t.Errorf("a refused change must change nothing: mode %s", got.Mode)
	}
	call("POST", url, `{"agent":true}`)
	rec := call("POST", url, `{"mode":"ultra","team":["m2","m3"]}`)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "confirm") || !strings.Contains(rec.Body.String(), "money") {
		t.Fatalf("without the confirmation: %d %s", rec.Code, rec.Body)
	}
	if rec := call("POST", url, `{"mode":"ultra","confirm_ultra":false,"team":["m2","m3"]}`); rec.Code != 409 {
		t.Errorf("confirm_ultra=false must not enable: %d", rec.Code)
	}
	if rec := call("POST", url, `{"mode":"ultra","confirm_ultra":true}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), "team") {
		t.Errorf("without a team: %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{`["nosuch","m2"]`, `["m1","m2"]`, `["m2","m2"]`, `["m2"]`, `[]`, `["m2","m3","m4","m2","m3","m4","m2","m3","m4"]`} {
		if rec := call("POST", url, `{"mode":"ultra","confirm_ultra":true,"team":`+bad+`}`); rec.Code == 200 {
			t.Errorf("team %s must be refused", bad)
		}
	}
	if got := sessionOf(t, call("GET", "/api/sessions/"+si.ID, "")); got.Mode != "small" {
		t.Errorf("refused teams change nothing: %s", got.Mode)
	}

	rec = call("POST", url, `{"mode":"ultra","confirm_ultra":true,"team":["m2","m3"]}`)
	if rec.Code != 200 || sessionOf(t, rec).Mode != "ultra" {
		t.Fatalf("confirmed: %d %s", rec.Code, rec.Body)
	}
	// the team can be changed while the mode is on
	if rec := call("POST", url, `{"team":["m3","m4"]}`); rec.Code != 200 {
		t.Errorf("a new team: %d %s", rec.Code, rec.Body)
	}
	// turning the agent off leaves the mode, and goes back to the previous one
	rec = call("POST", url, `{"agent":false}`)
	got := sessionOf(t, rec)
	if rec.Code != 200 || got.Mode != "small" || got.Agent {
		t.Fatalf("agent off: %d mode=%s agent=%v", rec.Code, got.Mode, got.Agent)
	}
	// another mode leaves it too; the agent and the team can be sent in one request
	rec = call("POST", url, `{"agent":true,"mode":"ultra","confirm_ultra":true,"team":["m2","m4"]}`)
	if rec.Code != 200 || sessionOf(t, rec).Mode != "ultra" {
		t.Fatalf("agent and mode in one request: %d %s", rec.Code, rec.Body)
	}
	if got := sessionOf(t, call("POST", url, `{"mode":"medium"}`)); got.Mode != "medium" {
		t.Errorf("leaving with /mode: %s", got.Mode)
	}
}

func TestUltraInfoListsTheModelsWithoutTheLeader(t *testing.T) {
	_, call := newUltraTestServer(t)
	si := sessionOf(t, call("POST", "/api/sessions", `{"mode":"small"}`))
	rec := call("GET", "/api/sessions/"+si.ID+"/ultra", "")
	var info proto.UltraInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil || rec.Code != 200 {
		t.Fatalf("%d %v %s", rec.Code, err, rec.Body)
	}
	if info.Min != 2 || info.Max != 8 {
		t.Errorf("a team has 2 to 8 members besides the leader: %d..%d", info.Min, info.Max)
	}
	for _, m := range info.Models {
		if m.ID == info.Leader {
			t.Errorf("the leader %s must not be offered as a member", m.ID)
		}
		if m.Cost == "" || m.Name == "" {
			t.Errorf("incomplete model: %+v", m)
		}
	}
	if rec := call("GET", "/api/sessions/nosuchsession/ultra", ""); rec.Code == 200 {
		t.Error("an unknown session is an error")
	}
}

func TestUltraModeIsNotOfferedToTheCycleKey(t *testing.T) {
	_, call := newUltraTestServer(t)
	rec := call("GET", "/api/status", "")
	var st proto.StatusResp
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	for _, m := range st.Modes {
		if m.Name == "ultra" {
			t.Error("ctrl+t cycles through the modes of the status: ultra must not be among them")
		}
	}
}

func TestOnlySkillsAndPromptsAreSeeded(t *testing.T) {
	s, _ := newUltraTestServer(t)
	for _, rel := range []string{"prompts/ultra-leader.md", "prompts/ultra-member.md", "skills/ultra-coding/SKILL.md"} {
		if strings.TrimSpace(s.promptFileTest(rel)) == "" {
			t.Errorf("%s was not written to the Relay folder", rel)
		}
	}
	for _, rel := range []string{"tools/git_status.json", "tools/README.md", "prompts/suggestions.md"} {
		if s.promptFileTest(rel) != "" {
			t.Errorf("%s must not be written: Relay has no tools as files", rel)
		}
	}
}
