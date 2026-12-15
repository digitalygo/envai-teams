---
status: completed
created_at: 2026-10-18
updated_at: 2026-12-08
files_edited:
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/execution-plane/internal/pii/service.go
  - apps/execution-plane/internal/pii/client.go
  - apps/execution-plane/internal/pii/client_test.go
  - apps/execution-plane/internal/pii/cross_guardrail_test.go
  - apps/execution-plane/internal/chat/chat.go
  - apps/execution-plane/internal/chat/drain_test.go
  - apps/execution-plane/internal/pii/store.go
  - apps/execution-plane/internal/pii/crypto.go
  - apps/execution-plane/internal/chat/privacy.go
  - apps/execution-plane/internal/gateway/handlers.go
  - apps/execution-plane/internal/gateway/pii.go
  - apps/execution-plane/internal/orchestrator/privacy.go
  - apps/execution-plane/internal/orchestrator/turn_journal.go
  - apps/control-plane/database/migrations/2026_10_17_000001_create_pii_dictionary_tables.php
  - apps/control-plane/app/Jobs/PrunePiiDictionaries.php
  - apps/control-plane/app/Services/ChatAttachments/MessagePreparation.php
  - apps/control-plane/config/pii.php
  - apps/control-plane/database/migrations/2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php
  - apps/control-plane/app/Services/Cleanup/WorkspaceContentCleanup.php
  - packages/contracts/events.json
  - packages/contracts/terminal-snapshot.json
  - packages/contracts/openapi.yaml
  - compose.yaml
  - .env.example
  - docs/guides/pii-anonymization.md
  - apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md
  - apps/execution-plane/internal/atp/schema_test.go
  - apps/execution-plane/internal/chat/privacy_test.go
  - apps/execution-plane/internal/chat/synthetic_delivery.go
  - apps/execution-plane/internal/chat/turn_anonymization_started_test.go
  - apps/execution-plane/internal/chat/persist.go
  - apps/execution-plane/internal/chat/privacy_lease_test.go
  - apps/execution-plane/internal/chat/turn_anonymization_finished_test.go
  - apps/control-plane/tests/Support/TenancyPiiMigration.php
  - apps/control-plane/tests/Unit/Migrations/CompanyProjectTenancyMigrationRollbackTest.php
  - apps/control-plane/tests/Unit/Migrations/FinalProjectTighteningSchemaTest.php
  - apps/execution-plane/internal/orchestrator/detached_privacy_test.go
  - apps/execution-plane/internal/orchestrator/loop.go
  - apps/execution-plane/internal/orchestrator/loop_privacy_test.go
  - apps/execution-plane/internal/gateway/capabilities_privacy_test.go
  - apps/execution-plane/internal/orchestrator/events.go
  - docs/agent-team-protocol.md
  - docs/openapi.yaml
  - packages/contracts/EXAMPLES.md
  - packages/contracts/README.md
  - apps/control-plane/app/Services/ChatAttachments/AttachmentService.php
  - apps/control-plane/app/Services/ChatAttachments/AcceptedInputStore.php
  - apps/control-plane/app/Services/ChatAttachments/ProtectedPdfInspector.php
  - apps/control-plane/database/migrations/2026_11_07_000001_add_protected_text_attachment_mode.php
  - apps/control-plane/database/migrations/2026_11_07_000002_add_pin_required_to_pii_dictionary_scopes.php
  - apps/execution-plane/internal/attachments/client.go
  - apps/execution-plane/internal/pii/file_client.go
  - apps/execution-plane/internal/orchestrator/chattitle.go
  - docs/guides/chat-attachments.md
  - apps/control-plane/composer.lock
  - apps/console/bun.lock
  - apps/control-plane/app/Services/ChatAttachments/ProtectedOcrWork.php
  - apps/control-plane/app/Services/ChatAttachments/ProtectedOcrProviderInput.php
  - apps/control-plane/app/Services/ChatAttachments/ProtectedOcrBillingAdmission.php
  - apps/execution-plane/internal/chat/protected_ocr.go
  - apps/control-plane/tests/Integration/ProtectedOcrConformanceTest.php
  - docs/contributing/protected-ocr-model.md
  - apps/execution-plane/internal/orchestrator/context_estimate.go
  - apps/execution-plane/internal/orchestrator/attachment_context.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/child.go
  - apps/execution-plane/internal/orchestrator/artifact_tool.go
  - apps/execution-plane/internal/orchestrator/artifact_protected_target_test.go
  - apps/execution-plane/internal/orchestrator/child_artifact_route_test.go
