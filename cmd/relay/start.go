package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"relay/internal/client"
	"relay/internal/config"
	"relay/internal/launcherui"
)

// startHelp is the one text of `relay start --help` and `relay help start`.
const startHelp = `relay start: run a program with Relay as its source of models

Usage:
  relay start <command> [arguments...]       any program: Aider, Claude Code, your own script, ...
  relay start opencode [-- arguments...]
  relay start openclaw [--configure] [-- arguments...]
  relay start claude [--model <id> | --default-model <id> --opus-model <id> --sonnet-model <id> --haiku-model <id>] [-- arguments...]
  relay start aider [-- arguments...]
  relay start codex [--model <id>] [-- arguments...]
  relay start --list

Relay is a bridge between the program and your models. It starts the backend if it is not running,
then starts the program against the local gateway: OpenAI Chat Completions and Responses at
http://127.0.0.1:<port>/v1, and Anthropic Messages at http://127.0.0.1:<port>/v1/messages.
OpenCode and other programs with a model picker choose from the gateway catalogue. Claude Code uses
Relay's searchable four-role picker before launch; Codex gets the same picker (one model), and receives
the selected model in its provider configuration. Codex's own /model list is OpenAI's, not Relay's: choose
the model here, and restart with "relay start codex" to change it. A request goes to the model it names and to no other: Relay does not silently switch
models, does not fall back to another one, and does not add tools. Tools, agents, skills, plugins and
permissions are the program's own. The modes (small, medium, hard, maximum: how deeply the model
thinks), the fallback list, Relay's tools and skills and UltraCode belong to Relay's own interface:
run "relay". A program that has a reasoning setting sets the depth itself, and Relay passes it on.

For a program Relay does not know by name, the command runs as it is, with the address and the key of
the gateway in the environment: OPENAI_BASE_URL and OPENAI_API_BASE (http://127.0.0.1:<port>/v1),
OPENAI_API_KEY, ANTHROPIC_BASE_URL (http://127.0.0.1:<port>) and ANTHROPIC_API_KEY, and RELAY_GATEWAY_URL
and RELAY_GATEWAY_TOKEN. Most CLI tools and SDKs read these. For other kinds of clients (editors,
web and desktop apps) use "relay gateway": it prints the address, the key and the setup for each.

Programs with a preset:
  opencode   OpenCode. Relay passes a custom provider with a startup model snapshot and live
             discovery from Relay's /v1/models endpoint in OPENCODE_CONFIG_CONTENT. This lets
             OpenCode refresh its catalogue after provider outages. Your config files are not changed.
             Choose the model in OpenCode (/models), or set a default with --model <id>.
  openclaw   OpenClaw (default screen: "openclaw tui"). The provider "relay" has to be in
             OpenClaw's config file (OPENCLAW_CONFIG_PATH, else ~/.openclaw/openclaw.json).
             Run once with --configure: Relay adds the provider, keeps every other setting and
             saves a copy of the old file next to it. The file must be plain JSON; if it has
             comments (JSON5), Relay does not touch it and prints what to add by hand.
  aider      Aider: "--model openai/<model>" is added unless you pass --model.
  codex      OpenAI Codex CLI through Relay's local Responses API gateway.
             Relay supplies an ephemeral provider config via CLI overrides; your Codex config is not edited.
  claude     Claude Code: it talks to the Anthropic Messages API of the gateway. Claude Code's own
             picker has four role slots (Default, Opus, Sonnet, Haiku), not a dynamic model catalog.
             Without explicit role flags, Relay opens a searchable model picker for each slot.
             --model <id> maps one model to all slots; use --default-model, --opus-model,
             --sonnet-model and --haiku-model to set slots individually.

Requirements:
  - the program is installed and its command (opencode, openclaw, aider, claude, codex) is in PATH;
  - Relay has at least one model it can use: a key (relay keys) or a local server (relay status);
  - OpenClaw: after --configure its config holds the Relay access token, so keep that file private.

Models: the ids that "relay models" and GET /v1/models list, for example ollama/granite4.1:3b or
gemini/gemini-2.5-flash, or the short name of a [[models]] entry of config.toml. The first one is
the default model of Relay (default_model in config.toml). Without a model, programs that need one
use it. relay-auto, relay-small and other relay-* names of earlier versions do not exist any more.

Examples:
  relay start opencode
  relay start opencode -- --model relay/ollama/granite4.1:3b
  relay start openclaw --configure
  relay start aider
  relay start claude
  relay start codex
  relay start codex --model openrouter/openai/gpt-5
  relay start claude --model openrouter/anthropic/claude-sonnet-4.5
  relay start claude --default-model <id> --opus-model <id> --sonnet-model <id> --haiku-model <id>
  relay start --list
  relay start python my_script.py

Gateway and access:
  The gateway listens on the address from config.toml (listen, loopback by default) and every
  request needs the token from daemon.json as a Bearer token. relay start passes it to the
  program by itself. Other programs: base_url = http://127.0.0.1:<port>/v1, api key = that token.
  The gateway does not run tools: the program gets the tool calls of the model and runs them.

Common problems:
  "is not installed or not in PATH"   install the program or add it to PATH.
  "backend is not running"            run "relay" or "relay daemon" once; check "relay status".
  "has no model to offer"             add a key (relay keys) or start a local server (relay status).
  401 unauthorized                    the program has an old token: start it with relay start.
  404 model_not_found                 the model id is wrong: use one that GET /v1/models lists.
  no key / 503 from the gateway       add a key: relay keys.
  429                                 a provider limit: try later or choose another model.
  OpenClaw "configuration is not plain JSON"   add the provider by hand (the snippet is printed).
`

