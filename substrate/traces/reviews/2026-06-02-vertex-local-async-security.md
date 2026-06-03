---
status: completed
created_at: 2026-06-02
updated_at: 2026-06-02
reviewer: security-review-specialist
target: Vertex local-async image generation submission
scope: focused review of uncommitted Vertex local-async changes in Generate, SubmitSynchronousImageGeneration, DtoRehydrationHelper, provider-driver seam, fallback orchestration, ResultFinalizer projection, outbound webhook trigger path, and scoped tests
supporting_docs:
  - git status --short and focused git diff run locally in session
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
  - substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
git_commit: f43ad8b
branch: feature/base
topic: security review for Vertex queue-backed local async submission
---

## Summary

Two medium queue-lifecycle risks and one low DTO rehydration leak found. Main risk: duplicate queued workers can submit duplicate Vertex jobs before any idempotent guard runs. Second risk: a terminal attempt can be stranded behind an `accepted` parent request after a crash or exception between attempt finalization and parent projection. Low risk: persisted `upload_id` inputs are rehydrated as provider payload bytes and can leak local upload identifiers upstream.

## Scope and methodology

Reviewed current uncommitted status, focused diffs, scoped source files, directly affected provider/fallback/finalizer/webhook paths, related tests, existing review threads, and directives. Source and diff review only. Laravel Boost application info was unavailable. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, target network tests, or Markdown lint run.

## Findings by severity

### Medium

#### 🟡 risk: duplicate queue workers can submit duplicate Vertex jobs

- **Location** — `app/Actions/v1/Image/Generate.php:95-98`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:22-28`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:42-60`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:76-77`; `app/Services/AI/Vertex/VertexProviderDriver.php:158-165`; `app/Services/AI/Lifecycle/ResultFinalizer.php:157-175`
- **Evidence** — The action dispatches `SubmitSynchronousImageGeneration` with only the request ID. The job implements `ShouldQueue` only, stores only `requestId`, performs terminal and superseded pre-checks, then calls `providerDriver->submit()` without a queue uniqueness key, overlap lock, DB lease, or atomic `accepted` to `submitting` claim. Vertex transport can run for 120 seconds. The request finalizer compare-and-set runs only after the provider call, so it can dedupe terminal projection and outbound event dispatch, but it cannot prevent duplicate upstream submissions.
- **Impact** — Queue retry, manual duplicate dispatch, worker timeout, or two workers processing the same logical job can spend provider quota twice and produce multiple upstream generations for one Envai request. Finalization is mostly idempotent after the call, but spend and provider-side side effects already happened.
- **False-positive notes** — Normal single-dispatch test flow submits once. `ResultFinalizer::finalizeRequestFromAttempt()` guards duplicate parent terminal events, and fallback creation has a supersession guard. The uncovered boundary is before the external Vertex call.
- **Remediation** — Add an idempotent submission claim before transport. Use `ShouldBeUnique`, `WithoutOverlapping`, or a DB/cache lock keyed by current attempt ID, plus a conditional row update such as `whereKey($attemptId)->where('status', accepted)->whereNull('superseded_at')`. Dispatch with `attempt_id`, recheck parent `current_attempt_id` under the lock, and release only after terminal projection or a safe retry state. Align job timeout with Vertex HTTP timeout and retry policy. Add tests for duplicate queued jobs and worker timeout retry.

#### 🟡 risk: partial job completion can strand request in `accepted`

- **Location** — `app/Actions/v1/Image/Generate.php:59-98`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:56-58`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:64-74`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:88-93`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:99-110`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:120-141`; `app/Services/AI/Lifecycle/ResultFinalizer.php:38-104`; `app/Services/AI/Lifecycle/ResultFinalizer.php:157-175`; `app/Console/Commands/DispatchImageGenerationPolling.php:20-29`; `app/Services/AI/Vertex/VertexProviderDriver.php:147-155`
- **Evidence** — The action saves the parent request and attempt as `accepted`, dispatches the job, and returns before provider submission. The job returns immediately when the current attempt is already terminal. Success and failure paths finalize the attempt first, then project it to the parent request in a separate step. `finalizeAttempt()` commits the terminal attempt in its own transaction; `finalizeRequestFromAttempt()` later updates the parent and dispatches `ImageGenerationFinalized`. If the worker dies or throws after attempt finalization but before parent projection, a retry observes the terminal attempt and exits. The polling dispatcher only selects submitted, queued, or processing attempts with `next_poll_at`; the accepted Vertex attempt has no recovery path, and Vertex `poll()` returns an empty envelope.
- **Impact** — A provider call can succeed or fail, but clients and outbound webhooks can stay stuck on the non-terminal parent request. Quota may be consumed, no completion webhook fires, billing/audit data can miss terminal projection, and operators must repair rows manually.
- **False-positive notes** — Normal happy-path and caught provider exception tests pass. The risk needs worker death, timeout, storage/conversion failure, DB exception, or any uncaught throwable between attempt terminal write and request projection. Those are standard queue failure modes, not exotic attacker primitives.
- **Remediation** — Make terminal attempt recovery explicit. If a job sees a terminal current attempt and the parent is non-terminal, project it or run fallback for retryable failures instead of returning. Prefer one idempotent finalization service that atomically persists attempt result, projects the parent, and enqueues the outbound event through an outbox. Add a `failed(Throwable $e)` handler or reconciliation command that marks stale accepted attempts failed or projects terminal attempts. Catch and normalize exceptions from DTO rehydration, normalization, payload build, lifecycle interpretation, and artifact finalization. Add tests for crash/retry after `finalizeAttempt()` but before `finalizeRequestFromAttempt()`.

