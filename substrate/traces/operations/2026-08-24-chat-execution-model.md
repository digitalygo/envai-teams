---
status: completed
created_at: 2026-08-24
updated_at: 2026-10-05
files_edited:
  - Makefile
  - apps/execution-plane/cmd/gateway/main_test.go
  - apps/execution-plane/go.mod
  - apps/execution-plane/go.sum
  - apps/execution-plane/internal/atp/lifecycle_test.go
  - apps/execution-plane/internal/atp/scenario_test.go
  - apps/execution-plane/internal/atp/schema_test.go
  - apps/execution-plane/internal/chat/drain_test.go
  - apps/execution-plane/internal/chat/evict_test.go
  - apps/execution-plane/internal/chat/helpers_test.go
  - apps/execution-plane/internal/clienttools/broker.go
  - apps/execution-plane/internal/clienttools/broker_test.go
  - apps/execution-plane/internal/gateway/capabilities.go
  - apps/execution-plane/internal/gateway/handlers_test.go
  - apps/execution-plane/internal/orchestrator/background_test.go
  - apps/execution-plane/internal/orchestrator/background_update_test.go
  - apps/execution-plane/internal/orchestrator/clienttools_test.go
  - apps/execution-plane/internal/orchestrator/compact.go
  - apps/execution-plane/internal/orchestrator/delegate_foreground_test.go
  - apps/execution-plane/internal/orchestrator/helpers_test.go
  - apps/execution-plane/internal/orchestrator/lifecycle.go
  - apps/execution-plane/internal/orchestrator/lifecycle_gate_test.go
  - apps/execution-plane/internal/orchestrator/lifecycle_test.go
  - apps/execution-plane/internal/orchestrator/runtime_test.go
  - apps/execution-plane/internal/orchestrator/tools_test.go
  - compose.yaml
  - debug-ui/README.md
  - debug-ui/ack-controls.test.mjs
  - debug-ui/coverage-cli.test.mjs
  - debug-ui/coverage-mapping.test.mjs
  - debug-ui/coverage-report.mjs
  - debug-ui/event-logic.test.mjs
  - debug-ui/index.html
  - debug-ui/render-safety.test.mjs
  - debug-ui/test-harness.mjs
  - debug-ui/test-harness.test.mjs
  - debug-ui/tool-calls.test.mjs
  - docs/envai-api-sdk-foundation.md
  - apps/execution-plane/internal/chat/manager.go
  - apps/execution-plane/internal/chat/chat.go
  - apps/execution-plane/internal/chat/stream.go
  - apps/execution-plane/internal/chat/manager_test.go
  - apps/execution-plane/internal/chat/chat_test.go
  - apps/execution-plane/internal/chat/fork_test.go
  - apps/execution-plane/internal/chat/workspace_fs_test.go
  - apps/execution-plane/internal/chat/manager_provision_test.go
  - apps/execution-plane/internal/gateway/handlers.go
  - apps/execution-plane/internal/gateway/router.go
  - apps/execution-plane/internal/auth/database.go
  - apps/execution-plane/internal/auth/middleware.go
  - apps/execution-plane/internal/orchestrator/events.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/loop.go
  - apps/execution-plane/internal/orchestrator/delegate.go
  - apps/execution-plane/internal/orchestrator/child.go
  - apps/execution-plane/internal/orchestrator/background.go
  - apps/execution-plane/internal/orchestrator/ids.go
  - apps/execution-plane/cmd/gateway/main.go
  - packages/contracts/openapi.yaml
  - packages/contracts/events.json
  - packages/contracts/README.md
  - packages/contracts/EXAMPLES.md
  - infra/edge/Caddyfile
  - docs/agent-team-protocol.md
  - docs/envai-aaas-progetto.md
  - docs/envai-aaas-infra.md
  - docs/envai-aaas-orchestrazione.md
  - docs/envai-aaas-subagent-lab.md
  - docs/envai-aaas-direttive.md
  - AGENTS.md
