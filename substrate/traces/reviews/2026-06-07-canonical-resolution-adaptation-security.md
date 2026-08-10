---
status: completed
created_at: 2026-06-07
reviewer: security-review-specialist
target: Canonical resolution adaptation and image router compatibility errors
scope: Focused review of modified files listed by the requester for canonical size adaptation and router compatibility error handling.
supporting_docs:
  - git status --short and focused git diff for requested files
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
  - substrate/traces/reviews/2026-06-06-image-format-validation-security.md
topic: security review for canonical resolution adaptation changes
---

## Summary

Two medium risks and one low risk found. New deterministic adaptation paths can accept explicit size intent that the chosen model cannot represent, then silently downshift to default or aspect-ratio-only sizing. The same adaptation path can synthesize extreme dimensions from unbounded `aspect_ratio` input. Router compatibility errors now expose concrete provider candidates in validation responses.

## Scope and methodology

Reviewed current git status, focused diff, requested request/model-driver/router/helper/test files, relevant directives, expectation context, and existing review threads. Source and diff review only. No Docker, Sail, scanner, network validation, active endpoint tests, queue workers, migrations, or provider calls run.

## Findings by severity

### Medium

#### 🟡 risk: explicit resolution can be accepted then silently dropped or downgraded

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:43`; `app/Services/AI/Base/AbstractModelDriver.php:62-76`; `app/Services/AI/Routing/ImageRouter.php:193-198`; `app/Services/AI/Helpers/CanonicalResolutionTier.php:14-20`; `app/Services/AI/Helpers/CanonicalResolutionTier.php:64-71`; `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:287-293`; `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:303-310`; `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:217-220`; `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php:298-310`; `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php:139-145`; `tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php:274-285`; `tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php:570-581`
- **Evidence** — Request validation accepts `0.5k` or any positive integer `Nk`. Router compatibility treats unsupported `resolution` as compatible when `deterministicAdaptationPath()` can map it to `dimensions` or `aspect_ratio`. `CanonicalResolutionTier::toDimensions()` only knows `0.5k` through `4k` and returns `null` for unknown future tiers. OpenAI normalization converts unsupported `resolution` to `aspectRatio = '1:1'`, clears `resolution`, then builds a `1024x1024` payload. Tests assert `resolution = 2k` normalizes to null resolution and OpenAI payload `size = 1024x1024`.
- **Impact** — Client-supplied size intent can pass validation and routing, then be silently ignored or reduced before dispatch. Examples: `resolution=2k` on aspect-ratio-only OpenAI/Replicate paths becomes a 1:1 provider default; `resolution=5k` on dimensions-adapted Recraft/Fal-style paths can become `null` dimensions and fall back to model default sizing. Downstream billing, quota, audit, and user expectations can diverge from actual provider work.
- **False-positive notes** — Models with real resolution preset families still use nearest-higher or highest-tier fallback. The risky path is models that do not support `resolution` but are made router-compatible through generic `resolution -> dimensions` or `resolution -> aspect_ratio` adaptation. Current real image routes have prior local/testing exposure limits, but this is runtime behavior in the reviewed code.
- **Remediation** — Do not mark a candidate compatible for `resolution` unless the driver can represent the requested tier as a bounded provider size. If `toDimensions()` returns `null`, reject before dispatch. Remove generic `resolution -> aspect_ratio` adaptation or require an explicit client opt-in plus public warning. Add regression tests for `resolution=2k` on OpenAI/Replicate aspect-only models and `resolution=5k` on Recraft/Fal dimensions-adapted models; expect 422 or explicit, auditable fallback metadata.

#### 🟡 risk: unbounded aspect_ratio can create extreme provider dimensions

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:47`; `app/Services/AI/Helpers/CanonicalResolutionTier.php:77-94`; `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php:298-310`; `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php:139-145`; `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php:300-303`; `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:299-302`; `app/Services/AI/BytePlus/Images/AbstractBytePlusImageModelDriver.php:313-316`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:49-53`
- **Evidence** — `aspect_ratio` validation accepts any digit-only `WIDTH:HEIGHT` pair with no magnitude, ratio, or area bound. `CanonicalResolutionTier::toDimensions()` multiplies the tier side by the ratio and returns those integers. Provider drivers that adapt `resolution` to `dimensions` copy that result into normalized `dimensions`; Recraft then forwards it as the provider `size` string.
- **Impact** — A compact request such as `resolution=4k&aspect_ratio=1000000:1` can produce normalized dimensions around `4096000000x4096` and send that size to providers that accept explicit dimensions. That can cause provider-side validation churn, abnormal upstream errors, oversized work attempts if a provider honors it, and misleading persisted effective payloads. This is a new amplification path from symbolic resolution plus ratio, even though explicit dimensions already needed separate bounds.
- **False-positive notes** — Many providers will reject impossible dimensions, and PHP integers can hold the derived values on 64-bit systems. The risk is the application now creates and dispatches impossible sizes instead of rejecting them before transport.
- **Remediation** — Bound `aspect_ratio` numerator, denominator, derived width, derived height, and total pixels before `toDimensions()` can return a size. Prefer driver-declared max size/area limits. Reject impossible ratios before routing or provider normalization. Add tests for extreme landscape and portrait ratios on Recraft, Fal, BFL, BytePlus, and Vertex dimensions-adaptation paths.

### Low

#### 🟡 risk: compatibility validation leaks concrete provider routing details

- **Location** — `app/Services/AI/Routing/ImageRouter.php:71-97`; `app/Services/AI/Routing/ImageRouter.php:210-217`; `tests/Unit/Services/AI/Routing/ImageRouterTest.php:125-152`
- **Evidence** — When no candidate is compatible, the router builds a public validation message containing every concrete model code, provider slug, unsupported fields, and missing required fields. Tests only assert field-specific error keys, not a sanitized message.
- **Impact** — Clients can enumerate internal concrete model mappings, provider availability, and compatibility reasons for each route candidate. That exposes routing inventory and provider constraints that were previously server-side implementation detail, and gives attackers better targeting data for provider-pinned abuse or cost-shaping attempts.
- **False-positive notes** — Provider slugs and model aliases are not credentials, and clients can infer some provider support from successful requests. The regression is direct exposure of concrete provider-bound model codes and per-candidate failure reasons in the public error envelope.
- **Remediation** — Keep field-specific validation keys, but return a generic client message. Log per-candidate details server-side with safe metadata. Add tests that the public validation message does not contain concrete model codes, provider slugs, or candidate lists.

## Remediation timeline

1. Fix silent resolution drop before enabling canonical size adaptation for aspect-only or dimensions-adapted models.
2. Add derived-size bounds before sending adapted dimensions to providers.
3. Sanitize router compatibility messages after field-specific error keys are preserved.

## Validation notes

Retest `resolution=2k` and `resolution=5k` against OpenAI/Replicate aspect-only models and Recraft/Fal/BFL/BytePlus/Vertex dimensions-adapted models; expect rejection or explicit audited fallback, not silent default sizing. Retest extreme `aspect_ratio` values such as `1000000:1` and `1:1000000`; expect 422 before provider dispatch. Retest incompatible router requests and assert public errors do not contain concrete model codes, provider slugs, or candidate lists. Source review only. No Docker, Sail, scanner, network validation, active endpoint tests, queue workers, migrations, or provider calls run.
