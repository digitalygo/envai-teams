---
status: completed
created_at: 2026-08-23
updated_at: 2026-08-23
files_edited:
  - apps/execution-plane/internal/sprites/session.go
  - apps/execution-plane/internal/completions/doc.go
  - apps/execution-plane/internal/sprites/session_test.go
  - apps/execution-plane/internal/sprites/client.go
  - apps/execution-plane/internal/sprites/doc.go
  - apps/execution-plane/internal/orchestrator/session_test.go
  - apps/execution-plane/internal/orchestrator/child.go
  - apps/execution-plane/internal/orchestrator/tools.go
  - apps/execution-plane/internal/orchestrator/systemprompts.go
  - docs/envai-aaas-progetto.md
  - docs/envai-aaas-infra.md
  - docs/envai-aaas-orchestrazione.md
  - docs/envai-aaas-direttive.md
  - compose.yaml
rationale: "Make the Sprite sandbox persist for the whole subagent session instead of being recreated per exec, fixing intra-session file loss; enable Exa web tools via EXA_API_KEY env forwarding"
supporting_docs:
  - docs/envai-aaas-infra.md
  - docs/envai-aaas-orchestrazione.md
  - docs/envai-aaas-progetto.md
  - docs/envai-aaas-direttive.md
  - substrate/traces/status/2026-08-23-sprite-session-persistence-preexisting-changes.md
---

# Sprite session persistence and Exa key enablement

## Summary of changes

The Sprite sandbox now persists for the lifetime of one subagent session (one `delegate_task` child loop): created lazily at the first `execute` call, reused for every subsequent `execute` call, destroyed when the child finishes. Additionally, `compose.yaml` forwards `EXA_API_KEY` to the gateway so the `exa_search`/`exa_contents` tools are usable.

## Technical reasoning

Run analysis of `run_06G2W9PDH0T6RT5BCAEN06ZS70` showed the researcher subagent losing files between `execute` calls: it saved `/tmp/site.html` in one exec and got `FileNotFoundError` in the next, because `sprites.Client.Exec` created and destroyed a fresh Sprite per call. The client mandated this behavior ("due exec consecutive possono finire su Sprite diversi"), which contradicted the intended product semantics ("può essere creato per una singola esecuzione, riutilizzato se disponibile"). The client decision was to scope one Sprite to one subagent session: not shared across subagents or with the orchestrator, not surviving `task_id` resume or new runs, with durable artifacts still belonging to the fake filesystem api.

Implementation: new `sprites.Session` (mutex-serialized, lazy create, retryable on failed create, keeps the Sprite alive on write/exec failure, idempotent `Close`), new `CodeSession`/`SessionCodeExecutor` interfaces in the orchestrator, `runChild` resolves the executor once and defers `Close` on a background context so cancellation cannot block teardown, fallback to the ephemeral executor when `StartSession` fails. `Client.Exec` is unchanged. `EXA_API_KEY` forwarding was added by the user; the gateway was rebuilt to pick up both changes.

A verification run with the key configured (`run_06G2WE658FGR3RJ4HZZ4W16G3R`) showed the researcher still ignores the Exa tools (27 tool calls, 18 `execute`, zero `exa_search`/`exa_contents`, $0.126, 157k input tokens): the remaining blocker is prompt-level, not configuration. Steering the researcher to Exa is proposed follow-up work requiring a product decision on the runtime prompts.

## Impact assessment

- Subagents can now rely on intra-session file persistence in the sandbox; the `execute` tool description and subagent system prompt rule 3 were updated to state this.
- Sprite billing metrics are unchanged: CPUMs/RAMGBMs still measure per-exec durations, not idle session lifetime.
- Documentation (progetto, infra, orchestrazione, direttive) rewritten to the session-scoped semantics; resume and run-restart statements kept accurate (fresh sprites).
- No migration, no contract change, no auth change.

## Update 2026-08-23: billing on powered-on time

### Summary of new work

Sprite cost tracking switched from the sum of per-exec durations to the powered-on wall time of each session sandbox: `sprites.Session` records create/close timestamps via an injectable clock and exposes `PoweredMS()`; `CodeSession` gained `PoweredMS()`; in session mode `runChild` no longer accumulates per-exec sprite figures into `Completion.Usage` (those stay only as informational data in the `agent.tool.complete` payload) and instead adds `PoweredMS` (and its 512/1024 RAM counterpart) exactly once right after `Close`. The ephemeral fallback path keeps per-exec accumulation. DB columns keep their names (`sprite_cpu_ms`, `sprite_ram_gb_ms`); only semantics change.

### Technical reasoning

With a session-persistent sandbox, billing per-exec duration would undercount: the Sprite stays powered between exec calls and until Close. Billing powered-on wall time matches Fly.io's actual model (idle is billed). A closed session whose subagent never executed code creates no Sprite and bills nothing.

### Impact assessment

Run costs can only increase versus exec-duration accounting for sessions with idle gaps; never-executing sessions are unaffected. The ATP event contract is unchanged. Docs (progetto §4.2/§7.7/§13, infra §2/§3/§6.1) updated: idle intra-session time is billed, per-exec `sprite_ms` is informational only.

### Validation steps

Read back `session.go`, `child.go`, `tools.go`, `completions/doc.go` diffs; verified billing runs once after Close on the child goroutine before parent aggregation reads usage; fresh `go test -count=1` on sprites+orchestrator packages passes; gateway rebuilt and healthy. Incremental quality gate PASS (cumulative frozen delta `93928e7635974733d05dde50de91cd927d9a6deda0030177258d1e708036d066`); direct security gate PASS.

## Validation steps

- `git status`/`git diff` inspection: only intended files touched; `compose.yaml` preserved as pre-existing user baseline (see status record).
- Read-back of `session.go`, `child.go`, `tools.go`, `systemprompts.go` diffs; verified `defer Close` is function-scoped and runs on every exit path.
- `make test-go`: all packages pass, including 10 new tests (`TestSessionExecReusesOneSprite`, `TestChildUsesSessionCodeExecutor`, `TestChildFallsBackWhenStartSessionFails`, and others).
- Gateway rebuilt (`docker compose build gateway && up -d`), `/health` up, `EXA_API_KEY` confirmed set in the container.
- Direct quality gate: PASS (frozen delta `0368a4e929213e488a109580d9242b74b125ea228a6c5a4b667984b7ddcca441`).
- Direct security gate: PASS (no blocking findings; non-blocking note on best-effort destroy).
