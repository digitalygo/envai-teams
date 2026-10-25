# Errors

Envai surfaces failures at three distinct layers:

1. **HTTP request rejections (`4xx` and `5xx`)**: the control plane or execution plane rejects the request before starting work or before opening an event stream.
2. **Asynchronous execution failures (`turn.failed` or `status: "failed"`)**: a turn (`POST /api/v1/atp/v3/chats/{chat_id}/messages`), image generation (`POST /api/v1/images/generations`), or Wiki V1 operation (`POST /api/v1/workspaces/{workspace_id}/wiki/...`) is accepted with `202 Accepted` and later fails during execution.
3. **Incomplete or pending provider cost accounting (`cost_usd: null`, `usage_cost.status: "pending"`)**: a turn or wiki operation completes functionally (`turn.completed` or `status: "completed"`), while upstream provider cost metadata is not yet finalized. Pending cost is not an execution error.

## 1. HTTP error envelope shapes

All JSON error responses place their payload under a top-level `error` object, with fields determined by the plane and subsystem that produced the error. Do not assume every endpoint includes both `code` and `details`:

### Standard control-plane errors

Standard Laravel control-plane exceptions return `error.type` and `error.message`, plus `error.details` on validation or provider errors:

```json
{
  "error": {
    "type": "validation_error",
    "message": "The given data was invalid.",
    "details": {
      "team_id": [
        "The team id field is required."
      ]
    }
  }
}
```

### Contract negotiation and Wiki V1 errors

Contract version middleware (`NegotiateContractVersion`) and Wiki V1 domain exceptions (`WikiException`) return both `error.code` and `error.type` set to the same machine-readable identifier:

```json
{
  "error": {
    "code": "contract_upgrade_required",
    "type": "contract_upgrade_required",
    "message": "Upgrade to contract version 3 for this resource."
  }
}
```

### Execution-plane (Go gateway) errors

Execution-plane endpoints return `error.type` and `error.message`, and add `error.code` when multiple conditions share the same HTTP status code (`400`, `409`, `422`, `426`, `503`):

```json
{
  "error": {
    "type": "conflict",
    "code": "turn_in_progress",
    "message": "turn already in progress"
  }
}
```

## 2. HTTP status codes and machine codes