files_edited_extra:
  - apps/execution-plane/internal/run/ (rimosso)
rationale:
  - "Il concetto di run duplicava il chat nella surface pubblica; la direttiva DRC-envai-aaas-chat-execution-model lo rimuove prima che esista una UI client, rendendo il chat l'unica entita di esecuzione."
  - "Allineare gli eventi ATP emessi al contratto e chiudere coerentemente turni e agenti, con stati e consumi corretti nella debug UI."
supporting_docs:
  - "DRC-envai-aaas-chat-execution-model.md"
  - "EXP-one-chat-one-history-many-turns.md"
  - "substrate/traces/plans/2026-09-30-atp-event-conformance.md"
  - "docs/agent-team-protocol.md"
  - "docs/envai-api-sdk-foundation.md"
  - "packages/contracts/events.json"
  - "https://github.com/digitalygo/1-1-5-envai-aaas/pull/38"
---

# Modello di esecuzione basato sul chat: rimozione del concetto di run

## Summary of changes

Il concetto di run e rimosso dall'execution plane Go, dai contratti e dalla documentazione. Il chat e l'unica entita di esecuzione: un chat possiede una history continua, una sequenza eventi monotona e al massimo un turno attivo. Il pacchetto `internal/run` e dissolto nel nuovo `internal/chat`; gli endpoint run sono sostituiti da `/api/v1/chats/{chat_id}`; l'envelope eventi rinomina `run_id` in `chat_id` e aggiunge `turn_id` (completion id orchestratore `cmpl_<ulid>`); gli eventi `run.*` diventano `turn.*`.

## Technical reasoning

Con una mappatura uno-a-uno tra chat e run, esporre due identificatori ripeteva lo stesso concetto due volte nello standard. Il chat era gia la chiave di isolamento (`chat.team_id`, `completions.workspace_id` + `chat_id`), quindi nessuna migration control plane e necessaria. Il turno si apre quando il gateway accetta un messaggio e termina solo con l'evento terminale dell'orchestratore (`turn.completed`, `turn.cancelled` o `turn.failed`); il completion id orchestratore identifica il turno, eliminando il `turn_<ulid>` separato. I guard di loop (`maxChildIterations`, `loopEscalateAfter`) gia si azzeravano per turno e restano invariati.

Scelte chiave:

- Il pacchetto `internal/run` diventa `internal/chat` con `Manager` (mappa per `chat_id`, single-flight su `GetOrCreate`, nessun TTL) e `Chat` (history, buffer eventi, sequenza, turno attivo, usage cumulativo).
- L'auth risolve il target chat dal path (`DB.ResolveChatTarget`, fail-closed 404 senza existence leak) e il middleware si riduce alla sola autenticazione bearer; i routing identifier `workspace_id`/`chat_id` escono dai body.
- Fork: il client crea prima il chat destinazione sul control plane; il gateway valida stessa workspace + stesso utente, history vuota, nessun turno attivo, non gia fork-inizializzato (else 422) e copia solo la history (deep copy), senza eventi/seq/subscriber/usage.
- `runtime.Run` e i tipi `runState`/`activeRun`/`childRun` sono ridenominati (`ExecuteTurn`, `turnState`, `activeTurn`, `childTask`) perche il termine run non deve sopravvivere come concetto di lifecycle conversazionale.

## Impact assessment

