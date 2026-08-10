---
status: completed
created_at: 2026-06-06
updated_at: 2026-06-06
files_edited:
  - app/Http/Requests/v1/Image/GenerateRequest.php
  - app/Services/AI/Base/AbstractImageModelDriver.php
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
  - app/Services/AI/BytePlus/Images/AbstractBytePlusImageModelDriver.php
  - app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php
  - app/Services/AI/Fal/Images/Flux2Pro.php
  - app/Services/AI/Fal/Images/FluxSchnell.php
  - app/Services/AI/Fal/Images/NanoBanana2.php
  - app/Services/AI/Fal/Images/NanoBanana2Edit.php
  - app/Services/AI/Fal/Images/NanoBananaPro.php
  - app/Services/AI/Helpers/ImageFormatConverter.php
  - app/Services/AI/Helpers/ImageInputNormalizer.php
  - app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php
  - app/Services/AI/OpenAI/Images/GptImage15.php
  - app/Services/AI/OpenAI/Images/GptImage2.php
  - app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php
  - app/Services/AI/Replicate/Images/FluxKontextMax.php
  - app/Services/AI/Replicate/Images/GptImage15.php
  - app/Services/AI/Replicate/Images/GptImage2.php
  - app/Services/AI/Replicate/Images/Seedream5Lite.php
  - app/Services/AI/Routing/ImageRouter.php
  - app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php
  - tests/Feature/Http/Actions/v1/Image/BytePlusGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php
  - tests/Pest.php
  - tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php
  - tests/Unit/Services/AI/BytePlus/BytePlusProviderDriverTest.php
  - tests/Unit/Services/AI/Fal/FalModelDriversTest.php
  - tests/Unit/Services/AI/Helpers/ImageInputNormalizerTest.php
  - tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php
  - tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php
  - tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php
  - substrate/traces/status/2026-06-06-file-format-conversion-preexisting-changes.md
  - substrate/traces/reviews/2026-06-06-image-format-validation-security.md
  - substrate/traces/operations/2026-06-06-supported-format-validation-and-normalization.md
rationale:
  - Align provider and model-driver behavior with the canonical supported raster format contract for `png`, `jpeg`, and `webp`.
  - Stop rejecting supported output formats only because one upstream surface lacks a native output-format parameter.
  - Validate actual input bytes for base64, data-URI, upload-backed, and URL-backed image inputs before provider dispatch.
  - Normalize provider-bound image payloads to Envai-controlled validated data URIs where format enforcement would otherwise rely on a later third-party fetch.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - https://docs.byteplus.com/en/docs/ModelArk/1541523
  - https://developers.openai.com/api/docs/guides/image-generation#output-format
  - https://fal.ai/docs/documentation/model-apis/model-arguments
  - https://fal.ai/models/fal-ai/nano-banana-2/api
  - https://fal.ai/models/fal-ai/flux-2-pro/api
  - https://api.bfl.ai/openapi.json
  - https://developers.cloudflare.com/ai/models/bytedance/seedream-5-lite/
  - https://replicate.com/openai/gpt-image-2/readme
  - https://replicate.com/black-forest-labs/flux-kontext-max/versions/f72e27297d9c05a36b7fd8faff393d31e3b368543e0bc44bde521886700e166c/api
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/expectations/images/EXP-supported-file-formats-are-handled-automatically.md
  - substrate/traces/status/2026-06-06-file-format-conversion-preexisting-changes.md
  - substrate/traces/reviews/2026-06-06-image-format-validation-security.md
  - substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md
  - substrate/traces/operations/2026-06-01-fastest-provider-router.md
  - substrate/traces/operations/2026-06-04-recraft-provider-integration.md
---

# Summary of changes

Aligned the image-generation stack so supported raster formats `png`, `jpeg`, and `webp` remain part of the client-facing contract across model drivers even when one upstream provider does not expose the same native format knobs. The session also hardened input validation so actual binary bytes are checked before provider dispatch for base64, prefixed data URIs, uploaded images, and URL-backed image inputs.

# Technical reasoning

The current directives and expectation now require supported formats to be handled automatically instead of being rejected because a provider prefers another native format. The existing repository already had a final artifact conversion path in `ArtifactStorageService` and `ResultFinalizer`, but several model-driver paths still failed earlier than allowed, trusted client-controlled MIME metadata, or validated one fetched URL and then forwarded the original client URL upstream.

