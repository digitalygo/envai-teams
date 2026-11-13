---
status: completed
created_at: 2026-10-25
updated_at: 2026-11-11
files_edited:
  - apps/execution-plane/internal/gateway/wiki.go
  - apps/execution-plane/internal/gateway/wiki_test.go
  - apps/execution-plane/internal/usage/billing_operation.go
  - apps/execution-plane/internal/usage/billing_operation_test.go
  - apps/execution-plane/internal/decisions/openrouter_test.go
  - docs/faq.md
  - docs/guides/sdk-integration.md
  - docs/index.md
  - apps/execution-plane/internal/orchestrator/summary_projection_test.go
  - apps/execution-plane/internal/orchestrator/wiki_model_context_test.go
  - apps/execution-plane/internal/orchestrator/provider_billing_test.go
  - substrate/traces/plans/2026-11-03-wiki-actor-ci-repair.md
  - apps/console/e2e/agents.spec.ts
  - apps/console/e2e/filesystem.spec.ts
  - apps/console/e2e/teams.spec.ts
  - apps/control-plane/app/Http/Resources/v1/Wiki/WikiOperationResource.php
  - apps/control-plane/database/migrations/2026_10_25_000001_add_error_message_to_wiki_operation_files.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Wiki/GetOperationWikiActionTest.php
  - apps/control-plane/tests/Unit/Contracts/OpenApiContractTest.php
  - apps/execution-plane/internal/orchestrator/managed_inbox_test.go
  - apps/execution-plane/internal/wiki/reported_problem_test.go
  - apps/execution-plane/internal/wiki/cross_runtime_integration_test.go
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
  - Import the alpha documentation updates while retaining project ownership in the new FAQ.
supporting_docs:
  - docs/contributing/native-tenancy-integration.md
  - substrate/traces/plans/2026-11-03-wiki-actor-ci-repair.md
  - docs/contributing/console.md
  - substrate/traces/plans/2026-10-26-alpha-wiki-merge-into-company-projects.md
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

## Update 2026-10-26: resilient wiki integration

### Integration outcome

On explicit user approval, merged the newly fetched alpha into the same feature branch. Merge commit: `7968f110a03cfa87c1c803339ebb0d04ab766e39`. First parent: published feature `88caaa3ed9ebfb2097f0398837d998ae38d9cc4c`. Second parent: alpha `36489c47a4c3e4c874f9f3a793432d3ad06b3d3d`. The merge has the exact reviewed tree `55122d868858b1de6f142efd6804c5594a3d5374` and imports 40 paths. The [completed integration plan](../plans/2026-10-26-alpha-wiki-merge-into-company-projects.md) preserves the checkpoint and correction history.

### Scope and reasoning

The sole textual conflict was the OpenAPI contract test. Both parents' assertions remain, including tenancy and manual cron management. Semantic integration replaces removed user-owner columns in wiki reported-problem retrieval with project/principal context and workspace-scoped queries. Tests cover another project key, an assigned human other than the creator, unassigned members, other workspaces/projects, and direct rendering without a valid context. Two new Go fixtures use the current provenance and nullable creator schema.

The required real transport smoke exposed an upstream test oracle that expected the same tools at both leader steps. A three-line test-only correction now requires exactly `delegate_task` initially and exactly `new_category`, `report_problem` after the successful proposal round. No production runner was changed to accommodate the fixture. The imported nullable `error_message` migration remains byte-identical to alpha, and the cron turn-lifetime guard fix remains intact.

### Verification and limits

The leader ran the checks independently on private immutable snapshots:

- PHP mapped delta: 65 passed, 945 assertions. Complete affected Wiki and OpenAPI upstream suite: 351 passed, 2745 assertions, including those mapped cases. PHP delta coverage: 50/50 executable lines, 100%, including the resource and migration. All 1102 PHP files are byte-identical between the coverage snapshot and final source. Pint: 1101 files passed.
- Final full Go race suite: 37 packages, 2833 passed test/subtest events and 187 environment-gated skips; vet and build passed. Separate real PostgreSQL wiki/orchestrator run: 117 passed events, one existing optional runtime-role skip. Go delta: 517/582 instrumented changed lines, 88.83%; intersecting-block statements: 359/395, 90.89%. The line measure is a coverprofile proxy, not compiler-level instruction coverage.
- Canonical root Make wiki smoke: actual Laravel, FFS HTTP and Go worker, two native uploads, inbox/reclassification, independent proposals, artifact CAS and references, withdrawal, sync/outbox. Parent plus 12 subcases passed; 19 scripted provider HTTP calls matched durable usage and five events. Both generated databases were verified absent after cleanup.
- CI-helper Python tests: 271 passed. Git-aware debug UI, scenario consumer and console Make checks passed. Contract copies are byte-identical; whitespace checks passed.
- Private Compose shim: 23 mock tests passed, with 22/25 nonblank lines traced, 88%. It streams only the four canonical smoke artifacts as the application UID, avoiding Docker cp's read-only nested-mount failure without removing those mounts. The private profile preserves UID, root read-only, capability and internal-network constraints; its temporary executable tmpfs exists only for the compiled test binaries.