rationale:
  - Make anonymization optional and disabled by default while protecting every model-bound input in an opted-in turn.
  - Recover reversible dictionaries after gateway crashes without placing mappings in agent context or metadata-only records.
  - Reuse the alpha attachment intake, standard-library authenticated encryption and existing pgx instead of adding dependencies.
  - Let ATP v3 clients distinguish the start of privacy preflight from sanitized turn execution without sending content.
  - Verify and charge OCR on the accepted turn, then pass only pseudonymized document text to the model.
supporting_docs:
  - ../plans/2026-10-17-durable-pii-anonymization.md
  - ../plans/2026-12-04-ocr-first-protected-chat-documents.md
  - ../../../docs/contributing/protected-ocr-model.md
  - 2026-11-27-pii-preflight-turn-lease.md
  - ../../../docs/guides/pii-anonymization.md
  - ../../../docs/agent-team-protocol.md
  - ../../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md
---

# Durable opt-in PII anonymization

## Summary of changes

Implemented opt-in `anonymize` and request `dictionary` in Envai Teams, with `false` as the default. Protected turns preprocess prompt, attachment projections, history and all model-bound paths, including title, compaction, subagents, tool results and in-turn wiki decisions. Initial and incremental ATP `turn.dictionary.delta` events and every terminal return the new mappings.

The authoritative dictionary is encrypted in PostgreSQL and recoverable through the authenticated Go dictionary endpoint. The approved Envai PII fork upgrade adds bounded larger dictionaries and fixes seed-plus-delta reuse. The [living plan](../plans/2026-10-17-durable-pii-anonymization.md) contains the execution and gate history.

## Technical reasoning

- Reused `message` plus `attachment_ids` from alpha, including idempotent control-plane preparation. The opt-in path preserves seed identity in the payload hash, rejects known server-map conflicts before admission and keeps the transactional merge authoritative against concurrent changes.
- Laravel alone owns the incremental schema for `pii_dictionary_scopes` and `pii_dictionary_turns`. Go uses claim-fenced, revision-checked DML and AES-256-GCM with scope-bound AAD, random nonces and a dedicated versioned `PII_DICTIONARY_KEK` keyring. Persistence completes before deltas or protected text are released.
- Provider protection is per-turn, with deep copies and explicit propagation to children and wiki helpers. It never mutates a shared provider. Client tool arguments are protected before signing and remain unchanged afterward. Local resolution is limited to internal resource target identifiers and authorized subagent selection.
- Journals, completions, traces and Redis spool remain mapping-free. Terminal dictionaries are added only to the wire or recovery copy. An explicit canonical revision zero plus a genuinely absent turn mapping can recover an empty delta; positive, unknown, expired, corrupted or unauthorized state remains fail-closed.
- The service fork stays stateless. HTTP defaults are 10000 entries, 4096 characters per original, 1048576 aggregate characters and an 8 MiB JSON body, with documented bounded server overrides. Normalized originals keep their first placeholder across category ambiguity; a successful seed plus delta is reusable.
- No new third-party dependency was added. The implementation reuses the existing intake, pgx, standard-library HTTP and AES-GCM, and the already-installed Unicode case-folding dependency.

## Impact assessment

