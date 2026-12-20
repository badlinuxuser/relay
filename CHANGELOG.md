# Changelog

## Unreleased — Context kept across internal sessions, deleting sessions with `d`

- **A conversation that grows too big for the model no longer loses its beginning.** Relay saves the whole earlier transcript to the session's scratch folder (`<home>/sessions/<id>.tmp/context/segment-NNN.md`), asks the model for a summary, and starts a new *internal* session from that summary plus the newest messages. The user still sees one session with its whole history; the model gets the summary and may read the saved transcript with `scratch_read`. If the model cannot write the summary, Relay writes a plain digest itself.
- **Each session has a scratch folder for the agent** (`scratch_list`, `scratch_read`, `scratch_write`, `scratch_edit`: outside the workspace, no approval, one folder per session). Deleting a session — from `/sessions`, the settings page, or "delete all" — deletes the folder too.
- **Settings → Context:** switch the automatic change on or off, and choose *Auto* (about 60% of the model's window) or a set size in tokens (4000–2000000, never above a window that is known). The window is the model's `context` from `config.toml`, or what the provider itself reports: when a provider refuses a request as too long, Relay reads the limit from the error, remembers it for that model, saves the context and repeats the request instead of showing the error. With the switch off the old behaviour stays (old tool results shortened, oldest messages left out).
- **OpenCode Zen and Go are shown together.** They stay two providers (their own addresses and model lists), but `opencode-go` now has `card = "opencode"`: the keys page has one *opencode* card (the key is entered there; before, the key field ended up on the opencode-go card) with the number of models of both, and `/models` lists them in one group *opencode*, the Go models marked `go`. Model ids (`opencode-go/...`) and routing are unchanged. An older `config.toml` gets the same grouping without any edit.
- **`/sessions`: `d` deletes the selected session** after a question (*No* is preselected; backing out returns to the list). Deleting the open session starts a new one.

## 0.5.4 — Failures that pass by themselves, complete model lists, OpenCode provider

### Errors, retries and switching models

- **A 503 from Gemini ("This model is currently experiencing high demand") is no longer the end of the request.** Only limits, billing and authorisation counted as failures worth another try; a `500`, `502`, `503`, `504`, `529`, a timeout or a broken connection ended the request with the raw JSON of the error. Such failures are now *transient*: the same model is asked again after 1, 2 and 4 seconds (or the `Retry-After` / `retryDelay` the provider sent, up to 20 s), each pause announced in the chat; nothing is retried once part of the answer was shown (it would be repeated). Gemini's `[{"error": ...}]` bodies are read like the others, so the message is readable.
- **A limit on one provider no longer leaves nothing to send a request to.** After the models of the chosen provider the router now offers the rest of the `default_model` / `fallback` chain (other providers), skipping providers without a key or resting; every switch still asks first. Before, a Gemini quota error meant every request failed until the cooldown ended, because only the same provider's models were ever tried.
- A rate-limited key rests for as long as the provider says instead of a fixed two minutes; a daily quota rests half an hour. Errors that come inside a `200` stream keep their real status.

### Thinking per mode

- Four distinct levels: `small` low, `medium` medium, `hard` high, `maximum` **xhigh** (it was `high`, the same as `hard`). A model that refuses `xhigh` is asked for `high` and remembered; one with no reasoning setting is asked without it. Optional `temperature` per mode in `[modes.*]`; a model that refuses a temperature is asked again without it once.

### Model lists (OpenCode, pickers)

- A small break of the connection no longer drops half of the providers: a provider is asked again up to three times inside one pass (timeout 10 s), a failed provider is asked again after 5 seconds (and only it, the others are kept), and the last lists are kept on disk (`catalog-cache.json`) so that after a restart a provider that cannot be reached at that moment keeps the models it had.
- Failures that do not pass (no key, 401, 403, 400, 404) are told apart from those that do (timeouts, cut answers, 408, 429, 5xx) by what they are, not by a list of phrases.
- `relay start` takes the list with `/v1/models?complete=1`: the gateway waits up to ten seconds for a list without holes. OpenCode reads its model list once, at its start, and has no discovery of its own (that is a separate plugin); a list with holes at that moment stayed with it until the next launch.
- New providers `opencode` (OpenCode Zen, `https://opencode.ai/zen/v1`, key from opencode.ai/auth or `OPENCODE_API_KEY`) and `opencode-go` (the subscription, `https://opencode.ai/zen/go/v1`, same key). Zen's Claude, GPT and Gemini models use other endpoints; use their makers' providers for those.

### Agent

- The agent answers in the language of the user. The instructions are in English and models followed them instead of the person; a rule that goes last in the system prompt now says to reply in the language of the latest message, whatever the tools and files are in.

## 0.5.3 — OpenCode model catalogue recovery

- OpenCode's Relay provider now uses the current `providers` / `package` / `settings` configuration shape and enables OpenAI-format live model discovery from Relay's `/v1/models` endpoint. The startup model snapshot remains as a compatibility fallback, while discovery can refresh the catalogue after a provider outage or when an OpenCode server stays running across a catalogue change.
- Model entries use OpenCode's current `capabilities.tools` field, so tool support is declared using the current model schema.
- Added regression coverage for a 444-model OpenRouter-style catalogue, nested provider/model IDs, live discovery, and replacement of inherited environment values.


## 0.5.3 — post-build and launcher integration corrections

- The background daemon now records a SHA-256 fingerprint of the executable that started it. A rebuilt binary with the same `0.5.3` version is detected and replaces the older daemon on the next `relay` command; this is important for same-version `make install` workflows and newly embedded mascot packs.
- OpenCode launch now replaces inherited Relay/OpenCode environment entries instead of appending duplicate keys, preventing stale shell values from overriding the generated gateway configuration.
- Added regression coverage for executable fingerprints and OpenCode environment de-duplication.


## 0.5.3 — Working Claude Code and Codex launchers, mascot packs, current config

### Reliability fixes

- Incomplete streamed tool arguments are now validated before execution and before being added to conversation history. If a provider closes a stream mid-call without a `length` finish reason, Relay discards the malformed call and asks the model to regenerate it. This prevents follow-up OpenAI/OpenRouter requests from failing with `EOF while parsing an object`.
- If an OpenAI-compatible or Anthropic stream closes before a terminal event, Relay no longer treats a partial answer as complete. It asks the model to continue from the last complete part; a connection failure before any output remains eligible for normal provider fallback.
- A temporary model-listing outage (network timeout, connection failure, HTTP 429 or 5xx) no longer empties the available model catalogue. Relay keeps the last successful list and marks that provider result as stale. Missing credentials and authorization failures do not reuse stale models.
- Missing files from bundled mascot packs are restored on startup even if an older seed manifest recorded them. This repairs partial installs and stale manifests that otherwise could permanently hide the Linux/Tux mascot. User-edited mascot files are still preserved.


### Launchers and the gateway

- **Claude Code no longer sees a blind "502 Bad Gateway".** A request that the provider refuses (a bad parameter, a prompt that does not fit, "no endpoints found that support tool use", ...) now reaches the client as a `400` carrying the provider's own words, instead of a `502` that Claude Code retried ten times without showing the reason. Real provider outages stay `502`; rate limits stay `429`.
- Provider error bodies are read for their message (OpenAI, OpenRouter with the upstream provider's text, Ollama), not forwarded as raw JSON. An error that arrives *inside* a stream with `200 OK` (OpenRouter's way of saying 429/402/502) keeps its real status, so rate limits and key rotation work for it.
- A model with a smaller window than the `max_tokens` Claude Code asks for (32000+) is asked once more with `max_tokens` 8192 instead of failing. `$schema` is removed from tool parameters, which several providers reject.
- Failed gateway requests are written to `relayd.log` (endpoint, model, status, reason).
- Programs started by `relay start` get `NO_PROXY=127.0.0.1,localhost,::1`: with `HTTP_PROXY` set, a proxy was asked to reach the local gateway and answered 502 itself.
- **Codex:** `/v1/responses` now really streams (text and reasoning are sent as the model writes; before, the whole answer was held back until the model finished, so a slow local model looked like a request that never left). Codex's history items that only OpenAI understands (earlier `reasoning`, `web_search_call`, ...) are skipped instead of failing the second turn. All system/developer messages are merged into one leading system message (Qwen, Llama, Gemma templates refuse the others). A failure after the stream has started is sent as `response.failed`.
- **Codex has Relay's model picker** (`relay start codex`), the same as Claude Code's. Codex's own `/model` list is OpenAI's catalogue; choosing `gpt-5.5` there gave the 404 in the screenshot. The 404 now says to choose the model in Relay's picker. Use `--model <id>` to skip the picker.
- The picker is redone in Relay's style (green accent, quiet full-width highlight, search-as-you-type, mouse) and **centred on the screen** instead of pressed to the corner; it follows the window size. Claude Code's four role pickers show the step (1/4) and start on the previous choice. The colours follow the interface: the frame, the marker and the highlight of the chosen row (a tint of the accent, no longer grey) take the colour of the mode of new sessions (`default_mode`: green, purple, red, blue). The same goes for the chosen row in the lists of the interface itself (`/models` and the other pickers, the answer buttons, the agent's questions): it was grey in every mode, it is now a tint of the mode's accent.
- Fixed `relay start`'s error text for an unknown role model (a literal `\n` was printed).

### Mascots

- New `mascots` folder in the Relay folder. Relay writes the base mascots there: `claude` (the orange Claude Code mascot) and `linux` (Tux), both pixel pictures on the 44x36 canvas of the built-in `relay` sprite with a blink animation; with the built-in `relay` they are the three base mascots. Seeding never overwrites your edits, and picks up new files and folders within a few seconds.
- Mascots can be text art (`.txt`), pictures (`.png`, `.jpg`, drawn with half-block pixels, shrunk to fit), animated GIFs, folders of frames, and a picture or folder of frames per mood; `mascot.json` sets the name, fps and the time of each frame. See the README.
- `mascot_name` in `settings.json` selects one (by name, or by a path to a file or folder). The `/settings` page has a mascot picker with live previews. It replaces the duplicate "Mascot block" switch (`sidebar_sections.mascot`), which is removed; old files are migrated, and the new keys are written into the file so they can be edited.

- With the `claude` mascot chosen, the small mode is orange (interface and launcher). The mascot picture is drawn up to 44 columns wide, like the `relay` sprite.

### Config

- `config.toml` written by 0.4.x (modes that list models) is rewritten in the current form once, keeping providers, models, processes, MCP servers, presets and limits; the lists of models become `default_model` and `fallback`. The old file is kept as `config.toml.bak-<time>`. A file of the current form is never touched.
- `config.example.toml` next to `config.toml` is refreshed on every start: the current documented example. The header of the example says where the interface preferences live.

### Verification status

- The reliability fixes add regression tests for truncated tool-call arguments, transient provider listing failures and restoration of bundled mascot frames. `gofmt` and the repository's brace-balance and duplicate-declaration checks pass. Full Go tests/build remain unverified in this environment because Go 1.24.2 and Go modules cannot be downloaded; run `go build ./... && go test ./...` locally.

## 0.5.2 — TUI refinement, MCP diagnostics, launcher documentation

- Refined selection lists with a quiet, full-width active-row highlight inspired by modern terminal UIs.
- Added a compact launcher startup banner with the Relay ASCII mark, selected launcher, usable provider count, model count and local gateway address.
- Reduced the visual weight of the post-answer actions; the UltraCode action is now a compact label instead of a large animated wordmark.
- Reworked approval copy to read as a neutral confirmation request rather than an error state. Decline and skip results are returned to the model as normal tool results, so the task can continue without a red error marker.
- Added the `ask_user` agent tool for structured clarification: 2-6 selectable answers, optional custom answer, and skip. Questions use the same keyboard/mouse list interaction as other Relay choices.
- Added optional static ASCII mascot art through `settings.json` (`mascot_art`). Empty value keeps the animated built-in mascot. Added ready-to-copy Relay, Claude, Codex and Linux art files under `assets/logos/`.
- `relay mcp test <id>` now uses Relay's existing OAuth sign-in flow when a remote MCP responds with an authorization challenge, then retries the MCP handshake once.
- Added temporary API-key testing for HTTP MCP servers: `relay mcp test <id> --api-key-stdin [--api-key-header Authorization]` (reads the key from stdin; avoids shell history and does not save it). The supplied key is used only for that test and is not saved.
- Split launcher documentation into `RELAY.md`; the main README now focuses on Relay as a local-first AI workstation, installation, core capabilities, protocols and security.
- Refreshed README badges, added launcher badges and a screenshot placeholder.
- Removed the obsolete `PROJECT.md`; release history and current user-facing capabilities are documented in README and CHANGELOG.
- Added a searchable Relay model picker before Claude Code starts. It lets the user fill Default, Opus, Sonnet and Haiku from the full gateway catalogue; `--model` still maps one model to all four roles, and individual role flags support scripted setups.
- Added the OpenAI Responses API gateway endpoint (`POST /v1/responses`) for Codex CLI text and function-calling flows, including streaming completion events.
- Added `relay start codex`, which supplies a temporary Codex provider configuration through CLI overrides and routes it to the local Responses endpoint without editing the user's Codex config.

### Verification status

- `gofmt` completed.
- `go test ./...` could not run: the environment has Go 1.23.2, while the project requires Go 1.24.2; toolchain and module downloads are blocked by network access. No successful full build is claimed.

## 0.5.1 — Unified launcher start and model selection

- Added `relay start --list` to show known launchers, installation status and the models exposed by the local gateway.
- Unified supported launchers under `relay start`: OpenCode, Claude Code, Aider and OpenClaw. OpenClaw remains configured once with `relay start openclaw --configure`, then starts with `relay start openclaw`; `relay gateway` remains the separate manual-connection helper.
- Added Relay-side `--model <id>` selection for Claude Code and OpenCode, validating the ID against `GET /v1/models`. OpenCode receives the selected model as its default; Claude Code maps the selected model to all four role environment variables. Aider continues to accept its own `--model` option after the launcher name.
- Clarified that Claude Code's four entries (Default, Opus, Sonnet, Haiku) are role slots, not a dynamic list of all gateway models. Any Relay model can be selected before launch with `relay start claude --model <id>`. Claude Code's own CLI arguments go after `--`.
- Added parser and configuration regression tests for model selection and `--list`.
- Verification: `gofmt` completed. Go build/tests could not run in this environment because Go 1.24.2 toolchain download is blocked; `go.mod` requires Go 1.24.2.


## 0.5.0 — Relay as a bridge to your models; modes are the depth of thinking

**Changed (read this when upgrading).** A mode used to be a chain of models; it is now **how deeply the model thinks**. The model is chosen separately, and programs other than Relay's own interface see only models.

- **Modes (`small`, `medium`, `hard`, `maximum`) are the depth of thinking.** A mode sets the reasoning level asked from the provider (`reasoning_effort`: low, medium, high, high), a short instruction about the depth added to the system prompt (small: direct and brief; hard: careful and checked; maximum: thorough and verified; medium: none, the model's own balance) and the budget of steps of the agent (`max_steps`). A model that does not accept `reasoning_effort` is asked again once without it and remembered. Anthropic models get the instruction and the budget, not the API setting (thinking blocks with signatures are not kept). Ultra-Coding works like `maximum`.
- **Models are chosen on their own.** New `default_model` and `fallback` in `config.toml`; `/models` still picks a model for a session, and `auto` there means the default model and then the fallback list. `[modes.*] models = [...]` of 0.4.x files still works: the chain of the default mode becomes `default_model` and `fallback`. `tier` of a model is not used any more. The example config is rewritten (default depth `medium`, no model chains in `[modes.*]`); an existing `config.toml` is never rewritten.
- **The gateway is a bridge, not a router.** `GET /v1/models` lists only real models that can be used now (a provider with a key or without need of one, and a model it really has), the default model first, with `context_length` when known. The names `relay-auto`, `relay-small`, `relay-medium`, `relay-hard`, `relay-maximum`, `auto` and the mapping of Claude names to modes are gone. A request goes to the model it names and to no other: no fallback to another model, `404 model_not_found` for an unknown name, an empty name means `default_model`. `reasoning_effort` of a client is passed on; Relay sets no depth of its own for a program. `relay/<model>` is accepted too. `GET /v1/models/{id}`.
- **Gateway protocols and tools.** OpenAI (`/v1/chat/completions`) and Anthropic Messages (`/v1/messages`, `/v1/messages/count_tokens`), both streamed and with tools. The gateway passes `tools`, `tool_calls`, `tool` and `tool_use`/`tool_result` and returns the model's tool calls (also streamed, also with no text) but never runs a tool. The stream starts with the headers and a role event; errors use the format of the protocol with sensible statuses (401 only for the Relay token). The key is also accepted in `x-api-key` and `api-key`; browser clients get CORS answers.
- **`relay start <command>` runs any program** with the gateway address and key in the standard OpenAI and Anthropic environment variables. Presets: `opencode` (the provider `relay` with every model in `OPENCODE_CONFIG_CONTENT`; OpenCode's own files and default model are not touched), `openclaw` (`--configure` adds only `models.providers.relay`, keeps every other setting, saves a copy first, never rewrites a config with comments), `aider` (`--model openai/<model>`), `claude` (Claude Code, experimental: the chosen model for every kind of request). Missing program, no model, broken config and missing `--configure` give a clear message.
- New `relay gateway [client]` (address, key, models and the setup for 10 programs: OpenCode, OpenClaw, Aider, Claude Code, Continue, Cline, Roo Code, Zed, Open WebUI, LibreChat; `--token`, `--env`) and `relay models`. `relay status` shows the default model, the fallback and, for each mode, its reasoning level and step budget.
- **Honest count:** 10 programs with a described setup, none checked against a real installation. Codex CLI (Responses API), Ollama-protocol-only clients, Gemini CLI, GitHub Copilot and cloud-based editors (Cursor) are not supported.
- **Fix:** a provider with no keys (a local Ollama, llama.cpp, LM Studio) was never asked, and a provider that needs a key and has none did not report "no key": the key loop ran zero times. It now runs once.
- Answers and the model's thoughts are drawn as Markdown (headings, lists, bold, italic, strikethrough, inline code, code blocks, quotes, links, rules), wrapped by terminal cell width, written without regular expressions.
- In a long message in the input box, up and down move the cursor between the wrapped lines; on the first or last line they go on to the history of commands when a message from the history is on the line.
- Side panel: the blocks (mascot, overview, processes, extensions) are switched on and off independently on the settings page; the mascot switch hides its picture, mood and caption.
- `relay help start` printed literal `\n`; the help of `start` is one text now, shared with `relay start --help`, README and both help pages.
- Tests: `tea.KeyMsg{S: ...}` in the old TUI tests did not exist in bubbletea 1.3 and is replaced by a helper. New tests for the modes, the router, the gateway (both protocols), the launchers, Markdown and the input.
- **Not verified:** this version was prepared without a Go toolchain: `go build`, `go vet`, `gofmt` and `go test` were not run, and no program from the table was started against it. Run `gofmt -l .`, `go vet ./...` and `go test ./...` first.

## 0.4.7 — UltraCode UI attribution and live usage

- Narrow extension proposals to actual Relay capabilities: building a Telegram bot, website, local script or other user project no longer triggers an unsolicited MCP/Skill proposal just because it uses an external service.
- Prefer an already connected MCP connector for service operations; do not substitute a new connector or web fetch when a suitable integration is available.
- Add an approval action, `Deny + add instruction` (`i`), so the user can decline a proposed tool/action and immediately tell the active model what to do instead without cancelling the request.
- A declined action remains unexecuted; the added instruction is returned to the model as the tool result so it can continue using an allowed alternative.

- Rename the UltraCode sidebar identity from `model` to `lead`, and replace `agent on` with `team N models` (including the leader in the count).
- Forward the Team Leader's actual routed-model, usage and context events to the UI.
- Stream worker token usage as soon as each worker Agent receives provider usage, instead of waiting until the whole delegated task completes.
- Keep per-worker model attribution on activity and thinking entries; worker thoughts are no longer attributed to the Team Leader.
- Track the most recent prompt-context size from both the leader and workers. Session totals include leader and team usage exactly once.

## 0.4.6 — UltraCode failure causes and animation

- Preserve the exact error returned by an aborting tool and surface it in the final UltraCode stop message instead of reporting a generic cancellation.
- Keep same-task PLAN.md retries/continuations in the existing task section rather than appending a duplicate plan section.
- Increase the UltraCode header label's palette animation speed so the flowing gradient is visible during short sessions.

## 0.4.5 — Live activity, non-critical retries, model search

- Ultra-Coding now shows the Team Leader's own work (reading or editing files, running a command, ...) live, as a `WORKING` activity line, instead of staying silent between delegations. `team_roster` checks are still not shown; they carry nothing worth reading.
- A member call that fails on a plain connection problem or a provider hiccup ("overloaded") is retried automatically with the same member, with a short backoff (`RETRY` activity line), instead of immediately ending the request. A rate limit, a missing key, a billing problem or an auth failure is never retried — those still stop the whole request at once, as before. New `[ultra]` options: `max_retries` (default 2) and `retry_backoff_seconds` (default 2).
- The Ultra-Coding model-selection list (`/team`) can now be filtered by typing, the same way `/models` works; esc or choosing a model clears the search text.
- The `ultracode` label in the header now animates its colour gradient (it used to be a fixed rainbow per letter, with no movement over time).

## 0.4.x — Ultra-Coding refinements (between 0.4.1 and 0.4.5; shipped, not separately version-tagged)

- Ultra palette now transitions through the Small/Medium/Hard colours: green → purple → red → green; Maximum's rainbow is excluded.
- The public mode command is `/mode ultracode` (the old `/mode ultra` remains an alias; internal/API mode id stays `ultra`).
- Strengthened leader instructions: direct user address to the leader means the whole team is being addressed, not a request for solo execution.
- Ultra-Coding now streams the Team Leader's reasoning as separate `thinking` events only when the global **Show thoughts** setting is enabled (`/thoughts on|off`). Team stages and model calls remain visible regardless of that setting.
- The leader's thoughts retain their own dimmed visual block and model label; they are not merged into the final answer or activity events.
- `PLAN.md` is now persistent across UltraCode requests. Existing content is preserved, each new task receives a separate section, and execution events append to the current log instead of replacing the project plan.
- The leader prompt now requires reading the existing plan first, reusing relevant work, and updating an existing task section for retries/continuations rather than repeating the plan.

## 0.4.1 — Ultra-Coding leadership and quiet execution

### Team Leader behaviour

- The Team Leader is explicitly limited to planning, assigning work, reviewing member answers, resolving contradictions and assembling the final result. It must not impersonate a member or recreate a missing deliverable.
- Ultra-Coding no longer streams leader drafts, internal plans, thinking, tool narration, member transcripts or intermediate coordination. Only required approvals/authentication events and the final integrated answer (or a concise stop notice) are shown. Persisted session history is compacted to the user task and final answer/stop notice, so internal traces do not reappear when a session is reopened.
- A member API failure, timeout, empty answer, unavailable member, or explicit `UNABLE:` response stops the entire request. Parallel calls cancel outstanding siblings where possible. The leader cannot silently retry, reassign, reduce the team or finish the missing work itself.
- Team-tool errors now abort the agent loop instead of being returned as ordinary tool feedback that invites the leader to try another route.
- User-editable leader prompts remain supported, but immutable execution guardrails are appended after them so older/custom prompt files cannot override fail-fast behaviour. The built-in Ultra skill and help pages were updated.

### Visual behaviour

- Removed the BOOM particle overlay and activation mascot reaction. Ultra now uses a stable palette and the existing smooth theme cross-fade only.

### Verification

- Go formatting completed. Full Go tests/build could not be run in this environment: the project requires Go 1.24.2, while only Go 1.23.2 is installed and network access prevents downloading the required toolchain and modules. Run `go test ./...` and `go build ./...` with Go 1.24.2 before release.

## 0.4.0 — Ultra-Coding with buttons, two buttons under answers, BOOM

### Ultra-Coding (`/mode ultracode`, `/team`, the ULTRA-CODE button)

- A mode of the agent in which the model the user chose (the Team Leader) works with a team of 2 to 8 further models (the leader is not counted: 2 means the leader and 2 more models) that **the user chooses**. Relay does no analysis and suggests no models: there is no usage statistics code, no ranking, no roles chosen by Relay.
- Everything is chosen with buttons, the lists of the `/models` kind: the warning about tokens and money (**Agree** / **Cancel**), the number of members (2 to the number that the usable models can fill), and one list per place in the team (usable models with provider and cost class: free / paid / price unknown, never guessed; the leader and the chosen ones are not offered). Esc in any list stops the flow and nothing is changed. The backend is asked once, at the end, with the finished team (`settings`: `mode`, `confirm_ultra`, `agent`, `team`); it checks everything again (agent, confirmation, 2..8 members besides the leader, models exist and are usable, no duplicates, not the leader). The team is saved with the session; `/team` chooses it again.
- After that every message is a task for the team. The leader gets `team_roster`, `team_delegate` and `team_delegate_parallel` (the leader names a `role` for each task). Members get one task and the context the leader chose, answer in text and have no tools. One budget for the team (`[ultra]`: `max_team` up to 8, delegations, parallel calls, tokens, known spend, time); members that fail twice or hit a limit go down; Esc stops outstanding calls; the result ends with a status and the usage of the team.
- BOOM: when the mode is switched on a burst of particles in the colours of the mode name flies out of the middle of the feed, with the words B O O M ! and ULTRA-CODING; when it is switched off the burst flies in. Static with `RELAY_REDUCED_MOTION=1` or `NO_MOTION=1`.
- New: `internal/ultra` (team runtime and tools), `server/ultra.go`, `GET /api/sessions/{id}/ultra`, events `notice` kind `team` and `team_usage`, `settings` fields `confirm_ultra` and `team`, TUI `ultraflow.go`, `boom.go`.

### The leader has to use the team; who did what

- A leader that tries to give its final answer without giving any work to a member is sent back with an internal reminder (`agent.BeforeFinish`, at most twice); a leader that never uses the team gets the status "Partially completed". The leader prompt now says that using the team is required, with ideas for what to give.
- In Ultra-Coding every thought and tool call of the leader is labelled with its model in the feed (`thinking · model`, `⚙ tool · model`), and the answers of members are shown as `Answer of model: preview` lines.

### Buttons under the answers (ordinary chat)

- Two buttons as a list of two rows (one under the other) at the end of the feed, right under the latest answer, with no frame and no fill (they stay after use, also with the agent on): **Writing the tools or skills** and the rainbow **ULTRA-CODE**. Choose with ↓ / ↑ (↓ starts the choice, ↑ with nothing chosen is still the input history), enter to press, esc to let go (only while the input line is empty), click a row, or alt+1 / alt+2. Both switch the agent on. The first sends a request that is answered **without tools for that one turn** (`ask_only` in the message request), so the model asks first what the tool or skill should do. The second starts the Ultra-Coding flow above (no request is sent). Not shown in Ultra-Coding, while an answer is written or while a list is open. The setting `suggestions` (Settings page: "Buttons under the answers", default on) turns them off.
- The model-generated suggestions of the first 0.4.0 draft are gone.

### Skills and prompts as files; no tools as files

- On first start Relay writes the base skills (`skills/`: `relay-builder`, `ultra-coding`) and the prompts of Ultra-Coding (`prompts/ultra-leader.md`, `prompts/ultra-member.md`) to the Relay folder. A changed file is never overwritten; an unchanged one is updated by newer versions; a deleted one is not made again (`seed.json`).
- No tools are written as files any more. Example tools and the suggestions prompt written by an earlier test build are removed if the user did not change them. The optional loader for `tools/*.json` stays (docs/FILE_TOOLS.md); Relay creates nothing there.

### Other

- Version 0.4.0. `[ultra]` in config.toml; `ultra` is a mode for validation but not in `ctrl+t`.

### Verification limitations

No Go toolchain was available: nothing here was compiled and no Go test was run (the page scripts were checked with Node). Run `go build ./... && go test ./...` first.

## 0.3.1 — OAuth setup, permissions, Ollama cloud, llama serve, Russian pages

### OAuth setup usability

- Allow OAuth MCP entries to load without a Client ID or DCR endpoint; surface `needs_setup` instead of rejecting the MCP configuration.
- Add Connections UI client-setup form and `POST /api/connections/{id}/client`.
- Store Client ID, optional Client Secret and token endpoint auth method in the encrypted OAuth vault; vault credentials override mcp.json and secrets are never returned.
- Add explicit `oauth.cimd_url` support and use it as `client_id` when CIMD is supported; retain DCR fallback.
- Add regression tests for late client setup and CIMD client selection.
- GitHub device authorization (RFC 8628) and a hosted shared CIMD document remain outstanding; GitHub still requires a registered OAuth client in this build.

### Permissions

- "Always allow in this session" works for every tool again (shell, write_file, edit_file, MCP tools, `create_mcp_server`, `validate_mcp_server`, `create_skill`, `propose_extension`, `remove_extension`). It is remembered per tool name until the session ends. `oauth_connect` is still asked every time. SECURITY.md and docs updated; the approval option for MCP tools reads "Always allow this tool in this session".

### Connections and scopes

- A "Client & scopes" button opens the setup form for any connection, and a Scopes field was added. Scopes are kept in the encrypted vault (`user_scopes`), replace `oauth.scopes` from mcp.json at the next sign-in, and can be saved without re-entering the Client ID.
- The GitHub profile note explains that a token without scopes only reads the profile.
- An HTTP 403 about scopes from an MCP server now tells the model not to retry and to ask the user to add scopes in /connections.
- `/connections` is listed in the input-line command hints.

### Keys page

- Ollama cloud has its own card (group "Other services"); local Ollama is in "On this computer" and needs no key. Keys keep being stored under `ollama` (`key_from`), so old keys and scripts work; the API accepts both `ollama` and `ollama-cloud`.

### llama.cpp

- The default command is `llama serve` (`command = "llama"`, `args = ["serve", "--port", "8080"]`). A configured `llama-server` is used if it exists; if neither `llama-server` nor `llama` with `serve` is found the error says what was tried. The old binary gets the arguments without `serve`.
- `/llamacpp` (and the model field on the keys page) understands: a file, a folder of .gguf files (main or first shard, `mmproj` skipped), `org/repo[:quant]`, `hf.co/...`, `hf://...`, a huggingface.co page address, a link (a "blob" link becomes "resolve"), and flags after the model (`model.gguf -c 8192`).

### Web interface

- The help, keys, connections and settings pages have an EN / RU switch (cookie `relay_lang`, which holds only the language). Help exists in two files (`help.html`, `help.ru.html`); the server picks by `?lang=`, cookie or Accept-Language. Text written by the backend (the sign-in consent) stays English.
- The help page was updated with all of the above.

### Verification limitations

No Go toolchain was available when these changes were made: they were not compiled and the Go tests were not run (the page scripts were syntax-checked with Node). Run `go build ./... && go test ./...` first.

## 0.3.0 — LFI Core implementation

- Added AES-256-GCM encryption for OAuth records, Linux Secret Service key storage when available, and a private local-key fallback with transparent migration of legacy records.
- Added explicit, validated OAuth lifecycle states; one-time callback consumption; separate OAuth-start approval before client registration/browser launch; cancellation and expiry handling. Remote discovery must advertise PKCE S256; custom static providers require an explicit PKCE-S256 declaration, and built-in profiles document support.
- Bound stored credentials to their resource indicator before attaching bearer tokens to MCP HTTP requests.
- Added resolver-aware direct OAuth endpoint dialing, private/non-routable DNS answer rejection and redirect refusal.
- Builder SDK migration: connectors must use `http(..., oauth=True)` and declare `oauth.resource`; the legacy raw-token helper no longer returns token material.
- Added the Builder SDK resource-bound HTTP client: OAuth requests are restricted to the configured resource origin/path, DNS answers are validated and pinned, redirects are refused, and generated source cannot read or manually forward raw tokens.
- Added built-in endpoint profiles for GitHub, Google and Microsoft; token endpoint authentication (`client_secret_basic`, `client_secret_post`, `none`) with metadata/DCR negotiation; optional HTTPS userinfo account labels; provider revocation where an RFC 7009 endpoint is available.
- Distinguished provider-supported scopes from explicitly requested scopes (supported scopes are never automatically requested); HTTP MCP always sends canonical RFC 8707 `resource` in authorization and token requests per MCP 2025-06-18, while Builder stdio uses an explicit provider-specific opt-in.
- Added redacted Connections API and `/ui/connections` with provider/resource/scope consent, sign-in, reconnect, disconnect, revoke and forget actions.
- Added Builder source checks for common hard-coded credentials and custom OAuth implementations; constrained stdio auth-marker handling to explicitly OAuth-configured servers.
- Fixed a race where `Reload()` could start an unapproved stdio process while `Trust()` was being requested.
- Added tests for vault encryption/tampering/migration, lifecycle transitions, resource binding, provider profiles, userinfo, and MCP authorization behavior.
- Recorded the exact MCP `2025-06-18` authorization target and legacy `2025-03-26` transport compatibility in ADR-0001; later `2025-11-25`/`2026-07-28` revisions are not claimed.
- Updated README, PROJECT, protocol, extension, OAuth, transport and release documentation.

### Verification limitations

The execution environment provides Go 1.23.2 while `go.mod` requires Go 1.24.2, and cannot download Go modules/toolchains. The isolated OAuth and MCP/OAuth packages passed `go test -race` under Go 1.23.2. The complete repository test suite, `go vet`, cross-platform builds and real-provider/browser acceptance tests remain unverified. Native macOS Keychain and Windows Credential Manager adapters, key rotation, hosted project-wide CIMD document, GitHub device flow, and Slack/Notion provider-specific flows are not implemented.