| HTTP status | `error.type` | `error.code` (when present) | Where it occurs and what it means |
| --- | --- | --- | --- |
| `400 Bad Request` | `invalid_request` | *(omitted)* | Malformed JSON body or negative/non-integer `?after=` cursor on the Go gateway. |
| `400 Bad Request` | `invalid_request` or `unsupported_contract_version` | `unsupported_contract_version` | Malformed, empty, duplicate, or unsupported `X-Envai-Contract-Version` header value (only a single `2` or `3` is valid). |
| `401 Unauthorized` | `unauthenticated` | *(omitted)* | Missing, malformed, expired, or revoked `Authorization: Bearer envai_sk_...` token (or missing session on the control plane). Gateway messages include `missing bearer token`, `invalid authorization header`, `malformed api key`, `invalid token`, `unknown signing key`, `invalid token signature`, `token expired`, `token revoked`, and `missing required scope`. |
| `403 Forbidden` | `access_denied` | *(omitted)* | Control plane: the target workspace, agent definition, team, or API key exists but belongs to another user (`Policy` denial), or `GET /api/v1/artifacts/download` has an invalid URL signature. |
| `403 Forbidden` | `managed_wiki_namespace` | `managed_wiki_namespace` | Control plane: `/api/v1/workspaces/{workspace_id}/files*` targeted a protected `/wiki/{inbox,raw,outbox,artifacts}` path. |
| `403 Forbidden` | `forbidden_scope` | `forbidden_scope` | Control plane: completion usage scope ownership mismatch. |
| `404 Not Found` | `not_found` | *(omitted)* | Missing resource ID; foreign or unknown `chat_id` on the Go gateway; unknown, cross-chat, or post-turn `call_id` on `/tool-output`; foreign or missing `UserTool` (`/api/v1/tools/{name}`); foreign, missing, or expired image generation (`/api/v1/images/generations/{record}`) or artifact download; or legacy `/v1/*` path. |
| `404 Not Found` | `file_not_found` | *(omitted)* | Workspace file or directory does not exist on the fake filesystem (`/api/v1/workspaces/{workspace_id}/files*`). |
| `404 Not Found` | `source_not_found`, `operation_not_found`, `category_not_found` | Same as `type` | Wiki V1 source, operation, or category does not exist in the workspace (or the source is withdrawn/deleted on download). |
| `409 Conflict` | `conflict` | `turn_in_progress` | Execution plane: `POST .../messages`, `POST .../fork`, or `POST .../restore` arrived while a turn is already active on the chat. |
| `409 Conflict` | `conflict` | `no_turn_in_progress` | Execution plane: `POST .../cancel` or `POST .../steer` arrived when no turn is active on the chat. |
| `409 Conflict` | `conflict` | `tool_already_resolved` | Execution plane: duplicate `POST .../tool-output` for a `call_id` already resolved during the active turn. |
| `409 Conflict` | `conflict` | `tool_timed_out` | Execution plane: `POST .../tool-output` arrived after the tool's `timeout_seconds` deadline during the active turn. |
| `409 Conflict` | `conflict` | *(omitted)* | Execution plane: `POST /api/v1/atp/v3/chats/{chat_id}/approval` (returns `"message": "not implemented"`), or `POST .../fork` pre-check when source chat is busy. |
| `409 Conflict` | `file_conflict` | *(omitted)* | Control plane workspace files API: creating a file that already exists, updating/downloading/converting a directory, or attempting to delete `/`, `/wiki`, or `/skills`. |
| `409 Conflict` | `idempotency_conflict`, `catalog_revision_changed`, `source_not_withdrawable`, `wiki_disabled` | Same as `type` | Wiki V1: reused `Idempotency-Key` with a different payload, `catalog_revision` changed across paginated category index reads, source cannot be withdrawn, or Wiki V1 is disabled. |
| `413 Payload Too Large` | `invalid_request` / `payload_too_large` | *(varies)* | Request body exceeds gateway or upload size limits. |
| `422 Unprocessable Entity` | `validation_error` | `invalid_fork_destination` (on `/fork`) | Request validation failure: missing/invalid fields, prohibited `user_id`/`workspace_id`/`team_id`, `config.max_tokens` on an agent, deleting a team that still has chats, unavailable catalog model, expired/bound `upload_id`, or an invalid `destination_chat_id` on `/fork`. |
| `422 Unprocessable Entity` | `invalid_path`, `file_too_large`, `file_service_error` | *(omitted)* | Control plane workspace files API: path failed validation, file exceeded size/line/memory limits, or fake filesystem returned a malformed payload. |
| `426 Upgrade Required` | `compatibility_error` or `contract_upgrade_required` | `contract_upgrade_required` | Missing `X-Envai-Contract-Version: 3` header on a v3-required route, calling a legacy `/api/v1/chats/{chat_id}/*` mutation route, or reading a legacy completion page or SSE replay tail that contains v3/nullable-cost records. Includes response header `X-Envai-Required-Contract-Version: 3`. |
| `429 Too Many Requests` | `too_many_requests` or `wiki_queue_full` | `wiki_queue_full` (on Wiki runs) | Rate limit exceeded (`throttle` middleware on image generations, uploads, PDF conversion, or provider webhooks) or workspace wiki operation queue is full (1 active + 20 waiting; includes `Retry-After: 30`). |
| `500 Internal Server Error` | `server_error` or `internal_error` | *(omitted)* | Unhandled server error on the control plane (`server_error`) or execution plane (`internal_error`). |
| `503 Service Unavailable` | `unavailable` | *(omitted)* | Execution plane auth middleware could not reach JWKS (`authentication service unavailable`) or both Redis and PostgreSQL (`authorization service unavailable`). |
| `503 Service Unavailable` | `server_error` | `gateway_draining` | Execution plane is draining for graceful shutdown and refused a new turn on `POST /api/v1/atp/v3/chats/{chat_id}/messages`. |
| `503 Service Unavailable` | `file_service_unavailable` | *(omitted)* | Control plane workspace files API could not reach `FAKESYSTEM_API_URL` (or `FAKESYSTEM_API_URL` is not configured). |

## 3. Ownership and `403` vs `404` vs `422`

Because different endpoints bind and authorize resources at different stages, cross-owner or missing resource references produce different status codes depending on the route:

- **`403 Forbidden` (`access_denied`)**: returned on the control plane when a top-level route parameter (`{workspace}`, `{agent}`, `{team}`, `{apiKey}`) matches an existing database row owned by a **different user**. Eloquent resolves the model first, and the owner policy then commonly rejects access with `403`. Not every foreign resource is a `404`.
- **`404 Not Found` (`not_found`)**:
  - Returned on the **execution plane** (`/api/v1/atp/v3/chats/{chat_id}/*`) for **both** nonexistent chats and chats owned by another user (`ResolveChatTarget` scopes the lookup by `(chat_id, user_id)` so cross-user chat existence is never leaked).
  - Returned on the **control plane** when a route parameter does not exist in the database, when `{chat}` or `{completion}` does not belong to `{workspace}` (scoped route bindings), when a client tool (`/api/v1/tools/{name}`) belongs to another user, or when an image generation (`/api/v1/images/generations/{record}`) belongs to another user or has passed its 2-hour `expires_at` deadline.