const gatewayProvider = "relay"

// strictLaunchers have options of their own (--configure, --help); the arguments of every other
// program are passed on untouched.
var strictLaunchers = map[string]bool{"opencode": true, "openclaw": true, "claude": true, "codex": true}

type startOptions struct {
	launcher     string
	configure    bool
	help         bool
	list         bool
	model        string
	defaultModel string
	opusModel    string
	sonnetModel  string
	haikuModel   string
	args         []string // everything after "--"
}

// parseStart splits Relay options from the launcher's arguments. Launcher arguments go after "--".
func parseStart(args []string) (startOptions, error) {
	var o startOptions
	if len(args) == 0 {
		o.help = true
		return o, nil
	}
	if args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		o.help = true
		return o, nil
	}
	if args[0] == "--list" || args[0] == "-l" {
		o.list = true
		return o, nil
	}
	o.launcher = args[0]
	rest := args[1:]
	if !strictLaunchers[o.launcher] { // any other program gets its arguments as they are
		if len(rest) > 0 && rest[0] == "--" {
			rest = rest[1:]
		}
		o.args = rest
		return o, nil
	}
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "--":
			o.args = rest[i+1:]
			return o, nil
		case a == "--configure":
			o.configure = true
		case a == "--model":
			if i+1 >= len(rest) || rest[i+1] == "--" || strings.HasPrefix(rest[i+1], "-") {
				return o, fmt.Errorf("--model requires a model id")
			}
			i++
			o.model = rest[i]
		case strings.HasPrefix(a, "--model="):
			o.model = strings.TrimPrefix(a, "--model=")
			if o.model == "" {
				return o, fmt.Errorf("--model requires a model id")
			}
		case a == "--default-model" || a == "--opus-model" || a == "--sonnet-model" || a == "--haiku-model":
			if i+1 >= len(rest) || rest[i+1] == "--" || strings.HasPrefix(rest[i+1], "-") {
				return o, fmt.Errorf("%s requires a model id", a)
			}
			i++
			switch a {
			case "--default-model":
				o.defaultModel = rest[i]
			case "--opus-model":
				o.opusModel = rest[i]
			case "--sonnet-model":
				o.sonnetModel = rest[i]
			case "--haiku-model":
				o.haikuModel = rest[i]
			}
		case a == "--help" || a == "-h":
			o.help = true
		default:
			return o, fmt.Errorf("unknown option %q (launcher arguments go after --)", a)
		}
	}
	return o, nil
}

