---
status: completed
created_at: 2026-10-19
updated_at: 2026-10-20
files_edited:
  - apps/execution-plane/internal/wiki/classifier.go
  - apps/execution-plane/internal/wiki/worker.go
  - apps/execution-plane/internal/wiki/queue_test.go
  - apps/execution-plane/internal/wiki/classifier_single_document_test.go
  - apps/execution-plane/README.md
  - apps/execution-plane/docs/wiki-validation.md
  - apps/execution-plane/docs/scaledown-classifier-validation.md
  - docs/guides/workspace-knowledge.md
  - substrate/traces/plans/2026-10-19-single-document-decisions-classification.md
  - apps/control-plane/app/Services/Wiki/SourceSummaryService.php
  - apps/control-plane/app/Services/Wiki/WikiDispatch.php
  - apps/control-plane/app/Services/Wiki/SourceLifecycleService.php
  - apps/control-plane/app/Http/Requests/v1/Wiki/DispatchWikiRequest.php
  - apps/control-plane/app/Models/WikiOperationFile.php
  - apps/control-plane/config/wiki.php
  - apps/control-plane/database/migrations/2026_10_19_000001_add_source_summary_to_wiki_operation_files.php
  - apps/control-plane/tests/Unit/Wiki/SourceSummaryTest.php
  - apps/control-plane/tests/Unit/Wiki/SourceLifecycleTest.php
  - apps/control-plane/tests/Unit/Wiki/SchemaConstraintsTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Wiki/DispatchWikiActionTest.php
  - apps/execution-plane/internal/wiki/summary.go
  - apps/execution-plane/internal/wiki/queue.go
  - apps/execution-plane/internal/wiki/domain.go
  - apps/execution-plane/internal/wiki/tools.go
  - apps/execution-plane/internal/wiki/service_test.go
  - apps/execution-plane/internal/wiki/worker_test.go
  - apps/execution-plane/internal/wiki/worker_summary_test.go
  - apps/execution-plane/internal/orchestrator/summary.go
  - apps/execution-plane/internal/orchestrator/summary_test.go
  - apps/execution-plane/internal/orchestrator/openrouter.go
  - apps/execution-plane/internal/orchestrator/openrouter_policy_test.go
  - apps/execution-plane/internal/orchestrator/managed_run.go
  - apps/execution-plane/internal/orchestrator/managed_run_test.go
  - apps/execution-plane/internal/orchestrator/managed_retry.go
  - apps/execution-plane/internal/orchestrator/managed_retry_test.go
  - apps/execution-plane/internal/orchestrator/wiki_tools.go
  - apps/execution-plane/internal/openrouter/policy.go
  - apps/execution-plane/internal/openrouter/policy_test.go
  - apps/execution-plane/internal/gateway/wiki.go
  - apps/execution-plane/internal/gateway/wiki_test.go
  - .env.example
  - compose.yaml
  - docs/wiki.md
  - docs/reference/configuration.md
  - docs/self-hosting/upgrades.md
  - substrate/traces/plans/2026-10-19-inbox-direct-indexing-and-summaries.md
rationale:
  - Enforce the user-required single-source Decisions boundary independently of legacy scheduling metadata.
  - Checkpoint successful classifications per document and preserve existing uncertain-outcome recovery.
  - Prevent shared multi-document provider context without truncating source content or changing provider routing.
  - Extend singleton classification into ordered per-source indexing with durable dedicated summaries and deterministic existing-category promotion.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - docs/contributing/testing.md
  - substrate/traces/plans/2026-10-19-single-document-decisions-classification.md
  - substrate/traces/plans/2026-10-19-inbox-direct-indexing-and-summaries.md
  - docs/wiki.md
  - docs/reference/configuration.md
---

# Single-document Decisions classification

## Summary of changes

Every source classification or reclassification provider evaluation now contains one complete document and one question keyed to its file ID. The classifier rejects multi-document input before calling the provider, while the worker reads, marks, classifies, and checkpoints each source independently.

The change and its evidence are recorded in the [living implementation plan](../plans/2026-10-19-single-document-decisions-classification.md). This is a verified local patch, not a production rollout or a successful paid corpus rerun.

## Technical reasoning

A prior authorized 60-PDF run completed upload and OCR but retained six processed RAWs and deferred 54 after a Decisions HTTP 400. A separately approved diagnostic reconstruction identified the provider message `Decision input exceeds the token limit.` That operational evidence motivated this change; no live provider call was made during implementation.

The old classifier combined complete source texts into a shared request. Merely changing the default batch-size setting would not protect persisted operations carrying an inbox batch size of 25. The new boundary is enforced in Go regardless of that value. Existing snapshot grouping and public batch metadata remain compatible; category relevance queries retain their separate 200-question metadata batching.

