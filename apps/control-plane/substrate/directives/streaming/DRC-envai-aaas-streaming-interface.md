---
type: api
priority: high
area: streaming
---

# Teams protocol streaming interface

## Purpose and context

Envai AaaS exposes team execution as a streaming API defined by the Agent Team Protocol (ATP). The protocol is a clean-room standard, not an adaptation of any provider protocol, and is intended to be published openly. The canonical contract is `docs/agent-team-protocol.md`. This directive defines how the Go execution plane implements that contract: the chat model, the endpoint set, the event envelope, tool routing, approval, client tools with signature verification, fork, and edge routing.

The run concept is removed entirely; `DRC-envai-aaas-chat-execution-model.md` records the commissioning decision. This directive replaces the prior run-based streaming interface.

## Current precedence

Ownership authority: [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) prevails. Every Go public endpoint authenticates a project API key only (no session cookie), authorizes the project, workspace, and chat graph, and records the key as the immutable attribution of each turn.

The current protocol and routing follow the [control and execution plane directive](../infrastructure/DRC-envai-aaas-control-execution-plane.md). The [Agent Team Protocol](../../../../../docs/agent-team-protocol.md), [event contract](../../../../../packages/contracts/events.json), [OpenAPI contract](../../../../../packages/contracts/openapi.yaml) and [edge routing](../../../../../infra/edge/Caddyfile) describe that interface. The explicit rules in this section supersede only the older route, team and persistence wording below; other requirements remain in force.

Execution endpoints are canonical under `/api/v1/atp/v3` with header `X-Envai-Contract-Version: 3`. Legacy `/v1` paths are rejected with `404` and non canonical execution mutations fail with `426`. Endpoint tables and example paths below that show `/v1`, unversioned `/api/v1/chats/*` or `/api/v1/runs*` are historical and are not supported aliases.

The externally observable terminal event is `turn.completed`, `turn.cancelled` or `turn.failed`, following the orchestrator's final outcome and the durable journal boundary. An `agent.done` lifecycle event alone is not a turn terminal. A chat requires an explicit `team_id` fixed at creation. There is no default team, no fallback and no per turn override, which supersedes any nullable or default team statement below.

`completions`, the event trace and the Redis spool stay metadata only. Conversation history is persisted in the separate `chat_contexts` store. Cron prompt configuration and occurrence snapshots remain the narrow, bounded content exception defined in [the chat execution model directive](DRC-envai-aaas-chat-execution-model.md). All cron requirements stay in force: opt in schedules, finite horizon, four delivery attempts, one fresh `new_chat` team inherited from the origin chat, active wakeups with immutable project and key attribution, no new SQL grants and no internal route through the edge.

## Actors and roles

- **Client**: any caller that sends messages to a chat, consumes the event stream, resolves client tools and approvals, steers or cancels the active turn, and forks a chat by creating the destination first on the control plane.
- **Execution plane gateway**: Go service in `apps/execution-plane` that resolves the team from `chat.team_id`, accepts messages, multiplexes orchestrator and subagent events, signs client tool requests, maps tools to the fake filesystem API and to Fly.io Sprites, and emits the unified stream for a chat.
- **Orchestrator**: the sole user-facing authority. It emits `approval.request` and delegates to members via `delegate_task`.
- **Subagent**: a member agent that streams its own lifecycle and escalates decisions to the orchestrator via `agent.escalate`.

## Implementation requirements

### Chat model

- Execution is scoped to a chat. There is no run or session concept beside the chat: `POST /api/v1/atp/v3/chats/{chat_id}/messages` sends a message and starts a turn.
- At most one active turn per chat. A message while a turn is active answers `409 turn_in_progress`.
- A turn opens when the gateway accepts a message and starts the orchestrator loop. It ends only when the orchestrator emits `agent.done`.
- The turn is identified by the orchestrator completion id (`cmpl_<ulid>`), carried on every turn event.
- Sequence numbers are monotonic per `chat_id` and continuous across turns: replay with `?after=<seq>` returns the full chat tail.
- Chat runtime state is evicted after 24 hours of inactivity (no non-ping events). The persisted conversation context survives eviction: the gateway hydrates automatically on reconnection, and the client can restore explicitly via `POST /api/v1/atp/v3/chats/{chat_id}/restore`.
- Archival and deletion stay control-plane CRUD; the gateway never closes a chat.
- Loop and iteration guards reset at every new turn. Usage is per-turn and aggregated over the chat lifetime (informational only).

