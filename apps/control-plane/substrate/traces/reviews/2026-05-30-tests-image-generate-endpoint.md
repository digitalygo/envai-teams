---
status: completed
created_at: 2026-05-30
updated_at: 2026-05-30
reviewer: security-review-specialist
target: POST /api/v1/tests/images/generate
scope: routes/api.php; app/Actions/v1/Tests/Images/GenerateImageAction.php; app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php; app/Http/Resources/v1/Tests/Images/GenerateImageResource.php; tests/Feature/Http/Actions/v1/Tests/Images/GenerateImageActionTest.php; .gitignore status-trace change
supporting_docs:
  - git status --short, run locally in session
  - git diff -- scoped files, run locally in session
git_commit: 4cedd02
branch: alpha
topic: security review for dry-run image-generation test endpoint
---

## Summary

Two medium-risk issues found. Endpoint is dry-run and does not call external providers or persist uploads, but it is exposed as an unauthenticated API route and accepts multipart image uploads without file-count or aggregate-size limits. One low-risk future-hardening issue found for `model_code` allowlisting before provider integration.

## Scope and methodology

Reviewed session status, scoped diff, route registration, action, form request, resource, tests, `.gitignore`, Laravel route/middleware context, and upload validation behavior. No Docker, scanner, network, or active endpoint tests run. No secrets reviewed or exposed.

## Findings by severity

### Medium

#### 🟡 risk: public test upload endpoint has no auth, environment gate, or endpoint throttle

- **Location** — `routes/api.php:14-15`; `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:11-13`; `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:22-24`
- **Evidence** — `Route::post('/images/generate', GenerateImageAction::class)` is registered under `/api/v1/tests` with no route middleware. `authorize()` returns `true`. Request accepts uploaded image files and a prompt.
- **Impact** — If this route ships in a public environment, any client can send multipart image uploads to a test-only endpoint. Abuse can consume bandwidth, PHP upload temp disk, and validation CPU. Future provider integration could also turn the same unauthenticated path into spend or abuse risk.
- **False-positive notes** — Current action returns metadata only. No external provider call, storage write, shell use, SQL query, SSRF sink, or HTML response found in `GenerateImageAction.php:30-48` and `GenerateImageResource.php:17-24`.
- **Remediation** — Remove this route from production, or guard it with environment gating and authentication. Add endpoint-specific throttling, for example `auth:sanctum` plus a named throttle. Keep provider calls disabled unless server-side auth and quota checks pass.

#### 🟡 risk: upload validation lacks file-count and aggregate-size bounds

- **Location** — `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:22-23`
- **Evidence** — `files` uses `required|array|min:1`. `files.*` limits each file to `max:10240`, but no `max` exists on the array itself.
- **Impact** — Attackers can send many valid image parts, each up to 10 MB, until upstream limits stop the request. This amplifies temp-disk, memory, bandwidth, and image-validation CPU use.
- **False-positive notes** — PHP, web server, or reverse-proxy limits may cap total body size, but app code does not enforce a predictable business limit.
- **Remediation** — Add array count limit, for example `files => ['required', 'array', 'min:1', 'max:4']`. Align `max_file_uploads`, `post_max_size`, reverse-proxy body size, and tests with intended limit.

### Low

#### 🟡 risk: `model_code` accepts arbitrary provider-like strings

- **Location** — `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:25`; `app/Actions/v1/Tests/Images/GenerateImageAction.php:44`
- **Evidence** — Validation only requires `model_code` to be a string with max length 255. Action returns that value unchanged.
- **Impact** — Not exploitable while endpoint is metadata-only. If reused for provider calls, arbitrary user-selected model identifiers can bypass intended provider/model policy or trigger higher-cost models.
- **False-positive notes** — No provider call exists in this diff. Current behavior is reflection in JSON only.
- **Remediation** — Before provider integration, replace free-form string with enum or `Rule::in([...])` allowlist. Add tests for rejected model codes.

## Remediation timeline

1. Fix medium issues before production exposure: gate/auth/throttle endpoint and add file-count/aggregate limits.
2. Fix low issue before any external provider call: restrict `model_code` to approved values.