func cmdStart(args []string) int {
	o, err := parseStart(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay start:", err)
		return 2
	}
	if o.help {
		fmt.Print(startHelp)
		return 0
	}
	if o.list {
		return cmdStartList()
	}
	if o.configure && o.launcher != "openclaw" {
		fmt.Fprintln(os.Stderr, "relay start: --configure is for openclaw; opencode needs no changes to its files")
		return 2
	}
	if o.launcher != "claude" && (o.defaultModel != "" || o.opusModel != "" || o.sonnetModel != "" || o.haikuModel != "") {
		fmt.Fprintln(os.Stderr, "relay start: Claude role flags can only be used with `relay start claude`")
		return 2
	}
	// the launcher is checked first: no point in starting the backend for a program that is not there
	path, err := exec.LookPath(o.launcher)
	if err != nil {
		fmt.Fprintf(os.Stderr, "relay start: %s is not installed or not in PATH. Install it, then run: relay start %s\n", o.launcher, o.launcher)
		return 1
	}
	cl, err := client.Connect(true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay start:", err)
		return 1
	}
	gw := cl.Base + "/v1"
	models, err := gatewayModels(cl.Base, cl.Token)
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay start:", err)
		return 1
	}

	selectedModel := models[0].ID
	if o.model != "" {
		if !containsGatewayModel(models, o.model) {
			fmt.Fprintf(os.Stderr, "relay start: model %q is not available; run `relay models` or `relay start --list`\n", o.model)
			return 2
		}
		selectedModel = o.model
	}
	if o.model != "" && o.launcher == "openclaw" {
		fmt.Fprintln(os.Stderr, "relay start: --model for OpenClaw is configured in its own model settings; choose it in OpenClaw or change agents.defaults.model.primary")
		return 2
	}
	claudeSlots := map[string]string{}
	if o.launcher == "claude" {
		if o.model != "" && (o.defaultModel != "" || o.opusModel != "" || o.sonnetModel != "" || o.haikuModel != "") {
			fmt.Fprintln(os.Stderr, "relay start: use either --model or the individual Claude role flags, not both")
			return 2
		}
		provided := map[string]string{
			"default": o.defaultModel, "opus": o.opusModel,
			"sonnet": o.sonnetModel, "haiku": o.haikuModel,
		}
		if o.model != "" {
			for role := range provided {
				claudeSlots[role] = selectedModel
			}
		} else {
			for role, id := range provided {
				if id != "" {
					if !containsGatewayModel(models, id) {
						fmt.Fprintf(os.Stderr, "relay start: %s model %q is not available; run `relay models`\n", role, id)
						return 2
					}
					claudeSlots[role] = id
				}
			}
			roles := []struct{ key, title string }{
				{"default", "Claude Code · Default model"},
				{"opus", "Claude Code · Opus model"},
				{"sonnet", "Claude Code · Sonnet model"},
				{"haiku", "Claude Code · Haiku model"},
			}
			ids := make([]string, len(models))
			for i, md := range models {
				ids[i] = md.ID
			}
			for i, role := range roles {
				if claudeSlots[role.key] != "" {
					continue
				}
				if len(models) == 1 {
					claudeSlots[role.key] = models[0].ID
					continue
				}
				// the choice of the previous role is the starting point of the next one
				current := models[0].ID
				if i > 0 && claudeSlots[roles[i-1].key] != "" {
					current = claudeSlots[roles[i-1].key]
				}
				picked, pickErr := launcherui.Pick(launcherui.Options{
					Title: role.title, Step: fmt.Sprintf("%d/%d", i+1, len(roles)), Models: ids, Current: current, Theme: launcherTheme(),
				})
				if pickErr != nil {
					fmt.Fprintln(os.Stderr, "relay start:", pickErr)
					return 1
				}
				claudeSlots[role.key] = picked
			}
		}
		selectedModel = claudeSlots["default"]
	}
	if o.launcher == "codex" && o.model == "" && len(models) > 1 {
		ids := make([]string, len(models))
		for i, md := range models {
			ids[i] = md.ID
		}
		picked, pickErr := launcherui.Pick(launcherui.Options{Title: "Codex · Model", Models: ids, Current: models[0].ID, Theme: launcherTheme()})
		if pickErr != nil {
			fmt.Fprintln(os.Stderr, "relay start:", pickErr)
			return 1
		}
		selectedModel = picked
	}
	var childArgs, env []string
	switch o.launcher {
	case "opencode":
		cfg, err := opencodeConfigSelected(gw, models, o.model)
		if err != nil {
			fmt.Fprintln(os.Stderr, "relay start:", err)
			return 1
		}
		childArgs = o.args
		if o.model != "" {
			childArgs = append([]string{"--model", "relay/" + o.model}, childArgs...)
		}
		// Replace inherited values instead of appending duplicate environment keys. A stale
		// OPENCODE_CONFIG_CONTENT or Relay token from another shell/session must not win.
		env = withEnv(os.Environ(),
			"OPENCODE_CONFIG_CONTENT="+cfg,
			"RELAY_GATEWAY_URL="+gw,
			"RELAY_GATEWAY_TOKEN="+cl.Token,
		)
	case "codex":
		childArgs = []string{
			"-c", "model_provider=relay",
			"-c", `model_providers.relay.name="Relay"`,
			"-c", `model_providers.relay.base_url="` + gw + `"`,
			"-c", `model_providers.relay.wire_api="responses"`,
			"-c", `model_providers.relay.env_key="OPENAI_API_KEY"`,
		}
		childArgs = append(childArgs, "--model", selectedModel)
		childArgs = append(childArgs, o.args...)
		env = gatewayEnv(os.Environ(), cl.Base, cl.Token, "codex", selectedModel)
	case "openclaw":
		if code := prepareOpenClaw(o.configure, gw, cl.Token, models); code != 0 {
			return code
		}
		childArgs = o.args
		if len(childArgs) == 0 {
			childArgs = []string{"tui"}
		}
		env = append(os.Environ(), "RELAY_GATEWAY_URL="+gw, "RELAY_GATEWAY_TOKEN="+cl.Token)
	default:
		childArgs = presetArgs(o.launcher, o.args, selectedModel)
		env = gatewayEnv(os.Environ(), cl.Base, cl.Token, o.launcher, selectedModel)
		if o.launcher == "claude" {
			env = withEnv(env,
				"ANTHROPIC_MODEL="+claudeSlots["default"],
				"ANTHROPIC_DEFAULT_OPUS_MODEL="+claudeSlots["opus"],
				"ANTHROPIC_DEFAULT_SONNET_MODEL="+claudeSlots["sonnet"],
				"ANTHROPIC_DEFAULT_HAIKU_MODEL="+claudeSlots["haiku"],
				"ANTHROPIC_SMALL_FAST_MODEL="+claudeSlots["haiku"],
				"CLAUDE_CODE_MAX_CONTEXT_TOKENS="+strconv.Itoa(claudeContext(models, claudeSlots)))
			// Settings files of Claude Code beat the environment: give it ours on the command line too.
			if cwd, werr := os.Getwd(); werr == nil {
				for _, c := range claudeSettingsConflicts(cwd, cl.Base) {
					fmt.Fprintf(os.Stderr, "relay start: %s; Relay overrides it for this session.\n", c)
				}
			}
			if home, herr := config.Home(); herr == nil {
				if sp, serr := writeClaudeSettings(home, claudeEnvBlock(cl.Base, cl.Token, claudeSlots, claudeContext(models, claudeSlots))); serr == nil {
					childArgs = claudeArgs(sp, claudeSlots["default"], childArgs)
				} else {
					fmt.Fprintln(os.Stderr, "relay start: could not write the settings file for Claude Code:", serr)
				}
			}
		}
	}

	if cl.Spawned {
		fmt.Println("Backend started in the background (stop it with: relay stop)")
	}
	return runChild(path, childArgs, withLoopbackNoProxy(env))
}

