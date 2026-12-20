// Package config загружает конфигурацию Relay (TOML) и находит рабочие каталоги.
package config

import (
	_ "embed"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

//go:embed example.toml
var ExampleTOML string

// ValidModes are the modes the interface knows (the colour theme depends on them). A mode is how deeply
// the model thinks, not which model answers: see EffortFor. Relay's own interface uses it; programs that
// reach models through the gateway choose a model and do not see modes.
var ValidModes = []string{"small", "medium", "hard", "maximum"}

// EffortFor is how hard the model is asked to think in a mode, four distinct levels: small answers
// quickly with little reasoning ("low"), medium is balanced ("medium"), hard reasons thoroughly
// ("high"), maximum asks for the most the model offers ("xhigh": a model that has no such level is
// asked for "high", and one that has no reasoning setting at all is not asked; see provider.OpenAI).
// The level goes to the providers that have such a setting (reasoning_effort: OpenAI, Gemini, OpenRouter,
// Ollama, DeepSeek, ...); for all the others the mode still changes the instruction given to the
// model (agent.depthPrompt), the budget of steps and, if config.toml sets it, the temperature.
func EffortFor(mode string) string {
	switch mode {
	case "small":
		return "low"
	case "medium":
		return "medium"
	case "hard":
		return "high"
	case "maximum", ModeUltra:
		return "xhigh"
	}
	return ""
}

// ModeUltra is Ultra-Coding. It is not in ValidModes on purpose: the interface cycles through
// ValidModes with ctrl+t, and Ultra-Coding is switched on only with /mode (and only with the agent).
const ModeUltra = "ultra"

// Ultra holds the limits of Ultra-Coding ([ultra] in config.toml). Zero values mean the default.
type Ultra struct {
	MaxTeam        int      `toml:"max_team,omitempty"`        // the most members besides the leader (default 8, at most 8, at least 2)
	MaxDelegations int      `toml:"max_delegations,omitempty"` // calls to members in one request (default 12)
	MaxParallel    int      `toml:"max_parallel,omitempty"`    // members working at the same moment (default 3)
	MaxTokens      int      `toml:"max_tokens,omitempty"`      // tokens of all members together in one request (default 400000)
	BudgetUSD      *float64 `toml:"budget_usd,omitempty"`      // spending limit for the team in one request; 0 = none (default 5)
	TimeoutMinutes int      `toml:"timeout_minutes,omitempty"` // the whole request (default 20)
	// MaxRetries: extra tries after a non-critical failure of a member (a bad connection, a
	// provider hiccup) before it counts as down (default 2). A rate limit, a missing key or
	// an auth problem is never retried, however high this is set.
	MaxRetries int `toml:"max_retries,omitempty"`
	// RetryBackoffSeconds: the wait before the first retry; it grows a little with each one
	// (default 2).
	RetryBackoffSeconds int `toml:"retry_backoff_seconds,omitempty"`
}

type Provider struct {
	Name      string            `toml:"name,omitempty"`
	Kind      string            `toml:"kind,omitempty"` // openai | anthropic
	BaseURL   string            `toml:"base_url,omitempty"`
	APIKeyEnv []string          `toml:"api_key_env,omitempty"`
	Headers   map[string]string `toml:"headers,omitempty"`
	// KeyFrom: take keys from another provider (for example ollama-cloud uses the
	// keys saved for "ollama"). Such a provider has no card on the keys page.
	KeyFrom string `toml:"key_from,omitempty"`
	// Card: show this provider together with another one: one card on the keys page (the keys, the
	// status and the number of models of both) and one group in the lists of models. The provider
	// stays a provider of its own (its own address and models); only the display is joined.
	// opencode-go has Card = "opencode".
	Card string `toml:"card,omitempty"`
	// Discover: how to list the provider's models: ollama | gemini | anthropic |
	// openai | none. Empty means "guess from the address".
	Discover string `toml:"discover,omitempty"`
}

// GroupName is the name of the card and of the group of models this provider is shown under.
func (p Provider) GroupName() string {
	if p.Card != "" {
		return p.Card
	}
	return p.Name
}

// Variant tells the models of a provider that shares a card from those of the card's own provider:
// "go" for opencode-go under opencode. Empty for the provider that owns the card.
func (p Provider) Variant() string {
	if p.Card == "" || p.Card == p.Name {
		return ""
	}
	return strings.TrimPrefix(strings.TrimPrefix(p.Name, p.Card), "-")
}

// KeyName is the name under which this provider's keys are stored.
func (p Provider) KeyName() string {
	if p.KeyFrom != "" {
		return p.KeyFrom
	}
	return p.Name
}

// DiscoverStyle returns how the provider's model list is fetched (see Discover).
func (p Provider) DiscoverStyle() string {
	if p.Discover != "" {
		return p.Discover
	}
	u, err := url.Parse(p.BaseURL)
	host, port := "", ""
	if err == nil {
		host, port = strings.ToLower(u.Hostname()), u.Port()
	}
	switch {
	case host == "generativelanguage.googleapis.com":
		return "gemini"
	case p.Kind == "anthropic":
		return "anthropic"
	case p.Name == "ollama" || strings.HasPrefix(p.Name, "ollama-") || port == "11434" || host == "ollama.com":
		return "ollama"
	}
	return "openai"
}

// officialHosts are the APIs of the companies that make the models themselves.
var officialHosts = map[string]bool{
	"api.anthropic.com":                 true,
	"api.openai.com":                    true,
	"generativelanguage.googleapis.com": true,
	"api.x.ai":                          true,
	"api.deepseek.com":                  true,
}

// IsOfficial: the provider is the model maker's own API (Anthropic, OpenAI, Gemini,
// Grok, DeepSeek), as opposed to local servers, Ollama and resellers like OpenRouter.
func (p Provider) IsOfficial() bool {
	u, err := url.Parse(p.BaseURL)
	return err == nil && officialHosts[strings.ToLower(u.Hostname())]
}

// IsLocal: the provider is a server on this computer (loopback address).
func (p Provider) IsLocal() bool {
	u, err := url.Parse(p.BaseURL)
	if err != nil {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1", "0.0.0.0":
		return true
	}
	return false
}

// NeedsKey: нужен ли провайдеру API-ключ. Локальным серверам (loopback) он не нужен.
func (p Provider) NeedsKey() bool {
	if p.Kind == "anthropic" || len(p.APIKeyEnv) > 0 || p.KeyFrom != "" {
		return true
	}
	return !p.IsLocal()
}

type Model struct {
	ID       string  `toml:"id,omitempty"`
	Provider string  `toml:"provider,omitempty"`
	Name     string  `toml:"model,omitempty"`
	Tier     string  `toml:"tier,omitempty"` // not used any more (a mode is a depth of thinking, not a class of models); still read
	PriceIn  float64 `toml:"price_in,omitempty"`
	PriceOut float64 `toml:"price_out,omitempty"`
	Context  int     `toml:"context,omitempty"`
	// MaxOutput is the most tokens one answer may have (0: the provider's default; Anthropic: 16384).
	// When the limit cuts an answer, the agent asks the model to go on.
	MaxOutput int  `toml:"max_output,omitempty"`
	Tools     bool `toml:"tools,omitempty"`
}

// Mode is a depth of thinking (small, medium, hard, maximum, ultra). MaxSteps is the budget of steps of
// the agent. Models is the old meaning of a mode (a chain of models); it is only read from config files
// of version 0.4.x, see migrateModels, and nothing else uses it.
type Mode struct {
	Models   []string `toml:"models,omitempty"` // old form (a mode listed models); read for old files, see UpgradeLegacy
	MaxSteps int      `toml:"max_steps,omitempty"`
	// Temperature (optional) is the sampling temperature of the requests of this mode, for example 0.2
	// for small and 0.7 for maximum. Unset: the model's own default. A model that refuses a temperature
	// (the reasoning models of OpenAI) is asked again without it and not asked with it again.
	Temperature *float64 `toml:"temperature,omitempty"`
}

type Process struct {
	Name      string   `toml:"name,omitempty"`
	Command   string   `toml:"command,omitempty"`
	Args      []string `toml:"args,omitempty"`
	Dir       string   `toml:"dir,omitempty"`
	Env       []string `toml:"env,omitempty"`
	ReadyURL  string   `toml:"ready_url,omitempty"`
	AutoStart bool     `toml:"autostart,omitempty"`
}

type MCPServer struct {
	Name    string   `toml:"name,omitempty"`
	Command string   `toml:"command,omitempty"`
	Args    []string `toml:"args,omitempty"`
	Env     []string `toml:"env,omitempty"`
}

type Preset struct {
	Name   string `toml:"name,omitempty"`
	Prompt string `toml:"prompt,omitempty"`
}

type Config struct {
	// ConfigVersion is 2 in a file written (or upgraded) by 0.5.3 or later; see UpgradeLegacy.
	ConfigVersion int `toml:"config_version,omitempty"`
	Listen      string          `toml:"listen,omitempty"`
	Workspace   string          `toml:"workspace,omitempty"`
	DefaultMode string          `toml:"default_mode,omitempty"`
	Providers   []Provider      `toml:"providers,omitempty"`
	Models      []Model         `toml:"models,omitempty"`
	Modes       map[string]Mode `toml:"modes,omitempty"`
	Processes   []Process       `toml:"processes,omitempty"`
	MCP         []MCPServer     `toml:"mcp,omitempty"`
	Presets     []Preset        `toml:"presets,omitempty"`
	Ultra       Ultra           `toml:"ultra,omitempty"`

	// DefaultMode is the depth of thinking of a new session. DefaultModel is the model Relay's own
	// interface uses when none is chosen; Fallback are the models tried in order when it fails (no key,
	// a limit, a server error). Both are model ids ("sonnet", "ollama/granite4.1:3b"). The gateway for
	// other programs uses neither: there the program names the model and no other one takes its place.
	DefaultModel string   `toml:"default_model,omitempty"`
	Fallback     []string `toml:"fallback,omitempty"`
}

// Home возвращает каталог данных Relay: $RELAY_HOME или <UserConfigDir>/relay.
func Home() (string, error) {
	h := os.Getenv("RELAY_HOME")
	if h == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		h = filepath.Join(base, "relay")
	}
	if err := os.MkdirAll(h, 0o700); err != nil {
		return "", err
	}
	return h, nil
}

