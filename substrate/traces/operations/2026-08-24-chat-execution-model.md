---
status: completed
created_at: 2026-08-24
updated_at: 2026-11-13
files_edited:
  - apps/execution-plane/internal/atp/lifecycle_test.go
  - apps/control-plane/tests/Unit/Configuration/CompactionDeploymentConfigurationTest.php
  - docs/concepts/chats-and-turns.md
  - apps/execution-plane/internal/auth/stream_reauthorization_test.go
  - apps/execution-plane/internal/chat/compact_test.go
  - apps/execution-plane/internal/gateway/cron_test.go
  - apps/execution-plane/internal/gateway/restore_test.go
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md
  - apps/execution-plane/internal/lab/constants.go
  - apps/execution-plane/internal/lab/parent.go
  - apps/execution-plane/internal/lab/slice2_test.go
  - apps/execution-plane/internal/orchestrator/full_history_test.go
  - apps/execution-plane/internal/orchestrator/compact_config_test.go
  - docs/reference/configuration.md
  - docs/reference/environment-variables.md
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
  - "Sincronizzare il test ATP con l'evento asincrono di consegna, senza modificare gli assert di lifecycle o il codice di produzione."
  - "Recepire la richiesta di Luca nella PR 58: default di compaction al 65 percento, preservando gli override espliciti e la history completa."
  - "Rimuovere il taglio silenzioso delle richieste provider a 48 messaggi o 256 KiB e rendere configurabile la soglia del compact tramite Compose, su richiesta esplicita dell'utente."
  - "Il concetto di run duplicava il chat nella surface pubblica; la direttiva DRC-envai-aaas-chat-execution-model lo rimuove prima che esista una UI client, rendendo il chat l'unica entita di esecuzione."
  - "Allineare gli eventi ATP emessi al contratto e chiudere coerentemente turni e agenti, con stati e consumi corretti nella debug UI."
supporting_docs:
  - "https://github.com/digitalygo/envai-teams/actions/runs/43466311736/job/132026261184"
  - "https://github.com/digitalygo/envai-teams/pull/58#issuecomment-6849553994"
  - "substrate/traces/research/2026-09-30-chat-compaction-review.md"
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

## Update 2026-11-12: contesto integrale e soglia configurabile

### Summary of new work

Rimossi i limiti di 48 messaggi e 256 KiB dalla costruzione delle richieste parent nel runtime e nel laboratorio. Su conferma esplicita dell'utente, la [direttiva chat](../../../apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md) ora vieta anche il troncamento di fallback. Il successivo ampliamento richiesto espone `CHAT_COMPACTION_THRESHOLD` nel servizio `gateway` di `compose.yaml`, con default `0.8` e override dall'ambiente della shell o del deployment.

### Technical reasoning specific to the update

La [ricerca sulla compaction](../research/2026-09-30-chat-compaction-review.md) aveva individuato la perdita silenziosa di messaggi e del compact prima della soglia token. Il builder ora invia l'intera history corrente, mantiene ordine e binding dei tool e conserva la copia profonda in produzione. Compaction disabilitata, fallita o vuota non introduce un taglio alternativo. Rimossa anche la condizione fissa da 256 KiB nell'ammissione degli allegati, senza alterare finestra conservativa del modello, minimo tra i membri, controlli di formato, capability o risorse dei file.

Il parser della soglia esisteva già: viene collegato a Compose, non riscritto. Le impostazioni non segrete restano fuori da `.env` e `.env.example`. La documentazione dichiara il range `(0, 1]`; la gestione preesistente dei valori fuori range non cambia.

### Impact assessment

