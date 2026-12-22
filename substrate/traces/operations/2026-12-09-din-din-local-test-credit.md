---
status: completed
created_at: 2026-12-09
updated_at: 2026-12-10
files_edited:
  - apps/execution-plane/internal/orchestrator/privacy.go
  - apps/execution-plane/internal/orchestrator/privacy_assistant_diagnostic_test.go
  - ~/artifacts/din-din-local/teams-live.compose.yaml
rationale: Apply the explicitly approved, temporary test balance to the existing local Din Din wallet without a payment or provider call.
supporting_docs:
  - ../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md#one-time-local-credit-for-din-din-acceptance
  - ../../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md
  - ../plans/2026-12-04-ocr-first-protected-chat-documents.md
---

# Temporary Din Din local test credit

## Summary of changes

Applied 10 EUR in synthetic credit to the `Din Din local acceptance` company wallet in the existing local `envai-teams` database. The approved expiry is 2026-12-09 at 18:00 CET. A persistent user timer is enabled and scheduled to remove exactly 10 EUR, preserving genuine costs already posted. Expiry has not yet run.

## Technical reasoning

A private, one-time Laravel seeder verified the Compose project, named database volume and exact company, project and wallet. It locked the wallet in a transaction, applied the exact decimal adjustment and incremented the wallet revision. It created no accounting movement under the local-only exception. The expiry command refuses ambiguous state, an unexpected target or financial review rather than overwriting the balance or repeating a subtraction.

## Impact assessment

No other wallet, spending limit, ledger entry, application code or provider configuration was changed. Billing, payments, attachments and OCR remain off. No chat, payment, provider request or rollout occurred. Before real-provider activation, replace the dedicated local Teams project key reported exposed during staging. This is separate from the synthetic credit and no key was rotated here.

## Validation steps

Verified a private PostgreSQL backup and rehearsed applying and removing the adjustment on an isolated restore, including double execution, actual consumption preservation and refusal under financial review. PHP and shell lint, the wrapper rehearsal, Compose target checks, `systemd-analyze --user verify`, and the guarded live dry-run passed. Independent quality and defensive reviews passed after the target, receipt and review-state guards were corrected. A separate read-only query on the live local database confirmed balance 10 EUR, reserved 0 EUR, revision 2 and zero ledger movements, top-ups, turns and OCR attempts. The installed timer was independently confirmed active and enabled with its next run at 18:00 CET. The verified backup and operator receipt are in `~/artifacts/din-din-local/private/`, with the receipt in `credit-state.json`.

## Update 2026-12-09: provider and storage preflight

Authenticated metadata requests confirmed availability of `mistral-ocr-4-1` and that the dedicated OpenRouter key lists the deployed Din Din model IDs `openai/gpt-6-luna` and `openai/gpt-5.6-terra` with tool support. These results do not prove inference or remaining Mistral credit. The storage endpoint had the bucket duplicated in the request path and virtual-host addressing failed DNS. Removing the bucket from the endpoint path and using path-style addressing preserved the host and enabled the S3 probe. Only those two fields changed in the private provider settings; `--check-config` passed after the change.

The temporary synthetic probe returned 200 for write, 401 for unsigned read, 200 with exact bytes for presigned read, and 404 for signed read after deletion. This verifies storage access for the probe, not a Mistral-side fetch. No OCR, chat generation, service restart or provider activation occurred. The local ATP v3 text preflight remains healthy; attachment capabilities are off. No spending caps were added and existing enforcement was not changed. Independent quality and defensive reviews passed for the storage preflight only.

The current version couples `wiki_original_sources` to the global managed Wiki switch on both planes. Enabling the switch would also start the Wiki worker and require the fake-filesystem companion, scoped tokens and Wiki models. The switch was left off rather than advertising unavailable functionality or enabling the wider workload. A separate originals-only path and replacement of the exposed project key remained open at this checkpoint.

## Update 2026-12-09: local Din Din project key replaced

With explicit operator approval, one replacement was issued for the same local project with the existing `completions:write` scope and a 30-day expiry. The two private handoffs were updated atomically with mode `0600`. Only the five BudgetMind backend consumers were reloaded. No browser credential or provider configuration changed.

The local control plane, gateway, and edge accepted the replacement and returned `401` for the previous key after revocation. A separate check confirmed one active and one revoked key for the dedicated project and the Redis denylist entry. BudgetMind's authenticated ATP v3 preflight and synchronized manifest passed. Quality and defensive reviews passed for the rotation. Billing, providers and attachment features remained off; no turn or OCR was run. The previously exposed key no longer blocks preparation, but the live attachment path and Mistral fetch remain unverified.

## Update 2026-12-09: local profile active for the user's first send

The approved local Compose overlay now enables original-only staging in both planes with private S3 storage. Managed Wiki and Stripe payments remain off. Only the local control plane, gateway and OCR worker were recreated. Quality and defensive reviews passed for the activation.

