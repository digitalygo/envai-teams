---
status: completed
created_at: 2026-11-27
updated_at: 2026-11-30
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
  - Verify compatibility with the documented OpenRouter accounting frame in the private test relay, without relaxing PII checks.
  - Preserve early Console response events without displaying them until protected admission is confirmed.
supporting_docs:
  - ../../../docs/guides/pii-anonymization.md
  - ./2026-11-26-envai-teams-verda-local-startup.md
  - ./2026-11-27-pii-preflight-turn-lease.md
  - https://github.com/digitalygo/envai-teams/pull/50
  - https://openrouter.ai/docs/api_reference/streaming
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

## Follow-up: title-tool continuation (2026-11-27)

The remote topic branch and PR #50 reached `e9a7a22`. Go tests passed in CI, but the Console quality gate, control-plane PHPUnit, and Go lint checks failed. No merge or production deployment was performed.

OpenRouter's read-only generation metadata confirmed `tool_calls` and 96 native completion tokens on the original failed turn, which matched the relay's 96-token limit. This supports, but does not prove, that the tool invocation was truncated. At an isolated 384-token limit, the next real-model test returned complete tool arguments and Teams ran `set_chat_title` with PII protection still enabled. The smoke relay then rejected the follow-up request because its original fixture allowed only one inference and no tool history. The provider reported 0.0000698 USD for the two completed calls in that test.

The private relay now permits one extra inference only when it matches the previously validated title-tool call and the original request. The final relay and verifier snapshot passed 76 offline tests, the Compose configuration checks, and independent quality and security reviews. No application behavior or PII policy changed.

The final isolated attempt still failed: the title request completed, but the first root stream returned a relay `502` before a continuation could run. The recorded status does not distinguish an upstream HTTP failure from a rejection of the returned stream by the private relay. No final assistant response was observed. The next diagnostic must distinguish those cases using bounded error categories, without retaining the upstream response. All temporary relay resources and the model fixture were removed, the test key was revoked, and the healthy simulator configuration was restored.

## Follow-up: source of the relay 502 (2026-11-30)

The private relay now reports the upstream and downstream HTTP statuses separately, along with a fixed diagnostic category, in its existing private health endpoint. It does not retain upstream response content. The first diagnostic turn returned 502, but the collector used an invalid `docker exec` flag and did not read the category. The corrected collector requires a successful health read and a fresh relay budget before starting a turn, then collects the diagnostic before rollback.

The bounded follow-up on `127.0.0.1:28111` received upstream HTTP `200` for both the title and the model stream. The relay accepted the title and rejected the model stream locally with `choice_lifecycle`, returning `502` to Teams. This category covers multiple checks on the structure and sequence of streamed choices, so it does not identify the exact rule that rejected the stream. The turn did not produce a final reply. No continuation was attempted.

The relay diagnostics and driver passed their offline suites and independent quality and security reviews. The temporary key was revoked, the relay and its networks were removed, the temporary model fixture was rolled back, and the simulator returned healthy. Product code and production were unchanged.

## Follow-up: OpenRouter's final accounting frame (2026-11-30)

One approved synthetic diagnostic turn refined the relay's rejection to `choice_after_finish`: the model stream returned HTTP `200`, then a frame containing a choice arrived after the relay had seen `finish_reason`. The relay returned `502`, and the turn did not complete. No response content was retained, so the exact shape of the rejected frame is unknown.

The [OpenRouter streaming reference](https://openrouter.ai/docs/api_reference/streaming) documents a final Chat Completions usage frame that repeats the finish reason and contains an empty assistant delta. Offline regression fixtures reproduced the relay's rejection of that documented shape. The private relay now accepts one matching accounting frame immediately before `[DONE]`. It still rejects new text, tool calls, and duplicate accounting in that path. The accounting frame cannot authorize a continuation. PII checks and request limits are unchanged.

The private relay and verifier passed 92 offline tests, and the diagnostic driver passed 90. Coverage was 34/34 changed relay lines and 4/4 changed driver lines for diagnosis, about 98% for the initial compatibility delta, and 10/10 lines for the final numeric-bound and duplicate-accounting checks. Independent quality and security reviews passed. The approved diagnostic turn was not repeated with the correction. The temporary key and relay resources were cleaned up, and the simulator remains healthy on `28111`. No product code, remote branch, or production environment changed.

## Follow-up: completed turn with a real model (2026-11-30)

One separately approved synthetic turn ran on the isolated `28111` stack with the corrected private relay. The title request, the initial GPT-4.1 Nano stream asking to set the title, and its single authorized continuation all returned HTTP `200` through the relay. The verifier confirmed protected admission, the ordered dictionary event, final assistant text and `turn.completed`. The authorized dictionary lookup returned the expected synthetic email mapping.

The diagnostic driver exited nonzero because its post-run database lookup did not return the completion record. An independent, read-only PostgreSQL check identified one matching synthetic turn by its exact project, workspace, team, revoked run key, and three completed model invocations. It confirmed a completed journal, one final assistant text event and dictionary revision 4. The persisted final reply contained neither the original synthetic email nor any canonical placeholder. This verifies the real-model turn and dictionary lookup, but does not exercise original-text restoration on a model reply in the browser. No response text or dictionary values were retained in this record. OpenRouter reported 0.0001232 USD for the run.

No additional turn was sent. The temporary key was revoked, the relay and its two networks were removed, and the catalog fixture was rolled back. The simulator is healthy on `28111`; the branch and production were unchanged.

## Follow-up: Console response restoration verification (2026-11-30)

The focused Playwright scenario with mocked APIs reproduced the Console CI failure: the user message could be restored, but the final assistant response was missing. A separate deterministic controller check with valid synthetic events isolated an ordering bug. When the protected POST acknowledgment arrives first, the Console keeps the final assistant text. When the stream reaches completion before that acknowledgment, the Console discards the assistant events while protection is pending. The matching acknowledgment later promotes the masked user input but does not recover the discarded response.

This is a Console state-handling issue. The earlier real-model turn and authorized dictionary lookup remain verified. The live browser check of restoration on a real model reply is still open. No application code was changed and no additional provider request was sent during this diagnostic.

## Follow-up: Console keeps responses received before protected admission acknowledgment (2026-11-30)

The Console keeps early assistant and activity events in a bounded private state. It publishes the matching turn only after the protected POST returns an acknowledgment for that turn and the stream confirms it with the expected dictionary event. Cancellation, stale acknowledgment, stream loss, and invalid or oversized sequences leave tentative content hidden. No retry or change to the gateway, dictionary disclosure policy, or provider limits was introduced.

The delayed-acknowledgment browser regression now verifies that content remains hidden before admission confirmation and that the final assistant response can be revealed and re-masked afterward. The full Console lint, formatting, typecheck, build, 2,336 unit tests, and 229 browser tests passed. Changed executable line coverage was 167/185 (90.27%). Independent quality and security reviews passed.

Only the Console on the isolated `28111` stack was refreshed to `envai-console:verda-pii-local-20261130-sse202`. The served bundle matched the verified static export. The prior Console image and private override backup are available for rollback. The gateway and simulator were unchanged. No additional real model request, push, or production change was made.
