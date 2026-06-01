---
status: completed
created_at: 2026-06-01
updated_at: 2026-06-01
files_edited:
  - app/Actions/v1/Image/Generate.php
  - app/Actions/v1/ProviderWebhook/Handle.php
  - app/Actions/v1/Tests/Images/GenerateImageAction.php
  - app/Console/Commands/DispatchImageGenerationPolling.php
  - app/Console/Commands/RefreshImageRoutingSnapshots.php
  - app/Http/Requests/v1/Image/GenerateRequest.php
  - app/Jobs/AI/PollImageGenerationRequest.php
  - app/Models/ImageGenerationAttemptRecord.php
  - app/Models/ImageGenerationProviderEvent.php
  - app/Models/ImageGenerationRequestRecord.php
  - app/Providers/AiServiceProvider.php
  - app/Services/AI/Base/AbstractModelDriver.php
  - app/Services/AI/Data/Requests/ImageGenerationRequestData.php
  - app/Services/AI/Fal/FalProviderDriver.php
  - app/Services/AI/Fal/Images/Flux2Pro.php
  - app/Services/AI/Fal/Images/FluxSchnell.php
  - app/Services/AI/Fal/Images/NanoBanana2.php
  - app/Services/AI/Fal/Images/NanoBananaPro.php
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
  - app/Services/AI/Vertex/VertexProviderDriver.php
  - database/migrations/2026_06_01_000001_create_image_generation_attempts_table.php
  - database/migrations/2026_06_01_000002_add_routing_metadata_to_image_generation_requests_table.php
  - database/migrations/2026_06_01_000003_add_attempt_id_to_image_generation_provider_events_table.php
  - routes/console.php
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
  - tests/Feature/Http/Actions/v1/Image/FalGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php
  - tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php
  - tests/Feature/Console/Commands/RefreshImageRoutingSnapshotsTest.php
  - tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php
  - tests/Unit/Services/AI/Fal/FalModelDriversTest.php
  - tests/Unit/Services/AI/Fal/FalProviderDriverTest.php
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
