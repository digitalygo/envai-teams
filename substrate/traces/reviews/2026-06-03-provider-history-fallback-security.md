---
status: completed
created_at: 2026-06-03
updated_at: 2026-06-03
reviewer: security-review-specialist
target: provider-response history recording and non-user provider fallback policy
scope: focused review of runtime-affecting changes in image generation submit, webhook, polling, synchronous submit, provider drivers, provider event recorder, fallback orchestration, error normalization, provider health failure codes, and related tests
supporting_docs:
  - git status --short and focused git diff run locally in session
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
  - substrate/traces/reviews/2026-06-02-openai-direct-provider-security.md
  - substrate/traces/reviews/2026-06-02-vertex-local-async-security.md
git_commit: f43ad8b
branch: feature/base
topic: security review for provider history and fallback policy
---

## Summary

Two medium risks found. Provider event history can store or choke on raw non-JSON upstream bodies. Granular `401`/`402`/`403`/`404`/`413` fallback treats ambiguous provider 4xx as provider-owned health failures, so one automatic fallback can still bypass upstream denial policy and burn extra provider cost.

## Scope and methodology

Reviewed current working-tree status, focused source diff, scoped source files named by parent request, related status/outbound webhook resources, related tests, and prior review threads. Source and diff review only. Network used only to sync Markdown lint config. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Findings by severity

### Medium

#### 🟡 risk: raw non-JSON provider bodies can enter event history and break finalization

- **Location** — `app/Services/AI/OpenAI/OpenAIProviderDriver.php:98-113`; `app/Services/AI/Vertex/VertexProviderDriver.php:96-110`; `app/Actions/v1/Image/Generate.php:114-124`; `app/Actions/v1/Image/Generate.php:166-180`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:159-169`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:211-223`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:245-257`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:308-320`; `app/Services/AI/Helpers/ProviderEventRecorder.php:26-37`; `app/Services/AI/Helpers/ProviderEventRecorder.php:188-194`; `app/Services/AI/Helpers/ProviderEventRecorder.php:398-409`
- **Evidence** — OpenAI and Vertex failed 2xx handling stores non-array provider bodies as `raw_response._raw_body`. Submit paths call `recordSubmitAck()` with `$submission->meta` immediately after `submit()` and before handling `GenerationStatus::Failed`. `ProviderEventRecorder` redacts known secret keys and configured blob fields, but `_raw_body` is not a blob field. Non-blob strings are copied as-is, then hashed with `json_encode(..., JSON_THROW_ON_ERROR)`.
- **Impact** — A bad upstream response can persist raw HTML/text/binary diagnostics into `image_generation_provider_events`. If `_raw_body` contains invalid UTF-8 bytes, provider event hashing can throw before failed-submission finalization runs, leaving request or attempt state non-terminal and losing outbound completion. If body is valid UTF-8, large or sensitive provider diagnostics can be stored in internal history.
- **False-positive notes** — Public status and outbound webhook payloads do not expose provider event history in current tests. Base64 image fields like `b64_json` and `inlineData.data` are hashed by current sanitizer. Gap is raw non-JSON body storage and invalid UTF-8 handling.
- **Remediation** — Never store `_raw_body` directly. Replace any raw body with `{_blob_hash, _blob_size, _content_type?}` or `{_body_hash, _body_size}` before event recording. Add max event-payload byte caps and `JSON_INVALID_UTF8_SUBSTITUTE` or explicit UTF-8 normalization. Record failed 2xx submissions as `submit-error` or `submit-result`, then finalize even if event recording fails. Add tests for non-JSON HTML and invalid UTF-8 provider bodies.

#### 🟡 risk: ambiguous provider 4xx statuses now trigger cross-provider fallback

- **Location** — `app/Services/AI/Helpers/ErrorNormalizer.php:34-49`; `app/Services/AI/Helpers/ErrorNormalizer.php:51-64`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:34-51`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:56-67`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:108-124`; `app/Services/AI/Routing/ProviderHealthFailureCodes.php:9-27`; `app/Actions/v1/Image/Generate.php:315-322`; `app/Actions/v1/ProviderWebhook/Handle.php:130-139`; `app/Jobs/AI/PollImageGenerationRequest.php:113-122`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:349-363`; `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:2278-2377`
- **Evidence** — `ErrorNormalizer` maps `401`, `402`, `403`, `404`, and `413` into specific provider codes. `FallbackOrchestrator::RETRYABLE_FAILURE_CODES` now allowlists those codes, while only `provider_400`, `provider_422`, and generic `provider_4xx` stay non-retryable. Runtime submit, webhook, polling, and synchronous job paths execute fallback for failed attempts. Tests assert fallback on `provider_401`, `provider_403`, and `provider_413`; code also allows `provider_402` and `provider_404`. Provider health scoring also counts those codes as provider-health failures.
- **Impact** — Provider `403` and `413` are ambiguous. They can mean access/content policy denial or payload-size/user-input rejection, not only provider-owned outage. Automatic fallback sends same prompt and images to another provider after first denial, creating cross-provider policy bypass and extra spend. `401`/`402`/`404` can hide provider account, billing, or model configuration failures by shifting traffic and cost to another provider. One-fallback cap limits amplification to two attempts, but does not remove bypass or duplicate cost.
- **False-positive notes** — Endpoint remains `env.local_testing` gated, provider subset is honored, unknown/missing/generic codes fail closed, `vertex_safety_block` remains non-retryable, and `MAX_ATTEMPTS_PER_REQUEST = 2` blocks third attempts. Risk is status-only classification: code cannot prove these 4xx failures are non-user/provider-owned.
- **Remediation** — Do not retry `provider_403` or `provider_413` by default. Split codes by provider-owned versus user/policy cause using sanitized upstream fields: e.g. `provider_auth_misconfig`, `provider_billing_unavailable`, `provider_model_unavailable`, `provider_payload_too_large_user`, `provider_policy_denied`. Fallback only explicit provider-owned transient/config outage classes, with operator opt-in for auth/billing failover. Keep user, safety, content, and payload-size denials terminal. Add regression tests for provider 403 safety/access denial and 413 payload rejection expecting no fallback; add separate tests for explicit provider-owned failover codes.

