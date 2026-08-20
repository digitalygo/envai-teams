# Skills da codice

Questa cartella contiene le skill a livello di prompt, hardcoded e iniettate "da codice" nel system prompt dei subagent runtime. Non sono skill del workspace: vivono nel binario, non nel fake filesystem.

## Skill

- `read_wiki.md` — come leggere la wiki; iniettata sempre.
- `write_wiki.md` — come modificare la wiki; iniettata solo quando `CanWriteKnowledge` è true.
- `create_skills.md` — come creare skills; iniettata solo quando `CanWriteSkills` è true.

`skills.go` assembla i blocchi con `skills.Prompt` e `internal/orchestrator/prompts.go` li aggiunge in coda a `SubagentPrompt`.

## Tool referenziati

- `wiki_read`, `wiki_ls`, `wiki_write` — kind knowledge, definiti in `internal/orchestrator/tools.go`.
- `skill_read`, `skill_list`, `skill_write` — kind knowledge, definiti in `internal/orchestrator/tools.go`.

I tool dedicati wiki/skills operano sui path canonici `/wiki` e `/skills` del fake filesystem.