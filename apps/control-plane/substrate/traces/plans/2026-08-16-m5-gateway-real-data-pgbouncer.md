---
document_type: mycelium-plan
plan_id: 2026-08-16-m5-gateway-real-data-pgbouncer
status: completed
created_at: 2026-08-16
planner: planner
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-08-16
last_updated_at: 2026-08-16
---

# M5 — gateway Go con dati reali via pgbouncer e integrazione dello spike

## Current execution snapshot

- **Status:** In progress.
- **Baseline identity:** `2026-08-16-m5-gateway-real-data-pgbouncer`, baseline version 1, planner handoff 2026-08-16.
- **Execution baseline:** Branch `feature/ENVAS-8`, commit `894b46f` (albero pulito), 2026-08-16.
- **Active phase:** Chiusura (tutte le fasi completate; ledger in chiusura).
- **Last verified checkpoint:** Baseline validata (checkpoint 2026-08-16, fase 1 avviata).
- **Last successful checks:** `git status` pulito su `894b46f`; stack docker attivo (control-plane, gateway, pgbouncer, pgsql, redis, edge up).
- **Open blockers:** None.
- **Required approvals and gates:** Nessuna approvazione utente prevista (nessun cambiamento di requisiti concordati). Gate obbligatori: quality gate incrementale per fase, security gate finale cumulativo, `docker compose config`, `make test-go`, `make test-laravel`.
- **Next action:** Eseguire le fasi 1a/1b/1c in parallelo (tre subagent Go), poi verifica indipendente della fase 1.

## Planner baseline

### Problem statement

Il gateway Go (`apps/execution-plane`) espone le route di streaming protette dall'auth M4 (`internal/auth`) ma risponde `notImplemented`. Il loop di orchestrazione validato vive nello spike `internal/lab` con SQLite, team hardcoded (`general`), prompt fissi e un solo modello. M5 deve sostituire gli adapter hardcoded con dati reali del control plane: pgx su `pgbouncer:6432` (transaction pooling), risoluzione runtime di workspace, chat, team, orchestratore e membri da `teams`/`team_agents`/`agent_definitions`, default modello per ruolo da `models_defaults`, adapter fake filesystem per il workspace, e la stessa semantica di `delegate_task` dello spike (foreground, background con inject sintetico, depth, permission derivation, cancel propagation), senza cambiare il loop già validato.

### Research and evidence

Fonti lette integralmente prima della pianificazione:

