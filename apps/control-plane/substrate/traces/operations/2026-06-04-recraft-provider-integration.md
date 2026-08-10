---
status: completed
created_at: 2026-06-04
updated_at: 2026-06-05
files_edited:
  - .env.example
  - app/Providers/AiServiceProvider.php
  - app/Http/Requests/v1/Image/GenerateRequest.php
  - app/Jobs/AI/SubmitSynchronousImageGeneration.php
  - app/Services/AI/Base/AbstractImageModelDriver.php
  - app/Services/AI/Helpers/BinaryImageConverter.php
  - app/Services/AI/Data/Responses/StoredArtifactData.php
  - app/Services/AI/Lifecycle/ArtifactStorageService.php
  - app/Services/AI/Lifecycle/ResultFinalizer.php
  - app/Services/AI/Recraft/RecraftProviderDriver.php
  - app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php
  - app/Services/AI/Recraft/Images/RecraftV41.php
  - app/Services/AI/Recraft/Images/RecraftV41Vector.php
  - app/Services/AI/Recraft/Images/RecraftV41Pro.php
  - app/Services/AI/Recraft/Images/RecraftV41ProVector.php
  - app/Services/AI/Recraft/Images/RecraftV41Utility.php
  - app/Services/AI/Recraft/Images/RecraftV41UtilityVector.php
  - app/Services/AI/Recraft/Images/RecraftV41UtilityPro.php
  - app/Services/AI/Recraft/Images/RecraftV41UtilityProVector.php
  - app/Services/AI/Recraft/Images/RecraftV4.php
  - app/Services/AI/Recraft/Images/RecraftV4Vector.php
  - app/Services/AI/Recraft/Images/RecraftV4Pro.php
  - app/Services/AI/Recraft/Images/RecraftV4ProVector.php
  - app/Services/AI/Recraft/Images/RecraftV3.php
  - app/Services/AI/Recraft/Images/RecraftV3Vector.php
  - app/Services/AI/Recraft/Images/RecraftV2.php
  - app/Services/AI/Recraft/Images/RecraftV2Vector.php
  - app/Actions/v1/Artifact/Download.php
  - bootstrap/app.php
  - config/services.php
  - routes/api.php
  - tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php
  - tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Artifact/DownloadActionTest.php
  - tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php
  - tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php
rationale:
  - Add the mandatory first-party `recraft` image provider with the full officially documented generation model roster and published pricing.
  - Preserve the existing canonical generation route and provider-driver architecture while letting Recraft coexist with the existing Replicate-backed Recraft V4 Pro alias.
  - Support Recraft vector outputs safely by moving SVG artifacts off the public disk path and adding bounded inline-output handling.
  - Remove undocumented default generation settings from direct Recraft text-to-image payloads and reject list-shaped `controls` locally so V4 and V4.1 requests fail closed before upstream 400 validation errors.
  - Allow the canonical `format` field to accept `svg` only for SVG-capable vector models while keeping non-SVG-capable models on the existing validation path.
  - Surface queued pre-submit Recraft validation failures as explicit provider validation errors instead of collapsing them into `internal_rehydration_error`, and document the need to restart long-lived queue workers after runtime code changes.
  - Correct Recraft Pro and Utility Pro size-family mapping so V4.1 Pro Vector and related models stop sending unsupported 1MP sizes upstream, while keeping raw provider error bodies stored only in internal provider-event rows.
  - Switch SVG artifact download signatures to relative validation so signed URLs survive ngrok and proxy host or scheme differences without weakening path or expiry checks.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/traces/status/2026-06-04-recraft-integration-workspace-state.md
  - substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md
  - substrate/traces/operations/2026-06-01-fastest-provider-router.md
  - substrate/traces/operations/2026-06-02-openai-direct-image-provider.md
  - substrate/traces/operations/2026-06-03-black-forest-labs-provider-integration.md
  - substrate/traces/reviews/2026-06-03-image-model-catalog-security.md
  - substrate/traces/reviews/2026-06-04-recraft-provider-security.md
  - https://www.recraft.ai/docs/api-reference/getting-started
  - https://www.recraft.ai/docs/api-reference/endpoints
  - https://www.recraft.ai/docs/api-reference/pricing
  - https://www.recraft.ai/docs/api-reference/examples
  - https://www.recraft.ai/docs/api-reference/appendix
  - https://www.recraft.ai/docs/api-reference/styles
  - https://external.api.recraft.ai/doc/#/
