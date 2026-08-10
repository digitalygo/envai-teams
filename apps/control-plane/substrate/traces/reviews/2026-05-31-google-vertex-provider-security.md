---
status: completed
created_at: 2026-05-31
updated_at: 2026-05-31
reviewer: security-review-specialist
target: Google Vertex AI provider image-generation flow
scope: .env.example, config/services.php, app/Providers/AiServiceProvider.php, app/Actions/v1/Image/Generate.php, app/Services/AI/Vertex, scoped Vertex tests, and directly related route, request, lifecycle, artifact, webhook, and resource paths
supporting_docs:
  - git status --short and scoped git diff, run locally in session
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-05-31-image-upload-security.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
git_commit: 4ebc2bf
branch: feature/base-and-replicate
topic: security review for Google Vertex AI provider changes
---

## Summary

Two low-risk Vertex-specific issues found. No high or medium issue found in focused scope. Production exposure for real image routes remains blocked by `env.local_testing`; risks matter if these routes are used from shared local/testing networks or later promoted without fixes.

## Scope and methodology

Reviewed session status, scoped diff, untracked Vertex files, route exposure, request validation, provider registration, Vertex transport, payload mapping, synchronous finalization, artifact storage, outbound webhook path, resources, existing review threads, and provider/image directives. Source review only. No Docker, scanner, Sail tests, active endpoint tests, provider calls, queues, migrations, or target network tests run.

## Findings by severity

### Low

#### 🟡 risk: Vertex upstream error text reaches API clients

- **Location** — `app/Services/AI/Vertex/VertexProviderDriver.php:65-77`; `bootstrap/app.php:98-116`; `substrate/directives/providers/DRC-ai-provider-driver-architecture.md:240-242`
- **Evidence** — Vertex non-2xx handling reads `$errorPayload['error']['message']` or status, concatenates it into the `ProviderResponseException` message, and sets the upstream HTTP status. The API exception renderer returns `$e->getMessage()` directly to clients. The architecture directive requires safe metadata and forbids raw upstream request bodies, secrets, and unfiltered provider details in API responses.
- **Impact** — Google error messages can expose provider diagnostics, moderation wording, prompt fragments, project/model hints, or other upstream internals through Envai responses. No API key echo path found, but the response is still provider-specific and unfiltered.
- **False-positive notes** — Exception `meta` is allowlisted to `error_type`, and `ProviderTransportException` is rendered as a generic 500. Real image routes are production-gated by `env.local_testing`. The leak is the upstream error message string, not raw credentials.
- **Remediation** — Return a stable Envai message such as `Image provider rejected the request.` with safe code/status metadata only. Log raw provider diagnostics server-side after redaction or hash the message as done in Vertex failure normalization.

#### 🟡 risk: Vertex silently accepts unsupported `model_settings` and persists them

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:49`; `app/Services/AI/Vertex/Images/NanoBanana2.php:58-60`; `app/Services/AI/Vertex/Images/NanoBananaPro.php:58-60`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:46-57`; `app/Actions/v1/Image/Generate.php:46-56`; `substrate/directives/images/DRC-canonical-image-generation-contract.md:153-160`
- **Evidence** — Form Request accepts any `model_settings` array. Both Vertex models declare an empty settings schema. Vertex normalization does not reject supplied settings; it sets `modelSettings: null`, builds a provider payload without them, and the action persists the original validated payload in `request_payload`.
- **Impact** — Clients can send safety, cost, or provider option keys that appear accepted but are ignored. Arbitrary nested JSON can be stored in generation records until body/proxy limits stop it. Users may also accidentally persist sensitive client-side values under `model_settings` even though Vertex never uses them.
- **False-positive notes** — `effective_payload` drops the settings, and the Vertex provider payload does not forward them upstream. This is silent acceptance and persistence risk, not provider parameter injection. Production exposure is currently blocked by route middleware.
- **Remediation** — Add Vertex model-settings validation before record creation and transport. With empty schema, reject any provided key with 422. Also block reserved canonical keys and bound nested size/depth in `GenerateRequest`.

## Remediation timeline

1. Fix provider error sanitization before enabling Vertex for any shared environment.
2. Reject unsupported Vertex `model_settings` before dispatch and persistence.
3. Keep inherited route/auth, public artifact, and outbound webhook residuals tracked in existing review threads before production exposure.

## Validation notes

