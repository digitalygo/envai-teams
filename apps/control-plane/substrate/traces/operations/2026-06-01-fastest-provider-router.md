---
status: completed
created_at: 2026-06-01
updated_at: 2026-06-02
files_edited:
  - app/Actions/v1/Image/Generate.php
  - app/Services/AI/Helpers/ErrorNormalizer.php
  - app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php
  - app/Actions/v1/ProviderWebhook/Handle.php
  - app/Actions/v1/Tests/Images/GenerateImageAction.php
  - app/Console/Commands/DispatchImageGenerationPolling.php
  - app/Jobs/AI/SubmitSynchronousImageGeneration.php
  - app/Console/Commands/RefreshImageRoutingSnapshots.php
  - compose.yaml
  - app/Http/Requests/v1/Image/GenerateRequest.php
  - app/Jobs/AI/PollImageGenerationRequest.php
  - app/Models/ImageGenerationAttemptRecord.php
  - app/Models/ImageGenerationProviderEvent.php
  - app/Models/ImageGenerationRequestRecord.php
  - app/Providers/AiServiceProvider.php
  - app/Services/AI/Base/AbstractModelDriver.php
  - app/Services/AI/Base/AbstractProviderDriver.php
  - app/Services/AI/Data/Requests/ImageGenerationRequestData.php
  - app/Services/AI/Exceptions/UploadRehydrationException.php
  - app/Services/AI/Fal/FalProviderDriver.php
  - app/Services/AI/Fal/Images/Flux2Pro.php
  - app/Services/AI/Fal/Images/FluxSchnell.php
  - app/Services/AI/Fal/Images/NanoBanana2.php
  - app/Services/AI/Fal/Images/NanoBananaPro.php
  - app/Services/AI/Helpers/DtoRehydrationHelper.php
  - app/Services/AI/Lifecycle/ArtifactStorageService.php
  - app/Services/AI/Lifecycle/FallbackOrchestrator.php
  - app/Services/AI/Lifecycle/ResultFinalizer.php
  - app/Services/AI/Lifecycle/StateTransitionService.php
  - app/Services/AI/ProviderRegistry.php
  - app/Services/AI/Replicate/Images/Flux2Max.php
  - app/Services/AI/Replicate/Images/FluxKontextMax.php
  - app/Services/AI/Replicate/Images/GptImage15.php
  - app/Services/AI/Replicate/Images/GptImage2.php
  - app/Services/AI/Replicate/Images/NanoBanana2.php
  - app/Services/AI/Replicate/Images/NanoBananaPro.php
  - app/Services/AI/Replicate/Images/PImage.php
  - app/Services/AI/Replicate/Images/PImageEdit.php
  - app/Services/AI/Replicate/Images/QwenImage.php
  - app/Services/AI/Replicate/Images/RecraftV4Pro.php
  - app/Services/AI/Replicate/Images/Seedream5Lite.php
  - app/Services/AI/Replicate/ReplicateProviderDriver.php
  - app/Services/AI/Vertex/VertexProviderDriver.php
  - app/Services/AI/Routing/CircuitBreakerState.php
  - app/Services/AI/Routing/ImageRouter.php
  - app/Services/AI/Routing/ProviderHealthFailureCodes.php
  - app/Services/AI/Routing/ProviderScoreData.php
  - app/Services/AI/Routing/ProviderScorer.php
  - app/Services/AI/Routing/RoutingCandidateData.php
  - app/Services/AI/Routing/RoutingDecisionData.php
  - app/Services/AI/Routing/RoutingSnapshotService.php
  - app/Services/AI/Vertex/Images/NanoBanana2.php
  - app/Services/AI/Vertex/Images/NanoBananaPro.php
  - app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php
  - app/Services/AI/Vertex/VertexProviderDriver.php
  - database/migrations/2026_06_01_000001_create_image_generation_attempts_table.php
  - database/migrations/2026_06_01_000002_add_routing_metadata_to_image_generation_requests_table.php
  - database/migrations/2026_06_01_000003_add_attempt_id_to_image_generation_provider_events_table.php
  - routes/console.php
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
  - substrate/traces/reviews/2026-06-02-vertex-local-async-security.md
  - tests/Feature/Http/Actions/v1/Image/FalGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php
  - tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php
  - tests/Feature/Console/Commands/DispatchImageGenerationPollingTest.php
  - tests/Feature/Console/Commands/RefreshImageRoutingSnapshotsTest.php
  - tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php
  - tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php
  - tests/Unit/Services/AI/Fal/FalModelDriversTest.php
  - tests/Unit/Services/AI/Fal/FalProviderDriverTest.php
  - tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php
  - tests/Unit/Services/AI/ProviderRegistryTest.php
  - tests/Unit/Services/AI/RegistryCanonicalIndexTest.php
  - tests/Unit/Services/AI/Routing/ProviderScorerTest.php
  - tests/Unit/Services/AI/Routing/ImageRouterTest.php
  - tests/Unit/Services/AI/Vertex/VertexFinalizationTest.php
  - tests/Unit/Services/AI/Vertex/VertexModelRegistrationTest.php
  - tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php
