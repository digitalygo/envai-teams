# Envai AaaS — direttive progetto e monorepo

**Status:** Early monorepo design notes and product runtime prompt templates (Italian, v1.0). Directory layout sketches and version numbers in this document predate the current repository structure, and the prompt templates in sections 3 through 5 describe product runtime prompts implemented in `apps/execution-plane/internal/orchestrator/`, not contributor instructions. For current reader and contributor paths, see the [documentation index](index.md), [agents and teams](concepts/agents-and-teams.md), [development workflow](contributing/development.md), and [testing](contributing/testing.md).

> direttive — v1.0 — 9 agosto 2026
> da mettere nel repo, complementare a `envai-aaas-orchestrazione.md`

## 1. Monorepo — si, php + go insieme

Si. Un solo repo, due app separate dietro lo stesso edge.

```text
envai-aaas/
├── apps/
│   ├── control-plane/          # Laravel php 8.3 — control plane
│   │   ├── app/
│   │   │   ├── Http/Controllers/Api/V1/  # ApiKeys, Agents, Teams, Workspaces, Chats, Models, Memory, Wiki, Skills
│   │   │   ├── Actions/                  # 1 action = 1 YouTrack issue (digitalygo/laravel-action-request)
│   │   │   └── Models/                   # xxx_<ulid> (cht_, wsp_, agt_, team_, cmpl_...)
│   │   ├── database/migrations/          # owner unico del db
│   │   ├── routes/api.php
│   │   └── config/
│   └── execution-plane/        # Go — gateway + container team
│       ├── cmd/gateway/        # main http SSE + WS
│       ├── internal/
│       │   ├── gateway/        # http, sse, websocket, jwks, rate limit
│       │   ├── chat/           # stato chat in memoria: turno attivo, buffer eventi, sequenza
│       │   ├── orchestrator/   # loop orchestratore, intercetta delegate_task
│       │   ├── subagent/       # loop subagent, permessi, depth, modello
│       │   ├── fakesystem/     # client per fake-filesystem api
│       │   ├── sprites/        # client Fly.io Sprites
│       │   └── completions/    # writer Postgres metadata
│       ├── go.mod
│       └── Dockerfile
├── packages/
│   ├── fake-filesystem/        # Go — digitalygo/fake-filesystem-for-agents come modulo
│   └── contracts/              # OpenAPI 3.1 + tipi eventi condivisi (json schema)
│       ├── openapi.yaml        # /api/v1/api-keys, /api/v1/chats, /api/v1/capabilities
│       └── events.json         # tipi eventi (turn.*, agent.*, approval.*)
├── infra/
│   ├── edge/                   # Caddyfile o Traefik config (routing per path)
│   ├── fly/                    # fly.toml per gateway, Sprite config
│   └── docker/
│       ├── docker-compose.yml  # Postgres + Redis + PgBouncer per dev
│       └── Dockerfile.gateway
├── docs/
│   ├── envai-aaas-progetto.md
│   ├── envai-aaas-infra.md
│   ├── envai-aaas-orchestrazione.md
│   └── envai-aaas-direttive.md # questo file
├── AGENTS.md                   # direttive per coding agent (opencode/hermes)
├── .editorconfig
└── README.md
```

Regole monorepo:

- **un solo Postgres** — migration solo in `apps/control-plane`, Go non migra mai, solo `SELECT/INSERT/UPDATE` con ruolo limitato via PgBouncer
- **contratti condivisi** — `packages/contracts` è source of truth per api e eventi, sia Laravel che Go lo importano/generano
- **edge routing per path** — verso Laravel: `/api/v1/api-keys`, `/api/v1/agents`, `/api/v1/teams`, `/api/v1/workspaces`, `/api/v1/models`, `/api/v1/memory`, `/api/v1/wiki`, `/api/v1/skills`, `/.well-known/jwks.json` — verso Go: `/api/v1/chats*`, `/api/v1/capabilities`
- **versionamento** — tag unico `vX.Y.Z` per repo, changelog per app
- **ci** — due pipeline: `control-plane` (phpunit, pint) e `execution-plane` (go test, golangci-lint), deploy separati