- **`422 Unprocessable Entity` (`validation_error`)**: returned when a **request body field** references an ID that does not exist or belongs to another user (for example `orchestrator_id` or `members.*.agent_definition_id` on `POST /api/v1/teams`, `team_id` on `POST /api/v1/workspaces/{workspace_id}/chats`, `upload_id` on `POST /api/v1/images/generations`, or `destination_chat_id` on `POST /api/v1/atp/v3/chats/{chat_id}/fork`).

## 4. Reserved and unadvertised ATP features

Two ATP endpoints have special runtime behavior in the current gateway:

- **Approval (`POST /api/v1/atp/v3/chats/{chat_id}/approval`)**: the route is registered and authenticated, but approval resolution is not enabled in the current runtime and always responds with `409 Conflict` (`{"error":{"type":"conflict","message":"not implemented"}}`). Neither `approval` nor any `approval.*` event type appears in `GET /api/v1/atp/v3/capabilities`.
- **Steer (`POST /api/v1/atp/v3/chats/{chat_id}/steer`)**: when a turn is active, the endpoint validates `text` and optional `target_agent_id` (`ag_<ulid>`), emits `turn.steered` on the SSE stream, and returns `202 Accepted`. However, the current runtime records the event without injecting the text into the running LLM prompt loop, and `steer` is intentionally omitted from `capabilities.features`. Clients must check `capabilities.features` rather than assuming `turn.steered` alters model execution.

## 5. SSE `turn.failed` event codes

Once `POST /api/v1/atp/v3/chats/{chat_id}/messages` returns `202 Accepted`, any failure during the turn is delivered on the SSE stream (`GET /api/v1/atp/v3/chats/{chat_id}/events`) as a terminal `turn.failed` event:

```json
{
  "v": 3,
  "id": "evt_01j5abcdefghjkmnpqrstvwxyz",
  "seq": 4,
  "ts": "2026-10-15T12:20:03Z",
  "chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
  "agent": null,
  "type": "turn.failed",
  "data": {
    "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
    "code": "provider_error",
    "message": "turn failed",
    "usage": {
      "input_tokens": 0,
      "output_tokens": 0,
      "cost_usd": null,
      "duration_ms": 412,
      "billing": {
        "status": "inactive"
      }
    },
    "cost": null,
    "chat_usage": {
      "input_tokens": 0,
      "output_tokens": 0,
      "cost_usd": null,
      "duration_ms": 412
    },
    "chat_cost": null
  }
}
```

When durable turn journaling is active on the gateway, `data.message` in `turn.failed` (and in `terminal_snapshot.data.message` on completion GET) is always the fixed sanitized string `"turn failed"` so raw provider errors or credentials never enter persisted metadata or client streams. Always inspect `data.code`:

| `turn.failed` `data.code` | Cause and remediation |
| --- | --- |
| `team_resolution_failed` | The chat's `team_id`, its orchestrator, or one of its member agent definitions could not be loaded from PostgreSQL. Verify `GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}` and `GET /api/v1/teams/{team_id}`. |
| `model_resolution_failed` | Neither the agent's configured `model` nor the platform default in `models_defaults` is available (`upstream_available = true` and not past `sunset_at`). Select an available model from `GET /api/v1/models` (or ask the operator to sync the catalog and set platform defaults). |
| `client_tools_resolution_failed` | The gateway failed to query the calling user's `user_tools` registry in PostgreSQL. |
| `max_iterations` | The orchestrator reached the 20-iteration per-turn parent loop cap without producing a final answer. Send a more focused prompt or break the work into smaller turns. |
| `tool_loop` | The orchestrator repeated identical `delegate_task` calls past the loop-detection escalation limit. Check your orchestrator and subagent `system_prompt` definitions. |
| `interrupted` | The turn was interrupted by a graceful gateway shutdown or recovered as expired after an unclean gateway process loss. |
| `provider_error` | A fatal upstream LLM request failure in the orchestrator's main loop, or in another turn-level step such as context compaction. Self-hosting operators can inspect gateway logs (`make gateway-logs`); hosted users can retry with another model from `GET /api/v1/models` or contact their service administrator. |
| `title_update_failed` | A database failure while loading or persisting the chat title. A failed title-generation provider request does not produce this code: the gateway uses a fallback title and the turn continues. |

Not every provider failure ends the turn. A failed child subagent request is returned to the orchestrator as a structured tool error and the orchestrator can continue. An unresolved child model is also a structured tool error from `delegate_task`, whereas a missing root orchestrator model fails the turn with `model_resolution_failed`.

## 6. Retry safety and idempotency

Not every failed or timed-out HTTP request can be safely repeated:

