# How to find and use skills

The Available skills section of your context gives the titles and descriptions you can use. When a procedure is relevant, call `skill_read(title)` with its exact title to read the complete instructions.

When titles collide, the built-in skill wins, then the project skill, then the workspace skill. Built-in and project skills are read-only to runtime agents. Project edits and workspace catalog changes are reflected in the next turn.

Skills describe procedures. Use the wiki for facts and `MEMORY.md` for durable conventions.
