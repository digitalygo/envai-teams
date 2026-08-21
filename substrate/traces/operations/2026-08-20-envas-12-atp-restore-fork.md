---
status: completed
created_at: 2026-08-20
issue: ENVAS-12
---

# ENVAS-12 — ATP restore e fork

## Scope

Implementare `POST /api/v1/runs/restore` e `POST /api/v1/runs/fork` sulla Go
execution plane, con lineage `forked_from`, secondo `docs/agent-team-protocol.md`
§14 e `apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-streaming-interface.md`.

## Decisions

- `orchestrator_context` mappato a `[]orchestrator.Message`: il primo elemento
  (`kind: "compacted"`) diventa un messaggio `system`, i successivi
  (`kind: "assistant"`) diventano `assistant`. Nessun turno utente sintetico;
  `turn_id` validato ma scartato (metadato client).
- Restore ritorna `{run_id}` senza `forked_from`. Fork ritorna
  `{run_id, forked_from}`: stringa per `source.type: "run_id"`, `null` per
  `source.type: "context"` (divergente). `run.started` porta `forked_from`
  solo per fork.
- Fork da `run_id`: snapshot della history del source sotto lock. Senza
  `event_id` → `history[:lastCompletedHistoryLen]` (ultimo turno completato).
  Con `event_id` → prefisso di history corrente all'evento, ricostruito da
  checkpoint `{seq, historyLen}` registrati ai confini dei turni.
- Errori: `ErrInvalidContext`, `ErrInvalidForkSource` (422), `ErrForkSourceUnavailable`
  (409), `ErrEventNotFound` (404), ownership foreigna `ErrRunNotFound` (404).
- Restore e fork non persistono dati; risolvono sempre team e modello afresh
  per la chat di destinazione e generano `run_id` e `instance_id` nuovi.

## Files changed

- `apps/execution-plane/internal/run/manager.go` — `Restore`, `Fork`, `forkFromRun`,
  `openSession` condiviso, sentinels, mapping/validazione context.
- `apps/execution-plane/internal/run/session.go` — checkpoint history ai confini
  dei turni, commit atomico del testo finale prima dell'evento terminale,
  `appendEventLocked` ora ritorna il `seq` assegnato.
- `apps/execution-plane/internal/gateway/handlers.go` — handler `restoreRun`/`forkRun`,
  feature `restore`/`fork` in capabilities, helper `msgOr`.
- `apps/execution-plane/internal/gateway/router.go` — registrazione route restore/fork.
- `packages/contracts/events.json` — `run.started.forked_from` accetta `null`.
- `apps/execution-plane/internal/run/restore_fork_test.go` — test manager (nuovo).
- `apps/execution-plane/internal/gateway/handlers_test.go` — test capabilities (nuovo).
- `apps/execution-plane/internal/gateway/router_test.go` — route restore/fork nei test 401.

## Verification

- `go test ./internal/run/ ./internal/gateway/ -count=1` → ok.
- `go vet ./internal/run/ ./internal/gateway/` → pulito.
- `gofmt -l internal/run internal/gateway` → vuoto.
- `packages/contracts/events.json` → JSON valido.

## Known limitations

- `make test-go` (suite completa via docker) mostra un flake preesistente
  `TestRunCancelBackground` in `internal/orchestrator` (non toccato da questa
  issue): fallisce nella run aggregata ma passa in isolamento (`go test
  ./internal/orchestrator/ -run TestRunCancelBackground -count=1`).
- Fork da `event_id` è limitato agli eventi ancora nel buffer di replay del
  source (finestra `MaxBufferedEvents`); eventi evicti danno `ErrEventNotFound`.