- Breaking: l'intera surface execution migra da `/api/v1/runs*` a `/api/v1/chats/{chat_id}`; restore, close, list e status spariscono. La riconnessione e solo replay `GET /api/v1/chats/{chat_id}/events?after=<seq>`.
- `packages/contracts/openapi.yaml` sale a `2.0.0`; `events.json` a envelope `v: 2`.
- Edge: `/api/v1/chats*` e `/api/v1/capabilities` verso `gateway:8081`; `/api/v1/workspaces*` resta sul control plane.
- Usage per chat e informativo (SUM sulle righe `completions`), nessun budget cumulativo: un chat non viene mai scaduto, throttlato o rifiutato per turni/usage/history accumulati.
- Stato chat in memoria, single-process: su restart graceful i turni attivi vengono chiusi con `turn.failed{code:"interrupted"}`; history e buffer eventi non sopravvivono a un crash hard (limite documentato, ereditato dal modello in-memory precedente).

## Validation steps

- `docker compose run --rm gateway-dev go build ./...`: PASS.
- `docker compose run --rm gateway-dev go test ./... -count=1`: 20/20 package ok, 0 fail.
- Grep accettazione `grep -riE "run_id|/api/v1/runs" packages/contracts docs apps/execution-plane`: nessun match.
- `test ! -d apps/execution-plane/internal/run`: vero (pacchetto dissolto).
- `git diff --check`: clean.
- `python3 -m json.tool packages/contracts/events.json`: OK; `openapi.yaml` valido (YAML).
- Diff ispezionato indipendentemente: nessun file fuori ambito; `substrate/` (direttive/expectations/traces) non modificato salvo questo record.

## Security review

Security review dedicata (statica): **BLOCKED** con un finding Medium. La rimozione del TTL elimina il meccanismo di reclamazione memoria: i chat non vengono mai evictati e la history cresce senza limite (inclusi i turni falliti/annullati), quindi un client autenticato puo far crescere la memoria del gateway senza bound (DoS). Il finding non e risolvibile dentro i vincoli: la direttiva fissa vieta di scadere/throttlare/rifiutare un chat per history accumulata e vieta i timer di expiry. Il buffer eventi e gia limitato (`MaxBufferedEvents`), la history inviata all'LLM e gia ridotta (`boundHistory`); resta aperto il tema dello stato chat durevole (Redis/Postgres) come follow-up separato, che richiede decisione di prodotto sullo storage del contenuto conversazionale.

## Conclusione

Implementazione completa e verificata (build, test, grep). Il gate di sicurezza resta BLOCKED per il finding Medium documentato sopra, intrinseco al vincolo "mai scadere un chat" e non risolvibile senza una decisione architetturale separata sullo stato durevole.

## Update 2026-08-24: persistenza duratura, restore e compaction

### Summary of new work

La direttiva e stata corretta e l'implementazione riallineata: trace metadata only di ogni evento (`chat_events`), contesto conversazionale persistito con contenuto e idratato al load (`chat_contexts`), restore client-driven con `orchestrator_context` nel body, compaction token based all'80% della context window con emissione `agent.context.compacting/compacted`, eviction idle a 24h solo dalla RAM. Il prune durevole e di proprieta Laravel (job dedicati su cron giornaliero, retention 30 giorni eventi / 14 contesto). AGENTS.md ora vieta DDL fuori dalle migration Laravel.

### Technical reasoning specific to the update

Il modello precedente teneva history ed eventi solo in RAM: su sistema distribuito restart e rolling deploy perdevano la conversazione. La correzione fa del Postgres la source of truth in due livelli separati (audit senza contenuto, contesto con contenuto compattato), mantenendo `completions` metadata only. La compaction esistente era solo troncamento silenzioso: ora scatta sulla soglia di token totali del prompt (`CHAT_CONTEXT_WINDOW_TOKENS`, default 128k; soglia 0.8) e il compact sostituisce il contesto persistito invece di accumulare storico.

### Impact assessment

