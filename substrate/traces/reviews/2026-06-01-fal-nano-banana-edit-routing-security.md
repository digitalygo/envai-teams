---
status: completed
created_at: 2026-06-01
reviewer: security-review-specialist
target: Fal nano-banana edit routing
scope: app/Services/AI/Fal/FalProviderDriver.php, app/Services/AI/Fal/Images/NanoBanana2Edit.php, app/Services/AI/Routing/ImageRouter.php, and focused related request, helper, route, and test evidence
supporting_docs:
  - git status --short and scoped git diff, run locally in session
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-06-01-fal-provider-security.md
  - substrate/traces/reviews/2026-06-01-fastest-provider-router-security.md
git_commit: f9771d8
branch: feature/base
topic: security review for Fal nano-banana edit routing
updated_at: 2026-06-01
---

## Summary

One low-risk Fal edit routing issue found. The intended base/edit split works by source review: Fal base driver is compatible when `input_images` is absent, Fal edit driver requires `input_images`, and router now rejects required-field misses. Remaining risk: URL input images are forwarded to Fal as `image_urls` with only scheme validation, creating provider-side fetch abuse if the local/testing route is exposed to untrusted callers.

## Scope and methodology

Reviewed focused session diffs, current source, related route/request/helper code, router tests, Fal model tests, Fal generate feature tests, and existing review threads. Source and diff review only. No Docker, scanner, Sail tests, network, active endpoint tests, provider calls, queues, or migrations run.

## Findings by severity

### Low

#### 🟡 risk: Fal edit forwards unguarded remote image URLs to provider fetch

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:129-150`; `app/Services/AI/Helpers/ImageInputNormalizer.php:17-29`; `app/Services/AI/Fal/Images/NanoBanana2Edit.php:107-110`; `tests/Feature/Http/Actions/v1/Image/FalGenerateActionTest.php:161-188`; mitigating gate at `routes/api.php:22-25`
- **Evidence** — URL input images only require `http` or `https` scheme in `GenerateRequest`. `ImageInputNormalizer::toUriArray()` returns URL payloads unchanged. `NanoBanana2Edit::mapCanonicalToInput()` forwards those values to Fal as `image_urls`. Feature coverage asserts Fal edit requests contain `image_urls`. The real image route is limited by `env.local_testing`, but no Fal edit-specific private, link-local, metadata, DNS, or redirect guard exists before provider dispatch.
- **Impact** — If this route is exposed to untrusted callers, an attacker can make Fal fetch arbitrary URLs, including private or metadata-style hosts from Fal's network. This is provider-side SSRF or third-party fetch abuse, not direct Envai-server SSRF on this path. It can still create abuse, audit, and provider-account risk.
- **False-positive notes** — Envai does not fetch the URL in the reviewed Fal edit path. The generation route is production-gated by `env.local_testing`, and Fal may enforce its own URL safety. Existing request limits cap count and payload length. Risk remains because Envai forwards attacker-chosen fetch targets to the provider.
- **Remediation** — Prefer `upload_id` or base64 inputs, or rewrite remote URLs to Envai-controlled, scanned, short-lived asset URLs before provider dispatch. If direct URLs remain supported, reject private, loopback, link-local, multicast, and metadata hosts after DNS resolution; fail closed on unresolved DNS; disable or revalidate redirects; and add tests for `127.0.0.1`, `10.0.0.0/8`, `169.254.169.254`, `metadata.google.internal`, and DNS-to-private targets expecting 422 before Fal submission.

## Remediation timeline

1. Add URL egress validation before enabling real image generation outside private local/testing environments.
2. Add Fal edit regression tests for blocked URL targets and a positive public URL or upload/base64 path.

## Validation notes

Retest `google/nano-banana-2` with `providers: ["fal"]` and no `input_images`; expect concrete model `fal/google/nano-banana-2`. Retest same request with non-empty `input_images`; expect `fal/google/nano-banana-2-edit` and `image_urls`. Retest blocked URL targets above; expect validation failure and no Fal HTTP request. No Docker, scanner, Sail tests, network, active endpoint tests, provider calls, queues, or migrations run.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Fal edit forwards unguarded remote image URLs to provider fetch (low): partially resolved — direct literal private, loopback, link-local, metadata, unresolvable, and DNS-to-private targets now fail before Fal submission. Residual provider-fetch risk remains because the submitted URL can still redirect or rebind after Envai validation.

### New findings

No independent new vulnerability found. Residual risk on the prior finding remains:

#### 🟡 risk: one-time DNS validation does not cover provider-side redirects or DNS rebinding

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:130-160`; `app/Services/AI/Helpers/HostDnsValidator.php:59-85`; `app/Services/AI/Helpers/ImageInputNormalizer.php:17-20`; `app/Services/AI/Fal/Images/NanoBanana2Edit.php:107-110`; `tests/Feature/Http/Actions/v1/Image/GenerateActionTest.php:464-598`; `tests/Feature/Http/Actions/v1/Image/FalGenerateActionTest.php:161-188`
- **Evidence** — `GenerateRequest` validates only the original `input_images[*].payload` host, then `HostDnsValidator` resolves that host once and fails closed on denied or unresolved DNS. `ImageInputNormalizer` still returns URL payloads unchanged. `NanoBanana2Edit` still sends those unchanged values to Fal as `image_urls`. Tests cover literal localhost, private IPv4, link-local, metadata hostname, unresolvable host, and a public URL, but do not cover HTTP redirects or DNS answers changing between validation and Fal fetch.
- **Impact** — If the route is exposed to untrusted callers and Fal follows redirects or resolves after a DNS change, an attacker can submit a public URL that passes Envai validation but causes Fal to fetch private or metadata targets. Impact remains provider-side SSRF or provider-account abuse, not direct Envai-server SSRF.
- **False-positive notes** — Envai does not fetch the image URL in this path. The image-generation route remains gated by `env.local_testing` at `routes/api.php:22-25`. Fal may enforce its own fetch-safety policy. Direct private inputs are covered by tests. DNS-to-private hostnames are blocked by source logic but are not explicitly covered by a resolver-mocked regression test.
- **Remediation** — Prefer `upload_id` or base64 for Fal edit. If direct URL inputs stay supported, have Envai fetch and cache the asset with strict no-redirect or per-hop redirect revalidation, private/reserved IP checks on every hop, response size and MIME limits, then submit a data URI or Envai-controlled short-lived asset URL to Fal. If provider-side direct fetching is intentionally accepted, document this as accepted residual risk and keep the route private.

