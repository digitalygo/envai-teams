# Shared contracts for Envai AaaS

This package holds the shared HTTP and event contracts consumed by both the Laravel control plane (`apps/control-plane`) and the Go execution plane (`apps/execution-plane`):

- `openapi.yaml`: canonical combined OpenAPI 3.1.0 specification for both planes (`version: 3.0.0`).
- `events.json`: JSON Schema (draft 2020-12) for Agent Team Protocol v3 (`v: 3`) event envelopes and payloads.
- `events-v2.json`: immutable historical JSON Schema for ATP v2 (`v: 2`) events with required numeric costs.
- `wiki.json`: JSON Schema for Wiki V1 public metadata (`WikiSource`, `WikiOperation`, `Categories`, `CategoryIndex`, `UsageCost`) and the discriminated outgoing webhook union (`WikiWebhookEvent`).
- `terminal-snapshot.json`: JSON Schema for `CompletionTerminalSnapshot`, the optional immutable terminal metadata object returned on completion GET under contract version 3.
- `cron-service-signature.json`: HMAC-SHA256 test vectors for the private chat cron service-to-service calls, using a fixture secret that is never a deployment secret.
- `scenario.json`: JSON Schema for version 1 deterministic provider scenarios used by the isolated local scenario gateway.
- `EXAMPLES.md` and `fixtures/`: synthetic ATP v3 event sequences, HTTP requests and responses, completion terminal snapshots, chat cron wakeups, control-plane HTTP responses, and Wiki V1 test vectors.

The Agent Team Protocol itself is specified in [`docs/agent-team-protocol.md`](../../docs/agent-team-protocol.md). For narrative guides and endpoint references, start at the [documentation index](../../docs/index.md).

## `events.json` and `events-v2.json`

`events.json` is the single source of truth for ATP v3 event stream shapes, mirroring sections 4, 7, 8, 9, and 10 of [`docs/agent-team-protocol.md`](../../docs/agent-team-protocol.md).

Every event uses the envelope `{v, id, seq, ts, chat_id, turn_id, agent, type, data}`:

- `v` is the integer constant `3` in `events.json` (and `2` in the frozen `events-v2.json`).
- Positive `seq` values order replayable events monotonically across turns while the chat runtime remains resident in memory; wire-only `ping` uses `seq: 0`.
- `turn_id` is the orchestrator completion ID `cmpl_<ulid>` for the turn, or `null` for `ping`.
- `agent` is `null` for `turn.*`, `ping`, `approval.response`, `chat.title.updated`, and `chat.cron.wakeup`, and a non-null `Agent` object (`{instance_id, name, role, parent_id, model?}`) for `agent.*`, `approval.request`, and `approval.expire`.
- `type` discriminates `data`. Known event types validate strictly against their `$defs` schema, while an unknown or future dotted `type` still validates as a plain envelope so clients ignore event types they do not recognize (additive extension within `v`).

The schema declares event types across `turn.*`, `agent.*`, `chat.*`, `billing.*`, `task.*`, `approval.*`, and `ping`:

- **Base emitted and advertised event types**: `ping`, `turn.started`, `chat.title.updated`, `chat.cron.wakeup`, `billing.limit_reached`, `billing.credit_exhausted`, `turn.completed`, `turn.cancelled`, `turn.failed`, `turn.steered`, `agent.started`, `agent.text.delta`, `agent.text.done`, `agent.delegated`, `agent.tool.start`, `agent.tool.complete`, `agent.tool.request`, `agent.tool.result`, `agent.context.compacting`, `agent.context.compacted`, and `agent.done`, plus `agent.artifact` under contract version 3.
- **Conditionally emitted and advertised event types**: `turn.anonymization.started`, `turn.anonymization.finished`, and `turn.dictionary.delta` when opt-in PII anonymization is configured on the gateway, and `task.started`, `task.event`, `task.completed`, `task.failed`, `task.cancelled`, `chat.delivery.queued`, and `chat.delivery.delivered` when native detached tasks are enabled.
- **Reserved declaration-only event types**: `agent.plan`, `agent.reasoning.delta`, `agent.reasoning.done`, `agent.tool.delta`, `agent.escalate`, `agent.escalation.result`, `agent.failed`, `approval.request`, `approval.response`, and `approval.expire`. These shapes are schema-valid in `events.json` and `events-v2.json` but are not emitted or advertised in `GET /api/v1/atp/v3/capabilities` by the current gateway runtime.