### Endpoints on the Go gateway

- `POST /api/v1/atp/v3/chats/{chat_id}/messages`: send a message, starts a turn. Rejected with `409` when a turn is active.
- `GET /api/v1/atp/v3/chats/{chat_id}/events`: SSE stream with `?after=<seq>` replay.
- `POST /api/v1/atp/v3/chats/{chat_id}/cancel`: stop the active turn, chat stays idle.
- `POST /api/v1/atp/v3/chats/{chat_id}/restore`: rehydrate orchestrator from client-held context after eviction.
- `POST /api/v1/atp/v3/chats/{chat_id}/tool-output`: resolve a client tool call, idempotent by `call_id`.
- `POST /api/v1/atp/v3/chats/{chat_id}/approval`: resolve an approval.
- `POST /api/v1/atp/v3/chats/{chat_id}/steer`: inject guidance mid-turn.
- `POST /api/v1/atp/v3/chats/{chat_id}/fork`: copy conversation into a destination chat (created first on the control plane).
- `GET /api/v1/atp/v3/capabilities`: event families and features emitted.

Requests carry `X-Envai-Contract-Version: 3`. Legacy `/v1` paths are rejected without alias or redirect.

All endpoints require a project API key JWT. A session cookie is not accepted. The key identifies the project and is captured as the immutable attribution of each accepted message before any paid call. A subscriber to `events` is never the payer, and a key that cancels, steers, approves, or resolves tool output is recorded as the action key without changing the turn key. Revoking a key or deleting its project closes that key's subscriptions and rejects new work. The edge routes `/api/v1/atp/v3/*`, `/api/v1/chats/*`, and `/api/v1/capabilities` to Go; `/api/v1/workspaces/*/chats` stays on Laravel for CRUD.

### Envelope and event taxonomy

The envelope and every event type follow `docs/agent-team-protocol.md` sections 4, 7, and 8. The gateway must emit the exact `type` strings and payload fields defined there, carry a monotonic `seq` on every event, and attribute every `agent.*` event with `agent: {instance_id, name, role, parent_id}`. The envelope carries `chat_id` (not `run_id`).

Unknown event types must be forward-compatible: additive only within a protocol version. The additive v3 events `billing.limit_reached` and `billing.credit_exhausted`, their nullable `turn_id` before admission, and the typed `402` are defined in the [company credit and spend limits directive](../billing/DRC-company-credit-and-spend-limits.md).

### Tool model

Tool activity uses one `agent.tool.*` family with `kind` in `server`, `client`, `knowledge`, and `code`. Knowledge operations are the fake filesystem API reads and writes for wiki, skills, and memory. Code operations are Sprite executions and carry their result fields. Client tools pause the agent and resume only on `tool-output`.

### Client tool signatures and registration

Every `agent.tool.request` with `kind: "client"` carries an EdDSA signature so the client verifies the request before executing. Full specification: `DRC-envai-aaas-client-tools.md`.

Key requirements for the gateway:

- Sign every client tool request with the same Ed25519 key that signs API key JWTs.
- The canonical payload is `call_id + "\n" + tool_name + "\n" + canonical_json(args)` per RFC 8785.
- The signature block carries `alg: "EdDSA"`, `kid` matching JWKS, and unpadded base64url `sig`.
- Client tools are project-scoped resources registered through `POST /api/v1/tools` on the control plane.
- An agent sees a client tool only when the name is in `agent_definition.external_tools_enabled` AND registered in the same project. That list is the sole authorization, with no further derived restrictions.
- `tool-output` is idempotent by `call_id`: duplicate calls return `409`.
- Tool timeout defaults to 120s, configurable per tool registration. On timeout, emit `agent.tool.result` with `is_error: true` and code `tool_timeout`.

### Approval and escalation

Only the orchestrator emits `approval.request`. A subagent that needs a decision emits `agent.escalate` and suspends. The orchestrator resolves the escalation internally, denies it by policy, or surfaces it to the user. `approval.request` carries `origin_agent_id` to identify who escalated. An approval that reaches its `deadline` emits `approval.expire` and the branch fails closed.

### Fork

- Fork copies conversation context from a source chat into a destination chat. The client creates the destination first through the control plane (`POST /api/v1/workspaces/{workspace_id}/chats`).
- `POST /api/v1/atp/v3/chats/{chat_id}/fork` with `{ "destination_chat_id": "cht_..." }`.
- The gateway validates: destination exists, same workspace and project, empty history, no active turn. Violations answer `422`.
- After fork, the destination chat's first `chat.turn.started` carries `forked_from`.
- Two concurrent forks into the same destination: first wins, second sees non-empty history and answers `422`.

