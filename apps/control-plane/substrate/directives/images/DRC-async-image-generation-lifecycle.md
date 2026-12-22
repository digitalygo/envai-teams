---
type: integration
priority: high
area: images
---

# Async image-generation lifecycle with webhooks and polling fallback

## Purpose & Context

Image generation is slow enough that Envai must treat it as an asynchronous workflow by default. A provider call may be accepted immediately, complete later, fail later, or arrive back through a delayed webhook. Without a persisted local request record, webhook correlation is unreliable and provider drivers cannot be tested end to end.

This directive defines the mandatory lifecycle for image-generation requests across HTTP submission, database persistence, provider submission, attempt-level tracking for fallback and retries, provider-level webhook ingestion, model-level result processing, application-layer result finalization, request-row projection from attempts, outbound internal event emission, and cron-based polling fallback. It complements `substrate/directives/providers/DRC-ai-provider-driver-architecture.md` and `substrate/directives/images/DRC-canonical-image-generation-contract.md`.

Every persisted lifecycle record defined here is bounded by the generation `expires_at` deadline, encrypted before its database or S3 write, and hard-deleted at expiry. `substrate/directives/images/DRC-generation-scoped-media-retention.md` owns that boundary, the encryption envelope, the volatile key custody, and the purge mechanics. This directive states how request, attempt, provider event, and delivery records observe it.

This directive explicitly allows **database persistence for requests, jobs, and provider events**. That does not conflict with the existing rule that **model definitions stay class-based and must not live in the database**.

## Actors and Roles

- **API client**: submits an image-generation request including a required `webhook_url` and later reads job status or final result through Envai endpoints.
- **Submission Action and Form Request**: validate canonical input, create the persisted request record and initial attempt record, resolve drivers through the router, and submit the upstream job.
- **Persistence layer**: stores every request, individual attempt records for each provider submission, provider identifiers, lifecycle state, normalized result, failure details, and provider callback events, all bounded by the generation `expires_at` and encrypted before write.
- **Attempt record**: per-submission row tracking a single provider dispatch attempt, including its provider, concrete model, callback token, provider identifiers, lifecycle state, and routing metadata.
- **Provider driver**: handles provider-level submission, callback URL registration, webhook authentication, webhook envelope parsing, polling, and provider-wide status extraction.
- **Model driver**: handles model-level payload mapping, terminal result normalization, non-terminal progress interpretation, and model-specific failure normalization.
- **Webhook Action**: receives provider callbacks through a provider-level endpoint, delegates provider-level verification to the provider driver, and delegates model-level payload interpretation to the resolved model driver.
- **Result finalizer**: application-layer Action or dedicated service that persists the normalized terminal response, stores generated files, updates generation-scoped file references with the generation deadline, and dispatches internal completion or failure events. It is active only while `now < expires_at`.
- **Outbound webhook sender**: listener or queued job pipeline that reacts to internal finalization events and sends Envai-owned client webhooks.
- **Reconciliation scheduler**: runs polling as a safety net for jobs that are still non-terminal or may have missed a webhook, within the active window only.
- **Purge scheduler**: owns hard deletion of the generation graph and drives physical object deletion from the content-free `media_storage_objects` journal defined by `substrate/directives/images/DRC-generation-scoped-media-retention.md`.

## Implementation Requirements

### Persistence-first rule

- Every image-generation request must be persisted in the database **before** any upstream provider submission is attempted.
- An initial attempt row must be created for the chosen provider before the upstream call.
- The parent request row provides the client-facing aggregate state, while attempt rows own per-provider identifiers, correlation tokens, and lifecycle details.
- Model definitions remain class-based in PHP. Only request lifecycle data, attempt tracking data, provider event data, and normalized results are persisted.
- Every persisted content field, bound upload, and generated output is bounded by the generation `expires_at` and is encrypted before the database or S3 write, per `substrate/directives/images/DRC-generation-scoped-media-retention.md`.

### Mandatory persisted records

Implementation must persist at least these records.

#### `image_generation_requests`

This is the primary client-facing lifecycle table and the canonical aggregate of the request state. It must contain at least:

