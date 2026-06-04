---
status: completed
created_at: 2026-06-04
files_edited:
  - .env.example
  - app/Providers/AiServiceProvider.php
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
rationale:
  - Add the mandatory first-party `recraft` image provider with the full officially documented generation model roster and published pricing.
  - Preserve the existing canonical generation route and provider-driver architecture while letting Recraft coexist with the existing Replicate-backed Recraft V4 Pro alias.
  - Support Recraft vector outputs safely by moving SVG artifacts off the public disk path and adding bounded inline-output handling.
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
