---
status: completed
created_at: 2026-12-10
updated_at: 2026-12-11
files_edited:
  - ~/artifacts/din-din-local/teams-live.compose.yaml
  - apps/execution-plane/internal/orchestrator/privacy.go
  - apps/execution-plane/internal/orchestrator/privacy_diagnostic.go
  - apps/execution-plane/internal/orchestrator/privacy_assistant_diagnostic_test.go
  - apps/execution-plane/internal/chat/privacy.go
  - apps/execution-plane/internal/chat/privacy_preflight_diagnostic_test.go
  - apps/execution-plane/internal/pii/client.go
  - apps/execution-plane/internal/pii/service.go
  - apps/execution-plane/internal/pii/route_tag_test.go
  - apps/control-plane/app/Providers/AppServiceProvider.php
  - apps/control-plane/app/Services/ChatAttachments/AcceptedInputStore.php
  - apps/control-plane/app/Services/ChatAttachments/ProtectedOcrWork.php
  - apps/control-plane/app/Services/Wiki/Conversion/MistralOcrProvider.php
  - apps/control-plane/app/Services/Wiki/RawObjectStore.php
  - apps/control-plane/app/Services/Wiki/WikiException.php
  - apps/control-plane/app/Support/BoundedOperationalDiagnostic.php
  - apps/control-plane/docker/8.5/start-container
  - apps/control-plane/tests/Feature/Http/Actions/v1/ChatAttachment/AcceptedInputSnapshotTest.php
  - apps/control-plane/tests/Feature/Services/ChatAttachments/ProtectedOcrAttemptServiceTest.php
  - apps/control-plane/tests/Unit/Docker/StartContainerPrivateDiagnosticTest.php
  - apps/control-plane/tests/Unit/Support/BoundedOperationalDiagnosticTest.php
  - apps/control-plane/tests/Unit/Wiki/Conversion/MistralOcrDiagnosticTest.php
  - apps/control-plane/tests/Unit/Wiki/RawObjectStoreDiagnosticTest.php
  - apps/execution-plane/internal/orchestrator/privacy_display.go
  - apps/execution-plane/internal/orchestrator/privacy_display_test.go
  - apps/execution-plane/internal/orchestrator/loop_display_history_test.go
  - apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md
  - docs/contributing/protected-client-tools-model.md
  - docs/reference/configuration.md
  - compose.yaml
  - apps/execution-plane/internal/chat/privacy_preflight_steps.go
  - ~/artifacts/din-din-diagnostics.1Ava5HOF/mistral-docx-diag.SruJQVis/php-files/app/Services/Wiki/Conversion/MistralOcrProvider.php
  - ~/artifacts/din-din-diagnostics.1Ava5HOF/mistral-docx-diag.SruJQVis/php-files/app/Services/Wiki/Conversion/ProviderResponse.php
  - ~/artifacts/din-din-diagnostics.1Ava5HOF/mistral-docx-diag.SruJQVis/php-files/app/Support/BoundedOperationalDiagnostic.php
rationale: Identify which stage and which privacy rule blocked a protected turn without recording its content, and keep unresolved display literals from aborting an otherwise valid response.
supporting_docs:
  - ../research/2026-12-10-din-din-pdf-tool-arguments-and-verda-routing.md
  - ../research/2026-12-10-din-din-csv-final-placeholder-conflict.md
  - ../research/2026-12-11-din-din-docx-ocr-and-xlsx-preflight.md
  - ../plans/2026-12-10-protected-llm-output-and-local-tool-resolution.md
  - ../../../docs/contributing/protected-ocr-model.md
  - ../../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md
---

# Protected turn diagnostics candidate

## Summary of changes

The isolated candidate at `~/artifacts/din-din-diagnostics.1Ava5HOF/candidate`, based on `c2ffc97` from the approved `feature/pii-anonymization` branch, records internal outcomes for S3 snapshot preparation, Mistral OCR, privacy preflight and its configured analyzer route, and the protected provider request and response. Known HTTP statuses are distinguished from application statuses.

