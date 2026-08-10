---
status: completed
created_at: 2026-06-03
updated_at: 2026-06-03
reviewer: security-review-specialist
target: Black Forest Labs image provider integration
scope: app/Services/AI/BlackForestLabs, AiServiceProvider registration, BFL services config/env/Compose wiring, BFL unit tests, BFL-related model catalog assertions, and adjacent webhook/artifact lifecycle paths needed to validate BFL behavior
supporting_docs:
  - git status --short and focused BFL git diff run locally in session
  - substrate/traces/status/2026-06-03-black-forest-labs-pricing-workspace-state.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-06-01-fal-provider-security.md
git_commit: c4fe4c0
branch: feature/base
topic: security review for Black Forest Labs provider changes
---

## Summary

Three low BFL risks found. BFL inherits existing unsigned-query callback-token rebinding risk. `Ready` payloads can finalize success with zero downloadable artifacts. `safety_tolerance` accepts any integer before transport. No raw credential exposure found in committed config, `.env.example`, Compose, or test fixtures.

## Scope and methodology

Reviewed scoped working tree status, focused tracked diff, untracked BFL provider/model/test files, BFL-related catalog assertions, shared webhook handler, polling/finalization/artifact paths, relevant directives, existing review threads, and dirty-tree baseline status. Source and diff review only. Network used only to sync Markdown lint config. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target-network tests run.

## Findings by severity

### Low

#### 🟡 risk: BFL callback token stays outside signed webhook body

- **Location** — `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:169-173`; `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:181-192`; `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:282-294`; `app/Actions/v1/ProviderWebhook/Handle.php:43-52`; `app/Actions/v1/ProviderWebhook/Handle.php:154-179`; `substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md:225-227`
- **Evidence** — BFL HMAC checks only raw body. The provider callback URL carries `callback_token` in the query string. `parseWebhook()` then reads that unsigned query token. Shared handler matches by callback token before provider job/request ID. If the local attempt has no provider IDs yet, `callbackAttemptMatchesProviderIds()` returns true because mismatch checks run only when both sides have IDs. Prior foundation review already tracks this generic unresolved residual; BFL now enters same pattern.
- **Impact** — If a BFL callback token leaks and an attacker has a valid BFL-signed payload from another request inside the race window before provider IDs are stored, the signed body can be rebound to the wrong local attempt by changing the unsigned query string. That can accept wrong lifecycle state or terminal output for that attempt. Current severity is low: production requires configured BFL webhook secret, exact duplicate payloads are deduped per attempt, and exploit needs both token leakage and valid signed BFL payload access.
- **False-positive notes** — Unsigned internet traffic is rejected outside `local`/`testing` when `BLACK_FOREST_LABS_WEBHOOK_SECRET` is configured. Known provider ID mismatches are rejected after IDs exist. This finding is the BFL-specific extension of an existing shared webhook residual, not a new shared-handler bug.
- **Remediation** — Bind callback identity into signed provider data where BFL supports it, or stop accepting token-only matches once the body has provider IDs. For attempts with no provider IDs, atomically bind the first provider ID before terminal processing and reject later mismatches. Add BFL tests for replaying one valid signed body with a different `callback_token`, both before and after provider IDs are stored.

#### 🟡 risk: `Ready` without image URL finalizes as success

- **Location** — `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:351-360`; `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:379-403`; `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:410-440`; `app/Services/AI/Lifecycle/ResultFinalizer.php:54-77`; `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:791-815`
- **Evidence** — `interpretLifecyclePayload()` treats every `Ready` status as succeeded and calls `normalizeSuccess()`. `normalizeSuccess()` extracts image URLs from `result.url`, `result.sample`, or `result.images`, but it never rejects an empty URL list. Finalizer persists successful terminal payloads and file references from whatever response object it receives. Unit coverage asserts success with a valid `result.sample`, but no test covers `Ready` with missing, empty, malformed, or non-authorized image output.
- **Impact** — A malformed BFL webhook or polling payload can mark an attempt/request as succeeded with no stored artifacts. Status clients and outbound webhooks can see terminal success while there is no generated image. If a provider `cost` exists, Envai may record spend for an unusable result; if no cost exists, price can also be omitted because calculated price returns null for zero images.
- **False-positive notes** — Normal BFL success payloads should include a delivery URL, and artifact host allowlisting still protects actual downloads. Risk is terminal-state integrity when provider output is incomplete or maliciously signed.
- **Remediation** — Require at least one syntactically valid HTTPS output URL before returning `GenerationStatus::Succeeded`. Treat `Ready` without usable output as retryable polling state or terminal provider failure with sanitized error metadata. Add tests for `Ready` with no `result`, empty `result`, scalar bad URL, non-HTTPS URL, and unauthorized host, expecting no successful finalization.