The existing deterministic empty-catalog shortcut still creates a new-category result without provider inference. Full source text and the existing byte bound are retained. A single unusually large source can still exceed a local or upstream limit; it is not silently truncated. This patch does not introduce a tokenizer, change model assignments, or redesign phase-level failure policy.

## Impact assessment

- Classification and reclassification make separate per-source calls, so HTTP request count can increase; sequential execution, category updates, and existing usage intent and cost tracking remain intact.
- Each successful classification is saved before the next source is submitted. A later uncertain outcome does not replay an earlier provider call, and a source left submitting remains fenced by the existing recovery rules.
- No schema, public route, payload contract, Laravel endpoint, provider allowlist, relevance-query behavior, or sibling Swarm configuration changed.
- Existing lifecycle, download, and cost-accounting documentation additions were preserved outside the one related guide paragraph. Four other pre-existing file hashes remained unchanged.
- Focused security review identified only existing conservative labeling: an oversized request may already be marked submitting before local rejection, and the worker still exposes its existing generic classification error. These are not weakened or redesigned here.
- No commit, push, release, deployment, remote-management action, new inbox run, or paid provider request occurred in this implementation task. The 54 previously converted sources were not retried.

## Validation steps

The orchestrator inspected the actual source and test delta, independently executed the commands below from the root Makefile with an ignored disposable fixture, and verified source SHA-256 equality inside the test snapshot.

- Full hermetic Go suite with `-race -count=1`: passed.
- PostgreSQL-backed `TestPGWorker*` suite with `-race -count=1 -p 1`: passed.
- Full `internal/wiki` suite with real PostgreSQL, race detection, and coverage: passed; package statement coverage is 85.0%.
- `go vet ./...`: passed. Read-only `gofmt -l` on the four changed Go files returned no paths.
- Changed production coverage: 22 of 23 instrumented changed lines, 95.65%; 23 of 25 intersecting block statements, 92%. The method unions exact Go coverage blocks across mocked, worker-PG, and full-wiki-PG profiles using the maximum execution count, then intersects inserted or replaced current production lines against baseline `109df0fd34590a0ebfa012045b6da2979d8b60de`. Test files are excluded from the coverage denominator.
- The full mocked module reports 73.4% statement coverage because unrelated opt-in database paths are not exercised by that run. This is not the executable-delta metric; actual wiki PostgreSQL coverage was run separately rather than counted as skipped success.
- Markdown lint passed with MD013 disabled. All 31 relative links and 18 shell snippets in changed integration documentation passed existence and `bash -n` checks without executing example requests.
- `git diff --check`: passed.
- Delegated quality judgment: PASS for frozen eight-file package `bd91f120b1275c9b15193dc8cf00d920d91858511023441e833ae53402506b44`.
- Focused read-only security judgment: PASS on the unchanged four-code-file manifest. No live scanning or provider calls were part of that review.

The fixture used rootless Podman, an internal-only network with no host ports, synthetic credentials, and a new PostgreSQL 18 database whose 43 migrations were applied only by Laravel. A curated read-only named-volume snapshot avoided relabeling the source on the enforcing SELinux host. No root `.env`, customer corpus, credentials, or operational state artifacts were loaded into test containers. Local coverage profiles remain under ignored `tmp/single-document-decisions-verification/reports/` as optional workstation evidence, not shared repository inputs.

All owned containers, network, five volumes, temporary image tags, and the superseded untagged test image were removed. The user Podman API socket and service, initially inactive and activated for verification, were restored to inactive. Unrelated images and build caches were not pruned.

## Update 2026-10-20: direct inbox indexing and summaries

### Summary of the indexing extension

Resumed published checkpoint `a62197d` on the user-authorized `feature/wiki-direct-indexing-summaries` branch. Each source now reconciles completed work, reads the current catalog, classifies its complete original text, prepares or reuses a durable `scaledown/summarize` catalog description, then indexes directly into an existing category or uses the managed foreground team only to create a new category atomically with its first RAW entry. Inbox prepasses, collective reclassification and batch-size-dependent scheduling are removed; legacy public metadata, outbox batching and relevance-query batching remain compatible.

### Reasoning for the summary boundary

The server resumption independently found and corrected a generic Chat routing exception keyed only by model name, missing inference-content/checkpoint binding, optional ready-description hashes, inconsistent failure handling and incompletely exercised tests. ScaleDown routing is now purpose-scoped to the summary adapter. Ordinary Chat and Decisions retain their prior provider policies. The full source remains the classification input and RAW is never rewritten by the summary.

One nullable JSONB column on `wiki_operation_files`, added only by Laravel migration `2026_10_19_000001`, records the owner nonce, source checksum/revision, requested model/prompt version, invocation identity and explicit summary state. A repeated begin cannot authorize inference again; ready descriptions are authoritative over tool arguments. Lost acknowledgments and uncertain submissions defer without automatic replay or an invented reset procedure. Source deletion clears derived summaries across assignments. Content does not enter accounting ledgers, Redis spool or event trace.

