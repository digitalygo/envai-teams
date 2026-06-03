---
status: completed
created_at: 2026-06-02
updated_at: 2026-06-02
reviewer: security-review-specialist
target: direct OpenAI image provider
scope: focused review of scoped OpenAI provider driver, OpenAI image model drivers, OpenAI registration, OpenAI config/env/Compose wiring, and scoped OpenAI tests
supporting_docs:
  - git status --short and focused git diff run locally in session
  - substrate/traces/reviews/2026-06-02-vertex-local-async-security.md
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
  - substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
git_commit: f43ad8b
branch: feature/base
topic: security review for direct OpenAI image provider
---

## Summary

Two low OpenAI-specific risks found. Inline `b64_json` output size checks run after decode and have no aggregate cap. Direct OpenAI GPT-image models allow up to ten images but always return no price data, creating billing/audit drift versus existing GPT-image provider paths.

## Scope and methodology

Reviewed scoped working-tree status, focused diff, untracked OpenAI source and tests, OpenAI registration/config/env/Compose wiring, direct output normalization, existing review threads, and queue-backed local-async interaction context. Source and diff review only. Network used only to sync Markdown lint config. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Findings by severity

### Low

#### 🟡 risk: OpenAI inline output size guard runs after decode

- **Location** — `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:31`; `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:401-407`; `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:411-430`; `app/Services/AI/OpenAI/Images/GptImage2.php:69`; `app/Services/AI/OpenAI/Images/GptImage15.php:70`
- **Evidence** — The model driver declares `MAX_INLINE_IMAGE_BYTES` as 25 MB per image, but `normalizeSuccess()` calls `base64_decode($b64Json, true)` before the estimated-size guard. Only after allocation does it compare estimated and decoded sizes to the limit. Both OpenAI model schemas allow `number_of_images` from 1 to 10.
- **Impact** — A bad OpenAI-compatible upstream, compromised proxy, or malformed 2xx response can force large base64 allocation before Envai rejects the image. Multiple returned images can multiply memory pressure and worker kill risk before normal failure handling. Accepted images then continue to downstream artifact storage, so aggregate output remains uncapped.
- **False-positive notes** — Official OpenAI responses are expected to stay within model output limits, and the guard catches oversize images after decode. Risk is provider-boundary availability/storage hardening, especially with configurable base URLs and multi-image output.
- **Remediation** — Check estimated decoded bytes before `base64_decode()`. Add aggregate decoded-byte and image-count caps for one provider response. Return a terminal sanitized failure such as `openai_inline_image_too_large` without storage. Add tests for one oversized `b64_json` and many near-limit `b64_json` entries.

#### 🟡 risk: direct OpenAI generations are not priced

- **Location** — `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:231-233`; `app/Services/AI/OpenAI/Images/GptImage2.php:69`; `app/Services/AI/OpenAI/Images/GptImage2.php:111-113`; `app/Services/AI/OpenAI/Images/GptImage15.php:70`; `app/Services/AI/OpenAI/Images/GptImage15.php:112-114`
- **Evidence** — OpenAI payload mapping sends `number_of_images` as `n`. Both direct OpenAI model schemas allow up to 10 images. `GptImage2::calculatePrice()` and `GptImage15::calculatePrice()` always return `null`.
- **Impact** — Direct OpenAI spend can bypass price fields, chargeback, audit reporting, or quota logic that depends on stored price data. This is a parity regression for the shared GPT-image canonical models, where existing non-direct model drivers already calculate per-image price. A fallback or explicit `providers: ["openai"]` request can create real upstream cost with no recorded price.
- **False-positive notes** — No secret leak or direct data exposure found. Risk matters only if Envai uses price fields for billing, quotas, cost controls, or provider spend reports. OpenAI pricing can change, so stale hard-coded rates are also a risk.
- **Remediation** — Implement `calculatePrice()` for both direct OpenAI models using a versioned/config-backed rate table keyed by model, quality mode, and image count. If pricing is unknown, cap `number_of_images` or mark the request non-billable explicitly and alert. Add success tests that assert price fields for `number_of_images` 1 and 10 on both direct models.

## Remediation timeline

1. Fix inline output pre-decode and aggregate caps before enabling custom OpenAI-compatible base URLs or large `n` values.
2. Add direct OpenAI price calculation before relying on provider spend, chargeback, quota, or fallback audit reports.

## Validation notes

Retest a faked OpenAI 2xx with oversized `b64_json` and expect terminal failure before decode/storage. Retest many near-limit images and expect aggregate cap enforcement. Retest direct `gpt-image-2` and `gpt-image-1.5` successes with `number_of_images` 1 and 10 and expect non-null price fields. Source review only. Network used only to sync Markdown lint config. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Update: 2026-06-02 by security-review-specialist

### Prior finding status

- OpenAI inline output size guard runs after decode (low): resolved — `normalizeSuccess()` now estimates each `b64_json` and aggregate bytes before any `base64_decode()` call at `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:416-455`, decodes after caps at `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:457-497`, fails oversized responses with `openai_inline_image_too_large` at `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:366-379`, and covers per-image plus aggregate paths in `tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php:1109-1164`.
- Direct OpenAI generations are not priced (low): resolved — `GptImage2::calculatePrice()` and `GptImage15::calculatePrice()` now return `PriceData` at `app/Services/AI/OpenAI/Images/GptImage2.php:111-155` and `app/Services/AI/OpenAI/Images/GptImage15.php:112-156`, use supported standard sizes from `app/Services/AI/OpenAI/Images/AbstractOpenAIImageModelDriver.php:25-29`, and cover one-image plus ten-image responses in `tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php:1190-1363`.

### New findings

None.

### New validation notes

Reviewed focused working-tree status, focused diff, scoped OpenAI source/config/env/Compose/tests, prior review thread, and OpenAI pricing docs. Source review only. Network used for OpenAI pricing-doc lookup and Markdown lint-config sync. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.