---

# Summary of changes

Added a first-party `recraft` provider under the existing AI provider architecture, covering all 16 officially documented Recraft generation models, their published per-image pricing, and catalog exposure. The work also added a Recraft-specific secure delivery path for SVG artifacts and bounded inline `b64_json` handling so vector outputs do not reuse the unsafe public-disk raster path.

# Technical reasoning

Repository directives require new providers to integrate through dedicated provider-driver and model-driver classes without changing the canonical image-generation API. Recraft therefore landed as a real provider subtree under `App\Services\AI\Recraft`, with one concrete model-driver class per documented generation model and shared canonical routing through `ProviderRegistry` and the existing queue-backed synchronous submission seam.

The official Recraft docs expose a direct synchronous generation API with raster and vector variants, a fixed public model roster, and explicit per-image pricing tiers. That maps cleanly to the repository's existing first-party provider pattern used for direct OpenAI, while still allowing one canonical alias (`recraft-ai/recraft-v4-pro`) to coexist across both the new `recraft` provider and the pre-existing Replicate-backed driver.

Security remediation required extra work beyond the initial provider onboarding. Recraft vector generation can return SVG artifacts, and the existing artifact path assumed public-disk raster delivery. To avoid same-origin public SVG exposure, SVG artifacts are now stored on the local disk and exposed through a signed attachment-download route with restrictive response headers. Recraft inline `b64_json` outputs also gained pre-decode and aggregate size caps so malformed or oversized provider responses fail safely before artifact persistence.

# Impact assessment

Clients can now target first-party Recraft directly with `providers: ["recraft"]` while keeping the existing canonical generation route and catalog endpoint. The model catalog now exposes the Recraft roster and pricing alongside the already integrated providers, and shared canonical aliases can continue to route across multiple providers when applicable.

The new SVG delivery path slightly expands the application surface by adding a signed artifact-download route, but it does so to close a security gap introduced by vector outputs rather than to widen the public API. Raster artifact behavior remains unchanged, while vector artifacts now use a safer delivery mechanism that is compatible with the current local/testing phase.

This work also improves future provider onboarding by proving that the current architecture can support mixed raster and vector outputs, provider-specific secure artifact delivery, and official pricing metadata without adding new dependencies or changing the canonical request contract.

# Validation steps

- Read and cross-checked the repository rules, all relevant provider and image directives, the dirty-tree baseline status record, existing provider integration operations, and the current catalog security review before delegating implementation.
- Verified official Recraft facts against the current docs and Swagger references for authentication, generation model roster, pricing, parameter compatibility, signed image-host behavior, and vector versus raster distinctions.
- Re-read the resulting Recraft provider, model-driver, helper, artifact-delivery, config, route, and test files directly after delegated changes.
- Ran `vendor/bin/sail up -d && vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php`; verified `124 passed` and `493 assertions`.
- Ran `vendor/bin/sail up -d && vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php tests/Feature/Http/Actions/v1/Artifact/DownloadActionTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php`; verified `139 passed` and `539 assertions`.
- Ran the mandatory security gate on the Recraft scope, read `substrate/traces/reviews/2026-06-04-recraft-provider-security.md`, delegated remediations for the SVG artifact exposure and inline-output size-cap findings, then re-ran the security review and confirmed the re-review reported both prior findings resolved with no review-file update required.

## Update: 2026-06-05 Recraft payload default cleanup

### Summary of new work

Removed undocumented default Recraft generation settings from the shared Recraft model-driver schema, changed `controls` to an omitted-by-default optional object, rejected list-shaped `controls` values before transport, and added regression coverage for the `recraft-ai/recraft-v4` payload shape that was failing with provider-side 400 responses.

### Technical reasoning

Current failure data showed direct Recraft V4 requests being normalized with default payload fields such as `creativity`, `random_seed`, `block_nsfw`, and `upscale`, plus list-shaped `controls` defaults, even though the official 2026 Recraft generation docs only document `prompt`, `n`, `model`, `size`, `response_format`, `controls`, and the V2 or V3-only style fields. That mismatch forced provider-side validation failures instead of deterministic local validation. The fix keeps the existing canonical request surface stable while narrowing Recraft model settings to the documented subset and rejecting malformed `controls` locally.

### Impact assessment