// withEnv returns env with the given KEY=value pairs set (an old value of a key is dropped).
func withEnv(env []string, kv ...string) []string {
	drop := map[string]bool{}
	for _, p := range kv {
		drop[strings.ToUpper(strings.SplitN(p, "=", 2)[0])] = true
	}
	out := make([]string, 0, len(env)+len(kv))
	for _, e := range env {
		if !drop[strings.ToUpper(strings.SplitN(e, "=", 2)[0])] {
			out = append(out, e)
		}
	}
	return append(out, kv...)
}

// withLoopbackNoProxy makes sure that a proxy set in the environment (HTTP_PROXY, HTTPS_PROXY, ALL_PROXY)
// is not used for the gateway: the program talks to Relay on this computer, and a proxy that is asked to
// reach 127.0.0.1 answers "502 Bad Gateway" and the program never reaches Relay.
func withLoopbackNoProxy(env []string) []string {
	have := ""
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok && strings.EqualFold(k, "NO_PROXY") && v != "" {
			have = v
		}
	}
	list := "127.0.0.1,localhost,::1"
	if have != "" {
		list = have + "," + list
	}
	return withEnv(env, "NO_PROXY="+list, "no_proxy="+list)
}

// gatewayEnv is the environment for a program that Relay has no adapter for: the variables
// that OpenAI and Anthropic clients read. Claude Code gets its own set (a token, not a key, and the
// model to use for every kind of request: the gateway serves models, not Claude names).
func gatewayEnv(env []string, base, token, launcher, model string) []string {
	kv := []string{
		"OPENAI_BASE_URL=" + base + "/v1",
		"OPENAI_API_BASE=" + base + "/v1",
		"OPENAI_API_KEY=" + token,
		"ANTHROPIC_BASE_URL=" + base,
		"RELAY_GATEWAY_URL=" + base + "/v1",
		"RELAY_GATEWAY_TOKEN=" + token,
	}
	if filepath.Base(launcher) == "claude" {
		env = withEnv(env, "ANTHROPIC_API_KEY=") // a real key of the user must not be sent to Relay
		kv = append(kv, "ANTHROPIC_AUTH_TOKEN="+token, "ANTHROPIC_MODEL="+model,
			"ANTHROPIC_DEFAULT_OPUS_MODEL="+model, "ANTHROPIC_DEFAULT_SONNET_MODEL="+model,
			"ANTHROPIC_DEFAULT_HAIKU_MODEL="+model, "ANTHROPIC_SMALL_FAST_MODEL="+model)
	} else {
		kv = append(kv, "ANTHROPIC_API_KEY="+token)
	}
	return withEnv(env, kv...)
}

