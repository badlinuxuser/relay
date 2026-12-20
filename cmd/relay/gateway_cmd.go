package main

import (
	"fmt"
	"os"
	"strings"

	"relay/internal/client"
)

const gatewayHelp = `relay gateway: how to use your models from any program

Usage:
  relay gateway              the address, the key, the models and the setup for each kind of client
  relay gateway <client>     only that client (see the names in the list)
  relay gateway --token      only the key (for scripts)
  relay gateway --env        shell lines: export OPENAI_BASE_URL=... (eval "$(relay gateway --env)")
  relay models               the models a program can use

Relay is a bridge between a program and your models, local ones and those with a key. Any program
that can talk to an OpenAI-compatible API (or to the Anthropic Messages API) can use them: editors,
plugins, terminal tools, web and desktop chat apps, your own scripts. The program needs three things:
the address, the key and a model. It chooses the model itself, from the list that Relay gives it
(GET /v1/models), and the request goes to that model and to no other.

Everything else is the program's own: its tools, agents, skills and permissions. Relay adds nothing
and chooses nothing. The modes (small, medium, hard, maximum), the fallback list, Relay's tools and
skills and Ultra-Coding work only in Relay's own interface (run "relay"). A program that has a reasoning
setting sets the depth itself (reasoning_effort), and Relay passes it on.

Programs on another computer or in a container need "listen" in config.toml changed from
127.0.0.1 to 0.0.0.0 (traffic is plain HTTP: use a trusted network only).
`

type recipe struct{ id, title, text string }

// recipes are the settings of the common clients. The address, the key and the model are exact; the names of
// the fields in a client's own settings may differ between its versions.
func recipes(base, token, model string) []recipe {
	oa := base + "/v1"
	list := []recipe{
		{"env", "Environment variables (most CLI tools and SDKs)", fmt.Sprintf(`export OPENAI_BASE_URL=%[1]s
export OPENAI_API_BASE=%[1]s
export OPENAI_API_KEY=%[2]s
export ANTHROPIC_BASE_URL=%[3]s
export ANTHROPIC_API_KEY=%[2]s`, oa, token, base)},
		{"curl", "curl", fmt.Sprintf(`curl %s/chat/completions -H "Authorization: Bearer %s" -H "Content-Type: application/json" \
  -d '{"model":"<model>","messages":[{"role":"user","content":"Hello"}]}'`, oa, token)},
		{"aider", "Aider", "relay start aider\n# or by hand: the environment variables above and\naider --model openai/<model>"},
		{"claude", "Claude Code (experimental)", "relay start claude\n# or by hand:\nANTHROPIC_BASE_URL=" + base + " ANTHROPIC_AUTH_TOKEN=" + token + " ANTHROPIC_MODEL=<model> claude"},
		{"opencode", "OpenCode", "relay start opencode"},
		{"openclaw", "OpenClaw", "relay start openclaw --configure   # once\nrelay start openclaw"},
		{"continue", "Continue (VS Code, JetBrains): config.yaml", fmt.Sprintf(`models:
  - name: Relay
    provider: openai
    model: <model>
    apiBase: %s
    apiKey: %s`, oa, token)},
		{"cline", "Cline, Roo Code (VS Code)", fmt.Sprintf(`API Provider: OpenAI Compatible
Base URL:     %s
API Key:      %s
Model ID:     <model>`, oa, token)},
		{"zed", "Zed: settings.json", fmt.Sprintf(`"language_models": {
  "openai_compatible": {
    "Relay": {
      "api_url": "%s",
      "available_models": [{"name": "<model>", "max_tokens": 128000}]
    }
  }
}
# the key: the environment variable that Zed names for the provider, or its settings panel: %s`, oa, token)},
		{"openwebui", "Open WebUI", fmt.Sprintf(`OPENAI_API_BASE_URL=%s
OPENAI_API_KEY=%s
# or: Admin Settings, Connections, add an OpenAI connection with the same values.
# Open WebUI in Docker cannot see 127.0.0.1 of your computer: set listen = "0.0.0.0:8787" in
# config.toml and use http://host.docker.internal:8787/v1`, oa, token)},
		{"librechat", "LibreChat: librechat.yaml", fmt.Sprintf(`endpoints:
  custom:
    - name: "Relay"
      apiKey: "%s"
      baseURL: "%s"
      models:
        default: ["<model>"]
        fetch: true`, token, oa)},
		{"gui", "Chatbox, Cherry Studio, Jan, AnythingLLM, LobeChat, and other chat apps", fmt.Sprintf(`Add a provider of the type "OpenAI" / "OpenAI compatible" / "Custom OpenAI":
API host / Base URL: %s
API key:             %s
Model:               <model>   (or press "fetch models": the list comes from Relay)`, oa, token)},
		{"cursor", "Cursor and other cloud-based editors", `They call the model from their own servers, so http://127.0.0.1 is not reachable for them.
Publish Relay through a tunnel you trust (it must stay behind the key), then use that
https address as the OpenAI base URL (add /v1) with the same key.`},
		{"codex", "Codex CLI", `Not supported yet: it uses the OpenAI Responses API (/v1/responses), which the gateway does not provide.`},
	}
	for i := range list {
		list[i].text = strings.ReplaceAll(list[i].text, "<model>", model)
	}
	return list
}

