# How to use the workspace filesystem

The workspace filesystem is a virtual view, not the real disk. Canonical layout:

- `/` — workspace root
- `/wiki` — wiki pages (markdown)
- `/skills` — workspace skills (markdown)
- `/artifact` — durable artifacts produced by agents: images, documents, code outputs; NOT wiki/skills/memory
- `/MEMORY.md` — the workspace's long-term memory

Tools:

- `read(path)` — reads a file's content. Use absolute paths (`/wiki/page`, `/MEMORY.md`).
- `list(path)` — lists the file and directory names inside a directory. A listing is a complete answer: if it returns "nessun elemento trovato" or "No such file or directory", the content does not exist yet, do not retry.
- `stat(path)` — shows size, type and modification time of a file or directory.
- `write(path, content)` — creates or overwrites a file (creates intermediate directories).

Rules:

- Always use absolute paths starting from `/`.
- Check with `read` or `stat` before writing: never overwrite existing content by mistake, never invent files you have not verified.
- Never use the filesystem for the wiki if you have the dedicated tools: `wiki_read`/`wiki_ls`/`wiki_write` are the correct way to access `/wiki`; `skill_*` for `/skills`. `read`/`list`/`write` remain for `/` and `/MEMORY.md`.
- Do not assume writes to `/` persist beyond the session: durable changes concern wiki, skills, `MEMORY.md` and files under `/artifact`; files under `/artifact` should be registered with `register_artifact`.