In `events.json` (ATP v3), `Usage` requires `input_tokens`, `output_tokens`, `cost_usd`, and `duration_ms`, where `cost_usd`, terminal `cost`, and terminal `chat_cost` are `["number", "null"]` so unknown or pending provider costs are represented as `null` rather than coerced to zero. `Usage` and terminal turn payloads also accept `billing` (`{"status": "inactive"}`) and `usage_cost` (`UsageCost`).

`turn.started` carries the optional `source` (`user` or `cron`). Absence means a human message, `cron` appears only when a scheduled wakeup opens a new turn, and the public messages API cannot set it. `chat.cron.wakeup` carries `cron_id`, `occurrence_id`, `scheduled_at`, `delivered_at`, `prompt`, `target_mode` (`same_chat` or `new_chat`), and `dispatch_mode` (`turn_started` or `turn_injected`). A wakeup injected into an active turn emits no second `turn.started`, and neither the turn input nor its `source` is rewritten. Both additions are optional additive `v: 3` surface and the prompt is a stream field only, never stored in the durable trace.

`events-v2.json` preserves the historical numeric ATP v2 contract (`v: 2`, numeric-only `cost_usd`, `cost`, and `chat_cost`) as an immutable file verified by SHA-256 in automated tests. When a v3 replay stream includes historical v2 events recorded before an upgrade, clients validate each envelope against the schema matching its `v` field.

## `openapi.yaml`

`openapi.yaml` is the canonical combined OpenAPI 3.1.0 contract for both planes. All public API operations are served under the `/api/v1` prefix (documented via the top-level `servers` entries), except the two public JWKS routes (`GET /.well-known/jwks.json` and `GET /.well-known/wiki-webhook-jwks.json`), which declare operation-level `servers` at the root origin outside `/api/v1`. Legacy `/v1/*` paths are not supported aliases.

- **Execution plane (Go gateway)**: serves the ATP v3 chat execution surface under `/api/v1/atp/v3/chats/{chat_id}/{messages,events,cancel,steer,tool-output,approval,fork,restore,local-operations,local-delegations}` and `GET /api/v1/atp/v3/capabilities`, plus the finite read-only legacy compatibility endpoints `GET /api/v1/chats/{chat_id}/events` (`streamChatEventsLegacy`) and `GET /api/v1/capabilities` (`getCapabilitiesLegacy`). `/steer` records `turn.steered` without injecting guidance into the running LLM loop, and `/approval` returns `409 Conflict` until approval resolution is enabled; neither `steer` nor `approval` is advertised in `capabilities.features`.
- **Control plane (Laravel)**: serves API keys, the LLM and team model catalog (`GET /api/v1/models`), agent definitions, teams, user-scoped client tools (`/api/v1/tools`), workspaces, workspace files (`/api/v1/workspaces/{workspace_id}/files*`), managed Wiki V1 source and catalog operations, chats, completion metadata, asynchronous image generations (`/api/v1/images/*`), signed artifact downloads (`/api/v1/artifacts/download`), inbound provider webhooks, and the public JWKS endpoints. The four chat cron management operations (`GET` list and detail, `PATCH`, and `DELETE` under `/api/v1/workspaces/{workspace_id}/crons`) are part of the contract; there is no public cron create endpoint.

For a full table of operations by resource group, see [HTTP API reference](../../docs/reference/api.md).

## Relationship to other contracts and documentation

