---
status: in_progress
created_at: 2026-08-19
issue: ENVAS-9
---

# ENVAS-9 — M6 Streaming: Agent Team Protocol (ATP)

## Scope

Esporre l'esecuzione team via ATP sulla Go execution plane, sostituendo i path
OpenAI-compatible/native stub. Restore e fork sono fuori ambito (ENVAS-12).

## Decisions

- Event envelope ATP `{v,id,seq,ts,run_id,agent{instance_id,name,role,parent_id},type,data}`,
  `seq` monotona come unica fonte di ordine. `agent` null per `run.*` e `approval.response`.
- IDs esposti nel flusso usano il formato `xxx_<ulid>` (Crockford base32, 26 char) per
  validare contro `packages/contracts/events.json`. Aggiunto generatore ULID in Go.
- `internal/orchestrator/events.go` migra all'envelope ATP: `Event` con `V/ID/Seq/Timestamp/RunID/Agent/Type/Data`,
  `AgentRef{InstanceID,Name,Role,ParentID}`. Il session layer assegna `Seq` e `RunID`.
- `instance_id`: `ag_<ulid>` per orchestratore (stabile per run, passato via `CompletionRequest.InstanceID`)
  e per ogni child (`Completion.InstanceID`). `parent_id` = orchestratore (vuoto alla radice).
- Session layer nel gateway: run manager in-memory con seq counter, buffer replay `?after=<seq>`,
  fan-out SSE, retention TTL + close, endpoint controllo (input/cancel/close/tool-output/approval/steer),
  list/status/capabilities.
- Edge routing: `/api/v1/runs*` e `/api/v1/capabilities` verso gateway; rimossi i vecchi path completions.

## Slices

1. `internal/orchestrator` — IDs ULID + envelope ATP + instance_id + migrazione emit + test. **Done.**
2. Session layer + routing + Caddyfile + openapi alignment. **Done** (openapi already aligned, no change needed).
3. Tool model (knowledge/code/client) + escalation/approval two-hop. **Not started** — `tool-output`/`approval` endpoints return 409 `not implemented`.

## Status

`go build ./...` and `go test ./...` (no `-tags live`) both pass. Live-tagged
`internal/lab` tests and the pgbouncer integration tests are skipped (need real
DB/network).

### Implemented

- ATP envelope + ULID ids + `instance_id`/`parent_id` in the orchestrator, with
  the full ATP event taxonomy (run.*/turn/agent.*/approval.*) emitted from the
  legacy completion model.
- `internal/run` in-memory session manager: open/list/status, SSE stream with
  `?after=<seq>` replay + ping heartbeat, seq counter, replay buffer, TTL expiry,
  input/cancel/close/steer.
- `internal/auth.Middleware.WrapAuthenticate` (authn-only) alongside `Wrap`.
- Gateway router exposes `/api/v1/runs*` + `/api/v1/capabilities`; old
  completion paths removed; `infra/edge/Caddyfile` routes `/api/v1/runs*` +
  `/api/v1/capabilities` to `gateway:8081`.
- `run.turn.cancelled` emitted on cancel (reason `user_cancelled`).

### Remaining (out of this session)

- Tool model: `agent.tool.*` with `kind` (knowledge via fakesystem, code via
  sprites, client tool request/result) — the subagent loop currently has no
  tools.
- Approval two-hop: `agent.escalate` → orchestrator `approval.request` →
  `approval.response` → `agent.escalation.result`, with deadline `approval.expire`
  fail-closed.
- `packages/contracts/openapi.yaml` is already aligned with ATP (no old paths;
  restore/fork documented as ENVAS-12 target but not implemented).
