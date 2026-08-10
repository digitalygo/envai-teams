---
status: completed
created_at: 2026-05-30
updated_at: 2026-06-01
reviewer: security-review-specialist
target: image-generation foundation and Replicate provider flow
scope: bootstrap exception handling, provider registration, image routes, image actions and requests, provider webhooks, resources, models, services, jobs, listeners, migrations, config, environment example, and related tests
supporting_docs:
  - git status --short, run locally in session
  - git diff --stat and git diff, run locally in session
  - substrate/traces/reviews/2026-05-30-tests-image-generate-endpoint.md
git_commit: 4cedd02
branch: alpha
topic: security review for provider-backed image generation
---

## Summary

Two high-risk issues, two medium-risk issues, and one low-risk issue found. Main risks are unauthenticated provider-backed generation, fail-open provider webhook verification, unbounded image input persistence, callback SSRF exposure, and raw provider error exposure. Existing test-only image bridge review remains separate; no new exploitable finding found there beyond prior resolved notes.

## Scope and methodology

Reviewed current session status, diffs, untracked executable files, repository directives, existing review thread, routes, requests, resources, actions, provider drivers, model drivers, lifecycle services, jobs, listeners, migrations, config, `.env.example`, `phpunit.xml`, and feature/unit tests. Used source reading and grep only. No Docker, scanner, network, live provider calls, migrations, queues, or active endpoint tests run.

## Findings by severity

### High

#### 🟡 risk: real image-generation endpoints are public and can spend provider quota

- **Location** — `routes/api.php:21-23`; `app/Http/Requests/v1/Image/GenerateRequest.php:12-15`; `app/Actions/v1/Image/Generate.php:31-49`; `app/Actions/v1/Image/Get.php:20-22`; `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:27-36`
- **Evidence** — `POST /api/v1/images/generations` and `GET /api/v1/images/generations/{record}` are registered without `auth:*`, policy, quota, or endpoint throttle. `GenerateRequest::authorize()` returns `true`. `Generate::handle()` resolves the model and calls `$pair->providerDriver->submit(...)`. `Get::asController()` returns any bound record. Status resource returns `result`, `error`, and `files` payloads when present.
- **Impact** — Any network client can create provider jobs using the configured Replicate token, consume spend/quota, persist rows, and poll status. Anyone with a leaked ULID can read generated result metadata, error payloads, and file references. No tenant or owner boundary exists in code.
- **False-positive notes** — External gateway auth may exist outside repository, but no in-repo evidence shows it. ULIDs reduce blind enumeration, but do not replace authorization.
- **Remediation** — Add `auth:sanctum` or equivalent to real image routes. Scope records by owner/tenant policy. Add per-user quotas, rate limits, and billing checks before `providerDriver->submit()`. Keep test route separate and disabled outside `local`/`testing`.

#### 🟡 risk: Replicate webhook verification fails open and lacks replay binding

- **Location** — `routes/api.php:26-28`; `app/Http/Requests/v1/ProviderWebhook/HandleRequest.php:11-21`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:119-166`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:180-191`; `app/Actions/v1/ProviderWebhook/Handle.php:31-70`; `config/services.php:38-42`; `.env.example:63-65`; `tests/Unit/Services/AI/Replicate/ReplicateWebhookVerificationTest.php:15-29`
- **Evidence** — Webhook route is public. Request `authorize()` returns `true` and rules are empty. `verifyWebhook()` returns without verification when `services.replicate.webhook_secret` is empty. `.env.example` lists `REPLICATE_API_TOKEN` and `REPLICATE_BASE_URL`, but not `REPLICATE_WEBHOOK_SECRET`. Tests assert null and empty secrets pass. Signature check does not enforce timestamp age. `parseWebhook()` accepts mutable `callback_token` from query string, while signed content is only `webhook-id.webhook-timestamp.body`. Handler matches by callback token before provider job/request IDs and stores payload rows.
- **Impact** — Missing secret in any deployed environment makes provider webhook endpoint unauthenticated. Attackers can persist arbitrary provider event JSON and may tamper with lifecycle if request IDs/tokens leak. Captured valid webhooks can be replayed because timestamp freshness is not enforced, and mutable query-token matching is not bound to the signed payload or provider job ID.
- **False-positive notes** — If `REPLICATE_WEBHOOK_SECRET` is configured and all webhook traffic is private, forged unsigned requests are blocked. Replay and query-token rebinding still remain because timestamp age and record/provider ID consistency are not checked.
- **Remediation** — Fail closed outside `local`/`testing` when webhook secret is missing. Add `REPLICATE_WEBHOOK_SECRET` to `.env.example`. Enforce provider timestamp tolerance. Dedupe with unique `(provider, provider_event_id)` or `(provider, payload_hash, event_kind)` constraints. When `callback_token` is present, also require matching `provider_job_id` or `provider_request_id` once known, and reject mismatches.

### Medium

#### 🟡 risk: canonical image inputs and model settings lack size and type bounds before persistence and provider dispatch

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:35-39`; `app/Http/Requests/v1/Image/GenerateRequest.php:47`; `app/Actions/v1/Image/Generate.php:40-45`; `app/Services/AI/Data/Requests/ImageGenerationRequestData.php:35-40`; `app/Services/AI/Helpers/ImageInputNormalizer.php:17-29`; `database/migrations/2026_05_30_143017_create_image_generation_requests_table.php:22-23`
- **Evidence** — `input_images` has no item-count limit. `input_images.*.payload` is any string with no byte limit, URL scheme/host check, or base64 validation. `mime_type` accepts any short string. `model_settings` is any array; driver schemas check keys but not value types/ranges before mapping. The action persists `request_payload` and `effective_payload`, including raw image payload strings.
- **Impact** — Anonymous or abusive clients can send large base64 strings or many image entries until PHP/proxy limits stop them, causing memory, request, and JSON database bloat. Arbitrary URLs and unchecked settings are forwarded to the provider, increasing provider-side fetch/spend abuse and causing unstable provider errors.
- **False-positive notes** — Web server, PHP `post_max_size`, and database JSON limits may cap worst-case size. Code does not enforce predictable business limits.
- **Remediation** — Add `input_images` max count, `payload` max length, decoded base64 byte limits, MIME allowlist, and `url:http,https` plus private/link-local/localhost blocking where Envai or providers fetch URLs. Validate model-setting values against declared schema types and safe ranges before building provider payload. Avoid persisting raw base64; store controlled artifact references or redacted snapshots.

#### 🟡 risk: outbound client webhook delivery can become blind SSRF sink

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:34`; `app/Actions/v1/Image/Generate.php:38`; `app/Providers/AppServiceProvider.php:21-24`; `app/Listeners/AI/QueueImageGenerationWebhook.php:12-15`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:29-48`; `database/migrations/2026_05_30_143018_create_image_generation_delivery_events_table.php:13-16`
- **Evidence** — `webhook_url` only requires `url|max:2048`. The action persists it. Finalization event listener dispatches `DeliverImageGenerationWebhook`. The job reads stored `webhook_url` and posts the completion payload to it with no scheme restriction, private-network block, DNS pinning, redirect policy, or destination registration.
- **Impact** — Once normal finalization dispatches, attackers who can create generation requests can make the server POST to internal hosts, metadata services, loopback admin panels, or arbitrary third-party URLs. Response body is not returned, so this is blind SSRF and data exfiltration of completion payloads to attacker-controlled URLs.
- **False-positive notes** — Current state-transition ordering appears to update terminal status before `ResultFinalizer::finalize()` can emit the event, which may block normal delivery today. The SSRF sink is still wired and becomes reachable if finalization order is fixed or the job is dispatched by any other path.
- **Remediation** — Require authenticated callers and per-tenant webhook registration. Restrict callback schemes to `https` unless explicitly local. Block private, loopback, link-local, multicast, and metadata IP ranges after DNS resolution; re-resolve and pin before connect. Disable redirects or re-validate each redirect target. Add signing for outbound payloads and delivery retry caps.

### Low

#### 🟡 risk: provider error bodies are exposed in API responses

- **Location** — `bootstrap/app.php:95-105`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:89-94`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:216-220`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:358-369`; `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:31-32`
- **Evidence** — API exception handler returns `ProviderResponseException` message and `meta` directly. Replicate submit and poll exceptions put provider JSON body under `meta.body`. Failure normalization stores provider `error` in `error_payload`, and status resource returns error payloads.
- **Impact** — Clients can receive raw upstream error envelopes, provider internals, prompt fragments, moderation details, or other diagnostic fields not intended as Envai API contract. If future providers echo sensitive headers or request data in errors, those fields could leak.
- **False-positive notes** — No raw credential exposure found in current code. Replicate normally should not echo bearer tokens in JSON error bodies.
- **Remediation** — Whitelist safe error fields before returning or storing provider metadata. Return stable Envai error codes/messages and log raw provider diagnostics server-side with secret redaction.

