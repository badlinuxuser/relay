<p align="center">
  <img alt="OpenCode" src="https://img.shields.io/badge/OpenCode-supported-5B8DEF?style=for-the-badge">
  <img alt="Claude Code" src="https://img.shields.io/badge/Claude%20Code-supported-D97757?style=for-the-badge">
  <img alt="Codex CLI" src="https://img.shields.io/badge/Codex%20CLI-preview-10A37F?style=for-the-badge">
  <img alt="OpenClaw" src="https://img.shields.io/badge/OpenClaw-supported-16A085?style=for-the-badge">
  <img alt="Aider" src="https://img.shields.io/badge/Aider-supported-8A63D2?style=for-the-badge">
</p>

# Relay launcher and gateway

This file is about what Relay does for **other programs**: starting them so that they use your models (`relay start`), and the local gateway they talk to. Everything about Relay's own interface (installation, modes, the agent, MCP, UltraCode, sessions, settings) is in [README.md](README.md).

Relay can start supported coding agents and other CLI programs through its local model gateway.
The launcher is a convenience layer; the Relay workstation ([README.md](README.md)) remains available independently.
At startup it prints a compact Relay ASCII mark with the launcher name, providers with available
models, model count and local gateway address.

## Quick start

```sh
relay start opencode
relay start claude
relay start aider
relay start openclaw --configure
relay start openclaw
```

For the complete launcher matrix, supported protocols, environment variables, model selection,
and per-launcher caveats, see the sections below.

## Using your models from other programs

In every program except Relay's own interface, Relay is a **bridge between the program and your models**, local ones and those you connected with a key. The program shows your models in its own model picker and chooses one; Relay passes the request to exactly that model and returns the answer. Relay chooses nothing, switches to no other model when one fails, and adds no tools: the tools, agents, skills, plugins and permissions are the program's own. The modes (small, medium, hard, maximum), the fallback list, Relay's tools and skills, and Ultra-Coding work only in Relay's own interface. A program with a reasoning setting sets the depth itself: `reasoning_effort` in a request is passed on.

What a program needs: an address, a key and a model.

```sh
relay gateway              # the address, the key, the models and the setup for every client
relay gateway zed          # only that client
relay models               # the models a program can use (the first is the default of Relay)
relay gateway --token      # just the key
eval "$(relay gateway --env)"   # OPENAI_BASE_URL, OPENAI_API_KEY, ANTHROPIC_BASE_URL, ...
```

Three API dialects are served:

- **OpenAI Chat Completions**: base URL `http://127.0.0.1:8787/v1`, `POST /chat/completions`, `GET /models`, `GET /models/{id}`.
- **OpenAI Responses**: base URL `http://127.0.0.1:8787/v1`, `POST /responses` (text, function calls and Responses-style SSE lifecycle events).
- **Anthropic Messages**: base URL `http://127.0.0.1:8787`, `POST /v1/messages`, `POST /v1/messages/count_tokens`.

The key is the token from `daemon.json`, accepted as `Authorization: Bearer`, `x-api-key` or `api-key`. Browser-based clients get CORS answers (the key is still required). For a program on another computer or in a container set `listen = "0.0.0.0:8787"` in `config.toml` (plain HTTP: trusted networks only).

```sh
TOKEN=$(relay gateway --token)
curl http://127.0.0.1:8787/v1/chat/completions \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"model":"ollama/granite4.1:3b","messages":[{"role":"user","content":"Hello"}]}'
```

**Models.** `GET /v1/models` lists the models that can be used now: those of providers that have a key (or need none) and really have the model, with the default model of Relay first. Ids are `<provider>/<model>` (`ollama/granite4.1:3b`, `gemini/gemini-2.5-flash`) or the short name of a `[[models]]` entry. A name Relay does not know gets `404 model_not_found`. The names `relay-auto`, `relay-small`, `relay-medium`, `relay-hard`, `relay-maximum` and `auto` of earlier versions do not exist any more: a mode is not a model.

**Tools.** The gateway never runs a tool. The model's tool calls go back to the program (`finish_reason: "tool_calls"`, or `tool_use` blocks), the program runs them and sends the results, so a repeated request cannot repeat a side effect. `tool_choice` other than `"none"` is not enforced. **Errors** come in the format of the protocol: 401 wrong Relay token, 404 unknown model, 429 a provider limit, 503 no key for the provider, 402 no credit, 502 any other provider failure.

### Supported programs

The count is the number of programs with a described setup. Launcher behaviour is version-sensitive; the core OpenAI Chat Completions, Anthropic Messages and Responses adapters have automated coverage, but each external CLI still needs acceptance testing against a real installation. The connection values (address, key, model) are exact; the names of fields in a program's own settings may differ between its versions.

