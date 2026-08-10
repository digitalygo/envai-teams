---
status: completed
created_at: 2026-06-02
updated_at: 2026-06-02
files_edited:
  - .env.example
  - app/Providers/AiServiceProvider.php
  - app/Services/AI/OpenAI/OpenAIProviderDriver.php
  - app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php
  - app/Services/AI/OpenAI/Images/GptImage2.php
  - app/Services/AI/OpenAI/Images/GptImage15.php
  - compose.yaml
  - config/services.php
  - substrate/traces/reviews/2026-06-02-openai-direct-provider-security.md
  - substrate/traces/status/2026-06-02-openai-provider-workspace-state.md
  - tests/Feature/Http/Actions/v1/Image/OpenAIGenerateActionTest.php
  - tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php
  - tests/Unit/Services/AI/RegistryCanonicalIndexTest.php
rationale:
  - Add the mandatory first-party `openai` image provider without changing the public canonical image-generation contract.
  - Reuse the existing queue-backed synchronous-provider seam so direct OpenAI generations and edits remain asynchronous from Envai's public API perspective.
  - Preserve shared canonical aliases for `openai/gpt-image-2` and `openai/gpt-image-1.5` while letting clients pin either `replicate` or `openai` through the existing provider-subset routing field.
  - Align direct OpenAI payload mapping, output normalization, and pricing with current official OpenAI Images API behavior for the supported standard-size scope.
  - Close the focused security findings around inline base64 output caps and missing direct OpenAI price tracking before treating the provider path as complete.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/traces/status/2026-06-02-openai-provider-workspace-state.md
  - substrate/traces/reviews/2026-06-02-openai-direct-provider-security.md
  - substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md
  - substrate/traces/operations/2026-05-31-vertex-provider-for-nano-banana.md
  - substrate/traces/operations/2026-06-01-fastest-provider-router.md
  - https://developers.openai.com/api/docs/guides/image-generation
  - https://developers.openai.com/api/reference/resources/images/
  - https://developers.openai.com/api/docs/models/gpt-image-2
  - https://developers.openai.com/api/docs/models/gpt-image-1.5
---

# Summary of changes

Added a direct `openai` provider for `openai/gpt-image-2` and `openai/gpt-image-1.5`, registered alongside the existing Replicate-backed concrete routes while preserving the same canonical aliases. The new provider uses OpenAI's Images API directly, supports queue-backed synchronous generation and edits, normalizes inline `b64_json` outputs into Envai artifacts, and adds focused unit and feature coverage for routing, payload mapping, and OpenAI-specific behavior.

# Technical reasoning

The repository directives require every mandatory provider to integrate through the existing provider-driver and model-driver architecture instead of adding route-level or Action-level exceptions. Direct OpenAI support therefore belongs in a dedicated `OpenAIProviderDriver` plus OpenAI-specific image model drivers, not as more behavior inside the existing Replicate GPT image wrappers.

The codebase already had one proven pattern for first-party synchronous image providers: Vertex persists the request and attempt first, returns `202 Accepted`, and runs the blocking upstream call through `SubmitSynchronousImageGeneration`. Direct OpenAI image generation and editing fit that same operational model more closely than the webhook-and-polling paths used by Replicate and Fal, so the implementation reused the synchronous-provider seam instead of introducing a parallel lifecycle.

OpenAI's official Images API also differs from the Replicate GPT image wrappers in several important ways. Direct OpenAI edits accept structured `images` inputs rather than Replicate URI arrays, GPT image models always return inline `b64_json` output instead of artifact URLs, direct OpenAI expects `output_format=jpeg` rather than provider-specific `jpg` aliases, and supported size controls are expressed as `size` rather than `aspect_ratio`. The OpenAI model-driver layer absorbed those differences by converting canonical `input_images` into OpenAI edit payloads, translating canonical aspect-ratio intent into the supported standard `size` presets already in scope, and decoding the returned base64 payloads into Envai's canonical generated-image DTOs.