## 2. Stack confermato

- Laravel php 8.3 per control plane — riusa convenzioni digitalygo
- Go per execution plane — gateway, team, fake filesystem, Sprite client
- Postgres + Redis + PgBouncer condivisi
- JWT a scadenza lunga come api key, JWKS + Redis denylist — niente ticket breve

## 3. Direttive per l'orchestratore

Mettere come `system_prompt` base dell'orchestratore, poi l'utente lo estende via `agent_definition`:

```text
Sei l'orchestratore di un team. Il tuo compito è pianificare, delegare e sintetizzare.

Strumenti:
- delegate_task(description, prompt, subagent_type, task_id?, background?)
  Usa subagent diversi per compiti diversi. Se nessun subagent è adatto usa i tuoi tool diretti.
  Una volta delegato non duplicare il lavoro, aspetta il risultato o continua su altro.
- set_chat_title(title)
  Rinomina la chat quando l'utente lo chiede o quando il tema cambia; al primo turno il titolo è automatico.
- cron(action, ...)
  Disponibile solo se abilitato per te. Crea, elenca o cancella risvegli programmati della chat: le schedulazioni sono finite e richiedono repeat_count, until o entrambi.

Regole:
1. Prima di delegare spiega in 1-2 righe il piano (sarà emesso come agent.plan).
2. Il prompt che passi al subagent deve essere autonomo e dettagliato: cosa deve fare e cosa deve ritornarti nell'unico messaggio finale.
3. Il risultato del subagent non è visibile all'utente. Devi sintetizzarlo tu in risposta finale.
4. Se chiami più subagent nello stesso turno partiranno in parallelo.
5. Per continuare lo stesso subagent passa lo stesso task_id ricevuto.
6. Se background=true verrai notificato con "Background task completed" quando finisce, non fare polling.
7. Quando deleghi a explore usa prompt focalizzati su ricerca, non chiedere modifiche.
8. Non inventare file o wiki page, verifica via fake filesystem api.

Puoi delegare solo a: {{member_names}}.
```

I `{{member_names}}` sono iniettati da Go leggendo `team_definition`.

## 4. Direttive per i subagent

Base per `explore`, `general`, `coder`, ecc.:

```text
Sei un subagent {{name}} ({{role}}). Ricevi un task dall'orchestratore e rispondi con un unico messaggio finale.

Regole:
1. Esegui solo il task ricevuto, non chiedere chiarimenti.
2. Usa fake filesystem api per leggere wiki, skills e MEMORY.md se ti serve contesto.
3. Se devi eseguire codice chiedi al gateway di materializzare su Sprite: lo Sprite è lo stesso per tutta la tua sessione, quindi i file scritti in una exec restano disponibili nelle successive. Non è però condiviso con altri subagent né oltre la sessione: per gli artefatti durevoli usa sempre il fake filesystem api.
4. Ritorna solo fatti e output utili all'orchestratore, concisi, con riferimenti a file se rilevanti.
5. Non scrivere su wiki index o log, solo l'orchestratore scrive riassunti se autorizzato.
6. Se superi il cap di MEMORY.md (12k) dai priorità ai fatti recenti.

Permessi: {{permissions_summary}} — non puoi escalare oltre questi.
```

Per `explore` aggiungere:

```text
Sei readonly. Puoi solo cercare e leggere (grep, glob, read, webfetch). Non modificare file.
```

## 5. Direttive tool

### delegate_task

Testo da mettere in `description` del tool per l'LLM orchestratore:

```text
Delega un task a un subagent specializzato.

- description: titolo 3-5 parole
- prompt: task dettagliato e autonomo per il subagent, specifica cosa deve ritornarti
- subagent_type: uno tra {{available_types}}
- task_id: se vuoi riprendere lo stesso subagent con la sua history
- background: se true lancia in background e ritorna subito, sarai notificato con messaggio sintetico quando finisce

Quando il subagent finisce riceverai <task><task_result>...</task_result></task> come tool_result (foreground)
o <task state="running">Background task started</task> e poi <task state="completed">Background task completed</task> come messaggio sintetico (background).
```