- `id` or `ulid`: opaque, server-generated, never sequential Envai job identifier exposed publicly
- `status`: canonical lifecycle state projected from the latest non-superseded attempt
- `model`: canonical public model code such as `google/nano-banana-2`
- `provider`: provider key of the active or winning attempt
- `allowed_providers`: nullable JSON array of provider keys from the client `providers` field
- `routing_strategy`: string describing the routing strategy used
- `routing_score`: nullable numeric score of the chosen provider
- `routing_snapshot`: nullable JSON payload of the routing snapshot at selection time
- `current_attempt_id`: nullable foreign key reference to the active or latest attempt record
- `webhook_url`: required client callback target stored as provided for outbound Envai webhook delivery during the current test phase
- `request_payload`: canonical validated request snapshot
- `effective_payload`: normalized effective request snapshot after defaults and precedence rules
- `result_payload`: nullable normalized canonical response payload projected from the winning attempt
- `result_files`: nullable stored file-reference payload or relation for generated artifacts projected from the winning attempt, valid only inside the active window
- `error_payload`: nullable normalized failure payload projected from terminal attempts
- `expires_at`: the single authoritative and immutable generation deadline, equal to `created_at` plus two hours, set at acceptance and never extended; every child record and bound upload inherits it through the request relation
- `completed_at`: nullable timestamp for terminal completion
- `last_webhook_at`: nullable timestamp for latest accepted webhook
- `last_polled_at`: nullable timestamp for latest polling attempt
- `next_poll_at`: nullable timestamp for next scheduled reconciliation poll

#### `image_generation_attempts`

This table tracks every upstream provider submission attempt for a given request, enabling cross-provider fallback, retry auditing, and independent webhook and polling correlation per attempt. It must contain at least:

- `id` or `ulid`: opaque, server-generated, never sequential attempt identifier
- `request_id`: cascading foreign key to `image_generation_requests`
- `attempt_number`: sequential attempt number within the request
- `provider`: provider key for this attempt
- `model`: concrete model code such as `vertex/google/nano-banana-2`
- `provider_driver`: resolved provider-driver class name for this attempt
- `model_driver`: resolved model-driver class name for this attempt
- `callback_token`: internal correlation token unique to this attempt
- `provider_request_id`: nullable upstream submission identifier
- `provider_job_id`: nullable upstream job identifier
- `status`: attempt-level canonical lifecycle state
- `request_payload`: canonical validated request snapshot
- `effective_payload`: normalized effective request snapshot after defaults
- `result_payload`: nullable normalized canonical response payload for this attempt
- `result_files`: nullable stored file-reference payload for this attempt
- `error_payload`: nullable normalized failure payload for this attempt
- `submitted_at`: nullable timestamp for upstream submission
- `completed_at`: nullable timestamp for terminal completion
- `last_webhook_at`: nullable timestamp for latest accepted webhook for this attempt
- `last_polled_at`: nullable timestamp for latest polling attempt
- `next_poll_at`: nullable timestamp for next scheduled reconciliation poll
- `latency_ms`: nullable end-to-end latency from `submitted_at` to `completed_at`
- `routing_score`: nullable numeric score assigned by the router for this attempt
- `routing_snapshot`: nullable JSON payload of the routing snapshot at selection time
- `superseded_at`: nullable timestamp when this attempt was superseded by a newer fallback attempt

Every content-bearing column on this table inherits the parent generation `expires_at`, and the purge hard-deletes the row at expiry. There is no per-row retention timer and no child `expires_at` column. `request_id` is a cascading foreign key to `image_generation_requests`, so the attempt is removed with the request and its deadline is always resolved through the parent.

Each attempt is an independent submission with its own provider identifiers and callback token. Fallback submissions create new attempt rows under the same parent request.

#### `image_generation_provider_events`

This event table is mandatory for idempotency, debugging, and lost-callback recovery. It must contain at least:

- `id` or `ulid`
- `request_id`: nullable cascading foreign key to `image_generation_requests` when matched; the event inherits the generation deadline through it and carries no `expires_at` column
- `attempt_id`: nullable cascading foreign key to `image_generation_attempts` when the event is correlated to a specific attempt
- `provider`
- `provider_event_id`: nullable upstream event identifier when available
- `provider_job_id`: nullable upstream job identifier
- `event_kind`: webhook, polling, submit-ack, or similar explicit label
- `payload_hash`: deduplication hash when provider event IDs do not exist
- `payload`: sanitized provider payload snapshot, encrypted at rest
- `processed_at`
- `status`: accepted, ignored-duplicate, failed-processing, or similar explicit state

Only callbacks that match a live, active attempt produce a row here. An unknown, unmatched, expired, or late callback returns a generic 200 acknowledgement and persists no event row, no payload hash, and no payload copy. There is no orphan webhook retention. Every provider webhook request, matched or not, passes through the same uniform provider webhook rate limit defined by `substrate/directives/images/DRC-generation-scoped-media-retention.md`, and the limiter must not reveal whether the callback matched or whether the generation existed.

#### `image_generation_delivery_events` or equivalent delivery tracking

Outbound notification tracking is required when Envai sends client webhooks. It must contain at least:

- `id` or `ulid`
- `request_id`: cascading foreign key to `image_generation_requests`; the delivery inherits the generation deadline through it and carries no `expires_at` column
- `event_name`
- `target_url`
- `payload`
- `attempt_count`
- `last_attempt_at`
- `delivered_at`
- `status`