## Remediation timeline

1. Fix high issues before production exposure: add auth/authorization/quota/throttle for real generation/status routes; make webhook verification fail closed and replay-safe.
2. Fix medium issues before accepting untrusted users: bound image payloads/settings and harden outbound callback URL policy.
3. Fix low issue before adding more providers: sanitize provider errors at exception and persistence boundaries.

## Validation notes

Retest anonymous `POST /api/v1/images/generations` and `GET /api/v1/images/generations/{record}` and expect 401/403. Retest authenticated owner versus non-owner status access. Retest missing `REPLICATE_WEBHOOK_SECRET` in production and expect boot or request failure. Retest stale signed webhook timestamp and mismatched `callback_token` plus provider job ID and expect rejection. Retest oversize `input_images` count, payload bytes, invalid base64, private URL targets, and invalid `model_settings` types and expect 422 before provider dispatch. Retest outbound webhook to `127.0.0.1`, link-local metadata IP, and redirect-to-private targets and expect blocked delivery.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Real image-generation endpoints are public and can spend provider quota (high): resolved for production exposure — `routes/api.php:21-23` now puts real image routes behind `env.local_testing`; `bootstrap/app.php:23-26` registers that alias; `app/Http/Middleware/RequireDevelopmentOrTestingEnvironment.php:15-16` aborts outside `local` and `testing`. No auth, owner boundary, quota, or throttle exists inside those environments, so keep them off public networks.
- Replicate webhook verification fails open and lacks replay binding (high): partially resolved, reduced to low residual — `.env.example:63-66` now documents `REPLICATE_WEBHOOK_SECRET`; `config/services.php:38-42` loads it; `app/Services/AI/Replicate/ReplicateProviderDriver.php:123-158` fails closed outside `local`/`testing` when missing and enforces 300-second timestamp tolerance. Residual callback rebinding remains because `app/Services/AI/Replicate/ReplicateProviderDriver.php:202-213` reads `callback_token` from unsigned query string and `app/Actions/v1/ProviderWebhook/Handle.php:31-48` matches that token before provider job/request IDs with no consistency check.
- Canonical image inputs and model settings lack size and type bounds (medium): partially resolved, reduced to low residual — `app/Http/Requests/v1/Image/GenerateRequest.php:35-47` caps image count and payload length, allowlists MIME/format/quality, and bounds top-level dimensions; `app/Http/Requests/v1/Image/GenerateRequest.php:112-169` validates URL scheme and base64 shape; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:96-155` rejects unknown settings, checks types, and supports ranges. Residual risk remains from persisting raw image payloads in `app/Actions/v1/Image/Generate.php:40-45` and `app/Services/AI/Data/Requests/ImageGenerationRequestData.php:31-40`, provider-side URL fetches without private-host/DNS checks, and schemas that still omit safe ranges/enums for many settings.
- Outbound client webhook delivery can become blind SSRF sink (medium): partially resolved, reduced to low residual — `app/Http/Requests/v1/Image/GenerateRequest.php:34` requires HTTPS; `app/Http/Requests/v1/Image/GenerateRequest.php:73-110` blocks obvious literal private or reserved webhook hosts; `app/Jobs/AI/DeliverImageGenerationWebhook.php:34-56` rechecks HTTPS and disables redirects. Residual SSRF risk remains because delivery never resolves and blocks private/link-local/metadata IPs after DNS lookup, and records bypassing the Form Request reach only the job-side scheme check.
- Provider error bodies are exposed in API responses (low): partially resolved — `bootstrap/app.php:98-116` now whitelists provider exception metadata and `app/Services/AI/Replicate/ReplicateProviderDriver.php:89-98` and `app/Services/AI/Replicate/ReplicateProviderDriver.php:238-247` no longer pass raw provider bodies to exception responses. Residual exposure remains because terminal provider failure text is still copied from `payload['error']` in `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:402-413`, stored in `app/Services/AI/Lifecycle/ResultFinalizer.php:61-66`, and returned by `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:31-32`.

### Residual findings

#### Low

##### 🟡 risk: webhook callback token is still not bound to signed provider identity

- **Location** — `app/Services/AI/Replicate/ReplicateProviderDriver.php:202-213`; `app/Actions/v1/ProviderWebhook/Handle.php:31-48`; `database/migrations/2026_05_30_143018_create_image_generation_provider_events_table.php:24-27`
- **Evidence** — Signature validation covers `webhook-id.webhook-timestamp.body`, then parser accepts `callback_token` from the query string. Handler selects the record by that token before checking `provider_job_id` or `provider_request_id`. Provider events table indexes provider IDs and payload hash, but has no uniqueness or per-record consistency constraint.
- **Impact** — If a valid signed webhook and another request callback token leak inside the 300-second window, the same signed body can be rebound to the wrong record before duplicate detection wins. Exact duplicate replay is reduced by payload hashing, but cross-record binding is still not enforced.
- **False-positive notes** — Missing secret fail-open and stale replay are fixed for non-`local`/`testing`. Exploit now requires signed webhook access plus callback-token leakage or provider/log compromise.
- **Remediation** — After lookup, require provider job/request ID to match the record when known; once unknown records get first provider ID, bind it atomically. Include callback token inside signed body if provider supports it, or avoid query-token matching after provider IDs exist. Add unique `(provider, provider_event_id)` or `(provider, payload_hash, event_kind)` constraints.

##### 🟡 risk: outbound webhook delivery still lacks DNS/IP egress guard

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:34`; `app/Http/Requests/v1/Image/GenerateRequest.php:73-110`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:34-56`
- **Evidence** — Request validation blocks HTTPS URLs with obvious literal private hosts. Delivery job only parses URL and confirms `https`, then posts with redirects disabled. It does not resolve the host, reject private/link-local/loopback/multicast/metadata IPs after DNS lookup, pin DNS, or revalidate at connect time.
- **Impact** — If image generation is enabled beyond private local/testing networks, an attacker can use DNS records or DNS rebinding to make the server POST completion payloads to internal HTTPS services. Redirect-to-private is fixed; DNS-to-private remains.
- **False-positive notes** — Real image routes are now `local`/`testing` only. Normal production exposure is therefore blocked by route middleware.
- **Remediation** — Add DNS resolution and IP-range denylist in the delivery path, not just request validation. Block loopback, RFC1918, link-local, multicast, and cloud metadata ranges for IPv4 and IPv6. Re-resolve/pin before connect or use an HTTP client egress policy.

##### 🟡 risk: provider failure text still returns to status clients

- **Location** — `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:402-413`; `app/Services/AI/Lifecycle/ResultFinalizer.php:61-66`; `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:31-32`
- **Evidence** — Failure normalization copies raw provider `payload['error']` into `message` and `meta.error`. Finalizer stores that value in `error_payload`. Status resource returns `error_payload` when present.
- **Impact** — Provider moderation text, prompt fragments, internal diagnostics, or future provider-sensitive fields can still become part of Envai API responses. Raw exception body exposure is fixed, but terminal failure exposure remains.
- **False-positive notes** — Current exception path no longer returns raw provider JSON bodies or credentials. Replicate should not echo bearer tokens in normal error text.
- **Remediation** — Map provider failures to stable Envai error codes and safe messages. Store raw provider diagnostics only in redacted server logs or private audit rows, not public status payloads.

### New validation notes

No new independent vulnerability found. Re-run checks for production image route denial, missing webhook secret outside `local`/`testing`, stale signed webhooks, callback-token/provider-ID mismatch, DNS-to-private webhook targets, oversized raw base64 persistence, model-setting range rejects, and provider failure redaction. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Real image-generation endpoints are public and can spend provider quota (high): resolved for production exposure — `routes/api.php:21-24` keeps real image routes behind `env.local_testing`; `bootstrap/app.php:23-27` registers that alias; `app/Http/Middleware/RequireDevelopmentOrTestingEnvironment.php:13-17` aborts outside `local` and `testing`.
- Replicate webhook verification fails open and lacks replay binding (high): mostly resolved — `app/Services/AI/Replicate/ReplicateProviderDriver.php:123-158` still fails closed outside `local`/`testing` when secret is missing and enforces timestamp tolerance; `app/Actions/v1/ProviderWebhook/Handle.php:35-56` now rejects callback-token matches when known provider job/request IDs mismatch. Low race residual remains only for records that still have no provider IDs.
- Canonical image inputs and model settings lack size and type bounds (medium): resolved for route-exposed abuse — `app/Http/Requests/v1/Image/GenerateRequest.php:31-48` bounds prompt, webhook, image count, payload length, MIME, format, quality, and dimensions shape; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:96-155` rejects unknown settings and enforces types, enums, and ranges when declared.
- Outbound client webhook delivery can become blind SSRF sink (medium): partially resolved — `app/Http/Requests/v1/Image/GenerateRequest.php:34` requires HTTPS, `app/Jobs/AI/DeliverImageGenerationWebhook.php:34-40` rechecks scheme and egress guard, and `app/Jobs/AI/DeliverImageGenerationWebhook.php:56-60` disables redirects. Low DNS/IP guard residual remains below.
- Provider error bodies are exposed in API responses (low): resolved — `bootstrap/app.php:98-116` whitelists exception metadata; `app/Services/AI/Replicate/ReplicateProviderDriver.php:89-98` and `app/Services/AI/Replicate/ReplicateProviderDriver.php:238-247` omit raw provider bodies from API exceptions; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:402-422` stores generic failure text plus an error hash, not raw provider text.

### New findings

#### Low

##### 🟡 risk: outbound webhook egress guard still has DNS and IPv6 literal gaps

- **Location** — `app/Jobs/AI/DeliverImageGenerationWebhook.php:34-40`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:73-100`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:151-175`
- **Evidence** — Delivery parses stored `webhook_url`, checks only `https`, then calls `isWebhookHostPubliclyRoutable()`. That guard resolves A records with `gethostbynamel()` and AAAA records with `dns_get_record()`, denies IPs returned by those calls, then returns `true` even when no IP was resolved. It does not add literal IPv6 hosts from `parse_url()` to the IP list before calling `isDeniedIpv6()`, and it does not pin the resolved IP used by the later HTTP client call.
- **Impact** — If image generation or queued delivery becomes reachable beyond private `local`/`testing` use, a stored callback can still hit internal HTTPS services through DNS rebinding, resolver mismatch, or IPv6 literal edge cases. Redirect-to-private and common IPv4/AAAA private records are blocked, so impact is reduced to residual blind SSRF.
- **False-positive notes** — Real image routes are production-gated by `env.local_testing`; normal production request creation is blocked. Direct request validation also rejects obvious private callback hosts. Risk remains in job-side defense because records can bypass Form Request validation and jobs are the final egress boundary.
- **Remediation** — Fail closed when DNS yields no A or AAAA records. Normalize literal IPv4 and IPv6 hosts, including bracketed IPv6, into the same denylist path. Pin or connect to the resolved public IP with the original Host/SNI, or use a hardened egress proxy/policy that revalidates at connect time.

### New validation notes

No high or medium unresolved vulnerability remains in reviewed scope. One low outbound-webhook residual remains. Retest production denial for `/api/v1/images/*`, missing Replicate webhook secret outside `local`/`testing`, stale signed webhooks, callback-token/provider-ID mismatch, provider failure redaction, and delivery rejection for DNS-to-private, unresolved DNS, and bracketed IPv6 private targets. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Outbound webhook delivery still lacks DNS and IPv6 literal gaps (low): unresolved — lifecycle finalization now reaches `ImageGenerationFinalized` dispatch from terminal webhook and polling paths, so delivery is no longer blocked by the prior terminal-status ordering bug. Existing egress guard residual remains as documented above.

### New findings

#### Low

##### 🟡 risk: terminal finalization is not atomic across webhook and polling workers

- **Location** — `app/Services/AI/Lifecycle/StateTransitionService.php:40-42`; `app/Actions/v1/ProviderWebhook/Handle.php:86-89`; `app/Jobs/AI/PollImageGenerationRequest.php:39-42`; `app/Services/AI/Lifecycle/ResultFinalizer.php:28-29`; `app/Services/AI/Lifecycle/ResultFinalizer.php:69-76`
- **Evidence** — `StateTransitionService` no longer writes terminal status. Webhook and polling paths both call `applyLifecycleUpdate()` and then call `ResultFinalizer::finalize()` when the update is terminal. `ResultFinalizer` checks only the in-memory `$record->status`, then unconditionally updates terminal `status`, payload, `completed_at`, and `next_poll_at`, and dispatches `ImageGenerationFinalized`.
- **Impact** — Concurrent webhook and polling workers can load the same non-terminal record before either write commits. Both can pass the stale terminal guard, then later writer can overwrite prior `result_payload`, `error_payload`, and terminal `status`, and both can dispatch finalized events. Result integrity and outbound callback idempotency become timing-dependent.
- **False-positive notes** — Sequential duplicate handling still works because a freshly loaded terminal record is skipped. Direct attacker control is limited; exploitability depends on provider timing, queue concurrency, or signed webhook replay within existing webhook constraints. Tests cover sequential transition/finalize behavior but not concurrent stale-model finalization.
- **Remediation** — Make finalization compare-and-set. Write terminal payload with `whereKey($record->getKey())->whereIn('status', non_terminal_statuses)->update($payload)` or use a transaction with `lockForUpdate()`. Refresh after the conditional write and dispatch `ImageGenerationFinalized` only when one row changed. Add a concurrency test that runs webhook and polling terminal updates against the same record and expects one final write and one event.

### New validation notes

Retest concurrent terminal webhook plus polling updates for one request and expect one terminal write, stable payload/status, `next_poll_at = null`, and one `ImageGenerationFinalized` event. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Terminal finalization is not atomic across webhook and polling workers (low): resolved for terminal-vs-terminal races — `app/Services/AI/Lifecycle/ResultFinalizer.php:33-44` now locks the database row in a transaction and exits when the persisted row is already terminal; `app/Services/AI/Lifecycle/ResultFinalizer.php:84-90` writes terminal status, payload, `completed_at`, and `next_poll_at` under that lock; `app/Services/AI/Lifecycle/ResultFinalizer.php:93-102` refreshes and dispatches `ImageGenerationFinalized` only when the locked update finalized one row. `tests/Unit/Services/AI/Lifecycle/ResultFinalizerTest.php:132-163` verifies a stale non-terminal model cannot overwrite or redispatch after the database row is already terminal.
- Outbound webhook delivery still has DNS and IPv6 literal gaps (low): still unresolved; not changed by this atomic-finalization fix.

### New findings

#### Low

##### 🟡 risk: stale non-terminal lifecycle updates can regress finalized records

- **Location** — `app/Services/AI/Lifecycle/StateTransitionService.php:34-53`; `app/Jobs/AI/PollImageGenerationRequest.php:25-42`; `app/Actions/v1/ProviderWebhook/Handle.php:84-89`; `app/Console/Commands/DispatchImageGenerationPolling.php:20-27`
- **Evidence** — `StateTransitionService::applyLifecycleUpdate()` checks only the in-memory `$record->status`, then unconditionally updates non-terminal `status`, `last_polled_at`, and `next_poll_at` with no database-side `whereIn` non-terminal guard and no row lock. `PollImageGenerationRequest` loads a record before the provider poll, then applies the lifecycle update to that same stale model after the provider call. `Handle` similarly applies the update after lookup. If another worker finalizes the row during that gap, a stale `queued` or `processing` update can write over persisted `succeeded`, `failed`, or `cancelled`. The polling dispatcher later selects rows with non-terminal status and due `next_poll_at`.
- **Impact** — Atomic terminal finalization no longer allows terminal payload overwrite or duplicate finalization events by two terminal updates. But an older non-terminal webhook or polling response can still reopen a finalized request, make status responses lie, re-enable polling, and allow a later terminal update to finalize and dispatch again.
- **False-positive notes** — Needs worker concurrency plus stale or out-of-order provider state. Sequential terminal duplicates are fixed. Production image routes remain gated to `local`/`testing`, reducing exposure, but queue/webhook timing still makes the integrity race plausible.
- **Remediation** — Make lifecycle transitions database-conditional too. Update only when persisted status is non-terminal, e.g. `whereKey($record->getKey())->whereIn('status', [submitted, queued, processing])->update($data)`, or use the same transaction plus `lockForUpdate()` pattern before any lifecycle write. Return the refreshed row when zero rows changed, and add a stale non-terminal update test where the database row becomes terminal before `applyLifecycleUpdate()` runs.

### New validation notes

Retest two races: terminal-vs-terminal should produce one terminal write and one `ImageGenerationFinalized` event; stale non-terminal-after-terminal should leave terminal status, terminal payload, `next_poll_at = null`, and no requeued polling. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Stale non-terminal lifecycle updates can regress finalized records (low): partially resolved — `app/Services/AI/Lifecycle/StateTransitionService.php:58-66` now guards `applyLifecycleUpdate()` non-terminal status writes with a database-side non-terminal check, and `tests/Unit/Services/AI/Lifecycle/StateTransitionServiceTest.php:76-96` covers stale non-terminal lifecycle updates after terminal persistence. Submission acknowledgement writes remain unguarded; see new finding below.
- Terminal finalization is not atomic across webhook and polling workers (low): still resolved — `app/Services/AI/Lifecycle/ResultFinalizer.php:33-45` locks the row and exits if persisted status is already terminal; `app/Services/AI/Lifecycle/ResultFinalizer.php:84-102` writes and dispatches only after the locked terminal update succeeds.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved but constrained — `app/Actions/v1/ProviderWebhook/Handle.php:35-44` accepts a callback-token match when the row has no provider IDs yet, and `app/Actions/v1/ProviderWebhook/Handle.php:93-118` only rejects mismatches when both row and envelope IDs are present. `tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php:48-68` keeps this behavior for fast callbacks before submission IDs are stored.
- Outbound webhook delivery still has DNS and IPv6 literal gaps (low): unresolved — `app/Jobs/AI/DeliverImageGenerationWebhook.php:73-100` still returns true after DNS lookups yield no IPs and still does not pin the resolved IP used by the later HTTP client request. Literal IPv6 hosts are not normalized into the denylist path before delivery.

### New findings

#### Low

##### 🟡 risk: submission acknowledgement can still regress fast-webhook terminal records

- **Location** — `app/Actions/v1/Image/Generate.php:36-49`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:68-78`; `app/Actions/v1/ProviderWebhook/Handle.php:35-44`; `app/Services/AI/Lifecycle/StateTransitionService.php:14-24`
- **Evidence** — Generation saves a local `accepted` row with `callback_token`, then submits to Replicate, then calls `applySubmission()`. The provider request includes a callback URL containing that token before the submit call returns. Webhook handling accepts token-matched records even when provider IDs are not yet known. `applySubmission()` then unconditionally updates `status`, provider IDs, `submitted_at`, and `next_poll_at` with no persisted-status guard.
- **Impact** — A fast terminal provider webhook can finalize the row before the provider submission response returns. The later submission acknowledgement can overwrite terminal `succeeded`, `failed`, or `cancelled` status with `submitted`, `queued`, or `processing`, re-enable polling, make status responses inconsistent with stored terminal payloads, and allow a later terminal poll/webhook to dispatch another finalization event and outbound client webhook.
- **False-positive notes** — Requires provider timing where webhook completion beats the submit response, or an equivalent signed webhook race. Real image routes remain production-gated by `env.local_testing`, reducing public exploitability. The issue is still plausible because the directive explicitly supports callback-token matching before provider IDs exist.
- **Remediation** — Make `applySubmission()` database-conditional too. Update provider identifiers without regressing terminal status, or use `whereKey(...)->whereNotIn('status', terminal_statuses)` for status, `submitted_at`, and `next_poll_at`. If the persisted row is already terminal, refresh and return it without changing terminal status or poll scheduling. Add a fast-webhook-before-submission-ack test.

### New validation notes

Retest stale non-terminal lifecycle update after terminal persistence and expect terminal status, terminal payload, `next_poll_at = null`, and no requeued polling; this specific path now has source and test evidence. Retest fast terminal webhook before submission acknowledgement and expect `applySubmission()` not to regress terminal status or schedule polling. Retest callback-token match before provider IDs exist and define whether first webhook atomically binds provider IDs or remains accepted by token only. Retest outbound webhook egress guard for unresolved DNS, DNS-to-private, DNS rebinding, and bracketed IPv6 private targets. No Docker, scanner, network, live provider calls, migrations, queues, or active endpoint tests run in this pass.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Submission acknowledgement can still regress fast-webhook terminal records (low): unresolved — `app/Services/AI/Lifecycle/StateTransitionService.php:18-24` still writes submission status, provider IDs, `submitted_at`, and `next_poll_at` with no persisted terminal-status guard.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved — `app/Actions/v1/ProviderWebhook/Handle.php:35-44` still accepts callback-token matches before provider IDs exist.
- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved — `app/Jobs/AI/DeliverImageGenerationWebhook.php:73-100` still does not fail closed on empty DNS resolution and does not pin the resolved IP.

### New findings

#### Medium

##### 🟡 risk: artifact download uses authenticated arbitrary output URLs

- **Location** — `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:376-386`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:425-433`; `app/Services/AI/Lifecycle/ArtifactStorageService.php:51-53`; `app/Services/AI/Lifecycle/ArtifactStorageService.php:71-84`; `app/Services/AI/Base/AbstractProviderDriver.php:47-57`; `app/Services/AI/Replicate/ReplicateProviderDriver.php:273-280`
- **Evidence** — Replicate success normalization copies each provider `output` string into `GeneratedImageData::sourceUrl`. Artifact storage passes that URL to `providerDriver->downloadOutput($sourceUrl)`. Base download then performs `get($url)` with no scheme, host, DNS/IP, redirect, content-type, or byte-size guard. Replicate `downloadPendingRequest()` attaches the Replicate bearer token to that arbitrary absolute URL.
- **Impact** — Malicious provider output, compromised webhook signing, or exposed `local`/`testing` webhook flow can make the server fetch internal URLs and send the Replicate API token to the target host. Large responses can also consume memory and disk before retention ever runs.
- **False-positive notes** — Production webhooks fail closed when `REPLICATE_WEBHOOK_SECRET` is missing, and normal Replicate outputs should point at Replicate-owned asset hosts. The code still crosses a network trust boundary without enforcing that assumption, and it sends provider API auth to non-API asset hosts.
- **Remediation** — Strip authorization headers from artifact downloads unless the URL is same-origin with the provider API and auth is required. Allowlist expected asset hosts such as Replicate delivery domains. Require `https`, disable or revalidate redirects, resolve DNS and block private/link-local/loopback/metadata ranges, fail closed on unresolved hosts, and enforce max bytes plus image MIME sniffing before public storage.

##### 🟡 risk: prune can orphan public artifacts when delete fails

- **Location** — `config/filesystems.php:41-47`; `app/Console/Commands/PruneExpiredArtifacts.php:42-44`; `app/Console/Commands/PruneExpiredArtifacts.php:48-62`; `routes/console.php:12`
- **Evidence** — Public disk has `throw` disabled. Prune checks `exists()`, calls `delete($path)`, increments the count without checking the boolean result, then nulls `result_files`, nulls image `source_url`, and clears `expires_at`. Scheduler runs prune hourly, but failed deletes are no longer tracked after metadata is cleared.
- **Impact** — A permission, filesystem, or adapter failure can leave the generated file reachable under `/storage` after expiry while the database no longer has enough metadata for a later retry. This violates 24h artifact deletion expectations and can extend public access indefinitely.
- **False-positive notes** — Normal local deletes should succeed, and tests cover the success path. Failure-path behavior is still insecure because Laravel local disk suppresses delete errors by configuration.
- **Remediation** — Check `delete()` return value or set the artifact disk to throw on write/delete errors. Clear each file from `result_files` only after confirmed deletion. Keep `expires_at` and remaining file metadata when any delete fails, log the failure, and retry on the next schedule run.

#### Low

##### 🟡 risk: local artifacts are bearerless public storage links

- **Location** — `app/Services/AI/Lifecycle/ArtifactStorageService.php:31-50`; `app/Services/AI/Lifecycle/ArtifactStorageService.php:74-93`; `app/Services/AI/Lifecycle/ResultFinalizer.php:64-70`; `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:28-38`; `config/filesystems.php:41-45`
- **Evidence** — Stored images always use disk `public`. Result metadata stores and API status returns `public_url`, plus `disk` and `path`. The public disk maps storage to `APP_URL/storage`, so artifact fetches bypass image status route middleware and any future record authorization.
- **Impact** — Anyone who gets the URL can fetch the generated image until prune deletes it. ULID paths make blind guessing hard, but leaked status responses, logs, browser history, or outbound webhook payloads turn the URL into bearer access.
- **False-positive notes** — This may match product intent for shareable 24h links. Existing image routes remain production-gated by `env.local_testing`, reducing current exposure. If generated images are confidential, public disk is too broad.
- **Remediation** — Use a private disk and serve artifacts through an authorized route or signed temporary URL capped by `expires_at`. If public links are required, return only the URL, not disk/path internals, and document bearer-link semantics.

### New validation notes

No path traversal found in current Replicate artifact paths: filenames use the record ULID and current drivers emit canonical `png`, `jpeg`, or `webp` formats. Retest artifact download with private IP, unresolved DNS, redirect-to-private, non-image body, huge body, and non-Replicate host and expect rejection with no provider token sent. Retest delete failure by forcing `Storage::disk('public')->delete()` to return false and expect file metadata plus `expires_at` retained for retry. Retest public artifact URL after successful prune and expect 404. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Artifact download uses authenticated arbitrary output URLs (medium): resolved for arbitrary-host SSRF and token exfiltration — `app/Services/AI/Base/AbstractProviderDriver.php:57-85` now requires HTTPS and enforces `authorizedDownloadHosts()` before any request; `app/Services/AI/Base/AbstractProviderDriver.php:87-115` disables redirects and rejects non-image, empty, or over-50 MB responses; `app/Services/AI/Replicate/ReplicateProviderDriver.php:276-293` limits Replicate artifact downloads to the configured Replicate API host and `replicate.delivery` while attaching Replicate auth only to those allowed hosts. `tests/Unit/Services/AI/Replicate/ReplicateDownloadOutputTest.php:18-121` covers authorized Replicate hosts, token header presence, and external-host rejection.
- Prune can orphan public artifacts when delete fails (medium): resolved — `app/Console/Commands/PruneExpiredArtifacts.php:55-74` now checks the delete return value, retains still-present failed files, logs retry metadata, and increments failure count; `app/Console/Commands/PruneExpiredArtifacts.php:93-96` preserves `result_files` when any local file remains. `tests/Feature/Console/Commands/PruneExpiredArtifactsTest.php:90-129` covers failed delete retaining `result_files` and `expires_at`.
- Submission acknowledgement can regress fast-webhook terminal records (low): resolved — `app/Services/AI/Lifecycle/StateTransitionService.php:25-41` now guards submission status writes with a persisted non-terminal check and only fills provider IDs when the row is already terminal. `tests/Unit/Services/AI/Lifecycle/StateTransitionServiceTest.php:99-126` covers terminal rows staying terminal with no `next_poll_at` reschedule.
- Local artifacts are bearerless public storage links (low): unresolved by design/current implementation — `app/Services/AI/Lifecycle/ArtifactStorageService.php:31-49` and `app/Services/AI/Lifecycle/ArtifactStorageService.php:74-92` still store artifacts on the `public` disk and return `public_url`; `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:28-38` still returns result and file URLs. Retention now limits exposure to intended prune window when deletion succeeds.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved — `app/Services/AI/Replicate/ReplicateProviderDriver.php:202-213` still reads `callback_token` from the unsigned query string, and `app/Actions/v1/ProviderWebhook/Handle.php:35-44` still accepts callback-token matches when provider IDs are not yet stored.
- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved and out of this retention/auth hardening diff — `app/Jobs/AI/DeliverImageGenerationWebhook.php:73-100` still does not fail closed on empty DNS resolution and does not pin the resolved IP used by the later HTTP request.

### New findings

None.

### New validation notes

No high or medium unresolved vulnerability remains in the reviewed local-artifact retention and Replicate download scope. Retest artifact download with non-HTTPS, no-host, external host, `notreplicate.delivery.evil.com`, non-image content type, empty body, over-50 MB body, and redirect responses; expect rejection and no request for rejected hosts. Retest successful `replicate.delivery`, subdomain, and API-host downloads and expect Replicate bearer auth only on those allowed hosts. Retest prune success and delete-failure paths and expect successful deletes clear `result_files`/`expires_at`, while failed deletes retain metadata for retry. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Local artifacts are bearerless public storage links (low): unresolved by design/current implementation; not changed by pricing diff.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved; not changed by pricing diff.
- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved; not changed by pricing diff.
- Artifact download uses authenticated arbitrary output URLs (medium), prune can orphan public artifacts when delete fails (medium), and submission acknowledgement can regress fast-webhook terminal records (low): still resolved based on prior evidence; not re-tested in this pricing pass.

### New findings

#### Low

##### 🟡 risk: calculated price can be omitted after resolution fallback

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:40`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:52-84`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:248-273`; `app/Actions/v1/Image/Generate.php:33-45`; `app/Services/AI/Replicate/Images/NanoBanana2.php:163-174`; `app/Services/AI/Replicate/Images/NanoBananaPro.php:159-168`; `app/Services/AI/Replicate/Images/Flux2Max.php:177-188`; `app/Services/AI/Lifecycle/ResultFinalizer.php:72-77`; `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:40-46`; `app/Services/AI/Lifecycle/OutboundWebhookPayloadFactory.php:26-32`; `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:95-100`; `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:417-506`
- **Evidence** — Request validation accepts any lowercase positive `Nk` resolution. Replicate model drivers intentionally map unsupported tiers to nearest higher or highest provider tier; test coverage proves `google/nano-banana-2` maps `3k` to provider `4K`. The normalized request stored in `effective_payload` keeps the client-supplied `resolution` instead of the resolved billing/provider tier. Price calculators for Nano Banana 2, Nano Banana Pro, and Flux 2 Max only match `1k`, `2k`, and `4k`; unknown tiers return `null`. Finalizer stores price only when `PriceData` is non-null, and status/outbound webhook payloads omit price when `price_amount_micros` is null.
- **Impact** — Successful jobs using valid fallback tiers can generate higher-cost provider work while Envai stores and exposes no price. Status clients and outbound webhook consumers may treat missing price as free, unbilled, or audit-incomplete. If these fields later feed billing, quota, or customer cost display, this becomes financial integrity risk.
- **False-positive notes** — No raw secret or credential leak found in price exposure. Price is calculated from stored request/response state, not from user-supplied raw price. `ResultFinalizer` locks terminal writes, so no new stale terminal overwrite of stored price was found. Current real image routes remain `local`/`testing` gated, reducing public exploitability.
- **Remediation** — Store the resolved canonical billing tier or provider pricing tier in `effective_payload`, not only the client-requested resolution. Base `calculatePrice()` on that resolved tier. Add tests for `3k` and above-highest fallback tiers on Nano Banana 2, Nano Banana Pro, and Flux 2 Max. If a successful price cannot be calculated, expose an explicit `price_unavailable` reason or fail unpriceable requests before provider dispatch; do not silently omit price when consumers may rely on it.

### New validation notes

Retest `google/nano-banana-2` with `resolution=3k` and expect provider payload `4K` plus stored price `0.151000` USD per output image. Retest `google/nano-banana-pro` with `resolution=3k` and expect provider payload `4K` plus stored price `0.240000` USD per output image. Retest `black-forest-labs/flux-2-max` with `resolution=3k` and expect provider payload `4 MP` plus stored price `0.160000` USD per output image. Retest unknown-price models, such as `qwen/qwen-image`, and ensure clients see an explicit unknown-price state if price is unavailable. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-30 by security-review-specialist

### Prior finding status

- Calculated price can be omitted after resolution fallback (low): resolved — `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:93-135` now resolves the effective canonical billing resolution to the mapped tier, nearest higher tier, or highest tier; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:301-318` writes that canonical tier into normalized request data; `app/Actions/v1/Image/Generate.php:33-45` persists the normalized payload in `effective_payload`. `NanoBanana2`, `NanoBananaPro`, and `Flux2Max` price calculation reads that persisted canonical resolution at `app/Services/AI/Replicate/Images/NanoBanana2.php:163-170`, `app/Services/AI/Replicate/Images/NanoBananaPro.php:159-165`, and `app/Services/AI/Replicate/Images/Flux2Max.php:177-184`. `app/Services/AI/Lifecycle/ResultFinalizer.php:72-77` persists non-null calculated price, and `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:40-46` plus `app/Services/AI/Lifecycle/OutboundWebhookPayloadFactory.php:26-31` expose it when set.
- Pricing fallback tests: partially complete but enough for source validation — `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:95-102` covers `google/nano-banana-2` `3k` normalization to `4k`, `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:159-169` covers `black-forest-labs/flux-2-max` `3k` normalization to `4k`, and `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:644-685` covers fallback-priced records for Nano Banana 2, Flux 2 Max, and Nano Banana Pro. Direct Nano Banana Pro `3k` normalization and above-highest end-to-end normalization tests are still absent, but the fixed path is shared in the abstract driver.
- Local artifacts are bearerless public storage links (low): unresolved by pricing work — `app/Services/AI/Lifecycle/ArtifactStorageService.php:31-50` and `app/Services/AI/Lifecycle/ArtifactStorageService.php:74-92` still store generated artifacts on the `public` disk and return public URLs.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved by pricing work — `app/Services/AI/Replicate/ReplicateProviderDriver.php:202-213` still reads `callback_token` from the query string, and `app/Actions/v1/ProviderWebhook/Handle.php:35-44` still accepts token-matched rows when provider IDs are not yet stored.
- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved by pricing work — `app/Jobs/AI/DeliverImageGenerationWebhook.php:73-100` still returns true after empty DNS resolution and still does not pin the resolved IP used by the later HTTP request at `app/Jobs/AI/DeliverImageGenerationWebhook.php:56-60`.

### New findings

None.

### New validation notes

No unresolved vulnerability remains in the latest pricing fallback fix. Retest full terminal flow for `google/nano-banana-2`, `google/nano-banana-pro`, and `black-forest-labs/flux-2-max` with `resolution=3k` and above-highest tiers, then assert `effective_payload.resolution = 4k`, provider payload uses `4K` or `4 MP`, `price_amount_micros` is non-null, status response includes `price`, and outbound webhook payload includes `price`. Add direct Nano Banana Pro normalization and above-highest normalization regression tests to close coverage gaps. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Calculated price can be omitted after resolution fallback (low): still resolved — effective canonical resolution remains persisted before pricing, and fallback-pricing tests still cover Nano Banana 2, Nano Banana Pro, and Flux 2 Max fallback records.
- Local artifacts are bearerless public storage links (low): unresolved by this pricing/model-driver work.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved by this pricing/model-driver work.
- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved by this pricing/model-driver work.
- Artifact download host hardening, prune delete-failure retry, and submission acknowledgement terminal-status guard: still resolved based on prior source evidence; not actively retested in this pass.

### New findings

#### Medium

##### 🟡 risk: Flux 2 Max price omits Replicate input-image megapixel charge

- **Location** — `app/Services/AI/Replicate/Images/Flux2Max.php:99-101`; `app/Services/AI/Replicate/Images/Flux2Max.php:177-203`; `app/Services/AI/Helpers/ImageInputNormalizer.php:15-33`; `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:582-619`
- **Evidence** — Flux 2 Max forwards canonical `input_images` to Replicate. Its price calculator reads only the stored canonical `resolution`, computes fixed `run_cost_micros = 40_000`, computes `output_megapixel_cost_micros`, and never adds input image megapixels. `ImageInputNormalizer` forwards URL/base64 strings without capturing dimensions. Unit tests assert only run plus output-megapixel pricing. Public Replicate billing fetched 2026-05-31 for `black-forest-labs/flux-2-max` lists `$0.04` per run, `$0.03` per input image megapixel, and `$0.03` per output image megapixel.
- **Impact** — Any successful Flux 2 Max request with input images can store and expose a price lower than actual Replicate spend. Billing, quotas, customer cost display, and audit records become wrong. Larger or multiple input images widen the mismatch.
- **False-positive notes** — Text-only Flux 2 Max requests match current run/output pricing. Real image routes remain gated to `local`/`testing`, reducing public exploitability. External pricing can change, but live Replicate-hosted data currently shows the missing input-MP component.
- **Remediation** — Include input image megapixel cost or mark price unavailable when input image megapixels cannot be trusted. Capture dimensions for base64 inputs locally and for URL inputs only through hardened egress with SSRF/DNS guards, or derive cost from provider-returned authoritative billing metadata if Replicate exposes it. Store input megapixels and cost in `effective_payload`/`price_breakdown`. Add tests for Flux 2 Max with one and many input images.

#### Low

##### 🟡 risk: GPT Image 2 provider constraints are not enforced before dispatch

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:44`; `app/Http/Requests/v1/Image/GenerateRequest.php:47`; `app/Services/AI/Replicate/Images/GptImage2.php:75-82`; `app/Services/AI/Replicate/Images/GptImage2.php:85-111`; `app/Services/AI/Replicate/Images/GptImage2.php:126-149`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:163-190`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:217-229`; `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:253-335`
- **Evidence** — Form request accepts any numeric `aspect_ratio` pattern and any `model_settings` array. `GptImage2` declares `quality_mode`, `background`, `moderation`, and `number_of_images` without `enum` or `range`, then forwards those settings to Replicate. Shared validation only checks enum/range when schema entries provide them. Shared aspect-ratio resolver passes unsupported ratios through unchanged. Tests cover valid mapping and unknown setting keys, not invalid enum values or `number_of_images` bounds. Public Replicate model schema fetched 2026-05-31 restricts GPT Image 2 to aspect ratios `1:1`, `3:2`, `2:3`; quality `low`, `medium`, `high`, `auto`; moderation `auto`, `low`; and `number_of_images` 1 through 10.
- **Impact** — Bad GPT Image 2 requests can be persisted and sent upstream before failing with provider validation errors. That leaves accepted local rows with no provider IDs on submit failure and makes error behavior depend on Replicate instead of Envai 422 validation. If upstream later coerces unknown quality values, price calculation can return `null` and omit price.
- **False-positive notes** — No provider misrouting found: `app/Services/AI/Replicate/ReplicateProviderDriver.php:51-52` registers `openai/gpt-image-2`, and registry duplicate checks remain in place. `openai_api_key` is not exposed because unknown model settings are rejected.
- **Remediation** — Add GPT Image 2 enum/range constraints to `modelSettingsSchema()`. Add per-model aspect-ratio allowlists or fallback/reject logic before transport. Add tests for invalid `quality_mode`, `background`, `moderation`, `number_of_images` below 1/above 10, and unsupported aspect ratios.

### New validation notes

Retest Flux 2 Max with input images and assert stored/exposed price includes run, output megapixels, and input image megapixels, or exposes explicit `price_unavailable`. Retest GPT Image 2 invalid aspect ratios and invalid model settings and expect local 422 before provider dispatch or persistence side effects. Confirm `openai/gpt-image-2` still resolves to `GptImage2` and unknown provider settings, including `openai_api_key`, remain rejected. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to fetch public Replicate pricing/model pages and sync markdownlint config, not to exercise target endpoints.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Flux 2 Max price omits Replicate input-image megapixel charge (medium): partially resolved — `app/Services/AI/Replicate/Images/Flux2Max.php:190-213` now adds input-megapixel cost for raw base64 images, and `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:1028-1078` covers one and many raw base64 images. Residual remains for accepted URL inputs and data-URI base64 inputs because they still produce `null` price with no explicit unavailable state.
- GPT Image 2 provider constraints are not enforced before dispatch (low): resolved — `app/Services/AI/Replicate/Images/GptImage2.php:14-17` defines supported aspect ratios, `app/Services/AI/Replicate/Images/GptImage2.php:83-87` adds enum/range constraints, and `app/Services/AI/Replicate/Images/GptImage2.php:156-164` falls unsupported ratios back to `1:1`. `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:306-441` covers valid ratios, fallback, and invalid settings.
- Calculated price can be omitted after resolution fallback (low): still resolved — effective canonical resolution remains persisted before price calculation.
- Local artifacts are bearerless public storage links (low): unresolved by this model-driver work.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved by this model-driver work.
- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved by this model-driver work.

### New findings

#### Medium

##### 🟡 risk: Flux 2 Max still omits price for accepted URL and data-URI image inputs

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:155-162`; `app/Services/AI/Helpers/ImageInputNormalizer.php:22-29`; `app/Services/AI/Replicate/Images/Flux2Max.php:190-194`; `app/Services/AI/Replicate/Images/Flux2Max.php:241-252`; `app/Services/AI/Lifecycle/ResultFinalizer.php:72-77`; `app/Http/Resources/v1/Image/ImageGenerationStatusResource.php:40-46`; `app/Services/AI/Lifecycle/OutboundWebhookPayloadFactory.php:26-31`; `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:993-1006`; `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:1028-1078`
- **Evidence** — Request validation accepts base64 data URIs by stripping text before the comma only for validation. The normalizer preserves already-prefixed `data:` payloads and wraps raw base64 into data URIs for provider dispatch. Flux 2 Max price calculation returns `null` when input megapixels cannot be computed, rejects URL inputs, and decodes base64 without stripping a `data:*;base64,` prefix. Tests assert URL input images return `null` price and only cover raw base64 pricing. Finalizer persists price only when non-null, and status/outbound webhook payloads include price only when `price_amount_micros` exists.
- **Impact** — Successful Flux 2 Max jobs with URL images or data-URI base64 images can incur Replicate input-megapixel charges while Envai stores and exposes no price. Billing, quota, customer cost display, and audit consumers may treat omitted price as free or complete.
- **False-positive notes** — Raw base64 without a data URI is now priced. URL dimensions cannot be trusted without a hardened fetch path. If all consumers treat missing price as unknown and block billing/quota decisions, impact drops. Current real image routes remain gated to `local`/`testing`, reducing public exploitability.
- **Remediation** — Strip data-URI prefixes before local dimension parsing. For URL inputs, either reject Flux 2 Max before provider dispatch when price is mandatory, derive dimensions through hardened SSRF-safe fetch/metadata, or persist and expose explicit `price_unavailable` with a reason. Do not silently omit price for successful priced models.

### New validation notes

Retest Flux 2 Max with raw base64, data-URI base64, URL, and mixed input images. Expect raw and data-URI base64 to include input-megapixel cost. Expect URL and mixed inputs to either fail before dispatch or persist/expose explicit `price_unavailable`. Retest GPT Image 2 invalid `quality_mode`, `background`, `moderation`, out-of-range `number_of_images`, `16:9`, and `as_input_image`; expect local rejection or documented `1:1` fallback before transport. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Flux 2 Max still omits price for accepted URL and data-URI image inputs (medium): partially resolved — data-URI base64 is now priced. `app/Services/AI/Replicate/Images/Flux2Max.php:250-258` strips the data-URI prefix before strict base64 decode, `app/Services/AI/Replicate/Images/Flux2Max.php:260-265` derives image dimensions, and `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:1080-1103` asserts input-megapixel surcharge for data-URI base64. URL and mixed inputs remain unresolved: `app/Services/AI/Replicate/Images/Flux2Max.php:239-243` rejects non-base64 entries for pricing, `app/Services/AI/Replicate/Images/Flux2Max.php:190-194` returns `null` price when input megapixels are unknown, and tests still assert `null` price for URL and mixed inputs at `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:993-1025`.
- GPT Image 2 provider constraints are not enforced before dispatch (low): resolved — `app/Services/AI/Replicate/Images/GptImage2.php:14-17` allowlists aspect ratios, `app/Services/AI/Replicate/Images/GptImage2.php:83-87` declares enum/range constraints, and `app/Services/AI/Replicate/Images/GptImage2.php:156-164` falls unsupported ratios back to `1:1`. Tests cover invalid settings and fallback paths at `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:331-441`.
- Calculated price can be omitted after resolution fallback (low): still resolved — `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:93-135` still resolves effective canonical billing resolution before persistence, and pricing tests still cover fallback-priced records.
- Local artifacts are bearerless public storage links (low): unresolved by this pricing/model-driver work.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved by this pricing/model-driver work.
- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved by this pricing/model-driver work.

### New findings

None. Remaining pricing risk is the prior Flux 2 Max URL/mixed-input price omission.

### New validation notes

Retest Flux 2 Max with data-URI base64 and expect input-megapixel surcharge persisted and exposed. Retest Flux 2 Max with URL-only and mixed URL/base64 inputs and expect request rejection before provider dispatch, SSRF-safe dimension pricing, or explicit persisted/exposed `price_unavailable`; do not accept silent missing price. Retest GPT Image 2 invalid settings and unsupported ratios to confirm local fallback/rejection still happens before transport. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Flux 2 Max still omits price for accepted URL and data-URI image inputs (medium): partially resolved — data-URI base64 remains priced, and safe parseable URL plus mixed URL/base64 inputs now include input-megapixel cost through `RemoteImageProber`. Silent price omission remains for accepted URL inputs when probing cannot verify dimensions.
- Calculated price can be omitted after resolution fallback (low): still resolved — effective canonical resolution still drives `Flux2Max` output-megapixel pricing.
- Local artifacts are bearerless public storage links (low): unresolved by this remote-probing/pricing work.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved by this remote-probing/pricing work.
- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved by this remote-probing/pricing work.

### New findings

#### Medium

##### 🟡 risk: Flux 2 Max URL pricing still fails silently when probing cannot verify dimensions

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:131-146`; `app/Services/AI/Replicate/Images/Flux2Max.php:205-209`; `app/Services/AI/Replicate/Images/Flux2Max.php:256-299`; `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:994-1052`; `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:1055-1198`
- **Evidence** — URL image validation accepts any `http` or `https` payload. `Flux2Max::calculatePrice()` now calls `computeInputMegapixels()` and prices safe parseable URL and mixed inputs. But when `RemoteImageProber::probe()` returns null, the whole price returns null. Tests assert null price for loopback, link-local, private, non-image content type, HTTP error, redirect, and over-budget URL cases.
- **Impact** — Successful Flux 2 Max jobs can still store and expose no price when Replicate accepts a URL that Envai refuses or fails to probe, such as common redirecting image URLs, image responses without `image/*` content type, or compressed images over 2 MB. Billing, quota, customer cost display, and audit consumers can still misread missing price as free or complete.
- **False-positive notes** — Safe public image URLs that return small `image/*` bodies are now priced, including mixed base64 plus URL inputs. Private/local URL probing is blocked before Envai sends the local probe. If downstream consumers treat null price as hard failure or unknown, financial impact drops.
- **Remediation** — Before provider dispatch, reject Flux 2 Max URL inputs that cannot be priced, or persist and expose explicit `price_unavailable` with a reason. If URL pricing stays best-effort, align the prober with provider fetch behavior for redirects/content types/byte limits, while keeping SSRF controls.

#### Low

##### 🟡 risk: remote image prober has residual SSRF and transfer-size gaps

- **Location** — `app/Services/AI/Helpers/RemoteImageProber.php:26-46`; `app/Services/AI/Helpers/RemoteImageProber.php:60-64`; `app/Services/AI/Helpers/RemoteImageProber.php:75-106`; `app/Services/AI/Helpers/RemoteImageProber.php:157-181`; `app/Services/AI/Replicate/Images/Flux2Max.php:294-299`
- **Evidence** — Prober limits scheme to `http`/`https`, resolves the host, rejects common private/loopback/link-local/multicast ranges, disables redirects, and sends only `Accept: image/*`. It then performs a normal HTTP GET to the original hostname with no resolved-IP pinning, no connect-time revalidation, no IPv4-mapped IPv6 denial, and no streaming byte cap before `body()` loads the full response.
- **Impact** — Attacker-controlled URL inputs can still create residual blind SSRF risk through DNS rebinding/resolver mismatch or IPv4-mapped IPv6 edge cases. Large responses can be downloaded into memory before the 2 MB check rejects them. No Envai or Replicate auth header leakage was found in this prober path.
- **False-positive notes** — No `withToken()` or `Authorization` use exists in `RemoteImageProber`, and app code shows no global HTTP auth middleware. Redirects are disabled and common private A/AAAA answers are denied, so this is residual hardening risk, not the earlier arbitrary authenticated fetch class.
- **Remediation** — Use a shared hardened egress helper. Fail closed on unresolved DNS. Normalize literal IPv4, bracketed IPv6, and IPv4-mapped IPv6 through the same denylist. Pin the resolved public IP or use an egress proxy that revalidates at connect time. Enforce max bytes while streaming instead of after full body load.

### New validation notes

Retest Flux 2 Max with raw base64, data-URI base64, safe URL, mixed safe URL/base64, redirecting URL, image URL with missing or non-image content type, over-2 MB image body, unresolved DNS, private IPv4, private AAAA, IPv4-mapped IPv6, and DNS rebinding. Expect priced output for trusted parseable inputs; for unpriceable accepted URLs, expect request rejection or explicit persisted/exposed `price_unavailable`, not silent null price. Confirm no provider/API bearer header is sent by the probe. No Docker, scanner, live provider calls, migrations, queues, or active endpoint tests run in this pass. Network was used only to sync markdownlint config per repository workflow, not to test target code.

## Update: 2026-05-31 by security-review-specialist

### Prior finding status

- Flux 2 Max URL pricing still fails silently when probing cannot verify dimensions (medium): resolved in the focused flow — `app/Services/AI/Replicate/Images/Flux2Max.php:186-211` now measures all input images during normalization and throws before dispatch when any URL or base64 input cannot be measured; `app/Actions/v1/Image/Generate.php:33-48` normalizes before record creation and Replicate submission; `app/Services/AI/Data/Requests/ImageGenerationRequestData.php:24-49` persists `input_megapixels` in the normalized payload; `app/Services/AI/Replicate/Images/Flux2Max.php:234-257` prices from that persisted value.
- Remote image prober has residual SSRF and transfer-size gaps (low): unresolved — `app/Services/AI/Helpers/RemoteImageProber.php:26-50` validates DNS before a normal GET to the original host; `app/Services/AI/Helpers/RemoteImageProber.php:64-68` loads the whole body before enforcing the 2 MiB cap; `app/Services/AI/Helpers/RemoteImageProber.php:161-185` still lacks IPv4-mapped IPv6 denial and connect-time IP pinning.
- Calculated price can be omitted after resolution fallback (low): still resolved — canonical resolution remains normalized before persistence and Flux 2 Max price uses the persisted `effective_payload.resolution`.
- Local artifacts are bearerless public storage links (low): unresolved by this Flux 2 Max pricing/rejection work.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): unresolved by this Flux 2 Max pricing/rejection work.
- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved by this Flux 2 Max pricing/rejection work.

### New findings

None.

### New validation notes

Retest Flux 2 Max through `POST /api/v1/images/generations` with raw base64, data-URI base64, safe URL, and mixed safe URL/base64 inputs; expect `202`, `effective_payload.input_megapixels`, and non-null stored/exposed price after successful finalization. Retest invalid base64, loopback, link-local, private, redirecting, non-image content type, HTTP-error, over-2 MiB, and unmeasurable URL inputs; expect `422` before `ImageGenerationRequestRecord` creation and before Replicate dispatch. Retest prober hardening with DNS rebinding, IPv4-mapped IPv6, and large streaming bodies. No Docker, scanner, network, live provider calls, migrations, queues, or active endpoint tests run in this pass.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Outbound webhook egress guard DNS and IPv6 gaps (low): unresolved and now reachable through the fixed dispatch path — `DeliverImageGenerationWebhook` is dispatchable, `QueueImageGenerationWebhook` dispatches it from `ImageGenerationFinalized`, and `ResultFinalizer` emits that event after terminal persistence. The job still validates DNS before a normal HTTP client POST to the original URL, returns true when no A or AAAA records resolve, and does not pin the resolved public IP or normalize bracketed IPv6 literals into the denylist.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): not reviewed in this dispatchability pass.
- Local artifacts are bearerless public storage links (low): not reviewed in this dispatchability pass.
- Remote image prober residual SSRF and transfer-size gaps (low): not reviewed in this dispatchability pass.

### New findings

None. Static dispatchability adds no public dispatch endpoint and queue payloads carry request IDs only. The only security-relevant change is reachability of the existing outbound webhook egress residual.

### New validation notes

Reviewed focused diff, job/listener/command dispatch paths, event wiring, finalizer, webhook payload construction, request validation, route gating, and related unit tests. Retest outbound webhook delivery against unresolved DNS, DNS-to-private, DNS rebinding, bracketed private IPv6, IPv4-mapped IPv6, and duplicate finalized events; expect no internal or private-network POST and no duplicate delivery. No Docker, scanner, Sail tests, queue workers, active endpoint tests, provider calls, or target network tests run. Network use was limited to syncing markdownlint configuration.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Outbound webhook egress guard DNS and IPv6 gaps (low): partially resolved — `DeliverImageGenerationWebhook` now fails closed when DNS returns no A or AAAA records, rejects literal private IPv4 and bracketed private/link-local/unique-local/multicast IPv6, rejects hostnames resolving to private IPs, disables redirects, and pins non-literal hosts with `CURLOPT_RESOLVE`. Residual remains for IPv4-mapped IPv6 literals and AAAA answers because `isDeniedIpv6()` does not map `::ffff:a.b.c.d` back through the IPv4 denylist.
- Webhook callback token not bound to signed provider identity for records without provider IDs (low): not reviewed in this dispatch and egress-hardening pass.
- Local artifacts are bearerless public storage links (low): not reviewed in this dispatch and egress-hardening pass.
- Remote image prober residual SSRF and transfer-size gaps (low): not reviewed in this dispatch and egress-hardening pass.

### New findings

#### Low

##### 🟡 risk: outbound webhook denylist misses IPv4-mapped IPv6 private targets

- **Location** — `app/Jobs/AI/DeliverImageGenerationWebhook.php:42-61`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:84-85`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:126-151`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:194-202`; `app/Jobs/AI/DeliverImageGenerationWebhook.php:242-266`; `tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php:189-199`
- **Evidence** — Delivery resolves/validates the URL, then posts to the stored `webhook_url`. Literal IP hosts skip `CURLOPT_RESOLVE`. `resolveValidatedIp()` accepts bracketed IPv6 literals and delegates them to `isDeniedIp()`. `isDeniedIp()` routes IPv6 to `isDeniedIpv6()`. `isDeniedIpv6()` denies loopback, unspecified, link-local, unique-local, and multicast, but does not detect IPv4-mapped IPv6 such as `::ffff:127.0.0.1` or `::ffff:169.254.169.254`. Tests cover `::1`, `fe80::1`, `fc00::1`, `ff02::1`, and public `2001:db8::1`, but not IPv4-mapped private IPv6.
- **Impact** — A stored callback like `https://[::ffff:127.0.0.1]/webhook` or an AAAA record pointing at `::ffff:169.254.169.254` can bypass the job-side private IPv4 denylist on IPv6-capable stacks. That preserves a blind SSRF path for outbound completion payloads if image generation or queued delivery is exposed beyond private local/testing use.
- **False-positive notes** — Common private IPv4, unresolved DNS, private hostname resolution, normal private IPv6, redirects, and non-literal DNS rebinding are now covered better. Real image routes remain gated by `env.local_testing`, reducing current production exposure. Risk depends on runtime support for IPv4-mapped IPv6 routing.
- **Remediation** — Detect `::ffff:0:0/96` in `isDeniedIpv6()` and either deny all IPv4-mapped IPv6 addresses or extract the mapped IPv4 and pass it through `isDeniedIpv4()`. Add delivery and resolver tests for `https://[::ffff:127.0.0.1]/webhook`, `https://[::ffff:10.0.0.1]/webhook`, `https://[::ffff:169.254.169.254]/webhook`, and a hostname with an AAAA response in the mapped-private range.

### New validation notes

Retest outbound webhook delivery for unresolved DNS, DNS-to-private, DNS rebinding, literal private IPv4, bracketed private IPv6, and IPv4-mapped IPv6. Expect no HTTP request and no delivery event for rejected targets. Confirm public HTTPS host still delivers with redirects disabled and non-literal host pinning enabled. No Docker, scanner, Sail tests, queue workers, active endpoint tests, provider calls, or target network tests run. Network use was limited to syncing markdownlint configuration.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Outbound webhook denylist misses IPv4-mapped IPv6 private targets (low): resolved — `isDeniedIpv6()` now rejects IPv4-mapped IPv6 before other public IPv6 checks, `isIpv4MappedIpv6()` enforces the `::ffff:0:0/96` byte pattern, and delivery/resolver tests cover mapped loopback, link-local, private, public, and zero-prefix notation. Evidence: `app/Jobs/AI/DeliverImageGenerationWebhook.php:242-285`, `tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php:165-184`, `tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php:247-250`, `tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php:329-343`.
- Outbound webhook egress guard DNS and IPv6 gaps (low): resolved in the reviewed job path — delivery now requires HTTPS, fails closed on unresolved DNS, rejects denied literal and resolved IPs, disables redirects, pins non-literal hosts with `CURLOPT_RESOLVE`, and rejects IPv4-mapped IPv6. Evidence: `app/Jobs/AI/DeliverImageGenerationWebhook.php:37-44`, `app/Jobs/AI/DeliverImageGenerationWebhook.php:59-61`, `app/Jobs/AI/DeliverImageGenerationWebhook.php:77-104`, `app/Jobs/AI/DeliverImageGenerationWebhook.php:126-191`, `app/Jobs/AI/DeliverImageGenerationWebhook.php:194-285`.
- Webhook dispatchability path: resolved/no new security issue — `DeliverImageGenerationWebhook` and `PollImageGenerationRequest` are dispatchable, but no public dispatch endpoint was added; the listener dispatches only from `ImageGenerationFinalized`, and `ResultFinalizer` emits that event after locked terminal persistence. Evidence: `app/Jobs/AI/DeliverImageGenerationWebhook.php:15-20`, `app/Jobs/AI/PollImageGenerationRequest.php:15-20`, `app/Listeners/AI/QueueImageGenerationWebhook.php:12-15`, `app/Services/AI/Lifecycle/ResultFinalizer.php:35-110`.

### New findings

None in this focused dispatch and outbound-delivery pass.

### New validation notes

Reviewed focused diff, updated egress guard, listener/event/finalizer dispatch path, polling command/job path, and updated unit tests. Retest with Sail if needed: run `tests/Unit/Jobs/AI/DeliverImageGenerationWebhookTest.php`, `tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php`, and `tests/Unit/Listeners/AI/QueueImageGenerationWebhookTest.php`; include real-network or mocked-curl validation for `CURLOPT_RESOLVE` pinning if adding integration coverage. No Docker, scanner, Sail tests, queue workers, active endpoint tests, provider calls, or target network tests run. Network use was limited to syncing markdownlint configuration.