#### 🟡 risk: BFL `safety_tolerance` is unbounded

- **Location** — `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:162-189`; `app/Services/AI/BlackForestLabs/Images/Flux2Max.php:76-81`; `app/Services/AI/BlackForestLabs/Images/Flux2Max.php:113-117`; `app/Services/AI/BlackForestLabs/Images/Flux2Pro.php:76-81`; `app/Services/AI/BlackForestLabs/Images/Flux2Flex.php:76-84`; `app/Services/AI/BlackForestLabs/Images/Flux2Klein4b.php:76-81`; `app/Services/AI/BlackForestLabs/Images/Flux2Klein9b.php:76-81`; `app/Services/AI/BlackForestLabs/Images/FluxOutpaintingV1.php:75-84`; `app/Services/AI/BlackForestLabs/Images/FluxEraseV1.php:75-81`; `app/Services/AI/BlackForestLabs/Images/FluxVtoV1.php:75-80`; `app/Services/AI/BlackForestLabs/Images/FluxPro10Fill.php:75-83`; `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1095-1113`
- **Evidence** — BFL schemas expose `safety_tolerance` as `int` with default `2` and no enum/range. Shared BFL setting validation enforces only type unless `enum` or `range` exists. Payload mapping forwards the setting to BFL when present. Tests assert only default `2`; no test rejects out-of-range or policy-disallowed values.
- **Impact** — Callers can submit arbitrary integer safety tolerance values to BFL. If BFL accepts high or undocumented values, users can weaken safety policy beyond Envai intent. If BFL rejects them, users can trigger avoidable upstream 4xx errors, fallback churn, and provider-event noise after Envai has already accepted the request.
- **False-positive notes** — Provider-side validation may still clamp or reject invalid values. Current real image routes are `env.local_testing` gated. Risk is Envai not enforcing its own safety boundary before provider dispatch.
- **Remediation** — Encode the exact BFL-supported `safety_tolerance` policy in every BFL schema as `enum` or `range`, and cap to Envai's maximum allowed value if product policy is stricter than BFL. Add tests proving values below, above, and outside allowed set fail before HTTP transport.

## Remediation timeline

1. Fix callback-token binding before exposing BFL webhooks on public networks or accepting untrusted provider events at scale.
2. Require usable output URLs before terminal success so BFL cannot emit success without artifacts.
3. Bound `safety_tolerance` before relying on BFL as a policy-enforced generation path.

## Validation notes

Retest BFL webhook verification with valid signature plus changed query `callback_token`; expect mismatch rejection or atomic first-ID binding. Retest `Ready` payloads with missing, empty, malformed, non-HTTPS, and unauthorized result URLs; expect no successful finalization and no stored empty success. Retest BFL model settings with out-of-range `safety_tolerance`; expect pre-transport validation failure. Source review only. Network used only to sync Markdown lint config. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, or target-network tests run.

## Update: 2026-06-03 by security-review-specialist

### Prior finding status