Retest a faked Vertex 400 response containing provider text and expect a stable Envai error without raw upstream message. Retest `vertex/nano-banana-2` and `vertex/nano-banana-pro` requests with `model_settings` and expect 422, no `ImageGenerationRequestRecord`, and no provider HTTP call. Confirm `/api/v1/images/*` remains 404 outside `local` and `testing` until real auth, ownership, quota, and throttle exist.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Vertex upstream error text reaches API clients (low): partially resolved — API clients no longer receive the raw upstream `error.message`; `VertexProviderDriver` now throws `Vertex generateContent returned status {status}` with safe `error_type` meta. Raw upstream text is still written to application logs; see remaining low finding below. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:65-85`, `bootstrap/app.php:98-116`.
- Vertex silently accepts unsupported `model_settings` and persists them (low): resolved — `normalizeRequest()` calls `validateModelSettings()` before record creation; non-empty settings throw a validation-style `ProviderResponseException`; feature and unit tests cover rejection with no generated row. Evidence: `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:38-58`, `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:78-87`, `app/Actions/v1/Image/Generate.php:41-56`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php:195-208`, `tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php:454-490`.

### New findings

#### Medium

##### 🟡 risk: public Vertex webhook route stores unauthenticated events

- **Location** — `routes/api.php:28-30`; `app/Services/AI/ProviderDispatcher.php:34-41`; `app/Services/AI/Vertex/VertexProviderDriver.php:100-110`; `app/Actions/v1/ProviderWebhook/Handle.php:58-82`; `database/migrations/2026_05_30_143018_create_image_generation_provider_events_table.php:11-28`
- **Evidence** — Adding `VertexProviderDriver` makes `/api/v1/webhooks/providers/vertex` resolve to a real provider. `verifyWebhook()` is empty, `parseWebhook()` returns an empty envelope, and the shared handler creates and saves an `ImageGenerationProviderEvent` before returning because no record matched. Duplicate detection changes status but still saves every duplicate request.
- **Impact** — Any network client can write unlimited small provider-event rows in production through the Vertex webhook route. This can pollute audit data and grow the database without a valid provider signature, token, route gate, or throttle. No generation lifecycle mutation found because the Vertex envelope has no callback token or provider IDs.
- **False-positive notes** — Vertex generation is synchronous and does not need provider webhooks. The request body is not persisted by the Vertex parser, so this is storage/availability risk, not arbitrary JSON persistence or lifecycle takeover.
- **Remediation** — Fail closed for providers that do not support webhooks, or route-allowlist only webhook-capable providers. Do not save unmatched duplicate webhook rows before authentication. Add throttle/size limits and a unique idempotency constraint for accepted provider events.

#### Low

##### 🟡 risk: raw Vertex provider error text is logged

- **Location** — `app/Services/AI/Vertex/VertexProviderDriver.php:65-85`; `substrate/directives/providers/DRC-ai-provider-driver-architecture.md:246-247`
- **Evidence** — Non-2xx handling now hashes the upstream message but also logs `upstream_message` itself. Provider errors can include request fragments, policy messages, project/model diagnostics, or other provider details. The architecture directive asks for debug metadata without storing secrets or raw sensitive payloads in logs.
- **Impact** — Sensitive prompt or provider diagnostic text can move from Google response bodies into application logs where log readers, exports, or retention policies may expose it beyond intended API boundaries.
- **False-positive notes** — The raw upstream message no longer reaches API clients. No API key exposure was found in the logged context. Risk depends on provider error content and log access controls.
- **Remediation** — Remove `upstream_message` from log context. Keep `http_status`, `upstream_code`, and `error_hash`; log raw diagnostics only in a short-retention, access-controlled secure sink after redaction.

##### 🟡 risk: malformed successful Vertex response leaves requests stuck accepted

- **Location** — `app/Services/AI/Vertex/VertexProviderDriver.php:88-97`; `app/Actions/v1/Image/Generate.php:60-73`; `app/Services/AI/Vertex/VertexProviderDriver.php:100-121`
- **Evidence** — A successful HTTP response is converted with `$response->json()` and returned as `GenerationStatus::Succeeded` even when the decoded value is not an array. `Generate` only finalizes when `raw_response` is an array; otherwise it returns the still-`accepted` record. Vertex `verifyWebhook()`, `parseWebhook()`, and `poll()` are no-op placeholders, so no later path moves that record to terminal state.
- **Impact** — A provider 2xx with malformed, empty, or non-JSON body can consume provider quota but leave Envai state as `accepted`, with no result, failure, polling, or outbound client webhook. Status clients and audit/billing flows can hang indefinitely.
- **False-positive notes** — Normal Vertex responses should be JSON arrays with `candidates`, and tests cover empty candidates once an array exists. This finding covers malformed successful transport at the trust boundary.
- **Remediation** — Require decoded response to be an array before returning `Succeeded`; otherwise throw a sanitized `ProviderResponseException` or finalize as a safe provider failure. Add tests for 200 non-JSON, `null`, scalar, and empty-object responses.

