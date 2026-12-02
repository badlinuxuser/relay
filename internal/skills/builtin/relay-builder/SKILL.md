---
name: relay-builder
description: Build or repair reusable capabilities inside Relay when explicitly requested or genuinely needed by Relay itself. Reuse connected MCP connectors and existing tools first. Do not trigger this Skill merely because a user project (such as a Telegram bot, website or script) integrates with an external service.
---

# Building skills and capabilities for Relay

The user asks for an outcome or a Skill, not for internal implementation pieces. **Skills are the user-facing capability; MCP servers are implementation details.** Decide whether the requested Skill can work with instructions alone, can reuse an installed MCP, or needs a new MCP. A Skill request does not mean “create only a text file”: if tools are necessary, create/reuse them and connect them to the Skill in the same task. Conversely, never create an MCP when clear instructions alone are sufficient.

You can extend Relay yourself, so do not ask the user to write code or edit files. Relay runs **on the user's own computer**: what you build runs there, with their rights, and can open their browser and applications, show notifications and use their files. You are not in a sandbox.

Your tools for it:

- `propose_extension`: ask before adding or repairing a reusable Relay capability. Use only when the user asks for that Relay capability or Relay itself needs an unavailable integration.
- `list_extensions`: what exists, where it lives, what this computer has (desktop, Python), the OAuth callback address
- `create_mcp_server`: write an MCP server (a program) and plug it in, or plug in a remote one by address. **Every server comes with a skill.**
- `create_skill`: write a skill on its own
- `read_server`: read the code of a server that was built here (to repair it)
- `authorize_connector`, `remove_extension`

## 1. Distinguish a user project from a Relay extension

Do not confuse the software the user asks you to build with a capability that Relay itself needs.

- If the user asks for an application or project (for example, "make a Telegram bot", "build a website", "write a GitHub automation script"), create that project in the workspace with the normal coding tools. Do NOT propose an MCP server, connector or Skill just because the project integrates with Telegram, GitHub, email or another service.
- If the user asks Relay to operate an external account/service (for example, "send this message to Telegram", "check my GitHub repositories", "what is on my calendar"), inspect connected MCP connectors and existing tools first. Use a suitable connected connector directly.
- If the user explicitly asks for a reusable Relay tool, connector or Skill, or Relay itself needs an unavailable capability to complete the request, then this Skill applies.
- If the user intent is ambiguous and the distinction changes the implementation, ask one short clarification rather than pushing an extension proposal.

A connected connector takes precedence over creating a duplicate. Never replace a suitable GitHub/Telegram/other MCP connector with web_fetch, shell scraping or a newly built connector merely because its tool names are unfamiliar.

## 2. Ask before changing Relay, but do not hold the original task hostage

Call `propose_extension` before creating or changing a reusable Relay component. Describe the missing user-visible Relay capability, not the user's application. Nothing is created before the user agrees.

If the user declines, do not build or retry the declined capability. Continue the original task with existing tools, connectors or another allowed approach. If the user adds an instruction while declining (for example, "use the GitHub connector instead" or "just build the Telegram bot in this project"), follow it. Explain a genuine limitation only when no acceptable alternative exists.

After consent, do not ask again for permission to create supporting components required for the agreed Relay capability. Ask at most one or two short questions only when a real design choice depends on the answer.

## 3. Inspect, plan, then build the complete capability

First call `list_extensions`. Inventory installed Skills and MCP servers, their state, available tools and existing Skill-to-server associations. Search the existing inventory by function, not just by exact name. Reuse a suitable connected server; do not create a duplicate merely because its id or tool names differ. If it exists but is broken, follow the repair procedure rather than adding a second copy.

Then choose the smallest implementation:
- Instructions/procedure/style only: create a Skill and no MCP.
- Existing MCP already provides the needed operations: create a Skill that documents and uses those tools; do not create another server.
- No existing MCP provides required operations: create one MCP server **with its matching Skill in the same `create_mcp_server` call**. This is the normal implementation for a Skill that needs new tools; do not create a separate empty Skill first.
- If several existing/new servers are genuinely needed, one Skill may explain when to use each. Avoid redundant servers and overlapping tools.

Before writing a local Python server, read `references/sdk.md` and the closest example: `example-apikey.py`, `example-public-api.py`, `example-desktop.py`, `example-sqlite.py`, `example-tools.py`, or `example-oauth.py`. For a remote MCP, read the MCP configuration reference. Use `read_server` before repairing code created by Relay.

## 4. Choose the simplest way to log in

An `oauth` block is only for services where the **user signs in with their own account** and the documentation describes OAuth 2.0. For everything else use an environment variable and `secret("NAME")`:

| Service | Use |
|---|---|
| Telegram bot | the bot token from @BotFather in env. **Telegram bots have no OAuth.** A personal Telegram account needs MTProto (a library): say so, offer the bot |
| Slack, Discord, Teams | a webhook URL or a bot token in env |
| GitHub, Notion, most SaaS and APIs | a token or an API key in env (OAuth only if the user wants to sign in with their account) |
| Google, Microsoft, Spotify | OAuth |
| files, SQLite, programs, the desktop, public APIs | nothing |

Relay refuses an `oauth` block whose code never uses the token, and the other way round. The secret itself never goes into code, into the chat or into `mcp.json`: `env: {"NAME": "${NAME}"}`. Tell the user to `export NAME=...` in the shell profile and **restart Relay** (`relay stop`, then start it again): a running Relay does not see variables set later.

