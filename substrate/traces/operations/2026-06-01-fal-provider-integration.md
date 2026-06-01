---
status: completed
created_at: 2026-06-01
updated_at: 2026-06-01
files_edited:
  - .env.example
  - app/Http/Requests/v1/Image/GenerateRequest.php
  - app/Providers/AiServiceProvider.php
  - app/Services/AI/Fal/FalProviderDriver.php
  - app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php
  - app/Services/AI/Fal/Images/Flux2Pro.php
  - app/Services/AI/Fal/Images/FluxSchnell.php
  - app/Services/AI/Fal/Images/NanoBanana2.php
  - app/Services/AI/Fal/Images/NanoBanana2Edit.php
  - app/Services/AI/Fal/Images/NanoBananaPro.php
  - app/Services/AI/Helpers/DnsPinner.php
  - app/Services/AI/Helpers/HostDnsPinner.php
  - app/Services/AI/Helpers/HostDnsValidator.php
  - app/Services/AI/Helpers/ImageInputNormalizer.php
  - app/Services/AI/Routing/ImageRouter.php
  - config/services.php
  - substrate/traces/guides/2026-06-01-fal-ai-provider-setup.md
  - substrate/traces/reviews/2026-06-01-fal-provider-security.md
  - substrate/traces/reviews/2026-06-01-fal-nano-banana-edit-routing-security.md
  - substrate/traces/status/2026-06-01-fal-nano-banana-edit-routing-preexisting-changes.md
  - tests/Feature/Http/Actions/v1/Image/FalGenerateActionTest.php
  - tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php
  - tests/Unit/Services/AI/Helpers/HostDnsValidatorTest.php
  - tests/Unit/Services/AI/Helpers/ImageInputNormalizerTest.php
  - tests/Unit/Services/AI/Fal/FalModelDriversTest.php
  - tests/Unit/Services/AI/Fal/FalProviderDriverTest.php
  - tests/Unit/Services/AI/RegistryCanonicalIndexTest.php
  - tests/Unit/Services/AI/Routing/ImageRouterTest.php
rationale:
  - Add the mandatory `fal` image provider using the existing provider-driver and model-driver architecture.
  - Keep the first pass limited to documented fal base text-to-image endpoints, rejecting unsupported `input_images` instead of forwarding undocumented fields.
  - Preserve future room for cross-provider routing by using provider-prefixed public model codes under `fal/*`.
  - Harden Fal queue polling, webhook verification, and transport error handling until the focused security review reported no remaining Fal-specific findings in scope.
  - Extend Fal Nano Banana routing so canonical `google/nano-banana-2` can select the documented Fal edit surface when input images are present while preserving the base surface for text-only requests.
  - Enforce router required-field compatibility so edit-only concrete Fal candidates are excluded when canonical required inputs are absent.
  - Replace Fal edit remote URL forwarding with Envai-fetched data URIs guarded by DNS pinning, reserved-range rejection, redirect blocking, MIME checks, and size checks before provider dispatch.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-ai-provider-php-skeleton.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md
  - substrate/traces/operations/2026-05-31-vertex-provider-for-nano-banana.md
  - substrate/traces/guides/2026-06-01-fal-ai-provider-setup.md
  - substrate/traces/reviews/2026-06-01-fal-provider-security.md
  - substrate/traces/reviews/2026-06-01-fal-nano-banana-edit-routing-security.md
  - substrate/traces/status/2026-06-01-fal-nano-banana-edit-routing-preexisting-changes.md
  - https://fal.ai/docs/documentation/setting-up/accounts-and-identity
  - https://fal.ai/docs/documentation/setting-up/authentication
  - https://fal.ai/docs/documentation/model-apis/inference/queue
  - https://fal.ai/docs/documentation/model-apis/inference/webhooks
  - https://fal.ai/models/fal-ai/nano-banana-2/api
  - https://fal.ai/models/fal-ai/nano-banana-2/edit/api
  - https://fal.ai/models/fal-ai/nano-banana-pro/api
  - https://fal.ai/models/fal-ai/flux/schnell/api
  - https://fal.ai/models/fal-ai/flux-2-pro/api
---

# Summary of changes

Added a first-pass fal.ai image provider under the mandatory `fal` provider key, registered four provider-prefixed public model codes, and integrated Fal queue submission, polling, result retrieval, webhook verification, and artifact finalization into the existing Envai image-generation lifecycle. Added a repository-specific activation guide for Fal account setup and env wiring.

# Technical reasoning

The repository already had a stable provider-driver architecture, canonical image request contract, and async lifecycle foundation through Replicate and Vertex. fal.ai fits that architecture well because it exposes queue submission, status polling, and signed completion webhooks behind a consistent provider surface. The implementation kept the public HTTP API provider-agnostic while adding a dedicated `FalProviderDriver` plus one concrete model-driver class per routable public model code.

The first-pass scope was intentionally constrained to the documented Fal **base text-to-image** endpoints `fal-ai/nano-banana-2`, `fal-ai/nano-banana-pro`, `fal-ai/flux-2-pro`, and `fal-ai/flux/schnell`. Although some of those model families also expose editing or image-to-image flows elsewhere in the Fal catalog, the verified official API pages reviewed in this session documented separate surfaces for those capabilities. Instead of guessing unsupported fields, the implementation fails closed on `input_images` for these four public codes. That keeps the canonical contract honest and avoids forwarding undocumented provider parameters.

The work also preserved the repository's current routing invariant: one public `model` code resolves to one provider-driver class and one model-driver class. Prior research confirmed that dynamic routing by fastest provider or recent success rate is not yet supported by the directives or by `ProviderRegistry`'s duplicate-code guard. Using `fal/*` public model codes preserves room for that future work without breaking the current deterministic architecture.