- `apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md`: layout monorepo, pgbouncer per Go con `DATABASE_URL`, ruolo Go limitato (read: `workspaces`, `chats`, `teams`, `team_agents`, `agent_definitions`, `models_defaults`, `api_keys`; write: `completions` solo metadata), Go non migra mai.
- `apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md`: autorizzazione db post-handshake, nessun claim workspace/chat nel jwt, team risolto da `chat.team_id` con fallback al default di piattaforma.
- `apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md`: `delegate_task` (campi `description`, `prompt`, `subagent_type`, `task_id`, `background`), foreground `<task><task_result>`, background con inject sintetico, depth (`Subagent depth limit reached (1)...`), `deriveSubagentPermission` centralizzato, modello `subagent.model ?? parent.model ?? default_per_role`.
- `apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-streaming-interface.md`: envelope eventi §7.2.2; nessun endpoint run sincrono.
- `docs/envai-aaas-infra.md` §5-9: flusso handshake -> SELECT team/agenti -> risoluzione modello -> fake filesystem -> stream -> completions metadata.
- `docs/envai-aaas-progetto.md` §6.3-6.5, §7, §12: campi agente senza `max_tokens`, cascata modello con fallback silenzioso, roadmap (WS è fase 2).
- `docs/envai-aaas-orchestrazione.md`: semantica completa foreground/background/permessi/depth/modello/concorrenza/cancellazione.
- `docs/envai-aaas-direttive.md` §3-5: prompt runtime orchestratore e subagent con `{{member_names}}`, descrizione tool con `{{available_types}}`.
- Mappatura spike `internal/lab` (report codebase-analyzer): contratti XML esatti, `supportedSubagentTypes`, stato macchina task, pattern concurrency (session actor, errgroup, bounded bg scheduler), nessun depth/permesso/modello implementato (solo specifica).
- Mappatura gateway/auth (report codebase-analyzer): middleware M4 già collegato nel router, `Identity{UserID, KeyID}` nel context, body ripristinato per il downstream, `QueryRower` single-row, nessuna query team/models, lab non ha SSE/WS.
- Stato schema Postgres (migration lette): `workspaces`, `chats` (team_id nullable FK), `teams` (`orchestrator_id` FK composita), `team_agents` (position, role), `agent_definitions` (system_prompt, model nullable, mode, tools_enabled, permissions jsonb, can_write_*), `models` (released/deprecated/sunset), `models_defaults` (role -> model_id), `api_keys`, `signing_keys`. Non esistono tabelle `completions`, `wiki`, `skills`, `memory`.
- Piano M3 (`substrate/traces/plans/2026-08-13-m3-agent-team-definitions-model-catalog.md`): l'utente ha rifiutato le righe piattaforma in db; `envai-team-default` è una voce di catalogo sintetica da config; la risoluzione del team default è lasciata al runtime.
- `DevTeamDefault` (`dev:team-default`): crea team "Envai default team" del user `platform-default@example.com` con orchestrator `primary` + researcher/coder `leaf`, solo in ambiente local/testing, non in DatabaseSeeder.
- `compose.yaml`: pgbouncer già presente con `POOL_MODE: transaction`; gateway espone `DATABASE_URL`, `DIRECT_DATABASE_URL`, `REDIS_URL`, `JWKS_URL`, `SUBAGENT_DEPTH`, `SPRITES_API_URL`. `make test-go` gira nel container `gateway-dev` sul sorgente bind-mountato.
- Stack docker attivo e sano (control-plane, gateway, pgbouncer, pgsql, redis, edge up).

### Hypotheses, decisions, and rationale

- **H1 — nessuna modifica Laravel serve per M5.** Lo schema per team/agenti/modelli esiste già (M3); l'auth esiste già (M4). M5 è interamente Go. Verifica: `make test-laravel` resta verde senza delta php.
- **H2 — il fallback al team default di piattaforma è una definizione sintetica built-in in Go.** Coerente con la decisione M3 (nessuna riga piattaforma in db, voce sintetica da config) e con lo spike (team hardcoded). Quando `chat.team_id` è null (o il team puntato non esiste), il gateway usa un `TeamDefinition` built-in con orchestratore + membri di default e riporta `envai-team-default` come team effettivo in `completion.started`. Il team reale dal db resta il percorso primario.
- **H3 — trasporti M5 = SSE (native + OpenAI compatibile); WS resta 501.** La roadmap pone il websocket in fase 2 e il DoD di M5 non lo menziona. La route WS resta protetta da auth e risponde not implemented.
- **H4 — nessuna scrittura su `completions` in M5.** La tabella non esiste ancora (manca la migration, che è competenza del control plane e arriva con un task successivo). M5 conserva il registry in-memory delle completion (`cmpl_<id>`) con catena `parent_completion_id` e calcolo depth.
- **H5 — fake filesystem M5 = interfaccia + adapter workspace-scoped in-memory.** Le tabelle wiki/skills/memory non esistono (M7). M5 definisce l'interfaccia (`read`, `write`, `list`, `stat`) e inizializza un adapter per workspace; lo stato leggibile è vuoto. Nessun sql diretto dagli agenti.
- **H6 — provider LLM = interfaccia + client OpenRouter minimale in `internal/orchestrator`.** Lo spike `internal/lab` resta intatto con il suo provider; la produzione usa un `Provider` interface (risposta completa, non streaming per M5) con implementazione OpenRouter e fake nei test.
- **H7 — tool runtime M5 = solo `delegate_task` per l'orchestratore, nessun tool per i subagent.** L'adapter fake filesystem è inizializzato e disponibile al runtime, ma i tool file (read_wiki ecc.) arrivano con M7. La semantica di `delegate_task` dello spike resta identica.
- **H8 — il pool pgx è condiviso tra auth e orchestratore.** Una sola connessione `DATABASE_URL` (pgbouncer:6432); si aggiunge un costruttore in `auth` che accetta un pool già creato, senza cambiare il comportamento M4.
- **H9 — stringhe di contratto esatte dallo spike.** Riutilizzo dei wrapper XML e dei messaggi di errore dello spike (foreground `<task id state=completed|failed>`, background `<task state=running>` + inject `<background_task ...>`, `Background task updated`, `invalid_args`, unknown agent type), con il testo del limite di depth del DRC orchestrazione (`Subagent depth limit reached (1). Increase subagent_depth to allow nested subagents.`).
- **H10 — verificabilità senza rete LLM.** Tutti i test runtime usano provider fake; un test di integrazione opzionale gate-ato su env verifica l'accesso reale via pgbouncer (DoD "Accesso via PgBouncer è testato").

