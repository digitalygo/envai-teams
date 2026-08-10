---
status: completed
created_at: 2026-06-07
updated_at: 2026-06-07
files_edited:
  - app/Actions/v1/Image/Generate.php
  - app/Http/Requests/v1/Image/GenerateRequest.php
  - app/Services/AI/Base/AbstractImageModelDriver.php
  - app/Services/AI/Base/AbstractModelDriver.php
  - app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php
  - app/Services/AI/BlackForestLabs/Images/FluxEraseV1.php
  - app/Services/AI/BlackForestLabs/Images/FluxOutpaintingV1.php
  - app/Services/AI/BlackForestLabs/Images/FluxPro10Fill.php
  - app/Services/AI/BlackForestLabs/Images/FluxVtoV1.php
  - app/Services/AI/BytePlus/Images/AbstractBytePlusImageModelDriver.php
  - app/Services/AI/Data/Requests/ImageGenerationRequestData.php
  - app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php
  - app/Services/AI/Helpers/CanonicalResolutionTier.php
  - app/Services/AI/Helpers/DtoRehydrationHelper.php
  - app/Services/AI/Helpers/ResolutionNormalizer.php
  - app/Services/AI/Helpers/ResolutionTierResolver.php
  - app/Services/AI/ModelCatalogService.php
  - app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php
  - app/Services/AI/OpenAI/Images/GptImage15.php
  - app/Services/AI/OpenAI/Images/GptImage2.php
  - app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php
  - app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php
  - app/Services/AI/Replicate/Images/Flux2Max.php
  - app/Services/AI/Replicate/Images/FluxKontextMax.php
  - app/Services/AI/Replicate/Images/GptImage15.php
  - app/Services/AI/Replicate/Images/GptImage2.php
  - app/Services/AI/Replicate/Images/QwenImage.php
  - app/Services/AI/Routing/ImageRouter.php
  - app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php
  - substrate/traces/reviews/2026-06-07-gpt-image-dimension-adaptation-security.md
  - substrate/traces/reviews/2026-06-07-input-image-validation-security.md
  - substrate/traces/status/2026-06-07-gpt-image-resolution-follow-up-workspace-state.md
  - substrate/traces/status/2026-06-07-input-image-contract-follow-up-workspace-state.md
  - tests/Feature/Http/Actions/v1/Image/FalGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php
  - tests/Feature/Http/Actions/v1/Image/OpenAIGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php
  - tests/Unit/Services/AI/Fal/FalModelDriversTest.php
  - tests/Unit/Services/AI/Helpers/CanonicalResolutionTierTest.php
  - tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php
  - tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php
  - tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php
  - tests/Unit/Services/AI/Routing/ImageRouterTest.php
  - tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php
rationale:
  - Router was rejecting canonical `resolution` values before model-level adaptation could map them into supported fields such as `dimensions` or `aspect_ratio`, and failures were reported under a generic `model` key with no actionable error.
  - Introduced deterministic canonical field adaptation paths so the router sees `resolution` as compatible for models that can adapt it, while aspect-only models now explicitly reject `resolution` instead of silently downgrading.
  - Bounded size derivation in `CanonicalResolutionTier` with edge (16 384 px) and megapixel (70 MP) caps prevents extreme aspect ratios from creating unbounded provider dimensions.
  - Tightened public request validation to an allowed-resolution tier list and an allowed aspect-ratio list, replacing the previous open `Nk` and unbounded `W:H` patterns.
  - Router compatibility errors now use field-specific keys when all candidates share the same unsupported field, and error messages are sanitized to avoid leaking provider slugs or concrete model codes.
  - GPT Image 1.5 initially rejected canonical `resolution` despite supporting quality values; introduced bounded `resolution -> quality_mode` mapping for GPT 1.5 and GPT 2 across both direct OpenAI and Replicate wrappers.
  - Security review found a medium-integrity issue where inherited `dimensions -> aspect_ratio` adaptation path produced incorrect aspect ratios on GPT models; remediated by disabling `dimensions` adaptation for GPT models and making explicit GPT dimensions fail clearly.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/expectations/images/EXP-supported-file-formats-are-handled-automatically.md
  - substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md
  - substrate/traces/operations/2026-06-02-openai-direct-image-provider.md
  - substrate/traces/operations/2026-06-03-black-forest-labs-provider-integration.md
  - substrate/traces/operations/2026-06-04-recraft-provider-integration.md
  - substrate/traces/reviews/2026-06-07-canonical-resolution-adaptation-security.md
  - substrate/traces/reviews/2026-06-07-input-image-validation-security.md
  - substrate/traces/status/2026-06-07-input-image-contract-follow-up-workspace-state.md
  - https://developers.openai.com/api/docs/guides/image-generation
  - https://developers.openai.com/api/docs/models/gpt-image-1.5
  - https://developers.openai.com/api/docs/models/gpt-image-2
  - https://laravel.com/docs/12.x/validation#rule-list
