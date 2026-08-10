---
status: completed
created_at: 2026-06-03
updated_at: 2026-06-03
reviewer: security-review-specialist
target: GET /api/v1/images/models model catalog endpoint
scope: focused review of current uncommitted route, action, request, resource, model catalog service, provider registration, abstract model driver pricing hook, modified image model pricing schemas, and catalog tests
supporting_docs:
  - git status --short and focused git diff run locally in session
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
  - substrate/traces/reviews/2026-06-02-openai-direct-provider-security.md
git_commit: c4fe4c0
branch: feature/base
topic: security review for image model catalog endpoint
---

## Summary

Two low risks found. Catalog price aggregation mixes mutually exclusive concrete model variants before publishing one canonical `average_price`. Model-setting aggregation can also publish constraints that only some providers enforce. No secret, raw provider payload, concrete model code, or request-specific internal entry exposure found in the returned resource.

## Scope and methodology

Reviewed current working-tree status, focused diffs, new untracked endpoint files, provider registry, routing compatibility logic, modified pricing schema methods, catalog tests, related directives, and existing review threads. Source and diff review only. Network used only to sync Markdown lint config. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target-network tests run.

## Findings by severity

### Low

#### 🟡 risk: catalog average price mixes incompatible concrete model variants

- **Location** — `app/Services/AI/ModelCatalogService.php:33-64`; `app/Services/AI/ModelCatalogService.php:119-145`; `app/Http/Resources/v1/Image/ModelCatalogResource.php:17-22`; `app/Services/AI/Fal/Images/NanoBanana2.php:19-22`; `app/Services/AI/Fal/Images/NanoBanana2.php:40-42`; `app/Services/AI/Fal/Images/NanoBanana2.php:190-193`; `app/Services/AI/Fal/Images/NanoBanana2Edit.php:19-22`; `app/Services/AI/Fal/Images/NanoBanana2Edit.php:40-42`; `app/Services/AI/Fal/Images/NanoBanana2Edit.php:195-198`; `app/Services/AI/Routing/ImageRouter.php:145-157`; `tests/Feature/Http/Actions/v1/Image/ModelsActionTest.php:109-121`
- **Evidence** — Catalog grouping uses only `canonicalModel()` plus provider key. It stores every concrete driver's price entries under that canonical bucket, then computes one provider-weighted average by first averaging all amounts per provider. The public resource returns only `price_classes.average_price` and hides concrete entries and `required_fields`. Fal has two different concrete drivers for the same canonical `google/nano-banana-2`: base `NanoBanana2` has no required fields and charges `82_000` micros for `resolution_1k`; edit `NanoBanana2Edit` requires `input_images` and charges `39_000` micros for `resolution_1k`. Router compatibility treats these as mutually exclusive for requests with or without `input_images`. Test coverage locks the blended catalog amount `0.064833`, which is neither the no-input eligible-provider average nor the input-image eligible-provider average.
- **Impact** — Clients or internal tools can under-quote or over-quote model cost if they use the catalog as a cost display, budget check, provider-selection input, or billing preflight. For `google/nano-banana-2` `resolution_1k`, no-input routing should average Fal base, Replicate, and Vertex prices; input-image routing should average Fal edit, Replicate, and Vertex prices. Current response publishes one blended value across both request shapes. Current severity is low because the route is still behind `env.local_testing` and does not itself spend provider quota.
- **False-positive notes** — No direct credential exposure found. `ModelCatalogResource` does not expose `concrete_model`, per-provider raw price entries, or internal `source`. The issue is data integrity of the aggregated public price, not raw internal data leakage.
- **Remediation** — Split catalog pricing by compatibility group, for example `required_fields` or `input_mode`, then compute averages only across candidates compatible with that group. Alternatively expose a safe price range instead of a single average, or expose provider-specific support per price class without concrete model codes. Add regression tests for `google/nano-banana-2` no-input and input-image averages, and for price classes that only some providers support.

#### 🟡 risk: model-setting catalog can overstate provider constraints