#### `media_storage_objects`

Physical object deletion runs from one durable, content-free journal. The journal must contain at least:

- `id` or `ulid`
- `request_id`: nullable reference, retained after the request graph is hard-deleted for reclamation, with no cascade foreign key so the row is not removed with the content graph
- `disk`: storage disk name at write time
- `object_key`: full managed-prefix key of the object to delete
- `object_kind`: upload, generated-output, losing-attempt-output, or intermediate
- `written_at`
- `delete_state`: pending, deleted, or failed
- `delete_attempts`
- `last_attempt_at`

`media_storage_objects` records object keys and delete state only. It must never record content, keys, ciphertext, prompts, `project_id`, `api_key_id`, `idempotency_key_hash`, or provider payloads, and it may outlive the content rows precisely because it is content-free. It carries no cascade foreign key to the generation graph, so request-graph deletion never removes a pending physical deletion. A row is deleted immediately once the corresponding object absence is confirmed, so the journal never becomes a per-generation audit record. Every object written for a generation joins `media_storage_objects` at write time, including losing-attempt outputs that the winning result never references.

Under the accepted, narrowly scoped `e320` authorization (approved implementation contract for local implementation and verification; not yet deployed or activated), a separate private identifying two-reference association links `project_id` to the exact unresolved `media_storage_objects` row. It is created atomically at reservation before any storage I/O (including uploads, generation outputs, losing-attempt outputs, and intermediate or staging objects), survives request-graph or parent deletion until confirmed physical removal or absence closure even past the cleanup overrun alert threshold, and is removed atomically together with the `media_storage_objects` row only after confirmation. It carries no `api_key_id`, generation, request, attempt, provider, or webhook ID, content, cost, or storage coordinates, has no secondary uses (no API, Console, reporting, telemetry, billing, log, or metric exposure), enforces no TTL completion and no early deletion, performs no retroclassification or backfill of unlinked historical rows, keeps `e259` inactive, and does not weaken the two-hour retention boundary or cryptographic boundary.

### Cascade and purge ownership

- The purge scheduler owns the retention deadline. It reads the single authoritative `expires_at` on `image_generation_requests` and hard-deletes the request graph in one transaction: request row, attempt rows, provider event rows, delivery rows, and content-bearing child rows.
- Attempt, provider event, and delivery rows use cascading foreign keys to the request. They carry no `expires_at` column and inherit the deadline through the relation. A bound upload carries the request foreign key and adopts the parent deadline on binding. The schema must not leave a content-bearing child row that survives the request delete.
- `media_storage_objects` rows are content-free, carry no cascade foreign key to the generation graph, and are removed only after the corresponding object absence is confirmed: for `e320`-covered linked rows, the journal row and its `e320` private project-to-journal association are removed atomically together (a failed physical delete keeps both, raises an alert, and retries, without TTL completion or early deletion), whereas reclaiming unlinked legacy rows remains ordinary journal-only removal upon confirmed object absence and proves no tenant coverage, with no retroclassification. After completion, only aggregate content-free operational counters remain; no per-generation audit is retained.
- The boundary guard and the purge share one transactional guard so an expiry-time webhook and the purge cannot both mutate the generation into an inconsistent state.

### Planned summary projection sync (not yet implemented)

- Under the planned console image dashboard extension (not yet implemented), a separate project-scoped typed no-TTL summary projection will be created in the admission transaction and updated only for explicit typed fields (`provider`, `status`, `submitted_at`, `completed_at`) inside authoritative state-transition transactions (submission, fallback, finalization, and cancellation).
- Jobs, finalizers, callbacks, and purge will never re-insert summary rows, and the projection will carry no foreign key to `image_generation_requests`, so the two-hour hard deletion of `image_generation_requests`, `image_generation_attempts`, `image_generation_provider_events`, and `image_generation_delivery_events` stays unchanged.
- Unobserved or unreliable timestamps will remain `null`; recorded timestamps and derivable durations represent Envai-measured lifecycle timings rather than provider execution metrics.
- The seven canonical lifecycle states remain unchanged and are never mutated on the API record at `expires_at` (any expired-without-outcome label for an in-progress generation past `expires_at` is console presentation only).
- The summary projection will never store costs, `api_key_id`, `idempotency_key_hash`, prompts, URLs, or payloads, and deleting a company or project will cut access immediately and clean up summary rows without waiting on S3.

### Public and provider endpoints

The lifecycle must use these endpoint roles:

- `POST /api/v1/images/generations`
  - creates the local request row
  - submits the upstream job
  - returns an asynchronous acceptance response
