<p align="center">
  <img alt="Anthropic Claude" src="https://img.shields.io/badge/Anthropic-Claude-D97757?style=for-the-badge">
  <img alt="OpenAI" src="https://img.shields.io/badge/OpenAI-GPT-10A37F?style=for-the-badge">
  <img alt="Google Gemini" src="https://img.shields.io/badge/Google-Gemini-4285F4?style=for-the-badge">
  <img alt="xAI Grok" src="https://img.shields.io/badge/xAI-Grok-111111?style=for-the-badge">
  <img alt="DeepSeek" src="https://img.shields.io/badge/DeepSeek-4D6BFE?style=for-the-badge">
  <img alt="OpenRouter" src="https://img.shields.io/badge/OpenRouter-6467F2?style=for-the-badge">
  <img alt="Ollama" src="https://img.shields.io/badge/Ollama-local-000000?style=for-the-badge">
  <img alt="llama.cpp" src="https://img.shields.io/badge/llama.cpp-local-8A2BE2?style=for-the-badge">
  <img alt="LM Studio" src="https://img.shields.io/badge/LM%20Studio-local-6E56CF?style=for-the-badge">
  <img alt="vLLM" src="https://img.shields.io/badge/vLLM-local-FF6600?style=for-the-badge">
</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=for-the-badge&logo=go&logoColor=white">
  <img alt="Python" src="https://img.shields.io/badge/Python-3-3776AB?style=for-the-badge&logo=python&logoColor=white">
  <img alt="HTML5" src="https://img.shields.io/badge/HTML5-E34F26?style=for-the-badge&logo=html5&logoColor=white">
  <img alt="CSS3" src="https://img.shields.io/badge/CSS3-1572B6?style=for-the-badge&logo=css3&logoColor=white">
  <img alt="JavaScript" src="https://img.shields.io/badge/JavaScript-F7DF1E?style=for-the-badge&logo=javascript&logoColor=black">
</p>

<h1 align="center">Relay</h1>

<p align="center">
  <b>Your local-first AI workstation — every agent, every provider.</b>
</p>

<p align="center">
  <img alt="Version" src="https://img.shields.io/badge/version-0.5.4-blue?style=for-the-badge">
  <img alt="Status: pre-release" src="https://img.shields.io/badge/status-pre--release-orange?style=for-the-badge">
  <img alt="Platforms" src="https://img.shields.io/badge/platform-Linux%20%7C%20Windows-lightgrey?style=for-the-badge">
  <img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-brightgreen?style=for-the-badge">
</p>

**Relay** is a terminal launcher and router for AI models. Local models (Ollama, llama.cpp, LM Studio, vLLM) and cloud APIs (Anthropic, OpenAI, Gemini, Grok, DeepSeek, OpenRouter) live in one interface, with a coding agent that can use MCP tools. It is a single Go binary, and nothing leaves your machine unless a provider you picked needs to see it. Other programs (OpenCode, Claude Code, Codex CLI, Aider, Zed, ...) can start through Relay and use the models you connected: that is the **launcher and gateway**, described in [RELAY.md](RELAY.md).

> [!WARNING]
> **Built with AI.** Relay is developed with the help of AI. It is a young project in active development: behaviour and configuration may change between releases, and bugs are likely. Please review the code before you trust it with your API keys, and read every agent command before you confirm it. Bug reports and feedback are very welcome!

---

<h3 align="center">Any model. Any provider. One agent.</h3>

<p align="center">Point Relay at a local model or a cloud key and it becomes a full coding agent: file tools, shell, web, MCP — the same agent loop, whoever is answering.</p>

<!--
TODO: demo video — switching between a local Ollama model and a cloud model mid-session,
both running the same agent loop with tools. Record with `vhs` or asciinema + agg.
<p align="center"><img src="docs/demo-agent.gif" alt="Any model as an agent" width="800"></p>
-->

<h3 align="center">Build your own tools and skills, with the model</h3>

<p align="center">Ask Relay's agent to connect a service or automate a chore, and it writes the MCP server or Agent Skill itself, asks for approval, and repairs what it built if something breaks.</p>

<!--
TODO: demo video — "connect my GitHub" / "make a tool that keeps notes in a folder",
approval prompt, the new tool showing up in /tools.
<p align="center"><img src="docs/demo-builder.gif" alt="Building tools and skills" width="800"></p>
-->

<h3 align="center">
  <img src="https://readme-typing-svg.demolab.com?font=Press+Start+2P&size=30&duration=2200&pause=900&color=FF4D6A,A07CFF,67DD5D,FFD166,06D6A0&center=true&vCenter=true&width=480&height=70&lines=ULTRACODE" alt="ULTRACODE">
</h3>

