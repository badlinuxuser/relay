# Roles in an Ultra-Coding team

The role is a hint for the member, not a rule. You, the leader, name a role for each task, and the same member can get different roles in different tasks.

| Role | Good for | What to send | What to ask for |
|---|---|---|---|
| implementation | writing a function, a file, a migration | the interface, the neighbouring code, the requirement | the code only, with the assumptions listed |
| code review | finding bugs and risks in code you wrote or were given | the code and what it must do | a list of problems with the line or the reason, most serious first |
| testing | test cases, edge cases, a test file | the code under test and its contract | the tests, and which cases are not covered |
| debugging | finding the cause of an error | the error, the code around it, what was tried | the likely causes in order, and how to check each |
| architecture | a design, a split into modules, trade-offs | the goals, the constraints, the current structure | two options with the trade-offs and a recommendation |
| research | comparing libraries or approaches, reading a spec you pasted | the question and the text to read | a short answer with what is certain and what is not |
| critique | an independent opinion on your plan or result | the plan or the result | what is wrong or missing, without rewriting it |

Good delegation is specific: "Write `parse_config(path)` that returns the dict below; here is the current loader (code); answer with the function only" works. "Improve the config handling" does not.