- Recraft V4 and V4.1 raster requests no longer send undocumented default settings upstream.
- Explicit `controls` values must now be associative arrays, so invalid list-shaped payloads fail locally instead of producing provider-side 400 errors.
- The image-model catalog no longer advertises removed Recraft-only settings that were not actually supported by the upstream API.
- BytePlus `ModelNotOpen` and Fal 401 issues observed in the same debugging session remained operational or account-level issues; no code change was required for those providers in this update.

### Validation steps

- Re-read `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php`, `tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php`, `tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php`, and `tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php` after delegated changes.
- Reviewed the focused git diff to confirm only the intended Recraft runtime and test files changed.
- Ran `vendor/bin/sail up -d && vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php`; verified `142 passed` and `570 assertions`.
- Ran the mandatory focused security gate on the modified Recraft files; the reviewer reported no findings and created no new review file under `substrate/traces/reviews/`.

## Update: 2026-06-05 Explicit SVG format support for Recraft vector models

### Summary of new work

Extended the public image-generation request validation so `format: svg` is accepted, then added a shared model-level SVG capability gate so only SVG-capable models can use it. Recraft vector models now accept explicit `svg`, while Recraft raster and all other non-SVG-capable models continue to reject it with validation-style failures after model resolution.

### Technical reasoning

The failing request for `recraft-ai/recraft-v4.1-pro-vector` never reached provider dispatch because the Form Request rejected `svg` before the model layer could decide whether that format was valid. A global allowlist change alone would have been unsafe because several non-vector providers and raster models already declare `format` support and would have started forwarding `svg` upstream incorrectly. The fix therefore split the problem in two parts: broaden HTTP syntax validation to include `svg`, then centralize a post-resolution SVG capability check in `AbstractImageModelDriver` with a Recraft override that enables it only for vector models.

### Impact assessment

- Recraft vector requests can now send `format: svg` explicitly without hitting top-level validation errors.
- Recraft raster requests now fail locally when `svg` is requested instead of silently accepting a mismatched format.
- Other providers inherit the shared SVG gate and keep rejecting `svg` unless they later opt in explicitly.
- The public canonical image contract is effectively expanded for svg-capable models, but the value remains blocked for the rest of the current provider roster.

### Validation steps

- Re-read `app/Http/Requests/v1/Image/GenerateRequest.php`, `app/Services/AI/Base/AbstractImageModelDriver.php`, `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php`, `tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php`, and `tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php` after delegated changes.
- Reviewed the focused diff to confirm the update removed the temporary debug log and touched only the intended Recraft plus shared validation files.
- Ran `vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php`; verified `150 passed` and `585 assertions`.

## Update: 2026-06-05 Queued SVG submission error classification

### Summary of new work

Verified that Recraft vector `format: svg` works in the current code path, then hardened queued synchronous submission so model-level validation failures raised before provider dispatch are no longer reported as generic `internal_rehydration_error`. Added queued-job regression tests for both the failing raster-svg path and the successful vector-svg path.

### Technical reasoning

The user-visible `internal_rehydration_error` appeared during the queued submission job, not during HTTP request validation. Source review showed the job wrapped DTO rebuild, model normalization, and provider payload building in one broad `catch (Throwable)` block, so any local `ProviderResponseException` thrown before the external HTTP call was collapsed into a misleading generic failure. That made stale queue-worker code and genuine pre-submit validation errors indistinguishable. The fix adds a dedicated `ProviderResponseException` branch in `SubmitSynchronousImageGeneration` and emits a stable `provider_validation_error` with whitelisted metadata instead.

### Impact assessment

- Queued pre-submit validation failures now return actionable validation-style errors instead of opaque internal rehydration failures.
- Recraft raster `format: svg` failures remain blocked before transport and are now easier to diagnose from the stored error payload.
- Recraft vector `format: svg` is covered in the queued job path, not just in request-time normalization tests.
- Long-lived `queue:work` processes still require an operational restart after runtime code changes; stale workers can continue running pre-fix class definitions until restarted.

### Validation steps

- Re-read `app/Jobs/AI/SubmitSynchronousImageGeneration.php` and `tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php` after delegated changes.
- Ran `vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php`; verified `166 passed` and `646 assertions`.
- Ran the mandatory focused security gate on the queued-svg delta; the reviewer reported no findings and created no new review file under `substrate/traces/reviews/`.

## Update: 2026-06-05 Recraft Pro size-family correction and DB evidence

### Summary of new work

