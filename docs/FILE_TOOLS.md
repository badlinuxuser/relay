# Tools written as files (optional)

Relay has **no** tools written as files: its own tools (`read_file`, `run_shell`, ...) are program code, and Relay creates nothing in a `tools/` folder. This page describes an optional format for tools that you make yourself.

Every `*.json` file in `<home>/tools/` (the folder is yours: make it) is a tool of the agent (agent mode). Relay reads the folder before each request, so a change works at once.

```json
{
  "name": "git_log",
  "description": "Show the last commits of the project. The model reads this to know when to use the tool.",
  "command": ["git", "log", "--oneline", "-n", "{{count}}"],
  "parameters": [
    {"name": "count", "type": "integer", "description": "How many commits", "default": 10}
  ],
  "timeout_seconds": 30
}
```

- `command` is the program and its arguments, **not** run through a shell. `{{name}}` is replaced by the value of that parameter as one argument. An argument that is only `{{name}}` of an optional parameter without a value is left out.
- `parameters`: `name`, `type` (`string`, `integer`, `number`, `boolean`), `description`, `required`, `enum`, `default`.
- The tool runs in the folder where the agent works, and **always asks you first**, showing the exact command line. "Always allow" remembers it for the session.
- A file with a mistake is skipped. The names of built-in tools and the prefixes `mcp__` and `team_` are taken.
