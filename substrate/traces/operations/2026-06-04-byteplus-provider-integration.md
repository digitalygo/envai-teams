---
status: completed
created_at: 2026-06-04
files_edited:
  - .env.example
  - app/Jobs/AI/SubmitSynchronousImageGeneration.php
  - app/Providers/AiServiceProvider.php
  - app/Services/AI/BytePlus/BytePlusProviderDriver.php
  - app/Services/AI/BytePlus/Images/AbstractBytePlusImageModelDriver.php
  - app/Services/AI/BytePlus/Images/Seedream40.php
  - app/Services/AI/BytePlus/Images/Seedream45.php
  - app/Services/AI/BytePlus/Images/Seedream50Lite.php
  - compose.yaml
  - config/services.php
  - substrate/traces/reviews/2026-06-04-byteplus-provider-security.md
  - substrate/traces/status/2026-06-04-byteplus-integration-workspace-state.md
  - tests/Feature/Http/Actions/v1/Image/BytePlusGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php
  - tests/Unit/Services/AI/BytePlus/BytePlusProviderDriverTest.php
rationale:
  - Add the mandatory first-party `byteplus` image provider with the complete Seedream 4.0–5.0 tutorial roster and published per-image pricing from the official ModelArk documentation.
  - Preserve the existing canonical image-generation endpoint and synchronous-provider lifecycle seam while exposing BytePlus through the provider registry, model catalog, and focused test coverage.
  - Use inline `b64_json` output handling to avoid expiring download URLs and to keep BytePlus artifact handling inside the same bounded, provider-normalized result pipeline used by other direct providers.
  - Close the focused BytePlus security findings before treating the provider integration as complete.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/traces/status/2026-06-04-byteplus-integration-workspace-state.md
  - substrate/traces/reviews/2026-06-04-byteplus-provider-security.md
  - https://docs.byteplus.com/en/docs/ModelArk/1824121
  - https://docs.byteplus.com/en/docs/ModelArk/1544106
  - https://docs.byteplus.com/en/docs/ModelArk/1541523
  - https://docs.byteplus.com/en/docs/ModelArk/1330310
---

# Summary of changes

Added a first-party `byteplus` provider under the existing AI provider architecture for the three Seedream models documented on the official Seedream 4.0–5.0 tutorial page: Seedream 5.0 Lite, Seedream 4.5, and Seedream 4.0. The integration registers the provider in the shared registry, exposes its models and pricing in the existing catalog endpoint, maps canonical requests into the ModelArk image-generation API, adds BytePlus-specific unit and feature coverage, and closes the focused security findings raised during review.

# Technical reasoning

Repository directives require every mandatory provider to integrate through a dedicated provider driver plus concrete model drivers instead of through route-specific logic or catalog-only rows. BytePlus therefore landed as a real provider subtree under `App\Services\AI\BytePlus`, with one concrete model driver per official tutorial model and registry-backed routing through the existing synchronous-provider seam already used by other first-party image providers.

The official ModelArk image-generation API for these Seedream models is synchronous and supports `response_format` values `url` and `b64_json`. The implementation intentionally standardizes on `b64_json` for BytePlus so Envai does not depend on expiring 24-hour artifact URLs or on unverified BytePlus asset hosts during result finalization. That decision aligns with the repository's existing bounded inline-output handling patterns and made it possible to keep BytePlus within a tightly controlled post-response normalization path.

Canonical naming was also an explicit design choice. The existing working tree already contains a Replicate-backed Seedream 5 Lite model under a different canonical family. To avoid ambiguity in the in-progress model catalog aggregation and settings-merge behavior, the direct BytePlus models were exposed as distinct `seedream/*` canonical aliases instead of reusing the Replicate-backed `bytedance/seedream-5-lite` alias.

Security remediation required two extra passes. First, BytePlus success normalization stopped accepting provider-returned URL fallbacks once the provider was already requesting `b64_json`, eliminating an authenticated arbitrary-download path. Second, BytePlus submit-ack event recording was adjusted so preserved raw inline image blobs never reach the generic event recorder before model-level size-cap enforcement runs.

# Impact assessment

Clients can now target BytePlus directly with `providers: ["byteplus"]` while continuing to use the same canonical `POST /api/v1/images/generations` contract. The image model catalog now advertises the Seedream 5.0 Lite, 4.5, and 4.0 models with their published flat per-image pricing and BytePlus-specific model settings, without changing the public endpoint shape.

The integration also extends the repository's first-party provider baseline. BytePlus now serves as another verified example of a synchronous provider that returns inline artifacts, needs per-model size and settings validation, and must still respect the shared request contract, routing, lifecycle, and security-review gates. The final security review reports no remaining BytePlus findings in scope.

# Validation steps

- Read and cross-checked the repository rules, relevant directives, current provider architecture files, the dirty-tree baseline status record, and the official BytePlus ModelArk tutorial, pricing, API-reference, and model-list pages before and during delegation.
- Re-read the resulting BytePlus provider, model-driver, config, synchronous-job, feature-test, unit-test, status, and review files directly after delegated changes.
- Verified official BytePlus facts against the live docs rendered in-browser, including the three-model tutorial roster, region base URLs, request fields, batch-generation limits, `response_format` behavior, and published per-image pricing.
- Ran `vendor/bin/sail up -d && vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact tests/Unit/Services/AI/BytePlus tests/Feature/Http/Actions/v1/Image/BytePlusGenerateActionTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php`; verified `129 passed` and `487 assertions`.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php tests/Unit/Services/AI/Recraft tests/Unit/Services/AI/BlackForestLabs`; verified `203 passed` and `686 assertions` with no regression in adjacent provider coverage.
- Ran the mandatory security gate repeatedly on the BytePlus scope, read `substrate/traces/reviews/2026-06-04-byteplus-provider-security.md` after each pass, delegated remediations for the authenticated URL fallback and submit-ack pre-cap decode findings, then re-ran the focused security review and confirmed the final re-review reported no open BytePlus findings.