## Technical reasoning

The assistant rejection identifies which numeric rule fired, the value shape and coarse digit range, the bounded position and depth, the tool call index, and the number of proposed calls and top-level arguments when available. It logs a tool name only for a fixed built-in name that was actually offered. The logs do not include raw numbers, argument keys or values, tool call IDs, document or message text, storage keys, private URLs, provider bodies, or credentials. PHP writes to a dedicated local directory (`0700`) with `0600` files, independently of the configured application log channels. Rotation retains at most five files when rotation occurs; it is not an age guarantee. The updated container entrypoint preserves the private subtree during permission normalization.

## Impact assessment

No changes to validation, public events, database schema, billing, retries, or provider routing. No historical log gains these fields retroactively. No user document was replayed, no external inference or OCR was called for verification, and the existing stack was not changed. Activation remains separate: the PHP image must carry the new entrypoint before the sink is enabled, and the local gateway and affected PHP services require a controlled refresh. The candidate must not be copied wholesale into the live checkout; only the reviewed source and tests belong in the change.

## Validation

- Four Go packages passed scoped race tests and vet, with 381 of 397 changed-block statements covered. Go formatting and `git diff --check` passed.
- Seven targeted PHP suites and the startup regression suite passed on isolated PostgreSQL and Redis: 168 tests and 1,372 assertions, with 159 of 173 changed executable PHP statements covered. PHP lint, Pint, and shell syntax checks passed.
- The actual candidate startup script preserved private permissions, unrelated normalization, and outside symlink targets in a disposable network-disabled PHP container with temporary storage.
- The protected OCR checker ran with Go 1.26.10, explored 13,996 states and 531,848 transitions, and found no violations. The offline cross-plane conformance test passed with 92 assertions.
- Independent quality and defensive security reviews passed on the corrected candidate.

## Update 2026-12-10: local activation

After explicit user approval, the idle Din Din stack was refreshed for the gateway, control plane, and protected OCR worker only. The approved Compose overlay changed their image references and mounted the seven reviewed PHP files read-only into the two PHP services. Their shared diagnostic directory is outside the checkout, mounted only in those two services, and has mode `0700`. This keeps the private logs out of the old launcher's permission changes during rollback. The previous overlay was retained as `teams-live.compose.yaml.pre-diagnostics-20261210T123018+0100.bak` in `~/artifacts/din-din-local/`, mode `0600`. Rollback was not needed.

Independent rollout quality and defensive security reviews passed. Running binary, entrypoint, and PHP file hashes matched the staged artifacts. Teams and BudgetMind health checks and the read-only authenticated attachment capability check passed. A synthetic diagnostic record verified the local PHP sink and its `0600` file mode without invoking OCR or a model. Other containers were not restarted. Counts remained at 11 turns, 8 OCR attempts, 22 provider invocations and 16 billing movements. No document was replayed, no schema migration ran, and provider routing and privacy rules did not change. The new logs apply to future turns only.

## Update 2026-12-10: diagnostics preserved in the Din Din trial

The user approved a gateway-only refresh for the local Din Din trial. The replacement preserves the bounded diagnostics and limits the new display and read-tool behavior to the dedicated project. The PHP services and diagnostic sink were not changed. The previous overlay was retained as `teams-live.compose.yaml.pre-corrective-2e789abf-20261210T164856+0100.bak` in `~/artifacts/din-din-local/` with mode `0600`.

The running gateway binary matched the reviewed artifact, and local health and authenticated attachment capability checks passed. The isolated signed-tool bridge passed against the final source; the combined PDF-to-browser flow remains a manual acceptance check. No prompt sync, provider call, test send, database migration, or parallel chat-deletion change was performed. See the [protected output and client-tool plan](../plans/2026-12-10-protected-llm-output-and-local-tool-resolution.md) for the verification limits and outstanding prompt sync.