- **`packages/contracts/openapi.yaml` and `docs/openapi.yaml`**: `packages/contracts/openapi.yaml` is the canonical combined OpenAPI 3.1.0 specification for both planes. `docs/openapi.yaml` is maintained as a **byte-identical compatibility mirror** of `packages/contracts/openapi.yaml` (enforced by `.github/scripts/tests/test_contract_negotiation.py` and `apps/control-plane/tests/Unit/Contracts/OpenApiContractTest.php`), not a separate control-plane-only file.
- **[`docs/agent-team-protocol.md`](../../docs/agent-team-protocol.md)**: normative specification for the Agent Team Protocol transport, envelope, endpoints, event taxonomy, and turn lifecycle. `events.json` and the execution-plane paths in `openapi.yaml` derive from it.
- **Public integration guides and references**:
  - [Documentation index](../../docs/index.md)
  - [Client tools guide](../../docs/guides/client-tools.md)
  - [Scenario testing guide](../../docs/guides/scenario-testing.md)
  - [Workspace knowledge guide](../../docs/guides/workspace-knowledge.md)
  - [Image generation guide](../../docs/guides/image-generation.md)
  - [HTTP API reference](../../docs/reference/api.md)
  - [Authentication reference](../../docs/reference/authentication.md)
  - [Models reference](../../docs/reference/models.md)
  - [Errors reference](../../docs/reference/errors.md)

## Client tools

Client tools are user-scoped resources registered on the control plane (`POST /api/v1/tools`) and shared across all workspaces owned by the same user. An agent sees a client tool only when `{ "name": "<tool_name>" }` is listed in `agent_definitions.external_tools_enabled` (an array of `AgentTool` objects, not flat strings) and the tool is registered by the calling user. At runtime, the execution plane reads `user_tools` from PostgreSQL with a 60-second per-user cache. `set_chat_title` and `cron` are reserved platform tool names rejected at registration. `set_chat_title` is offered only to the orchestrator as a built-in `server` tool, and the native `cron` tool is exposed per agent through `tools_enabled` plus derived permissions, never through the client tool registry.

When an agent invokes a client tool, the gateway emits `agent.tool.request` (`kind: "client"`) with an `EdDSA` signature (`kid` from `/.well-known/jwks.json`) over the UTF-8 byte sequence `call_id + "\n" + tool_name + "\n" + canonical_json(args)` per RFC 8785. The client verifies the signature against `/.well-known/jwks.json`, runs the local function, and submits the result to `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` (`204 No Content`), which emits `agent.tool.result`. Resolution is at-most-once per `call_id` during the active turn (`409 tool_already_resolved` or `409 tool_timed_out` during the turn, `404` after turn completion or for unknown/cross-chat IDs) and auto-resolves with `tool_timeout` after `timeout_seconds` (default 120, max 600). The signature covers only `call_id`, `tool_name`, and the canonical `args`, not the whole event envelope, so a valid signature does not by itself make a replayed event safe to execute. Clients should keep a local tool allowlist, validate `args`, and deduplicate `call_id` before side effects. See [Client tools guide](../../docs/guides/client-tools.md).

## Wiki V1 and explicit contract version 3 negotiation

`wiki.json` defines the public metadata schemas (`WikiSource`, `WikiOperation`, `Categories`, `CategoryIndex`, `UsageCost`, `BillingState`) and the outgoing webhook union (`WikiWebhookEvent`). `fixtures/wiki/` contains synthetic source, operation, catalog, and cost examples plus an exact-byte Ed25519 webhook signature test vector (`fixtures/wiki/webhook-signature.json`) using a public RFC 8032 test key. `fixtures/atp/wiki-usage-pending.json` demonstrates a `v: 3` `turn.completed` event with nullable legacy costs (`cost: null`, `chat_cost: null`, `usage.cost_usd: null`) and a pending `usage_cost` snapshot.

Send `X-Envai-Contract-Version: 3` on all canonical `/api/v1/atp/v3/*` execution routes, all authenticated Wiki V1 and source routes, and completion metadata reads (`/api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions*`), and require `X-Envai-Contract-Version: 3` in the response headers before decoding payloads. Legacy `/api/v1/chats/{chat_id}/*` mutations and unversioned wiki requests fail before side effects with `426 Upgrade Required` (`contract_upgrade_required` and `X-Envai-Required-Contract-Version: 3`). See [`docs/wiki.md`](../../docs/wiki.md) and [Workspace knowledge guide](../../docs/guides/workspace-knowledge.md).

