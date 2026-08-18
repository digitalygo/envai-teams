---
type: api
priority: high
area: streaming
---

# Teams protocol streaming interface

## Purpose and context

Envai AaaS exposes team execution as a streaming API defined by the Agent Team Protocol (ATP). The protocol is a clean room standard, not an adaptation of any provider protocol, and is intended to be published openly. The canonical contract is `docs/agent-team-protocol.md`. This directive defines how the Go execution plane implements that contract: the run model, the endpoint set, the event envelope, retention, approval, and restore and fork. It replaces the prior OpenAI compatible and native completion contracts, which are removed.

## Actors and roles

- **Client**: any caller that opens a run, sends inputs, resolves client tools and approvals, and optionally restores or forks a session.
- **Execution plane gateway**: Go service in `apps/execution-plane` that opens runs, multiplexes orchestrator and subagent events, maps tools to the fake filesystem api and to Fly.io Sprites, and emits the unified stream for a run.
- **Orchestrator**: the sole user facing authority. It emits `approval.request` and delegates to members via `delegate_task`.
- **Subagent**: a member agent that streams its own lifecycle and escalates decisions to the orchestrator via `agent.escalate`.

## Implementation requirements

### Run model

- Execution is a run, a long lived conversation, not a completion. A run is opened, accepts multiple inputs, and terminates only when closed or expired.
- `POST /v1/runs` opens a session and returns `run_id`. Liveness is the event stream itself: `GET /v1/runs/{run_id}/events` streams events and supports replay via `?after=<seq>`.
- There is no completion endpoint, no synchronous run polling, and no `stream: false` aggregation. Every execution is a stream.

### Endpoints on the Go gateway

- `POST /v1/runs` — open a session, returns `run_id`.
- `GET /v1/runs` — list active sessions for `workspace_id` plus `chat_id`.
- `GET /v1/runs/{run_id}` — current status.
- `GET /v1/runs/{run_id}/events` — SSE stream with `?after=<seq>` replay.
- `POST /v1/runs/{run_id}/input` — send a user message, starts a turn.
- `POST /v1/runs/{run_id}/cancel` — stop the current turn, session stays alive.
- `POST /v1/runs/{run_id}/close` — stop everything and delete the session.
- `POST /v1/runs/{run_id}/tool-output` — resolve a client tool call, resumes only that branch.
- `POST /v1/runs/{run_id}/approval` — resolve an approval.
- `POST /v1/runs/{run_id}/steer` — inject guidance mid turn.
- `POST /v1/runs/restore` — reopen a session from client held context.
- `POST /v1/runs/fork` — branch a session from a live run or from context.
- `GET /v1/capabilities` — event families and features emitted.

### Envelope and event taxonomy

The envelope and every event type follow `docs/agent-team-protocol.md` sections 4, 7, and 8. The gateway must emit the exact `type` strings and payload fields defined there, carry a monotonic `seq` on every event, and attribute every `agent.*` event with `agent: {instance_id, name, role, parent_id}`. Unknown event types must be forward compatible: additive only within a protocol version.

### Tool model

Tool activity uses one `agent.tool.*` family with `kind` in `server`, `client`, `knowledge`, and `code`. Knowledge operations are the fake filesystem api reads and writes for wiki, skills, and memory. Code operations are Sprite executions and carry their result fields. Client tools pause the agent and resume only on `tool-output`.

### Approval and escalation

Only the orchestrator emits `approval.request`. A subagent that needs a decision emits `agent.escalate` and suspends. The orchestrator resolves the escalation internally, denies it by policy, or surfaces it to the user. `approval.request` carries `origin_agent_id` to identify who escalated. An approval that reaches its `deadline` emits `approval.expire` and the branch fails closed.

### Retention

A session lives until the client closes it or X time passes since the last iteration, then the gateway deletes it. The gateway does not persist conversation data; `completions` remain metadata only. Restore and fork are the client driven paths for resuming or branching after a session ends.

### Restore and fork

