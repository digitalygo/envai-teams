---
status: completed
created_at: 2026-08-24
updated_at: 2026-08-24
files_edited:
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
rationale: "Il concetto di run duplicava il chat nella surface pubblica; la direttiva DRC-envai-aaas-chat-execution-model lo rimuove prima che esista una UI client, rendendo il chat l'unica entita di esecuzione."
supporting_docs:
  - "DRC-envai-aaas-chat-execution-model.md"
  - "EXP-one-chat-one-history-many-turns.md"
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
