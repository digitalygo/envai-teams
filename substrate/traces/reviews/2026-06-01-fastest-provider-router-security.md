---
status: completed
created_at: 2026-06-01
updated_at: 2026-06-01
reviewer: security-review-specialist
target: fastest-provider image router refactor and attempt-based fallback lifecycle
scope: modified image generation action, provider webhook action, polling job and scheduler, routing services, fallback and finalization services, provider registry/model identity changes, attempt/provider-event migrations, related tests, and relevant config interactions
supporting_docs:
  - git status --short, git diff --stat, git diff --, and scoped diffs run locally in session
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md
  - substrate/traces/reviews/2026-06-01-fal-provider-security.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
git_commit: f9771d8
branch: feature/base
topic: security review for fastest-provider router refactor
---

## Summary

Three medium-risk fallback issues and one low-risk webhook-correlation issue found. Main risk: stale or duplicate workers can submit extra fallback jobs and project a losing attempt over the active parent request. Secondary risk: fallback is triggered for every terminal failure, including safety and user/policy failures. Low risk: webhook attempt matching is not scoped to provider identity.

## Scope and methodology

Reviewed current session status, unstaged diff, new untracked runtime files, existing review threads, modified directives, routes, image generation action, provider webhook action, polling command and job, attempt model and migrations, lifecycle services, provider registry, routing services, provider/model identity changes, and related tests. Source and diff review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Findings by severity

### Medium

#### 🟡 risk: stale fallback workers can overwrite active request projection

