# How to use MEMORY.md

`MEMORY.md` is the workspace's long-term memory: a single markdown file at `/MEMORY.md`, shared by every agent in the workspace. It stores the durable facts that should survive across sessions, so future runs don't start from zero.

## What to write

- **User preferences** — how the user likes things done, tone, constraints.
- **Workspace conventions** — naming, tooling, workflow rules the team follows.
- **Project state** — current decisions, stable facts, pointers to the wiki pages that hold the details.

## What NOT to write

- **Session logs or transcripts** — those stay in the run, not in memory.
- **Anything ephemeral** — facts with a shelf life under ~7 days don't belong here.
- **Knowledge that belongs in the wiki** — procedures live in skills, domain facts in the wiki; `MEMORY.md` holds the compact cross-cutting facts.

## Format

- Free-form markdown, compact and scannable. **No imposed section template** — organize it as it reads best.
- Facts first, not prose. Every line earns its place.

## The 12k cap

- `MEMORY.md` is capped at 12,000 characters. If you exceed it, prune **with priority to recent facts**: drop the obsolete or least-relevant ones.
- If something is worth keeping but no longer fits, spill it to the wiki via `wiki_write` (if authorized) rather than forcing it into memory.

## Keep it current

- Read `/MEMORY.md` at the start of a task when workspace context matters.
- Update it **incrementally during and at the end of a session**: when you learn a durable preference, convention or decision, write it back with `write("/MEMORY.md", ...)`.
- Don't leave memory stale: removing a fact that's now wrong matters as much as adding a new one.