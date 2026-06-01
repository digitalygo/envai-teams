---
status: completed
created_at: 2026-05-31
updated_at: 2026-05-31
files_edited:
  - .env.example
  - app/Actions/v1/Image/Generate.php
  - app/Providers/AiServiceProvider.php
  - app/Services/AI/Vertex/VertexProviderDriver.php
  - app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php
  - app/Services/AI/Vertex/Images/NanoBanana2.php
  - app/Services/AI/Vertex/Images/NanoBananaPro.php
  - config/services.php
  - compose.yaml
  - substrate/traces/guides/2026-05-31-vertex-ai-provider-setup.md
  - substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md
  - substrate/traces/status/2026-05-31-vertex-provider-preexisting-changes.md
  - tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php
  - tests/Unit/Services/AI/Vertex/VertexFinalizationTest.php
  - tests/Unit/Services/AI/Vertex/VertexModelRegistrationTest.php
  - tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php
rationale:
  - Add the mandatory `vertex` image provider without colliding with existing Replicate Nano Banana model codes.
  - Reuse the provider-driver architecture while adding the minimum shared change needed to finalize synchronous provider results safely.
  - Keep the first pass operationally safe by rejecting unsupported Vertex `url` inputs and unsupported `model_settings`, deferring cross-provider smart routing and pricing.
  - Document account activation and repository-specific configuration for engineers enabling the provider.
  - Close all security-review findings found during implementation before marking the work complete.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-ai-provider-php-skeleton.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/traces/status/2026-05-31-vertex-provider-preexisting-changes.md
  - substrate/traces/guides/2026-05-31-vertex-ai-provider-setup.md
  - substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md
  - https://cloud.google.com/vertex-ai/generative-ai/docs/multimodal/image-generation
  - https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/gemini/3-1-flash-image
  - https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/gemini/3-pro-image
  - https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/start/express-mode/overview
  - https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/start/api-keys
  - https://docs.cloud.google.com/vertex-ai/generative-ai/docs/start
  - https://docs.cloud.google.com/vertex-ai/docs/authentication
---

# Summary of changes

Added a first-pass Google Vertex AI image provider under the mandatory `vertex` provider key, with two new public model codes: `vertex/nano-banana-2` and `vertex/nano-banana-pro`. The implementation keeps the public image-generation endpoint provider-agnostic, finalizes synchronous Gemini image responses into stored artifacts, and adds a repository-specific activation guide plus focused Pest coverage.

# Technical reasoning

The repository already had a class-based provider and model-driver foundation plus an async-first image lifecycle, but the official Vertex Gemini image surface is synchronous through `generateContent`. A direct provider addition would have left synchronous successes stuck without `result_payload` or stored files, so the shared `Generate` action was extended minimally to finalize terminal synchronous submissions through the existing `ResultFinalizer` instead of inventing a parallel lifecycle path.

The existing Replicate provider already owns `google/nano-banana-2` and `google/nano-banana-pro`, and `ProviderRegistry` rejects duplicate public model codes during boot. To avoid breaking the baseline and to preserve room for future cross-provider routing, the Vertex implementation uses distinct provider-specific public codes while mapping them internally to the official Google upstream model IDs `gemini-3.1-flash-image` and `gemini-3-pro-image`.

The first pass intentionally keeps the provider narrower than the full canonical surface. Vertex `url` input images are rejected instead of fetched server-side to avoid introducing new SSRF and remote-fetch risk, unsupported `model_settings` now fail fast, and `calculatePrice()` returns `null` until a verified Vertex pricing strategy is modeled. The provider also fails closed on the webhook route because this integration does not use provider webhooks or polling.

# Impact assessment

Clients can now explicitly target Google Vertex AI through the existing `POST /api/v1/images/generations` route by choosing `vertex/nano-banana-2` or `vertex/nano-banana-pro`. Replicate-backed Nano Banana routes remain intact, so current callers are not forced to migrate and future routing work can layer on top of the provider-specific codes instead of replacing them immediately.