- **Location** — `app/Services/AI/ModelCatalogService.php:221-295`; `app/Http/Resources/v1/Image/ModelCatalogResource.php:17-22`; `app/Services/AI/OpenAI/Images/GptImage15.php:63-70`; `app/Services/AI/Replicate/Images/GptImage15.php:80-88`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:163-186`
- **Evidence** — `buildModelSettings()` groups setting definitions by key, appends enums and ranges only when a provider schema supplies them, then publishes one merged `enum` or one merged `range` for all providers. It does not mark providers that have no enum or range for that setting. `openai/gpt-image-1.5` direct OpenAI declares enum and range constraints for settings such as `quality_mode`, `background`, `input_fidelity`, `moderation`, and `number_of_images`. Replicate's `openai/gpt-image-1.5` schema declares the same setting keys with defaults only, no enum or range. Runtime Replicate validation enforces enum/range only when that concrete schema contains those keys.
- **Impact** — Catalog consumers can believe a canonical setting is constrained across all advertised providers when one provider is effectively unconstrained by server-side schema. If the catalog feeds UI validation, preflight policy, quota, or spend controls, a caller can bypass those assumptions by selecting a provider whose concrete driver omits the constraint. Current severity is low because the endpoint is local/testing-gated and the catalog does not execute provider calls.
- **False-positive notes** — This is not raw internal data exposure. The endpoint intentionally exposes model-setting names and provider keys. The issue is merged constraint integrity: provider-specific absence of a constraint is hidden.
- **Remediation** — Emit constraints per provider, or emit shared `enum`/`range` only when every provider for that setting declares the same constraint. Include an `unconstrained_providers` or equivalent flag if any provider lacks the constraint. Align runtime schemas before publishing stricter catalog constraints. Add tests for `openai/gpt-image-1.5` showing direct OpenAI and Replicate constraints separately.

## Remediation timeline

1. Fix compatibility-aware price aggregation before any UI, billing, quota, or provider-routing logic consumes `/api/v1/images/models`.
2. Fix provider-specific model-setting constraint output before clients use the catalog for validation or policy.
3. Keep current `env.local_testing` route gate until catalog semantics are stable and auth/quota policy exists for production use.

## Validation notes

Retest `/api/v1/images/models` and verify `google/nano-banana-2` pricing separates text-only and input-image-compatible entries or returns a safe non-ambiguous range. Retest `openai/gpt-image-1.5` settings and verify OpenAI and Replicate constraints are separate or that shared constraints appear only when all providers enforce them. Retest that the response still omits concrete model codes, raw provider entries, and internal pricing sources. Source review only. Network use was limited to Markdown lint config sync; no Docker, scanner, Sail tests, active endpoint tests, provider calls, or target-network tests run.

## Update: 2026-06-03 by security-review-specialist

### Prior finding status

- Catalog average price mixes incompatible concrete model variants (low): unresolved — follow-up now averages per provider per price class, but `required_fields` and concrete input mode still do not split public price classes.
- Model-setting catalog can overstate provider constraints (low): partially resolved — `openai/gpt-image-2` now has matching OpenAI and Replicate enum/range schemas; `openai/gpt-image-1.5` still merges constrained direct OpenAI settings with unconstrained Replicate settings.

### New findings

None. `model_settings` exposure adds no new independent secret leak in this diff. Returned resource still omits concrete model codes, per-provider raw price entries, internal pricing `source`, provider auth config, and request payload data.

### New validation evidence

- Price aggregation still records `required_fields` per raw price entry, then ignores them when computing the public average. Evidence: `app/Services/AI/ModelCatalogService.php:50-65`, `app/Services/AI/ModelCatalogService.php:119-145`, `app/Http/Resources/v1/Image/ModelCatalogResource.php:17-22`.
- Fal still has two mutually exclusive concrete drivers under canonical `google/nano-banana-2`: text mode has no `input_images` support and `resolution_1k = 82_000`; edit mode requires `input_images` and `resolution_1k = 39_000`. Evidence: `app/Services/AI/Fal/Images/NanoBanana2.php:32-42`, `app/Services/AI/Fal/Images/NanoBanana2.php:148-151`, `app/Services/AI/Fal/Images/NanoBanana2.php:188-194`, `app/Services/AI/Fal/Images/NanoBanana2Edit.php:32-42`, `app/Services/AI/Fal/Images/NanoBanana2Edit.php:153-156`, `app/Services/AI/Fal/Images/NanoBanana2Edit.php:193-199`, `app/Services/AI/Routing/ImageRouter.php:145-157`.
- `model_settings` output still publishes one merged setting object per key. Evidence: `app/Http/Resources/v1/Image/ModelCatalogResource.php:17-22`, `app/Services/AI/ModelCatalogService.php:221-295`.
- `openai/gpt-image-1.5` direct OpenAI declares enum/range constraints, but Replicate declares same keys without enum/range. Replicate runtime validation enforces enum/range only when schema provides them. Evidence: `app/Services/AI/OpenAI/Images/GptImage15.php:63-70`, `app/Services/AI/Replicate/Images/GptImage15.php:80-88`, `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:163-186`.

### New validation notes

Retest `/api/v1/images/models` after fix and expect separate no-input and input-image price semantics for `google/nano-banana-2`, or a safe non-ambiguous range. Retest `openai/gpt-image-1.5` settings and expect provider-specific constraints or shared constraints only when every advertised provider enforces them. Retest response redaction: no concrete model code, no raw provider price entries, no pricing `source`, no auth config. Source review only. Network used only to sync Markdown lint config. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target-network tests run.
