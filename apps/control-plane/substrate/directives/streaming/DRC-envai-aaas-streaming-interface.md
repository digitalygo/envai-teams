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

The externally observable terminal event is `turn.completed`, `turn.cancelled` or `turn.failed`, following the orchestrator's final outcome and the durable journal boundary. An `agent.done` lifecycle event alone is not a turn terminal. A chat requires an explicit `team_id` fixed at creation. There is no default team, no fallback and no per turn team override, which supersedes any nullable or default team statement below.

Status: the per turn model override, its error codes and `selectable` are implemented in source for ENVAS-104 and verified only with hermetic tests and fake providers, with no production or live claim. They are defined in Per turn model override below. The strict model, omitted model and restart behavior are unchanged. Approval prose elsewhere describes future capability; the approval endpoint answers 409 not implemented, is not advertised, and is not delivered by ENVAS-104.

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
- A turn opens when the gateway accepts a message and starts the orchestrator loop. It ends only with the terminal event `turn.completed`, `turn.cancelled` or `turn.failed`. An `agent.done` event alone is not a turn terminal.
- The turn is identified by the orchestrator completion id (`cmpl_<ulid>`), carried on every turn event.
- Sequence numbers are monotonic per `chat_id` and continuous across turns within the current resident retained buffer: replay with `?after=<seq>` returns the retained buffer of the resident chat, with no sequence continuity across restart or eviction and no full-history reconstruction.
- Chat runtime state is evicted after 24 hours of inactivity (no non-ping events). The persisted conversation context survives eviction: the gateway hydrates automatically on reconnection, and the client can restore explicitly via `POST /api/v1/atp/v3/chats/{chat_id}/restore`.
- Archival and deletion stay control-plane CRUD; the gateway never closes a chat.
- Loop and iteration guards reset at every new turn. Usage is per-turn and aggregated over the chat lifetime (informational only).

### Endpoints on the Go gateway

- `POST /api/v1/atp/v3/chats/{chat_id}/messages`: send a message, starts a turn. Rejected with `409` when a turn is active. An optional `model` pins the turn model, see Per turn model override.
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

### Per turn model override