The follow-up security remediation kept the provider within the same safety posture as the rest of the image stack. Inline OpenAI outputs now enforce per-image and aggregate size caps before decode, and direct OpenAI pricing is recorded for the supported standard-size surface so the new provider does not create a billing and audit blind spot compared with the existing shared GPT-image aliases.

# Impact assessment

Clients can now target first-party OpenAI directly by sending canonical `model` values `openai/gpt-image-2` or `openai/gpt-image-1.5` together with `providers: ["openai"]`, while callers that prefer the existing wrapped path can still pin `providers: ["replicate"]`. Shared canonical aliases continue to work through the router and registry without changing the public API.

Internally, the repository gains a reusable pattern for future direct first-party providers whose upstream behavior is synchronous but whose public Envai contract remains asynchronous. The OpenAI provider also exercises the existing DTO rehydration, queue-backed submission, result finalization, and provider-subset routing paths against a new inline-output API shape, which improves confidence in the architecture beyond the specific OpenAI models.

The focused security review for the OpenAI scope is now clear of unresolved findings after the final re-review. That result is scoped to the direct OpenAI provider path only and does not clear unrelated pre-existing dirty-tree work documented in the workspace-state record.

# Validation steps

- Read and cross-checked the relevant provider and image directives, the current provider architecture files, the prior Replicate, Vertex, and fastest-provider operation records, and the existing dirty-tree workspace-state baseline before delegating implementation.
- Verified official OpenAI documentation for the direct Images API surfaces, supported GPT image model identifiers, direct edit payload shape, output format behavior, standard-size pricing rows, and model-specific constraints before accepting the final mapping.
- Inspected the scoped diff and read the resulting OpenAI provider, model-driver, config, env, and test files directly after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php tests/Feature/Http/Actions/v1/Image/OpenAIGenerateActionTest.php tests/Unit/Services/AI/RegistryCanonicalIndexTest.php tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php`; verified result was `111 passed` and `325 assertions`.
- Ran the mandatory security gate on the scoped OpenAI files, read `substrate/traces/reviews/2026-06-02-openai-direct-provider-security.md`, delegated remediations for the two reported low findings, then re-ran the focused security review and confirmed the appended review update reports no unresolved findings in scope.

## Update: 2026-06-02 — OpenAI field-contract correction

### Summary of changes

Rechecked the exact fields Envai sends to OpenAI against the official Images API reference and corrected several contract mismatches in the direct OpenAI provider. The provider now omits unsupported GPT-image request fields, limits `output_compression` to formats that actually support it, and stops emitting edit-only `input_fidelity` on text-only generations.

### Technical reasoning

The first OpenAI implementation was structurally correct at the provider level, but the upstream field contract still had a few mismatches with current OpenAI documentation. GPT image models already return inline base64 output by default, so `response_format` was unnecessary and unsupported. `output_compression` is only valid for `jpeg` and `webp`, so sending it for `png` risked avoidable upstream validation failures. `input_fidelity` is an edit-only control, so sending it on `gpt-image-1.5` generations was also invalid. During the same correction pass, `gpt-image-1.5` defaults were aligned with OpenAI's documented `quality=auto` and `moderation=auto` behavior instead of forcing stricter local defaults that changed cost and moderation behavior without user input.

### Impact assessment

The direct OpenAI provider now sends a smaller and more API-compliant payload surface, which reduces the risk of 4xx responses caused by unsupported parameters and avoids silently forcing `gpt-image-1.5` requests into higher-cost quality settings. The public Envai contract remains unchanged: callers still use the same canonical request shape, but the provider-side translation is now closer to the documented OpenAI contract.

### Validation steps

- Re-read the current OpenAI provider and OpenAI-specific test files directly before delegating the correction.
- Verified the current OpenAI field contract against official sources:
  - `https://developers.openai.com/api/reference/resources/images/methods/generate/`
  - `https://developers.openai.com/api/reference/resources/images/methods/edit/`
- Inspected the updated OpenAI provider and test files after delegation.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php tests/Feature/Http/Actions/v1/Image/OpenAIGenerateActionTest.php`; verified result was `97 passed` and `263 assertions`.
- Ran a focused security re-review on the changed OpenAI scope; the reviewer reported no remaining findings and wrote no new review file.