- `GET /api/v1/images/generations/{request}`
  - returns current lifecycle state
  - returns final normalized payload when terminal and successful
  - returns normalized error payload when terminal and failed
  - continues to return `404` at and after `expires_at`
- `POST /api/v1/webhooks/providers/{provider}`
  - provider-level callback ingestion endpoint
  - must not require a public `model` parameter in the route

Planned session-only endpoints (`GET /api/v1/images/generations` and `GET /api/v1/images/history/{record}`, not yet implemented) will serve verified human sessions authorized on the live project without granting any new project API key (`ProjectKeyPrincipal`) history right. Console image generation will continue to require a mandatory `webhook_url` using a fixed, platform-managed same-stack HTTPS receipt per environment, with real submission disabled until HTTPS reachability is verified in the target deployment.

### Canonical lifecycle states

The persisted request must use canonical states from this set:

- `accepted`
- `submitted`
- `queued`
- `processing`
- `succeeded`
- `failed`
- `cancelled`

Rules:

- `accepted` means the local request row exists and Envai accepted the request.
- `submitted` means the upstream provider submission returned successfully, even if remote processing has not started.
- `queued` and `processing` represent non-terminal upstream work.
- `succeeded`, `failed`, and `cancelled` are terminal.
- Webhook handling and polling must converge on the same canonical state machine.

### Correlation strategy

Webhook correlation must operate at the attempt level because each provider submission carries its own callback token and provider identifiers.

- Each attempt row must generate a unique `callback_token` before upstream submission.
- Provider drivers must include that token in the callback URL or in provider-supported metadata whenever possible.
- Matching priority for incoming webhooks must be:
  1. `callback_token` on the attempt row
  2. `provider_job_id` on the attempt row
  3. `provider_request_id` on the attempt row
- If a valid webhook is received but no live active attempt row can be matched, acknowledge it with a generic 200 and drop it. Do not persist an event row, a payload hash, or a payload copy. There is no orphan webhook retention.
- Webhook resolution must instantiate the concrete model driver from the matched attempt row, not from the request-level canonical model code. This prevents a delayed webhook from one provider from being processed by a different provider's model driver after a fallback has occurred.

### Submission flow

The mandatory submission flow is:

1. Route binds directly to the image-generation Action.
2. Form Request validates the canonical request shape, including optional `providers`.
3. Action creates the `image_generation_requests` row with status `accepted` and persists the canonical `model`, optional `allowed_providers`, and client `webhook_url`.
4. Action builds the canonical request DTO.
5. Action delegates to the image router for canonical-to-concrete resolution, provider filtering, and candidate scoring.
6. The router returns a routing decision with a chosen concrete model code and ordered fallback chain.
7. Action creates an initial `image_generation_attempts` row for the chosen provider with unique `callback_token`, concrete `model`, and initial status.
8. Action updates the request row with `current_attempt_id`, `routing_strategy`, `routing_score`, and `routing_snapshot`.
9. Action resolves the chosen provider-driver class and model-driver class from the concrete model code through `ProviderRegistry`.
10. Model driver computes effective normalized request data.
11. Provider driver submits the upstream job and registers a provider callback URL containing the attempt-level correlation token when supported.
12. Action updates the attempt row with `provider_request_id`, `provider_job_id`, and `submitted_at`, and updates the request row with the new non-terminal state projected from the attempt.
13. Action returns `202 Accepted` with the local request identifier and status endpoint.

### Initial HTTP response contract

The initial submission response must be asynchronous and must contain at least:

- `id`: local Envai request identifier
- `status`: canonical non-terminal state projected from the active attempt
- `provider`: provider key chosen by the router
- `model`: canonical public model code, not the concrete provider-bound code
- `webhook_url`
- `status_url`
- `created_at`

The initial response must not pretend the generation is complete unless the provider truly returned a final success synchronously and the request row was finalized in the same request.

### Provider-level webhook ingestion

Webhook ingestion is provider-level for acceptance and envelope handling.

- The webhook route resolves only the provider key.
- The provider driver must verify signature, shared secret, timestamp, or equivalent provider-specific authenticity mechanism.
- The provider driver must parse the raw webhook envelope and extract:
  - provider event ID when available
  - provider request or job ID when available
  - callback token when available
  - provider status or event type
  - raw payload for downstream model-level processing
- The webhook handler must match the callback token, provider job ID, or provider request ID to the corresponding attempt row. The matched attempt row determines the concrete model driver to instantiate.
- The provider driver must reject invalid or unauthenticated callbacks before any model-driver processing occurs.
- A callback that matches no live active attempt, or that arrives at or after the generation `expires_at`, is acknowledged with a generic 200 and dropped before any row or payload is written.
- Every provider callback, including unknown, unmatched, expired, and late ones, is subject to one uniform provider webhook rate limit applied without reference to correlation or match state. The rate-limit response must not reveal match status or generation existence.
- The generic acknowledgement is identical for unknown and expired callbacks so it does not confirm generation existence.

