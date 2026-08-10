---
status: completed
created_at: 2026-06-07
updated_at: 2026-06-07
reviewer: security-review-specialist
target: input-image generation validation delta
scope: focused review of runtime-affecting input-image changes in Generate action, GenerateRequest, AI model drivers, routing, catalog, DTO rehydration, and related tests
supporting_docs:
  - git status --short and focused git diff run locally in session
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/traces/reviews/2026-05-31-image-upload-security.md
  - substrate/traces/reviews/2026-06-01-fal-nano-banana-edit-routing-security.md
git_commit: df1c4c1
branch: feature/images
topic: security review for singular input-image support
---

## Summary

One low-risk validation issue found. No SSRF regression, upload-id validation bypass, aggregate upload-budget bypass, hidden disabled-model routing path, or `model_settings` canonical-field shadowing path found in reviewed delta.

## Scope and methodology

Reviewed current session status, focused diffs, listed runtime files, related tests, image contract directive, provider registry/routing context, upload rehydration, and existing review threads. Source and diff review only. Network used only to sync Markdown lint config. No Docker, scanner, Sail tests, active endpoint tests, queues, migrations, or live provider calls run.

## Findings by severity

### Low

#### 🟡 risk: associative `input_images` keys can crash generation before provider dispatch

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:38-42`; `app/Actions/v1/Image/Generate.php:327-343`
- **Evidence** — `GenerateRequest` accepts `input_images` as any array and validates child `type`, `payload`, `reference`, and `mime_type`, but it does not require list-shaped numeric keys or an array rule on each item. A JSON object such as `"input_images": {"foo": {"type": "base64", "payload": "..."}}` can satisfy those rules. `Generate::buildInputImagesFromArray()` then iterates `$i => $img` and passes `$i` to `buildInputImageFromArrayItem(array $img, int $i, ...)`; string key `foo` violates the `int $i` parameter under strict types.
- **Impact** — A caller can turn a malformed-but-validly-shaped plural image object into an unhandled `TypeError`, producing a 500 response and log noise before provider dispatch. Current blast radius is low because real image routes remain local/testing-gated, and this path does not bypass SSRF checks, upload-id checks, or aggregate upload budget.
- **False-positive notes** — Singular fields are key-restricted objects and do not hit this exact crash path. URL and upload-id child validation still runs for array children, so no provider fetch or upload read bypass was found.
- **Remediation** — Enforce list shape before controller code: add Laravel `list` validation to `input_images`, add `input_images.*` as `array:type,payload,reference,mime_type`, and keep `buildInputImageFromArrayItem()` behind validated numeric indexes. Add a regression test for associative `input_images` expecting 422 and no provider HTTP call.

## Remediation timeline

1. Fix before shared staging or broader local/testing exposure: malformed client input should return 422, not 500.
2. Keep existing SSRF, upload-id, aggregate-budget, disabled-model, and `model_settings` regression tests as guardrails.

## Validation notes

Retest `POST /api/v1/images/generations` with `input_images` as a JSON object keyed by a string and expect 422. Retest list-shaped `input_images`, singular `input_image`, singular `upload_id`, aggregate upload budget across singular companion fields, disabled paired models, and `model_settings.input_image` shadowing; all should keep current expected behavior. No Docker, scanner, Sail tests, active endpoint tests, queues, migrations, or live provider calls run in this pass.

## Update: 2026-06-07 by security-review-specialist

### Prior finding status

- Associative `input_images` keys can crash generation before provider dispatch (low): resolved — `input_images` now requires list-shaped consecutive numeric keys and each item is key-restricted before controller dispatch. Evidence: `app/Http/Requests/v1/Image/GenerateRequest.php:38-43`, `app/Actions/v1/Image/Generate.php:237-240`, `app/Actions/v1/Image/Generate.php:327-342`, `tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php:995-1015`.

### New findings

No new findings in focused re-review.

### New validation notes

Source and diff review only. Verified Laravel `list` validation semantics against version-specific docs: array keys must be consecutive numbers from `0` to `count($array) - 1`. Reviewed singular/plural validation flow: mutual exclusion and companion checks at `app/Http/Requests/v1/Image/GenerateRequest.php:146-185`, singular URL/upload/base64 checks at `app/Http/Requests/v1/Image/GenerateRequest.php:304-412`, DTO construction at `app/Actions/v1/Image/Generate.php:237-285`, and router compatibility checks at `app/Services/AI/Routing/ImageRouter.php:186-224`. No Docker, scanner, Sail tests, active endpoint tests, queues, migrations, or live provider calls run in this pass.