### Impact of the indexing extension

Apply the additive migration before starting updated consumers and keep summary settings consistent across PHP and Go. Input/output bounds reject oversized material rather than truncate it; arbitrary summary models and silent fallback are rejected. The existing historical demo-credential migration remains an unchanged production rollout blocker. This work does not authorize deployment, production migration, paid acceptance or replay of the earlier corpus.

The detailed evidence is in the [summary execution plan](../plans/2026-10-19-inbox-direct-indexing-and-summaries.md). The original sections above describe the earlier classification-only patch and remain historical evidence, not claims about this schema-changing extension.

### Extension validation and cleanup

Independent root Makefile-extension verification used private rootless Podman resources, an internal-only network without published ports, synthetic settings and a build-generated zero-byte `.env`. No host `.env`, customer corpus or provider credential was loaded. Laravel applied all 44 canonical migrations to PostgreSQL 18.4 database `testing`, including the existing testing guard on the historical demo migration. Pest preflight confirmed the resolved database, absent `DB_URL` and no cached configuration.

- Full Go module with race detection: passed.
- Serial real-PostgreSQL wiki, usage, completions, chat and orchestrator suites: 1,182 passing test events, including 86 `TestPG` events, no failures or missing-DSN skips. Seven unrelated explicit opt-in companion/PgBouncer tests were skipped and are not counted as passed acceptance.
- All Wiki unit/HTTP Pest: 304 passed, 1,765 assertions. Separate Dispatch suite: 10 passed, 105 assertions, no warnings.
- Complete-feature coverage against original `2e388c2`: Go 294/298 changed instrumented lines (98.66%), PHP 240/264 executable changed lines (90.91%), Dispatch Action/Request 38/38 lines (100%). The unexecuted migration `down()` counts as uncovered. Go intersecting statements are 285/288 (98.96%).
- Pint, Go vet, gofmt and syntax checks on 757 PHP files: passed. Node debug UI/scenario consumer tests passed. Markdown lint, 55 local link targets, 16 shell snippets and `git diff --check` passed.
- Independent quality `# PASS` and focused read-only, response-only security `PASS` cover the unchanged 40-file manifest SHA-256 `3e15ee297270e5f85ad161db05fcec147dd7da63e788d5bd6d873e455336cac8`. Coverage evidence at review hashes to `59de0fe5ae8a0ad6b753a8d864c9affec85ccc89a909ad7b8b09e0895d10613c`.
- Earlier fixture/test failures and the initial 78.19% Go changed-line result were retained as failure evidence and corrected without weakening assertions or coverage. Local reports remain under ignored `tmp/inbox-summary-verification/reports/`, not shared runtime inputs.

Owned runtime containers, network, ten volumes, current/superseded test images and two stopped external Buildah scratch containers were removed. The latter required exact-ID, label/time-verified `podman rm --storage --force` after plain removal rejected their mounted state. No image was forced, no prune/global reset ran, and shared Podman/Herdr services and unrelated work were not stopped. Publication and CI confirmation follow the handoff authorization; no merge or release is implied.

### Publication and CI confirmation

Published hardening commit `aa1b309` and opened [pull request 51](https://github.com/digitalygo/envai-teams/pull/51) against the resolved default `alpha`. Its first CI run passed six checks and reported only `staticcheck QF1001` on the inbox classification predicate. The follow-up `0608ff4` applies De Morgan's law without changing the truth table or short-circuit evaluation.

Before the corrective push, the full isolated verification was repeated with identical passing test counts and coverage. Independent quality `# PASS` and focused security `PASS` cover updated manifest `28a1ea0a1bb44dff5e833ec08b7d718931b8b803449a09eb6ddb30b796fdb67e`; the new coverage report hashes to `40620d98ffbc9b97568367aa23ebb7e94020bcb51301597519c8470aba8d6c59`. Ignored harness tooling also passed independent judgment after adding an actual CLI-level test proving that missing-database skips fail verification. All recreated task resources were removed again before publication.

All seven CI checks now pass on application commit `0608ff4f78f4cec3925e74c793e09f332e6d9cdb`: PHPUnit, Pint, Go race, debug UI/proxy contract, golangci-lint, edge integration and release Python tests. Evidence: [control plane CI](https://github.com/digitalygo/envai-teams/actions/runs/39357445650), [execution plane CI](https://github.com/digitalygo/envai-teams/actions/runs/39357445819) and [release automation CI](https://github.com/digitalygo/envai-teams/actions/runs/39357445820). The final follow-up contains trace documentation only and leaves the reviewed application unchanged. The pull request remains open; no merge, rollout, production migration, live inference or new inbox run is part of this delivery.
