---
type: integration
priority: high
area: images
---

# Async image-generation lifecycle with webhooks and polling fallback

## Purpose & Context

Image generation is slow enough that Envai must treat it as an asynchronous workflow by default. A provider call may be accepted immediately, complete later, fail later, or arrive back through a delayed webhook. Without a persisted local request record, webhook correlation is unreliable and provider drivers cannot be tested end to end.

This directive defines the mandatory lifecycle for image-generation requests across HTTP submission, database persistence, provider submission, provider-level webhook ingestion, model-level result processing, application-layer result finalization, outbound internal event emission, and cron-based polling fallback. It complements `substrate/directives/providers/DRC-ai-provider-driver-architecture.md` and `substrate/directives/images/DRC-canonical-image-generation-contract.md`.

This directive explicitly allows **database persistence for requests, jobs, and provider events**. That does not conflict with the existing rule that **model definitions stay class-based and must not live in the database**.

## Actors and Roles

- **API client**: submits an image-generation request including a required `webhook_url` and later reads job status or final result through Envai endpoints.
- **Submission Action and Form Request**: validate canonical input, create the persisted request record, resolve drivers, and submit the upstream job.
- **Persistence layer**: stores every request, provider identifiers, lifecycle state, normalized result, failure details, and provider callback events.
- **Provider driver**: handles provider-level submission, callback URL registration, webhook authentication, webhook envelope parsing, polling, and provider-wide status extraction.
- **Model driver**: handles model-level payload mapping, terminal result normalization, non-terminal progress interpretation, and model-specific failure normalization.
- **Webhook Action**: receives provider callbacks through a provider-level endpoint, delegates provider-level verification to the provider driver, and delegates model-level payload interpretation to the resolved model driver.
- **Result finalizer**: application-layer Action or dedicated service that persists the normalized terminal response, stores generated files, updates durable file references, and dispatches internal completion or failure events.
- **Outbound webhook sender**: listener or queued job pipeline that reacts to internal finalization events and sends Envai-owned client webhooks.
- **Reconciliation scheduler**: runs polling as a safety net for jobs that are still non-terminal or may have missed a webhook.

## Implementation Requirements

### Persistence-first rule

- Every image-generation request must be persisted in the database **before** any upstream provider submission is attempted.
- The persisted request row is the local source of truth for asynchronous reconciliation.
- Model definitions remain class-based in PHP. Only request lifecycle data, provider event data, and normalized results are persisted.

### Mandatory persisted records

Implementation must persist at least these records.

#### `image_generation_requests`

This is the primary lifecycle table. It must contain at least:

- `id` or `ulid`: Envai job identifier exposed publicly
- `status`: canonical lifecycle state
- `provider`: resolved provider key
- `model`: resolved public model code
- `provider_driver`: resolved provider-driver class name
- `model_driver`: resolved model-driver class name
- `provider_request_id`: nullable upstream submission identifier when available
- `provider_job_id`: nullable upstream job identifier when available
- `webhook_url`: required client callback target stored as provided for outbound Envai webhook delivery during the current test phase
- `callback_token`: internal correlation token used in webhook URLs or provider metadata
- `request_payload`: canonical validated request snapshot
- `effective_payload`: normalized effective request snapshot after defaults and precedence rules
- `result_payload`: nullable normalized canonical response payload
- `result_files`: nullable stored file-reference payload or relation for generated artifacts
- `error_payload`: nullable normalized failure payload
- `submitted_at`: nullable timestamp for upstream submission
- `completed_at`: nullable timestamp for terminal completion
- `last_webhook_at`: nullable timestamp for latest accepted webhook
- `last_polled_at`: nullable timestamp for latest polling attempt
- `next_poll_at`: nullable timestamp for next scheduled reconciliation poll

#### `image_generation_provider_events`

This event table is mandatory for idempotency, debugging, and lost-callback recovery. It must contain at least:

- `id` or `ulid`
- `request_id`: nullable local foreign key when matched
- `provider`
- `provider_event_id`: nullable upstream event identifier when available
- `provider_job_id`: nullable upstream job identifier
- `event_kind`: webhook, polling, submit-ack, orphan-webhook, or similar explicit label
- `payload_hash`: stable deduplication hash when provider event IDs do not exist
- `payload`: sanitized provider payload snapshot
- `processed_at`
- `status`: accepted, ignored-duplicate, unmatched, failed-processing, or similar explicit state

#### `image_generation_delivery_events` or equivalent delivery tracking

Outbound notification tracking is required when Envai sends client webhooks. It must contain at least:

- `id` or `ulid`
- `request_id`
- `event_name`
- `target_url`
- `payload`
- `attempt_count`
- `last_attempt_at`
- `delivered_at`
- `status`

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
- `POST /api/v1/webhooks/providers/{provider}`
  - provider-level callback ingestion endpoint
  - must not require a public `model` parameter in the route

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

Webhook correlation must not depend only on `provider_job_id` because fast callbacks or provider quirks can create races.

- Each local request row must generate a unique `callback_token` before upstream submission.
- Provider drivers must include that token in the callback URL or in provider-supported metadata whenever possible.
- Matching priority must be:
  1. `callback_token`
  2. `provider_job_id`
  3. `provider_request_id`
