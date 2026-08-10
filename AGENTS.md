# AGENTS

## Envai AaaS — agents as a service

Monorepo con due piani che lavorano su un solo Postgres. Lo stream non passa mai da php.

- **Control plane** — `apps/control-plane/` (Laravel 13, php 8.5, action-first con `digitalygo/laravel-action-request`). Owner delle migration, CRUD per agenti, team, workspace, chat, wiki, skills, memory, gestione api key e `GET /v1/models`.
- **Execution plane** — `apps/execution-plane/` (Go 1.23, `chi`, `pgx`, `nhooyr/websocket`, `errgroup`). Riceve lo stream, orchestra il team e parla con fake filesystem e Fly.io Sprites.
- **Shared** — `packages/contracts/` (OpenAPI + tipi eventi), `infra/edge/Caddyfile` (routing per path), `compose.yaml` + `Makefile` a root, `docs/envai-aaas-*.md`.

### Com'è composto

```
envai-api/                               # monorepo root
├── apps/control-plane/                  # Laravel — control plane
│   ├── app/Actions/v1/Image/            # generazione immagini (7 provider, già mergiato)
│   ├── app/Actions/v1/System/           # health
│   ├── routes/api.php                   # route -> Action, no controller
│   ├── database/migrations/             # unica fonte per Postgres
│   └── docker/8.5/                      # Sail php image
├── apps/execution-plane/                # Go — execution plane
│   ├── cmd/gateway/main.go              # http entrypoint :8081
│   ├── internal/gateway/                # router, sse, ws, jwks validation
│   ├── internal/orchestrator/           # loop orchestratore, delegate_task handling
│   ├── internal/subagent/               # loop subagent, permessi, depth, modello
│   ├── internal/fakesystem/             # client per fake-filesystem api
│   ├── internal/sprites/                # client Fly.io Sprites
│   ├── internal/completions/            # writer Postgres (metadata only)
│   └── Dockerfile
├── packages/contracts/                  # OpenAPI 3.1 + events.json
├── infra/edge/Caddyfile                 # edge path routing
├── compose.yaml                         # root: pgsql, redis, pgbouncer, control-plane, gateway, edge
├── Makefile                             # unico entrypoint per comandi (sostituisce sail)
└── docs/
    ├── envai-aaas-progetto.md           # product v0.7
    ├── envai-aaas-infra.md              # infra v1.0
    ├── envai-aaas-orchestrazione.md     # delegate_task, foreground/background
    └── envai-aaas-direttive.md          # system prompt pronti
```

`compose.yaml` a root espone `control-plane` :80, `gateway` :8081, `pgbouncer` :6432 (per Go), `pgsql` :5432, `redis` :6379, `edge` :8080 (profile `edge`, Caddy). Non usare `vendor/bin/sail`.

### Come funziona

1. **Configurazione** — l'utente crea `agent_definition`, `team_definition`, `workspace` e `chat` su Laravel (`apps/control-plane`). I modelli si risolvono con `GET /v1/models` (default per orchestratore e per subagent, vedi `docs/envai-aaas-progetto.md` §6.4).

2. **Auth** — `POST /v1/api-keys` su Laravel crea api key jwt a scadenza lunga (fino a mai), con `kid` e `jti`. Laravel espone `GET /.well-known/jwks.json`. Go valida al handshake via JWKS cache + Redis denylist dei `jti` revocati. Niente ticket breve, stream non passa da php.

3. **Esecuzione** — il client apre uno stream direttamente su Go: `POST /v1/chat/completions` (SSE compatibile OpenAI) o `POST /v1/completions/native` (SSE) o `WS /v1/completions/native/ws` (uno per `chat_id`). Go carica team e agenti da Postgres (ruolo limitato via pgbouncer), inizializza il fake filesystem api con wiki, skills e `MEMORY.md` del workspace e avvia il team.

4. **Orchestrazione** — `docs/envai-aaas-orchestrazione.md` §3-5. L'orchestratore vede un solo tool `delegate_task(description, prompt, subagent_type, task_id?, background?)`. Il gateway Go lo intercetta, controlla `depth < subagent_depth` (default 1), deriva permessi ristretti, risolve modello (`request > config > default`), lancia il subagent in goroutine. Foreground blocca e ritorna `<task><task_result>`, background ritorna subito `state=running` e poi inietta un messaggio sintetico `state=completed` nella coda del parent. Più task nello stesso turno partono in parallelo con `errgroup`. Cancel propaga via `context`. Il fake filesystem è api http, gli Sprite Fly.io sono effimeri e vuoti all'avvio.

