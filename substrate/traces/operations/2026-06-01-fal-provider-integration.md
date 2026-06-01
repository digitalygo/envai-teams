---
status: completed
created_at: 2026-06-01
files_edited:
  - .env.example
  - app/Providers/AiServiceProvider.php
  - app/Services/AI/Fal/FalProviderDriver.php
  - app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php
  - app/Services/AI/Fal/Images/Flux2Pro.php
  - app/Services/AI/Fal/Images/FluxSchnell.php
  - app/Services/AI/Fal/Images/NanoBanana2.php
  - app/Services/AI/Fal/Images/NanoBananaPro.php
  - config/services.php
  - substrate/traces/guides/2026-06-01-fal-ai-provider-setup.md
  - substrate/traces/reviews/2026-06-01-fal-provider-security.md
  - tests/Feature/Http/Actions/v1/Image/FalGenerateActionTest.php
  - tests/Unit/Services/AI/Fal/FalModelDriversTest.php
  - tests/Unit/Services/AI/Fal/FalProviderDriverTest.php
rationale:
  - Add the mandatory `fal` image provider using the existing provider-driver and model-driver architecture.
  - Keep the first pass limited to documented fal base text-to-image endpoints, rejecting unsupported `input_images` instead of forwarding undocumented fields.
  - Preserve future room for cross-provider routing by using provider-prefixed public model codes under `fal/*`.
  - Harden Fal queue polling, webhook verification, and transport error handling until the focused security review reported no remaining Fal-specific findings in scope.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-ai-provider-php-skeleton.md
  - substrate/directives/providers/DRC-required-image-providers.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/traces/operations/2026-05-30-image-generation-foundation-and-replicate.md
  - substrate/traces/operations/2026-05-31-vertex-provider-for-nano-banana.md
  - substrate/traces/guides/2026-06-01-fal-ai-provider-setup.md
  - substrate/traces/reviews/2026-06-01-fal-provider-security.md
  - https://fal.ai/docs/documentation/setting-up/accounts-and-identity
  - https://fal.ai/docs/documentation/setting-up/authentication
  - https://fal.ai/docs/documentation/model-apis/inference/queue
  - https://fal.ai/docs/documentation/model-apis/inference/webhooks
  - https://fal.ai/models/fal-ai/nano-banana-2/api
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
