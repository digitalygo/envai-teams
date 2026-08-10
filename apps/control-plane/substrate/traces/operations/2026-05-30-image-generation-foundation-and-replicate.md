---
status: completed
created_at: 2026-05-30
updated_at: 2026-06-01
files_edited:
  - .env.example
  - app/Actions/v1/Image/Generate.php
  - app/Actions/v1/Image/Get.php
  - app/Actions/v1/Image/Upload.php
  - app/Actions/v1/ProviderWebhook/Handle.php
  - app/Actions/v1/Tests/Images/GenerateImageAction.php
  - app/Console/Commands/DispatchImageGenerationPolling.php
  - app/Console/Commands/PruneExpiredArtifacts.php
  - app/Events/AI/ImageGenerationFailed.php
  - app/Events/AI/ImageGenerationFinalized.php
  - app/Events/AI/ImageGenerationSucceeded.php
  - app/Http/Middleware/RequireDevelopmentOrTestingEnvironment.php
  - app/Http/Requests/v1/Image/GenerateRequest.php
  - app/Http/Requests/v1/Image/UploadRequest.php
  - app/Http/Requests/v1/ProviderWebhook/HandleRequest.php
  - app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php
  - app/Http/Resources/v1/Image/ImageGenerationAcceptedResource.php
  - app/Http/Resources/v1/Image/ImageGenerationStatusResource.php
  - app/Http/Resources/v1/Image/ImageUploadResource.php
  - app/Jobs/AI/DeliverImageGenerationWebhook.php
  - app/Jobs/AI/PollImageGenerationRequest.php
  - app/Listeners/AI/QueueImageGenerationWebhook.php
  - app/Models/ImageGenerationDeliveryEvent.php
  - app/Models/ImageGenerationProviderEvent.php
  - app/Models/ImageGenerationRequestRecord.php
  - app/Models/ImageUploadRecord.php
  - app/Providers/AiServiceProvider.php
  - app/Providers/AppServiceProvider.php
  - app/Services/AI/Base/AbstractImageModelDriver.php
  - app/Services/AI/Base/AbstractModelDriver.php
  - app/Services/AI/Base/AbstractProviderDriver.php
  - app/Services/AI/Contracts/GeneratesImages.php
  - app/Services/AI/Data/Internal/LifecycleUpdateData.php
  - app/Services/AI/Data/Internal/ProviderSubmissionResultData.php
  - app/Services/AI/Data/Internal/ProviderWebhookEnvelopeData.php
  - app/Services/AI/Data/Internal/ResolvedDriverPairData.php
  - app/Services/AI/Data/Requests/ImageDimensionsData.php
  - app/Services/AI/Data/Requests/ImageGenerationRequestData.php
  - app/Services/AI/Data/Requests/InputImageData.php
  - app/Services/AI/Data/Responses/GeneratedImageData.php
  - app/Services/AI/Data/Responses/ImageGenerationResponseData.php
  - app/Services/AI/Data/Responses/NormalizedFailureData.php
  - app/Services/AI/Data/Responses/PriceData.php
  - app/Services/AI/Data/Responses/StoredArtifactData.php
  - app/Services/AI/Enums/ClientWebhookDeliveryStatus.php
  - app/Services/AI/Enums/GenerationStatus.php
  - app/Services/AI/Enums/InputImageType.php
  - app/Services/AI/Enums/ProviderEventStatus.php
  - app/Services/AI/Exceptions/DuplicateModelCodeException.php
  - app/Services/AI/Exceptions/ProviderResponseException.php
  - app/Services/AI/Exceptions/ProviderTransportException.php
  - app/Services/AI/Exceptions/UnknownModelException.php
  - app/Services/AI/Helpers/AspectRatioNormalizer.php
  - app/Services/AI/Helpers/BinaryImageConverter.php
  - app/Services/AI/Helpers/ImageFormatConverter.php
  - app/Services/AI/Helpers/ImageInputNormalizer.php
  - app/Services/AI/Helpers/RemoteImageProber.php
  - app/Services/AI/Helpers/ResolutionNormalizer.php
  - app/Services/AI/Helpers/ResolutionTierResolver.php
  - app/Services/AI/Lifecycle/ArtifactStorageService.php
  - app/Services/AI/Lifecycle/OutboundWebhookPayloadFactory.php
  - app/Services/AI/Lifecycle/ResultFinalizer.php
  - app/Services/AI/Lifecycle/StateTransitionService.php
  - app/Services/AI/ProviderDispatcher.php
  - app/Services/AI/ProviderRegistry.php
  - app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php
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
  - bootstrap/app.php
  - bootstrap/providers.php
  - config/services.php
  - database/migrations/2026_05_30_143017_create_image_generation_requests_table.php
  - database/migrations/2026_05_30_143018_create_image_generation_delivery_events_table.php
  - database/migrations/2026_05_30_143018_create_image_generation_provider_events_table.php
  - database/migrations/2026_05_30_173557_add_expires_at_to_image_generation_requests_table.php
  - database/migrations/2026_05_30_180000_add_pricing_to_image_generation_requests_table.php
  - database/migrations/2026_05_31_181112_create_image_upload_records_table.php
  - phpunit.xml
  - routes/api.php
  - routes/console.php
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-05-31-image-upload-security.md
  - substrate/traces/status/2026-05-30-image-generation-foundation-workspace-state.md
  - tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/GetActionTest.php
  - tests/Feature/Http/Actions/v1/Image/UploadActionTest.php
  - tests/Feature/Console/Commands/PruneExpiredArtifactsTest.php
  - tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php
  - tests/Feature/Http/Actions/v1/Tests/Images/GenerateImageActionTest.php
  - tests/TestCase.php
  - tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php
  - tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php
  - tests/Unit/Listeners/AI/QueueImageGenerationWebhookTest.php
  - tests/Unit/Services/AI/ProviderRegistryTest.php
  - tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php
  - tests/Unit/Services/AI/Replicate/ReplicateDownloadOutputTest.php
  - tests/Unit/Services/AI/Replicate/ReplicateWebhookVerificationTest.php