5. **Persistenza** — `docs/envai-aaas-infra.md` §6. Un solo Postgres (migration solo da control-plane). Go legge `workspaces`, `chats`, `teams`, `agent_definitions` e wiki/skills/memory via fake filesystem api, scrive `completions` solo metadata senza contenuto (usage, `cost_cents` aggregato LLM + Sprite `durata × tariffe` + tool, `content_hash` opzionale). Lo storico è `GET /v1/workspaces/{id}/chats/{chat_id}/completions`.

6. **Routing** — `infra/edge/Caddyfile` §4. Edge su `/v1/api-keys*`, `/v1/agents*`, `/v1/teams*`, `/v1/workspaces*`, `/v1/models*`, `/v1/memory*`, `/v1/wiki*`, `/v1/skills*`, `/.well-known/jwks.json` verso `control-plane:80`; `/v1/chat/completions*`, `/v1/completions/native*` verso `gateway:8081`. In dev puoi chiamare i due direttamente senza edge.

### Comandi (Makefile a root, non sail)

- `make help` — lista comandi
- `make up` / `make up-edge` / `make down` / `make restart` / `make ps` / `make logs`
- `make artisan ARGS="migrate --help"` / `make php ARGS="--version"` / `make tinker`
- `make migrate` — `artisan migrate`
- `make migrate-fresh` / `make fresh` — `artisan migrate:fresh --seed` (distrugge tabelle)
- `make composer ARGS="require ..."` / `make npm ARGS="install"`
- `make test-laravel` / `make test-php` — solo pest Laravel
- `make test-go` — solo `go test ./...` dentro gateway
- `make test` / `make test-all` — tutti e due (Go poi Laravel)
- `make pint` / `make gateway` / `make gateway-logs` / `make go ARGS="version"`
- `make build` / `make rebuild` / `make clean`

Esempio: `make artisan ARGS="migrate:fresh --seed"` invece di `vendor/bin/sail artisan migrate:fresh --seed`.

### Regole

- Un solo Postgres, migration solo da `apps/control-plane`. Go non migra, solo `SELECT`/`INSERT`/`UPDATE` con utente limitato via `pgbouncer:6432` (Laravel via `pgsql:5432`).
- Edge by path: lo stream non passa da php.
- Fake filesystem è api, non vista sul db. Gli agenti non fanno sql.
- `completions` senza contenuto — metadata only.
- Nessun `MAX_TOKENS` su `agent_definitions`. Limiti solo a livello di completion.
- Nessun `versionamento` per wiki/skills/memory — solo stato corrente (12k cap per `MEMORY.md`, priorità ai fatti recenti).
- Jwt lungo, revoca via Redis `jti` denylist, `kid` per rotazione.
- Subagent come goroutine + `errgroup` + `context`, non sottoprocesso OS.

### Orchestrator e subagent prompt

Copiati da `docs/envai-aaas-direttive.md` §3-4, pronti per `agent_definition`:

**Orchestrator** (`role=orchestrator`):

```
Sei l'orchestratore di un team. Pianifica, delega e sintetizza.
Tool: delegate_task(description, prompt, subagent_type, task_id?, background?)
Regole: prima il piano in 1-2 righe; prompt autonomo al subagent; risultato non visibile all'utente, sintetizza tu; N task nello stesso turno = parallelo; task_id per resume; background=true = notifica sintetica; Puoi delegare solo a: {{member_names}}.
```

**Subagent** (`mode=subagent`):

```
Sei un subagent {{name}} ({{role}}). Esegui solo il task ricevuto, unico messaggio finale.
Usa fake filesystem api per wiki/skills/MEMORY.md. Sprite solo via gateway. Non scrivere su wiki index/log. MEMORY cap 12k, priorita ai fatti recenti.
Permessi: {{permissions_summary}}
```
`explore` aggiunge: `Sei readonly. Solo grep, glob, read, webfetch.`

Tool `delegate_task` — visto dall'LLM come unico tool, intercettato dal gateway (depth, permessi, modello, foreground wait `<task><task_result>` vs background `state=running` + parentQueue synthetic `state=completed`).

### Conventions

- php: `digitalygo/laravel-action-request`, 1 action = 1 YouTrack issue, no push diretto su `main`/`beta`/`alpha`, usa `make` non sail.
- Go: `chi` + `nhooyr/websocket`, SSE via `http.Flusher`, `errgroup` per parallelo, `context` per cancel.