### Queued provider event execution

The developer approved this non-blocking correction on 20 November 2026 after a provider callback occupied the sole local HTTP process for 93 seconds and concurrent image admissions exceeded their 15-second deadline.

- Authenticate, correlate and durably persist the encrypted, generation-scoped provider event before acknowledging it. Preserve the same generic 200 response for accepted, duplicate, unknown and expired callbacks and the existing uniform rate limit.
- The HTTP handler must not download, transform or store generated images. Process a matched event through a durable queued job carrying identifiers only, then reuse the existing model interpretation, shared finalizer and outbound delivery pipeline.
- Recheck active request, attempt ownership, key availability, supersession, terminal state and the original expiry inside the worker. No job, duplicate, retry or queue delay may extend retention or restore expired content.
- Serialize duplicate work and provide bounded recovery for a persisted event whose queue dispatch or worker execution was interrupted. Do not silently use synchronous queue execution or return success without either a durable recovery obligation or successful dispatch.
- Keep all content and decrypted payloads out of queue bodies, logs and exceptions. Existing encryption and payload sanitation boundaries remain authoritative.
- Preserve storage-before-terminal-event ordering, native error semantics, project/key isolation and idempotent accounting. Do not introduce new endpoints, schema, credentials, dependencies or paid verification.
- The local HTTP runtime must allow bounded concurrent admission, status and download requests without changing public exposure, callback scope, privileges or resource isolation. Verify this with synthetic non-billable fixtures before activation.

### Model-level webhook result processing

Webhook result interpretation is model-level and attempt-scoped.

- The webhook handler must first resolve the matched attempt row using callback token, provider job ID, or provider request ID.
- The concrete model driver must be instantiated from the attempt row's stored `model_driver` class name, not from the request-level canonical model code.
- The model driver must interpret the provider payload into one of the canonical lifecycle states.
- The model driver must normalize successful terminal output into the canonical image response payload.
- The model driver must normalize terminal failures into a stable canonical failure payload.
- Terminal state updates must be written to the attempt row first, then projected back to the parent request row.
- Non-terminal webhook updates must update attempt status, timing, and provider metadata without overwriting a terminal state incorrectly.
- Delayed or superseded attempt callbacks must be stored on the attempt row but must not overwrite the finalized winner on the parent request row.
- When `now >= expires_at`, model-level processing no-ops. It must not write an attempt row, normalize a payload, or recreate a deleted generation.

### Application-layer result finalization

After model-level interpretation reaches a terminal state for an attempt, one application-layer finalization step must run before Envai considers the request complete.

- The Webhook Action or the shared state-transition service must hand terminal normalized data to `ResultFinalizer`.
- `ResultFinalizer` must:
  1. persist the normalized terminal payload on the attempt row,
  2. persist generated files or output artifacts through a storage service while the generation is active,
  3. update the attempt row with generation-scoped artifact references and terminal timestamps,
  4. project the terminal result from the winning attempt row to the parent request row,
  5. mark the parent request row with terminal timestamps and the projected `provider`,
  6. supersede any previous non-winning attempt rows,
  7. dispatch one internal domain event describing the finalized state.
- The persisted `webhook_url` from the parent request row is the delivery target used by downstream outbound webhook jobs or listeners.
- No outbound client webhook may be sent before finalization succeeds.
- Non-terminal updates must not dispatch terminal finalization events.
- Polling and webhook completion must reuse the same `ResultFinalizer` path.
- `ResultFinalizer` no-ops when `now >= expires_at`. It must not recreate rows, artifacts, or `media_storage_objects` rows for an expired generation.
- Storage-before-finalization ordering is preserved while the generation is active: artifacts are persisted and referenced before any terminal event is dispatched.
- Generated outputs and losing-attempt outputs are registered in `media_storage_objects` at write time so the purge can delete them at expiry.

### Polling fallback

Webhook delivery is the primary asynchronous mechanism, but it is not sufficient on its own.

- Every async image provider integration must also implement polling in the provider driver.
- A scheduled command or cron-backed scheduler must poll non-terminal requests as a safety net.
- Polling must run at least every minute unless a later directive sets a different cadence.
- Polling selection must target non-terminal attempt rows, not request rows. Selection criteria:
  - attempt is non-terminal
  - attempt was already submitted upstream
  - attempt is due according to `next_poll_at`
  - attempt is not superseded
  - the parent generation `expires_at` is still in the future