After implementation, verification uncovered several correctness and security gaps: Fal webhooks were not initially account-bound, polling could complete without result payloads, some Fal payload mappings did not match the official docs, and transport errors could leak callback tokens into logs. Those issues were corrected iteratively until the focused re-review reported no remaining Fal-specific findings in scope.

# Impact assessment

Envai can now target Fal explicitly through the existing `POST /api/v1/images/generations` route by selecting one of the new `fal/*` model codes. The new provider reuses the same persistence models, status route, artifact storage path, lifecycle services, and webhook delivery flow already used by the other providers, so the public API surface stays stable.

The implementation also clarifies provider boundaries for future work. Adding more Fal catalog families should now mostly be a model-driver exercise plus tests, provided each candidate model is verified against its official Fal schema first. Smart cross-provider routing remains separate work because it requires a new directive, a candidate-selection layer, and runtime telemetry for latency and success rates.

Operationally, Fal webhook verification is now bound to a configured `FAL_WEBHOOK_USER_ID` outside `local` and `testing`. That improves safety, but it also means engineers must capture and configure the expected webhook user id during activation before using Fal in broader environments.

# Validation steps

- Read and verified the existing provider directives, image directives, prior provider onboarding traces, and current provider architecture files directly before delegating implementation.
- Re-read the final delegated Fal code directly in `FalProviderDriver`, `AbstractFalImageModelDriver`, all four concrete Fal model drivers, `config/services.php`, `.env.example`, and the new Fal tests.
- Verified official Fal queue, webhook, and model API docs directly for Nano Banana 2, Nano Banana Pro, FLUX.2 Pro, and FLUX.1 schnell before accepting the final mappings.
- Checked repository scope with `git status --short --branch` and `git diff --stat` repeatedly to confirm the session stayed within the intended Fal provider, config, tests, and trace files.
- Ran `vendor/bin/sail up -d`.
- Ran `vendor/bin/sail bin pint --dirty --format agent`; verified result was `passed`.
- Ran `vendor/bin/sail artisan test --compact`; verified final result was `347 passed` and `979 assertions`.
- Ran the mandatory security gate, read the generated review file `substrate/traces/reviews/2026-06-01-fal-provider-security.md`, delegated fixes for every reported issue, then re-ran the review. The final review update reports no remaining Fal-specific findings in the reviewed scope.
- Synced markdownlint config and ran `npx markdownlint-cli "**/*.md" --config .markdownlint.json --ignore-path .markdownlintignore --dot --fix`, then re-ran markdownlint without `--fix` and verified a zero-error result.

## Update: 2026-06-01 Fal Nano Banana edit routing and URL hardening

### Summary of new work

Extended the Fal provider so canonical `google/nano-banana-2` can route to the documented Fal edit surface when `input_images` are present while keeping the existing base Fal surface for text-only requests. Added a dedicated Fal edit model driver, router required-field compatibility checks, and Envai-controlled URL-to-data-URI conversion with DNS pinning and reserved-range blocking before Fal dispatch.

### Technical reasoning

The original Fal integration intentionally failed closed on `input_images` because only the base text-to-image Fal Nano Banana surface had been implemented. The new user requirement, plus the provider parity directive, required the provider layer to absorb the base-versus-edit split without changing the public canonical alias. The implementation therefore adds a second concrete Fal model driver for the edit surface, keeps the canonical alias stable, and teaches the router to consider `requiredFields()` so the edit-only concrete candidate is eligible only when `input_images` exists.

The first follow-up security review showed that simply forwarding remote URLs to Fal would leave provider-side fetch abuse risk. The final implementation avoids that by converting Fal edit URL inputs into Envai-fetched data URIs before provider submission. That path now validates host safety, rejects private and reserved ranges, disables redirects, requires image MIME types, enforces non-empty and bounded bodies, validates decoded image bytes, and pins hostname fetches to a previously validated IP with `CURLOPT_RESOLVE` so the later HTTP connect does not re-resolve unsafely.

### Impact assessment

Clients can now keep using canonical `google/nano-banana-2` with `providers: ["fal"]` for both text-only and image-guided flows, and the provider selection now chooses the correct Fal concrete surface automatically. The router change is generic and reusable for future edit-only concrete drivers because `requiredFields()` is now part of compatibility filtering instead of being dead metadata.

The new URL hardening also improves canonical input-image safety beyond the Fal-specific path by rejecting unsafe `input_images[*].type=url` targets before provider dispatch. Even so, direct public URL inputs still cause Envai to fetch attacker-selected public image URLs when the route is exposed, so the current `local/testing` route gate remains an important operational control and `upload_id` or base64 inputs remain preferable for untrusted callers.

### Validation steps

- Re-read the modified Fal provider, Fal model-driver, router, helper, request-validation, and test files directly after each delegated change.
- Verified repository scope with `git status --short` and direct file reads while preserving the broader pre-existing router and provider refactor documented in `substrate/traces/status/2026-06-01-fal-nano-banana-edit-routing-preexisting-changes.md`.
- Ran `vendor/bin/sail up -d` before runtime verification.
- Re-ran `vendor/bin/sail bin pint --dirty --format agent` repeatedly until it passed after the Fal edit routing and URL hardening changes.
- Ran focused verification first for Fal and routing, then broader AI and image suites, and finally the full suite. Final verified result was `465 passed` and `1296 assertions` from `vendor/bin/sail artisan test --compact`.
- Ran the mandatory security gate multiple times, read `substrate/traces/reviews/2026-06-01-fal-nano-banana-edit-routing-security.md` after each pass, delegated remediations for every reported issue, and confirmed the latest update reports no remaining findings in the reviewed path.