- If a valid webhook is received but no local request row can be matched, persist it as an `orphan-webhook` event for reconciliation and investigation.

### Submission flow

The mandatory submission flow is:

1. Route binds directly to the image-generation Action.
2. Form Request validates the canonical request shape.
3. Action resolves provider-driver class and model-driver class from the public `model` value.
4. Action creates the `image_generation_requests` row with status `accepted` and persists the client `webhook_url`.
5. Action builds the canonical request DTO.
6. Model driver computes effective normalized request data.
7. Provider driver submits the upstream job and registers a provider callback URL containing the local correlation token when supported.
8. Action updates the request row with `provider_request_id`, `provider_job_id`, `submitted_at`, and new non-terminal state.
9. Action returns `202 Accepted` with the local request identifier and status endpoint.

### Initial HTTP response contract

The initial submission response must be asynchronous and must contain at least:

- `id`: local Envai request identifier
- `status`: canonical non-terminal state
- `provider`
- `model`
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
- The provider driver must reject invalid or unauthenticated callbacks before any model-driver processing occurs.

### Model-level webhook result processing

Webhook result interpretation is model-level.

- After the local request row is resolved, the stored `model` value must be used to instantiate the correct model driver.
- The model driver must interpret the provider payload into one of the canonical lifecycle states.
- The model driver must normalize successful terminal output into the canonical image response payload.
- The model driver must normalize terminal failures into a stable canonical failure payload.
- Non-terminal webhook updates must update status, timing, and provider metadata without overwriting a terminal state incorrectly.

### Application-layer result finalization

After model-level interpretation reaches a terminal state, one application-layer finalization step must run before Envai considers the request complete.

- The Webhook Action or the shared state-transition service must hand terminal normalized data to `ResultFinalizer`.
- `ResultFinalizer` must:
  1. persist the normalized terminal payload,
  2. persist generated files or output artifacts through a storage service,
  3. update the request row with durable artifact references,
  4. mark terminal timestamps,
  5. dispatch one internal domain event describing the finalized state.
- The persisted `webhook_url` from the local request row is the delivery target used by downstream outbound webhook jobs or listeners.
- No outbound client webhook may be sent before finalization succeeds.
- Non-terminal updates must not dispatch terminal finalization events.
- Polling and webhook completion must reuse the same `ResultFinalizer` path.

### Polling fallback

Webhook delivery is the primary asynchronous mechanism, but it is not sufficient on its own.

- Every async image provider integration must also implement polling in the provider driver.
- A scheduled command or cron-backed scheduler must poll non-terminal requests as a safety net.
- Polling must run at least every minute unless a later directive sets a different cadence.
- Polling selection must include only rows that are:
  - non-terminal
  - already submitted upstream
  - due according to `next_poll_at`
- Polling responses must reuse the same model-level normalization path used by webhook processing.
- Polling responses that reach a terminal state must reuse the same finalization path used by webhook processing.
- If a webhook already completed the request, later polling must no-op safely.
- Polling must stop automatically when a terminal state is reached.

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
  - persist terminal normalized result payloads
  - store generated files and durable references
  - update local request rows atomically
  - emit internal lifecycle events
  - trigger downstream outbound client webhook delivery indirectly through listeners or jobs

### Idempotency and concurrency

- Webhook handling must be idempotent.
- Polling handling must be idempotent.
- Webhook and polling must call one shared state-transition service instead of duplicating update logic.
- Duplicate provider events must be ignored safely using `provider_event_id`, `payload_hash`, or both.
- Terminal state updates must use locking or transactional guards so a duplicate or late event cannot corrupt the final result.
- A terminal request must not transition back to a non-terminal state.
- Finalization and outbound notification scheduling must also be idempotent.

### Security

- Verify provider signatures whenever the provider supports them.
- When signatures are unavailable, require a provider-specific shared secret or callback token verification scheme.
- Apply replay protection using timestamps, event IDs, or short-lived callback verification rules.
- Store sanitized webhook payloads only. Never persist secrets, raw auth headers, or unnecessary binary blobs.
- Stored output files must use controlled storage backends and must never depend on transient in-memory blobs after finalization completes.

### Test-phase outbound webhook policy

- `webhook_url` is mandatory input and must be stored as provided in the local request row.
- For the current test phase, Envai outbound client webhooks must not require signature generation, secret negotiation, challenge verification, domain allowlists, or ownership validation.
- Delivery attempts may call the stored `webhook_url` directly after finalization.
- This relaxed rule applies only to Envai-owned outbound client webhooks. It does not weaken provider inbound webhook verification requirements.

### Testing expectations

Implementation must include layered Pest coverage for:

- initial `POST /api/v1/images/generations` persistence and `202 Accepted` response
- required `webhook_url` persistence on submission
- `GET /api/v1/images/generations/{request}` non-terminal and terminal responses
- provider-driver webhook verification and envelope parsing
- model-driver webhook result normalization
- polling fallback completing a request when no webhook arrives
- duplicate webhook delivery idempotency
- webhook and polling race conditions converging on one final stored result
- orphan webhook persistence for unmatched but otherwise valid callbacks
- result finalization persisting payloads and generated files
- internal domain event dispatch after finalization
- outbound client webhook scheduling without duplicate delivery creation