### New validation notes

Retest prior fixes: faked Vertex 400 with sensitive upstream text must not expose that text to API clients or normal logs; non-empty Vertex `model_settings` must return 422 with zero generation rows and no HTTP call. Retest `/api/v1/webhooks/providers/vertex` from an unauthenticated request and expect rejection or no row creation. Retest 200 malformed Vertex bodies and expect terminal failure or sanitized provider exception, not an `accepted` row. Source review only. No Docker, scanner, Sail tests, active endpoint tests, provider calls, queues, migrations, or target network tests run.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Public Vertex webhook route stores unauthenticated events (medium): resolved — `VertexProviderDriver::verifyWebhook()` now throws `ProviderResponseException` with status 405 before `parseWebhook()` returns an envelope and before the shared handler can save `ImageGenerationProviderEvent`; feature and unit tests cover rejection. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:117-123`, `app/Services/AI/ProviderDispatcher.php:34-41`, `app/Actions/v1/ProviderWebhook/Handle.php:28-31`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php:298-302`, `tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php:534-546`.
- Raw Vertex provider error text is logged (low): resolved — the warning context now logs only status, upstream code, and `error_hash`; raw `upstream_message` was removed. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:65-84`.
- Malformed successful Vertex response leaves requests stuck accepted (low): resolved — unusable 2xx responses return `GenerationStatus::Failed`, and `Generate` finalizes failed submissions into a terminal failed record; feature and unit tests cover null, scalar, empty, and non-JSON responses. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:87-114`, `app/Actions/v1/Image/Generate.php:78-95`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php:258-296`, `tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php:549-620`.
- Vertex upstream error text reaches API clients (low): resolved for API responses and normal logs based on the same evidence above.
- Vertex silently accepts unsupported `model_settings` and persists them (low): remains resolved based on the prior update evidence.

### New findings

#### Low

##### 🟡 risk: inline Vertex output artifacts lack byte-size guard before decode and storage

- **Location** — `app/Services/AI/Vertex/VertexProviderDriver.php:87-114`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:350-406`; `app/Services/AI/Lifecycle/ArtifactStorageService.php:29-50`; `app/Services/AI/Base/AbstractProviderDriver.php:104-115`
- **Evidence** — Vertex treats any non-empty decoded JSON array as a successful provider response and passes `inlineData.data` to the model driver. The model driver strictly decodes base64 image parts into `binaryPayload` with no length check. Artifact storage writes any non-empty `binaryPayload` to the public disk and records its size. The existing 50 MB artifact cap applies only to URL downloads in `AbstractProviderDriver::downloadOutput()`, not inline binary payloads.
- **Impact** — A bad, compromised, or unexpectedly large Vertex response can force large base64 decode, memory use, disk writes, and public artifact metadata before any retention pruning. This is bounded by upstream/provider behavior rather than Envai policy.
- **False-positive notes** — Normal Google image responses should stay within model output limits. Client prompt does not directly control response bytes, and real image routes remain production-gated by `env.local_testing`. Risk is a provider-boundary availability/storage gap, not user-supplied path traversal or token leak.
- **Remediation** — Enforce max inline base64 length before decode and max decoded bytes before `GeneratedImageData`/storage, matching the existing 50 MB artifact cap or a lower model-specific limit. Reject or terminal-fail oversized inline outputs with sanitized errors. Add tests for oversized inline `data` and many inline image parts.

### New validation notes