Traced the remaining `provider_400` on `recraft-ai/recraft-v4.1-pro-vector` to the shared Recraft aspect-to-size map, which was still sending 1MP dimensions such as `1024x1024` to Pro-family models. Added a Pro size family for Recraft Pro and Utility Pro drivers, and verified from the live database that upstream error bodies were already being persisted internally in `image_generation_provider_events.payload.raw_response`.

### Technical reasoning

Live request evidence showed a failed request row whose effective payload contained `format=svg`, while the matching provider-event row stored the raw upstream message `Recraft V4.1 Pro Vector doesn't support 1024x1024 image size`. That proved the remaining failure was unrelated to SVG acceptance and instead came from incorrect size normalization. Official 2026 Recraft documentation splits V4.1 into a standard 1MP family and a Pro 4MP family, with `1:1 => 2048x2048` and `16:9 => 2688x1536` for the Pro branch. The fix keeps the current architecture intact by making Recraft size resolution family-aware inside the shared model driver and opting in only the Pro and Utility Pro concrete drivers.

The same live DB inspection also confirmed that submit-time Recraft 400 bodies are already stored in the provider-event audit table, not in public request or attempt `error_payload` rows. That storage location preserves internal debugging capability without re-exposing raw upstream text through status resources or outbound webhooks.

### Impact assessment

- Recraft Pro and Utility Pro raster/vector models now use the correct higher-resolution size family when aspect ratios are normalized locally.
- The current `provider_400` for `recraft-ai/recraft-v4.1-pro-vector` should stop once long-lived queue workers are restarted onto the updated code.
- Internal debugging remains possible through `image_generation_provider_events.payload.raw_response`, while public-facing failure payloads stay sanitized.
- `queue:work` daemons still require operational restart after runtime code changes because they retain loaded class definitions in memory.

### Validation steps

- Queried the live development database and verified the failing Recraft request `igr_01KTBJBP38W8316YK2B0YWFNF1` plus its provider event `ipe_01KTBJBPV2F0E1HDB6KS0S0037`, which stored `raw_response.code=invalid_request_parameter` and `raw_response.message=Recraft V4.1 Pro Vector doesn't support 1024x1024 image size`.
- Re-read `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php`, the six Pro-family Recraft model-driver classes, and the updated Recraft provider tests after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php`; verified `169 passed` and `654 assertions`.
- Ran the mandatory focused security gate on the size-family delta; the reviewer reported no findings and created no new review file under `substrate/traces/reviews/`.

## Update: 2026-06-05 Relative signed SVG artifact downloads

### Summary of new work

Fixed the SVG artifact download signature failure by switching artifact signing and validation from absolute URLs to relative signed URLs. Added regression coverage proving the signed artifact route still works when the request host differs from the host used during signature generation, and added a real DB-level regression test showing Recraft submit failures persist the raw upstream body in provider-event rows.

### Technical reasoning

The failing artifact URL already contained a correct `path`, `expires`, and `signature`, but Laravel was validating it with the absolute request URL, which includes scheme and host. Under ngrok or reverse proxies, the incoming host or scheme can differ from the root URL used when the queue worker generated the signature, so the hash comparison fails even though the path and query string are intact. Laravel 12 supports relative signed URLs via `absolute: false` and `signed:relative`, which preserves tamper protection and expiry checks while removing host and scheme from the signature input.

The follow-up DB-persistence check was also tightened. The runtime already stored raw Recraft submit-failure bodies under `image_generation_provider_events.payload.raw_response`, but the previous regression only asserted exception metadata before event persistence. The new test now verifies the provider-event row itself.

### Impact assessment

- Signed SVG download URLs now survive ngrok and proxy host or scheme differences without disabling signature validation.
- Existing protections remain intact: tampered signatures still fail, the path whitelist still blocks traversal, and expiry enforcement still applies.
- Recraft provider failure bodies remain stored only in internal provider-event audit rows, not in public-facing request or attempt error payloads.
- SVG download URLs returned by the API are now relative paths rather than absolute URLs, so API clients must resolve them against the API origin they are already using.

### Validation steps

- Re-read `routes/api.php`, `app/Services/AI/Lifecycle/ArtifactStorageService.php`, `tests/Feature/Http/Actions/v1/Artifact/DownloadActionTest.php`, and the updated provider-event regression in `tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php` after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact --filter="DownloadActionTest\|Recraft"`; verified `129 passed` and `383 assertions`.
- Ran the mandatory focused security gate on the relative-signature delta; the reviewer reported no findings and created no new review file under `substrate/traces/reviews/`.