- **`POST /api/v1/atp/v3/chats/{chat_id}/messages`**: **not automatically retry-safe**. If a request times out or drops the connection after reaching the server, the turn may already be running (`409 turn_in_progress` on immediate retry) or may have already completed (causing a blind retry to start a second, duplicate paid turn). Before retrying an ambiguous `POST .../messages` failure, attach to `GET /api/v1/atp/v3/chats/{chat_id}/events?after=<last_seq>` or check `GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions` to see whether the turn was admitted. `503 gateway_draining`, `426 contract_upgrade_required`, and other explicit pre-admission rejections (such as `400`, `401`, and `422` validation errors) mean no turn was started. A generic transport failure or `5xx` response without a recognized code is ambiguous and not retry-safe.
- **`POST /api/v1/atp/v3/chats/{chat_id}/tool-output`**: **single-use per `call_id`**. If a network error occurs after the gateway processed your first submission, a retry returns `409 tool_already_resolved` while the turn is active, or `404 not_found` after the turn finishes. Inspect the SSE stream for `agent.tool.result` with matching `call_id`.
- **`POST /api/v1/workspaces/{workspace_id}/files/sources` and `/wiki/{inbox/runs,outbox/runs,syncs}`**: **idempotent when you reuse the same `Idempotency-Key`**. Always generate one `Idempotency-Key` per logical upload or operation and reuse that exact header value when retrying a network failure or `5xx` error. Reusing an `Idempotency-Key` with a different request payload returns `409 idempotency_conflict`.
- **`POST /api/v1/images/generations`**: **not idempotent**. Each accepted POST creates a new `igr_<ulid>` generation and dispatches a new provider job (and binds any referenced `upload_id`, causing a second POST with the same `upload_id` to fail with `422`).
- **Read-only `GET` requests and SSE replay**: `GET` endpoints and `GET /api/v1/atp/v3/chats/{chat_id}/events?after=<seq>` are safe to retry because they do not start work, but a retry does not guarantee retained history: it only returns events still held in the gateway's 24-hour resident window and 10,000-event replay buffer.

## Chat attachment failures

With `chat_attachments` enabled, retain the message idempotency key and exact text/ordered IDs for explicit reconciliation. An accepted replay returns the same turn while the input snapshot is retained. The SDK still never automatically resubmits mutations. This guarantee does not apply to historical unkeyed messages.

| Code | Meaning |
| --- | --- |
| `unsupported_native_format` (`422`) | The uploaded original has no native chat mapping. Upload is rejected before storage; accepted chat upload formats are MD, TXT, CSV, PDF, MP3 and MP4. |
| `attachment_not_ready` (`409`) | A selected legacy conversion is pending, or the original is not ready. |
| `attachment_failed` (`409`) | A selected legacy conversion failed; resolve it or explicitly remove that file. |
| `attachment_unavailable` (`409`) | The selected original is withdrawn or expired. |
| `attachment_retry_not_permitted` (`409`) | Native attachments cannot be retried. Legacy conversions are rejected when successful, still scheduled, uncertain, withdrawn, expired, or otherwise ineligible for another attempt. |
| `attachment_original_resource_limit` (`422`) | One original or the total original byte budget exceeds the configured native transport limit. No paid request starts. |
| `attachment_format_unsupported` (`422`) | The original format has no native provider mapping. No paid request starts. |
| `attachment_model_unsupported` (`422`) | The resolved model does not advertise the required input modality. The model is never changed automatically. |
| `attachment_capability_unavailable` (`503`) | Model capability metadata could not be resolved. The turn fails closed before provider transport. |
| `attachment_checksum_mismatch` (`409` or `503`) | A requested or stored accepted-input checksum or length does not match. No bytes are sent. |
| `attachment_input_unavailable` (`404`) | The accepted private snapshot is missing, unfinished, not yet accepted or past retention. |
| `attachment_input_preparation_pending` (`503`) | A native input snapshot is incomplete or its original is unavailable. No turn was accepted; retry the same message key while the source remains available. |
| `attachment_context_limit_exceeded` (`422`) | Complete context does not fit; no turn starts and no implicit truncation occurs. |
| `idempotency_conflict` (`409`) | The key was reused with changed input, including a changed attachment order. |
| `chat_attachments_unavailable` (`426`) | The gateway does not support enabled attachment preparation. |
| `attachment_preparation_failed` (`503`) | Preparation could not be completed; preserve the key and reconcile. |

Wiki infrastructure failures may leave a file outcome `deferred` while the converted source remains in the inbox for another explicit operation. `wiki_orchestrator_unavailable` identifies supervisor unavailability; it does not prove a defective document. Provider diagnostics expose stable sanitized codes, without raw bodies or signed URLs.