### Low

#### 🟡 risk: DTO rehydration sends persisted `upload_id` values upstream

- **Location** — `app/Actions/v1/Image/Generate.php:193-217`; `app/Services/AI/Data/Requests/InputImageData.php:24-30`; `app/Services/AI/Helpers/DtoRehydrationHelper.php:33-50`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:66-74`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:63-77`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:217-235`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:137-143`; `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php:214-270`
- **Evidence** — The HTTP action resolves `upload_id` inputs by reading storage and creating `InputImageData` with base64 bytes plus `uploadId`. `InputImageData::toArray()` intentionally persists the redacted `upload_id` form instead of the base64 bytes. The new shared rehydration helper rebuilds input images from persisted arrays by copying `type` and `payload`; it does not resolve upload records, read storage, enforce expiry, or recreate the base64 payload. The queued job then normalizes and builds the provider payload from that DTO. Vertex only rejects URL inputs, so `upload_id` passes validation and `buildProviderPayload()` sends the upload ID string as `inlineData.data`. The Vertex upload-id feature test asserts only `accepted` and never runs the background job. Fallback orchestration uses the same helper, so fallback attempts can repeat the same leak for any provider that consumes persisted input images.
- **Impact** — Providers receive internal Envai upload identifiers instead of image bytes. That leaks local resource IDs to upstream providers, breaks image-guided generation, and can turn valid accepted requests or fallback attempts into provider failures.
- **False-positive notes** — Initial non-queued submission still uses the in-memory base64 DTO and does not leak upload IDs. Raw image bytes are intentionally not persisted, so the bug is in rehydration, not original validation. Route exposure is still local/testing gated.
- **Remediation** — Rehydrate `upload_id` through the same storage-backed path as the HTTP action. Resolve `ImageUploadRecord`, enforce expiry and aggregate byte limits, read the file, and build `InputImageData` as base64 while preserving `uploadId` for redacted persistence. Alternatively persist a durable private artifact reference and have model drivers resolve it before transport. Add tests that run `SubmitSynchronousImageGeneration` for Vertex upload IDs and assert upstream `inlineData.data` is base64 image data, not the upload ID. Add fallback tests for persisted upload inputs.

## Remediation timeline