### Restore

- `POST /api/v1/atp/v3/chats/{chat_id}/restore` rehydrates the orchestrator from client-held context after the chat runtime state was evicted (24h inactivity).
- The body carries `orchestrator_context`: the compacted context first, followed by orchestrator assistant messages.
- Subagents are not restored because they are ephemeral and their synthesis is already in the orchestrator output.
- The gateway also hydrates automatically from its own persisted context on reconnection; restore is the explicit client-driven path.

### Edge routing

`infra/edge/Caddyfile` must route every execution endpoint under `/api/v1/atp/v3/*`, `/api/v1/chats/*`, and `/api/v1/capabilities` to the Go gateway. `/api/v1/workspaces/*/chats` stays on Laravel for CRUD. The stream never passes through PHP.

## Inputs and outputs

### Input to the streaming layer

| Input | Required | Description |
| --- | --- | --- |
| `message` on `POST /api/v1/atp/v3/chats/{chat_id}/messages` | Yes | User message that starts a turn |
| `call_id` and `output` on `tool-output` | Yes | Client tool result, routed to the issuing branch |
| `approval_id` and `approve` on `approval` | Yes | Approval decision |
| `text` on `steer` | Yes | Guidance, optional `target_agent_id` |
| `destination_chat_id` on `fork` | Yes | Chat that receives the copied conversation |
| `orchestrator_context` on `restore` | Yes | Compacted context first, then orchestrator messages |

### Output from the streaming layer

| Output | Nullable | Description |
| --- | --- | --- |
| SSE event stream | No | Envelope events per the Agent Team Protocol |
| capability list | No | Event families and features emitted |

## Edge and failure cases

- **Team resolution failure**: `chat.team_id` is required. A missing or unresolvable team is a fatal `chat.failed` with `code: team_resolution_failed`. There is no default team fallback.
- **Message while turn active**: `409 turn_in_progress`. The active turn completes unaffected.
- **Unknown chat id or chat outside the caller's project**: `404`, fail closed with existence not leaked.
- **Cancel mid-turn**: `cancel` stops the active turn and emits `chat.turn.cancelled`; the chat stays idle.
- **Approval expiry**: a request that reaches its `deadline` emits `approval.expire` and the branch fails closed.
- **Fork destination invalid**: missing, wrong workspace, non-empty history, or active turn answers `422`.
- **Gateway restart during a turn**: terminal interruption event emitted before new messages are accepted.
- **Doom loop guard**: enforce mechanically at the tool and `delegate_task` boundary, not via prompt. On a terminal guard outcome, emit a structured `chat.failed` or `chat.turn.cancelled` reason, preserve partial usage and cost, and propagate cancellation to child goroutines.
- **Client tool timeout**: emit `agent.tool.result` with `is_error: true` and code `tool_timeout`.
- **Duplicate `call_id` on `tool-output`**: `409 Conflict` with code `tool_already_resolved` or `tool_timed_out`.

## Acceptance criteria

- [ ] `POST /api/v1/atp/v3/chats/{chat_id}/messages` starts a turn; `409` when a turn is active.
- [ ] `GET /api/v1/atp/v3/chats/{chat_id}/events` streams envelope events with monotonic `seq` across turns and supports replay via `?after=<seq>`.
- [ ] Every event type matches `docs/agent-team-protocol.md` and carries the exact payload fields, with `agent` attribution on every `agent.*` event.
- [ ] No `run_id`, `/v1/runs`, close, or run list endpoints remain in the gateway or contracts.
- [ ] Client tools suspend only the issuing branch; `tool-output` resumes only that branch. Requests carry valid EdDSA signatures.
- [ ] `tool-output` is idempotent by `call_id`; timeout auto-resolves with `tool_timeout`.
- [ ] Only the orchestrator emits `approval.request`; subagents escalate via `agent.escalate`; an expired approval fails closed.
- [ ] Fork copies conversation into a fresh destination chat; the two diverge independently.
- [ ] The edge routes every execution endpoint to Go; the stream never passes through PHP.
- [ ] Every Go endpoint accepts only project API keys, records the turn key as immutable attribution, and never lets a subscriber or action key become the payer.
- [ ] `make test-go` passes with no run-named package, type, or function remaining.