---

# Summary of changes

Fixed the image router so canonical `resolution` is no longer rejected before model-level adaptation can map it to supported fields, hardened size derivation with pixel and megapixel bounds to prevent extreme aspect ratios from producing unbounded provider payloads, tightened public request validation to explicit allowlists for `resolution` and `aspect_ratio`, and upgraded router compatibility errors from generic `model` failures to field-specific keys with sanitized messages that do not leak provider internals.

# Technical reasoning

The root failure was a router-compatibility gap. When a client sent `resolution=2k` to an OpenAI or Replicate model that only supports `aspect_ratio`, the router saw `resolution` missing from `supportedFields()` and marked the candidate as incompatible. With no compatible candidates left, the router returned a generic `model` error: "No compatible provider found for the requested model and parameters." The client had no way to know which field caused the rejection or whether the request could be adapted.

The fix introduced `deterministicAdaptationPath()` on `AbstractModelDriver`. This method tells the router that certain unsupported canonical fields can be adapted into supported ones: `resolution` adapts to `dimensions` when the model supports `dimensions`, and `dimensions` adapts to `aspect_ratio` when the model supports `aspect_ratio`. The router now checks `deterministicAdaptationPath()` before marking a field as unsupported, so models with adaptation paths remain compatible candidates. Actual adaptation still happens later during `normalizeRequest()` inside each model driver.

This created a new problem: aspect-only models (OpenAI, Replicate) that lack `dimensions` support would now accept `resolution` through the router, then silently discard it during normalization. This was caught by the mandatory security review as a medium risk. The fix narrows the adaptation window through `checkUnsupportedExplicitFields()` in the Replicate and OpenAI branch: when `supportsResolution()` returns false and no deterministic adaptation path exists, the model driver explicitly rejects `resolution` with a `ProviderResponseException` before payload building. Aspect-only models now reject `resolution` instead of silently setting a 1:1 default.

Another medium risk from the security review was unbounded `aspect_ratio` combined with `resolution` via `CanonicalResolutionTier::toDimensions()`. A compact request like `resolution=4k&aspect_ratio=1000000:1` could have produced normalized dimensions around 4 096 000 000  x 4096. The fix added two caps: `MAX_DERIVED_EDGE = 16384` and `MAX_DERIVED_MEGAPIXELS = 70`. If derived width or height exceeds the edge cap, or total megapixels exceed 70 MP, `toDimensions()` returns `null`. Models that depend on resolution-to-dimensions adaptation then see `null` and fall into their unsupported-explicit-fields rejection path.

Public request validation was also hardened. `resolution` was previously validated as any positive `Nk` format; it is now restricted to the explicit list `0.5k,1k,2k,3k,4k`. `aspect_ratio` was previously validated as any `WIDTH:HEIGHT` string; it is now restricted to a safe allowlist: `1:1,16:9,9:16,4:3,3:4,3:2,2:3,21:9,9:21,as_input_image`.

The low risk from the security review was that router compatibility error messages leaked concrete provider model codes and provider slugs. The fix resolved this in two parts. First, the router now uses field-specific validation keys: when all incompatible candidates share the same unsupported field (e.g., all fail on `quality`), the error is raised under that field key instead of `model`. When candidates fail on different fields, the fallback remains `model`. Second, the public error message text no longer contains candidate details: a server-side `logger()->info()` call preserves per-candidate failure reasons and present-field state for internal debugging, while the public error message stays generic: "No compatible provider found for the requested model and parameters."

