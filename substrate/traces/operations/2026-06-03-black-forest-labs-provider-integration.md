---
status: completed
created_at: 2026-06-03
files_edited:
  - .env.example
  - app/Actions/v1/Image/Generate.php
  - app/Jobs/AI/SubmitSynchronousImageGeneration.php
  - app/Providers/AiServiceProvider.php
  - app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php
  - app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php
  - app/Services/AI/BlackForestLabs/Images/Flux2Flex.php
  - app/Services/AI/BlackForestLabs/Images/Flux2Klein4b.php
  - app/Services/AI/BlackForestLabs/Images/Flux2Klein9b.php
  - app/Services/AI/BlackForestLabs/Images/Flux2Max.php
  - app/Services/AI/BlackForestLabs/Images/Flux2Pro.php
  - app/Services/AI/BlackForestLabs/Images/FluxEraseV1.php
  - app/Services/AI/BlackForestLabs/Images/FluxOutpaintingV1.php
  - app/Services/AI/BlackForestLabs/Images/FluxPro10Fill.php
  - app/Services/AI/BlackForestLabs/Images/FluxVtoV1.php
  - app/Services/AI/Lifecycle/FallbackOrchestrator.php
  - app/Services/AI/Lifecycle/ResultFinalizer.php
  - compose.yaml
  - config/services.php
  - substrate/traces/reviews/2026-06-03-black-forest-labs-provider-security.md
  - substrate/traces/status/2026-06-03-black-forest-labs-pricing-workspace-state.md
  - tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php
  - tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php
rationale:
  - Add the mandatory first-party `black-forest-labs` image provider while preserving the existing canonical image-generation contract.
  - Expose official Black Forest Labs FLUX.2 and FLUX Tools pricing through real model-driver metadata instead of catalog-only stubs.
  - Keep asynchronous BFL submission inside the current provider-driver, polling, webhook, and result-finalization architecture.
  - Close the focused low-severity security findings found during review before treating the provider integration as complete.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/traces/status/2026-06-03-black-forest-labs-pricing-workspace-state.md
  - substrate/traces/reviews/2026-06-03-black-forest-labs-provider-security.md
  - https://bfl.ai/pricing?category=flux.2
  - https://bfl.ai/pricing?category=flux+tools
  - https://docs.bfl.ml/quick_start/generating_images
  - https://docs.bfl.ml/flux_2/flux2_text_to_image
  - https://docs.bfl.ml/api_integration/integration_guidelines
  - https://docs.bfl.ml/release-notes
  - https://api.bfl.ai/openapi.json
---

# Summary of changes

Added a direct `black-forest-labs` provider with concrete model drivers for the FLUX.2 roster and the FLUX Tools models surfaced by the official pricing pages, wired its credentials into the existing Sail and Laravel config, and extended the image model catalog so BFL pricing and settings metadata are exposed through the existing endpoint. The work also added focused BFL tests and iteratively fixed the provider's webhook, pricing, and lifecycle handling until the final security re-review reported no remaining vulnerabilities in scope.

# Technical reasoning

The repository directives require mandatory providers to integrate through the class-based provider-driver and model-driver architecture instead of through ad hoc catalog rows or route-specific exceptions. Black Forest Labs therefore had to land as a real provider driver plus concrete model drivers under `App\Services\AI\BlackForestLabs`, with pricing modeled through `catalogPricingSchema()` and runtime pricing resolved from submission metadata or deterministic fallback calculations.

The official BFL surface is asynchronous: submit returns an id and polling URL, while webhooks are optional and signed with a shared secret. That aligned with the repository's existing async provider patterns more closely than the synchronous OpenAI and Vertex paths, but the code still had to account for BFL returning immediate `Ready` states. During verification and security review, the first implementation was tightened so malformed `Ready` payloads without valid BFL output URLs no longer finalize requests, callback-token rebinding was removed from BFL webhook handling, and all BFL finalization paths now require terminal interpreted lifecycle state before dispatching completion events.

Pricing also required a second pass. The official pricing pages differentiate first output megapixel, additional output megapixels, and input/reference megapixels for several models, and they expose separate fast and high price modes for outpainting. The final model-driver pricing and catalog metadata now reflect those published semantics instead of collapsing them into misleading flat prices.

# Impact assessment

Clients can now route canonical image requests to first-party BFL by using `providers: ["black-forest-labs"]`, while the existing catalog endpoint surfaces BFL-only models alongside shared canonical aliases such as `flux/flux-2-max` and `flux/flux-2-pro`. The Compose and Laravel config updates make the provider available to the web, queue-worker, and scheduler containers without introducing undocumented secrets handling.

The integration also improves future provider work. The BFL model-driver layer now serves as a reference for combining official pricing-page metadata, OpenAPI-derived setting schemas, signed webhooks, poll-based reconciliation, and artifact-host validation in a single provider family. The focused tests and updated security review give future agents a verified baseline for extending or revising BFL behavior.

# Validation steps

- Read and verified the provider and image directives, repository contribution rules, current provider architecture files, the dirty-tree baseline status record, and the official BFL pricing and API docs before delegating implementation.
- Re-read the resulting BFL provider, model-driver, lifecycle, config, and test files directly after delegated changes.
- Verified official BFL facts against `https://bfl.ai/pricing?category=flux.2`, `https://bfl.ai/pricing?category=flux+tools`, `https://docs.bfl.ml/quick_start/generating_images`, `https://docs.bfl.ml/flux_2/flux2_text_to_image`, `https://docs.bfl.ml/api_integration/integration_guidelines`, `https://docs.bfl.ml/release-notes`, and `https://api.bfl.ai/openapi.json`.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan migrate:fresh --force && vendor/bin/sail artisan test --compact tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php && vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php && vendor/bin/sail artisan test --compact tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php`; verified all three sequential test runs passed after the clean migration reset.
- Ran `vendor/bin/sail artisan migrate:fresh --force && vendor/bin/sail artisan test --compact tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php tests/Unit/Services/AI/Lifecycle/ResultFinalizerTest.php`; verified `253 passed` and `861 assertions`.
- Ran the mandatory security gate multiple times and read the evolving review file `substrate/traces/reviews/2026-06-03-black-forest-labs-provider-security.md` after each pass. The final re-review update reports no remaining vulnerabilities in scope.