- **Location** — `app/Jobs/AI/PollImageGenerationRequest.php:42-65`; `app/Jobs/AI/PollImageGenerationRequest.php:67-80`; `app/Actions/v1/ProviderWebhook/Handle.php:99-120`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:92-124`; `app/Services/AI/Lifecycle/ResultFinalizer.php:103-157`; `substrate/directives/images/DRC-async-image-generation-lifecycle.md:234-236`; `substrate/directives/images/DRC-async-image-generation-lifecycle.md:300-309`
- **Evidence** — Polling loads `current_attempt_id`, checks `superseded_at`, then performs provider I/O before applying the lifecycle update. Webhook handling also checks `superseded_at` before finalization only. Fallback marks the failed attempt superseded, creates a new attempt, and updates `current_attempt_id`. `finalizeRequestFromAttempt()` then projects any attempt onto the parent request unless the parent is already `succeeded`; it does not require `current_attempt_id` to equal the attempt ID, does not reject `superseded_at`, does not guard all terminal states, and always dispatches `ImageGenerationFinalized` after the transaction. The lifecycle directive requires delayed or superseded callbacks not to overwrite the parent row and finalization to be idempotent.
- **Impact** — Concurrent polling/webhook workers can let one worker create a fallback attempt while another stale worker finalizes the old failed attempt onto the parent request. That can mark the request failed, clear polling, emit the wrong outbound webhook event, and hide a still-running fallback provider job. A late success from a losing attempt can also win over the active attempt because request projection lacks a winner compare-and-set.
- **False-positive notes** — Sequential webhooks that arrive after `superseded_at` is visible are blocked by `Handle` before lifecycle processing. The risk is stale workers already past that check, polling jobs that use request IDs rather than attempt IDs, and direct projection paths after fallback returns `null`. Tests cover a parent already `succeeded`, but not `current_attempt_id` mismatch or superseded failed attempts.
- **Remediation** — Make request projection compare-and-set against the winning attempt: reject projection when `$attempt->superseded_at !== null`, `$record->current_attempt_id !== $attempt->getKey()`, or parent status is terminal. Inside the lock, update only `whereKey(...)->where('current_attempt_id', $attempt->getKey())->whereNotIn('status', terminal_statuses)`. Dispatch `ImageGenerationFinalized` only when one row changed. Recheck fresh attempt/request state after provider I/O and before fallback or projection. Prefer dispatching polling jobs with `attempt_id`, not only `request_id`.

#### 🟡 risk: fallback creation is not atomic and can submit duplicate provider jobs

- **Location** — `app/Services/AI/Lifecycle/FallbackOrchestrator.php:35-58`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:61-113`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:130-151`; `database/migrations/2026_06_01_000001_create_image_generation_attempts_table.php:44-52`
- **Evidence** — `shouldAttemptFallback()` checks attempt status, `superseded_at`, and total attempt count without a row lock. `executeFallback()` marks the failed attempt superseded with an unconditional update, then derives `attempt_number` with `count() + 1`, creates the new attempt, and submits it upstream. The attempts table has indexes for request, provider IDs, and status, but no unique `(request_id, attempt_number)` and no active-attempt constraint. Two duplicate terminal workers can pass the same checks and both submit fallback jobs before either observes the other's `superseded_at` or attempt count.
- **Impact** — One provider failure can fan out into multiple fallback submissions, duplicate spend, inconsistent `current_attempt_id`, and multiple callback tokens for the same logical attempt slot. Under replay, duplicate webhook delivery, or polling/webhook races, this can exceed the intended five-attempt cap and make routing/cost audit data unreliable.
- **False-positive notes** — The public generation route remains `env.local_testing` gated, and normal sequential execution will usually create one fallback. The vulnerability is concurrency and idempotency at the queue/webhook boundary, not single-thread control flow.
- **Remediation** — Wrap fallback creation in a transaction. Lock the failed attempt and parent request. Update the failed attempt with `whereNull('superseded_at')` and abort when zero rows change. Add a unique index for `(request_id, attempt_number)` and enforce one active non-superseded attempt per request in code or schema. Store and consume a deterministic fallback chain so repeated workers cannot choose different providers.

#### 🟡 risk: fallback retries non-transient safety and policy failures across providers

- **Location** — `app/Services/AI/Lifecycle/FallbackOrchestrator.php:35-58`; `app/Actions/v1/Image/Generate.php:106-123`; `app/Actions/v1/ProviderWebhook/Handle.php:108-117`; `app/Jobs/AI/PollImageGenerationRequest.php:67-76`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:319-327`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:399-403`; `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php:367-371`
- **Evidence** — `shouldAttemptFallback()` only checks that an attempt status is `failed`, not why it failed. Generate, webhook, and polling paths all call `executeFallback()` for any terminal failed lifecycle update. Vertex maps safety-filter blocks to `GenerationStatus::Failed` with code `vertex_safety_block`. Replicate and Fal terminal failures are normalized as generic provider failures without a retryable/non-retryable category.
- **Impact** — A prompt or image blocked by one provider's safety policy can be retried automatically against another provider with different policy behavior. User-caused provider 4xx, content policy denials, malformed output, and validation-like failures can also burn multiple provider jobs instead of stopping at the first definitive failure.
- **False-positive notes** — If clients pass a single-provider `providers` list, fallback stays within that subset and may stop. The default path with shared canonical models leaves all compatible providers eligible.
- **Remediation** — Add normalized failure classes such as `retryable`, `non_retryable`, `safety_policy`, `validation`, `quota`, and `transport`. Fallback only on transient transport/provider infrastructure failures. Do not fallback on safety, policy, user validation, malformed request, or deterministic unsupported-parameter failures. Add tests for `vertex_safety_block`, provider 4xx, invalid payload, timeout, and 5xx to prove only transient classes retry.

### Low

#### 🟡 risk: webhook attempt correlation is not provider-scoped

- **Location** — `routes/api.php:28-30`; `app/Actions/v1/ProviderWebhook/Handle.php:41-69`; `app/Actions/v1/ProviderWebhook/Handle.php:72-91`; `app/Actions/v1/ProviderWebhook/Handle.php:132-157`; `database/migrations/2026_06_01_000001_create_image_generation_attempts_table.php:44-47`; `database/migrations/2026_05_30_143018_create_image_generation_provider_events_table.php:24-27`
- **Evidence** — The route provider key is verified by the provider driver, but attempt lookup by `callback_token`, `provider_job_id`, and `provider_request_id` does not include `where('provider', $provider)`. The mismatch helper compares only provider job/request IDs, not route provider versus attempt provider. The provider event row stores the route provider plus the matched attempt ID. Duplicate detection uses only `payload_hash` and `event_kind`, not provider or attempt scope. Migrations add indexes, not uniqueness, for provider IDs and payload hash.
- **Impact** — A valid webhook for one provider can correlate to another provider's attempt if a callback token leaks or provider IDs collide across providers. The wrong model driver can interpret the payload, provider-event audit rows can be mislabeled, and lifecycle/fallback logic can mutate the wrong attempt. Cross-provider collision probability is low but not zero, and the code has no invariant to prevent it.
- **False-positive notes** — Callback tokens are high entropy, Fal and Replicate webhook verification reduce anonymous forgery, and provider job IDs are usually unique enough in practice. This is a collision and defense-in-depth gap, not an easy blind internet exploit.
- **Remediation** — Scope every lookup and dedupe query by provider and attempt: `where('provider', $provider)` for token/job/request matches, reject route-provider mismatches after lookup, and dedupe by `(provider, attempt_id, provider_event_id)` or `(provider, attempt_id, payload_hash, event_kind)`. Add composite unique indexes where nullable ID behavior allows it. Keep mismatched events as orphan/unmatched, not accepted.

## Remediation timeline

1. Fix request projection and fallback atomicity before enabling concurrent queue workers or shared environments.
2. Add retryable failure classification before default multi-provider fallback is used with real spend or safety-sensitive prompts.
3. Scope webhook correlation and dedupe by provider/attempt before relying on provider IDs for replay or orphan-event reconciliation.

## Validation notes

Retest duplicate terminal webhook plus polling failure for one attempt and expect exactly one fallback attempt, one upstream fallback submission, one current attempt, no parent projection from superseded attempts, and one finalization event. Retest late success and late failure from a superseded attempt and expect no parent overwrite. Retest `vertex_safety_block` and provider 4xx failures and expect no fallback; retest timeout/5xx and expect one fallback. Retest cross-provider job ID collision and callback-token mismatch with valid signed webhooks and expect orphan/unmatched events, not accepted lifecycle mutation. Source review only; no Docker, scanner, Sail tests, active endpoint tests, queues, migrations, provider calls, or target network tests run.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Stale fallback workers can overwrite active request projection (medium): partially resolved — request projection now rejects `superseded_at`, requires `current_attempt_id` to match the attempt in the database transaction, and polling rechecks the attempt after provider I/O. Remaining low idempotency gap below.
- Fallback creation is not atomic and can submit duplicate provider jobs (medium): resolved for reviewed code path — fallback creation now locks parent request and failed attempt in a transaction, updates supersession with `whereNull('superseded_at')`, and aborts if another worker already superseded the attempt. Evidence: `app/Services/AI/Lifecycle/FallbackOrchestrator.php:155-211`.
- Fallback retries non-transient safety and policy failures across providers (medium): partially resolved — explicit non-retryable codes now block `vertex_safety_block`, provider 4xx, validation, unsupported parameter, and quota-style codes, but generic and unknown provider failures still fallback by default. Remaining medium below.
- Webhook attempt correlation is not provider-scoped (low): resolved in matching path — callback-token, provider-job-ID, and provider-request-ID lookups now include `where('provider', $provider)`, route-provider mismatch is rejected, and duplicate detection is scoped by provider plus attempt. Evidence: `app/Actions/v1/ProviderWebhook/Handle.php:41-77`, `app/Actions/v1/ProviderWebhook/Handle.php:91-96`.

### New findings

#### Medium

##### 🟡 risk: generic provider failures still trigger cross-provider fallback

- **Location** — `app/Services/AI/Lifecycle/FallbackOrchestrator.php:106-122`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:399-403`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:463-469`; `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php:367-371`; `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php:453-459`
- **Evidence** — `isFailureRetryable()` returns `true` when the failure code is missing or unknown. Replicate terminal failures normalize to generic code `replicate_error`; Fal terminal failures normalize to generic code `fal_error`. Neither code appears in the retryable or non-retryable lists, so both still fallback automatically.
- **Impact** — Safety, content-policy, user-input, deterministic provider rejection, or malformed-output failures that arrive under generic `replicate_error` or `fal_error` can still be retried against another provider. That preserves policy-bypass and cost-amplification risk for non-transient failures.
- **False-positive notes** — Known `vertex_safety_block`, provider 4xx, `unsupported_parameter`, and `provider_timeout` test cases now behave as intended. The remaining risk is generic provider failure normalization and fail-open retryability.
- **Remediation** — Make retryability fail closed: unknown or missing failure codes should not fallback. Map provider payloads and submission exceptions into explicit retryable classes before finalization, for example `transport_timeout`, `provider_5xx`, `provider_rate_limit_retryable`, `safety_policy`, `provider_4xx`, `validation`, and `malformed_response`. Add tests for `replicate_error`, `fal_error`, missing code, unknown code, and explicit 5xx code.

#### Low

##### 🟡 risk: failed or cancelled request finalization can dispatch duplicate terminal events

- **Location** — `app/Services/AI/Lifecycle/ResultFinalizer.php:103-171`; `app/Jobs/AI/PollImageGenerationRequest.php:63-84`; `app/Actions/v1/ProviderWebhook/Handle.php:117-128`
- **Evidence** — `finalizeRequestFromAttempt()` returns early only when the parent request is already `succeeded`, not when it is `failed` or `cancelled`. Inside the transaction, it again guards only `succeeded`. It assigns `$rowsUpdated = $locked->update($payload)`, but Eloquent model `update()` returns a boolean success value, not a compare-and-set row count. Any repeated failed/cancelled finalization for the current attempt can therefore dispatch `ImageGenerationFinalized` again.
- **Impact** — Duplicate or stale terminal workers can emit multiple failed/cancelled finalization events and outbound client webhook jobs for one request. Parent overwrite from superseded attempts is now guarded, so impact is duplicate notification/audit noise rather than active winning-result corruption.
- **False-positive notes** — Identical duplicate webhook payloads are ignored by payload hash before finalization, and successful requests are guarded. Risk remains for stale polling jobs already past initial checks or terminal callbacks with different payload hashes.
- **Remediation** — Treat all terminal parent statuses as already finalized. Use a query-builder conditional update with `where('current_attempt_id', $attemptId)->whereNotIn('status', ['succeeded', 'failed', 'cancelled'])` and capture the integer affected row count. Dispatch `ImageGenerationFinalized` only when exactly one row changed. Add tests for duplicate failed and duplicate cancelled finalization.

### New validation notes

Retest stale polling after another worker finalized a failed request and expect no second `ImageGenerationFinalized` dispatch. Retest duplicate failed and cancelled provider callbacks with changed payload hashes and expect one terminal event. Retest `replicate_error`, `fal_error`, missing failure code, and unknown failure code and expect no fallback; retest explicit transient 5xx/timeout codes and expect one fallback. Retest provider-scoped callback token and provider job ID collisions across Replicate/Fal and expect unmatched events. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Generic provider failures still trigger cross-provider fallback (medium): resolved — fallback retryability now fails closed when the failure code is missing, empty, or unknown; only allowlisted transient codes retry. Evidence: `app/Services/AI/Lifecycle/FallbackOrchestrator.php:106-122`; tests cover `replicate_error`, `fal_error`, unknown code, non-retryable 4xx/safety, and retryable timeout cases in `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php`.
- Failed or cancelled request finalization can dispatch duplicate terminal events (low): resolved for attempt projection path — `finalizeRequestFromAttempt()` now exits for any terminal request status, uses a query-builder conditional update with all terminal statuses excluded, stores integer affected rows, and dispatches only when the update changed a row. Evidence: `app/Services/AI/Lifecycle/ResultFinalizer.php:103-171`; tests cover duplicate failed finalization in `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php`.
- Stale fallback workers can overwrite active request projection (medium): partially resolved — terminal finalization is guarded, but non-terminal projection still has no current-attempt or superseded guard. Remaining medium below.
- Fallback creation is not atomic and can submit duplicate provider jobs (medium): remains resolved in reviewed path — transaction locks and `whereNull('superseded_at')` still guard fallback creation. Evidence: `app/Services/AI/Lifecycle/FallbackOrchestrator.php:157-207`.
- Webhook attempt correlation is not provider-scoped (low): remains resolved in reviewed path — lookups still scope by provider and duplicate detection still includes provider plus attempt. Evidence: `app/Actions/v1/ProviderWebhook/Handle.php:41-77`, `app/Actions/v1/ProviderWebhook/Handle.php:91-96`.

### New findings

#### Medium

##### 🟡 risk: stale submission acknowledgement can still project a superseded attempt over active fallback

- **Location** — `app/Actions/v1/Image/Generate.php:92-128`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:157-207`; `app/Services/AI/Lifecycle/StateTransitionService.php:45-61`
- **Evidence** — The initial action submits upstream after storing `current_attempt_id`. A fast terminal webhook can fail that attempt and `FallbackOrchestrator` can supersede it, create a new attempt, and update the parent request's `current_attempt_id`. When the original submit call returns later, `Generate` still calls `applyAttemptSubmission()` and `projectAttemptToRequest()` for the old attempt. `projectAttemptToRequest()` only checks that the parent request is non-terminal; it does not require `current_attempt_id` to match the projected attempt and does not reject `superseded_at` attempts.
- **Impact** — A stale provider submission acknowledgement can overwrite the parent request provider/status fields after fallback is already active. This can point clients and polling at the wrong provider/job, hide the active fallback attempt, and reintroduce the stale fallback projection race without using the terminal finalizer path.
- **False-positive notes** — Terminal request finalization is now compare-and-set guarded, polling rechecks supersession after provider I/O, and webhook terminal projection no longer overwrites mismatched current attempts. The remaining path is initial or fallback submission acknowledgement projection through `StateTransitionService::projectAttemptToRequest()`.
- **Remediation** — Make `projectAttemptToRequest()` attempt-scoped: return early when `$attempt->superseded_at !== null`, and update with `where('current_attempt_id', $attempt->getKey())->whereNotIn('status', terminal_statuses)`. Include provider IDs/status projection in the same conditional query. Add a fast-webhook-before-submission-ack test where fallback changes `current_attempt_id`, then the old submission acknowledgement attempts to project and must not change the parent row.