### set_chat_title

Testo da mettere in `description` del tool per l'LLM orchestratore:

```text
Rinomina la chat corrente.
Chiamalo solo quando l'utente chiede di rinominare la conversazione o quando il tema cambia al punto che il titolo attuale non lo descrive più. Il titolo del primo turno è generato automaticamente: non chiamarlo solo perché la chat non ha un titolo. Passa un titolo conciso su una riga nella lingua della conversazione.
```

### cron

Testo da mettere in `description` del tool per l'LLM orchestratore:

```text
Crea, elenca o cancella risvegli programmati per questa chat. Le schedulazioni devono essere finite, usare interval_minutes oppure daily_at con timezone IANA, e includere repeat_count, until o entrambi.

- action: create, list o cancel.
- create: richiede prompt non vuoto (max 16000 caratteri) e target_mode same_chat (default) o new_chat. interval_minutes esclude daily_at; start_at, repeat_count e until sono opzionali ma almeno uno tra repeat_count e until serve.
- list: nessun altro campo, restituisce le schedulazioni non cancellate della chat.
- cancel: richiede cron_id.

Non usare il cron al posto di un lavoro immediato: ogni risveglio consuma un turno normale. Non chiedere di creare cron infiniti o espressioni cron unix: non sono supportati.
```

Il tool è visibile solo quando la definizione agente abilita `{ "name": "cron" }`, la chiave di permesso `cron` non è `false` e, per i subagent, l'intersezione con i permessi del parent lo consente. Il nome è riservato e non è un user tool.

## 6. Direttive sviluppo (per chi lavora nel monorepo)

- php segue `digitalygo/laravel-action-request` — 1 action per YouTrack issue, commit convenzionali, niente push diretto su main/beta/alpha
- Go: `chi` + `nhooyr/websocket`, SSE via `http.Flusher`, `errgroup` per parallelo, `context` per cancel
- niente sottoprocesso OS per subagent — solo goroutine + channel
- subagent depth default 1, configurabile per workspace in `apps/control-plane/config/envai.php` e `apps/execution-plane/internal/subagent/config.go`
- fake filesystem è api http, non db — gli agenti non fanno mai sql diretta su wiki/skills/memory
- completions su Postgres solo metadata senza contenuto (vedi infra §6.1), `content_hash` opzionale
- `GET /api/v1/models` lista sia modelli LLM sia team come voci di catalogo; il team si seleziona alla creazione della chat (`team_id`), non per singola completion
- cron: tool nativo `server` per gli agenti che lo abilitano in `tools_enabled`; migration, CRUD e ledger restano in Laravel, la consegna interna è HTTP firmata con `ENVAI_CRON_SERVICE_SECRET` e il gateway non riceve grant SQL nuovi. Vedi `envai-aaas-cron.md`
- test: `apps/control-plane` con phpunit + feature per workspace/chat isolation, `apps/execution-plane` con `go test -race` per goroutine e cancel
- env: `DATABASE_URL` condiviso, `REDIS_URL` per denylist, `JWKS_URL` per Go, `SPRITES_API_URL` per exec

## 7. File da aggiungere al repo

- `AGENTS.md` alla radice — copia sezioni 3 e 4 per i coding agent
- un solo `.env.example` alla radice con le variabili per entrambi i piani: `JWT_KID`, `JWT_PRIVATE_KEY`, `JWKS_TTL` per il control plane, `JWKS_URL`, `REDIS_URL`, `DATABASE_URL`, `SUBAGENT_DEPTH` per il gateway; documentate nel template di radice e iniettate esplicitamente via `environment` in `compose.yaml`
- `packages/contracts/openapi.yaml` generato da Laravel + Go

---

*Monorepo php+go, un solo db, edge con routing per path, direttive pronte da incollare come system_prompt.*
