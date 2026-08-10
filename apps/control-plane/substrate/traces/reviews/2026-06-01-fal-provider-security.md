---
status: completed
created_at: 2026-06-01
updated_at: 2026-06-01
reviewer: security-review-specialist
target: fal.ai provider image-generation flow
scope: .env.example, config/services.php, app/Providers/AiServiceProvider.php, app/Services/AI/Fal, Fal feature and unit tests, and directly related webhook, polling, exception, lifecycle, and artifact paths
supporting_docs:
  - git status --short, git diff --stat, and scoped git diff, run locally in session
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-05-31-google-vertex-provider-security.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
git_commit: dfec34e
branch: feature/base
topic: security review for fal.ai provider changes
---

## Summary

One medium and three low-risk Fal issues found. Main risk: Fal webhook verification proves a request was signed by Fal, but does not bind it to the Envai Fal account or to a known request before unmatched event persistence. Low risks cover raw provider diagnostics exposure, callback-token leakage through transport exception messages, and polling finalizing completed jobs as successful when result retrieval fails.

## Scope and methodology

Reviewed current session status, tracked config/provider diff, untracked Fal implementation files, Fal feature and unit tests, shared provider webhook handler, polling job, exception renderer, artifact storage, provider directives, async lifecycle directive, and existing security review threads. Source review only. No Docker, scanner, Sail tests, network, active endpoint tests, provider calls, queues, or migrations run.

## Findings by severity

### Medium

#### 🟡 risk: Fal webhooks are signed but not account-bound before event persistence

- **Location** — `config/services.php:48-55`; `app/Services/AI/Fal/FalProviderDriver.php:105-165`; `app/Services/AI/Fal/FalProviderDriver.php:168-179`; `app/Actions/v1/ProviderWebhook/Handle.php:58-78`; `tests/Unit/Services/AI/Fal/FalProviderDriverTest.php:430-452`
- **Evidence** — `verifyWebhook()` validates Fal headers, timestamp, body hash, and JWKS signature, but accepts any signed `X-Fal-Webhook-User-Id`; `config/services.php` has no expected Fal account/user ID or provider-specific shared secret. `parseWebhook()` trusts `callback_token` from the unsigned query string. The shared handler then saves an `ImageGenerationProviderEvent` even when no local record matched, marking it `unmatched` or `ignored-duplicate`. Tests cover missing headers and stale timestamp, but not account binding or unrelated signed Fal tenant webhooks.
- **Impact** — A signed Fal webhook for another Fal tenant can pass provider verification if sent to Envai's public `/api/v1/webhooks/providers/fal` route. That can write unmatched or duplicate provider-event rows and pollute audit data. If a callback token leaks before provider IDs are stored, the same gap can assist the existing token-first correlation race and influence a local lifecycle row.
- **False-positive notes** — Unsigned internet traffic is rejected, and known provider ID mismatches are rejected by the shared handler. No source evidence shows lifecycle takeover without a valid Fal-signed webhook plus a leaked or guessed callback token. No live Fal docs or network checks were run.
- **Remediation** — Add an account-binding check after signature verification, such as `FAL_WEBHOOK_USER_ID`, and reject mismatched user IDs before parsing. Require a valid callback token or known provider request/job ID before saving Fal provider events, or store unrelated signed events in a separately throttled quarantine. Add request-size limits, route throttling, and a unique idempotency constraint for accepted provider events.

### Low

#### 🟡 risk: Fal provider diagnostics can reach API clients and logs

- **Location** — `app/Services/AI/Fal/FalProviderDriver.php:79-88`; `app/Services/AI/Fal/FalProviderDriver.php:219-228`; `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php:440-451`; `bootstrap/app.php:98-116`
- **Evidence** — Fal submit and poll errors copy upstream `detail` or `error` into `ProviderResponseException` meta as `error_type`. The API exception renderer returns allowlisted `error_type` to clients. Terminal Fal failures also log raw `fal_error` from provider payloads.
- **Impact** — Provider diagnostics, moderation text, prompt fragments, or future provider-sensitive fields can leak to API clients or normal application logs. No Fal API key echo path was found in current code.
- **False-positive notes** — Public image submission routes remain gated by `env.local_testing`, and terminal status payloads expose sanitized failure messages with only an error hash. The leak is non-terminal exception metadata and server log context.
- **Remediation** — Return stable Envai error codes/messages only. Keep raw provider diagnostics out of API metadata and normal logs; log only provider status, safe code, request ID, and a hash after redaction.

#### 🟡 risk: Fal transport exceptions can log callback tokens

- **Location** — `app/Services/AI/Fal/FalProviderDriver.php:63-75`; `app/Services/AI/Fal/FalProviderDriver.php:207-217`; `app/Services/AI/Fal/FalProviderDriver.php:239-248`; `app/Services/AI/Fal/FalProviderDriver.php:293-305`; `app/Services/AI/Exceptions/ProviderTransportException.php:14-19`; `bootstrap/app.php:122-129`
- **Evidence** — Submission adds the Envai webhook URL, including `callback_token`, to the Fal request URL as `fal_webhook`. Connection exception handlers concatenate raw `$e->getMessage()` into `ProviderTransportException` messages and metadata. API clients receive a generic 500, but Laravel can still report unhandled exception messages to logs or error trackers.
- **Impact** — If the HTTP client includes the failed URL in connection, DNS, TLS, or timeout errors, internal callback tokens can land in logs or APM. A leaked token can help rebind a signed webhook during the existing pre-provider-ID correlation race.
- **False-positive notes** — No Fal API key is placed in the URL; auth is in the `Authorization` header. Impact depends on HTTP exception message contents and log access controls.
- **Remediation** — Throw stable transport messages such as `Fal queue submission failed.` without raw exception text. Redact `fal_webhook`, `callback_token`, and query strings before hashing or logging raw transport errors. Add regression tests with exception strings containing callback tokens.

