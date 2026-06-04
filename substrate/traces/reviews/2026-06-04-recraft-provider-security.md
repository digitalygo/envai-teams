---
status: completed
created_at: 2026-06-04
updated_at: 2026-06-04
reviewer: security-review-specialist
target: Recraft image provider integration
scope: app/Providers/AiServiceProvider.php, app/Services/AI/Helpers/BinaryImageConverter.php, config/services.php, .env.example, app/Services/AI/Recraft/**, scoped Recraft tests, Recraft model-catalog additions, and existing artifact finalization paths used by Recraft outputs
supporting_docs:
  - git status --short and focused Recraft git diff run locally in session
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-06-03-image-model-catalog-security.md
git_commit: c4fe4c0
branch: feature/base
topic: security review for Recraft provider changes
---

## Summary

Two Recraft risks found. Medium: vector SVG outputs are trusted and stored as public same-origin artifacts without sanitization or safe delivery controls. Low: inline `b64_json` outputs decode before any per-image or aggregate size cap. No raw Recraft credential exposure found in `.env.example`, `config/services.php`, tests, or provider registration.

## Scope and methodology

Reviewed current dirty-tree status, focused tracked diff, untracked Recraft provider/model/test files, Recraft-related model catalog additions, provider registration/config/env, shared binary conversion, artifact storage, result finalization, and relevant directives/review threads. Source and diff review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, network, or target-network tests run.

## Findings by severity

### Medium

#### 🟡 risk: Recraft vector SVG artifacts are stored public without sanitization

- **Location** — `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php:386-419`; `app/Services/AI/Helpers/BinaryImageConverter.php:13-17`; `app/Services/AI/Helpers/BinaryImageConverter.php:30-35`; `app/Services/AI/Helpers/BinaryImageConverter.php:47-52`; `app/Services/AI/Lifecycle/ArtifactStorageService.php:125-165`; `config/filesystems.php:41-45`; `tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php:281-319`; `tests/Feature/Http/Actions/v1/Image/RecraftGenerateActionTest.php:322-357`
- **Evidence** — Recraft vector normalization marks provider `b64_json` and URL outputs as `image/svg+xml` / `svg`. `BinaryImageConverter::toFormat()` returns SVG bytes unchanged and maps SVG MIME/format as first-class output. Artifact storage writes those bytes to the public disk and returns `public_url`; the public disk URL is under `APP_URL/storage`. Feature tests lock this behavior by asserting Recraft SVG URL and `b64_json` outputs persist with `mime_type = image/svg+xml` and `format = svg`. No sanitizer, script stripping, external-reference stripping, `Content-Disposition: attachment`, separate static domain, or SVG-specific CSP appears in this path.
- **Impact** — A malicious or compromised Recraft response, malicious compatible `RECRAFT_BASE_URL`, or prompt-induced active SVG can become a same-origin public artifact. If a client opens the returned `public_url` directly or embeds it with an active context such as `object` or `iframe`, SVG script or external references can run in the artifact origin. Impact can include stored XSS against any UI sharing that origin, credential/token access where browser storage or cookies exist, and cross-origin requests from the application origin.
- **False-positive notes** — Browser scripts generally do not execute when SVG is loaded through a plain `<img>` tag. Current image routes remain `env.local_testing` gated. Existing public artifact links are a known design residual; Recraft newly makes active SVG an expected generated artifact type. Actual execution also depends on web server MIME/CSP behavior, not exercised in this source-only review.
- **Remediation** — Treat SVG as untrusted active content. Prefer rasterizing vector output before public storage. If SVG must remain supported, sanitize with a hardened SVG sanitizer that removes scripts, event handlers, external references, foreign objects, and unsafe URLs; serve SVG from a separate cookieless static origin with restrictive CSP and `Content-Disposition: attachment`; or keep SVG on private storage behind an authenticated/signed download route. Add tests with scripted SVG proving the artifact is sanitized, rasterized, or delivered as attachment from a safe origin.

### Low

#### 🟡 risk: Recraft inline `b64_json` has no pre-decode or aggregate size cap

- **Location** — `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php:77-83`; `app/Services/AI/Recraft/Images/AbstractRecraftImageModelDriver.php:395-405`; `app/Services/AI/Lifecycle/ArtifactStorageService.php:33-41`; `app/Services/AI/Lifecycle/ArtifactStorageService.php:125-156`; `tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php:418-439`; `tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php:460-478`
- **Evidence** — Recraft allows `number_of_images` from 1 to 6. `normalizeSuccess()` calls `base64_decode($b64, true)` on every `b64_json` before any estimated decoded-size check, then stores decoded bytes in `GeneratedImageData`. Artifact storage writes inline binary payloads directly and has no per-image or aggregate inline-output cap in that path. Recraft tests cover normal SVG and raster `b64_json`, but no oversized or many-near-limit responses.
- **Impact** — A bad Recraft-compatible upstream, compromised provider path, or malformed 2xx response can force large base64 allocations before Envai can reject output. Multiple returned images can multiply memory and disk pressure and kill queue workers before normal failure handling. Severity is low because official Recraft responses should be bounded and the risk sits at the provider boundary, not direct unauthenticated client input.
- **False-positive notes** — URL downloads have a shared 50 MB body limit after the HTTP body is read. This finding targets inline `b64_json`, where Recraft decodes before any guard and bypasses the URL-download limit.
- **Remediation** — Estimate decoded bytes from base64 length before `base64_decode()`. Enforce per-image and aggregate decoded-byte caps for one Recraft response, aligned with storage and product limits. Return a sanitized terminal failure such as `recraft_inline_image_too_large` without storage. Add tests for one oversized `b64_json` and six near-limit `b64_json` items.

## Remediation timeline

1. Fix SVG handling before exposing Recraft vector artifacts to browsers or any UI that opens stored `public_url` values.
2. Add Recraft inline-output size caps before enabling custom Recraft-compatible base URLs or high-volume vector/raster generation.

## Validation notes

Retest Recraft vector URL and `b64_json` outputs with scripted SVG, event handlers, external references, and `foreignObject`; expect rasterization, sanitized SVG, private delivery, or attachment delivery from a safe origin. Retest Recraft oversized inline outputs before decode: one huge `b64_json` and six near-limit images should fail with sanitized terminal error and no stored artifact. Recheck credential redaction on Recraft connection and 4xx/5xx paths. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, network, or target-network tests run.