## Opt-in PII anonymization

The protected client context contract adds `recoverProtectedContext`, the certified
snapshot schema and `ChatMessageRequest.protected_context`. The client holds the
exact prior protected history and dictionary as one receipt-bound snapshot, and
can submit it after retention expires without reanalyzing prior text. The optional
top-level dictionary is an append-only overlay. The per-field tool policy
`ProjectTool.pii` defines `none`, `required`, and `optional` with omitted fields
defaulting to `none`. Turn/call-limited selection is represented by
`tool_pii_fields` and `pii_fields`. See [PII guide](../../docs/guides/pii-anonymization.md).
Synthetic wire-shape fixtures are `fixtures/atp/protected-context-snapshot.json`,
`protected-context-next-message.json`, `tool-pii-policy-registration.json` and
`tool-pii-policy-resolution.json` in the same directory. The fixture receipt is
deliberately not a valid signature and cannot be submitted to a real gateway.


`POST /api/v1/atp/v3/chats/{chat_id}/messages` accepts an optional strict boolean `anonymize` (opt-in only, defaulting to `false`) and a `dictionary` seed overlay (`ChatMessageRequest`), and acknowledges protected turns with `"anonymize": true` (`ChatMessageAccepted`). `events.json` declares `turn.anonymization.started` (metadata-only `{ turn_id }` emitted once as an admitted opted-in turn enters initial anonymization before the first analyzer call, followed by adjacent sanitized `turn.started` and initial `turn.dictionary.delta` before inference; opt-out keeps `turn.started` first), `turn.anonymization.finished` (metadata-only `{ turn_id, status }` with `status` in `succeeded`, `failed`, or `cancelled`, same project/chat/turn envelope with `agent: null`, positive `seq`, and normal resident replay, never reconstructed across restarts, emitted once for the admitted opt-in initial privacy preflight outcome immediately after atomic `turn.started` and initial `turn.dictionary.delta` and before any model calls or a terminal event, including admitted preparation failures before `turn.anonymization.started` could be emitted, never for rejected requests, opt-out turns, or journal-only historical recovery, and with `succeeded` distinct from overall turn outcome), `turn.dictionary.delta`, and optional `anonymize`, `dictionary_revision`, and `dictionary_delta` fields on the terminal events. `GET /api/v1/atp/v3/chats/{chat_id}/dictionary` (`recoverChatDictionary`) returns `DictionaryRecoveryResponse`, either `ChatDictionaryResponse` or `TurnDictionaryResponse`. Native file originals are conservatively rejected if they would reach a provider unprotected (including in history), and dictionary mappings are never stored in the durable spool or journal. Synthetic payloads are in `fixtures/atp/pii-dictionary-delta.json`, `fixtures/atp/pii-dictionary-full.json`, and `fixtures/atp/pii-dictionary-turn.json`. The `pii_anonymization` feature and `turn.anonymization.started`, `turn.anonymization.finished`, and `turn.dictionary.delta` event types are advertised only when the gateway is configured; SDK consumers should treat capability discovery as optional and ignore unknown additive event types. ATP v2 (`events-v2.json`) and Console are unchanged. See the [PII anonymization guide](../../docs/guides/pii-anonymization.md).

## Chat cron wakeups

The native `cron` server tool lets an enabled agent create, list, and cancel finite schedules (`create`, `list`, `cancel`). Schedules carry an interval or a daily time in an IANA timezone, require `repeat_count` or `until`, and end at a fixed horizon of `created_at + CHAT_CRON_MAX_DURATION_DAYS` that updates cannot renew. Each occurrence has at most four delivery attempts (one initial plus three retries) and is admitted idempotently, so a repeated delivery returns the same `turn_id` and `dispatch_mode`.

- `same_chat` injects the wakeup into a busy origin chat or opens a new turn when it is idle.
- `new_chat` creates one fresh chat per occurrence in the same workspace with the team explicitly inherited from the origin chat and an empty history.
- A human message during an active turn still answers `409 turn_in_progress`, and delete fences only occurrences that are not yet admitted.
- Delivery uses HMAC-signed internal HTTP under `/internal/v1/crons/*`. These routes are not in `openapi.yaml`, the edge answers `404` on `/internal*`, and the gateway receives no new SQL grants.

