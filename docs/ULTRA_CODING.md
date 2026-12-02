# Ultra-Coding (Relay 0.4.7)

A team of models, one mission. The model you chose leads; other models help; **you** choose them, with buttons; the budget is shared.

## Switch on\n\nThe command name is `ultracode`; the internal session/API mode remains `ultra` for compatibility.

Three ways that do the same: `/mode ultracode`, the **ULTRA-CODE** button under an answer of the ordinary chat, and `/team` (to choose the team again while the mode is on). Every step is a list of buttons, like `/models`: `↑` `↓` `enter`, or click a row. `esc` in any list stops the flow and nothing is changed.

1. **The warning** about tokens and money: buttons **Agree** and **Cancel**. If the agent is off it is switched on when the team is ready.
2. **How many models help the leader**: buttons from 2 to 8. The leader is not counted: 2 means the leader and 2 more models. The list ends at the number that your usable models can fill.
3. **Each model**: one list per place in the team, with the provider and the cost (free = runs on this computer, paid = a price is known, price unknown). The leader and the models already chosen are not offered. Relay does not rank or suggest anything. Type to filter the list, the same way `/models` works; `esc` or picking a model clears what you typed.
4. **Colour transition.** The previous theme smoothly blends into the stable Ultra palette. There is no burst, mascot reaction, or continuously shifting Ultra background.
5. You say what to do. Every message in this mode is a task for the team.

The backend is asked once, at the end, and checks it all: the agent, the confirmation, the number of members (2 to `max_team`, the leader not counted), that every model exists, can be used now, is not the leader and is not chosen twice. The team is saved with the session.

## Leaving

`/mode small|medium|hard|maximum`, or turning the agent off. `ctrl+t` never enters the mode. A session that is saved in this mode and has no usable team asks you to type `/team`.

## The leader must use the team

If the leader is about to give its final answer without having delegated work, Relay sends it back with an internal reminder (at most twice). If it still does not use the team, the request stops; the leader is not allowed to complete it alone.

## Team activity and PLAN.md

The terminal shows a compact, colour-coded activity feed, live as it happens: PLAN (leader planning), WORKING (the leader using one of its own tools between delegations — reading or editing a file, running a command), TASK (assignment), CALL (member call), RETRY (a member call being tried again after a non-critical hiccup), RESULT (member response), REVIEW (leader verification), and FAILED (member/provider failure that ended the request). These are execution events, not model thoughts. Private reasoning, raw tool arguments and member transcripts remain hidden. The user sees necessary approval/authentication prompts, the typed activity feed, one final integrated answer, or a failure notice with the member-specific reason when available.

At the start of a task Relay creates PLAN.md in the session workspace root. The leader is instructed to write the milestone plan there before delegating; Relay appends assignment, call, result, review and final status events as the run proceeds. Existing file contents written by the leader are preserved when Relay appends activity. The leader's and members' tokens and cost are included in session totals. The context indicator tracks the most recent prompt size reported by the leader or a member.

## Managing the team

`/agents` is available only while UltraCode is active. It opens the team selector and replaces the selected member roster; the leader remains the session's primary model. `/agents list` displays the current member IDs. Team changes are refused while a request is running. `/team` remains a compatibility alias.

## One task

The user's wording does not change the team contract: even if the user says "you", addresses the leader by its model name, or asks "can you do this?", the request is for the entire selected team. The leader must delegate substantive work rather than interpreting direct address as permission to work alone.

The leader (the model you chose, or the first of the `hard` chain with `auto`) is strictly the planner, reviewer and integrator. It assigns substantive work with `team_delegate` or `team_delegate_parallel`, waits for responses, checks them, resolves contradictions and assembles one final answer. It must not take over a member's assigned role or recreate a missing deliverable.

A member receives one task and the context the leader wrote (cut to a limit), then runs as an isolated Relay Agent in the same workspace. It can use the normal Agent tools, installed Skills, file tools, Builder tools and connected MCP tools, subject to Relay's existing approval and authentication rules. It does not receive the leader's conversation history, cannot change the team or give tasks to others, and cannot recursively delegate. If it cannot complete the task, it must start its response with `UNABLE:`. The leader cannot give a task to itself. A call that fails on a plain connection problem or a provider hiccup ("overloaded") is retried automatically with the same member, a few times with a short wait between tries (`max_retries`, `retry_backoff_seconds` below) — this is infrastructure, not something the leader asks for or can see. A rate limit, a missing key, a billing problem, an auth failure, a timeout, an empty answer, or a member that is still unavailable after those retries stops the entire request immediately. Parallel calls are cancelled where possible. The leader must not replace the failed member, reassign its work, continue with a smaller team, or retry a member itself.

## Limits (`[ultra]` in config.toml)

| key | default | meaning |
|---|---|---|
| `max_team` | 8 (2 to 8) | members besides the leader |
| `max_delegations` | 12 | tasks given to members in one request |
| `max_parallel` | 3 | members working at once |
| `max_tokens` | 400000 | in + out tokens of all members |
| `budget_usd` | 5 | spending of the team; 0 = none; only models with a price count |
| `timeout_minutes` | 20 | the whole request |
| `max_retries` | 2 | extra tries for a member call after a non-critical failure (never for a rate limit, a missing key, a billing problem or an auth failure) |
| `retry_backoff_seconds` | 2 | wait before the first retry; grows a little with each one |

When a team limit is reached, the request stops without solo fallback and is reported as partially completed. `esc` stops outstanding calls. Cost counts only models with `price_in` / `price_out` in `config.toml`; for others the token limit is the control.

## Files you can edit

`<home>/prompts/ultra-leader.md` (`{{roster}}`, `{{limits}}`), `<home>/prompts/ultra-member.md` (`{{model}}`, `{{role}}`), `<home>/skills/ultra-coding/`. They are made on first start and never overwritten after you change them.

## Not included

Members approving their own actions, recursive delegation, automatic choice or ranking of models, spending beyond the budget.


## Thoughts and persistent plans

The Team Leader's reasoning is streamed as a separate, dimmed `thinking` block only when the global **Show thoughts** setting is enabled (`/thoughts on` or `/thoughts off`). Disabling thoughts does not hide PLAN, TASK, CALL, RESULT, REVIEW or FAILED activity events.

`PLAN.md` is persistent for the whole workspace. Relay creates it on the first UltraCode run and preserves it on later runs. Each new task gets its own section; retries and continuations should update the relevant section rather than duplicating it. The leader is instructed to read the existing plan before planning.


## 0.4.6 diagnostics

When an `AbortOnError` tool fails, Relay preserves the tool name and concrete error text and reports it in the UltraCode stop message. A retry or continuation of an identical task reuses its existing PLAN.md task section. The header's UltraCode gradient advances faster for clearly visible motion.

## 0.4.7 UI and usage accounting

The sidebar identifies the primary model as `lead` and shows `team N models`, counting the leader and all selected members. Team activity, tool results and optional thought blocks carry the actual member model ID.

Usage from the leader is forwarded to the UI. Each worker's provider usage is streamed as soon as it arrives instead of waiting for the delegated task to finish. Session token totals include leader and worker usage once each; the context indicator is the most recently reported prompt size.