- Polling must skip and no-op expired generations. It must never recreate deleted data or extend a deadline.
- Polling must instantiate the concrete model driver from the attempt row's stored class name.
- Polling responses must reuse the same model-level normalization path used by webhook processing.
- Polling responses that reach a terminal state must reuse the same finalization path used by webhook processing.
- If a webhook already completed the attempt, later polling must no-op safely.
- Polling must stop automatically when a terminal state is reached on the attempt.

### Provider versus model responsibilities

The split is mandatory:

- **Provider-level responsibilities**:
  - callback route identity
  - webhook authentication
  - generic envelope parsing
  - provider status extraction
  - polling transport
  - provider-wide error handling
- **Model-level responsibilities**:
  - result payload interpretation
  - success normalization
  - failure normalization
  - progress mapping into canonical lifecycle states
  - model-specific output shaping
- **Application-level finalization responsibilities**:
  - persist terminal normalized result payloads on attempt rows
  - store generated files and generation-scoped references
  - project terminal state from attempt rows to parent request rows
  - supersede non-winning attempts
  - update parent request rows atomically from attempt state
  - emit internal lifecycle events
  - trigger downstream outbound client webhook delivery indirectly through listeners or jobs
  - no-op all lifecycle work at or after `expires_at` and never recreate expired data
- **Retention-level responsibilities**:
  - own the `expires_at` guard across read, job, webhook, poll, finalize, and delivery paths
  - hard-delete the expired request graph and its cascade rows
  - drive physical object deletion from `media_storage_objects`
  - keep plaintext, keys, and ciphertext out of logs and queue payloads

### Idempotency and concurrency

- Webhook handling must be idempotent at the attempt level.
- Polling handling must be idempotent at the attempt level.
- Webhook and polling must call one shared state-transition service instead of duplicating update logic.
- Duplicate provider events must be ignored safely using `provider_event_id`, `payload_hash`, or both, scoped to the attempt.
- Terminal state updates must use locking or transactional guards so a duplicate or late event cannot corrupt the final result on either the attempt or parent request row.
- A terminal attempt must not transition back to a non-terminal state.
- A terminal request must not transition back to a non-terminal state, even if a superseded attempt receives a late success callback.
- Finalization and outbound notification scheduling must also be idempotent.

### Security

- Verify provider signatures whenever the provider supports them.
- When signatures are unavailable, require a provider-specific shared secret or callback token verification scheme.
- Apply replay protection using timestamps, event IDs, or short-lived callback verification rules.
- Store sanitized webhook payloads only. Never persist secrets, raw auth headers, or unnecessary binary blobs.
- Stored output files must use controlled storage backends and must never depend on transient in-memory blobs after finalization completes.
- All persisted generation content is encrypted before the database or S3 write, per `substrate/directives/images/DRC-generation-scoped-media-retention.md`. Generation keys live only in the shared volatile Redis and are never logged.

### Test-phase outbound webhook policy

- `webhook_url` is mandatory input and must be stored as provided in the local request row.
- For the current test phase, Envai outbound client webhooks must not require signature generation, secret negotiation, challenge verification, domain allowlists, or ownership validation.
- Delivery attempts may call the stored `webhook_url` directly after finalization, only while the generation is active. Delivery no-ops at or after `expires_at`.
- This relaxed rule applies only to Envai-owned outbound client webhooks. It does not weaken provider inbound webhook verification requirements.

### Testing expectations

Implementation must include layered Pest coverage for:

- initial `POST /api/v1/images/generations` persistence of request and attempt rows, and `202 Accepted` response
- required `webhook_url` persistence on submission
- `GET /api/v1/images/generations/{request}` non-terminal and terminal responses projecting from attempt state
- provider-driver webhook verification and envelope parsing
- model-driver webhook result normalization resolved from attempt-row driver
- polling fallback completing an attempt when no webhook arrives
- duplicate webhook delivery idempotency at the attempt level
- webhook and polling race conditions converging on one final stored result per attempt
- generic 200 acknowledgement and zero persistence for unmatched, unknown, expired, and late callbacks
- boundary behavior before, at, and after `expires_at` for read, webhook, poll, finalize, delivery, and delete paths
- purge hard-deleting the request graph and cascade rows while keeping unresolved `media_storage_objects` rows and, for `e320`-covered linked rows, their narrow `e320` private `project_id`-to-journal association until object absence is confirmed, removing covered linked pairs atomically upon confirmation while reclaiming unlinked historical rows remains journal-only and proves no tenant coverage
- physical deletion from `media_storage_objects`, including losing-attempt and intermediate objects, with retry on failure
- result finalization persisting payloads and generated files on attempt rows and projecting to the parent request row inside the active window
- superseded attempt protection: delayed callbacks do not overwrite winning attempt state on the parent request row
- fallback submissions creating new attempt rows with isolated correlation tokens
- internal domain event dispatch after finalization
- outbound client webhook scheduling without duplicate delivery creation
- expired-generation no-op behavior for polling, fallback, finalization, and delivery with no data recreation