- Nuove tabelle `chat_events` / `chat_contexts` (migration Laravel, FK cascade su chats); Go scrive via pgbouncer senza DDL.
- Nuovo endpoint `POST /api/v1/chats/{chat_id}/restore`; capability `restore` riaggiunta ai contratti.
- Config Go: `CHAT_CONTEXT_WINDOW_TOKENS`, `CHAT_COMPACTION_THRESHOLD`, `CHAT_IDLE_EVICT`, `CHAT_TRACE_*`. Config Laravel: `envai.chats.event_retention_days` (30), `envai.chats.context_retention_days` (14).
- Il finding security Medium della review precedente (memoria non limitata) e mitigato dall'eviction 24h e dal contesto compattato; resta il prune Laravel come garanzia di retention sui dati durevoli.

### Validation steps

- `make test-go -count=1`: 22/22 package ok (nuovi: `internal/trace`, `internal/chatcontext`).
- `make pint`: PASS; test Pest nuovi 17 passed (schema, prune job, config); suite completa Laravel 1654 passed.
- Grep accettazione `run_id|/api/v1/runs`: nessun match; contratti JSON/YAML validi.
- Diff ispezionato: nessun file fuori ambito; unica modifica substrate e la direttiva commissionata.

## Update 2026-09-30: conformità degli eventi ATP e lifecycle

### Summary of new work

Completato il punto 1 approvato dall'utente: payload ATP conformi, capabilities aderenti agli eventi emessi, lifecycle coerente e stati/consumi corretti nella debug UI. Il [piano di esecuzione](../plans/2026-09-30-atp-event-conformance.md) conserva baseline, decisioni, correzioni e prove indipendenti.

### Technical reasoning specific to the update

La conformità non era soltanto sintattica: start senza chiusura, callback tardivi e doppio conteggio rendevano lo stream ambiguo. Un coordinatore per turno serializza ammissione ed emissione, congela usage e metadata alla finalizzazione e chiude ogni istanza avviata prima del terminale del turno. La grace di cancellazione è di cinque secondi; i risultati osservati entro la chiusura vengono contabilizzati, quelli successivi non possono alterare il risultato. Il broker pubblica il risultato dopo l'evento e senza mantenere il proprio mutex durante callback esterni. Lo shutdown entra in drain, interrompe i turni e attende prima dell'uscita.

La suite `internal/atp` valida replay serializzati e frame SSE reali contro `events.json#/$defs/Event`, con format assertions e dipendenza Go test-only. Le metriche di compaction diventano campi opzionali tipizzati, senza rendere permissivi i payload noti. La debug UI distingue esiti completed/failed/cancelled, risultati tool e timeout, rende autorevole il terminale SSE e separa dettagli agente dai totali turno/chat.

### Impact assessment

- Restano 28 tipi dichiarati; capabilities annuncia i 17 emessi. Nessun nuovo producer per plan, reasoning, artifact, escalation, approval, tool delta o `agent.failed`.
- Root instance nuova per turno, `agent.done` anche per l'orchestratore e `agent.text.done` anche per i child completati. Ogni `agent.started` riceve una sola chiusura.
- Usage completo ovunque; durata chat come somma delle durate dei turni, senza idle. I totali restano residenti, non billing durevole. Tariffe e accounting Sprite di sessione preservati.
- `steer` resta recording-only e non viene più annunciato come feature semantica. Target espliciti malformati, incluso vuoto, ricevono 422; nuovi messaggi durante drain ricevono 503 `server_error` / `gateway_draining`.
- Contratti montati read-only nel solo container `gateway-dev`; `make test-debug-ui` aggiunto a `make test`.
- Replay durevole, epoch/cursor, attach atomico, idratazione fail-closed e consegna steer all'LLM restano fuori ambito. Nessuna migration, modifica ai permessi, deploy, commit o push.

### Validation steps