func cmdGateway(args []string) int {
	want := ""
	mode := ""
	for _, a := range args {
		switch a {
		case "--help", "-h", "help":
			fmt.Print(gatewayHelp)
			return 0
		case "--token", "--env":
			mode = a
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(os.Stderr, "relay gateway: unknown option %q\n", a)
				return 2
			}
			want = strings.ToLower(a)
		}
	}
	cl, err := client.Connect(true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay gateway:", err)
		return 1
	}
	models, merr := gatewayModels(cl.Base, cl.Token)
	model := "<model-id>"
	if merr == nil {
		model = models[0].ID
	}
	switch mode {
	case "--token":
		fmt.Println(cl.Token)
		return 0
	case "--env":
		for _, line := range strings.Split(recipes(cl.Base, cl.Token, model)[0].text, "\n") {
			fmt.Println(line)
		}
		return 0
	}
	list := recipes(cl.Base, cl.Token, model)
	if want != "" {
		for _, r := range list {
			if r.id == want {
				fmt.Printf("%s\n\n%s\n", r.title, r.text)
				return 0
			}
		}
		names := make([]string, 0, len(list))
		for _, r := range list {
			names = append(names, r.id)
		}
		fmt.Fprintf(os.Stderr, "relay gateway: no setup for %q. Known: %s\n", want, strings.Join(names, ", "))
		return 2
	}
	fmt.Printf("Relay gateway (this computer only, protected by the key)\n\n")
	fmt.Printf("  OpenAI API     %s/v1        chat/completions, responses, models\n", cl.Base)
	fmt.Printf("  Anthropic API  %s           /v1/messages\n", cl.Base)
	fmt.Printf("  Key            %s\n", cl.Token)
	if merr != nil {
		fmt.Printf("  Models         none yet: %v\n\n", merr)
	} else {
		fmt.Printf("  Models         %d (the first, %s, is the default of Relay; \"relay models\" lists them all)\n\n", len(models), model)
	}
	for _, r := range list {
		fmt.Printf("%s  [relay gateway %s]\n", r.title, r.id)
		for _, l := range strings.Split(r.text, "\n") {
			fmt.Println("    " + l)
		}
		fmt.Println()
	}
	return 0
}

// cmdModels lists the models a program can use through the gateway.
func cmdModels() int {
	cl, err := client.Connect(true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay models:", err)
		return 1
	}
	models, err := gatewayModels(cl.Base, cl.Token)
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay models:", err)
		return 1
	}
	fmt.Println("Models a program can use through the Relay gateway (the first is the default of Relay):")
	for i, m := range models {
		mark := "  "
		if i == 0 {
			mark = "* "
		}
		if m.Context > 0 {
			fmt.Printf("%s%-48s context %d\n", mark, m.ID, m.Context)
		} else {
			fmt.Printf("%s%s\n", mark, m.ID)
		}
	}
	return 0
}