## Validation notes

Retest with unauthenticated request and confirm 401/403 or 404 in production mode. Retest repeated requests and confirm throttle response. Retest uploads above file-count and body-size policy and confirm 422 or upstream rejection. Retest unsupported `model_code` and confirm 422 before provider integration.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Public test upload endpoint has no auth, environment gate, or endpoint throttle (medium): partially resolved — `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:11-13` now denies production, and `routes/api.php:15` adds `throttle:10,1`. Route still has no auth and remains enabled outside production.
- Upload validation lacks file-count and aggregate-size bounds (medium): resolved — `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:22-23` caps `files` at four items and each file at 10 MiB. `tests/Feature/Http/Actions/v1/Tests/Images/GenerateImageActionTest.php:195-214` covers count overflow.
- `model_code` accepts arbitrary provider-like strings (low): unresolved — `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:25` still accepts any string up to 255 bytes, and `app/Actions/v1/Tests/Images/GenerateImageAction.php:44` returns it unchanged. Current action is metadata-only.

### New findings

No new independent findings. Residual low risk remains for unauthenticated non-production access if those environments are internet-reachable.

#### Low

##### 🟡 risk: test upload endpoint remains public in non-production

- **Location** — `routes/api.php:14-15`; `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:11-13`; `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:22-25`
- **Evidence** — Route is registered for all environments with `Route::post('/images/generate', GenerateImageAction::class)->middleware('throttle:10,1')`. `authorize()` returns `true` for every non-production environment. Request allows up to four image files, 10 MiB each, plus a 5,000-character prompt and 255-character model code.
- **Impact** — If staging, demo, or QA is internet-reachable, unauthenticated clients can still consume upload bandwidth, PHP temp storage, and image-validation CPU within throttle limits. Production exposure is blocked by the current gate.
- **False-positive notes** — Action only returns metadata. No provider call, storage write, shell execution, SQL query, SSRF sink, deserialization, or HTML response found in `app/Actions/v1/Tests/Images/GenerateImageAction.php:30-48` and `app/Http/Resources/v1/Tests/Images/GenerateImageResource.php:17-24`.
- **Remediation** — Keep endpoint limited to private test networks, or add `auth:sanctum`, a signed internal token, or a config flag that disables the route except in `local`/CI.

##### 🟡 risk: `model_code` remains free-form before provider integration

- **Location** — `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:25`; `app/Actions/v1/Tests/Images/GenerateImageAction.php:44`
- **Evidence** — Validation uses `['required', 'string', 'max:255']`; action returns the supplied value unchanged.
- **Impact** — Not exploitable in current metadata-only flow. If reused for real image generation, arbitrary model IDs can bypass model policy or select higher-cost providers.
- **False-positive notes** — No network/provider call exists in current action.
- **Remediation** — Before provider integration, use an enum or `Rule::in([...])` allowlist and reject unsupported model codes with 422.

### New validation notes

Confirm production `APP_ENV=production` returns 403 for this route. Confirm request five or more files returns 422. Confirm repeated requests hit `throttle:10,1`. If non-production remains public, confirm auth or network controls exist outside application code.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Public test upload endpoint has no auth, environment gate, or endpoint throttle (medium): resolved — `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:11-13` now allows only `local` and `testing`; `routes/api.php:15` keeps `throttle:10,1`.
- Upload validation lacks file-count and aggregate-size bounds (medium): resolved — `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:22-23` caps `files` at four items and each file at 10 MiB.
- `model_code` accepts arbitrary provider-like strings (low): resolved as current-state false positive — `app/Actions/v1/Tests/Images/GenerateImageAction.php:30-48` only returns metadata, with no provider call, network call, spend sink, storage write, or shell execution.
- Test upload endpoint remains public in non-production (low): resolved — `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php:11-13` now restricts access to `local` and `testing`, not every non-production environment.

### New findings

None.

### New validation notes

Final scoped review found no remaining exploitable finding. Retest denial with any non-`local`/`testing` `APP_ENV`, local/testing success, five-file upload rejection, and throttle response after ten requests per minute.