## Remediation timeline

1. Fix fallback retry classification before enabling multi-provider failover for untrusted or paid traffic.
2. Fix event history raw-body handling before storing provider-response history from configurable or direct-image providers.

## Validation notes

Retest provider 403 with safety/content-policy text and provider 413 with too-large input; expect terminal failure and no second provider submission unless provider driver emits explicit provider-owned failover code. Retest provider-owned auth/billing/model outage codes if added and expect one bounded fallback only. Retest OpenAI/Vertex 2xx non-JSON HTML and invalid UTF-8 bodies; expect safe event payload hash/size, no raw body in `image_generation_provider_events`, and terminal failed request projection. Source review only. Network used only for Markdown lint config sync. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run.

## Update: 2026-06-03 by security-review-specialist

### Prior finding status

- Raw non-JSON provider bodies can enter event history and break finalization (medium): resolved in reviewed paths — OpenAI and Vertex now store non-array provider bodies as `raw_body_hash` plus `raw_body_size`, not `_raw_body`; provider event sanitization converts invalid UTF-8 strings to hash/size; event payload hashing uses `JSON_INVALID_UTF8_SUBSTITUTE`. Evidence: `app/Services/AI/OpenAI/OpenAIProviderDriver.php:98-116`; `app/Services/AI/Vertex/VertexProviderDriver.php:96-114`; `app/Services/AI/Helpers/ProviderEventRecorder.php:194-201`; `app/Services/AI/Helpers/ProviderEventRecorder.php:409-415`.
- Ambiguous provider 4xx statuses now trigger cross-provider fallback (medium): partially resolved — `provider_413` is now non-retryable, but `provider_403` remains retryable and tests still assert fallback on it. `provider_401`, `provider_402`, and `provider_404` also remain provider-health and fallback-eligible. Evidence: `app/Services/AI/Lifecycle/FallbackOrchestrator.php:34-50`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:55-67`; `app/Services/AI/Routing/ProviderHealthFailureCodes.php:9-26`; `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:2278-2345`; `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:2347-2377`.

### New findings

No new independent finding. One prior medium risk remains partially unresolved.

#### Medium

##### 🟡 risk: `provider_403` fallback still permits cross-provider denial bypass

- **Location** — `app/Services/AI/Lifecycle/FallbackOrchestrator.php:34-50`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:55-67`; `app/Services/AI/Lifecycle/FallbackOrchestrator.php:108-124`; `app/Services/AI/Routing/ProviderHealthFailureCodes.php:9-26`; `app/Services/AI/Helpers/ErrorNormalizer.php:34-49`; `app/Services/AI/Helpers/ErrorNormalizer.php:51-64`; `tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php:2314-2345`
- **Evidence** — `provider_403` is still in `RETRYABLE_FAILURE_CODES`, not in `NON_RETRYABLE_FAILURE_CODES`. Provider health scoring still counts `provider_403` as a provider-health failure. `ErrorNormalizer` maps every upstream HTTP 403 to `provider_403` with generic message `Provider denied access.` The focused test still asserts `shouldAttemptFallback($failedAttempt)` is true for `provider_403`.
- **Impact** — Upstream 403 can mean provider auth/config outage, but it can also mean content policy denial, access denial for the requested model, region/account restriction, or user-caused forbidden input. Automatic fallback sends the same prompt and images to another provider without cause proof. This keeps cross-provider policy-bypass and duplicate-cost risk. One-fallback cap limits amplification, not bypass.
- **False-positive notes** — `provider_413` is fixed as non-retryable, and `provider_400`, `provider_422`, generic `provider_4xx`, safety, content filter, validation, unsupported parameter, malformed response, and quota codes remain non-retryable. Endpoint is still `env.local_testing` gated. The remaining issue is status-only `403` classification.
- **Remediation** — Remove `provider_403` from fallback and health-failure allowlists by default. Add explicit provider-owned codes for safe failover, for example `provider_auth_misconfig`, `provider_model_access_outage`, or `provider_account_unavailable`, derived from sanitized provider-specific fields. Keep policy/content/access-denial 403 terminal. Add tests for 403 safety/content/access denial expecting no fallback and tests for explicit provider-owned 403-derived failover codes if desired.

### New validation notes

Retest OpenAI and Vertex non-JSON 2xx bodies and invalid UTF-8 event payloads; expect hash/size-only event payloads and terminal failure projection. Retest `provider_413`; expect no fallback. Retest `provider_403` representing policy/access denial; expect no fallback after remediation. Retest explicit provider-owned outage codes if introduced; expect one bounded fallback. Source review only. Markdown lint ran after this update. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target network tests run in this follow-up pass.
