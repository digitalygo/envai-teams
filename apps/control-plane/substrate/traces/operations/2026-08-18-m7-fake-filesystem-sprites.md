---
status: completed
created_at: 2026-08-18
files_edited:
  - compose.yaml
  - .env.example
  - Makefile
  - apps/execution-plane/.env.example
  - apps/execution-plane/go.mod
  - apps/execution-plane/go.sum
  - apps/execution-plane/Dockerfile
  - apps/execution-plane/README.md
  - AGENTS.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/execution-plane/internal/fakesystem/doc.go
  - apps/execution-plane/internal/fakesystem/config.go
  - apps/execution-plane/internal/fakesystem/remote.go
  - apps/execution-plane/internal/fakesystem/policy.go
  - apps/execution-plane/internal/fakesystem/memory_manager.go
  - apps/execution-plane/internal/fakesystem/config_test.go
  - apps/execution-plane/internal/fakesystem/remote_test.go
  - apps/execution-plane/internal/fakesystem/remote_live_test.go
  - apps/execution-plane/internal/fakesystem/policy_test.go
  - apps/execution-plane/internal/fakesystem/memory_manager_test.go
  - apps/execution-plane/internal/sprites/doc.go
  - apps/execution-plane/internal/sprites/config.go
  - apps/execution-plane/internal/sprites/client.go
  - apps/execution-plane/internal/sprites/config_test.go
  - apps/execution-plane/internal/sprites/client_test.go
  - apps/execution-plane/internal/sprites/live_test.go
rationale: Milestone M7 dell'execution plane Go (task ENVAS-10): client http workspace-scoped per il fake filesystem (Remote) con policy conoscenza e cap MEMORY 12k, e client Fly.io Sprites effimero per exec (SDK ufficiale). Test di integrazione LIVE env-gated contro il VFS reale e Fly.io reale. Nessun wiring delle route run/SSE (trasporti in un task successivo).
supporting_docs:
  - apps/control-plane/substrate/traces/plans/2026-08-18-m7-fake-filesystem-sprites.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - docs/envai-aaas-infra.md
  - docs/envai-aaas-progetto.md
---

# M7 — fake filesystem api e Fly.io sprites

## Summary of changes

`internal/fakesystem` guadagna il client http `Remote` (workspace-scoped, isolamento strutturale via prefisso `/workspaces/{workspace_id}`), la `KnowledgePolicy`/`PolicyFS` (skills `can_write_knowledge`, wiki solo wiki_updater/orchestratore-riassunti, MEMORY libero) e il `MemoryManager` (cap 12000 rune + potatura markdown deterministica). `internal/sprites` passa da stub a client reale Fly.io Sprites basato sull'SDK ufficiale `github.com/superfly/sprites-go` (Sprite effimero per exec, allowlist linguaggi, timeout, metriche CPU/RAM per M8, sanitizzazione output). `compose.yaml`, `.env.example`, `Makefile` espongono i nuovi env e un target `test-go-live-m7`; `gateway` e `gateway-dev` hanno `extra_hosts` per `host.docker.internal`.

## Correzione emersa dai test live

Il primo client Sprites era scritto su un contratto errato (create `PUT /v1/sprites/{name}` invece di `POST /v1/sprites` con body JSON; exec JSON+NDJSON invece del protocollo WebSocket/binario). Il test live contro Fly.io reale lo ha esposto (404 su create). Il client è stato riscritto sull'SDK ufficiale, che gestisce il protocollo WebSocket/binario. Sul fake filesystem i test live hanno esposto due bug nel parsing: `get_file_metadata` del VFS reale mette `Size` e `Type` sulla stessa riga separati da tab (fix: parsing regex per campo), e il VFS non crea la root del workspace (fix: `mkdirAll` crea sempre la root con `parents:true`).

## Technical reasoning

- **Isolamento**: il VFS reale non ha auth né concetto di workspace; il client Go applica il prefisso per workspace su ogni path, rendendo strutturale il denial cross-workspace. `mapPath` valida anche il workspaceID.
- **Mapping VFS**: `Write` esegue prima `mkdir` con `parents:true`; `Stat`/`List` usano `get_file_metadata` parsato con regex (formato reale); gli errori a livello comando (HTTP 200 con testo) sono mappati ai sentinel.
- **Sprite effimero**: gli Sprite Fly.io sono persistenti di default; la policy effimera è imposta dal client con nome univoco per exec e `DELETE` best-effort in `defer`.
- **Toolchain Go 1.26.6**: il modulo dichiara `go 1.26.6`, il Dockerfile usa `golang:1.26.6-alpine3.24` (builder + dev; runtime prod resta `alpine:3.24`), e i riferimenti a "Go 1.23" in AGENTS.md, DRC infra ed execution-plane README sono allineati a 1.26. L'SDK `github.com/superfly/sprites-go v0.1.0` richiede `go >= 1.25.8`.
- **Metriche**: `CPUMs = Duration.ms` (1 vCPU) e `RAMGBMs = Duration.ms * 512 / 1024` (0.5 GB); pricing vero con M8.

## Test

- Unit: `make test-go` verde in docker (`gateway-dev`); `go vet`/`gofmt` puliti.
- LIVE (env-gated): `make test-go-live-m7` verde. VFS reale (`ENVAI_VFS_TEST=1`): 4/4 (round-trip, MEMORY, cross-workspace isolation, error mapping). Fly.io reale (`ENVAI_SPRITES_TEST=1`): 3/3 (`TestSpritesLiveExecSuccess`, `TestSpritesLiveNonZeroExit`, `TestSpritesLiveNoPersistence`).

## Impact assessment

Nessuna modifica a `internal/orchestrator`, `internal/gateway`, `internal/subagent` o al control plane. L'interfaccia `Filesystem` e l'adapter in-memory `Memory` restano invariati. Il gateway non cabla ancora le run/SSE: i due client sono pronti per il wiring dei tool nel task successivo.

## Validation steps

- `docker compose config --quiet` exit 0; `make test-go` e `make test-go-live-m7` verdi in docker.
- Security gate (review diretta): PASS, nessun rilievo bloccante (segreto `SPRITES_TOKEN` mai loggato, isolamento e policy fail-closed, output untrusted sanitizzato).
