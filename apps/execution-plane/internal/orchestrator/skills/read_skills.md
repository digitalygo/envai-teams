# How to find and use skills

Skills are reusable procedural knowledge: "how to do X" instructions already written and maintained in the workspace.

Tools:

- `skill_list`: lists the available skills. Built-in skills are marked `(readonly)`, project skills `(readonly, project)`, and unmarked skills belong to the workspace.
- `skill_read(name)`: reads a skill's content by name (e.g. `skill_read("code-review")`). When names collide, the built-in skill wins, then the project skill, then the workspace skill.

Rules:

- Before running a non-trivial task, check with `skill_list` whether a relevant skill exists. If it does, read it with `skill_read` and follow its instructions instead of improvising.
- A skill describes a procedure, not domain facts: use the wiki for facts, `MEMORY.md` for durable conventions.
- Do not overwrite built-in or project skills: both `skill_write` and generic `write` are rejected. Project skills are read-only during a turn; project API changes become visible on the next turn.