// presetArgs adds what a known program needs on its command line.
func presetArgs(launcher string, args []string, model string) []string {
	if filepath.Base(launcher) != "aider" {
		return args
	}
	for _, a := range args {
		if a == "--model" || strings.HasPrefix(a, "--model=") {
			return args
		}
	}
	return append([]string{"--model", "openai/" + model}, args...)
}

// runChild runs the launcher with the terminal of Relay and returns its exit code. Ctrl+C goes
// to the launcher (it is in the same terminal group); Relay itself waits for it to finish.
func runChild(path string, args, env []string) int {
	cmd := exec.Command(path, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	signal.Ignore(os.Interrupt)
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	defer signal.Stop(term)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "relay start: could not start %s: %v\n", filepath.Base(path), err)
		return 1
	}
	go func() {
		for s := range term {
			_ = cmd.Process.Signal(s)
		}
	}()
	if err := cmd.Wait(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "relay start:", strings.TrimSpace(err.Error()))
		return 1
	}
	return 0
}

// gwModelInfo is a model the gateway offers.
type gwModelInfo struct {
	ID      string `json:"id"`
	Context int    `json:"context_length"`
}

// errNoModels: Relay has nothing a program could use.
var errNoModels = errors.New("Relay has no model to offer: add a key (relay keys) or start a local model server (relay status)")

