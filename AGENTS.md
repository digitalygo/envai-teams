# Agents quality baseline

When edits touch the codebase, run the tests that cover the changed files before you finish. Fix every failure and re-run until all delta tests pass.

## Delta tests

- Map every behavior change to at least one test and run those tests, plus anything upstream they exercise.
- All mapped delta tests must pass. Never weaken, skip, or delete a test to make a run green.
- Failures outside the delta do not block. Report them as out-of-scope signals instead of fixing them inside an unrelated change.
- Keep coverage between 80% and 100% on the executable lines the delta adds or modifies, and report the coverage result with the change. For non-executable changes such as configuration, documentation, or generated artifacts, mark tests and coverage N/A with a short justification.

## File length

- Treat length as a contextual maintainability control, not a numerical cap. Judge it together with cohesion and separability.
- Production code normally falls in the 500 to 700 line range. Cohesive tests may reasonably approach 1000 lines.
- Never thin tests, drop cases, or split cohesive fixtures or long inputs merely to reduce length.
- Split a file across multiple files only when the file shows materially poor navigation or maintainability and a meaningful split by behavior or responsibility exists.

## Code comments

- Never write code comments. Clear naming and structure explain the code.
- If code seems to need a comment, simplify it or split it into smaller files instead.
- Use descriptive names for variables, functions, and files in place of annotation.

## Envai AaaS — agents as a service

Monorepo con due piani su un solo Postgres. Lo stream non passa mai da php.

- **Control plane** — `apps/control-plane/` (Laravel 13, php 8.5, action-first con `digitalygo/laravel-action-request`). Owner delle migration, CRUD per agenti, team, workspace, chat, wiki, skills, memory, gestione api key e `GET /api/v1/models`.
- **Execution plane** — `apps/execution-plane/` (Go 1.26, `chi`, `pgx`, `nhooyr/websocket`, `errgroup`). Riceve lo stream, orchestra il team e parla con fake filesystem e Fly.io Sprites.
- **Shared** — `packages/contracts/` (OpenAPI + tipi eventi), `infra/edge/Caddyfile` (routing per path), `compose.yaml` + `Makefile` a root, `docs/envai-aaas-*.md`.

### Com'è composto

```text
envai-teams/                             # monorepo root
├── apps/control-plane/                  # Laravel — control plane
│   ├── app/Actions/v1/Image/            # generazione immagini (7 provider)
│   ├── app/Actions/v1/System/           # health
│   ├── routes/api.php                   # route -> Action, no controller
│   ├── database/migrations/             # unica fonte per Postgres
│   └── docker/8.5/                      # Sail php image
├── apps/execution-plane/                # Go — execution plane
│   ├── cmd/gateway/main.go              # http entrypoint :8081
│   ├── internal/gateway/                # router, sse, ws, jwks validation
│   ├── internal/chat/                   # stato chat in memoria: turno attivo, buffer eventi, sequenza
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
    └── envai-aaas-direttive.md          # direttive di prodotto (non per questo agent)
```

`compose.yaml` a root espone `control-plane` :80, `gateway` :8081, `pgbouncer` :6432 (per Go), `pgsql` :5432, `redis` :6379, `edge` :8080 (profile `edge`, Caddy). Non usare `vendor/bin/sail`.

### Come funziona

1. **Configurazione** — l'utente crea `agent_definition`, `team_definition`, `workspace` e `chat` su Laravel (`apps/control-plane`); la chat seleziona il team alla creazione via `team_id`. I modelli si risolvono con `GET /api/v1/models` (default per orchestratore e per subagent, vedi `docs/envai-aaas-progetto.md` §6.4).

2. **Auth** — `POST /api/v1/api-keys` su Laravel crea api key jwt a scadenza lunga (fino a mai), con `kid` e `jti`. Laravel espone `GET /.well-known/jwks.json`. Go valida al handshake via JWKS cache + Redis denylist dei `jti` revocati. Niente ticket breve, stream non passa da php.

3. **Esecuzione** — il client invia un messaggio direttamente su Go con `POST /api/v1/chats/{chat_id}/messages` (Agent Team Protocol, SSE): il messaggio apre un turno, che termina solo con l'evento terminale dell'orchestratore (`turn.completed`, `turn.cancelled` o `turn.failed`). Gli eventi si leggono da `GET /api/v1/chats/{chat_id}/events` (replay con `?after=<seq>`). Go risolve il team persistito su `chat.team_id` (obbligatorio, nessun default di piattaforma) e carica gli agenti da Postgres (ruolo limitato via pgbouncer), inizializza il fake filesystem api con wiki, skills e `MEMORY.md` del workspace e avvia il team.