### New validation notes

Retest fast terminal webhook before initial submission acknowledgement: old attempt becomes superseded, fallback sets a new `current_attempt_id`, old submission acknowledgement returns, and parent request must keep the fallback attempt/provider/status. Retest the same race for fallback submission acknowledgements. Retest duplicate fallback creation, generic provider failures, duplicate failed/cancelled finalization events, and provider-scoped webhook collisions to confirm prior fixes stay stable. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Generic provider failures still trigger cross-provider fallback (medium): resolved — retryability remains fail-closed for missing, empty, and unknown codes; only allowlisted transient codes retry. Evidence: `app/Services/AI/Lifecycle/FallbackOrchestrator.php:106-122`.
- Failed or cancelled request finalization can dispatch duplicate terminal events (low): resolved — `finalizeRequestFromAttempt()` blocks all terminal parent states, requires matching `current_attempt_id`, and dispatches only when conditional update affects a row. Evidence: `app/Services/AI/Lifecycle/ResultFinalizer.php:103-171`.
- Stale submission acknowledgement can project a superseded attempt over active fallback (medium): resolved — `projectAttemptToRequest()` now returns early for `superseded_at` attempts and updates only when `current_attempt_id` matches the attempt and parent status is non-terminal. Evidence: `app/Services/AI/Lifecycle/StateTransitionService.php:45-72`; tests cover superseded projection and mismatched `current_attempt_id` in `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:805-891`.
- Fallback creation is not atomic and can submit duplicate provider jobs (medium): remains resolved — fallback creation still locks parent and failed attempt, then supersedes with `whereNull('superseded_at')`. Evidence: `app/Services/AI/Lifecycle/FallbackOrchestrator.php:157-207`.
- Webhook attempt correlation is not provider-scoped (low): remains resolved — callback-token, job-ID, request-ID, and duplicate checks remain provider/attempt-scoped. Evidence: `app/Actions/v1/ProviderWebhook/Handle.php:41-77`, `app/Actions/v1/ProviderWebhook/Handle.php:91-96`.