rationale:
  - Replace the pre-production one-model-to-one-provider public contract with canonical model aliases routed to concrete provider-bound models.
  - Persist attempt-level lifecycle data so fallback, polling, webhook correlation, and routing metrics remain auditable and safe.
  - Add bounded fallback, routing snapshots, and security hardening before exposing automatic multi-provider routing behavior.
  - Harden post-persistence provider failure handling so Vertex and fallback submission errors finalize safely, stay persisted, and do not leak provider-facing error text through Envai resources.
  - Preserve richer safe provider diagnostics in persisted `error_payload.meta` without re-opening raw provider text leakage or fail-open fallback retry behavior.
  - Keep canonical `format=webp` working for Replicate Nano Banana models by clamping the upstream provider payload to a supported output format and relying on Envai artifact conversion for the final stored output.
  - Prevent Vertex image submits with large inline payloads from triggering `417 Expectation Failed` by disabling Guzzle `Expect: 100-continue` only on the Vertex transport client.
  - Keep canonical `format=webp` working for Vertex Nano Banana models by sending upstream `image/png` and relying on Envai artifact conversion for the final stored WebP output.
  - Expose Vertex as asynchronous from Envai's API by queueing the blocking Google `generateContent` call off-request, while hardening queue recovery and persisted upload rehydration so requests do not get stuck or leak internal upload identifiers upstream.
  - Provision dedicated scheduler and queue-worker Compose services so the new queue-backed Vertex flow has explicit runtime support in local and test-oriented container environments.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/traces/plans/2026-06-01-fastest-provider-router.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md
  - substrate/traces/operations/2026-05-31-vertex-provider-for-nano-banana.md
  - substrate/traces/operations/2026-06-01-fal-provider-integration.md
  - substrate/traces/status/2026-06-01-vertex-provider-error-workspace-state.md
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
---

# Summary of changes

Implemented the fastest-provider router refactor for image generation. Public requests now use canonical model aliases with optional provider narrowing, concrete provider submissions are tracked as attempt rows, routing metrics are cached and refreshed on a schedule, and fallback execution stays bounded and auditable.

# Technical reasoning

The prior architecture resolved one public `model` directly to one provider-driver and one model-driver pair. That blocked shared canonical models like Nano Banana and Flux from selecting the best provider dynamically. The refactor split model identity into canonical aliases and concrete provider-bound route keys, kept model definitions class-based, and introduced `ImageRouter` plus cached routing snapshots to select concrete providers without moving routing metadata into config or the database source of truth.

The previous lifecycle stored a single callback token and a single pair of provider identifiers on the request row. That was insufficient for retries, delayed callbacks, and cross-provider fallback. The new attempt table owns callback correlation, provider identifiers, lifecycle state, pricing, and routing metadata per upstream submission, while the parent request row remains the client-facing aggregate projection.