rationale:
  - Introduce the directive-mandated canonical async image-generation architecture under `app/Services/AI/` without adding external dependencies.
  - Implement the phase-1 Replicate provider driver and its ten class-backed model drivers from the exported CSV while keeping the existing multipart test action isolated.
  - Add persistence, routes, lifecycle orchestration, and Pest coverage so the provider-backed flow is testable end to end with HTTP fakes.
  - Harden the new flow based on successive security reviews, reducing the initial high and medium findings to one residual low-severity egress risk.
  - Replace transient Replicate output links with local artifact persistence and 24-hour retention so clients do not depend on provider-hosted files after generation completes.
  - Add provider-aware pricing persistence and exposure so finalized generations include stable cost metadata in the status endpoint and outbound client webhook payloads.
  - Add a dedicated uploaded-image intake path plus canonical `upload_id` support so clients can reuse prior uploads in generation requests without resending public URLs.
  - Keep uploaded-image retention aligned to 24 hours with scheduled pruning while preventing raw uploaded bytes from being persisted in generation request snapshots.
  - Add aggregate upload-size enforcement before provider dispatch to prevent `upload_id` requests from bypassing generation payload safety limits.
  - Repair queued image lifecycle dispatchability and close the outbound webhook egress residual that became reachable once delivery jobs started dispatching correctly.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-ai-provider-php-skeleton.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/providers/DRC-replicate-phase-1-image-model-mapping.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - https://replicate.com/docs/reference/http
  - https://replicate.com/docs/topics/predictions/output-files
  - https://replicate.com/docs/topics/predictions/data-retention
  - https://replicate.com/docs/topics/predictions
  - substrate/traces/status/2026-05-30-image-generation-foundation-workspace-state.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-05-31-image-upload-security.md
---

# Summary of changes

Built the first provider-backed image-generation foundation for Envai: canonical async routes, persisted request and event models, a class-based AI provider architecture, a complete phase-1 Replicate driver layer with ten model drivers, and broad Pest coverage. Preserved the existing `/api/v1/tests/images/generate` multipart endpoint as a separate test-only bridge while wiring it to the registered model map.

# Technical reasoning

The repository directives require a stable canonical image contract, class-backed provider and model resolution, and an async lifecycle with persistence before provider submission. The implementation follows that split exactly: public HTTP actions stay provider-agnostic, `ProviderRegistry` and `ProviderDispatcher` own model resolution, model drivers own payload mapping, and lifecycle services own finalization and outbound delivery. Replicate was implemented first because it is explicitly required and fully specified for phase 1 by the provider-mapping directive, including concrete model slugs, resolution rules, input-image modes, and model-specific settings.