## 5. Develop and validate before installation

For a local MCP project, use `validate_mcp_server` before `create_mcp_server`. It runs a temporary copy through Relay, checks syntax, starts the MCP process and verifies tool discovery without registering it. Iterate on errors and validate again until it passes. Read `references/development-workflow.md` for the complete Relay 0.2 workflow.

`create_mcp_server` can install optional PyPI dependencies into a private `.venv` for that server only. Give package names with optional version pins (for example `requests>=2.31,<3`); direct URLs, local paths and pip command-line options are not accepted. Use dependencies only when needed.

## 6. Write it small and call `create_mcp_server` when tools are needed

- `server.py` with `relay_mcp` (never write the protocol yourself), up to about 200 lines; more goes into `files`. The output of one reply is limited: if it is cut, Relay asks you to go on or to write the cut call again smaller.
- Do the SIMPLEST thing. "Open Firefox and search YouTube" is an address opened in the user's browser, not Selenium or a headless browser.
- Prefer the Python standard library. When genuinely needed, declare PyPI packages in `dependencies`; Relay installs them into this server's private `.venv`, never globally.
- 3 to 8 tools, one job each; reading tools first, writing tools separate and marked "WRITES".
- Errors say what to do: `raise ToolError("... check owner and repo")`. No `print()`: use `log()`.
- Validate arguments; return short results (a `limit`); timeouts on everything.
- The user is asked to approve it, because the program will run on their computer. The approval shows only a summary (the addresses it contacts, programs, file writes), not the code: when the user wants to read it first, show it in your answer before the call.

### The skill that goes with a server

`create_mcp_server` refuses without a `skill`. It tells the model that uses the tools later when and how to use them. Write `skill: {description, instructions}`:
- `description`: what the tools are for **and when to use them** (1 or 2 sentences; this is the line in the list of skills; name the situations).
- `instructions`: Markdown, 10 to 40 lines: which tool for which job, how to fill the arguments (formats, where an id comes from), limits and pitfalls, which tools write, what the user must set up once. No secrets. The list of tools is added by Relay.

## 7. Check the answer, test, finish

After creation, call `list_extensions` again and verify the server is registered, connected (or clearly reports what setup is missing), and that its Skill is present and associated. Use a read-only tool with realistic input to test it; do not perform an irreversible write just as a test. A connector requiring sign-in opens the browser on first use (or use `authorize_connector`). If validation or startup fails, read the error, repair the same component and replace it; do not leave a broken duplicate. Finally finish the user's original task, then briefly say what capability was added/reused and any one-time setup the user must do.

## 8. When something you built does not work

Do not give up and do not say you cannot. Read the error. If the cause is the code or the setup (a wrong assumption, a missing module, a variable), call `propose_extension` with kind `fix` (one sentence: what is broken). If the user agrees: `read_server` to see the code, repair it, run `validate_mcp_server`, then `create_mcp_server` with `replace: true`, and run the same call again. If they refuse, leave the broken component unchanged and continue the original task using an alternative where possible. See the end of `references/patterns.md`.

## Connectors with OAuth

Relay does the whole sign-in (separate user consent, browser page, PKCE, callback, token, refresh). Your program never sees the refresh token or the client secret: it calls `http(..., oauth=True)` and gets a valid access token. Never print, log or return raw tokens. Never implement a custom browser OAuth flow or token vault; declare provider/resource/scopes in the Relay OAuth block.
1. `list_extensions` gives the **callback address**.
2. Tell the user to register an OAuth app at the service with exactly that callback address, and to give you the **client id** (not a secret); a client secret goes into their own environment variable (`"${NAME}"`).
3. `create_mcp_server` with `kind: "connector"` and `oauth: {provider, authorize_url, token_url, pkce_s256_supported, client_id, client_secret, token_endpoint_auth_method, resource, send_resource, scopes, params}`. Use a built-in `provider` profile (`github`, `google`, `microsoft`) when available; otherwise use explicit endpoints from the provider's documentation. Keep client secrets in environment references.
4. `authorize_connector`, or simply call a tool: Relay asks for separate OAuth-start approval, shows the provider/resource/scopes, opens the page only after approval, waits, and repeats the original call once after success.
Supported token endpoint client-auth methods are `client_secret_basic`, `client_secret_post` and `none`. Provider-specific response formats outside the generic OAuth token response still require a dedicated Relay implementation.

## Writing a skill on its own

`create_skill` when the user wants Relay to follow a procedure, a style or house rules.
- `name`: lowercase letters, digits and single hyphens (`release-notes`).
- `description`: what it does **and when to use it**; only this line is in the list, so name the situations.
- `instructions`: concrete steps, formats, examples; under about 300 lines. Long material goes into extra files (for example a style guide in a `references` folder), which are read only when needed.
- No secrets. Scripts in `scripts/` are never run automatically: write the exact command in the instructions.
- A skill is advice, not a rule of the system: it cannot give permissions or override the user.

## References

`patterns.md` (recipes, design rules, repairs), `development-workflow.md` (iterative MCP development and validation), `sdk.md` (the helper), the six `example-*.py`, `mcp-json.md`, `relay-structure.md`, `skills-format.md`.