- Verifica indipendente `make test`: 25 package Go, 2476 test Laravel passati con 8388 assertion e 13 skip condizionali pre-esistenti, 80 test UI passati senza skip.
- Suite Go nativa completa con `-race -count=1`, vet, build, formatting, Compose config e `git diff --check`: PASS. Race verificata su Go 1.27.1 host; suite canonica nel container Go 1.26.6.
- Coverage del delta: Go 708/743 statement nei blocchi che intersecano righe modificate, 95,29%; UI inline 399/399, harness 171/171 e reporter 240/240, tutti 100%. Documentazione e configurazione non eseguibile: coverage N/A, con controlli strutturali e di integrazione.
- Browser smoke deterministico senza chiavi o provider: esito child fallito, tool in errore, escaping come testo, compaction, dedupe e totali separati verificati.
- Quality gate e security review focalizzata: PASS sul package congelato `/tmp/atp-priority1-review-r1`, 54 file, manifest SHA-256 `7f0cbfa0ddd8324ac9fc2b91ba357973f25dac3b0efc5092e2f1cced606337bf`.
- Dopo i gate sono cambiati soltanto tre file Markdown: corretti gli identificatori/payload illustrativi in due file e una spaziatura strutturale nel documento ATP. Verificati indipendentemente 25/25 esempi SSE; il writer ha validato anche l'envelope e la sequenza smoke di 14 eventi. Nessuna deriva eseguibile rispetto al package revisionato.
- Rimossa la risorsa server locale di smoke, le tab browser temporanee, gli artifact coverage dentro il repo e i due volumi cache Go creati dal task. I servizi utente pre-esistenti e `.ai-telemetry/` sono stati preservati.

Le garanzie riguardano chiusura logica e snapshot osservati: dipendenze che ignorano la cancellazione possono sopravvivere alla grace e produrre costi esterni non ancora osservati. Non è stata effettuata una verifica live in produzione.

## Update 2026-10-05: correzioni lint dei test ATP

### Summary of new work

Il delta ATP e i report di ricerca sono stati committati e pubblicati nella [PR 38 verso alpha](https://github.com/digitalygo/1-1-5-envai-aaas/pull/38). Su autorizzazione dell'utente sono stati corretti i tre finding CI nei test ATP, senza cambiare assert, fixture, skip o codice di produzione.

### Technical reasoning specific to the update

La negazione della congiunzione nel controllo di ordinamento usa ora i confronti inversi equivalenti. Due chiusure differite di risorse read-only dichiarano esplicitamente di ignorare l'errore di cleanup, seguendo la convenzione esistente. Non sono state introdotte soppressioni lint o nuove garanzie runtime.

### Impact assessment

La correzione interessa soltanto tre righe in `internal/atp/lifecycle_test.go`, `schema_test.go` e `scenario_test.go`. Coverage di produzione N/A: nessuna riga eseguibile di produzione modificata; i test di ordinamento, compilazione schema e SSE coprono i percorsi interessati. Nessuna nuova superficie applicativa richiede un gate di sicurezza.

Il merge rimane soggetto alle protezioni del branch: `alpha` richiede una review CODEOWNER approvata, la PR richiede la review di `lucanori` e l'auto-merge è disabilitato. Questa registrazione documenta la verifica locale prima del push correttivo, non un merge già avvenuto.

### Validation steps

- Diff e contenuto dei tre file ispezionati indipendentemente: tre modifiche mirate, nessuna deriva di produzione o indebolimento dei test.
- `make test-go`: tutti i 25 package passati, incluso il package ATP.
- `golangci-lint v2.13.2 run --timeout 8m ./...` in container Podman rootless con checkout read-only: zero issue.
- `gofmt -l` e `git diff --check`: PASS; `quality-gate-a`: PASS.
- Le risorse temporanee di verifica non risultano più presenti; `.ai-telemetry/` e i servizi pre-esistenti sono preservati.
- Il [piano ATP aggiornato](../plans/2026-09-30-atp-event-conformance.md) conserva il gate locale e il successivo handoff: commit correttivo `877327c` pushato, tutti i sei check CI passati, merge ancora `BLOCKED` per `REVIEW_REQUIRED` senza review presenti. La review di `lucanori` resta richiesta; `alpha` è ancora a `d952587`.