- Teams work is on `feature/pii-anonymization`, created from `origin/alpha` at `b68653eff78ca81bfdb88d85cc2edd017b711be0`. The separate load-test branch was not used as the implementation baseline.
- The fork is on `feature/teams-pii-integration` at the original `a3fe339` base. Its pre-existing dirty work was preserved and separated from this task through a working-copy snapshot; it was not incidentally committed.
- Raw Mistral OCR is permitted before text preprocessing. Earlier uploads and independent background wiki ingestion cannot inherit a later message flag retroactively. This is a model-input pseudonymization boundary, not a certification of zero PII in arbitrary generated text.
- Deployment is not performed. Activation requires compatible PII and control/execution images, draining all old gateways that ignore the new field, Laravel migration, restricted grants on the two tables, service credentials and the dedicated KEK. The guide documents key rotation, backups, limits, recovery and daily pruning; a retention-only refresh does not rewrap old envelopes.
- The running VPN PII API and proxy remain unchanged and healthy. No push, production migration, training or live model/provider/OCR test was performed.

## Validation steps

The leader independently executed and inspected the deterministic checks, reviewed the actual changes and verified frozen-source continuity. Two isolated runtime candidates passed tests, build and vet; candidate B was selected for its more complete recovery path after bounded semantic corrections. Race worktrees and branches were removed after verified integration.

| Check | Verified result |
| --- | --- |
| Full Go suite | PASS with race detector, real isolated PostgreSQL and Redis, and private Python HTTP fixture |
| Cross-repository API | PASS with the current Python guardrail modules, a synthetic detector, seed 300, local validation and direct HTTP conflict checks |
| Full Laravel suite | 2911 passed, 13479 assertions; 12 existing media-keyring Redis opt-in skips unchanged |
| Laravel delta and contracts | 54 passed, 679 assertions |
| Envai PII Python suite | 458 passed; the same suite passed with tracing active before imports |
| Repository static tests | 254 passed |
| Debug UI tests | 158 passed |
| Formatting and builds | Go vet, build, gofmt, PHP Pint, OpenAPI copy equality and whitespace checks passed |

Executable delta line coverage, independently mapped to current sources:

- Go: 2289/2563, 89.31%; since the foundation cursor: 1445/1614, 89.53%.
- PHP application delta: 111/112, 99.11%; the request and pruner are fully covered.
- Python fork delta: 116/116, 100%.
- Declarative schema, contracts, configuration and Markdown have coverage N/A; their migration, parsing, contract and static checks ran. Tests were not weakened, deleted or newly skipped to obtain a pass.

The final quality judgment and focused runtime security review both returned PASS on the same frozen r3 source. Cursor manifest SHA256: `461eab059688136a0acb97ec5b5d73eedd5455d5f2756159d2b8315652597431`; whole-session manifest: `fabdfbf31ceb5b5bee051da0e423941a2adaf672abca3a137b7d0fa2488a6368`. The unchanged service-fork slice retains its earlier security PASS and source manifest `5fa8061f2290e4535edee670d6c6cda2519c5480f566c3af8721bb936d0cb972`.

Detailed logs, frozen manifests, source snapshots and coverage reports remain under `/tmp/envai-pii-integration-20261017/`. The ledger records rejected early measurements and failed harness runs, including the corrected fixture IP collision and tracing before imports. Optional `goimports` was unavailable; repository-declared formatting, vet and build checks passed.

All owned test containers, networks, volumes, copied toolchain, caches and synthetic credentials were removed. Only evidence and reproduction scripts remain. Shared images and pre-existing volumes were preserved. The original untracked binary and research files retain their initial hashes; the VPN API `e7b7be1530a9` and proxy `3acb9d9db113` remain healthy, with `GET /health` independently returning HTTP 200 and model readiness.

## Update 2026-10-18: PR 50 errcheck closure