### New findings

None.

### New validation notes

Reviewed source and focused diffs only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run. Reviewed path is clear of unresolved findings from this thread based on source review.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Generic provider failures still trigger cross-provider fallback (medium): remains resolved for persisted failure codes — missing, empty, unknown, `replicate_error`, and `fal_error` still fail closed in `shouldAttemptFallback()`.
- Fallback retries non-transient safety and policy failures across providers (medium): partially reopened — fallback submission exceptions collapse every provider response status into retryable `fallback_submission_failed`.
- Failed or cancelled request finalization can dispatch duplicate terminal events (low): remains resolved — terminal parent states and conditional update still guard duplicate dispatch.
- Stale submission acknowledgement can project a superseded attempt over active fallback (medium): remains resolved — `projectAttemptToRequest()` remains current-attempt scoped and rejects superseded attempts.
- Fallback creation is not atomic and can submit duplicate provider jobs (medium): remains resolved for duplicate workers — transaction and `whereNull('superseded_at')` still gate fallback creation.
- Webhook attempt correlation is not provider-scoped (low): remains resolved — provider-scoped matching remains in place.

### New findings

#### Medium

##### 🟡 risk: fallback submission 4xx is reclassified as retryable

- **Location** — `app/Services/AI/Lifecycle/FallbackOrchestrator.php:33-46`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:225-236`; `app/Actions/v1/Image/Generate.php:263-279`
- **Evidence** — Initial provider exceptions are classified by status: 408 -> `provider_timeout`, 429 -> `provider_429`, 5xx -> `provider_5xx`, and other 4xx -> `provider_4xx`. `provider_4xx` is non-retryable. Fallback submission catches `ProviderTransportException|ProviderResponseException` without inspecting status and writes `fallback_submission_failed`. That code is in `RETRYABLE_FAILURE_CODES`, so a fallback provider 400/401/403/413 can trigger another provider fallback.
- **Impact** — After one transient failure, a provider-level policy, auth, validation, size, or safety-style 4xx from the next provider can be retried on another provider. This can bypass provider-specific denials and burn extra provider jobs instead of stopping at first deterministic failure.
- **False-positive notes** — The initial Vertex failure path is sanitized and correctly blocks `provider_4xx` fallback. Existing tests cover `shouldAttemptFallback()` for `provider_4xx`, but not the fallback submission exception catch path that rewrites 4xx to `fallback_submission_failed`.
- **Remediation** — Reuse one shared exception classifier for initial and fallback submission. Map fallback `ProviderResponseException` by `statusCode` before saving attempt failure: 4xx except 408/429 should be non-retryable `provider_4xx` or exact `provider_400`/`provider_403`; 408/429/5xx/transport can stay retryable. Remove `fallback_submission_failed` from retryable list or use it only for unknown transport-class failures. Add a test where fallback provider returns 403 and assert no third provider fallback is submitted.

##### 🟡 risk: fallback normalization exceptions leave parent on unsent attempt

- **Location** — `app/Services/AI/Lifecycle/FallbackOrchestrator.php:185-206`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:213-225`; `app/Services/AI/Routing/ImageRouter.php:134-147`; `app/Services/AI/Vertex/Images/NanoBanana2.php:36-39`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:70-75`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:80-87`
- **Evidence** — `executeFallback()` creates the new attempt and updates the parent `current_attempt_id` inside the transaction before provider payload normalization. After commit, it calls `$modelDriver->normalizeRequest($dto)` and `buildProviderPayload()` outside the `ProviderTransportException|ProviderResponseException` catch. Router compatibility only checks that a provider supports `input_images`, not input image type or `model_settings`. Vertex advertises `input_images` support but throws `ProviderResponseException` for URL image inputs and any `model_settings`.
- **Impact** — A request that starts on Replicate or Fal and then falls back to Vertex can move the parent request to a new Vertex attempt that was never submitted. In HTTP flow, the client can receive a 422/500 after a generation row was already created and superseded; in webhook or polling flow, the worker can fail and leave the request stuck on `accepted`/current attempt with no provider job, no finalization event, and no outbound webhook.
- **False-positive notes** — Initial Vertex requests with unsupported URL inputs or `model_settings` fail before record creation. The stale-state risk is only in fallback because state mutation happens before fallback model normalization and submission. Router tests cover field-level gating for dimensions and quality, not provider-specific input type or settings validation.
- **Remediation** — Normalize and build the fallback payload before mutating parent `current_attempt_id`, or include normalization/build inside the same caught failure path and mark the new attempt failed/finalize or continue safely. Extend router compatibility to reject provider-specific input image types and unsupported `model_settings` before selecting fallback candidates. Add regression tests for Replicate transient failure followed by Vertex fallback with URL `input_images` and non-empty `model_settings`; assert no stuck unsent current attempt and no client-visible exception after record creation.