The implementation also added `FallbackOrchestrator` so retry behavior stays centralized. Follow-up hardening fixed stale-attempt projection races, provider-scoped webhook matching, atomic fallback creation, fail-closed retryability, and terminal finalization idempotency after focused security review iterations.

# Impact assessment

Clients can now submit canonical image models such as `google/nano-banana-2` and optionally constrain routing with `providers`. Public responses keep the canonical `model` while exposing the selected `provider`. Internally, the repository now has a reusable routing layer for future shared models and a richer lifecycle audit trail for reconciliation, pricing, and routing telemetry.

This change is intentionally breaking for pre-production provider-specific public model codes because the repository is still before production launch. Existing provider/model driver classes, tests, and lifecycle services were updated in place rather than introducing a compatibility v2 path.

The final focused security review for this router thread reports no unresolved findings in the reviewed path. The automated suite still reports one risky test marker in the broader repository output, but the router refactor path itself finishes green with all assertions passing.

# Validation steps

- Read the implementation plan, updated directives, prior image-generation operations, prior security reviews, and the final router security review directly before and after delegated work.
- Verified repository scope repeatedly with `git status --short`, `git diff --stat`, and direct file reads of the modified routing, lifecycle, migration, provider, and test files.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified final result was `passed`.
- Ran `vendor/bin/sail artisan test --compact`; verified final result was `382 passed`, `1 risky`, and `1041 assertions`.
- Ran the mandatory security gate repeatedly through `security-review-specialist`, read `substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md` after each pass, delegated remediations for every reported issue, and confirmed the final re-review reported no unresolved findings in scope.

## Update: 2026-06-01 snapshot score output option

### Summary of new work

Extended `envai:refresh-image-routing-snapshots` with an opt-in `--show-scores` flag that prints refreshed per-model provider scores after the cache rebuild, and added focused console coverage for the new behavior.

### Technical reasoning

The router refactor introduced a dedicated snapshot refresh command, but it only refreshed cached metrics silently. For local operator inspection and debugging, the command now exposes an explicit ad-hoc output mode instead of changing default behavior or scheduled behavior. The implementation reuses the freshly recomputed snapshots and the existing `ProviderScorer` so the displayed scores stay aligned with runtime routing logic rather than introducing a separate reporting formula.

### Impact assessment

Default command execution and scheduler behavior remain unchanged because the new output is behind an explicit option and `routes/console.php` does not pass it. Engineers can now inspect refreshed provider ordering and score inputs from the command line without touching the cache or database manually.

### Validation steps

- Re-read `app/Console/Commands/RefreshImageRoutingSnapshots.php`, `app/Services/AI/Routing/RoutingSnapshotService.php`, `routes/console.php`, and `tests/Feature/Console/Commands/RefreshImageRoutingSnapshotsTest.php` directly after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Console/Commands/RefreshImageRoutingSnapshotsTest.php`; verified result was `8 passed` and `17 assertions`.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Console/`; verified result was `14 passed` and `39 assertions`.
- Re-ran `vendor/bin/sail artisan test --compact`; verified final suite result remained `382 passed`, `1 risky`, and `1041 assertions`.
- Ran a focused security review on the new command output path; no findings were reported and no new review file was required.

## Update: 2026-06-01 scoring and health-signal correction

### Summary of new work

Corrected the routing score calculation so it distinguishes long-term history from recent activity and gives recent repeated failures meaningful weight. Also hardened routing snapshots so only provider-health failures affect scores and circuit breaking, while historical and recent counters are now computed with bounded aggregate queries instead of loading all attempt history into memory.

### Technical reasoning

The earlier scorer used the 1-hour counters for both the recent and so-called historical Bayesian term, so low-sample failure bursts were partly hidden by the prior and the long-term branch was not actually using long-term totals. The scorer now uses `total_successes` and `total_failures` for the historical term and blends raw recent success rate proportionally as sample confidence grows toward the ten-sample threshold.