### New validation notes

Reviewed source and focused tests only. No Docker, scanner, Sail tests, network provider calls, active endpoint tests, queues, or migrations run. Retest current remediation with direct blocked URLs expecting 422 and no provider HTTP call. Retest final closure with public-to-private redirect and DNS-rebinding cases expecting 422 or safe cached-asset dispatch before marking this finding resolved.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Fal edit forwards unguarded remote image URLs to provider fetch (low): resolved — `NanoBanana2Edit` now converts URL inputs with `ImageInputNormalizer::toDataUriArray()` before Fal dispatch, and focused tests assert Fal receives `data:` image values instead of the caller-controlled URL.
- One-time DNS validation does not cover provider-side redirects or DNS rebinding (low): resolved for provider-side fetch — Fal no longer receives the remote URL, and Envai disables redirects during its own fetch. DNS rebinding remains relevant as direct Envai-side SSRF because the validated hostname is not pinned to the later HTTP connection.

### New findings

#### 🟡 risk: Envai URL fetch guard still has direct SSRF bypass gaps

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:146-155`; `app/Services/AI/Helpers/HostDnsValidator.php:59-85`; `app/Services/AI/Helpers/HostDnsValidator.php:88-120`; `app/Services/AI/Helpers/ImageInputNormalizer.php:113-128`; `app/Services/AI/Fal/Images/NanoBanana2Edit.php:107-110`; `routes/api.php:22-25`; `app/Http/Middleware/RequireDevelopmentOrTestingEnvironment.php:15-16`
- **Evidence** — `GenerateRequest` permits URL inputs with `http` or `https` scheme, then delegates host safety to `HostDnsValidator`. `HostDnsValidator` resolves hostnames once, then `ImageInputNormalizer` sends the original URL through Laravel HTTP, causing a second independent DNS resolution for the actual connection. The IPv4 deny list blocks loopback, RFC1918, link-local, 0/8, multicast, and 240/4, but does not block all non-global ranges such as 100.64.0.0/10 or 198.18.0.0/15. `NanoBanana2Edit` uses this fetch path before building Fal `image_urls`. Current route exposure is reduced by `env.local_testing`.
- **Impact** — If the image-generation route is exposed to untrusted callers, an attacker can make Envai fetch internal/shared/reserved network targets via missing IP-range coverage or DNS rebinding between validation and HTTP connect. This is direct Envai-side SSRF. Impact includes internal service probing, metadata-service attempts where reachable, and resource abuse.
- **False-positive notes** — Provider-side Fal SSRF from raw URL forwarding is resolved. Literal localhost, RFC1918, link-local, metadata hostname, unresolved host, redirects, non-image MIME, empty body, oversized body after download, and invalid image data are handled in source or focused tests. Remaining uncertainty was not exploited live; it follows from source-level DNS TOCTOU and deny-list gaps.
- **Remediation** — Treat only globally routable IPs as safe. Add explicit tests and blocks for 100.64.0.0/10, 198.18.0.0/15, documentation/test-net ranges, and IPv6 non-global ranges. Pin the HTTP request to the validated IP, for example with cURL DNS pinning (`CURLOPT_RESOLVE`) while preserving TLS SNI/Host, or route all remote image fetches through an egress proxy/firewall that rejects private and reserved destinations at connect time. Keep redirects disabled or revalidate each redirect hop before following.

### New validation notes

Reviewed source and focused tests only. No Docker, scanner, Sail tests, network provider calls, active endpoint tests, queues, migrations, or app-code changes run. Retest with `google/nano-banana-2`, `providers: ["fal"]`, and URL `input_images`; expect Fal payload `image_urls[0]` starts with `data:image/` and does not contain the source host. Add regression tests for 100.64.0.1, 198.18.0.1, and DNS-rebinding or pinned-IP behavior before marking this final SSRF guard finding resolved.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Fal edit forwards unguarded remote image URLs to provider fetch (low): resolved — Fal edit now sends data URIs, not caller-controlled URLs.
- One-time DNS validation does not cover provider-side redirects or DNS rebinding (low): resolved for provider-side fetch — Fal no longer receives the remote URL and Envai fetch redirects are disabled.
- Envai URL fetch guard still has direct SSRF bypass gaps (low): partially resolved — CGNAT and benchmarking ranges are denied, and safe hostname fetches are pinned with `CURLOPT_RESOLVE`; one fail-open pinning edge remains.

### New findings

#### 🟡 risk: DNS pinning fails open when the second hostname resolution is unsafe

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:155-160`; `app/Services/AI/Helpers/ImageInputNormalizer.php:123-126`; `app/Services/AI/Helpers/ImageInputNormalizer.php:177-190`; `app/Services/AI/Helpers/HostDnsValidator.php:171-195`; `tests/Unit/Services/AI/Helpers/ImageInputNormalizerTest.php:53-61`
- **Evidence** — Request validation rejects unsafe URL hosts before dispatch. `fetchUrlAsDataUri()` repeats `HostDnsValidator::isHostSafe()` before fetching. `buildHttpOptions()` then calls `HostDnsValidator::resolveSafeIp()` to create `CURLOPT_RESOLVE`, but when that second resolution returns `null`, it returns unpinned options instead of failing closed. The later HTTP client still fetches the original URL. `HostDnsValidator::resolveToFirstSafeIp()` returns `null` when DNS is unresolved or any answer is denied. The focused unit test only asserts `CURLOPT_RESOLVE` inside `if (isset($options['curl']))`, so it does not prove hostnames always pin or fail closed.
- **Impact** — If this local/testing route is exposed to untrusted callers and an attacker controls DNS, they can answer public IPs for validation, then unsafe or empty answers during pin construction, causing Envai to fetch the original hostname without a pin. A final DNS answer can target internal, link-local, or metadata networks. Impact is direct Envai-side SSRF under that exposure condition.
- **False-positive notes** — Normal safe hostname flow now pins to one validated IP. Literal private, loopback, link-local, metadata, CGNAT, benchmarking, multicast, and unresolved direct inputs are blocked by source or focused tests. Redirects are disabled. Current route is limited by `env.local_testing` at `routes/api.php:22-25`. Remaining risk needs attacker-controlled DNS timing or resolver inconsistency.
- **Remediation** — Require a safe pinned IP for every non-literal hostname fetch. If `resolveSafeIp()` returns `null` during pin construction, throw `ProviderResponseException` and do not call HTTP. Prefer one resolver step that both validates and returns the pinned IP used for `CURLOPT_RESOLVE`. Add deterministic resolver tests for safe-to-denied DNS changes, denied-to-safe changes, and unresolved-at-pin time; assert no HTTP request occurs.