#### 🟡 risk: Fal polling can finalize success when result fetch fails

- **Location** — `app/Services/AI/Fal/FalProviderDriver.php:231-255`; `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php:353-364`; `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php:383-407`; `app/Services/AI/Lifecycle/ResultFinalizer.php:51-78`
- **Evidence** — `poll()` maps status response data into payload. When status is `COMPLETED`, it fetches the result URL, but if that second request is non-2xx it silently keeps the original `COMPLETED` payload. The model driver maps `COMPLETED` to `Succeeded`, normalizes missing image URLs into an empty image list, and the finalizer can persist a terminal success with no files or price.
- **Impact** — A transient or malformed result retrieval can consume provider work, mark Envai success, skip artifact storage, omit price, dispatch completion, and stop polling. Status and outbound webhook consumers can see a successful job with no generated output.
- **False-positive notes** — Normal Fal completion responses should include image URLs, and webhook completion may carry the result payload directly. This finding targets the polling fallback/result retrieval trust boundary.
- **Remediation** — Treat completed status without a successfully fetched, valid result payload as retryable or terminal failed, not success. Require at least one valid image URL before `GenerationStatus::Succeeded`. Add tests for completed status plus result 404/500, non-JSON, scalar JSON, empty images, and unauthorized output hosts.

## Remediation timeline

1. Bind Fal webhook verification to the Envai-owned Fal account and stop persisting unrelated signed events before enabling public webhook traffic at scale.
2. Sanitize Fal provider error metadata and failure logs before shared testing with untrusted prompts.
3. Redact callback tokens from Fal transport exception paths.
4. Make Fal polling fail or retry when completed result retrieval is missing or invalid.

## Validation notes

Retest unsigned, stale, wrong-signature, wrong-user, unrelated signed Fal webhook, duplicate signed webhook, token-only webhook before provider IDs, and provider-ID mismatch cases. Retest Fal submit and poll upstream errors containing prompt-like text and confirm API responses and normal logs contain only stable codes or hashes. Retest connection exceptions containing `callback_token` and confirm no token appears in thrown messages, logs, or metadata. Retest polling `COMPLETED` with result 404, 500, non-JSON, scalar JSON, empty image list, and unauthorized host; expect no terminal success without stored output.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Fal webhooks are signed but not account-bound before event persistence (medium): resolved for non-local/test environments — config now exposes `services.fal.webhook.expected_user_id`, `.env.example` documents `FAL_WEBHOOK_USER_ID`, `verifyWebhook()` rejects mismatched user IDs and fails closed outside `local`/`testing` when the binding is missing. Evidence: `config/services.php:48-56`, `.env.example:70-71`, `app/Services/AI/Fal/FalProviderDriver.php:111-138`, `tests/Unit/Services/AI/Fal/FalProviderDriverTest.php:375-388`.
- Fal provider diagnostics can reach API clients and logs (low): resolved — submit and poll exceptions now expose fixed `fal_provider_error` metadata, raw Fal detail/error text is hashed for logs only, and terminal failure logging no longer stores raw `fal_error`. Evidence: `app/Services/AI/Fal/FalProviderDriver.php:79-94`, `app/Services/AI/Fal/FalProviderDriver.php:240-255`, `app/Services/AI/Fal/Images/AbstractFalImageModelDriver.php:440-459`, `tests/Unit/Services/AI/Fal/FalProviderDriverTest.php:101-123`.
- Fal transport exceptions can log callback tokens (low): resolved — Fal submit, poll, and result-fetch connection handlers now throw stable messages with fixed `error_code` metadata and no raw connection text. Evidence: `app/Services/AI/Fal/FalProviderDriver.php:70-77`, `app/Services/AI/Fal/FalProviderDriver.php:231-238`, `app/Services/AI/Fal/FalProviderDriver.php:269-276`, `tests/Unit/Services/AI/Fal/FalProviderDriverTest.php:125-150`.
- Fal polling can finalize success when result fetch fails (low): resolved for reviewed paths — completed status now returns `ERROR` when result fetch is non-2xx or when result JSON has no valid image URLs, so polling no longer converts those cases into successful lifecycle updates. Evidence: `app/Services/AI/Fal/FalProviderDriver.php:266-320`, `tests/Unit/Services/AI/Fal/FalProviderDriverTest.php:280-334`.

### New findings

None in this focused Fal fix re-review.

### New validation notes

Retest with Sail if needed: run `tests/Unit/Services/AI/Fal/FalProviderDriverTest.php`, `tests/Unit/Services/AI/Fal/FalModelDriversTest.php`, and `tests/Feature/Http/Actions/v1/Image/FalGenerateActionTest.php`. Add integration coverage for real Fal signature verification with correct and wrong `X-Fal-Webhook-User-Id` if live fixture material becomes available. Source review only. No Docker, scanner, Sail tests, network, active endpoint tests, provider calls, queues, or migrations run.
