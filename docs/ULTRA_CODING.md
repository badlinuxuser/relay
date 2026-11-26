# Ultra-Coding (Relay 0.4.0)

A team of models, one mission. The model you chose leads; other models help; **you** choose them, with buttons; the budget is shared.

## Switch on

Three ways that do the same: `/mode ultra`, the **ULTRA-CODE** button under an answer of the ordinary chat, and `/team` (to choose the team again while the mode is on). Every step is a list of buttons, like `/models`: `↑` `↓` `enter`, or click a row. `esc` in any list stops the flow and nothing is changed.

1. **The warning** about tokens and money: buttons **Agree** and **Cancel**. If the agent is off it is switched on when the team is ready.
2. **How many models help the leader**: buttons from 2 to 8. The leader is not counted: 2 means the leader and 2 more models. The list ends at the number that your usable models can fill.
3. **Each model**: one list per place in the team, with the provider and the cost (free = runs on this computer, paid = a price is known, price unknown). The leader and the models already chosen are not offered. Relay does not rank or suggest anything.
4. **BOOM.** The mode switches on with a burst of rainbow particles in the colours of the mode name (flying in when you switch it off). No animation with `RELAY_REDUCED_MOTION=1` or `NO_MOTION=1`.
5. You say what to do. Every message in this mode is a task for the team.

The backend is asked once, at the end, and checks it all: the agent, the confirmation, the number of members (2 to `max_team`, the leader not counted), that every model exists, can be used now, is not the leader and is not chosen twice. The team is saved with the session.

## Leaving

`/mode small|medium|hard|maximum`, or turning the agent off. `ctrl+t` never enters the mode. A session that is saved in this mode and has no usable team asks you to type `/team`.

## The leader must use the team

If the leader is about to give its final answer without having given any work to a member, Relay sends it back with an internal reminder (at most twice; a line in the feed says so). If it still does not use the team, the result is "Partially completed: the leader did not give the team any work". The default leader prompt asks for it, with ideas for work to give (an independent solution to compare, a review, tests, a second opinion).

## Who did what

In this mode every thought and every action of the leader in the feed says which model it is (`thinking · model`, `⚙ tool · model`). What members do is shown by `Working: model · task` and `Answer of model: preview` lines. Members' tokens and cost are part of the session totals.

## One task

The leader (the model you chose, or the first of the `hard` chain with `auto`) plans, gives tasks with `team_delegate` (one member) or `team_delegate_parallel` (up to 8 at once), naming a role for each task; reads and compares the answers; asks for corrections; writes files and runs commands itself (every action asks you as usual); and gives the final answer. Progress lines: Planning tasks, Working, Reviewing results, Requesting revision, Completed, Partially completed, Stopped. The last line has what the team used.

A member receives one task and the context the leader wrote (cut to a limit), and answers in text. It has no tools, does not see the conversation, cannot change the team or give tasks to others. The leader cannot give a task to itself. A member that fails twice, or hits a rate limit or a billing or key error, goes down; the leader is told and finishes the work.

## Limits (`[ultra]` in config.toml)

| key | default | meaning |
|---|---|---|
| `max_team` | 8 (2 to 8) | members besides the leader |
| `max_delegations` | 12 | tasks given to members in one request |
| `max_parallel` | 3 | members working at once |
| `max_tokens` | 400000 | in + out tokens of all members |
| `budget_usd` | 5 | spending of the team; 0 = none; only models with a price count |
| `timeout_minutes` | 20 | the whole request |

When a limit is reached the leader is told and finishes alone; the result is "Partially completed". `esc` stops outstanding calls. Cost counts only models with `price_in` / `price_out` in `config.toml`; for others the token limit is the control.

## Files you can edit

`<home>/prompts/ultra-leader.md` (`{{roster}}`, `{{limits}}`), `<home>/prompts/ultra-member.md` (`{{model}}`, `{{role}}`), `<home>/skills/ultra-coding/`. They are made on first start and never overwritten after you change them.

## Not included

Members with tools, members approving their own actions, recursive delegation, automatic choice or ranking of models, spending beyond the budget.