### New validation notes

Retest initial Vertex 4xx/5xx/408/429/transport cases and expect 202 with sanitized terminal or fallback state. Retest fallback chain where attempt 1 fails `provider_5xx`, fallback provider returns 403, and no third provider submission occurs. Retest fallback provider 408/429/5xx and expect bounded retry within provider subset. Retest Replicate/Fal transient failure followed by Vertex fallback with URL `input_images` and non-empty `model_settings`; expect terminal safe failure or next compatible provider, not an unsent current attempt or leaked exception. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Provider error shielding (low): resolved in reviewed paths — initial Vertex/provider submission exceptions are converted to stable codes and messages with empty failure meta in `Generate`, and fallback submission exceptions now use the same safe classification and generic messages.
- Persisted failure finalization (low): resolved — failed attempts are finalized before parent projection, and `finalizeRequestFromAttempt()` conditionally projects only the current non-superseded attempt and dispatches one terminal event.
- Fallback 4xx retryability (medium): resolved — `fallback_submission_failed` is no longer retryable, `classifyProviderException()` maps fallback `ProviderResponseException` 4xx to `provider_4xx`, and `provider_4xx` remains non-retryable.
- Unsent current-attempt risk during fallback normalization (medium): resolved — fallback model resolution, normalization, and provider payload build run before the DB transaction mutates `current_attempt_id`; preflight exceptions return `null` before creating the fallback attempt.
- Public leakage through fallback error payloads (low): resolved — fallback transport and provider response catches persist generic `code` and `message` values only; no raw exception text or provider response body is copied into attempt/request `error_payload`.

### New findings