<!--
TODO: demo video — switching on UltraCode, picking a team, PLAN.md being written,
the live PLAN/TASK/CALL/RESULT/REVIEW activity feed.
<p align="center"><img src="docs/demo-ultracode.gif" alt="UltraCode team mode" width="800"></p>
-->

<p align="center"><sub>
A whole coding team in your terminal: the model you choose becomes the <b>lead</b>, and 2 to 8 further models you pick join as the team. The lead writes the plan, hands out tasks, reviews what comes back, resolves contradictions and assembles the final result — it never does the work itself. Live PLAN / TASK / CALL / RESULT / REVIEW events stream as it happens, with a shared token and budget cap for the whole team. <code>/mode ultracode</code>, the <b>ULTRA-CODE</b> button, or <code>/team</code>.
</sub></p>

---

## Why Relay

Relay is a **workstation**, not only a launcher: provider management, model routing, agent tools, MCP, Skills, OAuth connections, Builder, UltraCode, usage tracking and a local API live in one local-first application. Everything about starting other programs through Relay (Claude Code, Codex CLI, OpenCode, Aider, ...) and about the gateway is in [RELAY.md](RELAY.md).

- **No model names in config files.** Relay asks each provider what you actually have access to and lists it in `/models`.
- **Four depths of thinking, one keystroke.** `small → medium → hard → maximum`: how deeply the model reasons, from a quick answer to as much reasoning as the model allows, each with its own colour theme. Press `ctrl+t` to switch. The model is chosen separately with `/models`.
- **A bridge to your models for any program.** OpenCode, Claude Code, Codex CLI, Aider, Continue, Zed and others use the models you connected to Relay, local or by key, through one local gateway: see [RELAY.md](RELAY.md).
- **Doesn't stop at limits.** When a model fails (a limit, no credit, a server error) Relay offers the next model of the same provider, and tells you if the whole provider is down; several API keys per provider with automatic rotation, token and cost tracking.
- **Local and cloud side by side.** Start Ollama or llama.cpp from inside Relay with a readiness check, compare answers from several models with one command.
- **A coding agent with guardrails.** A "model → tool → result" loop with file, search, shell, web and MCP tools. When a missing preference blocks progress, the model can ask a structured question with selectable answers and an optional custom response. Limited to the working folder; writes, shell and MCP always ask first.
- **Build your own tools.** Ask the agent to connect a service or automate a chore, and it writes the MCP server or skill itself, with your approval.
- **UltraCode.** A team of 2 to 8 models you pick, led by the model you chose: it plans, delegates, reviews and assembles, with a shared budget.
- **Long conversations keep their context.** When a conversation grows too big for the model, Relay saves it to the session's own folder and goes on in a new internal session from a summary; for you it stays one session (see [Long conversations](#long-conversations-the-context-is-kept)).
- **A mascot.** It reacts to what is happening (tool call, error, answer, long silence) and is repainted by a wave when you change mode.

## Installation

There are no packaged releases yet, so Relay is installed by building it from source. It takes about a minute and works the same on Linux and Windows.

### Requirements