- BFL callback token stays outside signed webhook body (low): resolved — BFL no longer emits `callback_token` in the provider callback URL and `parseWebhook()` now returns `callbackToken: null`. Shared webhook handling therefore skips token matching for BFL and falls through to provider job/request ID matching. Evidence: `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:181-191`, `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:281-290`, `app/Actions/v1/ProviderWebhook/Handle.php:43-75`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:177-184`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1160-1206`.
- `Ready` without image URL finalizes as success (low): partially resolved — model-level BFL interpretation now filters malformed, non-HTTPS, and non-BFL output URLs and downgrades `Ready` with zero valid images to `processing`. Webhook and polling handlers finalize only terminal lifecycle updates. Initial submit paths still call request finalization after a BFL submission mapped as `succeeded`, even when model interpretation downgraded that raw payload to nonterminal `processing`; see new low finding below. Evidence: `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:353-364`, `app/Actions/v1/ProviderWebhook/Handle.php:130-142`, `app/Jobs/AI/PollImageGenerationRequest.php:113-125`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1209-1355`.
- BFL `safety_tolerance` is unbounded (low): resolved — every BFL model schema now declares `safety_tolerance` with `range: [0, 6]`; shared model-setting validation rejects values outside that range before transport. Evidence: `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:181-189`, `app/Services/AI/BlackForestLabs/Images/Flux2Max.php:76-81`, `app/Services/AI/BlackForestLabs/Images/Flux2Pro.php:76-81`, `app/Services/AI/BlackForestLabs/Images/Flux2Flex.php:76-84`, `app/Services/AI/BlackForestLabs/Images/Flux2Klein4b.php:76-81`, `app/Services/AI/BlackForestLabs/Images/Flux2Klein9b.php:76-81`, `app/Services/AI/BlackForestLabs/Images/FluxOutpaintingV1.php:75-84`, `app/Services/AI/BlackForestLabs/Images/FluxEraseV1.php:75-81`, `app/Services/AI/BlackForestLabs/Images/FluxVtoV1.php:75-80`, `app/Services/AI/BlackForestLabs/Images/FluxPro10Fill.php:75-83`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1097-1157`.

### New findings

#### 🟡 risk: BFL initial `Ready` without output can still dispatch nonterminal finalization

- **Location** — `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:115-134`; `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:353-364`; `app/Actions/v1/Image/Generate.php:155-161`; `app/Jobs/AI/SubmitSynchronousImageGeneration.php:200-205`; `app/Services/AI/Lifecycle/ResultFinalizer.php:109-178`; `app/Listeners/AI/QueueImageGenerationWebhook.php:12-15`; `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:119-136`; `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1217-1223`.
- **Evidence** — BFL submission still maps raw `Ready` to `GenerationStatus::Succeeded` and carries the raw response in submission meta. The BFL model driver now correctly returns `GenerationStatus::Processing` when that same raw payload has no valid output URL. Both immediate submit paths then call `finalizeAttempt()` and `finalizeRequestFromAttempt()` after any submission status of `Succeeded`, without checking whether the interpreted lifecycle update is terminal. `finalizeRequestFromAttempt()` has no guard that the attempt status is terminal before setting `completed_at`, clearing `next_poll_at`, and dispatching `ImageGenerationFinalized`; the listener queues a client webhook for any such event. Tests cover the two lower-level facts independently, but not the combined submit path.
- **Impact** — If BFL returns a malformed initial `Ready` response with no usable output URL, Envai can emit a finalization event and outbound client webhook while the request is still effectively nonterminal and has no artifacts. This no longer stores a `succeeded` result with empty images, but it can still stop polling by clearing `next_poll_at` and tell clients the generation finalized too early. Severity stays low because exploitation needs a malformed provider response or privileged base-URL misconfiguration, not direct unauthenticated client input.
- **False-positive notes** — Webhook and polling paths do not show this issue because they gate finalization on `$lifecycleUpdate->status->isTerminal()`. Normal BFL submit responses should be nonterminal or include a valid result URL when `Ready` appears. Finding is limited to initial submit handling after the BFL fix downgraded empty `Ready` payloads to `processing`.
- **Remediation** — In `Generate` and `SubmitSynchronousImageGeneration`, after interpreting a `Succeeded` submission raw response, finalize only when the interpreted lifecycle status is terminal. For nonterminal interpreted updates, call `applyAttemptLifecycleUpdate()` or `applyAttemptSubmission()` and keep or set `next_poll_at`. Add an integration test where BFL submit returns `Ready` without `result`; expect no `ImageGenerationFinalized` event, no outbound webhook dispatch, no `completed_at`, and continued polling.