4. **Orchestrazione** — `docs/envai-aaas-orchestrazione.md` §3-5. L'orchestratore vede `delegate_task(description, prompt, subagent_type, task_id?, background?)` più i client tool autorizzati: per ogni nome in `agent_definitions.external_tools_enabled` dell'orchestratore, intersecato col registro `user_tools` dell'utente (letto da Go direttamente da Postgres con cache TTL 60s per utente), valido per tutti i workspace dell'utente, viene esposto un tool kind `client`. Anche i subagent vedono i propri client tool autorizzati (nessuna restrizione derivata per i client tool). Il gateway Go intercetta `delegate_task`, controlla `depth < subagent_depth` (default 1), deriva permessi ristretti, risolve modello (`request > config > default`), lancia il subagent in goroutine. Foreground blocca e ritorna `<task><task_result>`, background ritorna subito `state=running` e poi inietta un messaggio sintetico `state=completed` nella coda del parent. Più task nello stesso turno partono in parallelo con `errgroup`. Cancel propaga via `context`. Il fake filesystem è api http, gli Sprite Fly.io sono effimeri e vuoti all'avvio. I prompt di sistema degli agenti runtime sono definiti in `docs/envai-aaas-direttive.md` e implementati in Go, non qui.

5. **Persistenza** — `docs/envai-aaas-infra.md` §6. Un solo Postgres (migration solo da control-plane). Go legge `workspaces`, `chats`, `teams`, `agent_definitions` e wiki/skills/memory via fake filesystem api, scrive `completions` solo metadata senza contenuto (usage, `cost_usd` da OpenRouter `usage.cost` + Sprite `durata × tariffe` + tool, `content_hash` opzionale). Lo storico è `GET /api/v1/workspaces/{id}/chats/{chat_id}/completions`.

6. **Routing** — `infra/edge/Caddyfile` §4. Edge su `/api/v1/api-keys*`, `/api/v1/agents*`, `/api/v1/teams*`, `/api/v1/workspaces*`, `/api/v1/tools*`, `/api/v1/models*`, `/api/v1/memory*`, `/api/v1/wiki*`, `/api/v1/skills*`, `/.well-known/jwks.json` verso `control-plane:80`; `/api/v1/chats*`, `/api/v1/capabilities` verso `gateway:8081`. In dev puoi chiamare i due direttamente senza edge.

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

- Un solo Postgres, tabelle create sempre e soltanto con migration Laravel (`apps/control-plane/database/migrations`, unica fonte per Postgres): nessun altro piano o servizio crea o altera tabelle. Go non migra mai e non esegue DDL, solo `SELECT`/`INSERT`/`UPDATE` con utente limitato via `pgbouncer:6432` (Laravel via `pgsql:5432`). Eccezione autorizzata: Go scrive `title` e `updated_at` su `chats` con grant di colonna, sempre scoped a user/workspace/chat, nessun `UPDATE` di tabella intera.
- Edge by path: lo stream non passa da php.
- Path pubblici canonici sotto `/api/v1` (Laravel e Go). I path legacy `/v1`
  non sono alias supportati e non ricevono redirect, in particolare per POST e
  stream. `/.well-known/jwks.json` resta eccezione pubblica. Go `/health` e
  Laravel framework `/up` sono probe interni e non hanno prefisso.
- Fake filesystem è api, non vista sul db. Gli agenti runtime non fanno sql diretto.
- `completions` senza contenuto — metadata only.
- Nessun `MAX_TOKENS` su `agent_definitions`. Limiti solo a livello di turno.
- Nessun `versionamento` per wiki/skills/memory — solo stato corrente (12k cap per `MEMORY.md`, priorità ai fatti recenti).
- Workspace possiede lo stato wiki/skills/MEMORY, non un team. Chat seleziona il team alla creazione (`team_id` obbligatorio, con FK verso `teams`). Go risolve `chat.team_id` e dà errore se assente; nessun override team per singolo turno o messaggio.
- Jwt lungo, revoca via Redis `jti` denylist, `kid` per rotazione.
- Subagent come goroutine + `errgroup` + `context`, non sottoprocesso OS.

### Conventions per chi sviluppa questo repo

- Git: conventional commits; push diretto sul branch di default risolto solo quando l'utente lo autorizza esplicitamente e l'appartenenza repo-admin corrente dell'account autenticato che pubblica e il bypass configurato applicabile sono entrambi verificati attivi, altrimenti topic branch e PR. Gate e check restano obbligatori; sync fast-forward pulito prima del lavoro e refetch prima della pubblicazione; nessun force push e nessuna modifica alle policy.
- php: `digitalygo/laravel-action-request`, 1 action = 1 YouTrack issue, usa `make` non sail.
- Go: `chi` + `nhooyr/websocket`, SSE via `http.Flusher`, `errgroup` per parallelo, `context` per cancel.
- I prompt runtime degli agenti del prodotto non stanno in questo file. Vedi `docs/envai-aaas-direttive.md` e `apps/execution-plane/internal/orchestrator/` per quelli.