None.

### New validation notes

Reviewed latest source and focused fallback/Vertex tests for `Generate`, `FallbackOrchestrator`, attempt/request finalization, status resource, and outbound webhook payload. Confirmed tests now cover fallback 4xx classification, sanitized fallback error payloads, and pre-normalization guards for Vertex URL inputs and `model_settings`. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Provider error shielding (low): remains resolved in reviewed paths — current scoring changes do not change provider exception serialization or public error output.
- Persisted failure finalization (low): remains resolved in reviewed paths — current scoring changes do not change finalization idempotency.
- Fallback 4xx retryability (medium): remains resolved in reviewed paths — current scoring changes do not change fallback retry classification.
- Unsent current-attempt risk during fallback normalization (medium): remains resolved in reviewed paths — current scoring changes do not change fallback preflight ordering.
- Public leakage through fallback error payloads (low): remains resolved in reviewed paths — current scoring changes do not copy raw provider output into API resources or logs.

### New findings

#### Medium

##### 🟡 risk: historical scoring snapshots use unbounded in-memory reads

- **Location** — `app/Services/AI/Routing/RoutingSnapshotService.php:13`; `app/Services/AI/Routing/RoutingSnapshotService.php:41-50`; `app/Services/AI/Routing/RoutingSnapshotService.php:56-69`; `app/Services/AI/Routing/RoutingSnapshotService.php:73-80`; `app/Services/AI/Routing/RoutingSnapshotService.php:106-119`; `app/Services/AI/Routing/ProviderScorer.php:33-38`; `app/Services/AI/Routing/ImageRouter.php:91-92`
- **Evidence** — `getSnapshot()` recomputes on cache miss with a 120-second TTL. `computeAndCache()` loads all recent attempts and then all completed attempts for the canonical model with `->get()`, groups both collections in PHP, and derives `total_successes` and `total_failures` for the scorer. `ProviderScorer` consumes those all-time totals for the historical rate. Request routing calls this snapshot path before scoring candidates.
- **Impact** — High-volume attempt history for one canonical model can make routing cache misses and snapshot refreshes perform unbounded database reads and PHP grouping. An attacker or noisy client that can create many generation attempts can turn normal routing into CPU, memory, and database pressure. Natural growth can also degrade availability after enough attempts accumulate.
- **False-positive notes** — Canonical models are registry-bound, cache TTL reduces repeated work, and the image-generation route is currently guarded by `env.local_testing`. The risk remains because the reviewed scoring fix made all-time history part of the hot snapshot path and there is no row limit, aggregate query, summary table, or per-model cap.
- **Remediation** — Compute metrics in the database with aggregate queries, not collection-wide `get()`. Use grouped `COUNT(*)` by provider/status for all-time totals, grouped recent counts, and `AVG(latency_ms)` for successful recent attempts. Add indexes that match `(canonical_model, provider, completed_at, status)`. For long-term scale, maintain rolling provider-health counters or materialized snapshots and update them from attempt finalization. Add regression coverage that proves snapshot refresh uses bounded query shapes with large attempt counts.

#### Low