// gatewayModels asks the gateway which models a program can use. The first is the default one of Relay.
func gatewayModels(base, token string) ([]gwModelInfo, error) {
	req, err := http.NewRequest(http.MethodGet, base+"/v1/models?complete=1", nil) // wait for a list without holes
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("the gateway does not answer: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the gateway answered %s to the list of models", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	models := parseGatewayModels(b)
	if len(models) == 0 {
		return nil, errNoModels
	}
	return models, nil
}

// parseGatewayModels reads the answer of /v1/models.
func parseGatewayModels(body []byte) []gwModelInfo {
	var v struct {
		Data []gwModelInfo `json:"data"`
	}
	if json.Unmarshal(body, &v) != nil {
		return nil
	}
	var out []gwModelInfo
	for _, m := range v.Data {
		if m.ID != "" {
			out = append(out, m)
		}
	}
	return out
}

// ---- OpenCode ----------------------------------------------------------------

// opencodeConfig is the inline config for OpenCode: one custom provider for the gateway, with every model
// Relay offers (OpenCode's own picker chooses among them; the default model of OpenCode is not touched).
// The key is read from the environment of the process ({env:...}), so the token is not in the config text.
func opencodeConfig(gatewayURL string, models []gwModelInfo) (string, error) {
	return opencodeConfigSelected(gatewayURL, models, "")
}

func opencodeConfigSelected(gatewayURL string, models []gwModelInfo, selected string) (string, error) {
	ms := map[string]any{}
	for _, m := range models {
		ms[m.ID] = map[string]any{"name": m.ID, "capabilities": map[string]any{"tools": true}}
	}
	// Use OpenCode's current custom-provider schema and live model discovery.
	// The explicit models map is a startup fallback for OpenCode versions that do
	// not implement discovery; discovery refreshes the list from Relay's /v1/models
	// endpoint after transient outages and while an OpenCode server stays running.
	cfg := map[string]any{
		"$schema": "https://opencode.ai/config.json",
		"providers": map[string]any{
			gatewayProvider: map[string]any{
				"name":    "Relay",
				"package": "@opencode/ai/providers/openai-compatible",
				"settings": map[string]any{
					"baseURL": gatewayURL,
					"apiKey":  "{env:RELAY_GATEWAY_TOKEN}",
				},
				"discovery": map[string]any{"format": "openai"},
				"models":    ms,
			},
		},
	}
	if selected != "" {
		cfg["model"] = gatewayProvider + "/" + selected
	}
	b, err := json.Marshal(cfg)
	return string(b), err
}

func containsGatewayModel(models []gwModelInfo, id string) bool {
	for _, m := range models {
		if m.ID == id {
			return true
		}
	}
	return false
}

func cmdStartList() int {
	fmt.Println("Launchers (use: relay start <name>):")
	for _, name := range []string{"opencode", "claude", "codex", "aider", "openclaw"} {
		if p, err := exec.LookPath(name); err == nil {
			fmt.Printf("  %-10s installed  %s\n", name, p)
		} else {
			fmt.Printf("  %-10s not found in PATH\n", name)
		}
	}
	cl, err := client.Connect(true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "\nModels unavailable:", err)
		return 1
	}
	models, err := gatewayModels(cl.Base, cl.Token)
	if err != nil {
		fmt.Fprintln(os.Stderr, "\nModels unavailable:", err)
		return 1
	}
	fmt.Printf("\nModels available through Relay (%d):\n", len(models))
	for i, m := range models {
		mark := " "
		if i == 0 {
			mark = "*"
		}
		fmt.Printf(" %s %s\n", mark, m.ID)
	}
	return 0
}

// ---- OpenClaw ----------------------------------------------------------------

func openclawConfigPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("OPENCLAW_CONFIG_PATH")); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".openclaw", "openclaw.json"), nil
}

func openclawProvider(gatewayURL, token string, models []gwModelInfo) map[string]any {
	ms := make([]any, 0, len(models))
	for _, m := range models {
		window := m.Context
		if window <= 0 {
			window = 128000
		}
		ms = append(ms, map[string]any{
			"id": m.ID, "name": m.ID,
			"reasoning": false, "input": []any{"text"},
			"cost":          map[string]any{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0},
			"contextWindow": window, "maxTokens": 8192,
		})
	}
	return map[string]any{"baseUrl": gatewayURL, "apiKey": token, "api": "openai-completions", "models": ms}
}

// errNotPlainJSON: the config cannot be edited by a program without losing comments.
var errNotPlainJSON = errors.New("the OpenClaw configuration is not plain JSON (comments or trailing commas?)")

// relayInOpenClaw reports whether the config already has the provider with this address and token.
func relayInOpenClaw(cfg map[string]any, gatewayURL, token string) bool {
	models, _ := cfg["models"].(map[string]any)
	providers, _ := models["providers"].(map[string]any)
	p, _ := providers[gatewayProvider].(map[string]any)
	return p != nil && p["baseUrl"] == gatewayURL && p["apiKey"] == token
}