The security review of this scoring change also surfaced two routing-health problems: snapshot recomputation pulled entire attempt histories into PHP collections, and any failed attempt could poison global provider health even when the failure was caller-caused or policy-driven. The remediation introduced `ProviderHealthFailureCodes`, switched snapshot counters to grouped database aggregates, and filtered health inputs to transient/provider-health failure codes only.

### Impact assessment

Failure-only providers are now scored materially lower in the same scenario class that previously let them outrank a slow provider with at least one success. Routing snapshots scale better with history growth because they avoid full-model in-memory grouping on cache miss or refresh. Safety denials, deterministic 4xx responses, and unsupported-parameter failures no longer depress global provider score or open the circuit breaker for other users.

### Validation steps

- Re-read `app/Services/AI/Routing/ProviderScorer.php`, `app/Services/AI/Routing/ImageRouter.php`, `app/Services/AI/Routing/RoutingSnapshotService.php`, `app/Services/AI/Routing/ProviderHealthFailureCodes.php`, and the new or updated routing tests directly after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/Routing/ tests/Feature/Console/Commands/RefreshImageRoutingSnapshotsTest.php`; verified result was `25 passed` and `57 assertions` before the health-signal hardening.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php tests/Unit/Services/AI/Routing/ tests/Feature/Console/Commands/RefreshImageRoutingSnapshotsTest.php`; verified result was `72 passed` and `165 assertions` after the health-signal hardening.
- Ran `vendor/bin/sail artisan test --compact`; verified final suite result was `486 passed` and `1377 assertions`.
- Ran a focused security review for the scoring path, read the updated `substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md`, delegated remediations for the reported medium and low findings, then confirmed the re-review reported no unresolved findings for the reviewed scoring path.

## Update: 2026-06-01 provider 4xx threshold scoring

### Summary of new work

Adjusted routing snapshots so provider 4xx failures start counting against a provider when they exceed 20% of completed attempts for the same canonical model and provider. This preserves the earlier health-signal filtering for occasional 4xx noise while allowing a sustained 4xx-heavy pattern to reduce score and, at sufficient volume, affect circuit-breaker success-rate logic.

### Technical reasoning

The previous scoring hardening excluded all generic provider 4xx responses from score and circuit metrics. That avoided user-caused score poisoning, but it also hid real service or provider-integration problems in scenarios where nearly all requests to a provider were failing upstream with 4xx responses. The new logic computes recent and historical 4xx ratios independently and folds those 4xx counts into `failure_count` and `total_failures` only when the ratio exceeds `0.20` in the relevant window.

Consecutive transient failure counting remains reserved for true transient/provider-health failure codes. This keeps the circuit-breaker outlier path conservative while still allowing the success-rate path to react when a provider/model pair is dominated by generic 4xx outcomes.

### Impact assessment

In practical terms, providers that are returning `provider_4xx` for most requests to a model now lose score instead of appearing as untouched cold-start candidates. The exact DB state the user provided, where Replicate and Vertex were effectively at 100% 4xx for the request class, is now reflected in routing snapshot failure tallies rather than showing zero failures.

There is one remaining low-severity security finding: if this endpoint is later exposed to untrusted multi-tenant traffic, a caller could still poison global provider score and circuit state by forcing enough provider-pinned generic 4xx responses to cross the 20% threshold. That risk is documented in `substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md` and should be validated with the primary security path before treating this behavior as safe for broader production exposure.

### Validation steps