##### 🟡 risk: user-caused failures can poison global provider scoring

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:51-52`; `app/Services/AI/Routing/ImageRouter.php:36-38`; `app/Services/AI/Routing/RoutingSnapshotService.php:83-84`; `app/Services/AI/Routing/RoutingSnapshotService.php:104-108`; `app/Services/AI/Routing/RoutingSnapshotService.php:129-145`; `app/Services/AI/Routing/ImageRouter.php:185-196`; `app/Services/AI/Routing/ProviderScorer.php:40-53`; `tests/Unit/Services/AI/Routing/ProviderScorerTest.php:46-67`
- **Evidence** — The request accepts a caller-controlled `providers` subset, and the router honors it when it matches registered candidates. Snapshot metrics count every failed attempt as provider failure and total failure. `countConsecutiveTransientFailures()` counts any failed status, not only transient infrastructure failures. The circuit breaker opens on five such failures or recent success rate below 80%. The scorer lowers reliability from recent failures, and the focused unit test asserts five recent failures must score below cold start.
- **Impact** — If the endpoint is exposed to untrusted callers, a client can pin traffic to one provider and create deterministic provider failures, safety/policy denials, or other user-caused failures that depress global scores or open the circuit for that provider and canonical model. That can steer other users to worse, slower, or more expensive providers and reduce availability.
- **False-positive notes** — Current route exposure is limited by `env.local_testing`, and some failure classes are now fail-closed for fallback. The scoring path still has no tenant/user separation and no failure-class filter, so this is a real abuse risk before production exposure.
- **Remediation** — Persist a normalized failure class on attempts. Score and circuit-break only provider-health failures such as transport, timeout, and provider 5xx. Exclude user validation, safety policy, content filter, unsupported parameter, and deterministic provider 4xx failures from provider-health penalties. Add tenant/user or environment scoping for health metrics where needed, and rate-limit provider-pinned generation. Add tests proving safety/user-caused failures do not lower provider health or open the circuit.

### New validation notes

Retest snapshot refresh against large attempt history and confirm bounded aggregate SQL, stable memory, and no full-model attempt collection load. Retest scoring with user-caused `provider_4xx`, `safety_policy`, `unsupported_parameter`, and transient `provider_5xx` attempts; only transient provider-health failures should lower score or open the circuit. Reviewed source and focused diffs only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Historical scoring snapshots use unbounded in-memory reads (medium): resolved for reviewed snapshot path — `RoutingSnapshotService` now uses grouped aggregate queries for recent successes, recent health failures, all-time successes, and all-time health failures, then loads only distinct provider keys and a bounded last-20 attempt window for consecutive health-failure counting. Evidence: `app/Services/AI/Routing/RoutingSnapshotService.php:62-112`, `app/Services/AI/Routing/RoutingSnapshotService.php:163-168`.
- User-caused failures can poison global provider scoring (low): resolved for reviewed scoring path — scoring and circuit-breaker metrics now count only allowlisted provider-health codes; `provider_4xx`, safety, unsupported-parameter, and other non-health failures do not increment failure counts, total failures, sample count, or consecutive transient failures. Evidence: `app/Services/AI/Routing/ProviderHealthFailureCodes.php:9-31`, `app/Services/AI/Routing/RoutingSnapshotService.php:71-79`, `app/Services/AI/Routing/RoutingSnapshotService.php:89-96`, `app/Services/AI/Routing/RoutingSnapshotService.php:180-185`, `app/Services/AI/Routing/ImageRouter.php:185-196`.

### New findings

None.

### New validation notes

Reviewed current source and focused routing tests covering health-failure filtering, non-health failure exclusion, transient provider-health penalties, circuit breaker behavior, and aggregate historical provider inclusion. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, target network tests, or Markdown lint run. Reviewed scoring path is clear of unresolved findings from this thread based on source review.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Historical scoring snapshots use unbounded in-memory reads (medium): remains resolved for reviewed snapshot path — current 4xx threshold code still uses grouped aggregate queries and bounded last-20 attempt loading, not full collection reads. Evidence: `app/Services/AI/Routing/RoutingSnapshotService.php:64-131`, `app/Services/AI/Routing/RoutingSnapshotService.php:215-222`.
- User-caused failures can poison global provider scoring (low): partially reopened — isolated low-ratio 4xx failures are excluded, but once generic provider 4xx ratio exceeds 20% for a `(canonical_model, provider)` pair, those failures enter global score and circuit-breaker metrics.

### New findings

#### Low

##### 🟡 risk: 4xx threshold can still let provider-pinned clients poison global scores

- **Location** — `routes/api.php:22-25`; `app/Http/Requests/v1/Image/GenerateRequest.php:15-18`; `app/Http/Requests/v1/Image/GenerateRequest.php:51-52`; `app/Actions/v1/Image/Generate.php:267-279`; `app/Services/AI/Routing/ProviderHealthFailureCodes.php:24-34`; `app/Services/AI/Routing/RoutingSnapshotService.php:83-91`; `app/Services/AI/Routing/RoutingSnapshotService.php:161-167`; `app/Services/AI/Routing/RoutingSnapshotService.php:188-194`; `app/Services/AI/Routing/ImageRouter.php:189-196`; `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:1981-2020`
- **Evidence** — The image routes are currently `env.local_testing` gated, but `GenerateRequest::authorize()` returns `true` and accepts caller-supplied `providers`. Initial provider response exceptions map any non-408/429 provider 4xx into generic `provider_4xx`. The snapshot service counts `provider_4xx` and specific 4xx codes as failures when their ratio is greater than `PROVIDER_4XX_RATIO_THRESHOLD` (`0.20`) for the canonical model/provider. Those counted failures increase `failure_count`, `total_failures`, and `sample_count`; the router opens a provider circuit when `sample_count >= 10` and success rate is below 80%. The focused test asserts ten provider 4xx rows open the circuit for `fal`.
- **Impact** — If this endpoint is exposed to untrusted or multi-tenant callers, one caller can pin a provider and generate deterministic upstream 4xx responses, such as provider validation, policy, size, auth, or content denials that collapse into `provider_4xx`. Once the ratio crosses 20%, global provider scoring and circuit state for that canonical model/provider can be degraded for other callers, steering traffic to worse, slower, unavailable, or more expensive providers.
- **False-positive notes** — Current runtime exposure is limited by `env.local_testing`, and local Form Request/model validation catches many user errors before provider dispatch. The 20% threshold limits occasional 4xx noise. The remaining risk is production exposure or any authenticated/shared environment where callers can cause upstream generic 4xx and metrics are global rather than tenant-scoped.
- **Remediation** — Split 4xx codes by cause before scoring. Count provider/account/config health failures such as provider auth misconfiguration or provider-side capability regressions; exclude user/content/policy/size/validation failures. Add tenant/user or environment scoping for scoring metrics, rate-limit provider-pinned requests, add a minimum denominator before 4xx ratio scoring, and avoid opening circuits from generic `provider_4xx` alone. Add tests proving one caller's provider-pinned 4xx flood cannot lower another caller's routing score or open the global circuit.

### New validation notes

Retest with provider-pinned `provider_4xx` attempts from one caller and expect no global score or circuit impact for other callers unless the code is classified as provider-owned health. Retest explicit provider account/config 4xx and expect threshold scoring still works. Reviewed source and focused routing tests only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, target network tests, or Markdown lint run.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Generic provider failures still trigger cross-provider fallback (medium): partially reopened — `ErrorNormalizer::fromFailedSubmission()` now defaults missing submission failure codes to retryable `submission_failure`.
- Fallback submission 4xx is reclassified as retryable (medium): remains resolved for exception paths — `ErrorNormalizer::fromException()` still maps provider 4xx to non-retryable `provider_4xx`.
- Public leakage through fallback error payloads (low): remains resolved for reviewed exception paths — enriched exception metadata is allowlisted and contains no raw provider text in current drivers.
- Latest scoring findings: not re-reviewed in this pass.

### New findings

#### Medium

##### 🟡 risk: fallback submission with missing failure code is retryable again

- **Location** — `app/Services/AI/Helpers/ErrorNormalizer.php:58-64`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:33-46`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:271-280`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:110-126`
- **Evidence** — `fromFailedSubmission()` defaults missing `failure_code` to `submission_failure`. `submission_failure` is in `RETRYABLE_FAILURE_CODES`. Fallback failed-submission handling now uses `fromFailedSubmission()`, so missing-code fallback failures are retried. Replicate submit can map upstream status `failed` to `GenerationStatus::Failed` while returning metadata with only `replicate_status` and `replicate_version`, not `failure_code`.
- **Impact** — After one transient failure, an immediate failed submit result from the fallback provider can trigger another provider attempt despite no retryable classification. Unknown provider failures can include content policy, user input, deterministic model rejection, or malformed output cases. This reopens cost amplification and cross-provider policy-bypass risk for that submit-result path.
- **False-positive notes** — Vertex failed submissions currently set explicit `vertex_unusable_response`, and Fal submit normally returns `Submitted`, not `Failed`. The risky path needs a provider submit result with terminal `Failed` and no specific `failure_code`; current Replicate code supports that shape. Real image routes remain `env.local_testing` gated. Source review only.
- **Remediation** — Make missing submission failure codes fail closed in fallback. Use a non-retryable default such as `provider_unknown_failure`, keep the old fallback-specific `fallback_submission_failure` default, or remove `submission_failure` from retryable codes unless a provider sets an explicit retryable code. Require provider drivers to set normalized retryable or non-retryable `failure_code` before fallback. Add tests for fallback Replicate `failed` submit with no `failure_code` expecting no further provider attempt, plus explicit `provider_5xx` expecting one retry.