The broader full PHP coverage attempt exceeded 1200 seconds and is inconclusive, not a passing result. No live-provider efficacy, real-corpus benchmark, console E2E rerun or optional PgBouncer runtime-role suite is claimed. An earlier progress message's Go coverage percentage was incorrect; the independently calculated figures above and the final coverage JSON are authoritative.

Final quality-gate-b and security-review-specialist-a verdicts: PASS. Frozen package: `/home/lorenzo/.cache/envai-alpha-wiki-merge-20261026/evidence/merge-review-package-v9.json`; SHA-256: `4c440e919c457d85e32d8e9c5df8ff4bfbf6b21b94b7b9441081d5ba4dea43f9`. The original quality FAIL required the transport smoke, which was subsequently run and passed; it was not waived.

### Runtime and publication state

No migration, seed, rebuild or restart was performed on the demo, whose original eight services remain healthy with their existing uptime. The source fast-forward changes the bind-mounted PHP code only; this is not a coordinated deployment. Apply the imported Laravel migration before deploying updated wiki consumers.

All task-owned containers, networks and the private PostgreSQL volume were removed. The temporary worktree, integration branch and copied module cache were removed; the original host module cache, cron/native-files worktrees, telemetry and load-test binary were preserved. Rootless UID mapping was needed only to remove container-owned scratch files created by a delegated fixture bootstrap. Retained snapshots and evidence are passive private audit artifacts. Publication and GitHub CI verification follow this local merge record under the user's existing push authorization; this record does not claim a remote CI result.

## Update 2026-10-26: console CI formatting follow-up

### Formatting correction

