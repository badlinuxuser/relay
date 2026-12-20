package config

import "testing"

func TestAnOlderConfigGetsTheJoinedOpenCodeCard(t *testing.T) {
	c := &Config{Providers: []Provider{
		{Name: "opencode-go", Kind: "openai", BaseURL: "https://opencode.ai/zen/go/v1", KeyFrom: "opencode"}}}
	c.addImplicitProviders(map[string]bool{"opencode-go": true})
	for _, p := range c.Providers {
		if p.Name == "opencode-go" && (p.Card != "opencode" || p.GroupName() != "opencode" || p.Variant() != "go") {
			t.Errorf("an old file without card: %+v", p)
		}
	}
	if (Provider{Name: "opencode"}).Variant() != "" || (Provider{Name: "x"}).GroupName() != "x" {
		t.Error("a provider without a card is its own group")
	}
}