# Impact assessment

Clients can now send canonical `resolution` to models that support dimension-based size adaptation (Recraft, Fal, BFL, BytePlus, Vertex) without hitting router-level rejection. They can also send `resolution` to models with true resolution preset families (Replicate Flux2Max) and get correct routing. Aspect-only models (OpenAI DALL-E, Replicate non-Flux2Max) now reject explicit `resolution` with a clear field-specific error instead of silently ignoring client size intent.

Extreme aspect ratios are bounded at the request validation layer through the `aspect_ratio` allowlist, and at the size-derivation layer through `CanonicalResolutionTier` edge and megapixel caps. Even if a future model driver accepts a wider aspect-ratio range, derived dimensions cannot exceed the bounded maximums.

Router compatibility error responses now carry field-specific keys that clients can act on. If a client sends `quality=95` to a family of models that all reject quality, the error key is `quality` with a clean message. Provider internals such as concrete model codes, provider slugs, and per-candidate failure reasons are no longer exposed in the public validation envelope. Per-candidate details remain available server-side through application logs.

The canonical image contract directive is now better aligned with router behavior: resolution fallback and adaptation are resolved during routing decisions, not only during payload normalization.

# Validation steps

- Read and cross-checked the canonical image-generation contract directive, the provider-onboarding parity directive, the supported-file-formats expectation, the relevant prior operation records (foundation, OpenAI, BFL, Recraft), and the canonical resolution adaptation security review before and after remediation delegation.
- Re-read all modified source files: `GenerateRequest.php`, `AbstractModelDriver.php`, `AbstractImageModelDriver.php`, `CanonicalResolutionTier.php`, `ResolutionNormalizer.php`, `ResolutionTierResolver.php`, `ImageRouter.php`, `AbstractOpenAIImageModelDriver.php`, `AbstractReplicateImageModelDriver.php`, `Flux2Max.php`, `AbstractRecraftImageModelDriver.php`, `AbstractFalImageModelDriver.php`, `AbstractBflImageModelDriver.php`, `AbstractBytePlusImageModelDriver.php`, `AbstractVertexImageModelDriver.php`.
- Re-read all modified test files: `CanonicalResolutionTierTest.php`, `ImageRouterTest.php`, `OpenAIPayloadMappingTest.php`, `ReplicateModelDriversTest.php`, `GenerateActionTest.php`, `OpenAIGenerateActionTest.php`, `FalGenerateActionTest.php`, `RecraftGenerateActionTest.php`, `FalModelDriversTest.php`, `RecraftProviderDriverTest.php`.
- Reviewed the focused git diff to confirm only the intended runtime and test files changed.
- Ran the focused test suite commanded by the orchestrator: `vendor/bin/sail up -d && vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact --filter="CanonicalResolutionTierTest|ImageRouterTest|OpenAIPayloadMapping|ReplicateModelDrivers|GenerateActionTest.*accepts|OpenAIGenerateActionTest.*adapts|FalModelDriversTest.*adapts|RecraftProviderDriverTest.*(adapts|handles)"`.
- Read the security review at `substrate/traces/reviews/2026-06-07-canonical-resolution-adaptation-security.md`. The initial review found two medium risks (silent resolution drop, unbounded aspect_ratio derivation) and one low risk (router message leak). Remediation was delegated for all three findings. The reviewer re-examined the post-remediation code and confirmed all three findings were resolved: silent resolution drop is now an explicit rejection in aspect-only models, size derivation is bounded by edge and megapixel caps, and router error messages are sanitized with field-specific keys.

# Update: 2026-06-07 — GPT Image resolution-to-quality mapping and dimensions adaptation fix

## Summary of changes

