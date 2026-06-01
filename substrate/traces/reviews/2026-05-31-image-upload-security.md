---
status: completed
created_at: 2026-05-31
updated_at: 2026-05-31
reviewer: security-review-specialist
target: image upload and upload_id generation flow
scope: app/Actions/v1/Image/Generate.php, app/Actions/v1/Image/Upload.php, image upload/generation requests/resources/models, upload migration, prune command, routes, scoped tests, image directives, and directly referenced persistence/provider behavior
supporting_docs:
  - git status --short, run locally in session
  - git diff -- scoped image upload files, run locally in session
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-05-30-tests-image-generate-endpoint.md
git_commit: 4ebc2bf
branch: feature/base-and-replicate
topic: security review for image upload endpoint and upload_id inputs
---

## Summary

Two medium-risk issues and one low-risk issue found. Main risk: `upload_id` hides raw bytes from `request_payload`, but generation still copies uploaded image bytes into `effective_payload`, so 24-hour upload retention does not hold for database copies. Second risk: small `upload_id` generation bodies can expand into large in-memory, database, and provider payloads. Low residual: upload IDs have no owner or auth scope, though production exposure is currently blocked by `env.local_testing`.

## Scope and methodology

Reviewed current session status, scoped diff, listed files, directly referenced DTO/model-driver/persistence code, route middleware, existing review threads, and repository directives. Used source and diff reading only. No Docker, scanner, live provider calls, migrations, queues, active endpoint tests, or target network tests run. Network use was limited to syncing markdownlint config per repository workflow.

## Findings by severity

### Medium

#### 🟡 risk: `upload_id` resolution persists raw uploaded images past 24-hour retention

- **Location** — `app/Actions/v1/Image/Generate.php:39-51`; `app/Actions/v1/Image/Generate.php:79-92`; `app/Services/AI/Data/Requests/ImageGenerationRequestData.php:36-40`; `app/Console/Commands/PruneExpiredArtifacts.php:116-145`; `database/migrations/2026_05_30_143017_create_image_generation_requests_table.php:22-23`; `substrate/directives/images/DRC-canonical-image-generation-contract.md:167-172`
- **Evidence** — Upload flow stores file for 24 hours, and directive says expired `upload_id` is invalid after that window. Generation reads the stored upload with `$disk->get($upload->file_path)`, converts it to base64, and passes that as `InputImageType::Base64`. The action then persists `$normalized->toArray()` into `effective_payload`. `ImageGenerationRequestData::toArray()` includes each image `payload`. Prune deletes expired upload files/rows only; it does not scrub `image_generation_requests.effective_payload`.
- **Impact** — Uploaded input images can remain in database rows and backups after upload files expire. This breaks 24-hour upload retention and increases sensitive-image exposure to DB readers, dumps, logs, and future admin/status features.
- **False-positive notes** — `request_payload` now stores only the caller `upload_id`, not raw bytes, and tests assert that. Problem remains in `effective_payload`. Real image routes are still production-gated by `env.local_testing`, reducing current external exposure.
- **Remediation** — Keep upload bytes transient. Persist only `upload_id`, reference, MIME, dimensions, hash, and `input_megapixels` in `effective_payload`; never persist base64 payloads. Build provider payload from an in-memory DTO or temporary private artifact. Add tests that generation with `upload_id` leaves no raw base64 in `request_payload` or `effective_payload`, and add a retention/scrub test if raw bytes ever need temporary storage.

#### 🟡 risk: `upload_id` bypasses generation payload-size bounds and can amplify memory, database, and provider payloads

- **Location** — `app/Http/Requests/v1/Image/UploadRequest.php:21-23`; `app/Http/Requests/v1/Image/GenerateRequest.php:37-39`; `app/Http/Requests/v1/Image/GenerateRequest.php:151-196`; `app/Actions/v1/Image/Generate.php:79-92`; `app/Actions/v1/Image/Generate.php:39-54`
- **Evidence** — Upload accepts one file up to 10 MiB. Generate accepts up to 10 input images, but for `upload_id` it validates only ULID format, existence, expiry, and file presence. It does not check each referenced upload size, total resolved bytes, pixel dimensions, or base64-expanded size. The action reads each upload fully, base64-encodes it, normalizes it, persists it, and submits the provider payload.
- **Impact** — A small generation request containing ten upload IDs can expand to about 100 MiB of binary reads and about 133 MiB of base64 plus JSON overhead, before provider transport. This can exhaust PHP memory, hit database JSON/packet limits, create large rows, or send oversized provider requests. Body-size limits on the generation request do not help because the body contains only IDs.
- **False-positive notes** — Upload request limits and PHP/proxy limits cap each multipart upload. They do not cap one later generation request that references many already-stored uploads. Current production route gate lowers public abuse risk.
- **Remediation** — Enforce a per-generation aggregate byte budget after resolving upload IDs, before file reads and record creation. Bound pixel dimensions and frame counts for GIF if GIF remains allowed. Prefer temporary provider-readable artifacts or streaming helpers over base64 embedding. Add tests for many near-limit upload IDs expecting 422 and no `ImageGenerationRequestRecord` creation.

