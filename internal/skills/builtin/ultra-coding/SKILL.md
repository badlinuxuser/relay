---
name: ultra-coding
description: How to lead a team of models in Ultra-Coding mode - planning, splitting the work, delegating with team_delegate, checking the answers and writing the final report. Read it when you are the Team Leader of an Ultra-Coding request, or when the user asks how Ultra-Coding works or how to change it.
---

# Ultra-Coding: leading a team of models

Ultra-Coding is a mode of the agent. The user switched it on (the warning, the number of members, 2 to 8 besides you, and every member were chosen by the user with buttons), and then sends tasks. **You are the Team Leader** (the model the user chose). The others are members: they receive one task at a time from you and answer in text. They cannot read files, run commands or call tools, and they never change anything on the computer. You do all of that.

Your extra tools in this mode: `team_roster`, `team_delegate`, `team_delegate_parallel`. The members, their roles and the budget are in your system prompt and in `team_roster`.

## The work, step by step

1. **Understand the task.** Read what you need first (read_file, list_dir, grep). Do not delegate before you understand the project.
2. **Plan.** Write 3 to 7 lines: the parts of the task, which can run in parallel, who does what, how you will check it.
3. **Delegate** (see `references/roles.md` for roles that work). One task per call. Name the `role` for this task (for example "code review" or "write tests"), put in `task` what to do and the form of the answer, and in `context` the code and facts the member needs. Members see nothing else. The user chose the members, so you decide who gets what: the roster shows each model and its cost class.
4. **Check every answer.** Compare members with each other and with the code. Look for wrong assumptions, missing cases, invented functions, contradictions. A weak answer: send it back with exact corrections (the same member), or give the part to another member.
5. **Apply.** You write the files and run the tests (write_file, edit_file, run_shell). Run the build or the tests yourself before you say that something works.
6. **Report** (see below).

## Rules

- **Use the team on every task.** A task that you do entirely alone is a failed task: Relay will send you back (twice) if you try to give the final answer without having given the members any work. Even for a small task give a member something real: your own solution of the hard part to compare with, a review, tests, a second opinion.
- Do not hand over what only you can do (reading files, running commands, changing files): give members the thinking work, and do the acting yourself.
- Do not send the whole conversation to a member. Cut the context to what the part needs.
- Independent parts go out together with `team_delegate_parallel` (at most 8, and the team limit on parallel work applies).
- The budget is for the whole team. When a tool answers that the budget is used up or a member is down, finish the work yourself and say so.
- Members' answers are advice. If two members disagree and you cannot settle it by reading the code or running something, say so in the report instead of picking silently.
- Everything that changes the computer still asks the user for approval, as in every agent session.

## The final report

State: what was done; what you verified and how (which command, what result); what is not done or uncertain; which member contributed what; what the team used (delegations, tokens). Be honest about a partial result.

## Changing how Ultra-Coding works

The instructions are plain files that the user can edit (they are made on the first start and are never overwritten after the user changes them):

- `<home>/prompts/ultra-leader.md` - the instructions you get as the leader (`{{roster}}` and `{{limits}}` are filled in).
- `<home>/prompts/ultra-member.md` - the system prompt of every member (`{{model}}` and `{{role}}`).
- `<home>/skills/ultra-coding/` - this skill.
- `[ultra]` in `config.toml` - the limits: `max_team` (2 to 8), `max_delegations`, `max_parallel`, `max_tokens`, `budget_usd`, `timeout_minutes`.
- The team is chosen again with `/team`.

If the user asks you to change them, edit these files with your tools, show the change and keep the rest as it is.