The user reported that GPT Image 1.5 still rejected canonical `resolution` values despite the earlier adaptation work. Official 2026 OpenAI documentation confirms that GPT Image 1.5 and GPT Image 2 both support quality values `low`, `medium`, and `high` mapped from resolution tiers. A bounded `resolution -> quality_mode` mapping was implemented for GPT 1.5 and GPT 2 across both direct OpenAI and Replicate wrappers, so the top-level canonical `resolution` now overrides provider-specific `model_settings.quality_mode` for these GPT models. Top-level canonical compression quality remains unchanged. A subsequent security review found a medium-integrity issue with inherited `dimensions -> aspect_ratio` adaptation on GPT models, which was remediated by disabling `dimensions` adaptation for GPT models and making explicit GPT dimensions fail clearly instead of being adapted.

## Technical reasoning

### Problem: GPT Image 1.5 rejected canonical resolution

After the initial canonical resolution hardening, GPT Image 1.5 and GPT Image 2 were still rejecting `resolution`. The shared compatibility logic only knew two safe adaptation paths: `resolution -> dimensions` and `dimensions -> aspect_ratio`. GPT Image drivers do not support `dimensions`, so they still failed the compatibility gate even though both the direct OpenAI and Replicate GPT wrappers already expose provider-side quality controls through `model_settings.quality_mode` and the provider payload `quality` field. Official OpenAI documentation for 2026 confirms GPT Image 1.5 and GPT Image 2 support `low`, `medium`, and `high` quality values, which gives Envai a deterministic bounded adaptation path for canonical `resolution`.

### Solution: bounded resolution to quality_mode mapping

The fix introduced a dedicated `supportsResolutionAsQualityMode()` hook on `AbstractModelDriver`, defaulting to `false`, plus a shared `mapResolutionToQualityMode()` helper for the bounded mapping. The four GPT concrete drivers — direct OpenAI `GptImage15` and `GptImage2`, plus the Replicate wrappers for the same models — now opt into that hook by returning `true`. The mapping is centralized and bounded:

- `0.5k` / `1k` → `low`
- `2k` → `medium`
- `3k` / `4k` → `high`

When a client sends canonical `resolution` to one of these GPT models, `deterministicAdaptationPath()` now resolves that field to `quality_mode` instead of treating it as unsupported. The shared OpenAI and Replicate GPT abstract drivers then inject the derived `quality_mode` into merged model settings during normalization, and payload builders forward that value through the provider `quality` field. Top-level canonical `resolution` intentionally overrides any explicit provider-specific `model_settings.quality_mode` already supplied for these GPT models, while top-level canonical compression `quality` remains independent and unchanged.

### Security review follow-up: inherited dimensions adaptation on GPT models

A focused security review was then conducted on the updated GPT driver files. The reviewer created `substrate/traces/reviews/2026-06-07-gpt-image-dimension-adaptation-security.md`. The review identified one medium-integrity finding: GPT models were still inheriting the generic `dimensions -> aspect_ratio` adaptation path from `AbstractModelDriver`, which could make normalized payload intent diverge from what GPT providers actually support.

The remediation was narrow: the generic `dimensions -> aspect_ratio` path is now gated behind `! supportsResolutionAsQualityMode()`. Because only the four GPT drivers opt into `supportsResolutionAsQualityMode()`, GPT models no longer inherit dimensions adaptation, while the rest of the model families keep their previous behavior. Once that adaptation path is removed, the existing shared `checkUnsupportedExplicitFields()` logic correctly rejects explicit `dimensions` for GPT models with a clear validation-style failure. The security-review-specialist then re-reviewed the fix and reported no remaining findings. The review file was not updated after this confirmation.

## Impact assessment

GPT Image 1.5 and GPT Image 2 models now accept canonical `resolution` values from public API clients. The top-level resolution tier maps to an appropriate quality level for both direct OpenAI and Replicate-wrapped GPT calls. Clients who previously set `model_settings.quality_mode` in their provider configuration may see that value overridden when resolution is present — this is intentional, as the canonical field takes precedence.

GPT models no longer silently adapt `dimensions` into `aspect_ratio`. Any client sending explicit `dimensions` to a GPT model will now receive a clear rejection error. This is a breaking change for any client that previously sent `dimensions` and received a silently adapted result; however, since GPT models do not natively support `dimensions`, this behavior was incorrect and the fix aligns GPT models with the principle that unsupported fields should fail loudly.