After publication at `3db91e629cfc5e79827f6b3c771ad2463f17b25e`, control-plane, execution-plane and release-automation CI passed. The [Console CI run](https://github.com/digitalygo/envai-teams/actions/runs/40390158386) failed only at `Check formatting`, naming `e2e/agents.spec.ts`, `e2e/filesystem.spec.ts` and `e2e/teams.spec.ts`. The user explicitly authorized this follow-up correction and publication on the same feature branch.

The delegated frontend writer applied the existing locked Prettier 3.9.10 to exactly those three files. No formatter configuration, dependency, production source, string value, mock response or assertion changed. The leader independently compared ordered TypeScript syntax trees, including literal and identifier values, after omitting source positions and transparent parentheses: all three trees are identical, with zero parse diagnostics.

### Independent verification

All console checks required by the [contributor guide](../../../docs/contributing/console.md) passed through root Make and the existing isolated cached Podman profile:

- Frozen-lockfile install, full-console format check, lint and typecheck passed.
- Unit suite: 1131 tests in 56 files passed. Global production line coverage was 97.97%; statements 97.84%, branches 94.56%, functions 97.83%. These are whole-suite metrics, not coverage of the formatted test lines.
- Static export build passed for 15 routes.
- Full Playwright suite: 85 tests passed, including all 12 cases in the three formatted files.
- Delta executable coverage is N/A: formatting-only changes with independently identical normalized syntax trees and no new or changed executable behavior. No test was weakened, deleted or skipped to obtain a passing result.

Quality-gate-b returned PASS. Frozen evidence package: `/home/lorenzo/.cache/envai-console-formatting-20261026/evidence/format-review-package.json`, SHA-256 `fb1c5cb61d952f72a392a2d4c899942f3b15dae09d44cd367a17f77069012df8`. Automatic security review is N/A for this frontend-test-only formatting delta; no API, schema, authorization, secret handling or runtime behavior changed.

### Verification boundaries

The tooling profile does not bind the E2E directory, so the leader seeded a fresh private workspace with the current tracked files rather than validating stale cached specs. The source snapshot hashes match all three working files. The existing network isolation, read-only source mounts, UID mapping, resource limits and dropped capabilities were preserved. Two pre-existing unused-variable lint warnings remain out of scope and were not suppressed.

No demo service, datastore, migration, provider call or other worktree was touched. One-off test containers and the temporary image alias are removed during closure; logs, syntax-tree proof and passive source evidence remain private. Remote CI verification follows publication of this formatting correction and is not claimed in advance by this record.

## Update 2026-11-03: wiki actor PR integration repair

After publishing `12324e1`, [PR 53 execution CI](https://github.com/digitalygo/envai-teams/actions/runs/41650967246) failed in both Go tests and lint on four references to the removed `wiki.Actor.UserID`. The topic-only checkout passed locally because those tests were new in alpha; GitHub tested the combined PR tree. The user approved correction, commit, push and repeated CI verification on the same topic.

The conflict-free integration imports alpha `f1a34ae` without rebasing published history. Manual changes are limited to three tests: four actor constructors now carry project and API-key attribution, and a subsequently exposed QF1002 finding uses a behavior-equivalent tagged switch. No assertion is removed, no test is skipped and no legacy user ownership is restored. Both parents' production changes remain as automatically merged. The [repair plan](../plans/2026-11-03-wiki-actor-ci-repair.md) preserves the baseline, verification and publication status.

The parent independently ran the full Go race/coverage suite, vet and golangci-lint 2.13.2 over an exact tracked-source snapshot; all pass with zero lint findings. Focused projection tests, 275 Python CI tests, 170 debug UI tests, 23 scenario tests, shell syntax and diff checks pass. Imported production changed-block statement coverage is 285/303 (94.06%); the manual test-only correction adds no production lines. The ignored local reproducer initially appeared in a whole-worktree lint run; it was preserved and excluded from the Git-tracked snapshot rather than edited or suppressed.

Quality-gate-b and focused security-review-specialist-a returned PASS for package SHA `eaa50fecbf40c3ca173534ae46bbd4811cca8ed1bc8ec097f2c3b2fb9c8afb27`. Private evidence is under `/home/lorenzo/.cache/envai-wiki-actor-ci-20261103`. No demo deployment, restart, provider call, credential change, migration, seed or data mutation occurred. Telemetry, the generated load-test binary and ignored local reproducers remain intact. Remote publication and CI results will be appended only after they are observed.

### Publication and final CI evidence

Published merge commit `7c82d0bed8b3fb1cd05b4af0b9964367c3adc899` to the existing topic with a normal push. Its parents are `12324e1` and alpha `f1a34ae`. PR 53 remains an open draft and is mergeable; no default branch or repository policy changed.

All four source-commit workflows completed successfully: [execution plane](https://github.com/digitalygo/envai-teams/actions/runs/41679863971), [control plane](https://github.com/digitalygo/envai-teams/actions/runs/41679864277), [console](https://github.com/digitalygo/envai-teams/actions/runs/41679864220) and [release automation](https://github.com/digitalygo/envai-teams/actions/runs/41679864098). This includes the previously failing Go compiler and staticcheck jobs, plus console browser tests and image build.

One-off test containers are gone and task-only compiler/dependency/lint/Python caches were removed. Source snapshots, manifests and logs remain as passive private evidence. No live demo service, provider, credential or datastore was modified. This final closure changes Markdown only; static checks apply, with executable tests and coverage N/A. Its publication is verified separately without altering the source verdict above.

## Update 2026-11-06: SDK guide and FAQ merge

### Documentation scope and reasoning

The user requested another alpha merge into `feature/user-company-projects` and confirmed that destination. After fetching origin and verifying the topic needed no fast-forward, local `alpha` advanced from `109df0fd34590a0ebfa012045b6da2979d8b60de` to `00089dd8d55db85c5dee4d197521b044614b83ca`. The topic baseline is `efed2d116fc1c280ab95e85c330e4582d782e75d`. The merge was prepared without textual conflicts and without rewriting either parent's history.

The incoming changes add [SDK integration](../../../docs/guides/sdk-integration.md), [Frequently asked questions](../../../docs/faq.md), and their index links. The updated attachment synopsis matches the existing native-file implementation. One semantic reconciliation changes the FAQ's resource ownership from user to project, as required by the [tenancy directive](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md). The existing project-specific index entries remain intact. Both OpenAPI copies already contained alpha's inert API key example and remain byte-identical to the topic baseline.

### Independent verification and boundaries

The leader inspected the complete documentation delta and ran Markdown lint with only the repository-documented MD013 exclusion, checked all 66 relative link targets in the three product pages, verified heading structure and conflict-marker absence, and ran staged and unstaged `git diff --check`. All passed. No shell snippets occur in the three pages. OpenAPI mirror comparison and the comparison against the pre-merge topic baseline also passed.

Executable tests and coverage are N/A: the effective delta contains Markdown only. Automatic quality and security reviews are not applicable to this documentation-only integration. External website and SDK URLs were retained from alpha, not independently checked against live services. No runtime, database, provider, deployment or temporary test resource was touched. The four pre-existing untracked files, including telemetry and `apps/execution-plane/coding-load-test`, retain their recorded SHA-256 hashes and stay outside the merge. No push is part of this task.

## Update 2026-11-11: remote topic and alpha integration

### Scope and outcome

The user requested committing pending work and integrating both remotes, then explicitly confirmed `feature/user-company-projects` rather than the default `alpha` as the destination. Five focused commits preserve the pre-existing model catalog, provider readiness, Decisions billing, conversion configuration, and documentation changes. The integration baseline is `fd21051d18cc0449458044c0352e40fe06bef006`.

Merge `f164fe5b286801734515b1ecf0423145f44e481d` imports remote topic `eb26ab04851c8cc6d32b496eda3eea9f404868c2`. Merge `df1d851775651689d88329337ff6c14d0308ae22` then imports alpha `67a47cb8222dad6ca7d1365b4933bac138ce3051`. Both remote tips are verified ancestors. No history rewrite or push occurred.

### Integration decisions

The sole textual conflict was `internal/gateway/wiki.go`. The resolution preserves the local chat-model capability guards and alpha's shared durable usage recorder for classification, including cleanup on failed startup. Regression tests cover disabled and enabled wiki wiring, unsupported models, recorder identity, and closed recovery spools.

The full Go suite exposed a semantic billing mismatch in alpha's unchanged classification tests. The shared operation helper now preserves alpha's literal `decisions` for the `classification` origin while retaining phase-then-purpose selection for wiki and turn origins. The Laravel binder and gateway classification assertions remain unchanged. Additional helper and Decisions client tests cover both origin families. The [native tenancy integration guide](../../../docs/contributing/native-tenancy-integration.md) remains applicable; no endpoint, financial policy, or deployment was added by the manual resolution.

### Independent verification

The parent ran checks against the integrated source, with the following final results:

- Full Go hermetic race and coverage suite plus `go vet ./...`: passed. Changed-line coverprofile proxy: 1549/1703, 90.96%.
- Mapped PHP suites: 841 passed, 6292 assertions, no skips. PCOV changed executable lines: 185/197, 93.91%. The reporting action has 49/54 covered statements across its suite, 90.74%; its changed-line subset is separately 40/45. Pint passed on all 23 imported PHP files.
- Full console unit suite: 2272 tests across 122 files passed. Changed executable lines: 463/476, 97.27%. Formatting, lint, static export build, and final typecheck passed.
- CI helper Python suite: 292 passed. Debug UI, scenario consumer, console Make checks, edge shell syntax, contract mirror equality, and whitespace checks passed.

The first PHP attempt encountered an unrelated scenario-test include absent from the older private harness mounts. Explicit affected test paths avoided loading that unrelated test. A later run exposed process-level empty provider values shadowing the canonical synthetic PHPUnit defaults; passing those same synthetic values through the private exec environment resolved all 50 failures without changing tests or product configuration. The initial console typecheck used stale generated route types; the normal static build regenerated them and the rerun passed. A broader Pint attempt exceeded its time limit; it was terminated and replaced by the complete changed-file check.

Final quality-gate-b and security-review-specialist-a verdicts are PASS. Quality-gate-a ended without a verdict and was replaced through the sequential fallback protocol. The reviewed index tree and merge tree are exactly `26c2d9cf3957814e5527e3e32ed8e19bd5b5fb9d`. Evidence, the complete 189-path delta, coverage details, and the command manifest are retained privately under `/home/lorenzo/.cache/envai-env101-20261107/evidence/merge-20261111-*`.

### Boundaries and cleanup

The full PHP suite, browser E2E, optional real-PostgreSQL Go recovery suites, live providers, image deployment, and production migrations were not run or claimed. The existing private harness uses PHP 8.5.10, not the Dockerfile's 8.5.12 pin. Imported PostgreSQL recovery branches retain their documented opt-in tests; no manual test was removed, weakened, or skipped.

The isolated four-service test stack, its internal network, and its disposable database volume were removed. Console tooling containers used automatic removal. The demo's frozen source was not changed, and no demo database, runtime service, credential, or paid provider was modified. Pre-existing telemetry and the generated load-test binary remain untracked and untouched. This final operation-record update changes Markdown only; executable tests and coverage for the record itself are N/A.