The older multipart bootstrap action could not become the real production route without violating the canonical contract, so it remained isolated under `/api/v1/tests/images/generate`. Instead of deleting it, the session connected it minimally to the new provider layer by validating `model_code` against the registered model map. This preserved the existing test utility while keeping the production flow canonical and async.

The implementation was hardened iteratively after verification. Early passes exposed gaps around accepted-response status, Replicate auth headers, webhook verification semantics, unsupported-field timing, and callback egress. Later passes corrected the status code to `202 Accepted`, enforced Bearer auth, added webhook secret and timestamp verification, introduced provider-aware callback-token consistency checks, constrained canonical inputs and model settings, sanitized provider failure payloads, and blocked outbound delivery to obviously unsafe destinations. The final security review reports no unresolved high or medium issue, with one residual low-severity DNS/IP egress gap remaining in the webhook-delivery job.

# Impact assessment

The repository now has a reusable foundation for adding more AI providers without changing public image routes. New providers can be attached by adding one provider driver, one or more model drivers, and registration in `AiServiceProvider`, while reusing the same DTOs, persistence layer, lifecycle services, and security envelope.

Tests now exercise both architectural behavior and concrete Replicate mappings, which raises confidence for future extension work. The real provider-backed routes are intentionally limited to `local` and `testing` via middleware until the project introduces first-class API authentication, quotas, and ownership policies. That trade-off keeps the codebase usable for development and automated testing without exposing cost-bearing routes in production.

The remaining low-severity issue is documented in the security review: outbound webhook delivery still lacks full DNS pinning or hardened egress policy. Future productionization work should address that residual before broad exposure, alongside adding authenticated access and durable ownership around image request records.

# Validation steps

- Read and verified all referenced directives, the existing bootstrap image endpoint files, the relevant config and bootstrap files, and the generated AI foundation code directly after delegation.
- Inspected repository state repeatedly with `git status --short` and `git diff --stat` to separate pre-existing workspace changes from the new image-generation work documented in `substrate/traces/status/2026-05-30-image-generation-foundation-workspace-state.md`.
- Started the application stack with `vendor/bin/sail up -d`.
- Repeatedly formatted PHP code with `vendor/bin/sail bin pint --format agent` until it passed cleanly.
- Re-ran the full automated suite multiple times with `vendor/bin/sail artisan test --compact`; final verified result was `84 passed` and `268 assertions`.
- Added focused unit and feature tests for registry resolution, Replicate webhook verification, model-driver mapping, provider webhook handling, outbound delivery egress guards, canonical generate/status actions, and the preserved multipart test action.
- Ran mandatory security review twice: first to discover high and medium issues, then again after remediation. Read the updated review file `substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md` directly after the final pass.

## Update: 2026-05-30

### Summary of new work

Extended the image-generation flow so finalized outputs are downloaded immediately from Replicate, stored on the local application disk, exposed through local URLs for 24 hours, and pruned automatically after expiry. Also repaired several lifecycle race conditions that could previously leave completed rows inconsistent or requeue terminal jobs.

### Technical reasoning

Replicate API output URLs are transient and expire after roughly one hour, so the previous behavior of returning provider-hosted URLs did not satisfy the repository directive for durable artifact references or the product requirement that Envai must not depend on external artifact hosting after generation. The fix moved artifact responsibility fully into the application layer: `ArtifactStorageService` now downloads and stores outputs locally, `ResultFinalizer` rewrites canonical image references to local URLs, and a scheduled prune command removes expired local files after 24 hours.

The later update also exposed lifecycle race conditions that emerged once artifact finalization became real production logic. `ResultFinalizer` was made atomic with row-level locking, `StateTransitionService` was guarded against stale non-terminal writes and submission-ack regressions, and Replicate artifact download logic was tightened to require HTTPS, allowed hosts, image MIME types, non-empty bodies, and bounded download size. This preserved correctness while reducing the newly introduced medium-severity risks around token-bearing output fetches and retention cleanup failure.

### Impact assessment

Clients can now rely on Envai-owned artifact URLs rather than short-lived Replicate delivery links, which removes a major operational dependency and makes the status endpoint materially more useful. The new `expires_at` lifecycle field and pruning command introduce a clear 24-hour retention window, but they also mean artifact URLs are intentionally temporary and should be treated as short-lived delivery references.