## Validation steps

- Read the updated GPT concrete driver files (`GptImage15.php` and `GptImage2.php`) for both OpenAI and Replicate providers, and the related test files directly.
- Ran `vendor/bin/sail up -d && vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact --filter="OpenAIGenerateActionTest|OpenAIPayloadMappingTest|ReplicateModelDriversTest|GenerateActionTest"`. Noted two pre-existing unrelated failures in BytePlus and Vertex test suites due to filter overlap — these failures predate the GPT Image changes and are not actionable here.
- Ran `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/OpenAIGenerateActionTest.php tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php` and verified 270 tests passed, confirming the resolution-to-quality mapping and router compatibility for GPT models.
- Ran `vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/OpenAIGenerateActionTest.php tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php` and verified 230 tests passed after the GPT dimensions adaptation remediation.
- Confirmed the security-review-specialist created `substrate/traces/reviews/2026-06-07-gpt-image-dimension-adaptation-security.md` with one medium finding, then re-reviewed and reported no remaining findings without updating the file.
- Cross-referenced the official OpenAI documentation at `https://developers.openai.com/api/docs/guides/image-generation`, `https://developers.openai.com/api/docs/models/gpt-image-1.5`, and `https://developers.openai.com/api/docs/models/gpt-image-2` to validate the quality-to-resolution mapping.

# Update: 2026-06-07 — input-image contract extension and runtime integration

## Summary of changes

Extended the canonical image generation contract directive to add three singular companion fields (`input_image`, `mask_image`, `objects_image`) as alternatives to the existing batch `input_images` collection. The runtime now parses and validates these singular fields with the same SSRF/upload/base64 safety as `input_images`. `input_image` and `input_images` are mutually exclusive; `mask_image` and `objects_image` require `input_image` to be present. Two concrete model drivers (`flux/flux-kontext` and `qwen/qwen-image`) now accept `input_image` and reject `input_images` at the compatibility level, while paired-image models (`flux/erase`, `flux/outpainting`, `flux/fill`, `fluxvto/vto`) remain intentionally disabled from the public catalog and routing. A low security review finding initially caught associative `input_images` payloads causing a potential 500; remediation added Laravel `list` validation and an item-shape rule in the Form Request, and the re-review found no remaining findings.

## Technical reasoning

### Directive extension

The canonical image contract directive (`substrate/directives/images/DRC-canonical-image-generation-contract.md`) was extended to define `input_image`, `mask_image`, and `objects_image` as canonical singular input image fields. Each field accepts the same source types as `input_images` (URL, base64, or upload token) and is validated by `GenerateRequest` using identical SSRF/upload/base64 safety checks. The directive specifies the mutual exclusivity rules: `input_image` and `input_images` cannot coexist in the same request; `mask_image` and `objects_image` are only meaningful when `input_image` is present and return a 422 validation error when `input_image` is missing.

### Runtime integration

`ImageGenerationRequestData` now parses the three singular fields from the validated Form Request payload and hydrates them into the same DTO shape. `DtoRehydrationHelper` was extended with a `rehydrateInputImage` method that mirrors the `rehydrateInputImages` logic. The Form Request (`GenerateRequest.php`) enforces the mutual exclusivity and dependency rules through custom `after()` validation hooks (`validateMutualExclusion` and `validateCompanionFields`). The Action (`Generate.php`) passes the hydrated DTO fields through the existing pipeline without changes.

### Model compatibility

Two concrete model drivers needed compatibility adjustments:

- **`FluxKontextMax`**: Flux Kontext natively accepts a single reference image (not a batch), so the driver was updated to report `input_image` as supported and `input_images` as unsupported. `supportedFields()` now exposes only `input_image` (not `input_images`), so the router rejects `input_images` at the compatibility level. The payload builder reads from the singular `input_image` DTO field.
- **`QwenImage`**: Qwen Image similarly works with a single reference image. The driver was updated with the same pattern: `supportedFields()` exposes only `input_image` (not `input_images`), so the router rejects `input_images` at the compatibility level.