// Ensure создаёт config.toml из примера, если его ещё нет, и возвращает путь. A file from 0.4.x (modes
// that list models) is brought up to date (UpgradeLegacy), and config.example.toml, the current
// documented example, is kept next to it.
func Ensure(home string) (string, error) {
	path := filepath.Join(home, "config.toml")
	writeExample(home)
	if _, err := os.Stat(path); err == nil {
		if backup, upgraded, err := UpgradeLegacy(path); err != nil {
			log.Printf("config: could not upgrade %s: %v", path, err)
		} else if upgraded {
			log.Printf("config: %s was written by an old version (modes with lists of models); it is rewritten in the current form, the old file is %s", path, backup)
		}
		return path, nil
	}
	if err := os.WriteFile(path, []byte(ExampleTOML), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func Load(path string) (*Config, error) {
	var c Config
	if _, err := toml.DecodeFile(path, &c); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return &c, nil
}

func (c *Config) validate() error {
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8787"
	}
	if c.DefaultMode == "" {
		c.DefaultMode = "small"
	}
	if c.Modes == nil {
		c.Modes = map[string]Mode{}
	}
	c.Ultra.fill()
	// Ultra-Coding needs no entry in config.toml: it takes the budget of maximum (or hard, medium, small)
	// and gives the leader more steps. A [modes.ultra] section overrides this.
	if _, ok := c.Modes[ModeUltra]; !ok {
		for _, from := range []string{"maximum", "hard", "medium", "small"} {
			if md, ok := c.Modes[from]; ok {
				c.Modes[ModeUltra] = Mode{MaxSteps: max(md.MaxSteps, 40)}
				break
			}
		}
	}
	provs := map[string]bool{}
	for _, p := range c.Providers {
		if p.Name == "" || provs[p.Name] {
			return fmt.Errorf("provider name is empty or duplicated: %q", p.Name)
		}
		if p.Kind != "openai" && p.Kind != "anthropic" {
			return fmt.Errorf("provider %q: kind must be openai or anthropic", p.Name)
		}
		if p.BaseURL == "" {
			return fmt.Errorf("provider %q: base_url is required", p.Name)
		}
		if strings.Contains(p.Name, "/") {
			return fmt.Errorf("provider name %q must not contain \"/\" (model ids are provider/model)", p.Name)
		}
		switch p.Discover {
		case "", "ollama", "gemini", "anthropic", "openai", "none":
		default:
			return fmt.Errorf("provider %q: discover must be ollama, gemini, anthropic, openai or none", p.Name)
		}
		provs[p.Name] = true
	}
	for _, p := range c.Providers {
		if p.KeyFrom != "" && (!provs[p.KeyFrom] || p.KeyFrom == p.Name) {
			return fmt.Errorf("provider %q: key_from %q is not another configured provider", p.Name, p.KeyFrom)
		}
	}
	c.addImplicitProviders(provs)
	c.addImplicitProcesses()
	models := map[string]bool{}
	for _, m := range c.Models {
		if m.ID == "" || models[m.ID] {
			return fmt.Errorf("model id is empty or duplicated: %q", m.ID)
		}
		if !provs[m.Provider] {
			return fmt.Errorf("model %q: unknown provider %q", m.ID, m.Provider)
		}
		models[m.ID] = true
	}
	for name, md := range c.Modes {
		if !validMode(name) {
			return fmt.Errorf("unknown mode %q (allowed: small, medium, hard, maximum, ultra)", name)
		}
		for _, id := range md.Models {
			if !models[id] {
				return fmt.Errorf("mode %q: unknown model %q", name, id)
			}
		}
		if md.MaxSteps <= 0 {
			md.MaxSteps = 12
			c.Modes[name] = md
		}
	}
	if _, ok := c.Modes[c.DefaultMode]; !ok {
		return fmt.Errorf("default_mode %q is not configured", c.DefaultMode)
	}
	c.migrateModels()
	if c.DefaultModel != "" {
		if _, ok := c.ModelByID(c.DefaultModel); !ok {
			return fmt.Errorf("default_model: unknown model %q", c.DefaultModel)
		}
	}
	for _, id := range c.Fallback {
		if _, ok := c.ModelByID(id); !ok {
			return fmt.Errorf("fallback: unknown model %q", id)
		}
	}
	return nil
}

// migrateModels keeps the config files of 0.4.x working. There a mode was a chain of models; now a mode
// is the depth of thinking, and the models are default_model and fallback. When they are not set, they are
// taken from the chain of the default mode (or of the first mode that has one).
func (c *Config) migrateModels() {
	if c.DefaultModel != "" {
		return
	}
	for _, name := range append([]string{c.DefaultMode}, ValidModes...) {
		md, ok := c.Modes[name]
		if !ok || len(md.Models) == 0 {
			continue
		}
		c.DefaultModel = md.Models[0]
		if c.Fallback == nil {
			c.Fallback = append([]string(nil), md.Models[1:]...)
		}
		return
	}
}

// addImplicitProviders keeps old config files working: config.toml is created once
// and never rewritten, so a file from an earlier version lacks the providers added
// later. They are added here: Ollama cloud (next to a local Ollama, with the same
// keys), Grok, DeepSeek and LM Studio.
func (c *Config) addImplicitProviders(provs map[string]bool) {
	add := func(p Provider) {
		if !provs[p.Name] {
			c.Providers = append(c.Providers, p)
			provs[p.Name] = true
		}
	}
	if provs["ollama"] {
		add(Provider{Name: "ollama-cloud", Kind: "openai", BaseURL: "https://ollama.com/v1", KeyFrom: "ollama", Discover: "ollama"})
	}
	add(Provider{Name: "grok", Kind: "openai", BaseURL: "https://api.x.ai/v1"})
	add(Provider{Name: "deepseek", Kind: "openai", BaseURL: "https://api.deepseek.com"})
	add(Provider{Name: "lmstudio", Kind: "openai", BaseURL: "http://127.0.0.1:1234/v1"})
	// OpenCode Zen (pay per use, with some free models) and OpenCode Go (a subscription): one key,
	// opencode.ai/auth, for both. Models are listed from <base>/models. Zen serves the open models and
	// the free ones through chat/completions; its Claude, GPT and Gemini models use other endpoints that
	// Relay does not speak, so for those use the maker's own provider.
	add(Provider{Name: "opencode", Kind: "openai", BaseURL: "https://opencode.ai/zen/v1", APIKeyEnv: []string{"OPENCODE_API_KEY"}, Discover: "openai"})
	add(Provider{Name: "opencode-go", Kind: "openai", BaseURL: "https://opencode.ai/zen/go/v1", KeyFrom: "opencode", Discover: "openai", Card: "opencode"})
	// a config.toml made by an older Relay has opencode-go without Card: it is shown under opencode as well
	for i := range c.Providers {
		if p := &c.Providers[i]; p.Name == "opencode-go" && p.Card == "" && p.KeyFrom == "opencode" {
			p.Card = "opencode"
		}
	}
}

// addImplicitProcesses makes sure /ollama and /llamacpp work with an old config.toml:
// the two local servers are added unless the file already defines them.
func (c *Config) addImplicitProcesses() {
	have := map[string]bool{}
	for _, p := range c.Processes {
		have[p.Name] = true
	}
	if !have["ollama"] {
		c.Processes = append(c.Processes, Process{
			Name: "ollama", Command: "ollama", Args: []string{"serve"},
			ReadyURL: "http://127.0.0.1:11434/api/tags",
		})
	}
	if !have["llamacpp"] {
		c.Processes = append(c.Processes, Process{
			Name: "llamacpp", Command: "llama", Args: []string{"serve", "--port", "8080"},
			ReadyURL: "http://127.0.0.1:8080/health",
		})
	}
}

// OrderedProviders lists the providers the way the user sees them: the model
// makers' own APIs first, then the rest (Ollama, llama.cpp, OpenRouter, ...);
// the configured order is kept inside each group.
func (c *Config) OrderedProviders() []Provider {
	out := make([]Provider, 0, len(c.Providers))
	for _, p := range c.Providers {
		if p.IsOfficial() {
			out = append(out, p)
		}
	}
	for _, p := range c.Providers {
		if !p.IsOfficial() {
			out = append(out, p)
		}
	}
	return out
}

// fill sets the defaults of the [ultra] limits.
func (u *Ultra) fill() {
	if u.MaxTeam <= 0 {
		u.MaxTeam = 8
	}
	u.MaxTeam = min(max(u.MaxTeam, 2), 8)
	if u.MaxDelegations <= 0 {
		u.MaxDelegations = 12
	}
	if u.MaxParallel <= 0 {
		u.MaxParallel = 3
	}
	if u.MaxTokens <= 0 {
		u.MaxTokens = 400000
	}
	if u.BudgetUSD == nil {
		d := 5.0
		u.BudgetUSD = &d
	}
	if u.TimeoutMinutes <= 0 {
		u.TimeoutMinutes = 20
	}
	if u.MaxRetries <= 0 {
		u.MaxRetries = 2
	}
	if u.RetryBackoffSeconds <= 0 {
		u.RetryBackoffSeconds = 2
	}
}

func validMode(name string) bool {
	if name == ModeUltra {
		return true
	}
	for _, m := range ValidModes {
		if m == name {
			return true
		}
	}
	return false
}

// ModelByID finds a model by id. Besides the models from config.toml, any
// "<provider>/<model>" is accepted for a configured provider (that is how models
// found by the provider's own model list are addressed, for example
// "ollama/granite4.1:3b" or "gemini/gemini-2.5-flash"). Such models have no price.
func (c *Config) ModelByID(id string) (Model, bool) {
	for _, m := range c.Models {
		if m.ID == id {
			return m, true
		}
	}
	if i := strings.Index(id, "/"); i > 0 && i < len(id)-1 {
		if _, ok := c.ProviderByName(id[:i]); ok {
			return Model{ID: id, Provider: id[:i], Name: id[i+1:], Tools: true}, true
		}
	}
	return Model{}, false
}

func (c *Config) ProviderByName(name string) (Provider, bool) {
	for _, p := range c.Providers {
		if p.Name == name {
			return p, true
		}
	}
	return Provider{}, false
}

func (c *Config) PresetPrompt(name string) string {
	for _, p := range c.Presets {
		if p.Name == name {
			return p.Prompt
		}
	}
	return ""
}