This section is the canonical wire contract. Identity, catalog and resolution semantics are owned by the [team orchestration directive](../orchestration/DRC-envai-aaas-team-orchestration.md#model-identity-and-client-catalog-formats) and the turn lifecycle by the [chat execution model directive](DRC-envai-aaas-chat-execution-model.md#per-turn-model-override-lifecycle). Billing amounts stay in the [company credit and spend limits directive](../billing/DRC-company-credit-and-spend-limits.md).

The full provider-backed llm catalog has no product allowlist, so the 1-1-3 client list never affects these checks. The internal route abstraction is implemented with only OpenRouter active through an identity map. Native OpenAI and DeepSeek adapters, a public provider selector, operator configurable routing policy and automatic cross provider failover remain future work. Provider and host selection is never client controlled, no provider request field exists, and the logical model id, adapter provider key and upstream requested id stay internal metadata outside this wire contract.

#### Request field

- `POST /api/v1/atp/v3/chats/{chat_id}/messages` accepts an optional `model`: an exact, case sensitive, nonempty string copied from the `id` of an llm entry of `GET /api/v1/models`. The `selectable` flag is guidance and not required.
- Omitted `model` keeps the existing configured and default behavior. An omitted `model` and an explicit value equal to the current default are distinct policies.
- `null`, a non string, an empty string and a value with leading or trailing whitespace are invalid. The gateway never trims, coerces or normalizes the value.
- `model` pins the root for every ordinary orchestrator call of that admitted turn, including tool continuations and synthesis. It never mutates the team, agent or chat cached default and never applies to a later human, cron, delivery or synthesis turn.
- `strict_model: true` without `model` pins the exact configured root and returns `422 strict_model_unavailable` if the configured model is missing, unavailable or unverifiable. An explicit `model` is always exact, even when `strict_model` is omitted or false, and `strict_model: true` with `model` pins the explicit model without also demanding the configured root.
- The override does not make children strict, and there is no per turn team change.

#### Errors

All errors use the existing envelope `{"error": {"type": "validation_error", "code": "model_unavailable", "message": "model unavailable"}}`. The `code` is stable and machine readable. The `message` is human readable and redacted, and never carries a raw provider response or a request secret.

| Condition | Status | `type` | `code` |
| --- | --- | --- | --- |
| Malformed JSON body | 400 | `invalid_request` | `invalid_request` |
| `model` is `null`, not a string, empty or padded | 422 | `validation_error` | `invalid_model` |
| Well formed id absent from the Teams own provider-backed runtime catalog | 422 | `validation_error` | `unknown_model` |
| Known id with upstream unavailable or Teams sunset passed | 422 | `validation_error` | `model_unavailable` |
| Available id incompatible with required text, tool, modality or context needs | 422 | `validation_error` | `model_incompatible` |
| Teams catalog unreadable or failing its health check | 503 | `server_error` | `model_catalog_unavailable` |

- `attachment_context_limit_exceeded` is preserved as the size guard only. An exact native attachment whose modality the selected root cannot accept answers `model_incompatible`. The size guard and a missing catalog (`503 model_catalog_unavailable`) keep their existing behavior.
- After authentication, existence checks, and input shape validation, existing admission lookup and policy comparison for an `Idempotency-Key` occur before any fresh catalog or model-selection checks. For new admissions, the precedence is: Teams catalog health, known id, availability, compatibility. `model_catalog_unavailable` reports only an actual Teams catalog failure and never a missing client list or snapshot. Existing authentication, `404` and `409 turn_in_progress` semantics are unchanged.
- A pre-admission model selection or validation failure never admits a new turn, appends message history, invokes a provider or tool, or reserves credit.
- A failure after admission, such as a provider race, uses the existing sanitized provider and `turn.failed` terminal contract with partial accounting and no substitute model. Post-admission provider failures can happen and not every upstream outage is promised to fail before admission.

#### Idempotency

- Lookup and policy comparison for an existing admitted `Idempotency-Key` occur before any fresh catalog or model-selection checks (after authentication, existence checks, and input shape validation), so subsequent catalog outages, model retirements or availability changes cannot reject a same-policy replay.
- An admitted idempotent request retains its override, including after the turn is terminal. A matching replay returns the original `202` admission with the original `turn_id` before any catalog check, without fresh catalog selection, without new paid work or history append, and without a new charge. It does not promise terminal SSE frames. Live and replayed SSE events come only from the retained in-memory buffer of a resident gateway chat, which a gateway restart or eviction loses. The durable terminal outcome is read through the existing completion `GET` `terminal_snapshot`, only when journal closure or reconciliation has recorded it. `CompletionTerminalSnapshot` is terminal metadata, not an ATP envelope, and carries no response content. No full response recovery, no new result endpoint and no persistent SSE reconstruction exist.
- A request with the same `Idempotency-Key` but a different or omitted `model`, or a differing `strict_model`, answers `409` with `idempotency_conflict`.
- Existing general busy and error semantics remain unchanged, and existing admission handling is retained without adding silent retry or rerun behavior.

#### Events and accounting

- `agent.started.model` carries the selected effective request id. `run.started` is not a model carrier.
- Completion, usage and terminal records keep `requested_model` and the actual provider model distinct. A provider alias in the response never rewrites the request or the ledger observation and never causes a second paid call. The internal route separates the logical public model id, the adapter provider key and the upstream requested model id. `requested_model` stays the selected logical model, identical to the upstream id for OpenRouter, and an unknown actual response model stays omitted instead of being filled with a fake observation.
- The credit hold is keyed by the actual selected `requested_model`, not by the configured model or `price_quartiles`. Settlement uses observed actual cost and an unknown cost is never zero. Financial rules stay in the billing directive.
- Native tasks terminal fields that are gated by `native-tasks-v1` stay gated and are not leaked unconditionally. No new event field, taxonomy or ATP schema change is part of this documentation.
- Implementation must update `packages/contracts/openapi.yaml`, the identical `docs/openapi.yaml`, `packages/contracts/events.json` and the SDK facing specifications atomically before shipping, adding the `model` request field, the new error codes and `selectable`. No provider request field and no list ingestion endpoint is added.

#### Catalog listing

`GET /api/v1/models` adds a boolean `selectable` on llm entries, defined in the [orchestration directive](../orchestration/DRC-envai-aaas-team-orchestration.md#catalog-exposure-and-client-filtering). It is technical guidance for clients, never permission or 1-1-3 membership policy, and entries are not filtered by it.

### Edge routing

`infra/edge/Caddyfile` must route every execution endpoint under `/api/v1/atp/v3/*`, `/api/v1/chats/*`, and `/api/v1/capabilities` to the Go gateway. `/api/v1/workspaces/*/chats` stays on Laravel for CRUD. The stream never passes through PHP.

## Inputs and outputs

### Input to the streaming layer

| Input | Required | Description |
| --- | --- | --- |
| `message` on `POST /api/v1/atp/v3/chats/{chat_id}/messages` | Yes | User message that starts a turn |
| `model` on `POST /api/v1/atp/v3/chats/{chat_id}/messages` | No | Exact `id` of an llm entry of `GET /api/v1/models` that pins the turn model |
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
| `selectable` on llm entries of `GET /api/v1/models` | No | Guidance flag for clients, never permission |

## Edge and failure cases

- **Team resolution failure**: `chat.team_id` is required. A missing or unresolvable team is a fatal `chat.failed` with `code: team_resolution_failed`. There is no default team fallback.
- **Message while turn active**: `409 turn_in_progress`. The active turn completes unaffected.
- **Unknown chat id or chat outside the caller's project**: `404`, fail closed with existence not leaked.
- **Cancel mid-turn**: `cancel` stops the active turn and emits `chat.turn.cancelled`; the chat stays idle.
- **Approval expiry**: a request that reaches its `deadline` emits `approval.expire` and the branch fails closed.
- **Fork destination invalid**: missing, wrong workspace, non-empty history, or active turn answers `422`.
- **Gateway restart during a turn**: an interrupted paid turn is never rerun automatically, and hydration or replay never restarts paid calls. A real graceful shutdown emits one interrupted terminal event while the old process is alive. After a crash or restart the old journal is reconciled without rerun and the original terminal SSE frame may not be delivered. Hydration restores conversation context only, not the active execution or the event buffer. A new turn remains subject to the existing durable admission locks, so it can answer `409 turn_in_progress` until lease recovery completes, and an immediate terminal snapshot is not promised before then.
- **Invalid or unavailable `model` at pre-admission**: rejected with the typed errors of Per turn model override during pre-admission selection or validation, with no admission, history append, provider call or credit reservation. Post-admission provider failures follow the existing terminal contract.
- **Same idempotency key with a different or omitted `model` or differing `strict_model`**: `409 idempotency_conflict`.
- **Doom loop guard**: enforce mechanically at the tool and `delegate_task` boundary, not via prompt. On a terminal guard outcome, emit a structured `chat.failed` or `chat.turn.cancelled` reason, preserve partial usage and cost, and propagate cancellation to child goroutines.
- **Client tool timeout**: emit `agent.tool.result` with `is_error: true` and code `tool_timeout`.
- **Duplicate `call_id` on `tool-output`**: `409 Conflict` with code `tool_already_resolved` or `tool_timed_out`.

## Acceptance criteria

- [ ] `POST /api/v1/atp/v3/chats/{chat_id}/messages` starts a turn; `409` when a turn is active.
- [ ] `model` omitted keeps the configured and default behavior, and `model` null, non string, empty or padded answers `422 invalid_model` without trimming or coercion.
- [ ] An explicit `model` copied from an llm `id` pins every ordinary orchestrator call of that turn, and a following turn with `model` omitted returns to the configured root when available.
- [ ] Malformed JSON answers `400 invalid_request`, and `unknown_model`, `model_unavailable` and `model_incompatible` answer `422` with `validation_error` in the documented precedence, while `model_catalog_unavailable` answers `503` with `server_error`.
- [ ] `unknown_model` means the exact id is absent from the Teams own catalog, a model outside the 1-1-3 list is accepted when known, available and compatible, and a missing or retired client list entry alone is never rejected.
- [ ] `model_catalog_unavailable` answers `503` only for an actual Teams catalog failure, never for missing 1-1-3 data, and no `model_not_selectable` error exists.
- [ ] `attachment_context_limit_exceeded` is preserved where the attachment guard already applies.
- [ ] A pre-admission model selection or validation failure admits no turn, appends no history, calls no provider or tool and reserves no credit.
- [ ] Idempotent replay evaluated before fresh catalog checks returns the original `202` admission and `turn_id` without reselecting, new paid work, history append or a new charge, with durable terminal state read only from the existing completion `terminal_snapshot` when recorded, and the same key with a different or omitted `model` or differing `strict_model` answers `409 idempotency_conflict`.
- [ ] `strict_model` true without `model` pins the configured root and returns `strict_model_unavailable` if the configured model is missing, unavailable or unverifiable, an explicit `model` is exact with `strict_model` omitted or false, and true with `model` pins the explicit model.
- [ ] `agent.started.model` carries the selected effective request id, `requested_model` and the actual provider model stay distinct, the credit hold uses the selected `requested_model`, and a provider alias neither rewrites the request nor duplicates a paid call.
- [ ] The llm request path uses the internal router with an OpenRouter only active configuration, a fake adapter test shows the logical and upstream ids are separate, and no public provider selector or provider request field is exposed.
- [ ] Implementation updates `packages/contracts/openapi.yaml`, the identical `docs/openapi.yaml`, events and SDK facing specifications atomically before shipping.
- [ ] `GET /api/v1/atp/v3/chats/{chat_id}/events` streams envelope events with monotonic `seq` across turns and supports replay via `?after=<seq>` within the current resident retained buffer, with no continuity across restart or eviction and no full-history reconstruction.
- [ ] Every event type matches `docs/agent-team-protocol.md` and carries the exact payload fields, with `agent` attribution on every `agent.*` event.
- [ ] No `run_id`, `/v1/runs`, close, or run list endpoints remain in the gateway or contracts.
- [ ] Client tools suspend only the issuing branch; `tool-output` resumes only that branch. Requests carry valid EdDSA signatures.
- [ ] `tool-output` is idempotent by `call_id`; timeout auto-resolves with `tool_timeout`.
- [ ] Only the orchestrator emits `approval.request`; subagents escalate via `agent.escalate`; an expired approval fails closed.
- [ ] Fork copies conversation into a fresh destination chat; the two diverge independently.
- [ ] The edge routes every execution endpoint to Go; the stream never passes through PHP.
- [ ] Every Go endpoint accepts only project API keys, records the turn key as immutable attribution, and never lets a subscriber or action key become the payer.
- [ ] `make test-go` passes with no run-named package, type, or function remaining.

## Smidja device-originated client inference simulator (prospective)

Status: bounded local-only simulator transport implemented in `apps/execution-plane/internal/gateway/client_inference.go`, `apps/execution-plane/internal/chat/chat.go`, and `apps/execution-plane/internal/orchestrator/client_inference.go`. Microservices, cross-repo integration, staging, and production rollout or enabling are not verified (cross-repo tests are pending user review), and nothing here claims OpenAI or ChatGPT account credentials, real device authentication, or product completion.

- **Exact-model turn route (`POST /api/v1/atp/v3/chats/{chat_id}/messages-with-model`)**: leaves the plain legacy route `POST /api/v1/atp/v3/chats/{chat_id}/messages` intact while requiring an explicit non-empty `model` (`422 invalid_model` when omitted) under the `turn_model_override` capability.
- **Optional simulator WebSocket (`GET /api/v1/atp/v3/chats/{chat_id}/client-inference`)**: disabled by default (`404` when incomplete or disabled). Activation requires all three environment variables on the Go gateway: `SMIDJA_PLAN_SIMULATION_ENABLED=true`, an exact disposable canonical project ID in `SMIDJA_PLAN_SIMULATION_PROJECT_ID` (`prj_<26-char ULID>`), and `SMIDJA_PLAN_SIMULATION_DEVICE_SHA256` containing comma-separated lowercase 64-character hex SHA-256 digests of the ASCII base64url-encoded device secret. When configured, `GET /api/v1/atp/v3/capabilities` (ATP v3 only) advertises `smidja_client_inference_simulation` only to the matching `SMIDJA_PLAN_SIMULATION_PROJECT_ID` (project-scoped capability, not real auth).
- **Security fence and credential isolation**: requires `Authorization: Bearer envai_sk_...`, `X-Envai-Contract-Version: 3`, and a single separate `X-Envai-Simulator-Device` header carrying an unpadded base64url-encoded 32-byte random secret (43 ASCII characters, matched in constant time against `SMIDJA_PLAN_SIMULATION_DEVICE_SHA256`). Missing, duplicate, comma-joined, malformed, or mismatched `X-Envai-Simulator-Device` values return `401`. Project mismatch against `SMIDJA_PLAN_SIMULATION_PROJECT_ID` returns `403`. Query-string credentials (`token`, `access_token`, `api_key`, `bearer`) are rejected with `401`, and browser `Origin` headers are rejected with `403`. Intended only for TLS or loopback client testing; never log, expose to browsers, or pass the device secret in inline command arguments. Neither a shared nor a personal project key authorizes any OpenAI account.
- **Bound live socket distinct from SSE**: the `client-inference` WebSocket is separate from `GET /api/v1/atp/v3/chats/{chat_id}/events`. An explicit `begin` frame (`type: "begin"`, `mode: "simulation"`, `root_source: "project" | "chatgpt_plan"`, optional `root_model`) starts the turn; the gateway replies with `accepted` (`turn_id`) and relays `infer`, `delta`, `result`, `error`, `cancel`, and `stop` frames while observers continue reading turn events on the ordinary SSE stream.
- **Local-only simulator and ledger behavior**: displays and runs as a local-only simulator with synthetic/no real tokens. Device inference over the bound WebSocket incurs no provider credit holds and is not charged as provider inference in the ledger (`root_source: "chatgpt_plan"` skips `Billing.AdmissionCheck` and provider charges). Other normal platform and project costs still apply as usual (`root_source: "project"` uses normal project billing `Billing.AdmissionCheck` and standard provider accounting; non-plan server-side subagents and normal tool or sandbox execution such as Sprites remain metered under normal project rules).
- **Bound exclusions**: external client tools, `steer`, queued or synthetic deliveries, background or detached plan calls, and native file attachments are not supported on a bound client-inference turn and fail closed with `client_inference_unavailable`. Disconnecting the bound WebSocket cancels the turn.

## Local-first server operations and delegation receipts (authorized extension)

Status: authorized by explicit user decision for local-only extensions. `POST /api/v1/atp/v3/chats/{chat_id}/local-operations`, `GET /api/v1/atp/v3/chats/{chat_id}/local-delegations` (bound WebSocket), `X-Envai-Turn-Proof` binding on `POST /api/v1/atp/v3/chats/{chat_id}/tool-output`, and both `local_first_operations` and `local_first_delegations` capability markers under `X-Envai-Contract-Version: 3` + `X-Envai-Extensions: native-tasks-v1` are implemented in `apps/execution-plane/internal/gateway/local_operations.go`, `internal/gateway/local_delegations.go`, `internal/gateway/handlers.go`, `internal/chat/local_operation.go`, `internal/chat/local_delegation.go`, `internal/orchestrator/local_operation.go`, and `internal/orchestrator/local_delegation.go`. No staging rollout, production activation, eligibility, or real OAuth authority is claimed.

- **Separation from the disabled simulator**: `local_first_operations` and `local_first_delegations` do not require or enable `GET /api/v1/atp/v3/chats/{chat_id}/client-inference`. The original WebSocket simulator remains separately gated by `SMIDJA_PLAN_SIMULATION_*` and disabled by default (`404`).
- **Local-first operation endpoint (`POST /api/v1/atp/v3/chats/{chat_id}/local-operations`)**: requires `X-Envai-Contract-Version: 3` and `X-Envai-Extensions: native-tasks-v1` (`422 native_tasks_required` when absent). Accepts a strict JSON object (`tool`, `arguments`, `expected_source` and `expected_model` required for `delegate_task` and rejected on direct native tools, and optional `member` for native-tool permission gating or matching `arguments.subagent_type` on `delegate_task`). Source or model mismatches fail closed with `409 local_operation_conflict`. Whitelisted read-only tools (`wiki_ls`, `wiki_read`, `wiki_list_categories`, `wiki_get_category_index`, `wiki_search_artifacts`, `wiki_read_artifact`, `list` under `/wiki`, `calculator`, `exa_search` with `query` only) and project-hosted foreground `delegate_task` return `202 Accepted` (`turn_id`) and stream results on the ordinary SSE stream. Delegating to a client subagent (`config.smidja_plan_model`) returns `200 OK` with content-free `{"status": "client_assignment", "agent": ..., "model": ...}` and creates no server turn or transcript.
- **Content-free delegation receipts (`GET /api/v1/atp/v3/chats/{chat_id}/local-delegations`)**: bound WebSocket (`101 Switching Protocols`) under `X-Envai-Contract-Version: 3` + `X-Envai-Extensions: native-tasks-v1` for a project parent delegating in the foreground to a client child (`config.smidja_plan_model`). Exchanges `begin` (`message`, optional `model`, optional `turn_proof` secret of 32..128 chars from `[A-Za-z0-9_-]`, `members` up to 16), `accepted`, `assign` (up to 16 pending, 60000-byte task, 5-minute timeout), content-free `done` (`id`, `status`: `completed` | `failed`), and `error` frames; exposes projected delegation state only, never a command queue or remote execution bus.
- **Turn proof binding for `tool-output`**: when `turn_proof` is supplied on `begin`, the server hashes it with SHA-256 without logging, binds the digest to the turn, and revokes it when the initiating WebSocket closes or the turn ends. During an active `local-delegations` turn, `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` requires a matching single `X-Envai-Turn-Proof` header; omitted `turn_proof` on `begin` or missing, mismatched, oversized, or revoked headers fail closed with `409 local_delegation_unavailable`.
- **Data and credential isolation**: the local PC produces its own provider requests, not OAuth or subscription tokens. Teams never receives streamed local tokens, automatic local results, private local context, or client-owned shell access. When a server-side reviewer needs an approved local file read or git diff, it requests a signed `kind: "client"` tool verified against `/.well-known/jwks.json` and receives only the user-approved output via `POST /api/v1/atp/v3/chats/{chat_id}/tool-output`.