## Update 2026-12-10: validate approved tool proposals without re-anonymizing them

The gateway-only hotfix corrects the [provider tool ID rejection](../research/2026-12-10-din-din-tool-call-id-rewritten.md). In the approved Din Din foreground read-tool path, Teams validates the proposal without sending the ID, name or arguments to the analyzer. It uses a gateway-generated opaque reference to link the call and result in the protected history, without changing broker signature checks or the protection of history and results before model requests.

Quality and defensive reviews passed. Seven Go packages passed with the race detector, delta coverage was 86.9%, both bounded formal checks reported no violations, and the isolated OCR conformance case passed with 92 assertions. The running binary and local health and capability checks were verified after recreating only the gateway. The previous overlay was retained as `teams-live.compose.yaml.pre-output-id-fix-e71c5b23-20261210T174307+0100.bak` in `~/artifacts/din-din-local/` with mode `0600`. The prompt, other services and concurrent chat deletion work were unchanged. No document, replay, provider call or payment was initiated. The complete PDF-to-browser flow has not been tested with this build.

## Update 2026-12-10: source integration and literal assistant display

The reviewed gateway fixes are now present as uncommitted changes in the Envai Teams `feature/pii-anonymization` checkout. The updated privacy directive no longer requires rejecting unknown or malformed references in authorized chat display text. A value such as `[wide_header_1]` stays literal in the streamed and final response. The separate copies used for model context and tool execution retain their strict checks. The gateway still does not resolve placeholders for the recipient and does not retain an unverified display copy in model history.

The approved project setting is still off by default. Existing dirty files, the BudgetMind checkout, and the running stack were not changed by the integration. No commit, push, replay, or restart was performed.

Nine Go packages passed with the race detector, with 91.7% coverage of changed executable lines. Vet and both formal checkers passed, isolated OCR conformance passed with 92 assertions, and the synthetic signed tool bridge and receiver suites passed with 447 assertions in 64 Pest tests. Independent quality and defensive security reviews passed. The wider Go suite encountered a JWKS timeout also reproduced on baseline `c2ffc97`. See the [integration checkpoint](../plans/2026-12-10-protected-llm-output-and-local-tool-resolution.md) for the applicable bounds and remaining rollout steps.

## Update 2026-12-11: recovery and targeted preflight diagnostics

After the host shutdown, the ordinary Din Din setup was restored with the existing PostgreSQL and Redis containers, PgBouncer, Envai Teams services, BudgetMind API and workers, and host frontend. A first recovery attempt resumed the similarly named flux sandbox instead; the confirmed incidental starts were reversed after an idle check, without deleting resources. The ordinary Compose project identities and listeners were verified before activating the diagnostic update.

The gateway now adds a fixed `step` and `reason` to `pii_preflight` logs. The OCR worker logs Mistral's HTTP status and a fixed `provider_failure_bucket` when classifiable, or `unknown`. Neither logs document contents, signed URLs, dictionary values or provider bodies. No turn behavior, OCR retry policy, accounting or attachment-format settings changed. The parallel TXT/Markdown candidate was preserved and not activated by this rollout.

Go race and vet checks passed on the affected packages (85 of 85 changed instrumented lines). Isolated PHP verification passed with 86 tests and 412 assertions (33 of 33 changed executable lines), the existing bounded OCR checker reported no violations, and isolated OCR conformance passed with 92 assertions. Independent quality and defensive security reviews passed. Only the gateway and protected OCR worker were recreated for the update, with binary and PHP mount hashes verified. Frontend, backend and Teams health checks and the authenticated GET-only capability check passed. The old overlay remains available as `~/artifacts/din-din-local/teams-live.compose.yaml.pre-regular-20261211T103400+0100.bak` (mode `0600`). No migration, deletion, document replay or paid test was performed.