Drivers must not be considered testable enough until both webhook and polling paths can finalize the same persisted request row in automated tests.

## Inputs & Outputs

### Input to the async lifecycle

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| canonical image request | DTO | Yes | Validated request built from the canonical image contract |
| provider key | string | Yes | Resolved provider key from the selected public `model` |
| model code | string | Yes | Resolved public model code |
| `webhook_url` | string | Yes | Client callback target stored for outbound Envai webhook delivery |
| callback token | string | Yes | Local correlation token generated before provider submission |
| provider webhook payload | array or raw request | No | Incoming provider callback body and headers |
| polling request | scheduled job input | No | Reconciliation trigger for non-terminal rows |

### Output from the async lifecycle

| Output | Type | Nullable | Description |
| --- | --- | --- | --- |
| local request row | database record | No | Persisted lifecycle source of truth |
| asynchronous acceptance response | JSON response | No | Initial `202 Accepted` submission response |
| status resource | JSON response | No | Current or final state returned by status endpoint |
| provider event row | database record | Yes | Persisted webhook or polling event for audit and dedupe |
| stored artifact references | database record or payload | Yes | Durable references to generated files saved during finalization |
| internal finalization event | domain event | Yes | Internal event emitted after terminal persistence succeeds |
| normalized final result | canonical response payload | Yes | Final successful image-generation payload |
| normalized failure payload | canonical error payload | Yes | Final failure payload |

## Edge / Failure Cases

- **Provider returns final success synchronously**: still persist the request row first, then finalize it in the same transaction flow.
- **Webhook arrives before provider job ID is stored locally**: correlate via callback token and persist the event safely.
- **Webhook never arrives**: polling must eventually reconcile the request.
- **Webhook arrives twice**: second processing must no-op through idempotency rules.
- **Polling and webhook finish at the same time**: one path wins the transaction; the other must observe a terminal row and stop.
- **Webhook is valid but unmatched**: persist orphan event and keep it available for investigation or delayed reconciliation.
- **Provider changes state order unexpectedly**: model driver must normalize provider-specific status quirks into the canonical lifecycle.
- **Local request row exists but upstream submission fails**: mark the request as failed with normalized provider submission error data.
- **Generated file storage fails**: do not emit success finalization events or outbound client webhooks; mark finalization failure explicitly for retry or intervention.
- **Internal event dispatch fails**: the request must not be considered fully finalized until the event is persisted or queued successfully.
- **Outbound client webhook delivery fails**: keep the terminal request state and track delivery failure separately for retry.
- **Invalid or unreachable client webhook target**: for the current test phase, keep the terminal request state and record delivery failure without retroactively invalidating submission acceptance.

## Acceptance Criteria

- [ ] Every image-generation request is persisted in the database before upstream provider submission starts.
- [ ] Envai exposes a submission endpoint, a status endpoint, and a provider-level webhook endpoint for image-generation lifecycle management.
- [ ] `webhook_url` is mandatory input on submission and is persisted on the local request row for later outbound delivery.
- [ ] Webhook acceptance and authentication are handled at provider level, while payload interpretation and result normalization are handled at model level.
- [ ] Every async provider implementation supports webhook-driven completion and scheduled polling fallback.
- [ ] The lifecycle persists enough local identifiers and correlation data for reliable webhook matching and end-to-end driver testing.
- [ ] Webhook and polling updates are idempotent and converge on a single final stored result.
- [ ] Model definitions remain class-based and out of the database, while request lifecycle data is persisted in the database.
- [ ] After model-level terminal normalization, one application-layer finalization step persists the result payload and generated files before internal events are emitted.
- [ ] Internal finalization events can trigger Envai-owned outbound client webhooks without duplicating terminal result persistence.
- [ ] During the current test phase, Envai outbound client webhooks use the stored `webhook_url` without signatures, ownership validation, or advanced delivery controls.
- [ ] Automated tests prove that a lost webhook can still be recovered by polling and that duplicate callbacks do not corrupt terminal state.

## Constraints / Non-goals

- This directive defines image-generation async lifecycle behavior only.
- This directive does not move model definitions into the database.
- This directive does not define tenant billing or pricing behavior.
- This directive does not define the full concrete database migration files or exact Laravel Eloquent model names; it defines the required lifecycle shape and persisted data responsibilities.
- This directive treats webhook-first plus polling fallback as the standard. It does not define a polling-only global strategy.
- This directive does not define the public subscription API or exact payload contract for Envai-owned outbound client webhooks.
- This directive intentionally leaves outbound client webhook security lightweight for the current test phase.

## Open Questions

- Should orphan provider events trigger an alert immediately or only after a short reconciliation window?
- Should the final status endpoint include a public event history summary or only the current canonical state plus final payload?
- Should outbound client webhook delivery tracking live in a dedicated table or be folded into a generic deliveries subsystem?