### New validation notes

Reviewed source and focused tests only. No Docker, scanner, Sail tests, network provider calls, active endpoint tests, queues, migrations, or app-code changes run. Retest after fix with controlled DNS rebinding; expect validation or provider failure before any outbound HTTP request. Keep positive public URL coverage asserting Fal receives `data:` image values.

## Update: 2026-06-01 by security-review-specialist

### Prior finding status

- Fal edit forwards unguarded remote image URLs to provider fetch (low): resolved — Fal edit sends data URIs, not caller-controlled URLs.
- One-time DNS validation does not cover provider-side redirects or DNS rebinding (low): resolved for provider-side fetch — Fal does not receive remote URLs, and Envai fetch redirects are disabled.
- Envai URL fetch guard still has direct SSRF bypass gaps (low): resolved for reviewed DNS pinning path — CGNAT and benchmarking ranges are denied, hostname fetches require a safe `resolveSafeIp()` result, and DNS pin failure throws before HTTP.
- DNS pinning fails open when the second hostname resolution is unsafe (low): resolved — `ImageInputNormalizer::buildHttpOptions()` now throws `ProviderResponseException` when `HostDnsValidator::resolveSafeIp()` returns `null`; focused tests cover unresolved and denied-at-pin-time hostnames.

### New findings

No new vulnerability found in the reviewed path.

### New validation notes

Reviewed source and focused tests only. No Docker, scanner, Sail tests, network provider calls, active endpoint tests, queues, migrations, or app-code changes run. Residual risk to communicate: direct URL inputs still make Envai fetch attacker-selected public image URLs when the local/testing-gated route is exposed, so keep route exposure constrained or prefer `upload_id`/base64 for untrusted callers.