Security posture improved in the artifact-retention path, but the latest review still leaves low-severity residual findings outside the narrow retention fix: bearer-style public artifact URLs on the `public` disk, pre-provider-ID callback-token matching, and the unresolved outbound webhook DNS/IP egress gap. These remain documented in the security review and should be addressed before any production exposure beyond the current `local/testing` gate.

### Validation steps

- Re-read `ArtifactStorageService`, `ResultFinalizer`, `StateTransitionService`, `AbstractProviderDriver`, `ReplicateProviderDriver`, the new prune command, and all newly added tests after delegation.
- Verified the full suite repeatedly with Sail after each follow-up fix; final green result was `113 passed` and `373 assertions`.
- Added dedicated tests for local artifact download, artifact expiry metadata, prune success and prune delete-failure behavior, Replicate artifact host/auth enforcement, and submission-race regression handling.
- Re-ran the security review after each runtime-affecting change and confirmed that no unresolved medium-severity findings remain in the artifact-retention scope; remaining issues are low severity and documented in `substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md`.

## Update: 2026-05-30 pricing support

### Summary of new work

Added explicit pricing support to the image-generation lifecycle. Finalized generations now persist price data in the database, expose it through the generation status endpoint, and include it in outbound client webhook payloads.

### Technical reasoning

The existing image-generation architecture already normalized request and result payloads per model driver, so pricing belonged in the same model-specific layer. The update introduced a dedicated `PriceData` DTO using integer micro-units to avoid fractional-cent drift, then added `calculatePrice()` and `getPrice()` to model drivers so future providers can prefer provider-reported prices while current Replicate-backed drivers use deterministic model formulas where known.

Price persistence was added to the `image_generation_requests` lifecycle row rather than being buried only inside `result_payload`, because cost is cross-cutting lifecycle metadata used by both API reads and outbound webhooks. `ResultFinalizer` writes those fields inside the same terminal-state transaction as the final payload, which keeps cost, status, and artifacts coherent under webhook/poll concurrency. A later correction also normalized fallback resolution tiers into the effective payload so cost calculations use the actual billed tier rather than the caller's unsupported requested tier.

### Impact assessment

Clients and downstream systems can now read cost directly from the status endpoint and webhook payload without reverse-engineering model settings or provider payloads. The micro-unit storage format preserves sub-cent values such as `$0.005000`, which several Replicate-backed models require.

Not every model has an exact authoritative runtime formula. In the current implementation, `qwen/qwen-image` intentionally returns no price because no trustworthy deterministic formula was available from the implementation context, while the other current drivers use researched per-model formulas. This means consumers must treat missing price as "unknown" rather than "free". The security review confirmed the fallback-tier omission bug was fixed, but it also continues to document low-severity residual risks outside the pricing diff: bearer-style public artifact links, pre-provider-ID callback-token binding, and outbound webhook egress hardening gaps.

### Validation steps

- Re-read `AbstractModelDriver`, `AbstractReplicateImageModelDriver`, all ten Replicate concrete drivers, `ResultFinalizer`, `OutboundWebhookPayloadFactory`, `ImageGenerationStatusResource`, and the new pricing migration after delegation.
- Verified representative unit coverage for per-model formulas, fractional values, actual output image count multiplication, `qwen/qwen-image` null pricing, webhook payload exposure, GET response exposure, and fallback-tier normalization.
- Re-ran the full test suite with Sail after the initial pricing change and again after the fallback-tier integrity fix; final verified result was `140 passed` and `425 assertions`.
- Re-ran the security review after the pricing implementation and after the fallback-tier correction. The latest review confirms the fallback omission issue is resolved and that no unresolved high or medium pricing-specific findings remain.

## Update: 2026-05-31 pricing refresh and input megapixels

### Summary of new work

Refreshed Replicate image-model pricing from current official internet sources, added the new `openai/gpt-image-2` Replicate model driver, and extended `black-forest-labs/flux-2-max` so input-image megapixels can be measured and billed for base64, data-URI, and safe remote URL inputs.

### Technical reasoning

The earlier pricing pass relied on a mix of historic formulas and manually researched estimates. This update switched the implementation baseline to current official Replicate-hosted billing data wherever present, including embedded per-output-image tiers on model pages and current OpenAI guidance for GPT image quality variants. That change required replacing the older aspect-ratio-sensitive `gpt-image-1.5` formula with Replicate’s quality-only pricing, updating `nano-banana-pro`, adding pricing for `qwen/qwen-image`, and introducing `openai/gpt-image-2` as a first-class Replicate model with its own schema and quality pricing.