1. Fix duplicate queue submission idempotency before running more than one queue worker or using Redis/database retry queues.
2. Fix terminal-attempt recovery and stale accepted reconciliation before relying on Vertex local-async responses for client webhooks or billing.
3. Fix upload-id rehydration before accepting queued Vertex image edits or fallback across providers with persisted image inputs.

## Validation notes

Retest by dispatching two `SubmitSynchronousImageGeneration` jobs for the same accepted Vertex attempt and expect one upstream HTTP call, one terminal request projection, and one outbound webhook job. Retest worker retry after attempt finalization but before parent projection and expect the retry to project the terminal current attempt or create one bounded fallback. Retest stale accepted Vertex records and expect reconciliation to terminal failure or recovery. Retest Vertex `upload_id` input by running the queued job and asserting no upload ID value appears in upstream payload. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, target network tests, or Markdown lint run.

## Update: 2026-06-02 by security-review-specialist

### Prior finding status

- Duplicate queue workers can submit duplicate Vertex jobs (medium): resolved — job now carries `attemptId`, checks current attempt, locks request and attempt rows, and sets `submitted_at` before upstream submit.
- Partial job completion can strand request in `accepted` (medium): partially resolved — terminal current attempts now recover in `SubmitSynchronousImageGeneration`, but non-terminal claimed attempts and fallback-created attempts can still strand accepted parents.
- DTO rehydration sends persisted `upload_id` values upstream (low): resolved — rehydration now resolves upload records to base64 bytes, and scoped tests assert upstream `inlineData.data` is not the upload ID.

### New findings

#### Medium

##### 🟡 risk: submitted claim can strand Vertex request in `accepted`

- **Location** — `app/Actions/v1/Image/Generate.php:95-98`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:72-119`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:122-135`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:195-228`; `app/Services/AI/Lifecycle/ResultFinalizer.php:26-104`; `app/Services/AI/Lifecycle/ResultFinalizer.php:109-178`; `app/Console/Commands/DispatchImageGenerationPolling.php:20-29`
- **Evidence** — The HTTP path dispatches the local async job and returns while the request and attempt are still `accepted`. The job claims work by setting `submitted_at` inside a DB transaction, but it does not change status or set a retry/recovery deadline. Any retry after `submitted_at` is set fails the claim and returns unless the attempt is already terminal. DTO rehydration, normalization, payload building, and the 120-second Vertex call all happen after the claim. Polling only dispatches submitted, queued, or processing attempts with `next_poll_at`; accepted claimed attempts are not recovered. Fallback also creates a new accepted attempt and submits inline; a crash after creation or between attempt finalization and parent projection has no `SubmitSynchronousImageGeneration` recovery job for the new current attempt.
- **Impact** — Worker timeout, kill, storage exception, payload-build exception, process crash, or DB exception after claim can leave clients and webhooks on `accepted` forever. Provider spend may occur, or no provider call may occur, but request state still needs manual repair.
- **False-positive notes** — Duplicate upstream submission is now guarded by the DB claim. The stale path needs failure after the claim or in fallback projection, not normal happy path. This is standard queue/runtime failure behavior.
- **Remediation** — Use an explicit `submitting` or `processing` state with `next_poll_at`/lease expiry, not bare `submitted_at`. On retry, recover stale claimed attempts whose lease expired by retrying, failing terminally, or projecting terminal attempt state. Wrap DTO rehydration, normalization, payload build, submit, lifecycle interpretation, artifact persistence, and request projection in one idempotent recovery flow. When fallback candidate provider `submitsSynchronously()`, dispatch `SubmitSynchronousImageGeneration` for the new attempt or apply the same claim/recovery contract.

#### Low

##### 🟡 risk: expired or missing `upload_id` rehydration silently drops image input

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:183-208`; `app/Services/AI/Helpers/DtoRehydrationHelper.php:48-54`; `app/Services/AI/Helpers/DtoRehydrationHelper.php:84-99`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:124-135`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:213-236`
- **Evidence** — The initial request validates upload existence and expiry. During queued rehydration, an expired upload, missing record, or unavailable content returns `null`; the caller skips that image and continues. The job then normalizes and submits the rebuilt DTO. Vertex payload building sends only prompt parts when the rebuilt input image list is empty.
- **Impact** — A delayed job or pruned upload can turn an accepted image-edit request into a text-only generation. User intent, safety assumptions tied to the input image, and billing/audit accuracy degrade. No upload ID leaks upstream in the valid-upload path.
- **False-positive notes** — Valid upload rehydration is fixed and covered by feature/unit assertions. Risk needs expiry, prune, storage loss, or DB/file mismatch between acceptance and job execution.
- **Remediation** — Fail closed when a persisted upload cannot be rehydrated. Emit a normalized terminal failure such as `upload_expired` or `upload_unavailable`, project the parent request, and send the finalized event. Preserve expected input image count and enforce aggregate byte limits during rehydration.

