---
status: completed
created_at: 2026-10-25
files_edited:
  - apps/control-plane/app/Actions/v1/ChatAttachment/ResolveChatAttachmentAction.php
  - apps/control-plane/app/Actions/v1/Wiki/UploadSourceWikiAction.php
  - apps/control-plane/app/Http/Requests/v1/ChatAttachment/ResolveChatAttachmentRequest.php
  - apps/control-plane/app/Http/Requests/v1/Wiki/DispatchWikiRequest.php
  - apps/control-plane/app/Services/ChatAttachments/AcceptedInputStore.php
  - apps/control-plane/app/Services/ChatAttachments/AttachmentService.php
  - apps/control-plane/app/Services/ChatAttachments/MessagePreparation.php
  - apps/control-plane/app/Services/Cleanup/WorkspaceContentCleanup.php
  - apps/control-plane/app/Services/Wiki/SourceUploadService.php
  - apps/control-plane/bootstrap/app.php
  - apps/control-plane/database/seeders/DemoTeamSeeder.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/DeleteChatActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/ChatAttachment/ResolveChatAttachmentActionTest.php
  - apps/execution-plane/internal/attachments/client.go
  - apps/execution-plane/internal/attachments/client_test.go
  - apps/execution-plane/internal/chat/chat.go
  - apps/execution-plane/internal/chat/manager.go
  - apps/execution-plane/internal/chat/persist.go
  - apps/execution-plane/internal/chat/native_files_test.go
  - apps/execution-plane/internal/completions/journal.go
  - docs/guides/chat-attachments.md
  - docs/reference/api.md
  - docs/self-hosting/deployment.md
  - docs/self-hosting/upgrades.md
rationale:
  - Merge alpha into the requested feature branch while preserving project tenancy and local work.
  - Integrate native-file and wiki changes without restoring legacy user ownership or hidden conversion.
supporting_docs:
  - substrate/traces/plans/2026-10-24-merge-alpha-into-user-company-projects.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
  - .github/CONTRIBUTING.md
---

# Merge alpha into the company-project feature branch

## Summary of changes

On explicit user request, merged alpha into feature/user-company-projects locally. Merge commit: 9f513542b04194a3f8f9a351325d0d1d3ed59bfa. Its first parent is the prior feature HEAD bbfa0fe76513b4b350450cb557d58374ee840a6c; its second parent is fetched alpha 0627a43ce4502b23ce4b00afb12ef8f6ec742a2c. Alpha is now an ancestor of the feature branch. No push was performed.

The merge imports 143 changed paths. The frontmatter names principal manual integration targets; the complete non-trace reviewed path/hash inventory is retained in `/home/lorenzo/.cache/envai-alpha-merge-20261024/evidence/merge-review-manifest.json`. The [completed living plan](../plans/2026-10-24-merge-alpha-into-user-company-projects.md) records the full decisions, failed checks, corrections and evidence.

## Technical reasoning

Preparation and resolution took place in a separate temporary worktree, so unresolved PHP conflicts were never exposed to the live source mount. Thirteen PHP, five Go and four documentation conflicts were resolved through scoped writers, followed by semantic review of automatically merged code.

The integration retains both project/key tenancy and Alpha's native-file and summary behavior:

- Native content resolution checks the current active project key and parent chain. Private origin key references are provenance, not authorization; another valid key of the same project can read accepted history.
- Accepted input snapshots retain immutable bytes, integrity checks, captured retention, pending-copy recovery and fencing. Parent cleanup physically deletes private snapshots while preserving accounting metadata.
- New unsupported chat uploads fail before storage, conversion or usage work. Legacy converted records and explicit retry remain supported; no hidden new OCR fallback was accepted.
- Chat context serialization and deep cloning retain native file references and tool-call state together. Turn acceptance keeps project/key scope and requires a ready snapshot.
- Wiki original-mode uploads create no conversion job or automatic analysis. The existing conversion path retains provenance and idempotence.
- DemoTeamSeeder delegates to the existing project-aware fixture seeder and remains local-only. Historical seed migrations stay inert. Human sessions do not gain paid-execution or key-principal powers.

The leader rejected an accidental new-upload conversion fallback, restored the original HTTP 422 resource-limit status, and required fixes for disabled-feature validation order and a queued-cleanup test fixture. No existing assertion was weakened or test deleted to obtain a green run.

## Impact assessment

All eight pre-existing modified files were preserved byte-for-byte as a working-tree delta; none entered the merge commit. Their original diff fingerprint remains fa3eaba135eb856690dc2c54373a4f84751dceceb527e04a42f4ff21e601ab86. The five console fixes were overlaid unstaged only for combined testing and were excluded from the merge index. Unrelated telemetry, the load-test binary and the pre-existing native-chat-files worktree remain untouched. The index is empty.

No demo migration, seed, rebuild, restart, provider call or project-key operation was performed. The main checkout's Laravel source is bind-mounted, so the final fast-forward changes the PHP source visible to the demo even though Go/UI images remain frozen. A read-only probe confirms all three imported migrations remain unapplied, wiki and attachments are disabled, and 469 models remain available. No scheduler was started. New native-file/wiki features require a later coordinated migration and deployment.

The original eight demo containers remain healthy with the same identities. Post-merge probes returned 200 for console login, public health and JWKS, and the expected unauthenticated 401 for execution capabilities. These probes do not claim a paid or positively authenticated chat test.

## Validation steps

The leader executed the verification commands independently through root Make workflows with private testing databases and synthetic providers:

- Full PHP 8.5.12/PostgreSQL 18 suite: 3657 passed, 13 existing conditional skips, 18472 assertions. Total coverage: 88.9%.
- Final test-only import normalization: affected file rerun, 14 passed and 133 assertions; full Pint: 1022 files passed. Production PHP bytes are identical to the full-suite snapshot.
- PHP primary merge delta: 801/872 executable lines, 91.86%; all five affected Action/Request files are at 100%. Migration lines remain included.
- Go full hermetic race suite, vet and build: passed. Existing wiki PostgreSQL suite: 85 top-level and 119 nested passes, with two existing optional role/cross-runtime cases skipped.
- Go primary changed-block statement coverage: 566/590, 95.93%. Unit and PostgreSQL profiles were merged by maximum count for each canonical block, and the leader independently reproduced the result.
- All six console targets passed on the preserved local overlay: 1123 unit tests and 85 browser cases. Alpha introduced no console source changes.
- CI helper unit tests: 270 passed; new media-provisioning helper coverage: 251/266 executable lines, 94.36%, using mocked provisioning only. No host package installer was run.
- Debug UI and scenario consumer suites passed; console Make checks passed with 37 assertions. Contract mirrors are byte-identical and whitespace checks pass.

The primary delta is measured against the initial feature HEAD, not a union that incorrectly gates unchanged feature-only code against Alpha. Alpha-parent comparisons remain contextual evidence. Configuration and documentation have N/A executable line coverage; their static and behavior checks are recorded in the plan.

Final quality-gate-b and security-review-specialist-b verdicts: PASS, strict read-only and response-only. Reviewed index tree: 360394a93ddfd3fb84462d3bb67ec23c9c712390. Review manifest raw SHA-256: 8bd1f9ab58f215ab5e839284febecff8d3a0ac17742bfb0c4d15166d765ff681. The final merge commit has that exact tree and the intended two parents.

Private test containers, networks and the disposable database volume were removed. The task-created worktree and integration branch were removed only after proving their five unstaged overlays were redundant exact copies of retained main files. Test definitions, snapshots and evidence remain in the private task cache. The user demo remains running.
