# How to use the workspace filesystem

The workspace filesystem is a virtual view, not the real disk. Canonical layout:

- `/` — workspace root
- `/skills` — workspace skills (markdown)
- `/MEMORY.md` — the workspace's long-term memory

Tools:

- `read(path)` — reads a file's content. Use absolute paths (`/artifact/report.md`, `/MEMORY.md`).
- `list(path)` — lists the file and directory names inside a directory. A listing is a complete answer: if it returns "nessun elemento trovato" or "No such file or directory", the content does not exist yet, do not retry.
- `stat(path)` — shows size, type and modification time of a file or directory.
- `write(path, content)` — creates or overwrites a file (creates intermediate directories).

Rules:

- Always use absolute paths starting from `/`.
- Check with `read` or `stat` before writing: never overwrite existing content by mistake, never invent files you have not verified.
- Use the managed Wiki tools for catalog and changes. The `/wiki` namespace is unavailable without the managed service and cannot be changed through filesystem tools. Use `skill_read(title)` to load a skill and write workspace skills only if authorized.
- Do not assume writes to `/` persist beyond the session: workspace files are durable only with the remote workspace filesystem configured.