| Program | How | Protocol |
|---------|-----|----------|
| OpenCode | `relay start opencode` | OpenAI |
| OpenClaw | `relay start openclaw --configure` once, then `relay start openclaw` | OpenAI |
| Aider | `relay start aider` | OpenAI |
| Claude Code | `relay start claude` (searchable four-role model picker) | Anthropic |
| Codex CLI | `relay start codex [--model <id>]` | OpenAI Responses |
| Continue (VS Code, JetBrains) | `relay gateway continue` | OpenAI |
| Cline | `relay gateway cline` | OpenAI |
| Roo Code | `relay gateway cline` (the same fields) | OpenAI |
| Zed | `relay gateway zed` | OpenAI |
| Open WebUI | `relay gateway openwebui` | OpenAI |
| LibreChat | `relay gateway librechat` | OpenAI |

That is 11 programs. Any other program that lets you set an OpenAI-compatible (or Anthropic) base URL and a key works the same way (chat apps such as Chatbox, Cherry Studio, Jan, AnythingLLM and LobeChat: `relay gateway gui`), but is not listed because nothing is known about it beyond that. `relay start <command>` runs any program with `OPENAI_BASE_URL`, `OPENAI_API_BASE`, `OPENAI_API_KEY`, `ANTHROPIC_BASE_URL` and `ANTHROPIC_API_KEY` set, which is enough for many command-line tools and SDKs.

**Not supported:** clients that speak only Ollama's own protocol (`/api/chat`), tools with a protocol of their own (Gemini CLI, GitHub Copilot), and cloud-based editors such as Cursor, whose servers cannot reach `127.0.0.1` (use a tunnel you trust, behind the key).

### What `relay start` does

`relay start <command> [arguments]` starts the backend if needed, checks that the program is in `PATH`, and starts it so that its requests go to the gateway with the token from `daemon.json`.

- **OpenCode** gets a custom `relay` provider in `OPENCODE_CONFIG_CONTENT`, with a startup snapshot of every model plus live OpenAI-format discovery from Relay's `/v1/models`. This means the model picker can refresh after a provider outage instead of being stuck with the catalogue captured at launch. Your OpenCode files are not touched, its default model is not changed, and the token travels in the environment, not in the config text. Choose the model in OpenCode (`/models`).
- **OpenClaw** needs the provider in its config file (`OPENCLAW_CONFIG_PATH`, else `~/.openclaw/openclaw.json`). `--configure` adds only `models.providers.relay` (and a default model if there is none), keeps everything else and saves `openclaw.json.relay-backup-<time>` first. A config with comments (JSON5) is never rewritten: Relay prints the snippet to add by hand. The file then holds the Relay token, so keep it private. The schema of that file and the screen `openclaw tui` are written from memory.
- **Aider** gets `--model openai/<model>` unless you pass its own `--model` option. **Claude Code** opens a searchable Relay picker for each of its four roles (Default, Opus, Sonnet, Haiku); use `--model <id>` to set all four at once or the individual `--*-model` flags to configure roles non-interactively. Put Claude Code's own flags after `--`. **Codex CLI** is started with a temporary Responses API provider config; use `--model <id>` to select a Relay model. **OpenCode** can use `relay start opencode --model <id>` to set its default model, or `/models` to choose interactively. **OpenClaw** is launched with `relay start openclaw`; run `relay start openclaw --configure` once to add Relay to its config. Use `relay start --list` to see known launchers and gateway models.
- The same text is in `relay help start`, with the common errors and their fixes.


## Launcher reference

```sh
relay start --list
relay start --help
relay help start
```

The list command reports known launchers and the models exposed by the local gateway.

## Claude Code model roles

Claude Code exposes four semantic roles (Default, Opus, Sonnet and Haiku), not a dynamic catalogue.
When no role flags are supplied, Relay opens a searchable picker for each role and lets you choose
from the full model catalogue returned by the local gateway. You can also set all roles to one model
with `--model`, or configure them independently:

```sh
relay start claude --default-model <id> --opus-model <id> --sonnet-model <id> --haiku-model <id>
```

## Codex CLI

Relay supports Codex CLI through its local OpenAI Responses API endpoint (`/v1/responses`). It starts
Codex with a temporary `model_providers.relay` configuration passed as CLI overrides; it does not
rewrite `~/.codex/config.toml`. The gateway token is passed through `OPENAI_API_KEY`.

```sh
relay start codex
relay start codex --model openrouter/openai/gpt-5
```

The Responses adapter translates text messages, function calls, function-call outputs, usage and
streaming completion events to Relay's provider router. Unsupported Responses features (for example
built-in hosted tools that Relay does not implement) are not provided. Compatibility should be
verified against the Codex CLI version installed on the user's machine.

## Current limitations

- Claude Code's built-in four-role picker remains role-based. Relay's pre-launch picker is the
  catalogue browser; it does not change Claude Code's own UI.
- Codex compatibility covers the standard text and function-calling Responses flow. Provider-specific
  extensions and hosted tools need separate implementation and tests.
- Launcher compatibility is version-sensitive. Treat each setup as documented integration guidance,
  not a guarantee that every upstream release has been tested.