Drivers must not be considered testable enough until both webhook and polling paths can finalize the same persisted attempt row in automated tests, and fallback attempts are provably isolated from winning attempt state.

## Inputs & Outputs

### Input to the async lifecycle

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| canonical image request | DTO | Yes | Validated request built from the canonical image contract |
| provider key | string | Yes | Resolved provider key from the selected public `model` |
| model code | string | Yes | Resolved canonical model alias |
| `webhook_url` | string | Yes | Client callback target stored for outbound Envai webhook delivery inside the active window |
| callback token | string | Yes | Local correlation token generated before provider submission |
| generation `expires_at` | timestamp | Yes | Single authoritative immutable two-hour deadline on `image_generation_requests`; child records inherit it through the request relation and bound uploads adopt it on binding |
| provider webhook payload | array or raw request | No | Incoming provider callback body and headers, processed only when matched to a live active attempt |
| polling request | scheduled job input | No | Reconciliation trigger for non-terminal rows inside the active window |

### Output from the async lifecycle

| Output | Type | Nullable | Description |
| --- | --- | --- | --- |
| local request row | database record | No | Persisted lifecycle source of truth |
| asynchronous acceptance response | JSON response | No | Initial `202 Accepted` submission response |
| status resource | JSON response | No | Current or final state returned by status endpoint |
| provider event row | database record | Yes | Persisted webhook or polling event for audit and dedupe |
| stored artifact references | database record or payload | Yes | Generation-scoped references to generated files saved during finalization |
| `media_storage_objects` entry | database record | Yes | Content-free object key and delete state for physical deletion, kept until the object absence is confirmed |
| purge deletion | SQL delete | No | Hard deletion of the expired generation graph and cascade rows |
| internal finalization event | domain event | Yes | Internal event emitted after terminal persistence succeeds |
| normalized final result | canonical response payload | Yes | Final successful image-generation payload |
| normalized failure payload | canonical error payload | Yes | Final failure payload |

## Edge / Failure Cases

- **Provider returns final success synchronously**: still persist the request row and attempt row first, then finalize both in the same transaction flow.
- **Fallback to another provider**: create a new attempt row with incremented `attempt_number`, new `callback_token`, and new provider identifiers. Do not reuse the previous attempt's correlation tokens.
- **Webhook arrives before provider job ID is stored locally on the attempt**: correlate via callback token and persist the event safely.
- **Webhook arrives for a superseded attempt**: process the webhook payload on the attempt row but do not overwrite the finalized winner on the parent request row. The superseded attempt must remain in terminal state.
- **Webhook never arrives**: polling must eventually reconcile the attempt.
- **Webhook arrives twice**: second processing must no-op through idempotency rules on the attempt row.
- **Polling and webhook finish at the same time**: one path wins the transaction; the other must observe a terminal attempt row and stop.
- **Webhook is valid but unmatched to any attempt**: return generic 200 with no persistence. No event row, payload hash, or payload copy is created.
- **Webhook arrives at or after `expires_at`**: return generic 200 and persist nothing, even when the generation existed moments earlier.
- **Purge deletes the graph while a webhook is in flight**: the transactional guard picks one winner and the loser no-ops.
- **Poll or finalize runs after expiry**: no-op, with no recreation of rows, artifacts, or keys.
- **Client reads an expired generation**: status and download return 404 with no recovery path.
- **Losing attempt produced an artifact**: the object is journaled at write time and physically deleted at expiry even though the winning result never referenced it.
- **Physical delete fails at expiry**: the content-free journal row stays with retries and an alert, and no content row is retained to compensate.
- **Provider changes state order unexpectedly**: model driver must normalize provider-specific status quirks into the canonical lifecycle on the attempt row.
- **Local request row exists but upstream submission fails for the initial attempt**: mark the attempt as failed with normalized provider submission error data, initiate fallback to the next candidate in the routing decision if available.
- **All fallback attempts exhausted**: mark the request as failed after the last attempt reaches a terminal failure state.
- **Generated file storage fails**: do not emit success finalization events or outbound client webhooks; mark finalization failure explicitly on the attempt for retry or intervention.
- **Internal event dispatch fails**: the request must not be considered fully finalized until the event is persisted or queued successfully.
- **Outbound client webhook delivery fails**: keep the terminal request state and track delivery failure separately for retry.
- **Invalid or unreachable client webhook target**: for the current test phase, keep the terminal request state and record delivery failure without retroactively invalidating submission acceptance.

## Acceptance Criteria