### New validation notes

Retest fallback sequence: attempt 1 fails with `provider_5xx`; fallback provider submit returns 2xx with status `failed` and no `failure_code`; expect parent terminal failure or no third provider submission. Retest explicit fallback failed submissions with `provider_5xx`, `provider_429`, and `provider_timeout`; expect bounded retry only for those explicit transient codes. Reviewed source and focused diffs only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run. Network was used only to sync Markdown lint config.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Fallback submission with missing failure code is retryable again (medium): resolved — `submission_failure` is no longer in `RETRYABLE_FAILURE_CODES`, and `isFailureRetryable()` fails closed for missing, empty, and unknown codes. `ErrorNormalizer::fromFailedSubmission()` still defaults missing `failure_code` to `submission_failure`, but that default no longer triggers fallback. Evidence: `app/Services/AI/Helpers/ErrorNormalizer.php:58-64`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:33-45`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:104-120`; `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:621-649`; `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:798-836`.
- Fallback submission 4xx is reclassified as retryable (medium): remains resolved — provider response exceptions still normalize 4xx to non-retryable `provider_4xx`; fallback persists that code and recurses only through `shouldAttemptFallback()`. Evidence: `app/Services/AI/Helpers/ErrorNormalizer.php:34-55`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:230-250`; `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:1127-1183`; `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:2112-2164`.
- Public raw text and token leakage through enriched provider error metadata (low): remains resolved for reviewed paths — exception messages are generic, raw provider body text and connection text are not persisted, and metadata is reduced to scalar allowlisted keys such as `http_status`, `error_type`, `error_code`, and `error_hash`. Replicate now hashes raw `error` or `detail` text before exception metadata. Evidence: `app/Services/AI/Helpers/ErrorNormalizer.php:17-22`; `app/Services/AI/Helpers/ErrorNormalizer.php:24-55`; `app/Services/AI/Helpers/ErrorNormalizer.php:93-119`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:82-105`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:236-259`; `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php:297-329`; `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php:332-361`.
- Unsafe persisted metadata exposure (low): no unresolved finding in reviewed scope — `error_payload` remains publicly exposed through status resources and outbound webhooks, but the new persisted meta is allowlisted and does not include raw provider text, request bodies, URLs, authorization headers, API keys, webhook tokens, or connection strings in scoped drivers. `failure_message` in failed-submission metadata is still trusted input from provider drivers; reviewed drivers either omit it or set fixed internal text, so no current leak path was found. Evidence: `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:32-33`; `app/Services/AI/Lifecycle/OutboundWebhookPayloadFactory.php:21-22`; `app/Services/AI/Helpers/ErrorNormalizer.php:58-64`; `app/Services/AI/Vertex/VertexProviderDriver.php:102-110`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:119-127`.
- Latest scoring findings: not re-reviewed in this pass.

### New findings

None.

### New validation notes

Retest missing-code fallback submission and expect no next provider attempt. Retest explicit `provider_5xx`, `provider_429`, `provider_timeout`, and `provider_transport_error` and expect bounded fallback. Retest provider 4xx, raw upstream error text, raw connection messages, and API-key-bearing Vertex URLs and expect only generic messages plus allowlisted metadata. Reviewed source, scoped diffs, focused test assertions, and existing review thread only. Markdown lint config sync and Markdown lint completed after this update. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.