- Re-read `app/Services/AI/Routing/ProviderHealthFailureCodes.php`, `app/Services/AI/Routing/RoutingSnapshotService.php`, and the updated `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php` directly after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php`; verified result was `54 passed` and `127 assertions`.
- Ran `vendor/bin/sail artisan test --compact`; verified final suite result was `493 passed` and `1396 assertions`.
- Ran a focused security review on the 4xx-threshold scoring path and read the updated `substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md`; the review reported no critical, high, or medium findings, but it did report one unresolved low-severity global score-poisoning risk for future shared exposure.

## Update: 2026-06-01 Vertex failure shielding and persisted fallback-safe errors

### Summary of new work

Adjusted the image-generation submit path so post-persistence Vertex provider failures no longer escape to the API boundary as `provider_error` responses and no longer leave request or attempt rows stuck in `accepted`. The follow-up also hardened fallback submission handling so retryability stays status-aware and fallback error payloads remain sanitized.

### Technical reasoning

The dirty-tree router refactor already persisted request and attempt rows before provider submission, but the first-attempt submit path still allowed `ProviderResponseException` and `ProviderTransportException` to unwind out of `Generate`. That caused two contract violations at once: Envai returned provider-flavored inline errors instead of its lifecycle resource, and persisted rows never reached a terminal failure state. The fix converts post-persistence provider exceptions into normalized failed lifecycle updates, reuses the existing finalizer and fallback orchestration, and keeps the public response on the accepted-resource path.

The same review thread exposed two fallback-specific regressions: fallback submission 4xx responses were being rewritten into a retryable generic failure, and provider-specific normalization could move `current_attempt_id` to a new fallback attempt before the candidate had even passed model validation. The fallback path now classifies provider exceptions with the same retryability semantics as the initial path, performs fallback preflight normalization before mutating parent state, and persists only sanitized generic failure messages when fallback submission still fails.

### Impact assessment

Clients now receive a stable `202 Accepted` lifecycle response for the reviewed Vertex failure path instead of an inline provider error response, while the corresponding request row reaches a durable failed or fallback state that can be observed through the status endpoint and outbound webhook flow. The change also reduces cross-provider retry risk by preventing deterministic fallback 4xx denials from cascading to additional providers, and it removes a stale-state path where the parent request could point at an unsent fallback attempt.

### Validation steps

- Re-read `app/Actions/v1/Image/Generate.php`, `app/Services/AI/Lifecycle/FallbackOrchestrator.php`, `app/Services/AI/Lifecycle/ResultFinalizer.php`, `bootstrap/app.php`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php`, and `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php` directly after delegation.
- Ran `vendor/bin/sail up -d && vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail up -d && vendor/bin/sail artisan test --compact --filter=VertexGenerateActionTest && vendor/bin/sail artisan test --compact --filter=ProvidersAndFallbackTest`; verified results were `11 passed` with `71 assertions` and `37 passed` with `76 assertions`.
- Ran `vendor/bin/sail up -d && vendor/bin/sail artisan test --compact --filter=Image`; verified final broader image-suite result was `246 passed`, `1 risky`, and `689 assertions`.
- Synced Markdown lint config, ran `npx markdownlint-cli "**/*.md" --config .markdownlint.json --ignore-path .markdownlintignore --dot --fix`, then reran the same command without `--fix`; verified zero reported Markdown lint errors.
- Re-ran `security-review-specialist`, read the updated `substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md`, and confirmed the latest review update reports no unresolved findings in the reviewed scope.

## Update: 2026-06-01 richer persisted provider error metadata

### Summary of new work

Enriched persisted provider failure payloads so initial submit failures, fallback submit failures, and failed submission-result paths now store safe diagnostic metadata in `error_payload.meta` instead of always persisting an empty array.

### Technical reasoning

The existing submit-time failure path normalized provider exceptions down to generic `code` and `message`, which made stored failures hard to debug even though provider drivers were already emitting some safe metadata such as hashed diagnostics or stable error-type markers. The new `ErrorNormalizer` centralizes safe classification and metadata allowlisting so the application can keep useful fields like `http_status`, stable provider error types, transport error codes, and hashed raw upstream text without persisting secrets, raw provider bodies, callback tokens, or connection strings.