On the active profile, the authenticated BudgetMind preflight passed both application gates and reported all four attachment capabilities on ATP v3. Four local health probes returned `200`. At 13:48 UTC the dedicated wallet had 10 EUR available, with zero chat turns, OCR attempts, managed Wiki operations and ledger movements. The existing credit expiry remains 18:00 CET. No document or turn was submitted by the operator. Fetching the source from Mistral and completing a real protected turn remain acceptance checks, not verified outcomes.

## Update 2026-12-09: local HTTP configuration fixed

The user's first text-only send returned `403` before Teams admitted it. The local Laravel HTTP child had dropped Compose environment variables in reload mode, including the internal message preparation credential. The CLI preflight had not detected this difference.

The local live overlay now appends `--no-reload` to the existing HTTP launch command. Only the local control plane was recreated. The gateway, OCR worker, topology, authentication rules and provider settings were not changed. The previous overlay was retained for rollback. Quality and defensive reviews passed for the local configuration change.

An authenticated empty request to the internal resolver now reaches validation and returns `422`, not `403`. BudgetMind's authenticated ATP v3 preflight passed both application checks, and all four attachment capabilities remained available. Five local health probes returned `200`. At 14:12 UTC, verified zero prepared inputs, admitted turns, provider invocations, OCR attempts, jobs and ledger movements. The rejected message was not replayed; a new manual synthetic send remains necessary to verify the real flow.

## Update 2026-12-09: protected PDF response diagnostics

The user's PDF upload and one-page Mistral OCR completed. The privacy preflight and the OpenRouter call succeeded, but Teams ended the turn with `pii_protection_failed` and published no assistant text. The existing journal cannot recover the specific cause. A synthetic unknown placeholder reproduces the failure at the final response boundary but does not prove that the real failure had the same cause.

Both provider wrappers now log a fixed reason code when final assistant protection rejects a response after the underlying call succeeds. The log contains no message text, raw error, IDs, placeholders, secrets or dictionary values. It does not change validation, terminal events, accounting or replay.

Scoped Go tests and vet passed through the repository Makefile. The orchestrator, chat, PII and protected OCR model packages also passed with the race detector. All 14 executable statements added to the diagnostics path were covered. Independent quality and defensive reviews passed for the source and local rollout.

Only the local gateway was recreated with the reviewed diagnostic image. Its installed binary and health were verified, and BudgetMind's authenticated ATP v3 runtime and attachment checks passed. The previous image and private overlay backup remain available for rollback. Turn, invocation, OCR and ledger counts did not change. No document was uploaded or replayed, no provider was called for verification, and nothing was published. The diagnostic applies to future rejections at this boundary only.

## Update 2026-12-09: distinguish unsupported response causes

The next live PDF attempts reached the final assistant response check with `unsupported_content`, not `placeholder_conflict`. The original diagnostic grouped three error types, so it did not identify which check failed. The local gateway now emits `unsupported_json`, `invalid_text` or `analyzer_request_too_large` for those cases. It still logs only fixed codes; the validation, user-facing error and billing are unchanged.

The focused Go tests and vet passed through the repository Makefile. Synthetic cases exercised invalid text, unsupported tool arguments and an analyzer `413`; the classifier was fully covered. The orchestrator, chat and PII packages passed with the race detector. Quality and defensive reviews passed for the source and local rollout.

Only the local gateway was recreated. The new running binary and five HTTP probes were verified; the BudgetMind OCR capability preflight passed. Turn, invocation, OCR and ledger counts did not change across rollout. The previous image and private overlay backup are available for rollback. No PDF was sent or replayed, and no new provider calls or charges occurred during rollout. The exact cause from prior attempts is not recoverable; the more specific codes apply only to a future failure.

## Update 2026-12-09: local console access recovered

With explicit authorization, the existing verified owner of the dedicated Din Din local project received a new password through the existing Laravel reset action. This operation was limited to the local database and the pinned owner; it did not change roles, project keys, provider settings, or application code. The credential was handed off in a private local file with mode `0600`; no password, reset token, or session cookie was recorded in this trace.

Independent quality and security reviews passed before execution. The local sign-in and account read succeeded, and logout invalidated the test session. The audit shows one successful reset, no reset token remains pending for the account, and the project's API keys are unchanged.

## Update 2026-12-10: private storage write refused

The morning PDF send stopped before admission. The uploaded original matched the expected byte length and digest, but its private turn copy was absent. The snapshot remained pending with no admitted turn, OCR attempt, or model invocation.

With explicit authorization, the operator checked the existing dedicated private S3 storage before copying the test PDF. PHP lint, the read-only local preflight, independent quality and defensive reviews, and SDK mock cases covered the gated diagnostic. The live check used only a tiny disposable object with synthetic text. Its `HeadObject` returned `404`, `PutObject` returned `507`, and a second `HeadObject` returned `404`. The operator stopped before copying the PDF or testing conditional deletes. The temporary runners were removed and one private recovery receipt was retained for the unconfirmed write outcome.

The `507` independently reproduces a storage write refusal without PDF content or a turn. It does not confirm the provider's reason for that status or identify the exact error behind the earlier masked `503`. Check the storage capacity and service status before retrying. No chat, OCR, model call, database change, or application deployment was performed.