Prompt configuration and occurrence snapshots are the only content the control plane stores for cron, and they are deleted when an occurrence or schedule reaches a terminal state, and the event trace, `completions`, logs, and accounting stay metadata only. Provider cost of a cron turn follows the ATP v3 rule: unknown cost is `null`, never defaulted to `0`. Deployment steps and reliability limits are in the [chat cron guide](../../docs/envai-aaas-cron.md); the service signature vectors live in `cron-service-signature.json`.

## Chat attachment preparation

`openapi.yaml` defines the six chat attachment operations and their private metadata resources. `fixtures/chat-attachments/` contains synthetic ready, queued, failed and scheduled-recovery examples. Attachments reuse conversion without creating Wiki sources or indexes. Messages carry ordered IDs plus a stable idempotency key; `events.json` adds an optional manifest to `turn.started`, next to the optional cron `source`. Original files reach models that accept native file input unchanged, and upload starts no implicit OCR, transcription, or Markdown conversion. This requires the separately advertised `chat_attachments` capability even when contract 3 is selected. See [chat attachments](../../docs/guides/chat-attachments.md).

## Durable completion terminal snapshots

`terminal-snapshot.json` defines `CompletionTerminalSnapshot`, the optional metadata-only `terminal_snapshot` returned on `GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions/{completion_id}` (and list entries) when `X-Envai-Contract-Version: 3` is negotiated. It records `event_id`, `occurred_at`, `event_type` (`turn.completed`, `turn.cancelled`, or `turn.failed`), optional `v` and `accepted_protocol_version`, and frozen terminal `data` (including `turn_id`, `usage`, `cost`, optional `chat_usage` and `chat_cost`, and the finish/cancel/failure metadata). It is not a replayable ATP event envelope and never stores prompt or assistant text.

`fixtures/completion-terminal/` contains both synthetic pending-cost examples (`completed.json`, `recovered.json`) and byte-exact journal outputs captured from execution-plane tests against a disposable PostgreSQL database with synthetic providers (`actual-completed.json`, `actual-recovered.json`, recorded in `provenance.json`). `fixtures/control-plane-http/` contains byte-exact authenticated GET responses (`completion-legacy.json`, `source-conversion-retry.json`, and `provenance.json`) captured from the control-plane test harness.

## Deterministic provider scenarios

`scenario.json` validates the JSON representation of a version 1 scenario. The scenario gateway accepts the same structure as JSON or YAML, then validates lane selectors, bounds and provider assertions before registering a run. See [Scenario testing](../../docs/guides/scenario-testing.md) for the local stack, application example and controller routes.

The scenario controller is a test-only listener in a separate binary. Its routes are not part of the public OpenAPI contract and are unavailable on hosted Envai and the normal self-hosted gateway. Scenario clients continue using the unchanged ATP v3 contract for messages, streaming and client-tool outputs.

## Code generation

Generate clients or server stubs with `openapi-generator` or `oapi-codegen`. Because `openapi.yaml` references `events.json`, `wiki.json`, and `terminal-snapshot.json` via relative `$ref` pointers (`./events.json#/$defs/...`, `./wiki.json#/$defs/...`, `./terminal-snapshot.json#/$defs/...`), keep the files together in `packages/contracts/` or configure an import mapping when running your generator.

ATP v3 also emits and advertises `agent.artifact` for explicitly assigned `generate_image` and `register_artifact` server tools. Generic workspace outputs include `path` under `/artifact/`; generated media include `generation_id` and `expires_at`, never signed URLs or binary copies. ATP v3 also emits and advertises `agent.artifact.mutation` for committed ordinary `/artifact/` creates, updates and deletes, carrying `artifact_id`, `path` and `operation`. It is a distinct known type in `events.json`, so strict validators for `agent.artifact` are unaffected and older clients ignore it as an unknown type. ATP v2 remains unchanged. See [Agent artifacts](../../docs/guides/agent-artifacts.md).