After publication, [Teams PR 50](https://github.com/digitalygo/envai-teams/pull/50) passed Go, PHPUnit and UI checks but its golangci-lint job reported unchecked error results. The user approved the bounded fix and republication. Inspection found seven call sites across the four reported files; the CI annotation cap exposed only five.

The client uses the existing deferred cleanup convention and a new regression proves that a failing response-body Close still executes without invalidating an already successful analysis. The event sink captures and returns the append error after the unchanged final-text tracking, avoiding a success-path early return. Late/stale event tests assert nil append errors; the cross-repository fixture preserves read-error precedence and checks cleanup. No lint configuration, dependency, API, preview configuration or fork source was changed, and no test was deleted or newly skipped.

The leader independently ran the canonical full Go 1.26.9 race suite through an isolated Make/Compose driver, Go vet, gofmt and exact CI golangci-lint v2.13.2 with the duplicate-issue cap disabled. All passed; lint reported zero issues. The four changed production executable lines were all covered, 100%. The optional live cross-repository test was not enabled for this mechanical cleanup. Verification logs and the five-file review manifest are under `/tmp/envai-pii-errcheck-20261018/` during execution.

Quality judgment returned PASS on manifest SHA256 `273732ceafc6cf2a6e27f83b7db61d480e134b1216eb08806607fe84f007dd2b`. No new security-sensitive behavior was introduced, so no cumulative security review was added. The same feature branch and PR receive the correction; the PR checks are the authoritative publication-time CI result. The user preview, its data and keys, the PII fork and all pre-existing untracked files remain untouched.

## Update 2026-11-26: Merge alpha into PR 50

Integrated `origin/alpha` at `e26ce55` into `feature/pii-anonymization` at `7c98bbe` in a separate worktree. Git reported 30 conflicts. Alpha's authorization, billing, model selection and execution lifecycle remain authoritative. PII is still opt-in and uses the same intake and runtime as other turns.

Dictionary ownership is project, workspace and chat. The paying API key remains turn provenance, not dictionary ownership. The new schema-only migration blocks on existing legacy dictionary rows without deleting or reinterpreting their ciphertext. Protected turns reject native files that would otherwise reach a model, including historical references. Journal, completion and spool records stay free of dictionary mappings. Tenant content cleanup removes the encrypted dictionary rows without removing usage history.

The full Go suite with race detection and isolated PostgreSQL and `go vet` passed. The PII package reached 87.8% statement coverage and the four PostgreSQL-backed PII pipeline tests passed. Laravel passed 182 targeted tests (2,826 assertions) and Pint checked nine files. The 20 PII runtime configuration tests and 170 debug UI tests passed. OpenAPI mirrors are byte-identical and the historical v2 event schema is unchanged. No live provider, PgBouncer fixture suite, or cross-repository analyzer test was run in this update.

The final quality and privacy reviews passed on tree `937dbf457d8da69196b79a7152bcf1ce58f484ee`, before adding this record. Trivy 0.76.2 found a fixable high-severity console dependency inherited from alpha. The repository's existing `follow-redirects` 1.16.2 correction was reused and the rescan found no fixable high or critical findings. The frozen console install and type check passed; the console test command timed out locally. The scan covered source dependency manifests, not built images. Existing medium, low and unclassified dependency advisories remain separate from the PII integration.

No application data, production configuration, or PII service activation was changed by this merge. The temporary database and containers were removed; the original console artifacts were left in place.

## Update 2026-11-30: Resolve the latest alpha conflict in PR 50

Integrated `origin/alpha` at `fa70652` into `feature/pii-anonymization` at `38a0fa9`. The infrastructure directive was the only conflict. The resolution preserves the conditional PII dictionary key backup and post-migration grants, alongside alpha's exact-release image digests, scan-before-tag requirement, and optional console on the private edge network without a published console port. The executable merge result matches Git's automatic merge; no application behavior was edited to resolve the conflict.

Markdown lint, `git diff --check`, Docker Compose validation, release workflow `actionlint`, 328 Python checks, 170 debug UI tests, seven ResendBox checks and the Console Makefile checks passed. Coverage is not applicable to the Markdown resolution. The focused quality and defensive security reviews passed.

Trivy 0.75.0 scanned the staged source tree with a database updated on 2026-11-30. It reported no fixable high or critical findings, and 38 inherited package/advisory matches at other severities. The scanned dependency versions match alpha. Development-only dependencies were excluded by the scanner; this was not a scan of the built images or their OS packages. No dependency changes were made to resolve the conflict.

The merge updates only the feature branch for [PR 50](https://github.com/digitalygo/envai-teams/pull/50). It does not merge the PR into alpha, run migrations, redeploy the local stack, or change production.

## Update 2026-11-30: Signal anonymization start in ATP v3

The developer approved `turn.anonymization.started` as the sole privacy preflight event before `turn.started`. An admitted, opted-in turn emits it once after setup and local validation, before analyzer work. Its data contains only `turn_id`. The gateway advertises it only when ATP v3 privacy is configured. It participates in resident stream replay but is not reconstructed during terminal recovery. It does not imply successful anonymization.

The chat publishes sanitized `turn.started` and the initial `turn.dictionary.delta` together under the chat lock so that concurrent events cannot split them. Preflight cancellation, including lease loss while waiting for the lock, suppresses stale progress. Existing terminal behavior, opt-out, ATP v2, and Console presentation are unchanged.

The complete Go race suite, vet, build, 170 debug UI tests, contract checks, and Markdown lint passed. The changed progress, start and delta, and capability functions each reached 100% statement coverage. Independent quality and defensive security reviews passed after the cancellation regression was added. Trivy scanned the unchanged source dependency manifests with the 2026-11-30 database: no fixable high or critical findings and 38 inherited findings at other severities. This was not a built-image scan.

The local candidate gateway image was built and health-checked. The preview was restored to the prior healthy gateway image and simulator configuration because authenticated capability verification was not possible without issuing a key. No live analyzer or model request, migrations, Git publication, or production changes were performed.

## Update 2026-11-30: Report the initial anonymization outcome

The developer approved `turn.anonymization.finished` with only `turn_id` and `status` (`succeeded`, `failed`, or `cancelled`). The gateway emits it immediately after the initial dictionary delta, before inference or the terminal. It describes the initial privacy phase, not the turn result: later provider errors and cancellation cannot change or repeat an earlier outcome. A lease loss during preflight is reported as a failure, distinct from user cancellation.

The status is available over the live stream and resident replay. The trace projection keeps the envelope without the status, and historical terminal recovery does not regenerate the event. ATP v2, opt-out, and Console behavior remain unchanged.

The full Go suite with race detection, scoped Make tests, vet, build, 170 debug UI tests, contract validation, and Markdown lint passed. Executable delta line coverage was 74/77 (96.1%). Independent quality and defensive security reviews passed after the trace regression was added. The source dependency inventory remains unchanged from the same-day Trivy scan above. The shared local preview was left on its previous healthy image because no authorized test key was available for a live capability check. No remote publish or production deploy was performed.

## Update 2026-11-30: Correct the rollback fixtures and Go lint in PR 50

Two older tenancy rollback tests attempted to remove parent keys while the later PII dictionary migration still referenced them. A shared test helper now rolls back the dictionary tenancy migration before the cron migration and restores both after the older schemas are reapplied. The fixtures assert that the composite dictionary keys are temporarily absent and restored afterward. Production migrations and constraints are unchanged.

The Go fixes check outcome-capture returns in tests and propagate the existing privacy error from the initial delivery drain. The regression proves that the turn fails with `pii_protection_failed` before any provider call. No lint rule or test was disabled.

Independent verification passed: PostgreSQL migration suite (187 tests, 1436 assertions), scoped Pint, Go 1.26.10 race suite, vet, build, golangci-lint 2.13.2 with zero issues, and 170 debug UI tests. Both branches of the new production error check were executed. Quality and defensive security reviews passed. The same-day Trivy source scan found no fixable high or critical findings; the dependency inventory is unchanged.

The database tests used only disposable PostgreSQL and Redis containers. An initial Compose invocation recreated the local default project's PostgreSQL, Redis, and Mailpit containers without deleting their volumes or using them for the tests. The separate Verda preview was not refreshed, and no production operation was performed.

## Update 2026-12-03: Protected text attachments for digital PDFs

The developer approved local changes on `feature/pii-anonymization` and an SDK companion branch, with BudgetMind integration deferred until the SDK is released. The additive `protected_text` upload mode validates digital PDFs locally and uses the existing `envai-pii` multipart endpoint on `alpha` during protected-turn preparation. Native uploads remain the default. Scans and raster-bearing PDFs are rejected in this mode rather than passed to external OCR.

The gateway reads the authorized private attachment snapshot using the active turn identity and lease, sends the PDF only to the pinned private analyzer, and adds only its pseudonymized text to model context. The sanitized question remains the title source. The chat dictionary records the pinned-transport requirement, including empty-delta PDF analyses and derived chats. Laravel seals new opted-in prepared text, checks retention before returning it, and does not backfill older records. Both additive migrations refuse reversal while dependent records remain. The new capability is off by default; the [attachment guide](../../../docs/guides/chat-attachments.md) documents migration, fleet compatibility and rollback constraints.

Verification in isolated environments: the existing `envai-pii` `alpha` suite passed 1,246 tests. A cross-repository multipart HTTP test verified one shared email placeholder across a synthetic PDF and question with real extraction and the standard email detector, but not the neural detector. In Teams, all 162 mapped Pest cases passed with 2,732 assertions on PostgreSQL, including both migrations and their rollback guards. The five affected Go packages passed race, coverage and vet checks with Go 1.26.10. Quality and defensive security reviews passed for the local changes. Broader suites were not certified green: a gateway timing failure also occurred on the unchanged baseline, and an earlier broad Laravel run reported provider-configuration and fixture-mount failures outside the protected-attachment tests. No provider inference, deployment, commit or push was performed for this follow-up.

## Update 2026-12-03: Patch Laravel before publishing the branch

The developer approved a targeted control-plane dependency update after Trivy reported `CVE-2026-142612` in Laravel `13.35.0`. The Composer lock now resolves Laravel `13.43.0` and the required compatible dependencies. The manifest, private package reference, feature defaults and application code are unchanged.

Composer validation, platform checks, both protected-attachment migrations and 182 mapped tests passed in isolated PHP 8.5 and PostgreSQL 18, including 20 login cases. The root Makefile ran the control-plane tests against a disposable database. Composer audit no longer reports Laravel advisories; 31 inherited entries remain. Quality and focused security reviews passed for the lock change. There are no new executable lines to measure.

Trivy 0.75.0 no longer reports the Laravel finding. A separate inventory derived from the console Bun lock revealed a fixable critical advisory, `CVE-2026-137199`, for `cross-spawn` `7.0.6`. The Console lock was outside the authorized Laravel update. At that checkpoint, publication was held pending a separate fix and rescan. No rollout or feature activation occurred.

## Update 2026-12-04: Remove the Console dependency publication blocker

The developer approved upgrading the Console's transitive `cross-spawn` to `7.1.0` and pushing the existing topic branch if verification passed. Only its Bun lock resolution and registry integrity changed. ESLint's existing range, the package manifest, unrelated resolutions and feature defaults were kept intact.

The frozen install resolved `7.1.0` with Bun 1.4.3. The root Console Make targets passed lint, format, type checks, all 2,336 tests and the production static build. With default parallelism an independent run hit UI test timeouts; the full run with two workers passed without changes to the tests or their timeout. No executable source lines changed. Independent quality and defensive security reviews passed.

Trivy 0.75.0 source and dependency scans, supplemented by an inventory derived from both Bun locks, no longer report either blocking advisory. No fixable high or critical findings or secret findings were reported by these scans; inherited lower-severity findings remain. This is not a scan of a built release image. The publication target is the existing [Teams PR #50](https://github.com/digitalygo/envai-teams/pull/50), without a merge into `alpha`, release, deployment or feature activation.

## Update 2026-12-07: Integrate OCR before chat pseudonymization

The three requested Teams steps are implemented locally on `feature/pii-anonymization`: verified artifact admission, the durable Mistral worker and its billing, and the Go privacy preflight. The [OCR-first plan](../plans/2026-12-04-ocr-first-protected-chat-documents.md) records detailed verification, artifacts and remaining work.

Only an accepted opted-in turn can queue OCR. PDF and DOCX stay in their own formats; XLSX and CSV become complete checked PDFs. The worker binds the actual private file to the accepted revision, charges reported pages once to the initiating turn's key under the PDF no-hold rule, and keeps uncertain outcomes unresolved without repeating the call. The gateway waits for all valid text and applies the shared Envai PII dictionary before model use. Failed preflight blocks the title and chat inference. The new mode is disabled by default; the legacy mode is deprecated and cannot be used as fallback when OCR is enabled.

The local verification passed 647 Pest cases, the real two-plane acceptance and queue conformance check with 92 assertions, five Go race suites and vet, and Pint. The bounded model and independent quality and defensive reviews passed. Mistral and the model were simulated; the conformance test did not use real S3 or complete a real-provider turn. There was no commit, push, migration or activation on a shared stack, or change in the SDK, Envai PII or BudgetMind.

## Update 2026-12-07: Verify SDK and Envai PII compatibility

The installed PHP SDK v1.7.0 at `296567dc` and the Teams build passed a disposable HTTP test of ordinary upload, ATP v3 feature discovery and acceptance with the ordered attachment IDs. The dedicated worker completed both synthetic OCR jobs and produced one ledger debit per attachment. Chat inference was simulated and this test did not complete the entire turn.

In a separate disposable test, the real Envai PII service at `2411a58` with local model v1.5.0 and the Teams text client reused `[EMAIL_1]` across the synthetic question and OCR text. That test used the in-memory dictionary store. No external provider calls, application changes, shared runtime updates or publication took place. The [living plan](../plans/2026-12-04-ocr-first-protected-chat-documents.md) records the remaining BudgetMind integration.

## Update 2026-12-07: Compare attachment context in tokens

Attachment guards now estimate input tokens before comparing with the selected model window. The final estimate includes the full prompts, attachment text, and tool definitions. The window, numeric reserves, native-file limits, and OCR, PII, and billing behavior were not changed. The estimate is not a provider tokenizer count and does not truncate input.

Four scoped Go race suites and vet passed. The new estimator has 100% statement coverage. The existing bounded OCR model and the 92-assertion cross-plane conformance check passed. The [living plan checkpoint](../plans/2026-12-04-ocr-first-protected-chat-documents.md#checkpoint-2026-12-07t182637z-completamento-xlsx-e-csv-in-turni-separati) records the independent reviews and the isolated browser and journal evidence.

The gateway refresh was confined to the OCR test sandbox. XLSX and a CSV sent without a concurrent turn completed with local PII, simulated Mistral and a simulated chat model. A different CSV run overlapped with XLSX and encountered a PII `429`; the original CSV `provider_error` did not recur. No instrumentation was deployed, no existing turn was resent, and there was no commit or push for this follow-up.

## Update 2026-12-08: Preserve protected paths in artifact writes

In the integration of `alpha` into the feature branch for PR #50, the child writer now resolves authorized internal file targets before artifact routing. The filesystem and receipt validation use the resolved target. Model-facing arguments, content and events remain masked, including a schema-valid artifact path. Client-tool dispatch, permissions, the mutation receipt and the OCR flow are preserved. No schema migration, deployment or provider test was added by this correction.

The static route-order regression failed before the correction. The integrated candidate passed 3,215 Go tests with race detection, vet, and the 92-assertion offline OCR conformance case. The bounded OCR model, strict Composer validation, Pint and independent quality and defensive reviews passed. The [plan checkpoint](../plans/2026-12-04-ocr-first-protected-chat-documents.md#checkpoint-2026-12-08t113344z-compatibilità-con-gli-artefatti-di-alpha) records the verified scope. The original CSV error remains a separate investigation.
