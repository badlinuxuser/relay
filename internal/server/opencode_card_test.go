package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"relay/internal/config"
	"relay/internal/proto"
)

func opencodeProviders() []config.Provider {
	return []config.Provider{
		{Name: "opencode", Kind: "openai", BaseURL: "https://opencode.ai/zen/v1", APIKeyEnv: []string{"OPENCODE_API_KEY"}, Discover: "openai"},
		{Name: "opencode-go", Kind: "openai", BaseURL: "https://opencode.ai/zen/go/v1", KeyFrom: "opencode", Discover: "openai", Card: "opencode"},
	}
}

func TestOpenCodeZenAndGoShareOneCardWithTheKey(t *testing.T) {
	cfg := &config.Config{Listen: "127.0.0.1:0", DefaultMode: "small", Providers: opencodeProviders(),
		Modes: map[string]config.Mode{"small": {}}}
	s := New(cfg, t.TempDir(), "tok")
	h := s.Handler()
	call := func(method, path, body string) []byte {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:8787"
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.Bytes()
	}
	var cards []proto.ProviderKeys
	var resp proto.KeysResp
	if err := json.Unmarshal(call("GET", "/api/keys", ""), &resp); err != nil {
		t.Fatal(err)
	}
	cards = resp.Providers
	if len(cards) != 1 || cards[0].Name != "opencode" {
		t.Fatalf("one card, named opencode: %+v", cards)
	}
	if !cards[0].NeedsKey {
		t.Error("the card must ask for the key (before, the key field was on the opencode-go card)")
	}
	if got := cards[0].Members; len(got) != 2 || got[0] != "opencode" || got[1] != "opencode-go" {
		t.Errorf("members: %v", got)
	}
	// the key saved on the card is used by both providers
	call("POST", "/api/keys", `{"provider":"opencode","key":"sk-test-123456"}`)
	_ = json.Unmarshal(call("GET", "/api/keys", ""), &resp)
	if len(resp.Providers[0].Stored) != 1 {
		t.Fatalf("the key is shown on the card: %+v", resp.Providers[0])
	}
	for _, name := range []string{"opencode", "opencode-go"} {
		if total, _, _ := s.router.KeyStats(name); total != 1 {
			t.Errorf("%s must have the key: %d", name, total)
		}
	}
}

func TestOpenCodeGoModelsAreListedUnderOpenCode(t *testing.T) {
	zen, goP := opencodeProviders()[0], opencodeProviders()[1]
	if groupOf(zen) != "" || zen.Variant() != "" {
		t.Errorf("Zen is the owner of the group: %q %q", groupOf(zen), zen.Variant())
	}
	if groupOf(goP) != "opencode" || goP.Variant() != "go" {
		t.Errorf("Go is listed under opencode, marked go: %q %q", groupOf(goP), goP.Variant())
	}
	if other := (config.Provider{Name: "gemini"}); groupOf(other) != "" {
		t.Error("other providers are unchanged")
	}
}
