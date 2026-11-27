---
status: completed
created_at: 2026-11-27
updated_at: 2026-11-27
files_edited:
  - substrate/traces/operations/2026-11-27-verda-simulated-model-smoke.md
  - apps/execution-plane/internal/orchestrator/chattitle.go
  - apps/execution-plane/internal/orchestrator/privacy.go
  - apps/execution-plane/internal/orchestrator/privacy_schema_validation_test.go
  - apps/execution-plane/internal/orchestrator/provider.go
  - apps/console/src/components/test-chat/
  - apps/console/src/lib/test-chat/
  - apps/console/messages/it/test-chat.json
  - apps/console/tests/
  - apps/console/e2e/
  - apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md
  - docs/contributing/console.md
rationale:
  - Verify the model-input privacy boundary with a local simulated model without activating OpenRouter.
  - Preserve immutable platform title-tool bounds and show original text only on explicit user request in the Console.
  - Record the separate real-model smoke and its remaining output-protection blocker without changing production or publishing the branch.
supporting_docs:
  - ../../../docs/guides/pii-anonymization.md
  - ./2026-11-26-envai-teams-verda-local-startup.md
  - ./2026-11-27-pii-preflight-turn-lease.md
---

# Local simulated model for the Verda smoke test

## Summary of changes

The private `envai-teams-verda` stack at `127.0.0.1:28111` uses a local simulated model for the `Test Verda` orchestrator. The private smoke Compose overlay, Python simulator and scoped Laravel fixture live under `~/.local/share/envai-teams/verda-local/`. The gateway keeps using the real Verda analyzer in the configuration left running for the browser test.

## Technical reasoning

The simulator returns a fixed response only for the expected synthetic masked message and rejects raw email addresses in the model request without logging contents. It has no published port, no secrets and only shares its dedicated internal network with the gateway. The separate failure overlay removes the real inference-key mount and points the analyzer URL at an unreachable address inside the gateway container.

## Impact assessment

Only the isolated stack and its synthetic fixture were changed. The ordinary console on 8111, production, and the remote branch were left unchanged. The simulator remains active for the explicitly requested browser check. Restoring the prior Compose overlays and rolling back the private seeder reverses the local model setup.

## Validation steps

- Nine simulator tests, 33 Compose and fixture assertions, and 29 disposable seeder checks passed. The simulator covered 337 of 404 executable lines (83.4%). Independent quality and security reviews passed.
- With the failure overlay, the stored turn ended with `pii_preflight_failed` and no model invocation. The positive setup was restored and the gateway, simulator and edge health were verified.
- At initial setup, no positive live turn was sent. The browser result is recorded in the follow-up below.

## Follow-up: model streaming and original-text display (2026-11-27)

The title request worked, but the main model request failed privacy validation: Verda classified the platform title tool's static `maxLength: 255` as a building number. The gateway now preserves the exact schema bounds only for the verified built-in definition. User content, tool text, and caller-supplied or modified schemas retain the existing privacy checks.

The Console keeps placeholders by default. On explicit reveal it reads the current chat dictionary over the existing authorized endpoint and shows matching originals as plain text for the confirmed message and final completed response. It does not send the revealed text back to the model or store it in the transcript, cache, or logs.

Only the isolated gateway, Console, and simulator were refreshed. A browser turn with real Verda and the local simulated model completed: the simulator accepted the masked request, the final reply contained the placeholder, and reveal and hide worked on both messages. The temporary Teams key was revoked after the check. OpenRouter and production remained untouched.

Go `vet` and the full race suite passed, with 50/53 changed executable Go lines covered. The Console passed lint, format, typecheck, static export, 2,308 unit tests, and 229 browser tests; 468/508 executable lines in the current Console diff were covered. Nine simulator tests and both independent review gates passed.

## Follow-up: real OpenRouter model on the isolated stack (2026-11-27)

The user kept the dedicated OpenRouter key's 10 USD limit. A private temporary relay limited the check to Azure through OpenRouter, one title request and one streaming request, and 96 output tokens per request. It allowed only the expected masked synthetic input and rejected the unmasked canary before forwarding. The first message POST received `503` before admission with no provider invocations: it included the optional `Idempotency-Key` header, but this private stack has no durable input preparer. The private runner was corrected to match the Console's text-only request without that header or automatic resend.

On the single admitted turn, the client observed masked `turn.started` about 86 seconds after acceptance. PostgreSQL records the dictionary delta and a dictionary turn row. The relay accepted the masked requests, and OpenRouter completed both GPT-4.1 Nano invocations: about 1.63 seconds for the title and 1.32 seconds for the root stream. Provider-reported total cost was 0.0000982 USD. No zero-replica baseline was observed, so the client timing is not a verified cold-start measurement.

The Teams turn did not complete. Its durable terminal code is `pii_protection_failed`, with no final assistant text event. The exact failing response validation is not known. This verifies the path to a real model, not the full return path or the browser reveal for that response. No plaintext response, dictionary values, or credentials were retained in the report.

The private test harness passed its offline verification and independent quality and security reviews. The temporary Teams keys were revoked, the owned catalog row and relay resources were removed, and the gateway was restored to its healthy simulator configuration. The isolated database retains synthetic test records and the provider accounting rows. No product code, remote branch, or production environment changed.