- `restore` reconstructs the orchestrator state from `orchestrator_context`, whose first element is the compacted context from the last `agent.context.compacted`.
- `fork` with `source.type: "run_id"` snapshots a live run. With only `run_id` it starts from the last completed turn; with `event_id` it starts from that exact event. `fork` with `source.type: "context"` behaves like restore but marks the new run as divergent.
- Both return `run_id` plus `forked_from`, which the new session echoes on `run.started`.

### Edge routing

`infra/edge/Caddyfile` must route every run endpoint under `/api/v1/runs*`, `/api/v1/capabilities`, and the events stream to the Go gateway. The stream never passes through PHP.

## Inputs and outputs

### Input to the streaming layer

| Input | Required | Description |
| --- | --- | --- |
| `workspace_id` and `chat_id` on `POST /v1/runs` | Yes | Isolation key and conversation key |
| `team_id` on `POST /v1/runs` | Yes | Resolved from `chat.team_id`; no platform default |
| `message` on `POST /v1/runs/{run_id}/input` | Yes | User message that starts a turn |
| `call_id` and `output` on `tool-output` | Yes | Client tool result, routed to the issuing branch |
| `approval_id` and `approve` on `approval` | Yes | Approval decision |
| `text` on `steer` | Yes | Guidance, optional `target_agent_id` |
| `orchestrator_context` on `restore` | Yes | Compacted context first, then orchestrator messages |
| `source` on `fork` | Yes | `run_id` (plus optional `event_id`) or `context` |

### Output from the streaming layer

| Output | Nullable | Description |
| --- | --- | --- |
| SSE event stream | No | Envelope events per the Agent Team Protocol |
| `run_id` on open, restore, and fork | No | The new session identifier |
| `forked_from` on fork | Yes | Lineage of the branched session |
| capability list | No | Event families and features emitted |

## Edge and failure cases

- **Team resolution failure**: `chat.team_id` is required. A missing or unresolvable team is a fatal `run.failed` with `code: team_resolution_failed`. There is no default team fallback.
- **Missing `workspace_id` or `chat_id`**: validation error before any orchestrator turn.
- **Cancel mid turn**: `cancel` stops the current turn and emits `run.turn.cancelled`; the session stays idle and alive.
- **Close**: `close` stops everything, emits `run.closed`, and deletes the session.
- **Approval expiry**: a request that reaches its `deadline` emits `approval.expire` and the branch fails closed.
- **Fork from a dead session**: `source.type: "run_id"` against a session that is no longer retained is rejected; the client must use restore with context.
- **Fork with unknown `event_id`**: rejected if the event is not in the live run's stream.
- **Heartbeat timeout**: close the transport after the configured idle period.
- **Doom loop guard**: enforce mechanically at the tool and `delegate_task` boundary, not via prompt. On a terminal guard outcome, emit a structured `run.failed` or `run.turn.cancelled` reason, preserve partial usage and cost, and propagate cancellation to child goroutines.

## Acceptance criteria

- [ ] `POST /v1/runs` opens a session and returns `run_id`; no completion endpoint or synchronous run polling is exposed.
- [ ] `GET /v1/runs/{run_id}/events` streams envelope events with a monotonic `seq` and supports replay via `?after=<seq>`.
- [ ] Every event type matches `docs/agent-team-protocol.md` and carries the exact payload fields, with `agent` attribution on every `agent.*` event.
- [ ] `POST /v1/runs/{run_id}/input`, `cancel`, and `close` drive the session, turn, and retention state machine.
- [ ] Client tools suspend only the issuing branch; `tool-output` resumes only that branch.
- [ ] Only the orchestrator emits `approval.request`; subagents escalate via `agent.escalate`; an expired approval fails closed.
- [ ] `restore` reconstructs the orchestrator from `orchestrator_context` with the compacted context as the first element.
- [ ] `fork` from a live `run_id` starts from the last completed turn, or from `event_id` when provided.
- [ ] Sessions are deleted on close or TTL; `completions` remain metadata only with no content.
- [ ] The edge routes every run endpoint and the events stream to Go; the stream never passes through PHP.
