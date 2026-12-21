# How to run code on a Sprite

`execute(code, language, timeout?)` runs code in an ephemeral, isolated Sprite sandbox. Available runtimes: `python`, `javascript`, `bash`, `go`.

Key rules:

- **The Sprite filesystem is NOT the workspace filesystem.** A Sprite starts empty and does not contain the wiki, skills or `MEMORY.md`. To read or write workspace knowledge use `read`/`list`/`write` or a managed Wiki tool or `skill_read`, never `execute`.
- **No persistence between exec calls.** Each call may land on a fresh Sprite; files written inside the Sprite are lost. Never assume a file written in one exec exists in the next.
- Use `execute` only for computations and manipulations that genuinely need an interpreter (parsing, transforms, data aggregation). For reading/processing simple text use `read`.
- Response: JSON with `stdout`, `stderr` and `exit_code`. A non-zero `exit_code` and/or non-empty `stderr` indicate an error: report them, don't hide them.
- Set a reasonable `timeout` (seconds) to avoid stuck executions.
- Do not ask the user for clarification to run code: materialize, run, and return the output the task requires.