### Planned phases

#### Phase 1: fondazioni dati e contratti

- **Objective:** Livello dati e contratti pronti per il runtime: `TeamDefinition` e risoluzione da Postgres, cascata modelli, config subagent, permission derivation, interfaccia fake filesystem.
- **Planner predictions:**
  - `internal/orchestrator/doc.go` riscritto (contratto pacchetto); `internal/orchestrator/team.go` con `TeamDefinition`, `AgentDefinition`, `Member`; `internal/orchestrator/store.go` con store pgx (`ResolveTeam`, `LoadModelDefaults`, `ModelAvailable`), tutte le query scoped per user/workspace/chat; `internal/orchestrator/models.go` con cascata `request > config > default_per_role` e fallback silenzioso per modelli non disponibili; fallback team default built-in.
  - `internal/subagent/config.go` con `SUBAGENT_DEPTH` (default 1); `internal/subagent/permissions.go` con `deriveSubagentPermission` (intersezione, deny todowrite/task/primary_tools, `explore` readonly con grep/glob/list/read/webfetch/websearch); `internal/subagent/depth.go` con calcolo e messaggio limite.
  - `internal/fakesystem/doc.go` riscritto; `internal/fakesystem/filesystem.go` con interfaccia `Filesystem` (Read/Write/List/Stat scoped workspace) e adapter; `internal/fakesystem/memory.go` implementazione in-memory workspace-scoped.
  - Test unitari con `pgxmock` per lo store, test per cascata modello, permission derivation, depth, adapter.
  - Nessuna modifica a `internal/lab`, `internal/auth`, `internal/gateway` in questa fase (salvo l'overload `auth.NewDBWithPool` se richiesto in fase 3).
- **Proposed steps:**
  1. Definire i tipi `TeamDefinition`/`AgentDefinition`/`Member` con i campi dello schema (name, system_prompt, model nullable, mode, tools_enabled, permissions, config).
  2. Implementare lo store pgx: risoluzione team (chat.team_id -> team + orchestrator + membri ordinati per position, fallback built-in), default modelli per ruolo, disponibilità modelli.
  3. Implementare la cascata di risoluzione modello con fallback silenzioso.
  4. Implementare config subagent, permission derivation e depth.
  5. Implementare interfaccia e adapter fake filesystem.
  6. Scrivere test unitari per ogni unità.
- **Predicted verification:** `go build ./...`, `go vet ./...`, `go test ./...` (pacchetti nuovi) verdi nel container `gateway-dev`.
- **Completion criterion:** Tutti i test delle nuove unità passano e ogni query dello store è scoped per workspace/chat/utente; nessuna query non scoped.

#### Phase 2: runtime di orchestrazione con TeamDefinition reale

- **Objective:** Il loop orchestratore/subagent dello spike portato in produzione: registry completion per chat, loop parent, intercettazione `delegate_task`, foreground parallelo (errgroup), background con inject sintetico, context update su stesso `task_id`, cancel propagation, eventi envelope, provider LLM.
- **Planner predictions:**
  - `internal/orchestrator/runtime.go` (registry completion e sessioni per chat, avvio stream, cancel), `internal/orchestrator/loop.go` (loop parent con bound iterazioni/contesto), `internal/orchestrator/delegate.go` (intercettazione tool, foreground/background, update stesso task_id), `internal/orchestrator/prompts.go` (schema tool `delegate_task` da direttive §5, prompt orchestratore §3 con `{{member_names}}`, prompt subagent §4), `internal/orchestrator/events.go` (envelope §7.2.2 con i tipi emessi: `completion.started`, `orchestrator.plan`, `orchestrator.delegate`, `agent.started`, `agent.delta`, `agent.tool_call`, `agent.tool_result`, `agent.done`, `orchestrator.done`, `completion.done`, `completion.error`), `internal/orchestrator/provider.go` (interfaccia + client OpenRouter minimale), `internal/orchestrator/wrappers.go` (XML dello spike), `internal/subagent/loop.go` (loop child).
  - Semantica identica allo spike: foreground `<task id state="completed|failed"><task_result|task_error>`, background `<task state="running">` + inject `<background_task ...>` con direttiva anti-injection, `Background task updated`, `task_not_active`, `invalid_args`, unknown agent type senza child completion, errgroup all-settled, cancel dal parent a tutti i figli, niente inject dopo cancel.
  - Test con provider fake che replicano gli scenari dello spike: foreground, background inject, parallelo stesso turno, cancel, depth limit, permission derivation, cascata modello, update stesso task_id.
- **Proposed steps:**
  1. Emitter eventi + envelope + id (`cmpl_<id>`, `evt_<id>`).
  2. Provider interface + client OpenRouter (risposta completa).
  3. Loop parent con intercettazione tool e formattazione risultati.
  4. Loop child con context update FIFO e terminal states.
  5. Background: admission, wait goroutine, inject sintetico nella coda del parent.
  6. Registry `chat_id -> []child_completion_id` e cancel propagation.
  7. Depth dal `parent_completion_id`, permission derivation, risoluzione modello per ogni agente.
  8. Test fake-provider per tutti gli scenari.
- **Predicted verification:** `go test ./...` con `-race` verde; scenari foreground/background/parallelo/cancel/depth/permessi coperti da test deterministici senza rete.
- **Completion criterion:** Tutti gli scenari dello spike riprodotti con `TeamDefinition` reale (costruito dallo store) nei test; nessuna regressione nei pacchetti lab e auth.

#### Phase 3: collegamento al gateway, SSE e test pgbouncer

- **Objective:** Handler SSE (native + OpenAI compatibile) collegati al router dietro l'auth M4, wiring completo delle dipendenze, test di integrazione via pgbouncer.
- **Planner predictions:**
  - `internal/gateway/handler.go` (parse request, SSE native con envelope, SSE OpenAI-compat con chunk `envai.agent_*`), `internal/gateway/sse.go` (writer con Flusher, heartbeat, `[DONE]`), `internal/gateway/router.go` aggiornato (pool condiviso, store, fakesystem, provider, subagent depth), `internal/gateway/config.go` (env gateway: `SUBAGENT_DEPTH`), aggiornamento `router_test.go`, nuovi `handler_test.go`.
  - `internal/gateway/pgbouncer_integration_test.go` gate-ato su env (`ENVAI_PGBOUNCER_TEST=1` o DSN dedicato): connessione reale via `pgbouncer:6432`, risoluzione team e autorizzazione con dati creati via Laravel, verifica che nessuna migration parta da Go.
  - Route WS resta 501 (fase 2 roadmap). `cmd/gateway/main.go` invariato salvo wiring minimo.
  - Eventuale overload `auth.NewDBWithPool` per il pool condiviso (senza cambiare il comportamento M4).
- **Proposed steps:**
  1. Writer SSE + envelope.
  2. Handler nativo e OpenAI-compat con parse e propagazione cancel via request context.
  3. Wiring nel router con dipendenze reali.
  4. Test handler con fake provider/store e test router aggiornati.
  5. Test integrazione pgbouncer env-gated.
  6. Esecuzione: `docker compose config`, `make test-go`, `make test-laravel`, run del test pgbouncer contro lo stack.
- **Predicted verification:** `docker compose config` valido; `make test-go` verde (tutti i pacchetti); `make test-laravel` verde; test pgbouncer eseguito contro lo stack docker attivo e verde.
- **Completion criterion:** DoD verificato: team reali risolti, scope api key rispettato, flusso foreground/background con TeamDefinition reale, accesso via pgbouncer testato, nessuna migration da Go, nessun dato di workspace diverso caricato.

## Execution ledger

### Ledger rules

Checkpoint append-only con etichette `Planner prediction`, `Subagent claim`, `Orchestrator finding`, `Independently verified fact`. Il ledger registra solo eventi materiali. Le fasi restano `in-progress` finché i check indipendenti non passano.

### Phase 1 execution checkpoints

#### Checkpoint 2026-08-16T08:10:00Z: baseline validata, fase 1 avviata

- **Event:** Il piano rispetta lo schema living-plan (baseline congelata, ledger vuoto). Esecuzione avviata.
- **Planner prediction:** Nessuna modifica Laravel per M5 (H1); fondazioni Go per fase 1.
- **Subagent claims:** None.
- **Orchestrator finding:** Baseline esecuzione registrata: branch `feature/ENVAS-8`, commit `894b46f`, albero pulito. Riferimenti (3 DRC, 5 docs, migration, compose, lab, auth) letti integralmente; due report codebase-analyzer ottenuti (semantica spike e stato gateway/auth).
- **Independently verified facts:** `git status` clean; `docker info` 29.4.0 e stack attivo (control-plane, gateway, pgbouncer, pgsql, redis, edge); `git log --oneline -1` = `894b46f`.
- **Decision and impact:** La fase 1 parte in parallelo su tre subagent (1a orchestrator, 1b subagent, 1c fakesystem). Il fallback team default built-in (H2) resta la decisione di design registrata; nessuna approvazione utente richiesta perché non cambia requisiti concordati.
- **Next action:** Delegare 1a/1b/1c e verificare gli artefatti in modo indipendente.

#### Checkpoint 2026-08-16T08:55:00Z: fase 1 completata, quality gate QP1 PASS

- **Event:** Le tre unità della fase 1 (1a orchestrator, 1b subagent, 1c fakesystem) sono state verificate e superano il quality gate.
- **Planner prediction:** Fondazioni dati e contratti (tipi, store, cascata, config, permessi, adapter) con test pgxmock.
- **Subagent claims:** 1a: 17 test + 14 subtest pass, API esportata come da spec; 1b: 25 subtest pass, `DeriveSubagentPermission` esportato senza alias morto; 1c: 20 test pass anche con `-race` (in container one-off con gcc; gateway-dev non ha cgo).
- **Orchestrator finding:** Ispezione file per file di `store.go`, `models.go`, `defaultteam.go`, `team.go`, `permissions.go`, `config.go`, `memory.go`: query tutte scoped per user/workspace/chat, jsonb tollerante, fallback builtin conforme H2, prompt fedeli alle direttive §3/§4, adapter con deep-copy e normalizzazione path. Delta limitato ai 3 pacchetti previsti (20 file: 9 prod, 8 test, 3 doc).
- **Independently verified facts:** `git status` mostra solo i file previsti; `make go ARGS="build ./..."`, `make go ARGS="vet ./..."`, `make go ARGS="test -count=1 ./..."` tutti verdi (pacchetti nuovi + lab/auth/gateway intatti). Pacchetto qualità QP1 congelato: cursore = baseline `894b46f`, artefatto `m5-qp1/session-diff.bin` + `untracked.txt`, SHA-256 `a9df2fce15fa1bb64d6484849d97b8f16eb20651826eb187de99df0648f96b30`, classificazione e manifest regole coerenti. Review diretta (quality-gate) sul delta: verdetto PASS.
- **Decision and impact:** Cursore qualità avanzato a QP1. La fase 2 consuma l'API esportata (Store/TeamDefinition/cascata/DeriveSubagentPermission/fakesystem).
- **Next action:** Fase 2a (provider, eventi, id, wrapper XML, prompt) poi 2b (runtime loop).

### Phase 2 execution checkpoints

#### Checkpoint 2026-08-16T10:40:00Z: fase 2 completata, quality gate QP2 PASS

- **Event:** Runtime di orchestrazione (runtime, loop, delegate, background, child) + unità di supporto (provider/OpenRouter, eventi, wrapper, prompt, id) implementati e verificati; due cicli di correzioni gate-driven chiusi.
- **Planner prediction:** Fase 2 con semantica identica allo spike, test fake-provider per tutti gli scenari.
- **Subagent claims:** 2a: 60 test pass, stringhe byte-identiche allo spike; 2b: runtime completo con 21 file di test; fix successivi su provider_test (rune-boundary), registry_test (Runtime condiviso), race di cancel background (WaitGroup + `finish()` bounded wait).
- **Orchestrator finding:** Ispezione file per file di runtime.go/loop.go/delegate.go/background.go/child.go: depth guard applicato alla depth del delegante (root 0 -> child 1 permesso con limit 1), permission derivation con default explore fail-closed per member non configurati, errgroup all-settled in ordine originale, inject sintetico con direttiva, nessun inject dopo cancel. Trovata e corretta una race reale: `completion.done` poteva essere emesso mentre un child background emetteva ancora eventi; risolto con WaitGroup sul bgScheduler + wait bounded (5s) in `finish()`. Child loop in package orchestrator (non subagent) per evitare il ciclo di import — documentato.
- **Independently verified facts:** `make go ARGS="build|vet|test -count=1 ./..."` verdi (18 pacchetti); host race `-race -count=10` e stress mirato `-count=30` su cancel/registry tutti pass; coverage `84.9%` statements su internal/orchestrator; gofmt pulito. Quality gate dedicato QP2: FAIL (3 rilievi: conteggi file, rune-boundary test, registry test) -> correzioni delegate -> FAIL (conteggi stale) -> metadata corretti -> PASS. Pacchetto QP2 congelato: blob git `d01bb712db4de9b7e579eeebb23ac2adc836c35e` (32 file, 5153 insertions).
- **Decision and impact:** Cursore qualità avanzato a QP2. La fase 3 consuma `Runtime.Run`/`EventSink`/`Event` per i trasporti SSE e il wiring nel router.
- **Next action:** Fase 3: handler SSE (native + OpenAI compatibile), wiring router con pool condiviso, test pgbouncer, aggiornamento compose (env OpenAI).

#### Checkpoint 2026-08-16T11:20:00Z: variazione V-001, fase 3 ridotta

- **Event:** L'utente ha corretto lo scope: nessun gateway SSE in M5. La fase 3 pianificata (handler SSE + wiring router) è annullata; resta il test di integrazione pgbouncer, l'opzione minima fakesystem nel runtime e la verifica finale.
- **Planner prediction:** Fase 3 con handler SSE e riscrittura router.
- **Subagent claims:** None (fase 3a annullata prima della delega; nessun file creato — verificato).
- **Orchestrator finding:** `internal/gateway` invariato (router M4 intatto); il collegamento JWKS+Redis dell'M4 al gateway era già completo prima di M5. Lo scope residuo M5 è: adapter fakesystem per workspace nel runtime, test integrazione pgbouncer, verifica compose/test.
- **Independently verified facts:** `git status` mostra solo i file delle fasi 1-2 (53 voci attese, nessun file gateway nuovo).
- **Decision and impact:** Variazione V-001 registrata con approvazione utente esplicita. Nessuna modifica a compose.yaml richiesta (OPENROUTER_* non servono senza trasporti).
- **Next action:** Delegare opzione fakesystem runtime + test integrazione pgbouncer; creare fixture dati via Laravel; eseguire le verifiche finali.

#### Checkpoint 2026-08-16T13:10:00Z: fase 3 completata, quality QP3/QP4 PASS, security PASS

- **Event:** Opzione fakesystem nel runtime, test di integrazione pgbouncer, fix infrastrutturale pgbouncer in compose, correzioni security-driven, verifica finale e chiusura dei gate.
- **Planner prediction:** Fase 3 (ridotta da V-001) con test pgbouncer e verifica finale.
- **Subagent claims:** go-dev: SetFilesystem/Filesystem/runState.fs + NewDBWithPool + 6 test pgbouncer env-gated + test lazy pool. docker-specialist: LISTEN_ADDR/LISTEN_PORT 6432 + AUTH_TYPE scram-sha-256 in compose, verificato con connessione reale. go-dev (correzioni security): cap foreground 16 per turn + gate concorrenza 16 + drainQueue con test dedicati.
- **Orchestrator finding:** Due bug reali scoperti dalla verifica: (1) pgbouncer ascoltava su 5432 interno mentre compose pubblica 6432 -> fixed con LISTEN_PORT; (2) auth md5 vs Postgres 18 scram -> fixed con AUTH_TYPE scram-sha-256. Security review ha bloccato su: amplificazione DoS delle deleghe foreground (ora cap 16/turn + gate 16) e leak di child background accodati mai avviati alla cancel (ora drainQueue in finish + branch difensivo nella promotion). Fixture dati create via Laravel (tinker con modelli Eloquent): user owner+other, workspace, chat con team e chat senza team, agent definitions orchestrator/researcher/coder, team con membri, api key.
- **Independently verified facts:** 6/6 test pgbouncer PASS contro lo stack reale (risoluzione team, fallback null-team builtin, cascata modelli, isolamento cross-user con ErrChatNotFound/ErrWorkspaceDenied/ErrChatDenied, foreground/background runtime con TeamDefinition reale e usage aggregato 56/86 token). `docker compose config --quiet` OK; `make test-go` verde (18 pacchetti); `make test-laravel` 1588 passati / 1 risky preesistente (router compatibility gating, fuori delta) / 0 falliti; race `-count=10` + stress mirato `-count=30` verdi; gofmt pulito. Pacchetti qualità: QP3 (blob `a82b5ef99bec1e4d5e07bf51596ce2171accadc0`, review diretta PASS), QP4 correzioni security (blob `70585ae241cd522fd19cda6f3b27ce15cdd00dc3`, review diretta PASS). Security cumulativa dedicata: primo giro BLOCKED (2 rilievi) -> correzioni -> secondo giro PASS (blob `7527e3d533ad54e45c7986039e969a3be8f37356`). Verifica finale: pacchetto security e tree corrente coincidono (`c5ec6966c116a2c4a8740e816571e7d28c7068df`).
- **Decision and impact:** Nessuna approvazione utente richiesta per le correzioni (hardening entro lo scope concordato, nessun cambiamento di requisiti). Trasporti SSE/WS e completions metadata restano ai task successivi (V-001).
- **Next action:** Chiusura del piano e operation record.

## Plan-variation ledger

### Variation V-001: trasporti SSE fuori scope M5

- **Baseline reference:** Fase 3 pianificata con handler SSE (native + OpenAI compatibile), writer SSE e riscrittura del router. Il planner baseline prevedeva che il collegamento al gateway comprendesse i trasporti streaming.
- **Discovered evidence:** Istruzione esplicita dell'utente (2026-08-16): non implementare il gateway SSE; limitarsi allo scope M5 (dati reali via pgbouncer, TeamDefinition reale, adapter fake filesystem, collegamento auth M4, conservazione della semantica dello spike). I trasporti SSE/WS arrivano con un task successivo.
- **Decision:** Accettata. La fase 3 è ridotta a: opzione minima del runtime per l'adapter fake filesystem per workspace, test di integrazione env-gated su pgbouncer (risoluzione team con dati reali creati via Laravel, cascata modelli, isolamento tra utenti, query auth via pool condiviso, flusso foreground/background con TeamDefinition reale e provider fake), e verifica finale (docker compose config, make test-go, make test-laravel). Nessun file handler/SSE nel gateway; le route di streaming restano `notImplemented` (501) dietro l'auth M4.
- **Scope and downstream impact:** Nessuna modifica a internal/gateway (router invariato); `DIRECT_DATABASE_URL` resta dichiarato in compose ma senza consumer in M5 (documentato). Il DoD resta coperto: "flusso foreground/background dello spike con TeamDefinition reale" è provato dal test di integrazione con lo Store reale via pgbouncer.
- **Approval:** Autorizzazione utente esplicita (istruzione diretta), nessun gate aggiuntivo.
- **Resolution:** Checkpoint fase 3 (in corso).

## Closure evidence

### Final outcome

Tutte le fasi pianificate sono completate o esplicitamente ridotte da variazione approvata (V-001). Il gateway Go ora risolve TeamDefinition reali da Postgres via pgbouncer, conserva la semantica dello spike (foreground, background con inject sintetico, depth, permission derivation, cancel propagation) e inizializza l'adapter fake filesystem per workspace. DoD verificato con test di integrazione contro lo stack reale e dati creati via Laravel.

### Quality and security evidence

- QP1 (fase 1, review diretta): PASS. Artefatto `a9df2fce15fa1bb64d6484849d97b8f16eb20651826eb187de99df0648f96b30`.
- QP2 (fase 2, quality-gate dedicato, 3 cicli di correzione): PASS. Blob `d01bb712db4de9b7e579eeebb23ac2adc836c35e` (32 file, 5153 insertions). Correzioni: conteggi/metadata, rune-boundary test, registry test con Runtime condiviso, race cancel background (WaitGroup + bounded wait).
- QP3 (fase 3, review diretta): PASS. Blob `a82b5ef99bec1e4d5e07bf51596ce2171accadc0` (6 file, 490 insertions).
- QP4 (correzioni security, review diretta): PASS. Blob `70585ae241cd522fd19cda6f3b27ce15cdd00dc3` (5 file, 601 insertions).
- Security cumulativa dedicata: primo verdetto BLOCKED (DoS amplificazione foreground; leak child accodati alla cancel) -> correzioni delegate e verificate -> verdetto finale PASS su blob cumulativo `7527e3d533ad54e45c7986039e969a3be8f37356` (58 file, 8686 insertions). Verifica finale: hash cumulativo e tree corrente `c5ec6966c116a2c4a8740e816571e7d28c7068df` coincidenti.
- Verifiche canoniche: `docker compose config --quiet` OK; `make test-go` verde; `make test-laravel` 1588 passati / 0 falliti (1 risky preesistente fuori delta); integrazione pgbouncer 6/6; race `-count=10` e stress `-count=30` verdi; coverage orchestrator 84.9% (limite: nessuna soglia Go imposta dal repo).

### Operation record

`apps/control-plane/substrate/traces/operations/2026-08-16-m5-gateway-real-data-pgbouncer.md` (creato dopo la chiusura del piano).