The implementation therefore split the remediation into four layers. First, shared format helpers now expose one explicit supported raster set and reusable MIME checks. Second, image-model validation now treats supported raster output formats as always eligible client intent while still preserving the existing SVG gate for Recraft vector models only. Third, `ImageInputNormalizer` now validates actual bytes for raw base64, prefixed data URIs, uploaded images that are rehydrated into base64, and fetched URL inputs, rebuilding normalized data URIs from the detected MIME instead of trusting declared metadata. Fourth, the Replicate and Black Forest Labs image-driver paths that previously preserved raw URLs now send Envai-fetched validated data URIs so the provider consumes the same bytes Envai validated.

Vertex needed a separate targeted hardening step because it bypassed the normalizer and built inline image payloads directly from client metadata. That path now detects actual MIME from bytes before writing `inlineData.mimeType`, which closes the earlier format-boundary bypass for disguised uploads.

# Impact assessment

Clients can now request supported raster output formats across more providers without learning which provider has a native `output_format` field and which one depends on post-processing conversion. BytePlus models that previously rejected explicit supported raster formats now accept them while omitting unsupported upstream output-format fields and relying on Envai finalization to preserve the requested delivered format.

Input-image handling is now stricter and more authoritative. Unsupported GIF-like payloads that previously could hide behind declared MIME metadata or prefixed data URIs are rejected before transport. URL-backed inputs are normalized into Envai-controlled validated data URIs for the active Replicate and Black Forest Labs paths, which removes the earlier mismatch between Envai validation and provider-side later fetching.

The session intentionally preserved the repository's existing explicit SVG path for Recraft vector models. That behavior remains a separate capability gate and was not folded into the shared raster allowlist.

# Validation steps

- Read the active repository rules in `AGENTS.md` and `.github/CONTRIBUTING.md`, the relevant directives and expectation, the pre-existing workspace-state baseline, and the related image-format operation history before delegating changes.
- Delegated focused implementation passes for output-format acceptance, actual-byte input validation, Vertex MIME normalization, and raw-URL remediation to PHP/Laravel specialists, then re-read the modified production and test files directly to verify the subagent output instead of relying on confirmation messages.
- Re-checked repository scope with `git status --short` and `git diff --stat` after each implementation pass to keep pre-existing directive edits separate from the new runtime changes.
- Ran `vendor/bin/sail up -d` and later `vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact ...`, but validation in the orchestrator environment was blocked because Docker or Podman was not running. The same Sail blocker prevented final local execution of the focused Pest suites from the orchestrator side.
- Reviewed the dedicated security review at `substrate/traces/reviews/2026-06-06-image-format-validation-security.md`, delegated remediation for the two low findings it reported, then re-ran the security review and confirmed the final update reports no unresolved findings in the reviewed scope.

## Update: 2026-06-06 byteplus seedream 5.0 lite docs alignment

### Summary of new work

Verified the official BytePlus documentation for Seedream 5.0 Lite output formats, corrected the local assumption that its default upstream output was PNG, and aligned the BytePlus model driver so canonical `webp` remains supported client-side while upstream payloads stay within the documented `png` and `jpeg` contract.

### Technical reasoning specific to the update

Official docs research confirmed that Seedream 5.0 Lite exposes `output_format` with documented values `png` and `jpeg` only, and that its documented default is `jpeg`. The current code still allowed upstream `webp` and still declared a default upstream format of `png`, which meant the BytePlus-specific path had drifted from provider documentation. The update therefore kept the repository's canonical post-processing contract intact but narrowed only the Seedream 5.0 Lite upstream mapping: `webp` now clamps to upstream `jpeg`, explicit `png` and `jpeg` still pass through, and the model's documented default is now represented as `jpeg`.

### Impact assessment

The change removes one provider-doc mismatch without changing the public client contract. Clients may still request `webp` for `seedream/seedream-5-0-lite`, but BytePlus itself is no longer asked for an undocumented `webp` output. This keeps BytePlus aligned with official docs while preserving the Envai-side conversion path that returns the requested canonical artifact format.

### Validation steps

- Verified official documentation findings through current web research before code alignment; the official BytePlus/ModelArk API reference documents Seedream 5.0 Lite `output_format` values `png` and `jpeg` only, with default `jpeg`.
- Re-read `app/Services/AI/BytePlus/Images/Seedream50Lite.php`, `app/Services/AI/BytePlus/Images/AbstractBytePlusImageModelDriver.php`, and the related BytePlus unit and feature tests after delegated changes.
- Ran `vendor/bin/sail bin pint --dirty --format agent`.
- Ran focused verification suites:
  - `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/BytePlus/BytePlusProviderDriverTest.php --filter="clamps output_format to jpeg when canonical format is webp|sends output_format as png when explicitly requested|formats output_format for jpeg when explicitly requested|normalizes 5.0 Lite with explicit png format and mime when requested|normalizes 5.0 Lite with jpeg format and mime when explicit|normalizes 5.0 Lite with canonical webp format using upstream jpeg metadata"`
  - `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/BytePlusGenerateActionTest.php --filter="sends format for Seedream 5.0 Lite|records generated image with correct format metadata for 5.0 Lite|accepts a valid generation request for seedream-5-0-lite|too many reference images|batch exceeding ref\+generated limit"`