The first pass reopened one fallback security regression because missing failed-submission codes defaulted to `submission_failure`, which the fallback orchestrator treated as retryable. The follow-up removed that code from the retryable allowlist so fallback failed submissions without an explicit retryable classification fail closed again, matching the earlier security guidance.

### Impact assessment

Stored request and attempt failures now carry materially better diagnostics for status polling, outbound webhook payloads, and internal investigation while preserving the existing generic public error message family. The change also hardens future provider integrations because new submit-time failure metadata must pass through one allowlisted normalization layer before it reaches persistence or any user-visible status surface.

### Validation steps

- Re-read `app/Services/AI/Helpers/ErrorNormalizer.php`, `app/Actions/v1/Image/Generate.php`, `app/Services/AI/Lifecycle/FallbackOrchestrator.php`, `app/Services/AI/Replicate/ReplicateProviderDriver.php`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php`, and the updated sections of `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php` after each delegated change.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php tests/Unit/Services/AI/Fal/FalProviderDriverTest.php`; verified final result was `91 passed` and `283 assertions`.
- Ran `vendor/bin/sail artisan test --compact --filter="Image|Fallback|Fal|Replicate|Vertex|Generate"`; verified final result was `430 passed` and `1192 assertions`.
- Ran the mandatory security gate twice, read the updated `substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md` after each pass, delegated the retry-classification remediation, and confirmed the final re-review reported no unresolved findings in scope.

## Update: 2026-06-02 replicate nano banana webp compatibility

### Summary of new work

Adjusted the Replicate Nano Banana 2 and Nano Banana Pro model drivers so client requests with canonical `format=webp` no longer fail upstream. Envai now preserves the canonical WebP intent locally while sending a provider-supported output format to Replicate and converting the returned artifact back to WebP during finalization.

### Technical reasoning

Replicate Nano Banana rejects `output_format=webp`, while Envai already has a generic artifact-conversion path that can transcode downloaded provider output into the client-requested target format before storage and before public result metadata is built. The fix therefore stays provider-specific inside the Replicate Nano Banana model drivers: canonical normalization still records `webp`, but payload mapping clamps only the upstream format to `jpg`, which Replicate supports for these models.

This approach avoids widening the public contract, avoids a special case in Actions or lifecycle services, and reuses the existing conversion and file-metadata pipeline already verified by `ArtifactStorageService` and `ResultFinalizer` tests.

### Impact assessment

Clients can continue to ask for `webp` across providers without having to know that Replicate Nano Banana only accepts `jpg` or `png` upstream. The provider-specific incompatibility stays internal, while final stored files and public result metadata remain aligned with the canonical requested format. The same compatibility layer now covers both Replicate Nano Banana 2 and Pro.

### Validation steps

- Re-read `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php`, `app/Services/AI/Replicate/Images/NanoBanana2.php`, `app/Services/AI/Replicate/Images/NanoBananaPro.php`, `tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php`, `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php`, `app/Services/AI/Lifecycle/ArtifactStorageService.php`, and `tests/Unit/Services/AI/Lifecycle/ResultFinalizerTest.php` directly after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php tests/Unit/Services/AI/Lifecycle/ResultFinalizerTest.php`; verified result was `140 passed` and `394 assertions`.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ tests/Unit/Services/AI/`; verified result was `422 passed` and `1220 assertions`.
- Ran a focused security review on the WebP clamp path; no findings were reported and no new review file was required.

## Update: 2026-06-02 vertex expect header mitigation

### Summary of new work

Adjusted the Vertex provider HTTP client so image-generation submits no longer advertise `Expect: 100-continue`. The change is scoped to Vertex only and adds regression tests around outgoing request headers for normal and large inline-image payloads.

### Technical reasoning

This repository does not use the Vertex SDK for image generation; it posts directly to the Vertex express-mode REST endpoint through Laravel's HTTP client and therefore inherits Guzzle's default `Expect: 100-Continue` behavior for larger HTTP/1.1 request bodies. Because Vertex image-edit requests often embed base64 inline image data, the request body can exceed Guzzle's threshold and trigger proxy-level `417` failures before Vertex returns any structured JSON error payload.