### New validation notes

Retest the prior callback-token replay with a BFL-signed body and mutated `callback_token`; expect no token-based match because BFL parse returns `callbackToken: null`. Retest `safety_tolerance` below `0`, above `6`, and valid `0..6`; expect pre-transport rejection or acceptance as covered. Retest BFL initial submit with `Ready` and missing, empty, malformed, non-HTTPS, and unauthorized output URLs through the full `Generate` or `SubmitSynchronousImageGeneration` path; expect no finalization event and no client webhook until a terminal response has at least one valid artifact. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, network, or target-network tests run.

## Update: 2026-06-03 by security-review-specialist

### Prior finding status

- BFL callback token stays outside signed webhook body (low): resolved — no new regression found. BFL callback URLs omit `callback_token`, and `parseWebhook()` ignores query tokens. Evidence: `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:181-191`, `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:281-290`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1165-1211`.
- `Ready` without image URL finalizes as success (low): partially resolved — initial `Generate` and `SubmitSynchronousImageGeneration` paths now gate request finalization on interpreted terminal lifecycle status and keep nonterminal `Ready` payloads polling. Fallback submission path still lacks that gate; see new low finding below. Evidence: `app/Actions/v1/Image/Generate.php:155-176`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:200-223`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1361-1404`.
- BFL `safety_tolerance` is unbounded (low): resolved — BFL schemas retain `range: [0, 6]`, and tests cover below, above, and accepted values. Evidence: `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:181-189`, `app/Services/AI/BlackForestLabs/Images/Flux2Max.php:76-81`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1102-1162`.
- BFL initial `Ready` without output can still dispatch nonterminal finalization (low): partially resolved — listed initial submit paths are fixed, but same premature-finalization pattern remains when BFL is selected through fallback. Evidence: `app/Actions/v1/Image/Generate.php:155-176`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:200-223`, `app/Services/AI/Lifecycle/FallbackOrchestrator.php:297-302`.

### New findings

#### 🟡 risk: BFL fallback submit path can still finalize nonterminal `Ready` without output

- **Location** — `app/Services/AI/Lifecycle/FallbackOrchestrator.php:297-302`; `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:115-133`; `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:353-364`; `app/Services/AI/Lifecycle/ResultFinalizer.php:109-174`; `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1361-1404`.
- **Evidence** — BFL provider submission still maps raw `Ready` to `GenerationStatus::Succeeded` and keeps raw payload in `raw_response`. BFL model interpretation correctly downgrades `Ready` with zero valid output URLs to `GenerationStatus::Processing`. `Generate` and `SubmitSynchronousImageGeneration` now finalize only when that interpreted lifecycle is terminal. `FallbackOrchestrator::handleSubmissionResult()` still calls `finalizeAttempt()` and then `finalizeRequestFromAttempt()` for every `Succeeded` submission raw response without checking `$lifecycle->status->isTerminal()`. `finalizeAttempt()` no-ops on nonterminal updates, while `finalizeRequestFromAttempt()` has no terminal guard and dispatches `ImageGenerationFinalized`. Existing new test covers only the direct `Generate` path, not the fallback path.
- **Impact** — If an earlier provider attempt fails in a retryable way and BFL is selected as fallback, a malformed BFL initial `Ready` response with no usable output can mark the request `completed_at`, clear polling, and dispatch a finalization event while the fallback attempt remains nonterminal and has no artifacts. Severity stays low: exploit needs retryable first-provider failure plus malformed BFL response or trusted base-URL/provider behavior, not direct unauthenticated client input.
- **False-positive notes** — Direct initial submit paths are fixed. Webhook and polling paths already gate finalization on terminal lifecycle status. Finding is limited to fallback submit handling.
- **Remediation** — Apply the same terminal-status branch in `FallbackOrchestrator::handleSubmissionResult()` used in `Generate` and `SubmitSynchronousImageGeneration`: finalize only when interpreted lifecycle is terminal; otherwise persist `provider_request_id`, `provider_job_id`, `submitted_at`, nonterminal status, and `next_poll_at`, then project the attempt to the request. Add a defense-in-depth terminal guard in `ResultFinalizer::finalizeRequestFromAttempt()`. Add a fallback-path test where provider one fails retryably, BFL fallback submit returns `Ready` with empty `result`, and Envai keeps polling with no `ImageGenerationFinalized` event.

### New validation notes

Retest direct BFL submit and synchronous submit with `Ready` plus missing, empty, malformed, non-HTTPS, and non-BFL output URLs; expect no finalization and continued polling. Retest fallback from a retryable first-provider failure into BFL with the same malformed `Ready` payloads; expect no `completed_at`, no cleared `next_poll_at`, provider IDs persisted, and no `ImageGenerationFinalized` until terminal output has at least one valid artifact. Source review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, network, or target-network tests run.

## Update: 2026-06-03 by security-review-specialist

### Prior finding status

- BFL callback token stays outside signed webhook body (low): resolved — no regression found. BFL callback URLs still omit `callback_token`, and `parseWebhook()` still returns `callbackToken: null`. Evidence: `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:181-191`, `app/Services/AI/BlackForestLabs/BlackForestLabsProviderDriver.php:281-290`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1166-1212`.
- `Ready` without image URL finalizes as success (low): resolved — BFL lifecycle interpretation downgrades `Ready` payloads with zero valid BFL HTTPS output URLs to nonterminal `processing`, and direct submit, synchronous submit, fallback submit, webhook, and polling paths finalize only terminal lifecycle updates. Defense-in-depth guard also blocks request finalization from nonterminal attempts. Evidence: `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:353-364`, `app/Services/AI/BlackForestLabs/Images/AbstractBflImageModelDriver.php:594-616`, `app/Actions/v1/Image/Generate.php:155-176`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:200-223`, `app/Services/AI/Lifecycle/FallbackOrchestrator.php:297-318`, `app/Services/AI/Lifecycle/ResultFinalizer.php:121-123`, `app/Actions/v1/ProviderWebhook/Handle.php:130-142`, `app/Jobs/AI/PollImageGenerationRequest.php:113-125`.
- BFL `safety_tolerance` is unbounded (low): resolved — BFL schemas retain `range: [0, 6]`, and tests cover below, above, and accepted values. Evidence: `app/Services/AI/BlackForestLabs/Images/Flux2Max.php:76-81`, `app/Services/AI/BlackForestLabs/Images/Flux2Pro.php:76-81`, `app/Services/AI/BlackForestLabs/Images/Flux2Flex.php:76-84`, `app/Services/AI/BlackForestLabs/Images/Flux2Klein4b.php:76-81`, `app/Services/AI/BlackForestLabs/Images/Flux2Klein9b.php:76-81`, `app/Services/AI/BlackForestLabs/Images/FluxOutpaintingV1.php:75-84`, `app/Services/AI/BlackForestLabs/Images/FluxEraseV1.php:75-81`, `app/Services/AI/BlackForestLabs/Images/FluxVtoV1.php:75-80`, `app/Services/AI/BlackForestLabs/Images/FluxPro10Fill.php:75-83`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1103-1163`.
- BFL initial `Ready` without output can still dispatch nonterminal finalization (low): resolved — direct initial submit and synchronous submit paths now persist nonterminal status and polling metadata instead of finalizing when interpreted lifecycle is nonterminal. Evidence: `app/Actions/v1/Image/Generate.php:155-176`, `app/Jobs/AI/SubmitSynchronousImageGeneration.php:200-223`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1362-1405`.
- BFL fallback submit path can still finalize nonterminal `Ready` without output (low): resolved — fallback submit path now matches direct submit behavior, and test coverage exercises a BFL fallback `Ready` payload with empty `result` and asserts no `ImageGenerationFinalized` event. Evidence: `app/Services/AI/Lifecycle/FallbackOrchestrator.php:297-318`, `app/Services/AI/Lifecycle/ResultFinalizer.php:121-123`, `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:1408-1485`.

### New findings

None.

### New validation notes

Final re-review found no remaining vulnerabilities in the scoped BFL integration. Source and diff review only. No Docker, scanner, Sail tests, active endpoint tests, queue workers, migrations, provider calls, network, or target-network tests run.