### New validation notes

Retest duplicate jobs for one accepted Vertex attempt and expect one upstream HTTP call. Retest retry after `submitted_at` is set but before provider submit completes and expect terminal failure or safe retry, not silent return. Retest fallback to Vertex after creating the fallback attempt and expect queued local-async recovery or lease-based recovery. Retest expired/missing upload IDs in queued rehydration and expect failed request projection, not text-only upstream submit. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, target network tests, or Markdown lint run.

## Update: 2026-06-02 by security-review-specialist

### Prior finding status

- Duplicate queue workers can submit duplicate Vertex jobs (medium): remains resolved — queued jobs carry `attemptId`, request and attempt rows are locked, the attempt must still be current and accepted, and the claim flips status to `submitted` with `submitted_at` before provider transport.
- Submitted claim can strand Vertex request in `accepted` (medium): partially resolved and downgraded to low residual — claimed attempts now get `submitted` plus `next_poll_at`, stale claimed attempts can be failed closed, and terminal attempts can project on retry. Residual below covers the pre-claim dispatch window only.
- DTO rehydration sends persisted `upload_id` values upstream (low): remains resolved — queued rehydration resolves upload records to base64 bytes before provider payload build.
- Expired or missing `upload_id` rehydration silently drops image input (low): resolved — queued rehydration now throws, the job finalizes the attempt as `upload_expired` or `upload_unavailable`, and no provider request is sent.

### New findings

#### Low

##### 🟡 risk: lost pre-claim dispatch can leave local-async attempts accepted forever

