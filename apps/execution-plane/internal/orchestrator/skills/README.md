# In-code skills

This folder holds the prompt-level skills, hardcoded and injected "from code" into the runtime subagent system prompt. They are not workspace skills: they live in the binary, not in the fake filesystem.

## Skills (one per tool group)

- `filesystem.md` — how to use read/list/stat/write on the workspace filesystem; always injected.
- `read_wiki.md` — how to read the wiki (orientation, pages, cross-references); always injected.
- `read_skills.md` — how to find and use skills; always injected.
- `memory.md` — how to read and keep `MEMORY.md` current (what to store, 12k cap, pruning); always injected.
- `execute.md` — how to run code on a Sprite; injected only when the subagent has the `execute` permission.
- `server_tools.md` — exa_search/exa_contents, calculator, convert_units; injected when any of `websearch`, `webfetch`, `calculator`, `unit_converter` is granted.
- `write_wiki.md` — how to modify the wiki; injected only when `CanWriteKnowledge` is true.
- `create_skills.md` — how to create skills; injected only when `CanWriteSkills` is true.

`skills.go` assembles the blocks with `skills.Prompt(derived, canWriteKnowledge, canWriteSkills)` using the derived permission set, and `internal/orchestrator/prompts.go` appends them to `SubagentPrompt`.

## Referenced tools

- `read`, `list`, `stat`, `write` — kind knowledge, workspace filesystem (`/`, `/MEMORY.md`).
- `execute` — kind code, ephemeral Sprite sandbox.
- `wiki_read`, `wiki_ls`, `wiki_write` — kind knowledge, `/wiki` path.
- `skill_read`, `skill_list`, `skill_write` — kind knowledge, `/skills` path.
- `exa_search`, `exa_contents` — kind server, web search/read via the Exa API.
- `calculator`, `convert_units` — kind server, exact math and conversions.

The dedicated wiki/skills tools operate on the canonical `/wiki` and `/skills` paths of the fake filesystem.