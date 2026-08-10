---
status: completed
created_at: 2026-06-07
reviewer: security-review-specialist
target: GPT Image follow-up adaptation delta
scope: Focused security review of requested GPT Image OpenAI and Replicate model-driver changes plus referenced request, router, helper, and test context.
supporting_docs:
  - git status --short and focused git diff for requested files
  - substrate/traces/reviews/2026-06-07-canonical-resolution-adaptation-security.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
topic: security review for GPT Image resolution and dimension adaptation follow-up
---

## Summary

One medium integrity risk found. The new GPT Image `resolution -> quality_mode` path is limited to the intended GPT Image 1.5 and GPT Image 2 drivers, but the same follow-up delta now accepts `dimensions` on GPT models and can dispatch a different size/aspect than the effective payload records.

## Scope and methodology

Reviewed current git status, focused diff, requested model-driver and test files, referenced request/router/helper files, relevant directives, and existing review threads. Source and diff review only. No Docker, Sail, scanner, network validation, active endpoint tests, queue workers, migrations, or provider calls run.

## Findings by severity

### Medium

#### 🟡 risk: GPT Image dimension adaptation can persist one size intent but dispatch another

- **Location** — `app/Services/AI/Base/AbstractModelDriver.php:72-74`; `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:217-220`; `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:296-310`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:45-48`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:333-347`; `app/Services/AI/Replicate/Images/GptImage2.php:17`; `app/Services/AI/Replicate/Images/GptImage2.php:106-113`; `app/Services/AI/Replicate/Images/GptImage2.php:177-185`; `tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php:303-327`; `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:718-728`
- **Evidence** — `deterministicAdaptationPath('dimensions')` allows unsupported `dimensions` whenever a driver lists `aspect_ratio`. OpenAI GPT normalization derives aspect ratio from dimensions only when no supported `aspect_ratio` is already present, then keeps `dimensions` in the normalized effective payload even though provider payload size is built only from `aspect_ratio`. Replicate GPT Image 2 derives dimensions through the base `supportedAspectRatios()` list, which includes `4:3`, `3:4`, `16:9`, and `9:16`; `GptImage2::resolveAspectRatioValue()` later accepts only `1:1`, `3:2`, and `2:3` and falls all other values back to `1:1`. Tests cover happy-path dimension adaptation but not conflicting `dimensions` plus `aspect_ratio` or unsupported derived ratios.
- **Impact** — Client size intent, persisted effective payload, provider dispatch, and price/audit data can diverge. Example: OpenAI GPT with square `dimensions` plus `aspect_ratio=3:2` dispatches non-square size because `aspect_ratio` wins, despite the canonical contract saying `dimensions` is authoritative. Replicate GPT Image 2 with `dimensions=1024x768` can normalize to `4:3` while the provider payload falls back to `1:1`. This creates silent parameter loss and billing or integrity mismatches.
- **False-positive notes** — The `resolution -> quality_mode` override itself is constrained to the four GPT Image drivers via `supportsResolutionAsQualityMode()`, and public validation now restricts resolution tiers. This finding is the adjacent GPT `dimensions -> aspect_ratio` adaptation introduced in the same scoped delta.
- **Remediation** — Make `dimensions` authoritative for GPT dimension adaptation. For OpenAI, derive provider aspect/size from `dimensions` whenever `dimensions` is present, or reject conflicting `dimensions` plus `aspect_ratio` when exact representation is impossible. For Replicate GPT Image 2, override `supportedAspectRatios()` to the same `SUPPORTED_ASPECT_RATIOS` set or persist the post-fallback provider ratio. Add regression tests for OpenAI `dimensions` plus conflicting `aspect_ratio`, and Replicate GPT Image 2 dimensions that derive to `4:3`.

## Remediation timeline

1. Fix OpenAI GPT dimension precedence before accepting `dimensions` with explicit `aspect_ratio`.
2. Align Replicate GPT Image 2 derived ratio support with provider payload support.
3. Add regression tests for conflicting and unsupported dimension-derived ratio cases.

## Validation notes

Retest OpenAI GPT Image 1.5 and GPT Image 2 with `dimensions=1024x1024` plus `aspect_ratio=3:2`; expected behavior is reject or dispatch square with matching effective payload and price. Retest Replicate GPT Image 2 with `dimensions=1024x768`; expected behavior is reject, map to a supported ratio explicitly, or persist the exact provider ratio sent upstream. Source review only. No Docker, Sail, scanner, network validation, active endpoint tests, queue workers, migrations, or provider calls run.