// mergeOpenClaw adds the provider "relay" to the config and returns the new text. Everything else is
// kept as it was: other providers, the default model, the other sections. The default model
// of OpenClaw is set only if the config has none.
func mergeOpenClaw(existing []byte, gatewayURL, token string, models []gwModelInfo) ([]byte, error) {
	cfg := map[string]any{}
	if strings.TrimSpace(string(existing)) != "" {
		if err := json.Unmarshal(existing, &cfg); err != nil || cfg == nil {
			return nil, errNotPlainJSON
		}
	}
	sub := func(parent map[string]any, key string) (map[string]any, error) {
		switch v := parent[key].(type) {
		case nil:
			m := map[string]any{}
			parent[key] = m
			return m, nil
		case map[string]any:
			return v, nil
		}
		return nil, fmt.Errorf("the OpenClaw configuration has %q, but it is not an object", key)
	}
	mdl, err := sub(cfg, "models")
	if err != nil {
		return nil, err
	}
	provs, err := sub(mdl, "providers")
	if err != nil {
		return nil, err
	}
	provs[gatewayProvider] = openclawProvider(gatewayURL, token, models)
	if _, ok := mdl["mode"]; !ok {
		mdl["mode"] = "merge"
	}
	primary := ""
	if len(models) > 0 {
		primary = gatewayProvider + "/" + models[0].ID // used only when the user has no default model
	}
	agents, err := sub(cfg, "agents")
	if err != nil {
		return nil, err
	}
	defs, err := sub(agents, "defaults")
	if err != nil {
		return nil, err
	}
	if primary != "" {
		switch m := defs["model"].(type) {
		case nil:
			defs["model"] = map[string]any{"primary": primary}
		case map[string]any:
			if _, ok := m["primary"]; !ok {
				m["primary"] = primary
			}
		}
	}
	return json.MarshalIndent(cfg, "", "  ")
}

func openclawSnippet(gatewayURL, token string, models []gwModelInfo) string {
	b, _ := json.MarshalIndent(map[string]any{
		"models": map[string]any{
			"mode":      "merge",
			"providers": map[string]any{gatewayProvider: openclawProvider(gatewayURL, token, models)},
		},
	}, "", "  ")
	return string(b)
}

// prepareOpenClaw makes sure OpenClaw knows the gateway. It returns 0 when OpenClaw can be started.
func prepareOpenClaw(configure bool, gatewayURL, token string, models []gwModelInfo) int {
	path, err := openclawConfigPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay start: cannot find the OpenClaw config:", err)
		return 1
	}
	existing, rerr := os.ReadFile(path)
	missing := errors.Is(rerr, os.ErrNotExist)
	if rerr != nil && !missing {
		fmt.Fprintf(os.Stderr, "relay start: cannot read %s: %v\n", path, rerr)
		return 1
	}
	var cfg map[string]any
	plain := true
	if !missing && strings.TrimSpace(string(existing)) != "" {
		if json.Unmarshal(existing, &cfg) != nil || cfg == nil {
			plain = false
		}
	}
	if plain && cfg != nil && relayInOpenClaw(cfg, gatewayURL, token) {
		return 0
	}
	manual := func(why string) int {
		fmt.Fprintf(os.Stderr, "relay start: %s\nAdd this to %s (inside the top-level object, merging with \"models\" if you have it):\n\n%s\n\nThen run: relay start openclaw\n",
			why, path, openclawSnippet(gatewayURL, token, models))
		return 1
	}
	if !plain {
		return manual("the OpenClaw configuration is not plain JSON (comments or trailing commas?), so Relay does not edit it.")
	}
	if !configure {
		if missing {
			fmt.Fprintf(os.Stderr, "relay start: OpenClaw has no configuration at %s. Run \"openclaw onboard\" first, or create one with: relay start openclaw --configure\n", path)
		} else {
			fmt.Fprintf(os.Stderr, "relay start: OpenClaw does not know the Relay gateway yet. Run once: relay start openclaw --configure\n(Relay adds the provider %q to %s and keeps a copy of the old file.)\n", gatewayProvider, path)
		}
		return 1
	}
	out, err := mergeOpenClaw(existing, gatewayURL, token, models)
	if err != nil {
		return manual(err.Error() + ".")
	}
	if !missing {
		backup := fmt.Sprintf("%s.relay-backup-%s", path, time.Now().Format("20060102-150405"))
		if err := os.WriteFile(backup, existing, 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "relay start: cannot save a copy of %s: %v. Nothing was changed.\n", path, err)
			return 1
		}
		fmt.Println("Copy of the old OpenClaw config:", backup)
	} else if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		fmt.Fprintf(os.Stderr, "relay start: cannot create %s: %v\n", filepath.Dir(path), err)
		return 1
	}
	tmp := path + ".relay-tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "relay start: cannot write %s: %v\n", tmp, err)
		return 1
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		fmt.Fprintf(os.Stderr, "relay start: cannot replace %s: %v\n", path, err)
		return 1
	}
	fmt.Printf("Added the provider %q to %s\n", gatewayProvider, path)
	return 0
}