| Tool | Needed for | Linux | Windows (PowerShell) |
|------|------------|-------|----------------------|
| **Go 1.24.2+** | building Relay | [go.dev/dl](https://go.dev/dl/) or your package manager | `winget install GoLang.Go` |
| **Git** | downloading the code | `sudo apt install git` | `winget install Git.Git` |
| **make** *(optional)* | the one-command install | see below | see below |

Check that Go is ready: `go version`. After installing anything on Windows, **open a new terminal** so that the updated `PATH` is picked up.

### Option 1: with `make`

**Linux.** `make` is often preinstalled. If not:

```sh
sudo apt install make       # Debian, Ubuntu
sudo dnf install make       # Fedora
sudo pacman -S make         # Arch
```

**Windows.** Install `make` with any one of these package managers:

```powershell
winget install ezwinports.make -e     # winget (built into Windows 10/11)
choco install make                    # Chocolatey
scoop install make                    # Scoop
```

Then open a new terminal and check it with `make --version`. If `make` complains about a missing shell, install [Git for Windows](https://git-scm.com/download/win) as well: its `sh.exe` is what `make` uses to run recipes.

**Then, on both systems:**

```sh
git clone https://github.com/badlinuxuser/relay.git
cd relay
make install
```

`make install` builds Relay and adds it to your `PATH`. Open a new terminal and run `relay`.

### Option 2: with `go` only

No `make` needed.

**Linux:**

```sh
git clone https://github.com/badlinuxuser/relay.git
cd relay
go build -o relay ./cmd/relay
./relay install
```

**Windows (PowerShell):**

```powershell
git clone https://github.com/badlinuxuser/relay.git
cd relay
go build -o relay.exe ./cmd/relay
.\relay.exe install
```

`relay install` copies the binary to `~/.local/bin` (Linux) or `%LOCALAPPDATA%\Programs\relay` (Windows) and adds that folder to your `PATH` (`~/.bashrc`, `~/.zshrc`, fish, or the Windows user `PATH`). Open a new terminal afterwards.

**Even shorter, without cloning** (Linux and Windows):

```sh
go install github.com/badlinuxuser/relay/cmd/relay@latest
```

The binary lands in `$(go env GOPATH)/bin` (`~/go/bin` on Linux, `%USERPROFILE%\go\bin` on Windows). Make sure that folder is on your `PATH`.

### Updating and removing

To update, run `git pull` in the cloned folder and repeat the install command. To remove Relay from your `PATH`, run `relay uninstall`.

## Quick start

Run `relay` from any folder (the agent works in the current folder), then:

1. `/keys` opens a page in your browser where you paste API keys. Local models need none.
2. `/models` opens the model list: pick one with `↑` `↓` `enter`, or stay on `auto`.
3. Type a message. `ctrl+a` turns on agent mode.
4. `/help` opens the full guide in the browser.

### Local models

Install [Ollama](https://ollama.com), pull a model (`ollama pull granite4.1:3b`) and, if it isn't already running, type `/ollama`. Installed models appear in `/models` as `ollama/<name>`. For llama.cpp: `/llamacpp path/to/model.gguf`.

Relay never stops servers it did not start. If Ollama was started by its tray app, quit it from the tray icon.

### API keys

`relay keys` (or `/keys`) opens a page on localhost where you add one or more keys per provider. After saving, the page asks the provider which models the key opens and shows the number (or the provider's error), so you know the key works. Keys are stored in `keys.json` (owner-only permissions). Environment variables also work via `api_key_env` in the config.

| Provider              | Get a key                                       |
|-----------------------|-------------------------------------------------|
| Anthropic             | https://console.anthropic.com/settings/keys     |
| OpenAI                | https://platform.openai.com/api-keys            |
| Gemini                | https://aistudio.google.com/apikey              |
| Grok (xAI)            | https://console.x.ai                            |
| DeepSeek              | https://platform.deepseek.com/api_keys          |
| Ollama (cloud models) | https://ollama.com/settings/keys                |
| OpenRouter            | https://openrouter.ai/keys                      |
| OpenCode (Zen and Go) | https://opencode.ai/auth                        |

OpenCode Zen and OpenCode Go share one card: one key, and their models are listed together under `opencode` (the Go ones marked `go`).

### Starting other programs through Relay

```sh
relay start opencode      # also: claude, codex, aider, openclaw
relay start --list        # the known launchers and the models they can use
relay gateway             # address, key and models, for programs you set up by hand
```

Relay starts the backend if needed and starts the program so that its requests go through Relay's gateway to the model the program chose. The program keeps its own tools, agents and permissions. The full list of programs, how each one is connected, the API dialects and the limits are in **[RELAY.md](RELAY.md)**.

## Modes: how deeply the model thinks

A mode is **how deeply the model thinks**, not which model answers. It works in Relay's own interface:

| Mode      | Theme   | Command   | Reasoning asked from the model | Agent steps (default) |
|-----------|---------|-----------|--------------------------------|-----------------------|
| `small`   | green   | `/small`  | low: quick answers, little reasoning | 10 |
| `medium`  | purple  | `/medium` | medium: balanced (the model's own default) | 16 |
| `hard`    | red     | `/hard`   | high: careful, checks its work | 24 |
| `maximum` | rainbow | `/max`    | xhigh, the most the model offers (a model without that level gets `high`), plus a thorough check of the result | 40 |

A mode does three things: it sets the reasoning level sent to providers that have such a setting (`reasoning_effort`: four distinct levels, `low`, `medium`, `high`, `xhigh`; a level the model does not accept steps down, `xhigh` to `high`, and a model with no such setting is asked again without it, once, and remembered), it adds a short instruction about the depth to the model (this works with every model), and it sets the budget of steps of the agent (`max_steps` in `[modes.*]`). `temperature` in `[modes.*]` (for example `0.2` for `small`, `0.7` for `maximum`) is optional: unset, the model's own default is used; a model that refuses a temperature is asked again without it, once, and remembered. Anthropic models get the instruction and the budget but not the API setting: extended thinking would need the thinking blocks of every earlier turn sent back with their signatures, which Relay does not keep. Press `ctrl+t` or type `/mode`.

Which model answers is chosen separately: `/models` for a session, `default_model` in `config.toml` for new ones. If that model fails, Relay does not just show the error:

1. A failure on the provider's side that passes by itself (a `503` or "high demand", `500`, `502`, `504`, `529`, a timeout, a broken connection) is **retried on the same model** after a pause of 1, 2 and 4 seconds (or as long as the provider asks, up to 20 seconds); every pause is announced. Nothing is retried once part of the answer has been shown.
2. If the model still fails (or hits a limit, or has no credit), Relay offers **the next model of the same provider**, and when that provider has nothing left, **the rest of the `default_model` / `fallback` chain, which may belong to other providers**, skipping providers without a key or resting after a limit. Every switch asks first (`allow`, `always`, `deny`), so the model never changes behind your back.
3. A limit rests the key for as long as the provider says (`Retry-After`, Gemini's `retryDelay`), half an hour for a daily quota, two minutes without a hint, and only for that model, so other models of the provider stay usable.

Models of a local server that aren't installed are replaced by the ones you do have. In earlier versions a mode was a chain of models; such a `config.toml` still works: the chain of the default mode becomes `default_model` and `fallback`.

Modes, the fallback list, Relay's tools and skills and Ultra-Coding exist only in Relay's own interface. A program that uses your models through the gateway never sees them.

## Choosing a model

Type `/models` and a list opens above the input line (`↑` `↓` select, `tab` fill, `enter` use, `esc` close). Text after the command filters it: `/models gemini`, `/models cloud`.

- Model ids look like `<provider>/<model>`: `ollama/granite4.1:3b`, `ollama-cloud/gpt-oss:120b`, `gemini/gemini-2.5-flash`.
- Only what you can use is shown: a provider without a key, with a rejected key, or a server that isn't running adds nothing.
- `auto` returns the choice to Relay: the default model, then the fallback list.
- Automatically found models have no price, so their cost shows as $0; tokens are still counted.

## Long conversations: the context is kept

Every model has a window: the most it can read at once. When a conversation grows toward it, Relay does not just drop the oldest messages. It

1. saves the whole earlier transcript to the session's own folder (`<config>/sessions/<id>.tmp/context/segment-001.md`),
2. asks the model for a summary of it (if the model cannot answer, Relay writes a plain digest itself),
3. starts a new **internal session** that begins with that summary, your latest request and the newest messages, and carries on.

For you nothing changes: it is the same session in `/sessions`, with the whole history on screen, and a short notice tells you when the switch happened. The agent is told where the saved transcript is and can read the exact details it needs (`scratch_read`).

**The agent's scratch folder.** Every session has a private folder for the agent's own files (`scratch_list`, `scratch_read`, `scratch_write`, `scratch_edit`: outside the working folder, so nothing lands in your project, and no confirmation needed). It keeps notes and plans there, and whatever it writes survives the switch. **Deleting the session deletes this folder too.**

**Settings → Context** (`/settings`):

| Setting | Meaning |
|---------|---------|
| Switch automatically, keeping the context | On by default. Off: the old behaviour, old tool results are shortened and the oldest messages are left out when the conversation does not fit. |
| When to switch: *Auto* | At about 60% of the model's window. The window is `context` of the model in `config.toml`, or the limit the provider itself names when it refuses a request as too long (Relay reads it from the error, remembers it for that model, saves the context and repeats the request, so you do not see the error); 128k tokens if neither is known. |
| When to switch: *A set size* | When the conversation reaches the number of tokens you give (4000 to 2000000, never above a window that is known). |

## Coding agent

Press `ctrl+a` to turn agent mode on. The agent reads, searches, writes and edits files, runs shell commands, browses the web and calls tools of the MCP servers you connected and uses your skills (see below).

- File access is limited to the working folder.
- Writing, shell and MCP calls always ask for confirmation.
- The shell is **not sandboxed**: read commands before you confirm them.

## MCP servers and skills

Relay can use any MCP server and any skill with any model, local or cloud. Everything is plain files in the Relay config folder (`relay config` shows where): `mcp.json` for servers, `skills/` for skills.

```
relay mcp add files --command npx -- -y @modelcontextprotocol/server-filesystem /home/me/projects
relay mcp add docs --url https://example.com/mcp
relay mcp list                    # state of every server
relay mcp info files              # details of one server
relay mcp validate                # check every server definition and Relay-created source file
relay mcp test files              # connect once and show the tools
relay mcp remove files            # asks before removing; use --yes for scripts
relay mcp trust files             # approve a program that you added by editing mcp.json

relay skill add ./my-skill        # a folder with a SKILL.md (the open Agent Skills format)
relay skill list | info | validate | enable | disable | remove
```

- `mcp.json` can be edited by hand; Relay applies the change without a restart, and keeps the last good version if you make a mistake. Relay-created server entry points are watched too: deleting one removes that server from the active list. The Claude Desktop / Cursor key `mcpServers` is read too.
- A local server is a program that Relay would run for you, so it runs **only after you approved that exact command** (`relay mcp add` asks; for a hand-edited entry run `relay mcp trust <id>`). It gets a small environment (no API keys of Relay); put what it needs into `"env"`, and write `${NAME}` to take a value from your own environment instead of storing a secret in the file.
- Every MCP tool call asks for confirmation in the agent. "Always allow this tool in this session" remembers the choice for that one tool until the session ends. Single tools can be switched off with `"disabled_tools"`.
- Skills show up in the agent as a short list; the agent loads a skill only when the task matches it, and a skill's scripts are never run automatically.
- Not yet: a page in the settings UI for adding servers by hand, installing from Git; non-standard provider token response shapes.

### Let the model build them

Relay can extend itself: turn the agent on (`ctrl+a`) and ask, for example, *"connect my GitHub"* or *"make a tool that keeps notes in a folder"*. This works with **any model that can call tools**, local or cloud. Relay has the tools for it built in (`create_mcp_server`, `create_skill`, `list_extensions`, `authorize_connector`, `remove_extension`) and a built-in skill, `relay-builder`, that explains to the model how Relay is organised and how to write a server with a small Python helper (`relay_mcp.py`, which Relay puts next to every server it creates). Nothing to install: it is inside the program. You approve the creation, and the approval shows what the program can do (the addresses it contacts, whether it runs programs or writes files). It needs Python 3 on the computer.

A server the model builds is a **tool** (works on this computer) or a **connector** (works with an outside service); `/tools`, `/connectors` and `/skills` list them.

- **A skill always comes with it.** `create_mcp_server` refuses to work without a skill that tells the model when and how to use the new tools; Relay adds the exact list of the tools to it, and removes the skill together with the server.
- **It asks before extending Relay.** The agent checks existing tools and connected connectors first, and proposes a new Relay capability only when you explicitly ask for one or Relay itself needs an unavailable integration. Asking to build an application (for example, a Telegram bot or GitHub script) does not trigger a connector proposal just because that project uses an external service. If you decline an optional proposal, the original task continues with available alternatives. You can switch proposals off in the settings (*Offer to build what is missing*).
- **It repairs what it built.** If a tool of this kind fails because of its own code or setup, the agent asks for permission to fix it, reads its code (`read_server`), and replaces it, instead of giving up.
- **One line instead of endless thoughts.** While the agent builds, you see a single line right under your question: what is going on, the time and the stage. The model's reasoning, its calls and what it says on the way are not shown; the final answer is. If you prefer to see everything, set *While the agent builds* to *Thoughts* in the settings, or use `/progress off`.

To make servers and skills by hand see **[docs/EXTENSIONS.md](docs/EXTENSIONS.md)**: the files, every field of `mcp.json`, writing a server in Python (`relay mcp sdk`) or in any language, OAuth, skills, and a checklist.

### OAuth sign-in

A connector may use OAuth. Relay owns the Authorization Code + PKCE S256 flow, callback validation, token refresh and credential lifecycle. Before opening a provider page, Relay asks for a separate **Connect** approval and shows the resource, explicitly requested scopes, and provider-supported scopes separately. Supported scopes are never automatically requested. Your password stays on the provider's official page. The callback is `http://127.0.0.1:<port>/oauth/callback`; register this exact URI when the provider requires manual app registration.

OAuth records are encrypted with AES-256-GCM. On Linux Relay uses Secret Service through `secret-tool` when available; otherwise it keeps the master key in a private local file (0600 on Unix; other platforms rely on the user-profile ACL). On platforms without this adapter the encrypted-file fallback is used. The Builder process receives only the current access-token file; refresh tokens and client secrets stay in Relay's vault. The access-token handoff file is necessarily readable by the connector process and is owner-only on Unix.

Use `/connections` to inspect, sign in, reconnect, disconnect, revoke or forget stored connections. Built-in endpoint profiles are available for GitHub, Google and Microsoft; OAuth profiles can be configured through the Connections UI; services without CIMD/DCR still require the user to provide a registered client ID. Other providers can use explicit OAuth endpoints in `mcp.json` when they implement the supported PKCE contract; custom entries must set `pkce_s256_supported: true` only after confirming S256 support. Builder stdio connectors must also set `resource` to the upstream API base URI. Remote MCP servers that expose supported protected-resource and authorization-server metadata can be discovered automatically.

If the model calls a protected tool, the request pauses, asks for OAuth-start approval, opens the provider page only after approval, and resumes the original call once after successful authorization. Tool/action approval remains separate. `relay mcp connect <id>` and `/connectors auth <id>` are explicit user-started sign-in paths. Keep the callback port fixed if the provider requires a fixed redirect URI.

### Testing API-key protected MCP servers

For an HTTP MCP server that accepts a bearer API key, test a key without saving it to `mcp.json`:

```sh
printf '%s' "$CONTEXT7_API_KEY" | relay mcp test context7 --api-key-stdin
```

The key is used only for that one test process and is not written to disk. For repeat use, configure
the server's supported authentication in `mcp.json` or use an OAuth connection where available.
Do not paste secrets into shell history on shared machines.

## Compare models

```
/compare model1 model2 your prompt here
```

Sends one prompt to several models at once.

<!-- Screenshot: docs/screenshots/ultracode.png -->

## UltraCode — a team of models led by the one you picked

`/mode ultracode`, the **ULTRA-CODE** button under an answer in ordinary chat, or `/team` to pick the team while the mode is already on.

1. A warning about tokens and money (**Agree** / **Cancel**).
2. How many models help the lead: 2 to 8 (the lead is not counted).
3. Each model, one list per seat, filterable by typing like `/models`.
4. The previous theme colour blends smoothly into the Ultra palette, and every message from then on is a task for the whole team.

The lead plans, delegates with `team_delegate` / `team_delegate_parallel`, reviews what comes back, resolves contradictions and assembles the final answer — it is not allowed to do the work itself or quietly carry on alone if a member fails. A member works as an isolated Relay agent with the normal tools, skills and MCP connections, but no conversation history and no further delegation; a member that fails on a real error (not a transient hiccup, which is retried automatically) stops the whole request rather than being silently dropped.

The terminal shows a live, colour-coded activity feed (`PLAN`, `WORKING`, `TASK`, `CALL`, `RETRY`, `RESULT`, `REVIEW`, `FAILED`) instead of raw model chatter. Relay writes `PLAN.md` in the session workspace at the start of a task and the lead is instructed to keep it up to date; `/agents` manages the roster while UltraCode is active, and `[ultra]` in `config.toml` controls the team size, delegation, token and budget limits (`max_team`, `max_delegations`, `max_parallel`, `max_tokens`, `budget_usd`, `timeout_minutes`, `max_retries`, `retry_backoff_seconds`). See **[docs/ULTRA_CODING.md](docs/ULTRA_CODING.md)** for the full contract.

## Commands and keys

Launcher commands (`relay start ...`, `relay gateway ...`) are documented in [RELAY.md](RELAY.md).

| Key                          | Action                                                  |
|------------------------------|---------------------------------------------------------|
| `enter`                      | send the message                                        |
| `ctrl+t`                     | next depth of thinking (mode)                           |
| `ctrl+a`                     | agent mode on / off                                     |
| `ctrl+n`                     | new session                                             |
| `esc`                        | stop the running request / close the model list         |
| `pgup` / `pgdn`, mouse wheel | scroll                                                  |
| `ctrl+c`                     | quit                                                    |

Everything in lists is clickable: models, sessions, running servers, agent approval.

**Deleting sessions.** In `/sessions` press `d` on the selected session: Relay asks "Are you sure?" (*No* is preselected, `esc` goes back to the list). *Yes* deletes the session together with the files the agent saved for it. If it is the open session, a new one starts. A session that is answering right now cannot be deleted: stop it first.

Slash commands: `/help`, `/keys`, `/models`, `/mode` (`/small` `/medium` `/hard` `/max`), `/agent`, `/preset`, `/compare`, `/new`, `/sessions`, `/load`, `/ollama`, `/llamacpp`, `/stop`, `/clear`, `/settings`, `/connections`, `/tools`, `/connectors`, `/mcp`, `/skills`, `/team`, `/agents`, `/thoughts`, `/progress`, `/quit`.

| CLI                           | What it does                                          |
|-------------------------------|-------------------------------------------------------|
| `relay`                       | the terminal interface (the backend starts by itself) |
| `relay keys`                  | page for adding and storing API keys                  |
| `relay status`                | providers, keys, processes, usage                     |
| `relay stop`                  | stop the background backend                           |
| `relay daemon`                | the backend in this terminal (for debugging)           |
| `relay mcp ...`                | manage MCP servers (`add`, `list`, `info`, `validate`, `test`, `remove`, `trust`, `connect`/`disconnect`/`reconnect`, `sdk`) |
| `relay skill ...`              | manage skills (`add`, `list`, `info`, `validate`, `enable`/`disable`, `remove`) |
| `relay start <program>`       | start another program through Relay (see [RELAY.md](RELAY.md)) |
| `relay gateway` / `relay models` | the gateway address, key and models for other programs (see [RELAY.md](RELAY.md)) |
| `relay install` / `uninstall` | add to PATH or remove                                 |
| `relay config [--example]`    | config path, or an example config                     |

Data lives in `~/.config/relay/` (Linux) or `%AppData%\relay\` (Windows): `config.toml`, `keys.json`, `auth/`, `sessions/` (a session file and, next to it, the scratch folder `<id>.tmp/` of its agent), `usage.json`, `token`.

## How it works

```
┌────────────┐   HTTP + SSE    ┌───────────────────────────────────────────────┐
│  relay     │ ◄─────────────► │  relay daemon (same binary, background)       │
│  (TUI)     │   localhost     │  router · agent · processes · MCP · /v1 API   │
└────────────┘                 └───────┬───────────┬───────────┬───────────────┘
  any other client                     │           │           │
  (web, GUI, scripts)              Ollama /     Anthropic    OpenAI-compatible
                                  llama.cpp /   (keys with   (OpenAI, Gemini, Grok,
                                  LM Studio     rotation)    DeepSeek, OpenRouter ...)
```

Relay is a single executable. The interface starts the backend in the background by itself (`relay daemon`). The interface knows nothing about providers; the backend does everything, so any other client can be written against the same API. See [docs/PROTOCOL.md](docs/PROTOCOL.md).

<details>
<summary>Project layout</summary>

```
cmd/relay          the only executable: TUI, daemon, keys, status, stop, install, config
internal/daemon    backend startup (relay daemon)
internal/config    configuration (TOML), provider and model lookup
internal/catalog   finds the models each provider has, cache
internal/keystore  API key storage (keys.json)
internal/provider  openai and anthropic adapters, key rotation
internal/router    the chain of models (chosen, default, fallback), exact choice for the gateway, usage accounting
internal/agent     the agent loop, the context handoff (handoff.go)
internal/tools     agent tools (files, shell, web, MCP)
internal/mcp       MCP: manager for mcp.json, stdio and Streamable HTTP clients, approvals
internal/skills    Agent Skills: SKILL.md parser, manager, installer
internal/builder   the agent's own tools for building MCP servers and skills
internal/ultra     UltraCode team runtime: team, limits, leader tools
internal/oauth     OAuth broker: PKCE, encrypted vault, provider profiles
internal/watch     change detection for mcp.json and skills/
internal/runner    launcher for local processes
internal/session   conversation history, the scratch folder of each session
internal/server    HTTP API, SSE, /v1 gateway, keys page, help page
internal/client    API client, background backend startup
internal/browser   opens URLs in the browser
internal/tui       interface, model list, mascot, themes
tools/sprites      sprite converter
assets/sheets      source sprite sheets
```

</details>

## Security

- The API listens on `127.0.0.1` only, requires a token (`<home>/token`, mode 0600) and checks the `Host` header (DNS rebinding protection). The keys page receives the token from the URL fragment, which is never sent to the server.
- Keys in `keys.json` are stored as plain text (mode 0600); the interface and API show only the last 4 characters.
- The agent is limited to the working folder; writing, shell and MCP always ask for confirmation.
- The shell is not sandboxed.

See [SECURITY.md](SECURITY.md) for the full list of controls and their limits, including the OAuth/Connections threat model.

## The mascot

Five emotions from a sprite sheet, four colour themes. Sprites are built from `assets/sheets/*.png` by `tools/sprites/build.py` (`make sprites`): crisp 44x36 pixels, two pixels per terminal cell (the `▀` character). The rainbow theme is computed from the green sheet at runtime.

| Event                                  | Emotion          |
|----------------------------------------|------------------|
| idle                                   | calm             |
| tool call, key switch                  | noticed          |
| error, approval needed, sudden wake-up | surprise         |
| answer received, mode change, start    | joy              |
| key limit reached, long inactivity     | tired (sleeping) |


### Choosing and adding mascots

Relay keeps its mascots in `<home>/mascots/` (for example `~/.config/relay/mascots/`). On the first start it
writes two base ones there, `claude` (the orange Claude Code mascot) and `linux` (Tux); together with the built-in
`relay` they are the three base mascots. Both blink, and both are drawn on the canvas of the `relay` sprite (44x36
pixels) so the block looks the same. They are ordinary files, so you can edit or delete them, and Relay never overwrites a file you changed. Anything you put into the folder is
picked up within a few seconds, no restart needed.

Choose the mascot on the `/settings` page (each one has a live preview), or in `settings.json`:

```json
{
  "mascot": true,
  "mascot_name": "claude"
}
```

`mascot_name` is `"relay"` (the built-in pixel mascot, the default), the name of a file or folder in the
mascots folder, or a path to a picture or a folder anywhere on the disk (`"~/Pictures/me.png"`).

What a mascot can be:

| In the mascots folder | Result |
|---|---|
| `name.txt` | one picture made of text (ASCII art), painted in the colour of the mode |
| `name.png`, `name.jpg` | one picture, drawn with half-block pixels and shrunk to fit |
| `name.gif` | an animation: every frame of the GIF, with the delays the file asks for |
| `name/` with `1.txt`, `2.txt`, ... (or PNG/JPEG/GIF files) | an animation: the frames are played in natural order (2 before 10) |
| `name/` with `calm`, `joy`, `surprise`, `noticed`, `tired` (a file such as `joy.txt`, or a folder of frames) | a different picture or animation for each mood; a missing mood shows `calm` |
| `name/mascot.json` | optional: `{"name": "My cat", "description": "...", "fps": 4, "frame_ms": {"calm/1.txt": 2600, "calm/2.txt": 150}}` (`frame_ms` sets how long a frame stays, in milliseconds) |

Look at `mascots/claude` and `mascots/linux` after the first start: each is a folder of two pictures (`1.png` eyes open, `2.png` blink) with a `mascot.json` that says how long each stays. To make your own blinking mascot, copy one of them. A
text frame is shown as it is; terminal escape codes are removed. With the `claude` mascot chosen, the small mode is orange instead of green, in the interface and in the launcher (a nod to Claude Code); the other modes keep their colours. The old way (`mascot_art`, the text of a
picture inside `settings.json`) still works while `mascot_name` is `"relay"`.

The block that used to be called "Mascot block" in the settings (`sidebar_sections.mascot`) did the same as
"Mascot" and is gone: an old `settings.json` is brought up to date by itself.

## Notes

### OAuth and remote MCP transport notes

Relay uses Authorization Code with PKCE (`S256`), one-time state, validated loopback callbacks, protected-resource / authorization-server discovery, resource-bound credentials, refresh-token rotation handling and a shared Broker for connected and Builder-generated MCP servers. Relay uses saved local client credentials first, then configured CIMD (when supported), then RFC 7591 Dynamic Client Registration. When neither automatic mechanism is available, the user can enter a Client ID and optional secret in `/connections`; Relay stores them in its encrypted local vault rather than requiring edits to `mcp.json`.

Built-in endpoint profiles are available for GitHub, Google and Microsoft. Slack and Notion are not advertised as built-in profiles in this release because their provider-specific OAuth contracts have not passed Relay's interoperability tests. For Builder-generated connectors, use `http(..., oauth=True)` from the Relay SDK; generated code must not implement its own OAuth flow or embed tokens.

OAuth records use AES-256-GCM with Linux Secret Service integration where available and a private local-key fallback. The Builder process receives only the current access-token handoff file. Connections are managed at `/connections` or `/ui/connections`. Remote MCP uses Streamable HTTP (POST with JSON or SSE responses), including session IDs, protocol-version headers, bearer authorization and session DELETE. Legacy HTTP+SSE and client-initiated GET SSE are not supported. See [docs/OAUTH.md](docs/OAUTH.md) for the exact storage threat model and provider limitations.


### Reliability notes

- Relay validates streamed tool-call arguments before execution. If a provider cuts off a tool call, Relay discards it and asks the model to regenerate valid JSON instead of sending a malformed call back to the provider.
- If a provider connection ends mid-answer, Relay continues from the last complete part instead of silently ending the task. Before any output, ordinary provider fallback can still apply.
- If model discovery temporarily fails because of a timeout, network outage, rate limit or server error, Relay keeps the last successful model list and marks it as stale. An authentication failure or missing API key does not keep offering models from that provider.
- The bundled Claude and Linux/Tux mascot pack files are restored if an installation is incomplete. User edits to existing mascot files are preserved.

## Status

Relay is **0.5.4**, in active development. Interfaces and configuration may change between releases. Security boundaries and limitations are documented in [SECURITY.md](SECURITY.md); release history is in [CHANGELOG.md](CHANGELOG.md).

Relay 0.3.0 added the LFI Core foundation: encrypted local OAuth records, Linux Secret Service integration, explicit OAuth consent, PKCE lifecycle, resource-bound MCP credentials, provider profiles, Connections management, and a shared Builder/MCP Broker. Some platform and provider acceptance gates remain open; see [docs/LFI_CORE.md](docs/LFI_CORE.md) and [ADR-0001](docs/ADR-0001-LFI-CORE.md) for the exact protocol target and decisions. Relay 0.4.x added UltraCode: a user-picked team of models led by the model you chose, with a live activity feed, a persistent plan file and shared budget/token limits; see [docs/ULTRA_CODING.md](docs/ULTRA_CODING.md).

Found a bug or have an idea? Please open an [issue](https://github.com/badlinuxuser/relay/issues).

## License

See [LICENSE](LICENSE).