- **Location** — `app/Actions/v1/Image/Generate.php:74-98`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:201-234`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:75-132`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:235-280`; `app/Console/Commands/DispatchImageGenerationPolling.php:20-29`
- **Evidence** — Initial Vertex submission and synchronous-provider fallback both persist a new attempt as `accepted`, update the parent `current_attempt_id`, then call `SubmitSynchronousImageGeneration::dispatch()`. The recovery lease is created only inside the queued job when the handler locks the attempt and changes it to `submitted` with `next_poll_at`. Stale recovery also only recognizes `submitted` attempts. The polling dispatcher only selects `submitted`, `queued`, and `processing` attempts with `next_poll_at`; unclaimed `accepted` local-async attempts are invisible.
- **Impact** — Queue push failure, queue message loss, process crash immediately after DB commit, or fallback dispatch failure after superseding the prior attempt can strand the parent request on a current `accepted` Vertex attempt with no provider call, no finalization event, and no outbound client webhook. Manual repair required. Duplicate upstream submit risk and valid-upload leak were not reproduced in this path.
- **False-positive notes** — Normal dispatch and worker execution are now safe against duplicate provider calls. Claimed stale attempts recover. This residual needs failure before the job handler claims the attempt, so it is narrower than the previous medium finding and mainly availability/lifecycle integrity.
- **Remediation** — Persist a local-async queue lease before returning: set attempt status to `queued` or `submitted` plus `next_poll_at` in the same transaction that makes it current, then dispatch after commit or through an outbox table. Add a reconciler that finds current local-async `accepted`/`queued` attempts past a deadline and redispatches `SubmitSynchronousImageGeneration` or terminal-fails them. Apply the same contract to fallback-created synchronous-provider attempts.

### New validation notes

Retest duplicate queued jobs for one accepted Vertex attempt and expect one upstream HTTP call. Retest stale claimed attempts where `submitted_at` and `next_poll_at` are already set and expect terminal `provider_worker_timeout`. Retest dispatch failure or deleted queue message before the first handler starts and expect redispatch or terminal failure, not permanent `accepted`. Retest fallback to Vertex where dispatch fails after `current_attempt_id` changes and expect recovery. Retest expired and missing upload IDs and expect failed projection with no provider HTTP call. Source review only. Laravel Boost application info was unavailable. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run. Markdown lint config sync and Markdown lint were run after this update.

## Update: 2026-06-02 by security-review-specialist

### Prior finding status

- Duplicate queue workers can submit duplicate Vertex jobs (medium): remains resolved — `SubmitSynchronousImageGeneration` still carries `attemptId`, requires it to match `current_attempt_id`, locks request and attempt rows, and atomically changes an accepted attempt to `submitted` with `submitted_at` before provider transport. Evidence: `app/Jobs/AI/SubmitSynchronousImageGeneration.php:30-33`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:51-58`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:75-117`.
- Submitted claim can strand Vertex request in `accepted` (medium): resolved for reviewed path — the claim now moves attempts to `submitted` with a recovery deadline, terminal current attempts project on retry, and stale submitted claims fail closed. Evidence: `app/Jobs/AI/SubmitSynchronousImageGeneration.php:110-114`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:119-132`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:201-233`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:235-280`.
- DTO rehydration sends persisted `upload_id` values upstream (low): remains resolved — persisted upload IDs are rehydrated through `ImageUploadRecord` and storage into base64 `InputImageData`; tests assert upstream Vertex `inlineData.data` is base64 content, not the upload ID. Evidence: `app/Services/AI/Helpers/DtoRehydrationHelper.php:49-50`, `app/Services/AI/Helpers/DtoRehydrationHelper.php:82-118`, `tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php:322-421`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php:274-361`.
- Expired or missing `upload_id` rehydration silently drops image input (low): remains resolved — missing, expired, or unavailable uploads throw `UploadRehydrationException`; the job converts that into terminal `upload_unavailable` or `upload_expired` without provider HTTP submission. Evidence: `app/Services/AI/Helpers/DtoRehydrationHelper.php:84-110`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:147-155`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:283-309`, `tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php:449-554`.
- Lost pre-claim dispatch can leave local-async attempts accepted forever (low): resolved — initial Vertex and synchronous-provider fallback attempts now persist `next_poll_at` before dispatch, and the dispatcher redispatches due accepted attempts into `SubmitSynchronousImageGeneration`. Evidence: `app/Actions/v1/Image/Generate.php:90-105`, `app/Services/AI/Lifecycle/FallbackOrchestrator.php:171-237`, `app/Console/Commands/DispatchImageGenerationPolling.php:37-47`, `tests/Feature/Console/Commands/DispatchImageGenerationPollingTest.php:16-50`.

### New findings

None in the scoped files.

### New validation notes

Focused re-review covered current uncommitted diff, scoped source, scoped tests, existing review thread, and lifecycle directives. Retest under Sail before merge: duplicate jobs for one accepted Vertex attempt should make one provider HTTP call; deleted queue message before first handler should redispatch after `next_poll_at`; stale submitted local-async claims should fail closed or project a terminal current attempt, not stay non-terminal; valid upload rehydration should send base64; expired or missing upload should finalize failed with no provider HTTP call. Source review only. Laravel Boost application info was unavailable. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run. Markdown lint config sync and Markdown lint were run after this update.
