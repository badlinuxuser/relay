package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"relay/internal/config"
	"relay/internal/proto"
)

// A whole backend against fake Ollama and Gemini servers: the keys saved through the
// API decide which models /api/models returns.
func TestModelsEndpointFollowsKeys(t *testing.T) {
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"models":[{"name":"granite4.1:3b"}]}`))
	}))
	defer ollama.Close()
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer okkey" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.Write([]byte(`{"models":[{"name":"gpt-oss:120b"}]}`))
	}))
	defer cloud.Close()
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "gkey" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"API key not valid."}}`))
			return
		}
		w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-flash","supportedGenerationMethods":["generateContent"]}]}`))
	}))
	defer gem.Close()

	cfg := &config.Config{
		Listen: "127.0.0.1:0", DefaultMode: "small", DefaultModel: "gemini-flash",
		Providers: []config.Provider{
			{Name: "ollama", Kind: "openai", BaseURL: ollama.URL + "/v1"},
			{Name: "ollama-cloud", Kind: "openai", BaseURL: cloud.URL + "/v1", KeyFrom: "ollama", Discover: "ollama"},
			{Name: "gemini", Kind: "openai", BaseURL: gem.URL + "/v1beta/openai", Discover: "gemini", APIKeyEnv: []string{"RELAY_TEST_NOT_SET"}},
			{Name: "llamacpp", Kind: "openai", BaseURL: "http://127.0.0.1:1/v1"}, // not running
		},
		Models: []config.Model{{ID: "gemini-flash", Provider: "gemini", Name: "gemini-3.5-flash", Tools: true}},
		Modes:  map[string]config.Mode{"small": {}},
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
	models := func(refresh bool) proto.ModelsResp {
		path := "/api/models"
		if refresh {
			path += "?refresh=1"
		}
		rec := call("GET", path, "")
		if rec.Code != 200 {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
		}
		var r proto.ModelsResp
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	idsOf := func(r proto.ModelsResp) string {
		var out []string
		for _, m := range r.Models {
			out = append(out, m.ID)
		}
		return strings.Join(out, " ")
	}

	// no keys: only the local Ollama; the keyless providers are skipped, not errors
	r := models(true)
	if got := idsOf(r); got != "ollama/granite4.1:3b" {
		t.Fatalf("no keys: %q", got)
	}
	for _, p := range r.Providers {
		switch {
		case p.Name == "llamacpp":
			// a local server that is not started: reported as unreachable, marked local, offers nothing
			if !p.Local || !strings.HasPrefix(p.Error, "not reachable") || p.Count != 0 {
				t.Errorf("llamacpp: %+v", p)
			}
		case p.Error != "":
			t.Errorf("provider %s must not report an error without a key: %+v", p.Name, p)
		}
	}

	// a wrong Ollama key: the cloud error is reported, local models stay
	call("POST", "/api/keys", `{"provider":"ollama","key":"badkey"}`)
	r = models(false) // no refresh=1: adding a key must invalidate the cache by itself
	if got := idsOf(r); got != "ollama/granite4.1:3b" {
		t.Fatalf("bad key: %q", got)
	}
	var cloudErr string
	for _, p := range r.Providers {
		if p.Name == "ollama-cloud" {
			cloudErr = p.Error
		}
	}
	if !strings.Contains(cloudErr, "unauthorized") {
		t.Errorf("ollama-cloud error = %q", cloudErr)
	}

	// a refused Gemini key: no Gemini models, and the model written in config.toml
	// (gemini-flash) is not offered either: there is no access
	call("POST", "/api/keys", `{"provider":"gemini","key":"wrong"}`)
	if got := idsOf(models(false)); got != "ollama/granite4.1:3b" {
		t.Fatalf("refused gemini key: %q", got)
	}

	// the right keys unlock Ollama cloud and Gemini (the wrong ones are skipped)
	call("POST", "/api/keys", `{"provider":"ollama","key":"okkey"}`)
	call("POST", "/api/keys", `{"provider":"gemini","key":"gkey"}`)
	if got := idsOf(models(false)); got != "ollama/granite4.1:3b ollama-cloud/gpt-oss:120b gemini/gemini-2.5-flash" {
		t.Fatalf("with keys: %q", got)
	}

	// Ollama cloud has a card of its own and its keys are the ones saved for "ollama"
	rec := call("GET", "/api/keys", "")
	var kr proto.KeysResp
	_ = json.Unmarshal(rec.Body.Bytes(), &kr)
	for _, p := range kr.Providers {
		switch p.Name {
		case "ollama-cloud":
			if !p.NeedsKey || len(p.Stored) != 2 {
				t.Errorf("ollama-cloud card: %+v", p)
			}
		case "ollama":
			if p.NeedsKey || len(p.Stored) != 0 {
				t.Errorf("the local ollama card has no keys: %+v", p)
			}
		}
	}
	if rec := call("POST", "/api/keys", `{"provider":"ollama-cloud","key":"x"}`); rec.Code != 200 {
		t.Errorf("saving a key for ollama-cloud: %d", rec.Code)
	}

	// a model found by the list can be selected for a session
	rec = call("POST", "/api/sessions", `{"mode":"small"}`)
	var si proto.SessionInfo
	json.Unmarshal(rec.Body.Bytes(), &si)
	for _, id := range []string{"ollama/granite4.1:3b", "gemini/gemini-2.5-flash", "ollama-cloud/gpt-oss:120b", "auto"} {
		rec = call("POST", "/api/sessions/"+si.ID+"/settings", `{"model":"`+id+`"}`)
		if rec.Code != 200 {
			t.Errorf("selecting %s: %d %s", id, rec.Code, rec.Body)
		}
	}
	if rec = call("POST", "/api/sessions/"+si.ID+"/settings", `{"model":"nope/x"}`); rec.Code != 400 {
		t.Errorf("unknown provider must be rejected: %d", rec.Code)
	}

	// the OpenAI-compatible gateway lists the models too, and only models. gemini-flash from config.toml
	// is not among them: Gemini's own list does not have gemini-3.5-flash.
	rec = call("GET", "/v1/models", "")
	for _, id := range []string{"gemini/gemini-2.5-flash", "ollama/granite4.1:3b"} {
		if !strings.Contains(rec.Body.String(), `"`+id+`"`) {
			t.Errorf("/v1/models lacks %s: %s", id, rec.Body)
		}
	}
	for _, id := range []string{"relay-auto", "relay-small", "relay-hard", "auto", "gemini-flash"} {
		if strings.Contains(rec.Body.String(), `"`+id+`"`) {
			t.Errorf("/v1/models must not offer %s: %s", id, rec.Body)
		}
	}

	// status: a mode is a depth of thinking, and the model Relay uses by default is what can be used now
	rec = call("GET", "/api/status", "")
	var st proto.StatusResp
	json.Unmarshal(rec.Body.Bytes(), &st)
	if len(st.Modes) != 1 || st.Modes[0].Effort != "low" {
		t.Errorf("status modes: %+v", st.Modes)
	}
	if st.DefaultModel == "" || len(st.DefaultChain) == 0 {
		t.Errorf("status default model: %q %v", st.DefaultModel, st.DefaultChain)
	}
	// local servers that answer are listed; the one that is not running is not
	// (the fake cloud providers of this test also sit on localhost, so only check the two that matter)
	have := map[string]int{}
	for _, sv := range st.Servers {
		have[sv.Name] = sv.Models
	}
	if have["ollama"] != 1 || have["ollama-cloud"] != 0 {
		t.Errorf("status servers: %+v", st.Servers)
	}
	if _, ok := have["llamacpp"]; ok {
		t.Errorf("llamacpp is not running: %+v", st.Servers)
	}

	// the help page is served without a token and covers the main topics
	req := httptest.NewRequest("GET", "/ui/help", nil)
	req.Host = "127.0.0.1:8787"
	hrec := httptest.NewRecorder()
	h.ServeHTTP(hrec, req)
	if hrec.Code != 200 || !strings.Contains(hrec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("/ui/help: %d %s", hrec.Code, hrec.Header().Get("Content-Type"))
	}
	for _, want := range []string{"Quick start", "/models", "Grok", "DeepSeek", "Agent mode", "Troubleshooting"} {
		if !strings.Contains(hrec.Body.String(), want) {
			t.Errorf("help page lacks %q", want)
		}
	}
}

func TestOfficialProvidersFirstInAPIs(t *testing.T) {
	cfg := &config.Config{
		Listen: "127.0.0.1:0", DefaultMode: "small",
		Providers: []config.Provider{
			{Name: "ollama", Kind: "openai", BaseURL: "http://127.0.0.1:1/v1", Discover: "none"},
			{Name: "grok", Kind: "openai", BaseURL: "https://api.x.ai/v1", Discover: "none"},
			{Name: "openrouter", Kind: "openai", BaseURL: "https://openrouter.ai/api/v1", Discover: "none"},
			{Name: "anthropic", Kind: "anthropic", BaseURL: "https://api.anthropic.com", Discover: "none"},
		},
		Modes: map[string]config.Mode{"small": {}},
	}
	s := New(cfg, t.TempDir(), "tok")
	req := httptest.NewRequest("GET", "/api/keys", nil)
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	var kr proto.KeysResp
	json.Unmarshal(rec.Body.Bytes(), &kr)
	var names []string
	for _, p := range kr.Providers {
		names = append(names, p.Name)
	}
	if got := strings.Join(names, " "); got != "grok anthropic openrouter ollama" {
		t.Errorf("keys page order: %s", got)
	}
}