- Baseline `ba021aa61e30e379880f809d45f90e5d3564d43e`, branch `feature/user-company-projects` confermato dall'utente e sincronizzato prima del lavoro. Preservati `.ai-telemetry/` e l'eseguibile non tracciato `apps/execution-plane/coding-load-test`.
- Nessuna modifica a parser o algoritmo del compact, deduplicazione/error hygiene dei child, limiti degli output tool, API, schema, autorizzazione, billing o retention. Il laboratorio invia la propria history completa senza acquisire un nuovo compactor.
- Le richieste possono essere più grandi: restano applicabili gli errori espliciti del provider e i controlli conservati, senza dichiarare memoria globalmente limitata o compact infallibile.
- Nessun deploy, riavvio applicativo, commit, push, provider live o mutazione di database. La nuova configurazione richiede la ricreazione del gateway nel deployment interessato.

### Validation steps

- Suite Go completa indipendente via root `make test-go ARGS="-race -count=1"`, usando Podman rootless con override effimero, GCC per race, rete disabilitata e mount read-only dei contratti e degli esempi: PASS, anche dopo l'aggiunta della soglia.
- `make go ARGS="vet ./..."` e `make go ARGS="build ./..."`: PASS. Build verificata dopo la modifica di produzione; la successiva estensione aggiunge solo configurazione, documentazione e test.
- Regressioni: history oltre ciascun vecchio limite, streaming e non-streaming, ordine e argomenti dei tool, compact e coda lunga, copie profonde, compact disabilitato/fallito/vuoto, ammissione allegati oltre 256 KiB e rifiuto esplicito per finestra del membro. Il vecchio test del laboratorio è adattato al builder con copertura conservata del caso piccolo e casi aggiuntivi, non indebolito.
- Nuovi test di configurazione: soglia non impostata, vuota, `0.8` e `0.65`; override letto da `NewRuntime` e trigger effettivo differente sulla stessa history. Render Compose indipendente, con ambiente ripulito e senza stampare segreti: rispettivamente `0.8`, `0.8`, `0.8`, `0.65`.
- Coverage indipendente delle tre righe eseguibili di produzione aggiunte o modificate: 3/3, 100%. Copertura complessiva dei package: orchestrator 90.9%, laboratorio 66.0%, distinta dalla copertura del delta. Documentazione e mapping Compose: coverage N/A, con lint e verifica semantica dell'interpolazione.
- `markdownlint --disable MD013` sui documenti di prodotto, verifica link relativi della direttiva e `git diff --check`: PASS. Per questo record storico, lint con `MD024` disabilitato perché lo schema operativo ripete le stesse sottosezioni per ciascun aggiornamento datato. Prima della chiusura sono passati sia il giudizio di qualità sia la review di sicurezza, inclusa l'estensione della soglia. Manifest finale di 11 file SHA-256 `48bad244b614d61af03d9095d36b9eb9825541c2378b307b9b4f081f38dda8b4`, ricontrollato senza drift; questo record operativo è escluso dai gate.
- Evidenze locali in `/tmp/envai-context-check/`: `final-leader-verification.log`, `final-leader-coverage.out`, `leader-compose-threshold.json` e `final-leader-manifest.json`. Rimosse immagini di verifica, volumi cache e ogni risorsa del progetto Compose effimero; nessun container, volume o network del task rimane.

### Follow-up 2026-11-12: soglia Compose al dieci percento

Dopo il commit e push `278945b`, l'utente ha chiesto di aggiornare il branch corrente e impostare la soglia al 10%. Il branch `feature/user-company-projects` è avanzato in fast-forward a `1a5dc285f4fb1c7caf9489e1f62b9a9f7c7d7482`, che risolve la finestra dal modello selezionato; le modifiche remote sono preservate e diventano la nuova baseline.

Il solo cambiamento operativo è il fallback `CHAT_COMPACTION_THRESHOLD` del gateway in `compose.yaml`, da `0.8` a `0.1`, mantenendo gli override espliciti. Le due righe dei riferimenti di configurazione distinguono il fallback Go invariato `0.8` dal fallback Compose `0.1`. `.env` resta riservato ai segreti e non viene modificato; la chiave non era presente né nel suo contenuto né nell'ambiente della shell.