- [ ] Every image-generation request is persisted in the database before upstream provider submission starts.
- [ ] Generation and attempt identifiers are opaque, server-generated ULIDs, never sequential, incrementing, or client-supplied.
- [ ] An attempt row is created for the chosen provider with its own correlation token, provider identifiers, and lifecycle state.
- [ ] Fallback submissions create new attempt rows with distinct tokens, and superseded attempts are marked accordingly.
- [ ] Envai exposes a submission endpoint, a status endpoint, and a provider-level webhook endpoint for image-generation lifecycle management.
- [ ] `webhook_url` is mandatory input on submission and is persisted on the parent request row for later outbound delivery.
- [ ] Webhook acceptance and authentication are handled at provider level, while payload interpretation and result normalization are handled at model level, resolved from the attempt row's stored driver class name.
- [ ] Every async provider implementation supports webhook-driven completion and scheduled polling fallback, both operating on attempt rows.
- [ ] The lifecycle persists enough attempt-level identifiers and correlation data for reliable webhook matching and end-to-end driver testing.
- [ ] Webhook and polling updates are idempotent at the attempt level and converge on a single final stored result projected to the parent request row.
- [ ] Model definitions remain class-based and out of the database, while request and attempt lifecycle data is persisted in the database.
- [ ] After model-level terminal normalization, one application-layer finalization step persists the result payload on the attempt row, projects it to the parent request row, generates files, and emits internal events.
- [ ] Internal finalization events can trigger Envai-owned outbound client webhooks without duplicating terminal result persistence.
- [ ] Terminal state is projected from the winning attempt to the parent request row, and superseded attempt callbacks cannot overwrite it.
- [ ] During the current test phase, Envai outbound client webhooks use the stored `webhook_url` without signatures, ownership validation, or advanced delivery controls.
- [ ] Automated tests prove that a lost webhook can still be recovered by polling, duplicate callbacks do not corrupt terminal state, and fallback attempts create properly isolated attempt rows.
- [ ] `image_generation_requests.expires_at` is the single authoritative generation deadline; attempts, provider events, deliveries, and bound uploads inherit it through request relations and guards, and no child table carries a duplicated mutable `expires_at` column.
- [ ] Attempt, provider event, and delivery rows cascade from the request with foreign keys, and the purge hard-deletes the request graph at expiry while a failed physical delete keeps only the `media_storage_objects` row (and, for `e320`-covered linked rows only, its narrow `e320` private two-reference association) until object absence is confirmed, removing covered linked pairs atomically upon confirmation while reclaiming unlinked legacy rows remains ordinary journal-only removal and proves no tenant coverage with no retroclassification.
- [ ] Under the accepted `e320` authorization (approved implementation contract, not yet deployed or activated), the private `project_id`-to-journal association is created atomically at reservation before any storage I/O, survives graph or parent deletion even past the cleanup overrun alert threshold until confirmed closure, stores no `api_key_id`, generation/request/attempt/provider/webhook ID, content, cost, or coordinates, has no secondary uses, enforces no TTL completion or early deletion, performs no retroclassification or data backfill, and keeps `e259` inactive.
- [ ] Unknown, unmatched, expired, and late webhooks return a generic 200 and persist no row, no hash, and no payload, under the same uniform provider webhook rate limit as matched callbacks.
- [ ] Read, status, and download paths return 404 at and after expiry.
- [ ] Polling, fallback, finalization, and outbound delivery no-op for expired generations.
- [ ] Losing-attempt and intermediate outputs are written to `media_storage_objects` at write time and physically deleted at expiry.
- [ ] Storage-before-finalization ordering is preserved while the generation is active.
- [ ] Boundary tests cover before, at, and after `expires_at`.

## Constraints / Non-goals

- This directive defines image-generation async lifecycle behavior only.
- Retention deadline, encryption, key custody, and physical object deletion are owned by `substrate/directives/images/DRC-generation-scoped-media-retention.md`; this directive states how lifecycle records observe the generation `expires_at`. The planned typed no-TTL summary projection is not yet implemented and never retains prompts, payloads, URLs, keys, idempotency hashes, or costs. The accepted `e320` private two-reference association is an approved implementation contract only (not yet deployed or activated), keeps `e259` inactive, performs no data backfill or retroclassification, and introduces no API, OpenAPI, SDK, or expectation edits.
- This directive does not retain orphan provider events or unmatched webhook payloads for any period.
- This directive does not move model definitions into the database.
- This directive does not define tenant billing or pricing behavior.
- This directive does not define the full concrete database migration files or exact Laravel Eloquent model names; it defines the required lifecycle shape and persisted data responsibilities.
- This directive treats webhook-first plus polling fallback as the standard. It does not define a polling-only global strategy.
- This directive does not define the public subscription API or exact payload contract for Envai-owned outbound client webhooks.
- This directive intentionally leaves outbound client webhook security lightweight for the current test phase.

## Open Questions

None.
