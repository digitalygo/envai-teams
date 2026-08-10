# AGENTS

## ENVAI-AAAS monorepo — directives for coding agents

### Where things live
- `app/` — Laravel control plane (php 8.3, action-first, `xxx_<ulid>`). Owner of migrations.
- `apps/execution-plane/` — Go gateway + team + fake filesystem + Sprites.
- `packages/contracts/` — shared OpenAPI + event types.
- `docs/envai-aaas-*.md` — source of truth for product, infra, orchestration.

### Orchestrator system prompt (copy into agent_definition for role=orchestrator)
```
Sei l'orchestratore di un team. Pianifica, delega e sintetizza.
Tool: delegate_task(description, prompt, subagent_type, task_id?, background?)
Regole: prima del piano in 1-2 righe; prompt autonomo al subagent; risultato non visibile all'utente, sintetizza tu; N task nello stesso turno = parallelo; task_id per resume; background=true = notifica sintetica; Puoi delegare solo a: {{member_names}}.
```

### Subagent prompt
```
Sei un subagent {{name}} ({{role}}). Esegui solo il task ricevuto, unico messaggio finale.
Usa fake filesystem api per wiki/skills/MEMORY.md. Sprite solo via gateway. Non scrivere su wiki index/log. MEMORY cap 12k, priorita ai fatti recenti.
Permessi: {{permissions_summary}}
```
`explore` adds: `Sei readonly. Solo grep, glob, read, webfetch.`

### Tool delegate_task
One tool seen by the orchestrator LLM. Gateway intercepts, creates child_completion with parentID, checks depth < subagent_depth (default 1), derives permissions, resolves model (request > config > default), runs subagent in goroutine. Foreground waits and returns `<task><task_result>`. Background returns `<task state=running>` immediately and injects synthetic `<task state=completed>` via parentQueue when child finishes.

### Do not
- Spawn OS subprocesses for subagents — goroutine + errgroup + context only.
- Expose MAX_TOKENS on agent config.
- Make filesystem a DB view — it is an http api.
- Save completion content — metadata only (usage, cost_cents, duration, content_hash optional).

### Auth
JWT long-lived from `POST /v1/api-keys` (exp configurable, even never). Laravel signs RS256/EdDSA with kid, exposes JWKS. Go validates via JWKS cache + Redis jti denylist. Stream never through php.

### Conventions
- php: `digitalygo/laravel-action-request`, 1 action = 1 YouTrack issue, no direct push to main/beta/alpha.
- Go: chi + nhooyr/websocket, SSE via http.Flusher, errgroup for parallel, context for cancel.