Verifica indipendente: il render Compose con variabile assente, vuota, `0.1` e `0.65` restituisce rispettivamente `0.1`, `0.1`, `0.1` e `0.65`; il render della configurazione locale effettiva restituisce `0.1`. Stampato soltanto quel valore, mai la configurazione contenente segreti. Lint Markdown, `git diff --check` e quality gate: PASS. Test eseguibili e coverage N/A per il delta di sola configurazione e documentazione; il comportamento dell'interpolazione è verificato staticamente. Nessuna nuova superficie di sicurezza: invariati segreti, privilegi, confini di autorizzazione e rete. Non sono stati avviati container, modificati test o codice, né eseguiti riavvii, commit o push per questo follow-up; l'applicazione del valore a un gateway già avviato richiede la sua ricreazione.

### Gateway recreation requested: preflight blocked

L'utente ha poi autorizzato la ricreazione del gateway locale per provarlo. Il target verificato è `envai-console-demo-20261022-gateway` su Docker, non il Compose di sviluppo su Podman. Il profilo privato conserva immagini fissate, credenziali e l'hotfix Apache dei servizi PHP: il semplice riavvio del vecchio profilo non attiverebbe né il nuovo codice né la soglia.

Preparata una copia dei sorgenti tracciati di `1a5dc28` e compilata l'immagine candidata `sha256:2c50eb4acd5a88d5dbf25f2dde2053d09feab1e3ca983f55b707c1b7010a0ae0`, con un overlay limitato all'immagine gateway e a `CHAT_COMPACTION_THRESHOLD=0.1`, in `~/.cache/envai-gateway-compaction-20261112/`. Nessun servizio esistente è stato fermato, ricreato o riavviato.

Il preflight dei test è fallito nei package `internal/chat` e `internal/gateway`; orchestrator e chatcontext passano. L'analisi in sola lettura conferma che i resolver fake di chat, restore gateway e cron gateway non implementano `ModelContextWindow`, ora richiesto dal commit ricevuto, mentre il resolver PostgreSQL di produzione lo implementa. I test falliscono prima della chiamata provider. Una prima omissione dei mount dei contratti nel contenitore di test è stata distinta dalle successive failure dei resolver, non nascosta come successo. Restano da correggere e verificare le fixture prima dei gate e dell'applicazione; nessuna correzione ai test o al runtime è stata effettuata senza estendere l'ambito autorizzato.

Il gateway precedente `4d06f20aab3e` resta attivo e healthy. Nessun container di test del nuovo progetto risulta presente. I log diagnostici sono `/tmp/envai-compaction-test.log` e `/tmp/envai-compaction-test-retry.log`. L'immagine e il profilo preparati sono soltanto candidati non applicati; il target `compaction-apply` non è stato eseguito e non costituisce una procedura già approvata o verificata. Servono autorizzazione alla correzione delle fixture, nuova verifica indipendente, controlli preflight aggiornati e gate prima della ricreazione.

### Gateway recreation completed after fixture approval

L'utente ha autorizzato la correzione dei mock e la successiva ricreazione. Sei file di test nei package chat, gateway, ATP e auth ora forniscono `ModelContextWindow`; le fixture di compaction mantengono le finestre da 40 e 60 token attraverso il resolver del modello. Nessuna assertion, caso, timeout o comportamento di produzione è stato modificato, eliminato o disabilitato.

Il parent ha rieseguito indipendentemente l'intera suite Go con `-race -count=1` e `go vet ./...` tramite root Make, sulla copia dei sorgenti con i sei test corretti, Go 1.26.10 e rete disabilitata: PASS. I 228 file non-test esportati, incluso il Dockerfile, corrispondono al commit `1a5dc28`; l'immagine candidata già compilata non richiede modifiche per le sole fixture. Coverage del delta di produzione N/A: nessuna riga eseguibile di produzione aggiunta o modificata. Le fixture sono esercitate dai test completi senza indebolirli.