### Low

#### 🟡 risk: `upload_id` has no owner scope or auth boundary

- **Location** — `routes/api.php:22-25`; `app/Http/Requests/v1/Image/UploadRequest.php:11-14`; `app/Http/Requests/v1/Image/GenerateRequest.php:14-17`; `database/migrations/2026_05_31_181112_create_image_upload_records_table.php:14-20`; `app/Http/Resources/v1/Image/ImageUploadResource.php:17-22`; `app/Http/Requests/v1/Image/GenerateRequest.php:171-191`; `app/Actions/v1/Image/Generate.php:70-92`
- **Evidence** — Image routes are gated by `env.local_testing`, but not by auth or throttle. Upload and generation requests both authorize `true`. `image_uploads` has no user, tenant, or owner column. Upload response returns the raw upload ID. Generation validates and loads an upload by primary key only, with no caller scope check.
- **Impact** — Anyone with a live upload ID can use that image in generation. ULID guessing is not realistic, but leaked IDs from logs, clients, or shared test systems become bearer references. If these routes later gain normal user auth, ownership still cannot be enforced with the current schema.
- **False-positive notes** — `RequireDevelopmentOrTestingEnvironment` blocks this route group outside `local` and `testing`, so no normal production exposure was found. This is an access-design gap, not blind enumeration.
- **Remediation** — Before production exposure, add `auth:sanctum` or equivalent, per-user quotas/throttle, and `user_id`/`tenant_id` columns on `image_uploads`. Scope lookup to the authenticated owner in both request validation and action resolution. Consider one-time or generation-bound upload tokens for sensitive inputs.

## Remediation timeline

1. Fix medium retention leak first: stop persisting raw upload bytes in `effective_payload` and add regression tests.
2. Fix medium payload amplification next: enforce resolved aggregate bytes/dimensions before generation record creation and provider dispatch.
3. Fix low auth/ownership gap before any production exposure or shared staging use.

## Validation notes

Retest upload plus generation using `upload_id` and assert `request_payload` and `effective_payload` contain only IDs/metadata, not base64 image bytes. Retest pruning after 24 hours and assert upload file/row are deleted and no database copy of raw uploaded content remains. Retest ten near-limit upload IDs and expect 422 before provider dispatch and before generation record creation. Retest cross-user or cross-token upload ID reuse after auth/ownership exists and expect 403 or 422. Confirm `/api/v1/images/uploads` still returns 404 outside `local` and `testing`.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- `upload_id` resolution persists raw uploaded images past 24-hour retention (medium): resolved. `Generate` now stores caller-validated input in `request_payload` and passes upload-backed DTOs through `InputImageData::toArray()`, which emits `type: upload_id` plus metadata when `uploadId` is set. Evidence: `app/Actions/v1/Image/Generate.php:48`, `app/Actions/v1/Image/Generate.php:122-128`, `app/Actions/v1/Image/Generate.php:163`, `app/Services/AI/Data/Requests/InputImageData.php:24-30`, `tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php:239-251`. Raw upload bytes still exist transiently in memory/provider transport, but no request/effective payload persistence path found.
- `upload_id` bypasses generation payload-size bounds and can amplify memory, database, and provider payloads (medium): resolved for aggregate upload bytes, including duplicate upload IDs. `Generate` collects every `upload_id`, loads matching records once, then sums size for every occurrence before file reads, record creation, and provider submission. Evidence: `app/Actions/v1/Image/Generate.php:68-94`, `app/Actions/v1/Image/Generate.php:113-124`, `app/Actions/v1/Image/Generate.php:163`, `tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php:357-389`, `tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php:430-460`.
- `upload_id` has no owner scope or auth boundary (low): unresolved. Image routes remain gated only by `env.local_testing`; upload and generation requests still authorize all callers; `image_uploads` has no owner column; generation resolves uploads by primary key only; status lookup also returns records by route model binding only. Evidence: `routes/api.php:22-25`, `app/Http/Middleware/RequireDevelopmentOrTestingEnvironment.php:15-16`, `app/Http/Requests/v1/Image/UploadRequest.php:11-14`, `app/Http/Requests/v1/Image/GenerateRequest.php:14-17`, `database/migrations/2026_05_31_181112_create_image_upload_records_table.php:14-20`, `app/Http/Requests/v1/Image/GenerateRequest.php:171-191`, `app/Actions/v1/Image/Generate.php:76-80`, `app/Actions/v1/Image/Get.php:20-22`.

### New findings

None.

### New validation notes

Source review only. No Docker, scanner, Sail tests, provider calls, or active endpoint tests run. Network use was limited to markdownlint config sync. Retest with Sail: upload file, generate with that `upload_id`, then assert `request_payload` and `effective_payload` contain no base64/raw bytes. Retest six 10 MiB upload IDs and repeated 40 MiB upload ID; both must return 422 before `ImageGenerationRequestRecord` creation. Retest route access outside `local` and `testing` remains 404 until real auth, ownership scope, quotas, and throttles exist.