Retest Vertex webhook POST and expect 405 plus zero `ImageGenerationProviderEvent` rows. Retest Vertex 400 with sensitive upstream text and confirm no raw text in API response or normal log context. Retest malformed 2xx and expect terminal failed rows. Retest oversized inline `inlineData.data` and expect rejection before decode/storage, with no public artifact file. Source review only. No Docker, scanner, Sail tests, active endpoint tests, provider calls, queues, migrations, or target network tests run.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Inline Vertex output artifacts lack byte-size guard before decode and storage (low): resolved — `AbstractVertexImageModelDriver` now enforces a 50 MB estimated-size guard before `base64_decode()` and a 50 MB decoded-size guard before creating `GeneratedImageData`; oversized inline parts are skipped, and all-skipped payloads become `vertex_no_image_parts` failed lifecycle updates. Unit tests cover oversized and accepted inline image data. Evidence: `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:23`, `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:383-412`, `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:330-340`, `tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php:623-697`.
- Public Vertex webhook route stores unauthenticated events (medium): remains resolved. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:117-123`, `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php:298-302`.
- Raw Vertex provider error text is logged (low): remains resolved. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:65-84`.
- Malformed successful Vertex response leaves requests stuck accepted (low): remains resolved. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:87-114`, `app/Actions/v1/Image/Generate.php:78-95`.
- Vertex upstream error text reaches API clients (low): remains resolved.
- Vertex silently accepts unsupported `model_settings` and persists them (low): remains resolved.

### New findings

No new Vertex-specific vulnerability found in this pass.

### New validation notes

Reviewed current source and tests for Vertex transport, inline output normalization, generate finalization, routes, and provider webhook handling. No Docker, scanner, Sail tests, active endpoint tests, provider calls, queues, migrations, or target network tests run.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Public Vertex webhook route stores unauthenticated events (medium): remains resolved. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:117-123`.
- Raw Vertex provider error text is logged (low): remains resolved for upstream provider error text. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:65-84`.
- Malformed successful Vertex response leaves requests stuck accepted (low): remains resolved. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:87-114`, `app/Actions/v1/Image/Generate.php:78-95`.
- Inline Vertex output artifacts lack byte-size guard before decode and storage (low): remains resolved. Evidence: `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:23`, `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:383-412`.
- Vertex silently accepts unsupported `model_settings` and persists them (low): remains resolved.

### New findings

#### Low

##### 🟡 risk: express-mode API key can leak to logs on transport failure

- **Location** — `app/Services/AI/Vertex/VertexProviderDriver.php:56-62`; `app/Services/AI/Vertex/VertexProviderDriver.php:161-165`; `bootstrap/app.php:122-129`
- **Evidence** — Express mode appends `?key=` to the request path. On `ConnectionException`, the catch block concatenates `$e->getMessage()` into a new `ProviderTransportException` and stores the same raw message in exception metadata. HTTP client connection, DNS, TLS, and timeout errors commonly include the full request URL. The API renderer returns a generic 500, but Laravel still reports unhandled exceptions server-side by default.
- **Impact** — If the HTTP stack includes the URL in the connection error, `VERTEX_AI_API_KEY` can land in application logs, error aggregators, or APM traces. The key is then usable outside Envai if not tightly restricted in Google Cloud.
- **False-positive notes** — Normal non-2xx provider responses do not log the URL, and API clients should not receive the key because the generic 500 renderer hides `ProviderTransportException` messages. This is a transport-failure/logging path tied to query-parameter auth.
- **Remediation** — Do not include raw `ConnectionException::getMessage()` in thrown or reportable exceptions when the URL contains `key`. Throw a stable message such as `Vertex generateContent request failed.` and log only sanitized fields: provider, host, upstream model, error class, and a hash of the raw message after redacting `key` values. Add a regression test with a fake connection exception string containing `?key=secret` and assert no thrown/logged message contains the secret.

### New validation notes

Reviewed express-mode URL construction, config, Compose env injection, tests, guide text, shared generate finalization, and webhook handling. No Docker, scanner, Sail tests, active endpoint tests, provider calls, queues, migrations, or target network tests run.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Express-mode API key can leak to logs on transport failure (low): resolved — `ConnectionException` is now sanitized before hashing, the thrown `ProviderTransportException` uses a stable message with only `error_hash` metadata, and regression tests cover raw and URL-encoded API keys in transport exception messages. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:56-68`, `app/Services/AI/Vertex/VertexProviderDriver.php:174-187`, `tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php:448-526`.
- Public Vertex webhook route stores unauthenticated events (medium): remains resolved. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:123-129`.
- Raw Vertex provider error text is logged (low): remains resolved for upstream provider error text. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:71-90`.
- Malformed successful Vertex response leaves requests stuck accepted (low): remains resolved. Evidence: `app/Services/AI/Vertex/VertexProviderDriver.php:93-120`, `app/Actions/v1/Image/Generate.php:78-95`.
- Inline Vertex output artifacts lack byte-size guard before decode and storage (low): remains resolved. Evidence: `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:23`, `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:383-412`.

### New findings

No new Vertex express-mode vulnerability found in this pass.

### New validation notes

Reviewed current source and tests for express-mode query key handling, transport exception sanitization, provider response logging, config/env wiring, Compose env propagation, guide content, generate finalization, and webhook handling. No Docker, scanner, Sail tests, active endpoint tests, provider calls, queues, migrations, or target network tests run.