Prima dell'applicazione sono stati verificati manifest di 14 file, identità del vecchio gateway, profilo completo, uguaglianza in memoria dell'ambiente effettivo salvo la soglia, isolamento, risorse e continuità degli altri undici servizi. Query in transazione read-only hanno confermato zero turni attivi e zero invocazioni in corso, accesso del ruolo gateway a `models.context_length` e finestre positive per i modelli testuali disponibili. Quality gate e security review focalizzata: PASS. Nessun valore o fingerprint di segreto è stato scritto nelle evidenze.

Il comando root Make con l'include privato `~/.cache/envai-gateway-compaction-20261112/task.mk`, target `compaction-apply`, ha eseguito soltanto `up -d --no-deps --no-build --pull never --force-recreate --wait --wait-timeout 180 gateway`, terminando con exit 0. Nuovo container `228881346cf49784d329d5c27e7b1540239c0718b50c614311de2a72c7d644c2`, immagine `sha256:2c50eb4acd5a88d5dbf25f2dde2053d09feab1e3ca983f55b707c1b7010a0ae0`, ambiente effettivo `CHAT_COMPACTION_THRESHOLD=0.1`.

Il postflight indipendente conferma health HTTP 200, stato healthy, ambiente conforme al candidato, isolamento e limiti invariati e identità, immagini, avvii e configurazioni dei restanti 11 servizi invariati. Conservati l'hotfix Apache, l'immagine gateway precedente e gli alias privati esistenti. Il nuovo profilo gateway specifico resta nella cartella del task: gli alias storici non sono stati riscritti e non vanno considerati aggiornati al nuovo pin. Il gateway richiesto resta acceso per il test dell'utente; non è stata inviata alcuna conversazione o chiamata provider a pagamento.

Evidenze: `/tmp/envai-compaction-leader-verification.log`, `/tmp/envai-compaction-apply-manifest.json`, `/tmp/envai-compaction-leader-pre-apply.json` e `/tmp/envai-compaction-leader-postflight.json`. Rimosse le due nuove immagini del tooling test/race; nessun container o network di test del task resta presente. La sola cache `~/.cache/envai-gateway-compaction-20261112/go-cache` resta su disco: è stata creata dal tooling Docker con proprietario root, non è montata da container e non è stata rimossa tramite sudo, chown o modifica dei privilegi. Conservati sorgenti congelati e profilo per riproducibilità. Nessuna migration, grant, seeder, reset, modifica credenziali, commit o push è stata eseguita in questa fase.

## Update 2026-11-13: default di compaction al 65 percento

### Summary of changes

Su richiesta dell'utente, recepita dal [commento di Luca nella PR 58](https://github.com/digitalygo/envai-teams/pull/58#issuecomment-6849553994), il default Go e il fallback Compose diventano entrambi `0.65`. Questa decisione sostituisce il precedente default Compose `0.1` e quello Go `0.8`, non gli override espliciti. Direttiva e tre riferimenti di prodotto sono allineati.

### Technical reasoning

La modifica riguarda una costante e un valore di fallback, non il parser o l'algoritmo. I test verificano valore assente, vuoto, default esplicito, override `0.1` e `0.8`, mancato trigger sotto soglia, trigger esatto a 65 token su una finestra di 100 e assenza di trigger con la stessa history su una finestra di 200. La regressione Compose è collocata in Pest, dove il file è disponibile sia nel checkout CI sia tramite il mount canonico PHP; una prima versione Go richiedeva erroneamente il repository intero anziché il solo execution plane.

### Impact assessment

Nessun cambiamento a finestra risolta dal modello, history completa, binding dei tool, billing, API o schema. Nessun deploy, riavvio del gateway utente, provider live, commit o push. Le configurazioni esplicite dei servizi già avviati non sono state modificate: questa consegna riguarda il sorgente, non il valore applicato sul demo.