The mitigation belongs in `VertexProviderDriver::pendingRequest()`, not in shared provider infrastructure, because the observed failure mode is specific to Vertex and the user explicitly requested a Vertex-only fix. `withOptions(['expect' => false])` disables the transport-level behavior without altering payload shape, model routing, auth mode, or shared HTTP behavior for Replicate and Fal.

### Impact assessment

Vertex requests now send their JSON body immediately instead of using the `100-continue` negotiation flow, which removes a likely interoperability problem with the Google proxy path used by the current express-mode setup. The change does not widen the public API contract, does not affect stored payload semantics, and does not modify any non-Vertex provider path.

### Validation steps

- Re-read `app/Services/AI/Vertex/VertexProviderDriver.php`, `tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php`, and `tests/Unit/Services/AI/Vertex/VertexModelRegistrationTest.php` directly after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php tests/Unit/Services/AI/Vertex/VertexModelRegistrationTest.php`; verified result was `48 passed` and `162 assertions`.
- Ran the mandatory security gate on the Vertex-only scope; no findings were reported and no new review file was written.

## Update: 2026-06-02 vertex nano banana webp compatibility

### Summary of new work

Adjusted the Vertex Nano Banana image drivers so client requests with canonical `format=webp` no longer depend on Vertex honoring `image/webp` output. Envai now keeps the client-facing WebP contract while asking Vertex for PNG output and converting the returned artifact back to WebP during finalization.

### Technical reasoning

The Vertex image drivers previously mapped canonical `webp` directly to `generationConfig.imageConfig.imageOutputOptions.mimeType = image/webp`. Runtime behavior reported by the user showed this path still failing or behaving incorrectly for Nano Banana models, despite mixed external documentation about WebP support. The safest fix is provider-specific and format-specific: keep request normalization canonical as `webp`, but map the upstream output MIME type to the model default `image/png`, which the current Vertex drivers and tests already treat as the stable baseline.

This works cleanly with the existing storage pipeline because `ArtifactStorageService` detects the actual returned binary format and converts it to the requested target format before writing files and result metadata. That means the public artifact remains `.webp` with `image/webp` metadata even when Vertex produced PNG bytes upstream.

### Impact assessment

Clients can continue to request `webp` consistently across providers without knowing about Vertex Nano Banana output-format quirks. The compatibility logic stays internal to the Vertex image-driver path, does not alter transport configuration, and does not affect non-WebP requests such as PNG or JPEG.

### Validation steps

- Re-read `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php`, `tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php`, `app/Services/AI/Lifecycle/ArtifactStorageService.php`, and `app/Services/AI/Helpers/BinaryImageConverter.php` directly after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php tests/Unit/Services/AI/Lifecycle/ResultFinalizerTest.php`; verified result was `60 passed` and `242 assertions`.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ tests/Unit/Services/AI/Vertex/`; verified result was `160 passed` and `555 assertions`.
- Ran the mandatory security gate on the Vertex WebP scope; no findings were reported and no new review file was written.

## Update: 2026-06-02 vertex local-async submission

### Summary of new work

Converted the Vertex provider from inline HTTP blocking behavior to a queue-backed local async flow. Envai now persists the request and attempt, returns `202 Accepted` immediately, and executes the blocking Google `generateContent` call inside a queued job that finalizes the request through the existing lifecycle pipeline.

### Technical reasoning

Research against the current Google surfaces confirmed that the express-mode API-key path used by this repository does not offer true upstream async image generation for Nano Banana models: `generateContent` is synchronous, webhooks are unavailable for this image path, and `predictLongRunning` is a Veo-video-only flow that uses a different endpoint family and GCS-based output contract. The correct way to satisfy the user's requirement without replacing the provider surface was therefore to make Vertex async at the Envai layer rather than at the Google transport layer.

The implementation adds a small provider-driver seam so the `Generate` action can recognize providers whose upstream transport is synchronous and offload them to a local queue job. That job rehydrates the persisted request DTO, calls the provider driver off-request, and reuses the same `ResultFinalizer`, fallback, and event-dispatch paths used elsewhere. Follow-up hardening added attempt-scoped duplicate-submit protection, stale-claim recovery, persisted-upload rehydration back to base64 bytes, and dispatcher-based recovery for lost pre-claim queue dispatches.

### Impact assessment

Vertex now behaves like an asynchronous provider from the public Envai API perspective even though Google still answers synchronously underneath. Clients receive an immediate non-terminal response, the existing status endpoint continues to reflect lifecycle changes, and the existing outbound client webhook chain still fires when the background job finalizes the request. Replicate and Fal remain on their original upstream-async path; the only shared change is the provider-driver capability seam and small lifecycle recovery additions required to support safe queue-backed submission.

### Validation steps

- Re-read `app/Actions/v1/Image/Generate.php`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php`, `app/Services/AI/Helpers/DtoRehydrationHelper.php`, `app/Services/AI/Exceptions/UploadRehydrationException.php`, `app/Services/AI/Lifecycle/FallbackOrchestrator.php`, `app/Console/Commands/DispatchImageGenerationPolling.php`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php`, `tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php`, and `tests/Feature/Console/Commands/DispatchImageGenerationPollingTest.php` directly after each delegated change.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed` after the final local-async updates.
- Ran `vendor/bin/sail artisan test --compact tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php`; verified final result was `27 passed` and `170 assertions`.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ tests/Unit/Jobs/AI/ tests/Unit/Services/AI/ tests/Feature/Console/Commands/`; verified final result was `505 passed` and `1456 assertions`.
- Ran the mandatory security gate repeatedly and read the updated `substrate/traces/reviews/2026-06-02-vertex-local-async-security.md` after each pass until the final re-review reported no unresolved findings in the scoped thread.

## Update: 2026-06-02 compose scheduler and queue-worker services

### Summary of new work

Extended `compose.yaml` with two dedicated long-running application services: one Laravel scheduler container and one queue-worker container. Both reuse the existing Sail application image and environment contract while keeping ports closed and isolating the new async runtime roles from the web container.

### Technical reasoning

The new Vertex local-async flow depends on a queue worker to execute the blocking Google image request off the HTTP path, and it depends on the scheduler-driven polling command to recover lost dispatches or stale local-async leases. Without explicit container roles, the Compose environment would still boot the web app successfully but leave the async lifecycle incomplete unless an engineer remembered to run extra artisan processes manually.

The worker command uses `php artisan queue:work --timeout=180`, which intentionally sits above the verified 120-second Vertex HTTP timeout so normal Vertex jobs are not killed prematurely by the worker itself. The scheduler uses `php artisan schedule:work`, matching the repository's minute-level reconciliation design while avoiding extra ports, privileged options, or separate env-file behavior.

### Impact assessment

Developers and operators using the repository's Compose stack now have explicit containers for the two background roles that the async image lifecycle requires. This reduces the chance of apparently healthy web containers masking a broken async runtime, while keeping the security boundary effectively unchanged because the new services share the same image, mounted code, bridge network, and explicit secret environment as the existing app container.

### Validation steps

- Re-read `compose.yaml`, `docker/8.5/Dockerfile`, `docker/8.5/start-container`, and `docker/8.5/supervisord.conf` directly before and after delegation to confirm command override behavior and runtime compatibility.
- Ran `docker compose -f compose.yaml config --services`; verified the file parses cleanly and lists `redis`, `mailpit`, `pgsql`, `scheduler`, `laravel.test`, and `queue-worker`. The `WWWUSER` and `WWWGROUP` warnings are pre-existing environment-resolution warnings, not a parse failure.
- Ran the mandatory security gate on the Compose-only diff; no findings were reported and no new review file was written for this change.