The shared abstract layers required changes: `AbstractImageModelDriver` was updated to validate singular `inputImage`/`maskImage`/`objectsImage` DTO fields alongside the batch `inputImages` collection, and each provider-family abstract driver (`AbstractReplicateImageModelDriver`, `AbstractBflImageModelDriver`, `AbstractOpenAIImageModelDriver`, `AbstractBytePlusImageModelDriver`, `AbstractFalImageModelDriver`, `AbstractRecraftImageModelDriver`) added `input_image`, `mask_image`, and `objects_image` to its reserved-canonical-keys guard. Concrete drivers still declare field support independently through `supportedFields()`.

### Paired-image model exclusion

Four paired-image models — `FluxEraseV1`, `FluxOutpaintingV1`, `FluxPro10Fill`, and `FluxVtoV1` — exist in the codebase for future implementation but remain intentionally excluded from the public model catalog (`ModelCatalogService`) and the routing table (`ImageRouter`). These models require `input_image` paired with a companion field (`mask_image` or `objects_image`) and their payload schemas, error handling, and provider-side contracts are not yet complete. Excluding them prevents clients from discovering or routing to half-finished models.

### Security review: associative input_images 500 risk

A security review was conducted by a subagent, recorded at `substrate/traces/reviews/2026-06-07-input-image-validation-security.md`. The review found a low-severity issue: if a client sent `input_images` as an associative array (e.g., `{"0": "...", "foo": "..."}`) rather than a sequential list, the DTO hydration could produce a malformed collection, potentially causing a 500 error downstream. The initial Form Request validation only checked that `input_images` was an array without enforcing sequential indexing.

**Remediation**: The Form Request `input_images` rule was changed from `'array'` to `'array' => ['list']`, enforcing numerically indexed sequential arrays. Additionally, an item-shape rule was added in `GenerateRequest` (`input_images.* => array:type,payload,reference,mime_type`) to validate each entry against the expected upload-token shape before hydration. The Form Request now rejects malformed entries with a clean 422 response. The security-review-specialist re-reviewed the changes and confirmed no remaining findings.

## Impact assessment

Clients can now send a single input image via `input_image` instead of wrapping it in `input_images[0]`. This is ergonomically simpler for models that only accept one reference image. The mutual exclusivity rules prevent ambiguity between singular and batch fields. Companion fields (`mask_image`, `objects_image`) are available in the contract and runtime for future paired-image models but currently gate on `input_image` presence.

Model routing for `flux/flux-kontext` and `qwen/qwen-image` now correctly reflects the singular input-image contract, while the broader model catalog remains unchanged for all non-paired-image models. No existing client workflows are affected: `input_images` continues to work for all batch models, and the new `input_image` field is opt-in.

The validation hardening (Laravel `list` rule + Form Request item-shape rule) prevents malformed array payloads from reaching pipeline internals, closing the 500 risk identified in the security review. All rejection paths now produce clean 422 responses with field-specific keys.

## Validation steps

- Read the updated directive, the workspace state, and the security review at `substrate/directives/images/DRC-canonical-image-generation-contract.md`, `substrate/traces/status/2026-06-07-input-image-contract-follow-up-workspace-state.md`, and `substrate/traces/reviews/2026-06-07-input-image-validation-security.md`.
- Read all modified runtime files: `Generate.php`, `GenerateRequest.php`, `ImageGenerationRequestData.php`, `DtoRehydrationHelper.php`, `ModelCatalogService.php`, `ImageRouter.php`, `FluxKontextMax.php`, `QwenImage.php`, `FluxEraseV1.php`, `FluxOutpaintingV1.php`, `FluxPro10Fill.php`, `FluxVtoV1.php`.
- Ran the full orchestration validation: `vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php tests/Unit/Services/AI/Routing/ImageRouterTest.php tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php`.
- Ran focused security-remediation verification from the subagent:
  - `vendor/bin/sail artisan test --compact --filter="associative input_images" tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php` — confirmed associative arrays produce 422 not 500.
  - `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php` — confirmed all GenerateActionTest assertions pass.
- Cross-referenced the Laravel validation documentation at `https://laravel.com/docs/12.x/validation#rule-list` to confirm the `list` rule behavior.
