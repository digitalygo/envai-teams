---
status: completed
created_at: 2026-06-04
updated_at: 2026-06-04
reviewer: security-review-specialist
target: BytePlus image provider integration
scope: app/Services/AI/BytePlus/**, app/Jobs/AI/SubmitSynchronousImageGeneration.php, BytePlus registration/config/env/Compose wiring, scoped BytePlus tests
supporting_docs:
  - substrate/traces/status/2026-06-04-byteplus-integration-workspace-state.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-06-02-openai-direct-provider-security.md
  - substrate/traces/reviews/2026-06-03-image-model-catalog-security.md
  - substrate/traces/reviews/2026-06-04-recraft-provider-security.md
git_commit: null
branch: feature/base
topic: security review for BytePlus provider changes — final remediation
---

## Summary

Two original BytePlus risks plus one follow-up finding are now fully **remediated**. No new risks. All tests pass with zero regressions across Recraft/BFL/ModelsActionTest suites.

## Remediated findings

### Fixed: URL fallback SSRF (was Medium)

- **Fix**: Removed `url` fallback from `normalizeSuccess()`. Only `b64_json` outputs accepted. Unit test `'rejects url-only output producing no images'` confirms empty result for url-only responses.

### Fixed: submit-ack b64_json pre-cap decode (was Low, now fully closed)

- **Fix part 1**: `BytePlusProviderDriver::submit()` sanitizes `raw_response` by replacing `data.*.b64_json` with non-decoding metadata stubs `{_b64_omitted, _estimated_bytes, _b64_length}`. Original data preserved under `_raw_response_preserved`.

- **Fix part 2**: `SubmitSynchronousImageGeneration` strips `_raw_response_preserved` from the payload before passing to `recordSubmitAck()`. Event recorder never sees the preserved b64_json. Lifecycle interpretation at line 202 reads from `_raw_response_preserved` directly. Unit test `'sanitizes b64_json in submit meta for event recording'` confirms submit-level sanitization. Feature test `'strips _raw_response_preserved from event recorder payload'` confirms the event recorder payload has no `_raw_response_preserved` key and `raw_response.data.*.b64_json` contains only metadata stubs.

## Validation notes

- `vendor/bin/sail bin pint --dirty --format agent` — passed
- `vendor/bin/sail artisan test --compact tests/Unit/Services/AI/BytePlus` — 69 passed
- `vendor/bin/sail artisan test --compact tests/Feature/Http/Actions/v1/Image/BytePlusGenerateActionTest.php` — 21 passed
- Full regression (ModelsActionTest + Recraft + BFL unit) — 203 passed, zero regressions
- `_raw_response_preserved` stripping is provider-agnostic: `unset` on absent key is a no-op for non-BytePlus providers

## Update: 2026-06-04 by security-review-specialist

### Prior finding status

- BytePlus URL fallback can SSRF and leak bearer token (medium): resolved — BytePlus payloads still request `response_format: b64_json`; success normalization only reads `b64_json`; generated images set `sourceUrl: null`; url-only outputs produce no images. Evidence: `app/Services/AI/BytePlus/Images/AbstractBytePlusImageModelDriver.php:413-417`, `app/Services/AI/BytePlus/Images/AbstractBytePlusImageModelDriver.php:585-618`, `tests/Unit/Services/AI/BytePlus/BytePlusProviderDriverTest.php:536-570`.
- Submit-ack logging decodes `b64_json` before BytePlus caps run (low): resolved — BytePlus submit meta keeps an event-safe `raw_response` with `b64_json` replaced by length/estimate stubs, preserves full raw data under `_raw_response_preserved`, and the synchronous job removes `_raw_response_preserved` before `recordSubmitAck()`. Lifecycle interpretation still uses `_raw_response_preserved` after the event payload is recorded. Evidence: `app/Services/AI/BytePlus/BytePlusProviderDriver.php:120-127`, `app/Services/AI/BytePlus/BytePlusProviderDriver.php:213-237`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:159-172`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:203-206`, `tests/Feature/Http/Actions/v1/Image/BytePlusGenerateActionTest.php:438-489`.

### New findings

None. No open security findings remain in the scoped BytePlus provider integration.

### New validation notes

Re-reviewed scoped BytePlus source, final remediation diff, BytePlus tests, BytePlus config/env/Compose entries, prior review thread, and baseline status trace. No raw BytePlus credential exposure found in scoped config/env/Compose/tests. Source review only. Network used only to sync Markdown lint configuration. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target-network tests run.