- Ran a focused BytePlus security re-review on the docs-alignment delta; no unresolved findings were reported.

## Update: 2026-06-06 full provider docs-first format audit

### Summary of new work

Audited every image-provider family in scope against current official documentation for `png`, `jpeg` or `jpg`, and `webp`, then corrected the model-driver mappings that were still using undocumented upstream enums or provider-default assumptions. The resulting changes align direct Black Forest Labs, Fal, Replicate wrapper models, and direct OpenAI defaults with verified provider documentation while preserving the canonical client contract and final artifact conversion path.

### Technical reasoning specific to the update

The cross-provider audit found three recurring categories of drift. First, some provider drivers reused the global `canonicalToProvider()` helper and converted canonical `jpeg` into `jpg` even when the provider's own schema documents only `jpeg`; this affected the direct Black Forest Labs and Fal integrations. Second, some models still forwarded canonical `webp` upstream even though official docs only attest `png` and `jpeg`; this affected BytePlus Seedream 5.0 Lite earlier in the session, plus Replicate Seedream 5 Lite, Replicate Flux Kontext Max, and the Fal or BFL models whose upstream enums omit WebP. Third, direct OpenAI model defaults still assumed `webp` even though official OpenAI docs explicitly document `png` as the default output format when omitted.

The remediation kept the original architectural rule intact: canonical request intent stays in the normalized request so downstream finalization can still deliver `png`, `jpeg`, or `webp` as requested, even when a given upstream API does not support all three natively. The provider-specific fix pattern was therefore to clamp only the upstream payload enum while preserving canonical `format` on the normalized request object. For BFL and Fal, provider-specific format resolution now emits documented upstream tokens directly instead of routing through the generic `jpeg -> jpg` alias. For the Replicate subset with verified mismatches, model-specific `resolveUpstreamFormatValue()` overrides now convert `jpg` back to documented `jpeg` or clamp undocumented `webp` to a documented supported default. For direct OpenAI, the defaults were simply corrected to `png` without altering explicit format support.

### Impact assessment

Clients can still request `png`, `jpeg`, and `webp` consistently at the Envai API boundary, but the upstream providers now receive only documented tokens and supported values according to current official docs. This reduces avoidable provider-side validation failures, keeps payload behavior predictable across provider upgrades, and removes reliance on undocumented aliases such as `jpg` where a provider's schema only declares `jpeg`.

The BFL and Fal updates are the highest-value operational fixes in this pass because they remove the broadest undocumented token mismatch from shared provider abstractions. The Replicate changes are deliberately narrower and only touch models where documentation produced high-confidence evidence of mismatch or unsupported WebP behavior. Recraft and Vertex remained unchanged in this pass because the audit confirmed that their current special handling is already the conservative docs-aligned behavior for the endpoints in use.

### Validation steps

- Researched official or provider-authoritative documentation for BytePlus, OpenAI, Fal, Black Forest Labs, Recraft, Vertex, and the Replicate-hosted model pages before approving any implementation deltas.
- Re-read the changed provider abstractions and concrete model drivers directly after delegation, including:
  - `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php`
  - `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php`
  - `app/Services/AI/Replicate/Images/Seedream5Lite.php`
  - `app/Services/AI/Replicate/Images/GptImage15.php`
  - `app/Services/AI/Replicate/Images/GptImage2.php`
  - `app/Services/AI/Replicate/Images/FluxKontextMax.php`
  - `app/Services/AI/OpenAI/Images/GptImage15.php`
  - `app/Services/AI/OpenAI/Images/GptImage2.php`
- Ran `vendor/bin/sail bin pint --dirty --format agent` successfully after the full provider-audit delta.
- Ran focused verification suites successfully:
  - `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php` → `85 passed`
  - `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/Replicate` → `130 passed`
  - `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php` → `79 passed`
  - `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/Fal/FalModelDriversTest.php tests/Unit/Services/AI/Fal/FalProviderDriverTest.php --filter="documented jpeg token|passes webp through|clamps webp to default jpeg|uses documented format enum|output_format|format"` → `5 passed`
  - `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php` → `33 passed`
- Ran a focused post-change security review covering the newly changed BFL, Fal, Replicate, and direct OpenAI files; the review reported no unresolved findings in scope.
