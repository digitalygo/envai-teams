# AGENTS

## ENVAI-AAAS monorepo

### Where things live
- `apps/control-plane/` — Laravel control plane (php 8.3+, action-first, `xxx_<ulid>`). Owner of migrations. Run via `make` (not sail).
- `apps/execution-plane/` — Go gateway + team + fake filesystem + Sprites. `go 1.23`, `chi`, `pgx`, `nhooyr/websocket`.
- `packages/contracts/` — shared OpenAPI + event types.
- `infra/edge/Caddyfile` — path routing (stream never through php).
- `compose.yaml` at root (+ `Makefile`) — single file for all services, includes pgbouncer and edge.
- `docs/envai-aaas-*.md` — source of truth for product, infra, orchestration.

### Monorepo rules
- One Postgres (owner = control-plane migrations). Go is read-only except `completions` metadata (no content).
- Go connects via `pgbouncer:6432` (transaction pool), Laravel via `pgsql:5432` directly.
- Edge routing: `php` paths `/v1/api-keys* /v1/agents* /v1/teams* /v1/workspaces* /v1/models* /v1/memory* /v1/wiki* /v1/skills* /.well-known/jwks.json` -> `control-plane:80`; `go` paths `/v1/chat/completions* /v1/completions/native*` -> `gateway:8081`.
- Do not run `vendor/bin/sail` — use `make artisan ARGS="..."`, `make test`, `make php ARGS="..."`, `make up/down/logs`.

### Orchestrator system prompt (copy into agent_definition for role=orchestrator)
```
Sei l'orchestratore di un team. Pianifica, delega e sintetizza.
Tool: delegate_task(description, prompt, subagent_type, task_id?, background?)
Regole: prima il piano in 1-2 righe; prompt autonomo al subagent; risultato non visibile all'utente, sintetizza tu; N task nello stesso turno = parallelo; task_id per resume; background=true = notifica sintetica; Puoi delegare solo a: {{member_names}}.
```

### Subagent prompt
```
Sei un subagent {{name}} ({{role}}). Esegui solo il task ricevuto, unico messaggio finale.
Usa fake filesystem api per wiki/skills/MEMORY.md. Sprite solo via gateway. Non scrivere su wiki index/log. MEMORY cap 12k, priorita ai fatti recenti.
Permessi: {{permissions_summary}}
```
`explore` adds: `Sei readonly. Solo grep, glob, read, webfetch.`

### Tool delegate_task
One tool seen by the orchestrator LLM. Gateway intercepts, creates child_completion with parentID, checks depth < subagent_depth (default 1), derives permissions, resolves model (request > config > default), runs subagent in goroutine. Foreground waits and returns `<task><task_result>`. Background returns `<task state=running>` immediately and injects synthetic `<task state=completed>` via parentQueue when child finishes. No OS subprocesses — goroutine + errgroup + context only.

### Do not
- Spawn OS subprocesses for subagents.
- Expose MAX_TOKENS on agent config.
- Make filesystem a DB view — it is an http api.
- Save completion content — metadata only (usage, cost_cents, duration, content_hash optional).

### Auth
JWT long-lived from `POST /v1/api-keys` (exp configurable, even never). Laravel signs RS256/EdDSA with kid, exposes JWKS. Go validates via JWKS cache + Redis jti denylist. Stream never through php.

### Conventions
- php: `digitalygo/laravel-action-request`, 1 action = 1 YouTrack issue, no direct push to main/beta/alpha, use `make` for artisan/test/pint.
- Go: chi + nhooyr/websocket, SSE via http.Flusher, errgroup for parallel, context for cancel.