### Validation steps

- Il leader ha rieseguito tramite root Make l'intera suite Go con race detector, conteggio non in cache e coverage, più vet, build e test mirati: PASS. Go 1.26.10, sorgenti congelati corrispondenti al worktree, rete disabilitata.
- Il render Compose senza `.env` restituisce `0.65` per variabile assente o vuota e conserva gli override `0.1` e `0.8`. Il test Pest fallisce con il vecchio fallback `0.1` e passa con quello corrente.
- Verifica PHP cumulativa indipendente: 108 test, 688 assertion; Pint su 1.339 file: PASS. I test includono il ripristino della discovery PHP e le regressioni OCR documentate nella [relativa operazione](2026-10-24-console-team-test-chat.md).
- Coverage del delta eseguibile N/A: la sola riga Go di produzione modificata è una dichiarazione di costante, senza blocchi strumentabili; il fallback Compose e i documenti non aggiungono statement. Copertura osservata di `CompactionConfigFromEnv` 100%, `maybeCompact` 88,5%, package orchestrator 91,0%.
- Quality fallback B e security primaria A: PASS. Un primo worker è terminato per spazio esaurito su `/tmp`; il successivo harness ha usato il filesystem home. La revisione di qualità primaria ha richiesto l'elenco esatto dei file senza emettere un verdetto, quindi il fallback ha esaminato l'elenco completo.
- Rimossi container, network, volume dipendenze, tre tag immagine importati o derivati e quasi tutte le cache del task. Rimangono circa 2,9 MB di cache Go non eliminabili senza cambiare privilegi; nessun container le monta. Evidenze e sorgenti congelati sono conservati in `~/.cache/envai-pr58-compaction-20261113-b/` e `/tmp/envai-pr58-task-8eYkXI5E/`. Servizi e artefatti preesistenti sono preservati.

### Follow-up: sincronizzazione della consegna nel test ATP

Dopo il push di `66faa1d`, `000c730` ed `e6f0348` nella PR 58, PHPUnit, Pint e altri cinque check CI sono passati. Il solo job Go è fallito su `TestEveryStartedAgentClosesExactlyOnce`, con `background completion must be delivered once`. L'utente ha autorizzato correzione, nuova pubblicazione e verifica.

Il test acquisiva lo snapshot dopo il secondo terminale, ma quel terminale e `chat.delivery.delivered` sono emessi da goroutine indipendenti: osservare il primo non garantisce che il secondo sia già nel buffer. Aggiunta una sola attesa `waitForType` per la consegna, come nello scenario ATP esistente. Restano invariati gli assert di consegna unica, chiusura di ogni agente, schema, wake turn distinto e confine terminale. Nessuna nuova garanzia di ordinamento del protocollo, pausa arbitraria, timeout aumentato o modifica di produzione.

Verifica indipendente del leader con root Make, Go 1.26.10 e Podman senza rete: il test corretto e lo scenario comparabile passano ciascuno 100 ripetizioni con race detector; passano anche la suite Go completa con race e conteggio non in cache, vet, build e golangci-lint 2.13.2 con zero issue. Quality primaria A: PASS. Security review e coverage del delta di produzione N/A: cambia soltanto la sincronizzazione di un test, eseguito nello stress test. Hash del file verificato `8809e52ddd2e0d15f2a3f2a7c4f7faaeda36faad7fbdfeabe7b7b06f67bf06d2`.

Il progetto di verifica `atplifecyclebnvasm`, l'immagine importata e le cinque cache copiate sono stati rimossi. Sorgenti congelati e log restano in `~/.cache/envai-pr58-atp-lifecycle-20261113-bNVAsM/`. Nessun servizio utente o artefatto preesistente è stato modificato. Questa registrazione precede il nuovo push e non anticipa l'esito della successiva CI.
