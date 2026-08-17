---
status: completed
created_at: 2026-08-16
files_edited:
  - compose.yaml
  - apps/execution-plane/internal/auth/database.go
  - apps/execution-plane/internal/auth/database_pool_test.go
  - apps/execution-plane/internal/orchestrator/doc.go
  - apps/execution-plane/internal/orchestrator/team.go
  - apps/execution-plane/internal/orchestrator/store.go
  - apps/execution-plane/internal/orchestrator/models.go
  - apps/execution-plane/internal/orchestrator/defaultteam.go
  - apps/execution-plane/internal/orchestrator/ids.go
  - apps/execution-plane/internal/orchestrator/events.go
  - apps/execution-plane/internal/orchestrator/wrappers.go
  - apps/execution-plane/internal/orchestrator/provider.go
  - apps/execution-plane/internal/orchestrator/openrouter.go
  - apps/execution-plane/internal/orchestrator/prompts.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/loop.go
  - apps/execution-plane/internal/orchestrator/delegate.go
  - apps/execution-plane/internal/orchestrator/background.go
  - apps/execution-plane/internal/orchestrator/child.go
  - apps/execution-plane/internal/orchestrator/pgbouncer_integration_test.go
  - apps/execution-plane/internal/subagent/config.go
  - apps/execution-plane/internal/subagent/depth.go
  - apps/execution-plane/internal/subagent/permissions.go
  - apps/execution-plane/internal/fakesystem/filesystem.go
  - apps/execution-plane/internal/fakesystem/memory.go
  - (21 test file nuovi in internal/orchestrator: unit + scenario + cap/drain)
rationale: Milestone M5 del gateway Go: sostituire gli adapter hardcoded dello spike con dati reali del control plane via PgBouncer, risoluzione runtime di TeamDefinition, adapter fake filesystem per workspace, conservando la semantica di delegate_task validata nello spike.
supporting_docs:
  - apps/control-plane/substrate/traces/plans/2026-08-16-m5-gateway-real-data-pgbouncer.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - docs/envai-aaas-infra.md
  - docs/envai-aaas-orchestrazione.md
---

# M5 — gateway Go con dati reali via pgbouncer

## Summary of changes

Il gateway Go risolve ora il team reale da Postgres attraverso PgBouncer (`DATABASE_URL` su `pgbouncer:6432`, pool transaction) e porta in produzione il loop di orchestrazione dello spike: TeamDefinition runtime da `teams`/`team_agents`/`agent_definitions`, cascata modello `request > config > default per ruolo` con fallback silenzioso, `delegate_task` con foreground/background identico allo spike (wrapper XML byte-identici, inject sintetico con direttiva anti-injection, update stesso `task_id`), depth guard, permission derivation, cancel propagation e adapter fake filesystem per workspace. Due fix infrastrutturali in compose hanno ripristinato il contratto pgbouncer su 6432.

## Technical reasoning

- **Risoluzione dati reali:** `internal/orchestrator.Store` (pgx) legge `chats` -> `teams` -> `agent_definitions` + `team_agents` (ordinati per position) + `models_defaults`, con ogni query scoped per `user_id`/`workspace_id`/`chat_id` (nessun dato di altri workspace caricato, provato dal test di isolamento). Su `team_id` null o team irrisolvibile si usa il team default sintetico built-in in Go (`envai-team-default`), coerente con la decisione M3 di non avere righe piattaforma in db.
- **Semantica spike conservata:** il runtime (goroutine + `errgroup` + `context`, mai sottoprocessi) riproduce i wrapper XML esatti del lab (golden test byte-identici), l'ack immediato dei background con inject sintetico e direttiva anti-injection, `Background task updated`, all-settled in ordine originale, nessun inject dopo cancel, depth applicata alla completion delegante, permessi derivati come intersezione con deny obbligatori (`todowrite`, `task`, `primary_tools`) e member non configurati fail-closed su allowlist `explore` readonly.
- **Hardening emersi dai gate:** cap foreground 16/turn + gate concorrenza 16 (anti amplificazione DoS via prompt tenant), drain dei background accodati alla cancel (no leak del registry), attesa bounded dei child in `finish()` (nessun evento dopo `completion.done`), truncation error body a confine di runa con redazione api key.
- **Fix pgbouncer:** l'immagine `edoburu/pgbouncer` ascoltava su 5432 interno mentre compose pubblicava 6432 (`LISTEN_PORT: 6432` aggiunto) e l'auth md5 falliva contro Postgres 18 scram (`AUTH_TYPE: scram-sha-256` aggiunto). `make test-laravel` conferma zero impatti sul control plane.
- **Scope corretto dall'utente (V-001):** nessun handler SSE/WS in M5; le route di streaming restano `notImplemented` dietro l'auth M4 (già collegato al gateway). Trasporti e completions metadata arrivano con i task successivi. `DIRECT_DATABASE_URL` resta dichiarato in compose senza consumer in M5.

## Impact assessment

- Go: nuovi pacchetti reali `internal/orchestrator` (risoluzione + runtime), `internal/subagent` (config, permessi, depth), `internal/fakesystem` (interfaccia + adapter in-memory, M7 farà l'api completa); `internal/auth` guadagna solo `NewDBWithPool` (nessun cambiamento al comportamento M4). `internal/lab` (spike) intatto e verde.
- DoD: risoluzione orchestratore/member e prompt reali provata con dati creati via Laravel; scope api key M4 invariato e coperto dai test M4; foreground/background con TeamDefinition reale provato via pgbouncer; nessuna migration avviata da Go (solo SELECT, documentato nel test di integrazione); nessun dato di workspace diverso caricato (query scoped + test di isolamento cross-user).
- Test pgbouncer env-gated (`ENVAI_PGBOUNCER_TEST=1`): skip pulito nella suite di default, esecuzione reale documentata nel file (fixture via Laravel tinker).

## Validation steps

- `make go ARGS="build|vet|test -count=1 ./..."` verdi (18 pacchetti); race host `-count=10` e stress mirato `-count=30` (cancel/registry/foreground/background) verdi; coverage orchestrator 84.9%.
- 6/6 test di integrazione pgbouncer PASS contro lo stack docker reale con fixture Laravel (team resolution, fallback null-team, cascata modelli, isolamento cross-user + query auth, runtime foreground/background con team reale, usage aggregato esatto).
- `docker compose config --quiet` OK; `make test-laravel` 1588 passati / 0 falliti (1 risky preesistente, fuori delta).
- Quality gate: QP1/QP3/QP4 (review dirette) e QP2 (quality-gate dedicato, 3 cicli) tutti PASS; security gate cumulativo dedicato: BLOCKED (2 rilievi) -> correzioni -> PASS. Pacchetti congelati e hash nel living plan `2026-08-16-m5-gateway-real-data-pgbouncer.md`.