The user also requested true input-megapixel support. For `flux-2-max`, this mattered because Replicate bills both a per-run base fee and per-megapixel charges for inputs and outputs. The final implementation now measures input megapixels before provider dispatch, persists the measured total into the normalized/effective request snapshot, and prices the terminal result from that persisted value rather than re-probing later. Safe HTTP/HTTPS image URLs are probed through a dedicated `RemoteImageProber`, while unmeasurable `flux-2-max` URLs are rejected before record creation so successful jobs no longer silently complete without a price. This preserves pricing integrity better than accepting the job and omitting cost later.

### Impact assessment

Replicate pricing is now closer to the provider’s live commercial surface, which improves downstream audit, quota, and customer-cost accuracy. The new `gpt-image-2` driver also expands the available official OpenAI-backed generation options inside the canonical image-generation API without changing the public lifecycle shape.

Only `flux-2-max` currently needs input-megapixel pre-measurement because it is the only current model in this repository whose Replicate billing rules charge separately for input megapixels. The shared DTO now supports persisted input-megapixel totals, so additional models can adopt the same pattern later if needed. One low-severity residual remains around the safety hardening of remote dimension probing itself: URL probing still relies on pre-request DNS checks without resolved-IP pinning and enforces its 2 MiB cap after the body is buffered.

### Validation steps

- Read the updated `ReplicateProviderDriver`, `GptImage15`, `GptImage2`, `NanoBananaPro`, `QwenImage`, `Flux2Max`, `ImageGenerationRequestData`, and new `RemoteImageProber` directly after delegation.
- Verified current public pricing evidence from official Replicate pages and OpenAI image-generation documentation before implementation, including embedded Replicate `billingConfig` data for `nano-banana-*`, `qwen-image`, `p-image`, `p-image-edit`, `seedream-5-lite`, `flux-kontext-max`, `flux-2-max`, `recraft-v4-pro`, `gpt-image-1.5`, and `gpt-image-2`.
- Re-ran the full Sail test suite after each major step; final verified result for this update path was `182 passed` and `521 assertions`.
- Re-ran the security review repeatedly during this pass. Medium pricing-integrity findings for fallback tiers and unmeasurable `flux-2-max` inputs were resolved. The latest review leaves only low residual issues, including the remote image probe hardening gap documented in `substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md`.

## Update: 2026-05-31 uploaded image ids and reuse flow

### Summary of new work

Added a new action-first upload endpoint at `POST /api/v1/images/uploads`, persisted uploaded image records with 24-hour expiry, expanded the canonical directive to allow `upload_id` input-image references, and taught the generation endpoint to reuse uploaded images by id without requiring the client to resend a public URL.

### Technical reasoning

The original canonical contract allowed only `url` and `base64` image sources, which forced clients to keep resending provider-reachable URLs or raw payloads even when the same image had already been uploaded to Envai. The new upload flow keeps the public contract provider-agnostic by adding `upload_id` as a canonical image-source type while resolving the referenced upload to transient file content only inside the application layer before provider dispatch. This preserves the directive requirement that model drivers remain free of upload-storage concerns.

The implementation follows existing repository patterns instead of storing opaque blobs directly in relational columns. Uploaded files live on the local disk, while the database stores ULID-backed metadata, expiry, and lookup state. The prune command was extended so expired uploads and generated artifacts share one retention mechanism. After verification and security review, the upload-id path was hardened further so generation request snapshots retain only the caller-supplied `upload_id` and related metadata, never raw uploaded bytes, and repeated upload ids now count toward an explicit 50 MiB aggregate safety budget before any file reads or provider submission occur.

### Impact assessment

Clients can now build a two-step workflow: upload once, then reference the returned id in later generation requests. This reduces repeated request payload size for normal callers and removes the need to maintain public source URLs on the client side. Internally, the change introduces a dedicated upload record lifecycle that remains separate from generation requests while integrating cleanly with the existing image-generation orchestration, validation, and pruning systems.

One low-severity access-design issue remains unresolved and is documented in `substrate/traces/reviews/2026-05-31-image-upload-security.md`: upload ids are still bearer references inside the current `local` and `testing` route gate because there is no owner or tenant scope yet. The feature should not be considered production-safe until authenticated ownership, quotas, and scoped lookups are added.

### Validation steps

