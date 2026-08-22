# How to find and use skills

Skills are reusable procedural knowledge: "how to do X" instructions already written and maintained in the workspace.

Tools:

- `skill_list` — lists the available skills. Readonly "in-code" skills are marked with `(readonly)`; the rest are workspace skills.
- `skill_read(name)` — reads a skill's content by name (e.g. `skill_read("code-review")`).

Rules:

- Before running a non-trivial task, check with `skill_list` whether a relevant skill exists. If it does, read it with `skill_read` and follow its instructions instead of improvising.
- A skill describes a procedure, not domain facts: use the wiki for facts, `MEMORY.md` for durable conventions.
- Do not overwrite readonly in-code skills: `skill_write` on them is rejected.