The new provider reuses the existing persistence, artifact storage, status resource, and outbound webhook flow, which keeps the codebase aligned with the repository directives and reduces the blast radius of the change. The account-activation guide under `substrate/traces/guides/2026-05-31-vertex-ai-provider-setup.md` gives engineers a concrete path to enable the provider with the actual repository env keys.

The final security review record `substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md` now reports zero remaining findings after iterative fixes to webhook rejection, provider error sanitization, malformed 2xx handling, model-settings rejection, and inline artifact size guards. Even so, the work still depends on the broader inherited image-generation constraints already documented in the earlier foundation reviews, especially route gating, public artifact semantics, and the lack of a fastest-provider router.

# Validation steps

- Read and verified the relevant provider directives, image directives, prior image-generation operation records, prior security reviews, current provider architecture files, and the created Vertex provider/test files directly after delegation.
- Captured the pre-existing dirty workspace state in `substrate/traces/status/2026-05-31-vertex-provider-preexisting-changes.md` before starting work so unrelated image-upload and prefixed-ID changes were preserved as baseline.
- Researched the official Google Vertex/Gemini image-generation API surface and model pages directly, confirming the use of the Gemini `generateContent` path and the upstream model IDs `gemini-3.1-flash-image` and `gemini-3-pro-image`.
- Verified repository scope repeatedly with `git status --short` and scoped `git diff` to ensure the session stayed within the intended Vertex files plus the required shared generate/config registration changes.
- Ran `vendor/bin/sail up -d && vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact`; final verified result was `245 passed` and `742 assertions`.
- Ran the mandatory security gate multiple times with `security-review-specialist`, read the written review file directly, delegated fixes for every reported finding, and confirmed the final pass reported zero remaining findings in `substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md`.

## Update: 2026-05-31

### Summary of new work

Adjusted the fresh Vertex provider after runtime testing exposed a 404 caused by mixing API-key authentication with the standard Vertex `projects/{project}/locations/{location}` endpoint shape. The provider now uses the official express-mode API-key endpoint pattern, the guide reflects API-key-only activation, and the final transport-error path was sanitized so the query-string key cannot leak into logs on connection failures.

### Technical reasoning

The original implementation matched the standard Vertex REST path but authenticated with `VERTEX_AI_API_KEY`, which the official express-mode documentation does not pair with project/location endpoints. To keep API-key auth as requested, the provider was switched to `https://aiplatform.googleapis.com/v1/publishers/google/models/{model}:generateContent?key=...` and the internal upstream model IDs were updated to the express-mode-compatible image variants `gemini-3.1-flash-image-preview` and `gemini-3-pro-image-preview` while preserving the public Envai model codes `vertex/nano-banana-2` and `vertex/nano-banana-pro`.

Because express mode places the secret in the query string, the transport-failure path required a follow-up hardening pass. `ConnectionException` messages are now sanitized before hashing, `ProviderTransportException` uses a stable public message, and only non-sensitive diagnostics survive in logs and exception metadata. This kept the API-key mode fix compatible with the earlier security requirements instead of regressing them.

### Impact assessment

Engineers configuring the provider now need only `VERTEX_AI_API_KEY`; project and location are no longer required for the current API-key path, and `compose.yaml` was aligned with that simpler runtime contract. The repository guide and tests now document the express-mode behavior explicitly, including the fact that the underlying Google model IDs are preview-flavored in API-key mode even though Envai continues to expose stable public Nano Banana model codes.

This update changes the internal Google target models but does not change the public API surface for Envai clients. Existing callers still submit `vertex/nano-banana-2` and `vertex/nano-banana-pro`, and the rest of the image-generation lifecycle, storage flow, and webhook rejection behavior remain unchanged.

### Validation steps

- Re-read the modified provider, config, Compose, tests, guide, and existing operation/review traces directly after the delegated fix.
- Re-ran `vendor/bin/sail bin pint --dirty --format agent && vendor/bin/sail artisan test --compact`; final verified result after the express-mode and sanitization updates was `248 passed` and `752 assertions`.
- Re-ran `security-review-specialist` on the updated Vertex scope, read the updated `substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md`, delegated the one remaining low finding about query-key leakage on transport failure, and confirmed the final review reported zero remaining findings.