- Read the final delegated changes directly in `app/Actions/v1/Image/Upload.php`, `app/Actions/v1/Image/Generate.php`, `app/Http/Requests/v1/Image/UploadRequest.php`, `app/Http/Requests/v1/Image/GenerateRequest.php`, `app/Models/ImageUploadRecord.php`, `app/Services/AI/Data/Requests/InputImageData.php`, `app/Services/AI/Data/Requests/ImageGenerationRequestData.php`, the new migration, the upload/generate/prune Pest tests, and the updated directives.
- Verified repository scope repeatedly with `git status --short` and `git diff --stat` after each delegated fix to catch unintended collateral changes and documentation inconsistencies.
- Ran `vendor/bin/sail artisan migrate --no-interaction`; verified result was `Nothing to migrate.` in the active environment after the new migration had already been applied.
- Re-ran formatting with `vendor/bin/sail bin pint --dirty --format agent`; final verified result was `passed`.
- Re-ran the full automated suite with `vendor/bin/sail artisan test --compact`; final verified result was `198 passed` and `592 assertions`.
- Ran the mandatory security review twice for this feature scope. The updated review file `substrate/traces/reviews/2026-05-31-image-upload-security.md` confirms the medium retention and aggregate-budget findings were resolved and documents one remaining low-severity ownership/auth gap.

## Update: 2026-06-01 queued webhook delivery and egress hardening

### Summary of new work

Fixed the runtime failure triggered by finalized image generations when the listener tried to call `DeliverImageGenerationWebhook::dispatch(...)` on a non-dispatchable job class. The same dispatchability gap also existed in `PollImageGenerationRequest`. After restoring normal Laravel job dispatch behavior, the outbound webhook delivery job was hardened further so the previously documented low-severity DNS/IP egress residual is closed in the reviewed path.

### Technical reasoning

The stack trace showed the immediate defect clearly: both queued job classes implemented `ShouldQueue` but omitted Laravel's `Dispatchable` trait, so static `::dispatch()` calls in `QueueImageGenerationWebhook` and `DispatchImageGenerationPolling` were invalid. The fix kept the call sites stable and applied the standard Laravel convention at the job classes themselves rather than rewriting multiple dispatch sites to alternate helpers.

Making the delivery job dispatchable also made the existing outbound webhook egress path genuinely reachable again from terminal image finalization events. Because the latest security review explicitly flagged that reachability, the job-level egress guard was upgraded in the same session: hostname resolution now fails closed when no usable IPs resolve, literal IPv4 and literal/bracketed IPv6 addresses flow through the same denylist logic, non-literal hosts are pinned with `CURLOPT_RESOLVE`, and IPv4-mapped IPv6 addresses are denied to prevent blind SSRF bypasses through dual-stack edge cases.

### Impact assessment

Finalized image generations can now enqueue webhook delivery jobs and polling jobs without crashing the request lifecycle, which unblocks the user-visible generation path that was failing at runtime. The fix also means queue-driven lifecycle paths once again behave as designed, including final outbound webhook delivery when a valid `webhook_url` is present.

Security posture improved at the same time. The focused review for this dispatch and delivery path now reports zero remaining findings in scope, and the updated foundation security review records that the outbound webhook egress residual is resolved in the reviewed job path. This does not clear unrelated low residuals elsewhere in the broader image-generation foundation review, such as callback-token binding before provider IDs and public artifact link semantics, but it does remove the specific webhook-delivery issue that became reachable after the dispatch repair.

### Validation steps

- Re-read `QueueImageGenerationWebhook`, both queued job classes, `ResultFinalizer`, `DispatchImageGenerationPolling`, `AppServiceProvider`, and the related job/listener tests directly after each delegated change.
- Re-ran `vendor/bin/sail bin pint --dirty --format agent` and `vendor/bin/sail artisan test --compact` after the dispatchability fix and again after the webhook egress hardening; final verified result for this update path was `280 passed` and `801 assertions`.
- Added focused unit coverage for listener-driven webhook job dispatch, polling job dispatchability, unresolved DNS rejection, literal private IPv4 rejection, bracketed private IPv6 rejection, mapped IPv6 rejection, resolver behavior, and literal-host classification in `DeliverImageGenerationWebhook`.
- Re-ran `security-review-specialist` until the focused webhook dispatch and outbound-delivery scope reported zero remaining findings, then read the updated `substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md` directly to confirm the final status.
