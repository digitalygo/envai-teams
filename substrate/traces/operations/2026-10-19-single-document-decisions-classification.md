---
status: completed
created_at: 2026-10-19
updated_at: 2026-11-02
files_edited:
  - apps/execution-plane/internal/wiki/projection.go
  - apps/execution-plane/internal/wiki/projection_test.go
  - apps/execution-plane/internal/wiki/classifier_projection_test.go
  - apps/execution-plane/internal/orchestrator/wiki_model_context.go
  - apps/execution-plane/internal/orchestrator/wiki_model_context_test.go
  - apps/execution-plane/internal/orchestrator/summary_projection_test.go
  - apps/execution-plane/internal/orchestrator/managed_inbox_projection_test.go
  - substrate/traces/plans/2026-11-02-wiki-text-only-model-context.md
  - apps/execution-plane/internal/wiki/classifier_pages.go
  - apps/execution-plane/internal/wiki/classifier_paging_test.go
  - apps/execution-plane/internal/decisions/provider_choice_validation_test.go
  - substrate/traces/plans/2026-11-01-wiki-category-page-routing.md
  - docs/self-hosting/deployment.md
  - docs/execution-usage-recovery.md
  - docs/envai-aaas-postgres-redis-deployment.md
  - tmp/wiki-recovery-113-20261031/wiki_recovery_113.py
  - tmp/wiki-recovery-113-20261031/test_wiki_recovery_113.py
  - tmp/wiki-recovery-113-20261031/local-check.mk
  - tmp/wiki-recovery-113-20261031/README.md
  - tmp/wiki-recovery-113-20261031/report.json
  - tmp/wiki-recovery-113-20261031/native-terminal-audit.json
  - substrate/traces/plans/2026-10-30-two-hundred-document-incremental-wiki-sync.md
  - tmp/wiki-batch-200-20261030/wiki_batch_200.py
  - tmp/wiki-batch-200-20261030/test_wiki_batch_200.py
  - tmp/wiki-batch-200-20261030/local-check.mk
  - tmp/wiki-batch-200-20261030/README.md
  - tmp/wiki-batch-200-20261030/report.json
  - tmp/wiki-batch-200-20261030/documents.csv
  - tmp/wiki-batch-200-20261030/failures.csv
  - tmp/wiki-batch-200-20261030/native-terminal-audit.json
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
  - apps/execution-plane/internal/wiki/attempts.go
  - apps/execution-plane/internal/wiki/attempts_test.go
  - apps/execution-plane/internal/wiki/cross_runtime_integration_test.go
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
  - apps/execution-plane/internal/orchestrator/managed_inbox.go
  - apps/execution-plane/internal/orchestrator/managed_inbox_test.go
  - apps/execution-plane/internal/orchestrator/managed_inbox_recovery_test.go
  - apps/execution-plane/internal/orchestrator/managed_inbox_retry_test.go
  - substrate/traces/plans/2026-10-30-model-mix-sixty-document-benchmark.md
  - tmp/wiki-load-60-20261030-model-mix/launcher.py
  - tmp/wiki-load-60-20261030-model-mix/test_launcher.py
  - tmp/wiki-load-60-20261030-model-mix/test_run_binding.py
  - tmp/wiki-load-60-20261030-model-mix/test_make_entrypoint.py
  - tmp/wiki-load-60-20261030-model-mix/local-check.mk
  - tmp/wiki-load-60-20261030-model-mix/runtime-baseline.json
  - tmp/wiki-load-60-20261030-model-mix/runtime-update-verification.json
  - tmp/wiki-load-60-20261030-model-mix/native-terminal-audit.json
  - tmp/wiki-load-60-20261030-model-mix/report.md
  - tmp/wiki-load-60-20261030-model-mix/metrics.json
  - tmp/wiki-load-60-20261030-model-mix/timing.json
  - tmp/wiki-load-60-20261030-model-mix/categories.csv
  - tmp/wiki-load-60-20261030-model-mix/documents-detailed.csv
  - tmp/wiki-load-60-20261030-model-mix/model-usage.csv
  - tmp/wiki-load-60-20261030-model-mix/comparison.json
  - tmp/wiki-load-60-20261030-model-mix/assignment-comparison.csv
  - h-sp-manager1:/root/deployments/envai-aaas-alpha/docker-compose.yml
  - h-sp-manager1:/root/INFRA.md
  - substrate/traces/plans/2026-10-26-cheap-model-sixty-document-benchmark.md
  - tmp/wiki-load-60-20261026-cheap-models/launcher.py
  - tmp/wiki-load-60-20261026-cheap-models/test_launcher.py
  - tmp/wiki-load-60-20261026-cheap-models/test_run_binding.py
  - tmp/wiki-load-60-20261026-cheap-models/test_make_entrypoint.py
  - tmp/wiki-load-60-20261026-cheap-models/local-check.mk
  - tmp/wiki-load-60-20261026-cheap-models/report.md
  - tmp/wiki-load-60-20261026-cheap-models/metrics.json
  - tmp/wiki-load-60-20261026-cheap-models/timing.json
  - tmp/wiki-load-60-20261026-cheap-models/documents-detailed.csv
  - tmp/wiki-load-60-20261026-cheap-models/categories.csv
  - tmp/wiki-load-60-20261026-cheap-models/model-usage.csv
  - tmp/wiki-load-60-20261026-cheap-models/comparison.json
  - tmp/wiki-load-60-20261026-cheap-models/assignment-comparison.csv
  - substrate/traces/plans/2026-10-26-ffs-stable-sixty-document-rerun.md
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/launcher.py
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/test_launcher.py
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/resume_uploads.py
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/test_resume_uploads.py
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/local-check.mk
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/report.md
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/metrics.json
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/timing.json
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/documents-detailed.csv
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/categories.csv
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/model-usage.csv
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/comparison.json
  - substrate/traces/plans/2026-10-26-alpha13-sixty-document-benchmark.md
  - tmp/wiki-load-60-20261026-alpha13/launcher.py
  - tmp/wiki-load-60-20261026-alpha13/test_launcher.py
  - tmp/wiki-load-60-20261026-alpha13/resume_uploads.py
  - tmp/wiki-load-60-20261026-alpha13/test_resume_uploads.py
  - tmp/wiki-load-60-20261026-alpha13/local-check.mk
  - tmp/wiki-load-60-20261026-alpha13/report.md
  - tmp/wiki-load-60-20261026-alpha13/metrics.json
  - tmp/wiki-load-60-20261026-alpha13/documents-detailed.csv
  - tmp/wiki-load-60-20261026-alpha13/categories.csv
  - tmp/wiki-load-60-20261026-alpha13/model-usage.csv
  - tmp/wiki-load-60-20261026-alpha13/timing.json
  - tmp/wiki-load-60-20261026-alpha13/comparison-alpha11.json
  - apps/execution-plane/internal/wiki/problem.go
  - apps/execution-plane/internal/wiki/reported_problem_test.go
  - apps/control-plane/app/Http/Resources/v1/Wiki/WikiOperationResource.php
  - apps/control-plane/database/migrations/2026_10_25_000001_add_error_message_to_wiki_operation_files.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Wiki/GetOperationWikiActionTest.php
  - apps/control-plane/tests/Unit/Contracts/OpenApiContractTest.php
  - apps/control-plane/tests/Unit/Wiki/OperationCompletionTest.php
  - apps/control-plane/tests/Unit/Wiki/WebhookDeliveryTest.php
  - packages/contracts/wiki.json
  - packages/contracts/openapi.yaml
  - docs/openapi.yaml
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
  - tmp/wiki-load-60-20261020-direct-inbox/report.md
  - tmp/wiki-load-60-20261020-direct-inbox/report.json
  - tmp/wiki-load-60-20261020-direct-inbox/comparison.json
  - tmp/wiki-load-60-20261020-direct-inbox/documents.csv
  - tmp/wiki-load-60-20261020-direct-inbox/native-terminal-audit.json
  - substrate/traces/plans/2026-10-20-ocr-corpus-and-summary-diagnostics.md
  - tmp/ocr-corpus-verification-20261020/ocr_lifecycle.py
  - tmp/ocr-corpus-verification-20261020/state/manifest.json
  - tmp/ocr-corpus-verification-20261020/state/journal.json
  - tmp/ocr-corpus-verification-20261020/state/report.json
  - tmp/ocr-corpus-verification-20261020/state/analisi-documenti.md
  - tmp/scaledown-classify-probe-20261020/state/
  - substrate/traces/status/2026-10-20-scaledown-live-classify-handoff-workspace-state.md
  - tmp/luna-decisions-probe-20261021/
  - substrate/traces/status/2026-10-21-luna-decisions-comparison-workspace-state.md
  - tmp/decisions-classifier-benchmark-20261021/
  - substrate/traces/status/2026-10-21-five-model-decisions-benchmark-workspace-state.md
  - apps/control-plane/app/Http/Middleware/PreserveWikiRawDescriptionWhitespace.php
  - apps/control-plane/app/Services/Wiki/CatalogService.php
  - apps/control-plane/bootstrap/app.php
  - apps/control-plane/tests/Unit/Wiki/CatalogAndQueueTest.php
  - apps/execution-plane/internal/orchestrator/managed_category_policy_test.go
  - .github/scripts/tests/test_wiki_runtime_configuration.py
  - apps/execution-plane/internal/wiki/classifier_policy_test.go
  - ../swarm/stacks/envai-aaas-alpha/docker-compose.yml
  - tmp/wiki-policy-verification-20261021/
rationale:
  - Apply the user-approved text-only wiki model representation while preserving complete canonical Markdown and source bindings.
  - Implement the approved bounded page-first wiki category selection without semantic backtracking or taxonomy truncation.
  - Execute one approved 200-original incremental upload and native sync on the existing Terra workspace, preserving OCR-unknown dispositions, original hashes and the external billing failure boundary.
  - Replace the managed inbox writer child with three independent tool-free category proposers and an orchestrator-only final category write.
  - Accept at least two valid proposals while preserving exact source delivery, authoritative summaries and no-replay recovery.
  - Let the leader explicitly retry eligible failed slots while preserving valid proposals and report a freely composed failure reason through an owner-only operation field.
  - Measure the separately authorized alpha.13 mixed-proposer sixty-document run, preserving uncertain-upload recovery, exact partial costs and infrastructure-failure boundaries.
  - Repeat the whole corpus in a new workspace after the reported FFS stability change, verifying sixty successful indexed originals, category reuse and complete known-cost traceability without replay.
  - Compare the user's already-deployed cheaper proposers on the same sixty originals and processing order, separating proposer savings, unchanged-leader costs and catalog granularity from unmeasured semantic accuracy.
  - Apply the explicitly approved Terra/DeepSeek/Mistral/Haiku model-only production change, then execute one separately approved full corpus comparison without altering siblings, images, schema or old paid work.
  - Enforce the user-required single-source Decisions boundary independently of legacy scheduling metadata.
  - Checkpoint successful classifications per document and preserve existing uncertain-outcome recovery.
  - Prevent shared multi-document provider context without truncating source content or changing provider routing.
  - Extend singleton classification into ordered per-source indexing with durable dedicated summaries and deterministic existing-category promotion.
  - Record the separately approved live alpha.7 corpus benchmark, observed efficiencies, incomplete outcomes, and non-replay boundary.
  - Independently inspect fresh OCR data and topic overlap while preserving original hashes and distinguishing unavailable historical summary outputs.
  - Complete one authorized manual ScaleDown classify trial with a frozen 67-case plan, bounded spend, and no application or workspace changes.
  - Compare Luna Decisions on identical state and question payloads without prompt tuning or replay of the original paid arm.
  - Extend the frozen comparison to three explicitly requested classifiers and report neutral common-case accuracy without assuming Luna is best.
  - Implement integral source summaries, reusable category guidance and the approved Chat-subagent source assignment while preserving Luna Decisions and immutable paid checkpoints.
supporting_docs:
  - substrate/traces/plans/2026-11-02-wiki-text-only-model-context.md
  - tmp/wiki-text-only-context-20261102/review-package.json
  - tmp/wiki-text-only-context-20261102/delta-coverage.json
  - substrate/traces/plans/2026-11-01-wiki-category-page-routing.md
  - tmp/wiki-category-page-routing-20261101/review-package.json
  - tmp/wiki-category-page-routing-20261101/delta-coverage.json
  - tmp/wiki-recovery-113-20261031/report.json
  - tmp/wiki-recovery-113-20261031/native-terminal-audit.json
  - substrate/traces/plans/2026-10-30-two-hundred-document-incremental-wiki-sync.md
  - tmp/wiki-batch-200-20261030/report.json
  - tmp/wiki-batch-200-20261030/failures.csv
  - tmp/wiki-batch-200-20261030/native-terminal-audit.json
  - substrate/traces/plans/2026-10-30-model-mix-sixty-document-benchmark.md
  - tmp/wiki-load-60-20261030-model-mix/report.md
  - tmp/wiki-load-60-20261030-model-mix/runtime-update-verification.json
  - tmp/wiki-load-60-20261030-model-mix/metrics.json
  - tmp/wiki-load-60-20261030-model-mix/comparison.json
  - substrate/traces/plans/2026-10-26-cheap-model-sixty-document-benchmark.md
  - tmp/wiki-load-60-20261026-cheap-models/report.md
  - tmp/wiki-load-60-20261026-cheap-models/metrics.json
  - tmp/wiki-load-60-20261026-cheap-models/comparison.json
  - tmp/wiki-load-60-20261026-cheap-models/assignment-comparison.csv
  - substrate/traces/plans/2026-10-26-ffs-stable-sixty-document-rerun.md
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/report.md
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/metrics.json
  - tmp/wiki-load-60-20261026-alpha13-ffs-stable/comparison.json
  - substrate/traces/plans/2026-10-26-alpha13-sixty-document-benchmark.md
  - tmp/wiki-load-60-20261026-alpha13/report.md
  - tmp/wiki-load-60-20261026-alpha13/metrics.json
  - substrate/traces/plans/2026-10-25-inbox-category-proposal-team.md
  - substrate/traces/status/2026-10-25-inbox-retry-report-workspace-state.md
  - tmp/inbox-retry-report-verification-20261025/reports/delta-coverage-final.json
  - tmp/inbox-retry-report-verification-20261025/reports/review-manifest.json
  - substrate/traces/research/2026-10-23-alpha11-category-granularity.md
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - docs/contributing/testing.md
  - substrate/traces/plans/2026-10-19-single-document-decisions-classification.md
  - substrate/traces/plans/2026-10-19-inbox-direct-indexing-and-summaries.md
  - docs/wiki.md
  - docs/reference/configuration.md
  - substrate/traces/plans/2026-10-20-ocr-corpus-and-summary-diagnostics.md
  - tmp/scaledown-classify-probe-20261020/README.md
  - tmp/scaledown-classify-probe-20261020/plan.json
  - tmp/scaledown-classify-probe-20261020/preflight/source-freeze.json
  - tmp/luna-decisions-probe-20261021/README.md
  - tmp/luna-decisions-probe-20261021/plan.json
  - tmp/luna-decisions-probe-20261021/preflight/source-freeze.json
  - tmp/luna-decisions-probe-20261021/state/report.json
  - https://openrouter.ai/openai/gpt-6-luna-decisions
  - tmp/decisions-classifier-benchmark-20261021/README.md
  - tmp/decisions-classifier-benchmark-20261021/review-manifest.sha256
  - tmp/decisions-classifier-benchmark-20261021/comparison.json
  - https://openrouter.ai/perplexity/pplx-decider-v1.2
  - https://openrouter.ai/upstage/solar-decide
  - https://openrouter.ai/typesafe/jev-1.14
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md
  - substrate/traces/status/2026-10-21-integral-summaries-and-category-prompts-workspace-state.md
  - ../swarm/substrate/traces/status/2026-10-21-envai-wiki-model-and-summary-policy-workspace-state.md
  - tmp/wiki-policy-verification-20261021/reports/go-hermetic.coverprofile
  - tmp/wiki-policy-verification-20261021/reports/go-postgres.coverprofile
  - tmp/wiki-policy-verification-20261021/reports/pest.clover.xml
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

## Update 2026-10-20: live sixty-document benchmark

### Approved scope and outcome

After the operator reported the new flow deployed, the operator separately confirmed one new workspace, the same sixty original PDFs, fresh paid OCR and one inbox operation without an automatic spend ceiling. Read-only discovery independently matched Envai Teams `2.0.0-alpha.7`, seven healthy runtime containers, the existing native credential and the approved corpus digest `bda1fe9cf51e5dbfa811d72f9d7548fcd24cf0e21f60c2cd170d4051d7c9bab3`.

Workspace `wsp_01M5CEK7562AGZHYRG70CXHKJK` accepted all sixty uploads in 28.083 seconds and completed all sixty conversions. An initial public hCaptcha response paused observation; the operator corrected client access before the single inbox POST. Operation `wop_01M5CF6T261ZK95NFWR5P5XZKG` ran from `10:55:10Z` to `11:37:25Z`, lasting 42 minutes 15 seconds, and terminated `failed`: 48 succeeded, eight failed and four deferred. This completed benchmark observation is not successful full-corpus ingestion.

### Benchmark reasoning and findings

There were 59 paid Decisions evaluations and one deterministic empty-catalog result, with a maximum of one classification attempt per file and no reclassification calls. All sixty results were `new_category`; this corpus did not exercise insertion into an existing category without a team. Sixty dedicated summary invocations completed at the provider. Six outputs failed `summary_output_too_large` and two failed `summary_output_invalid` at application validation, so those eight files never reached managed category creation. Four further files were deferred with `agent_failed`; eight MiMo invocations remain `outcome_unknown`, without a confirmed provider-internal diagnosis.

The new inbox made 426 LLM invocations: 59 Decisions, 60 summaries, 100 orchestrator calls and 207 subagent calls. Its known USD amounts are respectively `0.184239000000`, `0.071730040000`, `0.170296000000` and `0.431339419800`, totaling the native projection `0.857604459800 USD`. Eight inbox invocations and all sixty OCR invocations remain unpriced. Unknown charges are not zero, and no complete monetary total or certified financial saving is available.

### Benchmark impact and comparison boundary

The last old alpha.6 run selected 54 files, succeeded on 51, lasted 62 minutes 11 seconds, made 1,741 LLM calls including 1,419 Decisions evaluations, and reports `5.080386227000 USD` known with six unpriced invocations. Relative to those observed metrics, the new run is 32.06% shorter, makes 75.53% fewer LLM calls and 95.84% fewer Decisions evaluations, with an 83.12% lower known subtotal. Different selected counts and failed outcomes prevent treating this as an equivalent successful-work benchmark.

Across the entire historical sixty-file corpus, the two old inbox operations produced 57 RAWs, took 70 minutes 29 seconds of active inbox time, made 1,793 LLM calls and report `5.992967051200 USD` known with 67 unpriced invocations. The human and release gap between operations is excluded. The earlier manual diagnostic remains separate. The new corpus produced fewer RAWs, 48, and its eight early summary failures also avoid downstream work. Do not attribute all observed time or cost reduction to successful optimization.

The sources and original files are retained. No second inbox, manual OCR retry, provider diagnostic, model substitution, configuration change, deployment, cancellation or data cleanup was submitted to improve the benchmark outcome. Failed summaries and uncertain team outcomes require a separately reviewed correction and new scoped retry consent; do not reset their checkpoints or re-upload originals blindly.

### Benchmark validation and limitations

- Reused the unchanged runner SHA-256 `c418981a1a12d931a0fdf83472006ab44905fa524e6ab1d495b7ea600529d1af`. Root Makefile-extension verification passed all 121 mocked tests with 1,159 of 1,163 executable lines covered, 99.66%; no production application code changed.
- Revalidated all sixty original hashes and membership before submission. Durable intent state, fresh idempotency keys and matching native responses establish one new workspace, sixty accepted uploads and one inbox POST, without client mutation resubmission.
- Native contract-3 metadata matches all sixty source identities, completed conversions, terminal file outcomes and 48 RAW/processed states. A scoped owner/workspace PostgreSQL audit independently confirms classifications, summary checkpoints, per-model consumption and 48 categories with actual `transaction_read_only=on`; summary text was not queried.
- Refreshed the old sixty source scopes and both operation scopes through native GETs, deduplicated by resource identity and aggregated money with exact decimal arithmetic. New per-model known amounts match the operation projection. Timestamps exclude the pre-inbox ingress pause.
- Final public catalog and original-download checks were blocked by HTML hCaptcha and bounded-response rejection. No new-workspace owner-download checksum or complete catalog audit is certified; no alternate origin, storage access or tunnel bypassed that gate.
- At `11:38:46Z`, all 49 emitted webhook events, 48 processed plus one failed terminal, remained pending; 170 observed delivery attempts returned HTTP 429 from the expressly retained historical receiver. No receipt or detached-signature verification is claimed for this run.
- Protected JSON/CSV/Markdown evidence is under ignored `tmp/wiki-load-60-20261020-direct-inbox/`. It must not be exported wholesale: its manifest and submission log contain the receiver capability URL. Credentials and PDF bodies are absent from the sanitized report. No test server or container was started, and bounded local observation commands have terminated.
- Only this audit extension is versioned. Application delta tests and coverage are N/A for the operational observation; the runner coverage above is not presented as a new application gate. No commit or push is included in this benchmark task.

## Update 2026-10-20: independent OCR and topic verification

### Scope and preserved outcomes

The user separately requested fresh Mistral OCR for the same sixty local originals and relocation of successfully transcribed PDF/Markdown pairs into the user-created `verificati/` and `verificati-md/` directories. This is a new local observation, not an export or reconstruction of the earlier production Markdown. The [OCR and diagnostic plan](../plans/2026-10-20-ocr-corpus-and-summary-diagnostics.md) retains the preparation, correction, gate, execution and approval evidence.

All sixty native OCR tool calls completed once, with sixty unique journal attempts and receipts. Forty technically verified pairs were relocated without overwriting. Nineteen outputs retain unresolved image references and one reports 172 nonempty Markdown pages against a 174-page PDF; those twenty originals remain at the source root with their Markdown and private preserved copies. The native wrapper omits image assets and filters pages with empty Markdown, so these reviews do not establish nineteen provider failures or two lost provider pages. Full visual fidelity and provider cost are not certified.

### Topic and summary findings

The private sixty-row inventory identifies recurring subjects, including bankruptcy procedure, school reporting, water/environment and vaccination. This supports broader reusable topic families rather than inferring topic uniqueness from sixty `new_category` choices. It does not establish a unique optimal category count or explain the earlier choices without reviewing the persisted category descriptions. Only 48 categories were actually committed by the earlier benchmark. The extracted corpus includes image-dominated, repetitive/degraded and long documents; confidence and sampled coverage remain explicit.

Exact rejected summary lengths and invalid response bodies were not retained. The Go validator returns only invocation/model provenance with its error, and failed PHP checkpoints contain no description or character count. Six errors establish output above the configured character cap, whose release default is 2000 Unicode code points; two `summary_output_invalid` errors combine tool calls, empty text, invalid UTF-8, NUL and line breaks without a retained subcause. No fresh summary call was used to invent historical output.

### Verification and approval boundary

- Independent root Makefile-extension verification passed 56 synthetic tests with 1,399/1,433 executable statements covered, 97.63%; every module is at least 95%. Quality PASS and focused strict read-only, response-only security PASS cover unchanged 27-file package `32c37af0e7b0fc7a11cbcb92eeae2cb4e22a32bf5257a5e32fa1acf38af774d7`.
- Parent independently reconciled all sixty original PDF hashes, forty accepted destination Markdown hashes, twenty preserved Markdown copies, sixty distinct attempt IDs, receipt path/count binding and no original duplicate or loss. The 40 relocation records preserve original-to-destination paths; historical manifests were not rewritten.
- Six read-only media fact extractions treated Markdown as untrusted data. The initial documentation consolidation failed independent topic/citation checks and was retained privately; sequential fallback corrected only the private report. Parent then verified every row, UTF-8 byte/line count and all 118 literal line citations. Accepted `analisi-documenti.md` SHA-256 is `a8b91f9829a6b7d1ae1149eb785bfa93eed6aa448afe5faaf54e5a1a540b0b81`, mode 0600 under a 0700 state directory.
- Original PDF contents were never rewritten; extracted Markdown was not edited to force acceptance. No production category, inbox operation, model setting or service was changed, and no native OCR submission was replayed. No local test server/container or background observer was started.
- Read-only model-change discovery confirmed canonical and manager compose SHA-256 `c9c41f3fef538bc6dddb971ad03db3d69b3eb864069ce114dd2cac19b4f02a97` and live subagent `xiaomi/mimo-v2.6-pro`. The proposed `openai/gpt-6-luna` Chat replacement, distinct from Decisions, remains pending separate deployment-repository and production consent. The gateway has one replica and stop-first updates; no paid retry or reliability improvement is implied by a proposed model name.
- Private receipts, extracted content and rejected report remain under ignored `tmp/ocr-corpus-verification-20261020/state/`; do not publish them wholesale. Only the plan and audit metadata are versioned. No commit or push is included in this follow-up.

## Update 2026-10-20: ScaleDown classify trial

### Run and outcome

The user authorized one manual run of the frozen `scaledown/classify-1` probe. The root Makefile extension ran once with its explicit live-execution acknowledgment. The helper validated the current 60-record source freeze before sending requests and then completed 67 POST attempts, one per planned case.

The object-state canary returned HTTP 400 and was recorded as a compatibility finding. The helper did not retry it. The distinct text and string canaries both matched their frozen expected choices; the helper selected the text format for the corpus and the `noul` case. All 66 typed outcomes had unique request IDs and reported served model `scaledown/classify-1-20260928` from provider `ScaleDown`.

The run completed, but its overall result is `fail`. Contract validation passed with no contract failures. The semantic gates were 42 of 60 references against a minimum of 54, 2 of 3 novelty cases, and 3 of 4 relevance answers. Billing validation passed with 67 of 70 maximum POSTs, USD 0.07313908 known cost, USD 0.05 reserved for the unpriced object canary, and USD 0.12313908 total exposure. The provider does not enforce the local budget.

The frozen disagreements were:

- `ref-001`: expected `lavoro_sviluppo_economico`, observed `new_category`.
- `ref-002`: expected `sanita_pubblica_servizi_sanitari`, observed `new_category`.
- `ref-003`: expected `immigrazione_frontiere_diritti_civili`, observed `new_category`.
- `ref-006`: expected `giustizia_tribunali_procedure`, observed `new_category`.
- `ref-014`: expected `energia_impianti_industriali`, observed `bilancio_pubblico_fiscalita`.
- `ref-022`: expected `bilancio_pubblico_fiscalita`, observed `politica_estera_difesa`.
- `ref-027`: expected `istituzioni_attivita_legislativa`, observed `new_category`.
- `ref-030`: expected `immigrazione_frontiere_diritti_civili`, observed `new_category`.
- `ref-039`: expected `protezione_civile_sicurezza_nazionale`, observed `controlli_finanziari_vigilanza_antifrode`.
- `ref-040`: expected `controlli_finanziari_vigilanza_antifrode`, observed `new_category`.
- `ref-041`: expected `immigrazione_frontiere_diritti_civili`, observed `new_category`.
- `ref-049` and `ref-050`: expected `acque_reflui_bonifiche`, observed `ecologia_territorio_foreste_fauna`.
- `ref-052`: expected `sanita_pubblica_servizi_sanitari`, observed `medicina_vaccinazioni_ricerca_biomedica`.
- `ref-053`: expected `politica_estera_difesa`, observed `controlli_finanziari_vigilanza_antifrode`.
- `ref-054`: expected `medicina_vaccinazioni_ricerca_biomedica`, observed `sanita_pubblica_servizi_sanitari`.
- `ref-058`: expected `politica_estera_difesa`, observed `new_category`.
- `ref-060`: expected `medicina_vaccinazioni_ricerca_biomedica`, observed `new_category`.
- `novelty-heldout-dogane`: expected `new_category`, observed `controlli_finanziari_vigilanza_antifrode`.
- In `noul-4`, `entry_reflui` was expected to be irrelevant but scored at or above the frozen 0.5 threshold.

No result was retuned or reinterpreted after the run. The probe did not change application code, prompts, defaults, workspace data, OCR inputs, inbox state, or deployment configuration.

### Validation and retained evidence

The exact 46-path package hash matched before and after execution: `748ac57b1cd81b5cc4351f66cdc8d007713c4026fe0807ca89b9f49576606bf0`. The frozen plan hash remained `12acc2a247c789e11aaddedea9385d96099a400a204079b1a47e38b8f29fae67`; the 60-record source-freeze hash remained `b15f29c3caf4fe908fbc0c6c485a817d4f0e743ccec1713db8fedbda51b6eb57`. Exact-decimal totals recomputed from the private journal matched the report.

The complete journal and report remain under `tmp/scaledown-classify-probe-20261020/state/`, with the directory at mode 0700 and its 137 regular files at mode 0600. Captured command output remains in `/tmp/scaledown-probe-live-20261020.pGfwvM` at mode 0600. No raw provider body, header, key, or document content was returned. No application tests or quality and security gates were rerun because the verified 46-path executable package remained unchanged; the inherited review results still apply to that exact package hash.

## Update 2026-10-21: same-request Luna comparison

### Comparison summary

The user explicitly authorized the same requests on `openai/gpt-6-luna-decisions`. One new isolated arm completed all 67 HTTP requests successfully, served as `openai/gpt-6-luna-decisions-20261006` by `OpenAI`, with 67 unique request IDs. No ScaleDown request, OCR, summary, inbox operation, application default, workspace state, deployment or publication was repeated or changed.

| Frozen metric | ScaleDown Classify-1 | GPT-6 Luna Decisions |
| --- | --- | --- |
| Agreement with the 18-family reference | 42/60, 70% | 48/60, 80% |
| `new_category` with the mapped family available | 10/60 | 1/60 |
| Held-out-family novelty | 2/3 | 3/3 |
| Synthetic relevance at threshold 0.5 | 3/4 | 4/4 |
| Contract validation | Pass | Pass |
| Reference adoption threshold of 54/60 | Not met | Not met |

The paired reference outcomes are 37 correct for both, 11 correct only for Luna, 5 correct only for ScaleDown and 7 matching neither reference. Thus Luna gains six net matches and ten percentage points on this specific taxonomy, not uniform superiority on every document. Its sole reference `new_category` is `ref-001`, also selected by ScaleDown. The synthetic wastewater candidate's passport-query relevance is 0 under Luna versus `0.6201526213395444` under ScaleDown. The four synthetic relevance answers are 1, 0, 0, 1, but four cases do not establish calibration or population reliability.

### Technical reasoning and fairness

Only the requested model and necessary provider route differ: Luna uses `only=[openai]`, fallback false; ScaleDown used `only=[scaledown]`, fallback false. All 67 normalized new payloads reproduce the SHA-256 of their original immutable intents, including identical state, questions, source text, criteria, instructions, IDs, order and wire envelope. Luna accepted every canary, including object state; nevertheless all 60 references, three novelty cases and relevance stayed in the original selected text format. No result-based prompt tuning, category relabeling, rescoring, extra case or automatic retry occurred.

The parent independently verified all 60 PDF and Markdown hashes and exact old/new freeze-record equality before inference. New plan SHA-256 is `85fd775b9e063eb099fa63875f5e11a5e5162b7a40712334bdd606c3d2b9668a`; new source freeze is `5759797d0fddd16228d7d0eb331e9585208e9156251a64e312f3f3a9fef40853`. Original plan, freeze, report and 173-file aggregate remain unchanged. The full old-tree digest is `1661324543d76cfc9359de0e1de26190443e4b06abdf2c879ed639b475cf526d` using sorted `sha256sum`-style lines.

### Impact and financial limits

The observed comparison supports retaining the already configured Luna Decisions rather than adopting Classify-1 under this unchanged prompt. It does not prove absolute correctness: the eighteen families are a human reference mapping, some category boundaries overlap, both models miss the predeclared 54/60 threshold, and this is one non-randomized corpus run rather than a reliability or calibration study. Broader prompt, integral-summary and proposed Chat-subagent changes remain separate and unimplemented.

Luna reports known cost USD `0.0603039` for all 67 responses, with no unknown exposure. The original ScaleDown arm reports USD `0.07313908` for 66 completed responses plus one unpriced HTTP 400, whose USD `0.05` reservation is not a confirmed charge. These are observed upstream reported costs, not an all-inclusive price ratio or a general claim that Luna's advertised rate is lower. Both local operational USD 1 limits passed; neither limit is provider-enforced.

### Comparison validation and evidence

- Parent reran the root Makefile extension offline: 160 tests PASS; 2,519/2,692 runtime statements covered, 93.57% line and 92.0054% branch-aware coverage; every runtime module at least 80%. The added verification gate has dedicated 34/34 statement and 18/18 branch coverage, 100%.
- Quality initially failed because the coverage validator lacked mapped tests/measurement. Bounded correction added nine tests and dedicated measurement, without changing runtime or plan behavior. Final quality PASS and focused strict read-only security PASS bind the same 40-file manifest `cb2d3f92c2b6c558acea67307315dd529bddf8f00b204402690cf10076b91542`, unchanged throughout the live check and reconciliation. The README is retained as the frozen pre-run preparation record, not as current trial results.
- An execution-only delegate stopped before any manifest check, key read or network because it tried to apply a nested-orchestrator workflow unavailable to leaf agents. No paid attempt or new state existed. The parent then ran the already reviewed root live-test target once as leader-owned verification; implementation remained delegated. Its nonzero Make exit reflects the completed reference-screen FAIL, not an incomplete transport run or permission to retry.
- Parent independently reconciled all 67 new intent/outcome pairs, exact Decimal costs, unique request IDs, served model/provider, source/format/question metadata and original request-hash parity. The report SHA-256 is `7b3abc5f397cc4a2e1acbdb9cef395b6c519ed87941f2d7ca209e72c1da7bbbb`.
- New `state/` remains 0700 with 137 regular 0600 files; `leader-live.log` is 0600. No raw source, request/error body or credential was persisted in audit records. No server or container was started, and no background task remains. Preserve the completed journal; do not rerun either arm or reset state.
- No executable code changed after the accepted reviews. Audit updates are Markdown-only and receive static checks, not another automatic code/security gate. Application tests are N/A for this comparison delta because application source was not changed.

## Update 2026-10-21: five-model classifier benchmark

### Benchmark result

The user explicitly requested Perplexity Decider V1.2, Upstage Solar Decide and TypeSafe Jev 1.14 on the same benchmark, accepting possible context rejections. All three arms completed all 67 requests with valid typed responses and known costs: 201 new successful requests, no rejected document, no context exclusion and no truncation. Every model therefore has the same 60-reference denominator and an all-five common intersection of 60.

| Model | Reference agreement | Reference `new_category` | Held-out novelty | Relevance | Known reported USD |
| --- | --- | --- | --- | --- | --- |
| Perplexity Decider V1.2 | 55/60, 91.67% | 0 | 2/3 | 4/4 | 0.01235362 |
| TypeSafe Jev 1.14 | 54/60, 90% | 1 | 2/3 | 4/4 | 0.027526212 |
| Upstage Solar Decide | 49/60, 81.67% | 4 | 3/3 | 4/4 | 0.0325081 |
| GPT-6 Luna Decisions | 48/60, 80% | 1 | 3/3 | 4/4 | 0.0603039 |
| ScaleDown Classify-1 | 42/60, 70% | 10 | 2/3 | 3/4 | 0.07313908 plus an unpriced HTTP 400 |

These results do not confirm that Luna is the best classifier in this benchmark. Perplexity has the highest observed agreement, seven net matches and 11.67 percentage points above Luna; Jev is next, six net matches above Luna. Solar differs from Luna by only one reference match and should not be presented as a robust general superiority. The earlier retain-Luna conclusion was limited to the ScaleDown comparison, not a claim about this broader cohort.

Against Luna, Perplexity has 46 references both matching, 9 only Perplexity, 2 only Luna and 3 neither; Jev has 46 both, 8 only Jev, 2 only Luna and 4 neither; Solar has 43 both, 6 only Solar, 5 only Luna and 6 neither. No expected label was changed after observing results.

### Trade-offs and interpretation limits

Perplexity and Jev both miss `novelty-heldout-dogane`: with the mapped customs family removed, both select `lavoro_sviluppo_economico` instead of the frozen expected `new_category`. Luna and Solar pass all three novelty examples. Thus the strongest existing-category agreement does not imply uniformly better novel-family detection. All three new models pass the four synthetic relevance answers; these tiny diagnostic sets do not establish calibration or population reliability.

Perplexity and Jev pass the 54/60 reference screen but fail the novelty screen; Solar and Luna fail the reference screen; ScaleDown fails multiple semantic screens. No model clears the entire predeclared adoption screen. The runs completed successfully as experiments; their overall semantic FAIL flags are observed outcomes, not quality-gate failures or permission to retry.

The reference taxonomy remains a human mapping with overlapping family boundaries, not objective ground truth. This is one frozen non-randomized corpus and five specified model versions, not proof of a worldwide or permanent best classifier. No prompt tuning, category-policy change, relabeling, second sampling pass or default switch was performed.

### Routing, source parity and financial evidence

- Requested routes are exactly `perplexity/pplx-decider-v1.2` via `perplexity`, `upstage/solar-decide` via `upstage`, and `typesafe/jev-1.14` via `typesafe`, each fallback false. Served models are `perplexity/pplx-decider-v1.2-20261016`, `upstage/solar-decide-20260928` and `typesafe/jev-1.14-20261014`, providers `Perplexity`, `Upstage`, `TypeSafe`, 67 unique successful IDs per new arm.
- TypeSafe was authorized solely by the explicit named-model private benchmark request. It was not added to the app's 37-provider trust list. Perplexity and Upstage were already on that list. No production policy, model default, application source, schema, deployment, sibling repository or publication changed.
- Parent verified all 60 complete PDF/Markdown identities for each profile and all 201 normalized payload hashes against original intents before inference. Only model/provider fields differ. All original text, questions, state envelopes, criteria, IDs, ordering, reference labels and thresholds remain identical; non-canary state is text even though all object canaries succeeded.
- All observed inputs fit their providers' contexts. Maximum reported request input tokens are Perplexity 113,213, Solar 111,604 and Jev 111,782, below their 262,144/524,288/262,144 limits. Foreign-model token counts were never used to pre-exclude a document.
- Exact newly reported cost is USD `0.072387932`, zero unknown exposure: Perplexity `0.01235362`, Solar `0.0325081`, Jev `0.027526212`. The operational caps were USD 1/4/1, not expected expenditure or provider-enforced limits. Solar reserved at its non-promotional USD 0.10/M bound; observed cost/input is USD 0.05/M during this run. Perplexity and Jev observed USD 0.02/M and USD 0.042/M respectively. No reserved amount is represented as an actual charge.
- Both old paid trees remain unchanged: ScaleDown 173-file digest `1661324543d76cfc9359de0e1de26190443e4b06abdf2c879ed639b475cf526d`, Luna 179-file digest `1bfd6f1a8c3e20ca249f10c17eae7a21c487c6a0ee96a2ece1aa8f8c2f953c11`, using the exclusions documented in the workspace status. No ScaleDown or Luna request was repeated.

### Independent verification and retained artifacts

The primary fork retained the previous 160 scenarios and added profile/skip/comparison tests. Leader verification reproduced reporting flaws where a plan-binding failure or failed historical pin still allowed ranking. Sequential bounded fallback corrected only comparison identity propagation, closed comparison CLI paths and regression tests. Parent repeated the exact reproductions and confirmed invalid evidence cannot produce verified eligibility, ranking or pairwise claims. Both independent reviews subsequently PASS.

Root deterministic verification passed 204 tests and static audit of 35 Python files. Runtime coverage is 3,259/3,483 statements, 93.57% line and 91.9773% branch-aware, every runtime module at least 80%; dedicated verification-script coverage is 34/34 statements and 18/18 branches, 100%. Quality PASS and focused strict read-only security PASS bind the same 51-file manifest `1fd273167246c730eb38539c62a1ef6395d08c75a113d207a73f3244478665c9`, unchanged throughout preflight, all three live checks and reconciliation. The retained preparation README's 198-test count is a documented historical advisory; current verified evidence is 204 tests.

Parent independently reconciled all 201 intent/outcome pairs, unique IDs/nonces, served provenance, original source/format/question metadata and normalized request hashes, exact Decimal financial totals, all reference choices and the three diagnostics per arm. Every fresh state contains 137 regular 0600 files under 0700. Logs and the generated comparison are 0600. No raw source/request/error body or credential is persisted in audit records. No temporary container/server or background task was started.

- Perplexity report: `tmp/decisions-classifier-benchmark-20261021/state/pplx/report.json`, SHA-256 `0dc6aa0cf499623d1f836b01cd4aee2cca72155c11c68daf3e3a8b6fd42f6a98`.
- Solar report: `tmp/decisions-classifier-benchmark-20261021/state/solar/report.json`, SHA-256 `5557f8e7dc46522e3126fb729d36f9632c0ec6040dbe7c83fad2560a08d38f04`.
- Jev report: `tmp/decisions-classifier-benchmark-20261021/state/jev/report.json`, SHA-256 `039f2b3b746e935b44a19bd5ec884e65d9018662d3188cd4d7ecb6efa507390e`.
- Five-model read-only comparison: `tmp/decisions-classifier-benchmark-20261021/comparison.json`, SHA-256 `9475700f29edbc77a048ec922ca208d714512af4f4bf6116e38efe57dacb9bde`.

The [living diagnostic plan](../plans/2026-10-20-ocr-corpus-and-summary-diagnostics.md) retains exact plan/freeze hashes, authorization, gate history and closure. No executable change followed the accepted reviews. These audit-only additions receive Markdown/link/diff checks, not another automatic code/security gate; application tests and coverage are N/A because application source did not change. Preserve every completed journal and do not rerun or reset an arm implicitly.

## Update 2026-10-21: integral summaries and reusable category policy

### Source changes and approved scope

After reviewing the benchmark trade-offs, the user explicitly retained `openai/gpt-6-luna-decisions` and approved the remaining source changes in both `envai-teams` and `digitalygo/swarm`. Deployment, publication and further paid inference remain excluded.

- Source summaries now default to `wiki-summary-v2`, with neither the 2000-character generation objective nor an application output-character ceiling. `WIKI_SUMMARY_MAX_DESCRIPTION_CHARS` and the Go/PHP bound fields are removed, not replaced by an 8k/20k target.
- Complete valid provider text, paragraph breaks and outer whitespace survive Go generation, worker transitions, PHP checkpoint/hash, RAW create/upsert, catalog index and managed assignment verbatim. Emptiness checks do not rewrite text. UTF-8/NUL, no-tool-call, approved-model/invocation, metering, complete-source checksum/revision, input-byte and existing HTTP/proxy-resource guards remain.
- Fresh checkpoints require the active configured policy. Existing supported v1 ready checkpoints retain stored text/hash/model/version and are reused without inference. Existing submitting, failed and outcome-unknown states are not reset or re-invoked. An old in-flight completion/failure can finalize its exact stored nonce/source/model/version without being relabeled to active v2; wrong supplied bindings still fail.
- Managed inbox naming now describes reusable topics and future inclusion scope rather than copying a document title or incidental place/date/legal-ID/person/event. The classifier prefers the best semantically fitting existing topic, but still permits a genuinely new topic and does not force unrelated content into a nearby category. The catalog remains dynamic, with no hardcoded eighteen-family product taxonomy.
- Server classification and actor/assignment authority remain absolute. The Chat agent cannot override `new_category`, create extra categories or rewrite the prepared RAW summary. Outbox and supervisor prompts are unchanged.
- Canonical Swarm Alpha source now selects Chat subagent `openai/gpt-6-luna` and explicitly sets `scaledown/summarize`/`wiki-summary-v2` for both plane environments. Decisions remains `openai/gpt-6-luna-decisions`; supervisor remains `openai/gpt-6.1-sol`. All three pre-existing alpha.7 application image pins, companion images, secret references, resources, hardening and rollout settings are preserved.

### Integrity correction and compatibility

Full HTTP feature tests exposed that Laravel TrimStrings still removed outer whitespace before the service received a summary. A narrowly scoped API middleware now restores only `complete_source_summary.description`, `create_category_with_raw.entry_description` and `upsert_raw_reference.description` from POST JSON on the exact internal wiki-dispatch path. Existing request authentication, role/tenant/fence/nonce validation and unrelated normalization remain unchanged. Tests verify exact completion text/hash, RAW creation/upsert and index retrieval, and reject model-supplied rewrites; category names/descriptions still normalize.

Existing JSONB checkpoints and TEXT descriptions support the policy without a migration. No new endpoint, schema, dependency, global provider admission or companion-repository change was needed. Legacy failed descriptions and uncertain outcomes were not repaired by reset or paid replay. The existing ready-state model/hash/source checks are retained and the stored summary model is explicitly restricted to `scaledown/summarize`.

### Verification and security closure

Parent independently ran the root Makefile extension against pinned Go 1.26.9, PHP 8.5.11/Pest 4 and PostgreSQL 18.4 in task-labelled local resources. The curated source is read-only in verification, equals the current changed application/config/test bytes, and has identical host/container manifests, SHA-256 `b2e8cc5e7e572887353485004f4976ba2e7e39fddd575dd6a931b33bd576932d`.

- Full hermetic Go module suite passes with race detection, serial package execution and no external credentials. Go vet and gofmt pass. Existing native-file features and prior 37-provider assertions remain intact.
- Serial real-PostgreSQL wiki regressions pass, including legacy ready reuse, terminal/submitting no-replay, in-flight policy transitions and mismatched fresh invocation rejection.
- Pest delta suite passes 42 tests/433 assertions; Pint passes all nine changed PHP files. Dedicated `testing` database, unset `DB_URL`, no cached config and resolved connection identity are verified before destructive fixtures.
- Unioned Go atomic coverage covers 41/41 changed statements. PHP Clover covers 52/57 changed executable lines. Combined delta coverage is 93/98, 94.90%; the summary service is 90.24%, middleware 92.86%, other changed statement groups 100%. Non-instrumented prompt/version literals have explicit wire/config tests; configuration and ordinary docs use static checks rather than invented coverage.
- Initial failures and bounded fixes remain in the living plan: one test capitalization/formatting error, omitted scenario fixtures in the curated snapshot, an incomplete PG fixture, PHP storage-bootstrap setup, test-vendor SELinux context preservation and a missing synthetic dotenv file. No runtime guard or unrelated test was weakened to obtain green. The dotenv fixture is explicitly empty and hash-verified; no real `.env` or secret was read or mounted. Three existing Composer test-class PSR-4 warnings remain non-blocking signals.
- Final independent quality PASS and focused strict read-only security PASS bind the unchanged 27-file code/config/test/harness package `5fab1bc7159ff852dee232a9c5df5d078363d3fd91a63d16146f07aa57d448ac`. Parent-owned audit and ordinary documentation are outside that package. Quality's initial request for explicit EXP applicability/CONTRIBUTING evidence was satisfied without a source change; no relevant wiki-specific EXP applies.

Parent independently validated Swarm configuration with `docker stack config --skip-interpolation` against a temporary sanitized copy and six distinct empty env-file fixtures, all removed afterward. All four plane services resolve the approved summary settings; only the intended model/version changes remain. Current Swarm YAML SHA-256 `8ef57ae109d3348065349b2a0b1c9eb2ee020ca0ebd558f10c5ea61dce1316dc` reconstructs pre-task `c9c41f3fef538bc6dddb971ad03db3d69b3eb864069ce114dd2cac19b4f02a97` after reversing those five setting lines, preserving prior image work exactly.

### Release boundary and cleanup

These are verified local source changes, not a release or production rollout. New application images are required before a later separately authorized deployment of summary policy v2; existing image pins were deliberately not bumped. No commit, push, SSH, live provider request, OCR, inbox run, summary replay or category/catalog mutation occurred during this implementation.

All task containers, networks, volumes and labelled images, including intermediates, were stopped and removed with scoped cleanup. Pre-existing base images and unrelated resources were preserved. Private logs and coverage evidence remain under `tmp/wiki-policy-verification-20261021/`; no background task remains. Current guide Markdown, link targets and diff checks pass. The [living plan](../plans/2026-10-20-ocr-corpus-and-summary-diagnostics.md) retains approval, implementation, correction, gate and closure evidence.

## Update 2026-10-23: live alpha.11 sixty-document benchmark

### Approved execution and recovery

After the separately approved alpha.11 rollout, the user authorized the same sixty original PDFs in one fresh workspace, new paid OCR, one inbox and the retained webhook, without an automatic spend ceiling. The approved name `wiki-load-60-20261022-alpha11` was retained across the date boundary. Workspace `wsp_01M5M0KEPG3XGP9D7KSBYDYX3X` and operation `wop_01M5M2MW385ZW44DRPNGGKQ05J` contain this test only; previous workspaces and checkpoints are unchanged.

All sixty original hashes match corpus digest `bda1fe9cf51e5dbfa811d72f9d7548fcd24cf0e21f60c2cd170d4051d7c9bab3`, with 17,961,862 bytes and 666 manifest pages, now under `test-documenti-envai/verificati-pdf`. The unchanged reviewed runner `c418981a1a12d931a0fdf83472006ab44905fa524e6ab1d495b7ea600529d1af` passed all 121 offline tests before live work.

The initial four-worker upload stopped after sixteen accepted requests and two 180-second transport timeouts; forty-two requests were never submitted. A repeatable-read, read-only native audit found no corresponding upload intents for the two uncertain requests. The user separately approved those two retries with their original idempotency keys, timeout 1200 seconds and serial upload, followed by the untouched forty-two sources. The two retries completed in 95.152713 and 104.798893 seconds. The journal reconciles all forty-four resumed intents to accepted outcomes. Native records verify sixty unique sources and sixty completed single-attempt OCR jobs, not sixty-two OCR calls. The transport cause is not established and no runtime repair was applied.

### Terminal outcome, time and cost

The single inbox selected sixty files and finished `failed`: fifty-nine succeeded and one is `deferred: agent_failed`. All sixty summaries are ready under `wiki-summary-v2`; fifteen exceed 2000 characters and the largest is 17,033 characters. The remaining document is manifest index 5, `wsrc_01M5M1XDGXEGPQJ61JRAZED43S`, with a ready summary and no RAW promotion. Its two native GPT-6 Luna subagent attempts include `outcome_unknown` invocations lasting 120 and 51 seconds, without provider request IDs. Local timeout/deadline behavior is supported, not a confirmed provider-internal diagnosis.

Inbox ran from `09:49:35Z` to `10:16:35Z`, exactly 27 minutes versus the prior 42 minutes 15 seconds. Wall time from workspace submission was 3764.854248 seconds, about 1 hour 2 minutes 45 seconds, including a 1034.858973-second main diagnosis/consent pause and slow uploads. Excluding only that pause gives 2729.995275 seconds; this is not a clean provider-only benchmark duration.

The exact known USD subtotal is `0.796235815000`: classification `0.201370000000`, supervisor `0.194144700000`, subagent `0.329658475000` and summary `0.071062640000`. Sixty OCR invocations and two uncertain subagent invocations are unpriced across sixty-one latest native scopes. The complete monetary total is unavailable; unknown charges are not zero. The known subtotal is lower than the prior `0.857604459800`, but full financial savings are not certified.

### Category reuse and impact

The fewer-team-runs hypothesis is not supported. Classification produced fifty-seven `new_category` and three existing-category assignments, creating fifty-six categories and fifty-nine RAW references. Distinct managed team file runs increased from 52 to 57; subagent attempts from 56 to 58; LLM invocations excluding OCR from 426 to 485. The old run lost eight files before team execution because their summaries failed, whereas this run successfully summarized all sixty. The observed 36.09% shorter inbox duration is not evidence of fewer runs.

The metadata catalog contains fifty-three singleton categories and three categories with two RAWs. Names are mostly reusable topics, but remain granular, including separate bankruptcy filing, hearing-calendar and case-event topics. This does not establish a mandatory taxonomy or semantic incorrectness of every distinction. Fresh OCR and changed acceptance/inbox order after upload recovery also limit causal attribution to prompts alone. The benchmark supports retaining the summary fix while separately diagnosing category granularity/reuse and the remaining managed-agent failure, not silently changing models or rerunning failed work.

### Verification, limitations and retention

Native audits enforced `transaction_read_only=on`, matched all sixty source identities and byte counts, verified one inbox, all summary versions, model aggregates and fifty-nine unique RAW/catalog metadata transitions. Public contract-3 terminal/source metadata reconciles fifty-nine processed and one pending source. Later catalog and original-download verification encountered ingress HTML challenges or response-bound rejection; no alternative origin or tunnel was used, and public catalog/download checksums are not certified. All sixty emitted events remain pending; 181 observed delivery attempts received HTTP 429 from the unchanged historical receiver. No webhook delivery/signature success is claimed.

Protected JSON, CSV, Markdown and journals are under ignored `tmp/wiki-load-60-20261022-alpha11/`. Exact Decimal totals and scope deduplication, sixty CSV rows, original manifest hashes, native single-attempt OCR counts, fifty-seven actual managed file IDs and the forty-four resolved resumed intents were independently reconciled. Output modes are 0600 under 0700. Application tests/delta coverage are N/A because application code and runtime configuration are unchanged; the existing 121-test runner and static documentation checks apply. No second inbox, summary reset, manual model retry, deployment, seed, key rotation or data cleanup was submitted. No temporary server/container was started; observation commands ended and all documents/checkpoints remain retained.

## Update 2026-10-23: macro-topic generation prompt for manual review

### Scope and reasoning

After reviewing the [category-granularity analysis](../research/2026-10-23-alpha11-category-granularity.md), the user requested a local prompt revision toward broad reusable macro-topics, followed by manual review. The existing `managedInboxPrompt` resolves the requirement without a new classifier, tool, schema, taxonomy service or dependency. This small single-writer slice changes only the category-generation literal in `apps/execution-plane/internal/orchestrator/managed_run.go` and its existing provider-message-capture assertions in `managed_category_policy_test.go`.

The revised text asks for coherent subject families spanning related subtopics, procedures and document types, not a leaf tied to a form, subtype, account, event or incidental identifier. Category descriptions positively include related material instead of excluding nearby subtopics solely to reproduce the first document. Bankruptcy procedures, elections and school assessment/accountability illustrate the abstraction level; they are explicitly non-exhaustive examples, not a fixed taxonomy or target count. Generic dumping grounds and forced unrelated groupings remain disallowed. Particulars remain in the immutable RAW and its prepared description, never a reason to rewrite that authoritative summary.

### Preserved boundaries and correction

The classifier, executor, models, authority checks, first/final inbox paragraphs, exact RAW-summary authority sentence, outbox prompt and supervisor prompt are byte-identical to the pre-task baseline. The prompt still honors the server's `new_category`, creates exactly one category plus its first RAW, confirms the assigned path and treats source/catalog content as untrusted data. It does not merge or rename existing categories. Parent review rejected an accidental new prohibition on reading category metadata; the bounded correction removed that restriction and split the policy into readable paragraphs without changing its accepted intent.

The ignored pre-work status record binds baseline `0627a43ce4502b23ce4b00afb12ef8f6ec742a2c` and the pre-existing benchmark/research edits. Those documents were preserved; this update only appends audit evidence to the related operation. No sibling repository, production resource, historical category or checkpoint was modified. A separate automatic security review was not triggered: this is category-policy text with no API, schema, auth, secret, permission, tool or executable-handler change. Exact preservation of the security and data-integrity boundaries was independently checked.

### Independent verification and judgment

Parent ran the root Makefile with Podman, a cached Debian toolchain image and a task-local Go 1.26.10 SDK matching `go.mod`. The curated 420-file snapshot was read-only and matched host manifest SHA-256 `6ddbdfc97cf179c371dba9095db74eaf3fd4b797d608b52369b521a880f8b38c`. Tests ran with networking disabled and no real `.env`, credential or corpus mounted. Toolchain setup first failed because the checksum cache was outside the writable task directory; moving `GOPATH` into that directory fixed setup without disabling online checksum verification. A writer attempted a test command despite its no-test handoff, but it failed at the Compose socket before any test/container; that is not verification evidence.

- Parent `go test -race -count=1 -p 1 -timeout=15m -mod=readonly -covermode=atomic -coverprofile=/reports/orchestrator-gateway.coverprofile -json ./internal/orchestrator ./internal/gateway`: 1,068 tests/subtests pass, zero failures. Nineteen pre-existing integration cases require `TEST_DATABASE_URL` or PgBouncer and remain skipped outside this prompt delta; no test was changed to skip, deleted or weakened.
- Both captured-prompt tests, new-category admission, assigned-category guards and prepared-summary-verbatim regression tests pass. Package statement coverage is 89.4% for orchestrator and 83.6% for gateway. Production delta coverage is N/A: the only production changes are uninstrumented string-literal lines, directly exercised through the actual child-facing system message.
- Affected/upstream package `go vet`, `go mod verify`, `gofmt -l` and `git diff --check` pass. No import or module declaration changed.
- Independent quality judgment returns `PASS` on unchanged source SHA-256 `3c37fa6bdd15d5cef2bc1e4791d922d6197441a26d20c52c912edd3a55c15bab` and test SHA-256 `f0e398242a98ba5426d8ad062943b3c2fd3a56effaa60791ba39f906a55ef47b`. The quality cursor advances to this verified slice. The advisory explicitly separates prompt wiring/content tests from real-model semantic effectiveness.

### Handoff and cleanup

The local diff is ready for the user's manual wording review. No commit, push, release, deployment, live inference, corpus replay or manual provider retry occurred. Existing workspace categories are unchanged and no reduction in real category count is claimed. All task containers auto-removed; the task-local snapshot, SDK/module cache and build cache were deleted after checks, while pre-existing images were preserved. Protected verification reports remain under `tmp/macro-topic-prompt-verification-20261023/reports/`. Static audit Markdown and link checks complete the documentation-only handoff.

## Update 2026-10-25: three-proposer inbox source implementation

### Summary and approved scope

The user approved replacing the managed inbox writer-child loop in both `envai-teams` and `digitalygo/swarm`, explicitly removed the proposed critique round, and then clarified that two valid proposals suffice when one proposer fails. The [completed living plan](../plans/2026-10-25-inbox-category-proposal-team.md) preserves the original prediction, that approved quorum variation, implementation evidence and review corrections. This update supersedes only the previous inbox writer-child behavior; it does not rewrite the historical benchmark outcomes.

For each server-assigned `new_category` file, the leader makes one foreground delegation that starts exactly three independent model calls in parallel. Each proposer receives no tools and returns strict JSON containing only `name` and `description`, using the broad coherent macro-topic and inclusive-description guidance. The leader receives only valid proposals in stable original slot order, chooses or composes the final pair, and alone calls the closed `new_category(name, description)` tool. At least two valid proposals are required; one or zero means no final synthesis or category creation. No failed-slot retry, replacement, model fallback, critique or second round is introduced. Global cancellation, claim loss and invalid source binding remain blocking even after two responses.

### Source, authority and recovery boundaries

At team admission, the runner retrieves one complete canonical OCR Markdown document through `ReadSourceBound`, bound to the ready summary checkpoint's checksum and revision. The same unmodified content is injected directly into the leader and all three proposer message sequences; no model selects excerpts, forwards a summary or truncates the source. Prepared RAW summary text is not exposed to these four model contexts. The server binds the assigned file ID and exact private ready summary into the existing atomic category/RAW-reference service, and application code confirms and promotes RAW afterward. Existing-category indexing remains deterministic without this team; outbox retains its legacy single-child retry/fallback behavior. Classifier, dedicated summary generation, old ready-v1 reuse, ordinary chat teams, public payloads and PHP authorization are unchanged.

A metadata-only `RetryState.InboxAdmitted` map in existing `wiki_operations.retry_state` records operation/file admission after a valid source read and before the first provider call. Applied RAW outcomes are reconciled first; otherwise a stored marker prevents whole-team paid replay after claim recovery, preserving deferred status. Storage read/save failures block inference and an uncertain save never clears the marker. Other files and separately explicit new operations remain independent. Existing SQL strings, schema, grants and migration files are unchanged; no proposal/source conversation is persisted in usage, spool or trace metadata.

### Independent model settings

Root `compose.yaml` and `swarm/stacks/envai-aaas-alpha/docker-compose.yml` now contain three separately editable explicit `openai/gpt-6-luna` values: `WIKI_INBOX_PROPOSER_1_MODEL`, `WIKI_INBOX_PROPOSER_2_MODEL` and `WIKI_INBOX_PROPOSER_3_MODEL`. Blank code-level settings independently inherit the resolved `WIKI_SUBAGENT_MODEL` for compatibility, not another slot. `WIKI_SUPERVISOR_MODEL` remains the leader/outbox supervisor; `WIKI_SUBAGENT_MODEL` remains the outbox child and blank-slot fallback. No new public Team/Agent CRUD or UI is created. Reversing only those three added lines reconstructs each original Compose source exactly, preserving Swarm alpha.12 pins, FFS, secrets, hardening and resources. A new execution image and separately authorized rollout are required before live activation.

A normal successful new-category team path attempts two leader calls and three proposer calls, in addition to the dedicated summary and any Decisions call. Runtime metadata distinguishes requested and canonical served models and individual leader/proposer agent IDs. A failed call may still have unknown charges; no live cost or semantic category-count improvement is claimed by this implementation.

### Verification and review

Parent-owned root-Makefile verification used scoped Podman resources, Go 1.26.10, a curated read-only source snapshot and a dedicated synthetic PostgreSQL `testing` database initialized only through existing Laravel migrations. No real `.env`, corpus or provider credential was mounted. Initial literal/history/outbox-fake-state and omitted scenario-fixture failures were corrected through bounded worker tasks without changing production behavior to satisfy tests.

- Full hermetic Go module race suite passes, repeated after the final opt-in fixture correction. Scoped JSON evidence contains 1,260 passing tests/subtests; 99 affected PostgreSQL tests/subtests pass separately, including summary-source handoff and admission-state persistence. The hermetic scoped run records 118 pre-existing integration/opt-in skips; identity comparison leaves 36 existing normal-chat/PgBouncer/other Redis/database/opt-in cases unexecuted after the separate PG run. No new skip was introduced.
- Ten existing PHP dispatch tests pass with 113 assertions. Twelve Python runtime-configuration tests pass. Full Go vet, gofmt, module verification and diff checks pass. Native root Compose and sanitized Swarm stack validation use a clean environment and six empty secret fixtures, not real secret files.
- Unioned Go atomic profiles cover 221/246 changed intersecting statements, 89.84%, and 323/368 changed instrumented lines, **87.77%**. Prompt/type/configuration/documentation data have no fabricated executable denominator; provider-facing and configuration assertions exercise them.
- Focused security follow-up returns `PASS` for the 23-file source/test/config/helper package `92d87ea73d2f15ebfd74e0892748c5467becdaa957058db8c86bc1b2b4431352`, including the recovery admission guard. Its initial non-replay advisory was independently examined and closed without new schema or API statuses.
- Quality first returned `FAIL` because the opt-in cross-runtime fake expected private summary text in leader metadata. The test-only correction now rejects that exposure and verifies exact prepared summary through a scoped server-side RAW/checkpoint result. Parent reran the full race/static pass. Final quality returns `PASS` for corrected package `0841b8eb24957e9d4d77b0866b7cb46be16c25ce13e9ca938feede46d5df2435`; all production/helper hashes remain identical to the security-reviewed package. An intermediate judgment handoff requested explicit compliance context; supplying the verified DRC/EXP applicability and contributor rules resolved that input gap without a code change.

`TestCrossRuntimeWikiLifecycle` is updated and compiled but not executed because its separate FFS/Laravel HTTP smoke prerequisites were unavailable. The final quality advisory explicitly accepts that bounded integration gap; it is not reported as a passing real-HTTP lifecycle test. The paid sixty-document benchmark and real-model naming effectiveness were not rerun.

### Handoff and cleanup

Current wiki guides and configuration reference document roles, complete-source delivery, minimum-two quorum, per-slot settings and recovery behavior. Protected evidence and exact manifests remain under `tmp/inbox-proposal-team-verification-20261025/reports/`. All task containers, networks, volumes, images, curated source and build contexts were removed; shared images and unrelated work were preserved. A late unrelated Swarm edit raising an all-in-one service memory limit is recorded separately and excluded from this task. Both Git indexes remain unchanged.

The source is ready for manual prompt/model review. No commit, push, release, deployment, live provider call, OCR, corpus replay, secret change or summary reset occurred.

## Update 2026-10-25: leader-directed retries and owner-visible problems

### Summary and technical reasoning

The user approved refining the just-completed team so zero or one valid proposal no longer immediately terminates the leader. The [completed living plan](../plans/2026-10-25-inbox-category-proposal-team.md) records variation V-003, immutable pre-fix source copies, decisions, corrections and independent gates. This follow-up supersedes the no-retry rule in the preceding update without changing its three initial proposers, complete source, no-tool children or two-valid quorum.

The leader now receives valid proposals and safe per-slot status, failure kind, known numeric HTTP status and attempt budget. It may explicitly request eligible failed slots again using the original configured model and identical bound Markdown; valid proposals are retained and never rerun. Existing attempt/time settings bound each slot and the whole team, with a bounded leader loop and a last reporting opportunity. Completed-invalid proposals and definite sub-500 HTTP failures are eligible; unknown 5xx, transport and timeout outcomes are not blindly duplicated. There is still no critique, peer discussion, replacement model or automatic worker replay. The existing durable admission marker is unchanged.

### Authority, reporting and downstream impact

Leader-only report_problem(message) ends the file unsuccessfully with a freely composed factual explanation rather than a fixed offline cause. The message is untrusted model-generated text, not verified provider diagnosis; it is nonblank valid UTF-8, contains no NUL and is at most 2000 Unicode characters. This diagnostic bound does not limit source Markdown or the authoritative prepared summary. Creation still requires two valid proposals and remains a single parent-only atomic write with server-bound file and exact private summary.

A typed report error exposes only managed_inbox_reported_problem to error/usage metadata. The worker reconciles any applied RAW first, then persists the exact reason through claim- and file-fenced DML as a failed assignment. One incremental Laravel schema migration adds nullable wiki_operation_files.error_message plus a PostgreSQL length check. The owner operation GET optionally exposes reported_problems containing file_id/message; other owners, POSTs, shared phase results, terminal webhooks, usage, spool, events and completions never receive that text. Existing technical-error and outbox paths remain unchanged. A future release must apply the additive Laravel migration before consumers and validate normal least-privilege grants; no production migration or release occurred here.

### Independent verification and handoff

Parent-owned root-Makefile Podman checks used a curated read-only snapshot, synthetic testing PostgreSQL and no real credentials, corpus or network egress. Final full Go/race passes 35 packages and 2,498 tests/subtests; scoped race passes 1,291 and actual PostgreSQL race passes 120 without skips. Environment-gated full/scoped skips remain explicit, with the changed PG cases exercised separately. PHP passes 65 tests and 721 assertions, including migration down/up restricted to the disposable testing database, existing-data preservation, Unicode boundaries, owner guards and immutable webhook omission/replay. Seven-file Pint, Go vet/format/module verification, 12 configuration regressions, exact OpenAPI mirrors, structural Markdown/relative-file links and whitespace checks pass.

Unioned atomic profiles cover 286/322 changed instrumented Go lines (88.82%) and 207/229 intersecting statements. Clover covers the Resource 26/26 and new migration 11/11 executable lines. Both mandatory quality judgment and focused security review return PASS for the tested source; the 24-file package identity is 8e1fd89639ed43756117b048d500649667fabf5664d689a965da4e7ef59ad6b4. Two deterministic fixture errors, wrong slot indexing and missing Route binding, were corrected without production workarounds or weaker tests; no runtime flakiness or data race was established.

The full FFS/Laravel HTTP lifecycle smoke and live sixty-document semantic benchmark were not executed; the quality advisory accepts the targeted owner-route/PostgreSQL coverage and retains those limits. All task containers, networks, volumes, images and curated/build inputs were removed, with protected reports and the immutable pre-fix baseline retained under tmp/inbox-retry-report-verification-20261025. Final hashes match the reviewed package, both Git indexes are unchanged, and both sibling Swarm edits are untouched. No commit, push, deploy, live inference, OCR, corpus replay, secret change or summary reset occurred. Local source is ready for review, not active in production.

## Update 2026-10-26: live alpha.13 sixty-document benchmark

### Execution and input integrity

After reporting the alpha.13 deployment, the user explicitly requested repeating the same sixty original PDFs in one new workspace with cost, time, category and reuse tracing. The [completed benchmark plan](../plans/2026-10-26-alpha13-sixty-document-benchmark.md) retains the new-run authorization, original predictions, local runner corrections, mutation journals, native/public evidence and limitations. The active three-component images were independently observed at alpha.13 revision 36489c4 with the user's mixed Kimi K3.1 Pro, Sonnet 5.5 and Gemini 4 Argon proposers, Sol leader, Luna Decisions classifier and ScaleDown summary. No model setting or deployment was changed by the benchmark.

All sixty original hashes match corpus digest bda1fe9cf51e5dbfa811d72f9d7548fcd24cf0e21f60c2cd170d4051d7c9bab3, 17,961,862 bytes and 666 manifest pages. New workspace wsp_01M5TWP8HWHT3DZ1HZDWTS044V retained all sixty originals. The first upload returned HTTP 503 original_storage_unavailable after 61.318 seconds, but a read-only native audit and independent owner GET proved its later accepted source and completed OCR. The client never posted that file again. A separately tested, reviewed continuation adopted that known ID and sent only the 59 never-submitted originals, once each, with the original namespace and same workspace. Exactly sixty client source POSTs and sixty actual OCR provider attempts occurred; 62 background job claims are not 62 OCR calls. Initial storage-error cause remains unknown.

### Terminal outcome and category reuse

Exactly one inbox operation, wop_01M5V1JAV8021PMD168FM4YFQC, started at 02:45:24Z and finished failed at 03:11:38Z. All sixty OCRs completed, but only 37 files reached classification and ready summaries: 29 new-category decisions and eight reuse assignments. The operation has 36 succeeded and 24 deferred files, with one storage_unavailable and 23 transient_failure codes. Twenty-three files have no classification, summary or LLM work in this operation.

The new empty workspace contains 29 created category records, not imported historical categories. Of those, 28 have visible RAW entries; the 29th category has a physical reference for deferred file 37, which remains inbox/pending and is correctly hidden by the public lifecycle gate. There are therefore 37 physical links but only 36 confirmed visible RAWs. The 36 successes comprise 28 new-category files and eight reuse documents across six distinct reused category IDs. Visible occupancy is 22 singleton categories, four with two entries, two with three, and one empty category.

All three proposer slots have 29 completed requests each, with zero explicit slot retries. Completed request metadata does not prove every proposal was syntactically valid; each creation proves only that the minimum-two quorum passed. No owner-visible reported-problem message is recorded. The document that persistently failed the old team at manifest index five now succeeds. The observed current failure is not evidence that any proposer was offline.

### Exact cost, timing and comparison

All 218 operation invocations are completed and priced, with identical native/public projections of USD 18.373616760000. This is one scope projection, never two additive amounts. Sol contributes USD 9.123171500000; Kimi USD 2.757195600000; Sonnet USD 3.696852000000; Gemini USD 2.581948000000; Decisions USD 0.153598500000; summaries USD 0.060851160000. Sixty separate closed upload scopes still contain unpriced OCR calls, so the complete monetary grand total is unavailable, not zero. Exact Decimal addends and 61 deduplicated resource scopes are preserved in the report. The known subtotal is about 23.08 times alpha.11's known subtotal, not a certified ratio of complete invoices.

Inbox wall time is 26m14s. Active upload phases total 907.733 seconds; workspace-intent-to-terminal elapsed time is 6688.987240 seconds, explicitly including a 2798.957824-second diagnostic/helper-verification pause. OCR overlaps acquisition, so provider latency is not summed into wall time. Kimi's median provider latency is 36 seconds versus Sonnet three and Gemini six; these are per-call figures, not whole-file durations. The 26m14s versus prior 27m does not demonstrate faster full ingestion: current indexing confirmed 36 files versus prior 59.

The same 35 files succeeded in both runs use 27 current categories versus 34 previous categories. This is a measured granularity change on a common cohort, not proof of semantic accuracy or a controlled prompt-only improvement; models, call topology and fresh OCR outputs differ.

### Verification, diagnosis and handoff

Parent-owned public verification passed the exact terminal snapshot, all source identities, exhaustive visible catalog, and 36 authorized original PDF downloads with matching hashes and sizes. Native read-only metadata independently matches every original name, byte count and hash. All report CSV counts, category occupancy and exact cost sums were independently recomputed. The application outcome remains failed despite successful verification of those observed facts.

The fake-filesystem task was unhealthy with health-check exit 8 and then exited cleanly without OOM during the failure window. Its replacement started about one second after file 37 was deferred. This is temporal evidence, not request-level causal proof. Available worker code and metadata cannot distinguish whether the other 23 transient deferrals were phase-error cleanup or individual preclassification failures; their root cause remains unknown. No service repair, storage confirmation, source retry, summary reset or second inbox was attempted.

At the 03:52:57Z native snapshot, all 37 webhook events were pending and 154 delivery attempts had received HTTP 429. No webhook delivery/signature success is claimed. The unchanged core retained 121 passing offline tests; the redacting launcher added 24 and the guarded continuation 11, all independently run through the root Makefile. Executable coverage was 235/243 launcher lines and 246/295 continuation lines, with quality and focused security PASS before each live mutation. A receiver-capability logging finding was corrected at the output boundary before inbox submission; neither credentials nor capabilities were printed.

Protected report.md, metrics.json, detailed document/category/model CSVs, timing, common-cohort comparison and native evidence remain under tmp/wiki-load-60-20261026-alpha13. Generated data and documentation have tests/coverage N/A; no application code, schema, runtime setting, credential or prior workspace was changed. No local runner, temporary server or container remains running. Originals, the new workspace and the partial index are retained. The result is ready for review; repair or another paid attempt requires a separate scope.

## Update 2026-10-26: fresh run after FFS stabilization

### Execution and preserved boundaries

The user separately authorized one full fresh sixty-document run after reporting FFS should be stable; duplicate messages were treated as one request. The [completed fresh-run plan](../plans/2026-10-26-ffs-stable-sixty-document-rerun.md) preserves that authorization, immutable predictions, checked runtime evidence, guarded acquisition and independent closure. The previous partial workspace, completed plan and protected reports remain unchanged. This benchmark did not modify production code, services, schema, models, keys or deployment configuration.

Current FFS API/converter task identities were healthy and stable across repeated observations, and an internal read-only health GET returned HTTP 200. The API's four-GiB limit and two-minute/seventy-second health policy were observed; its unchanged alpha.4 image is not evidence that an operational stability fix was absent. Actual workload success, rather than a promised load-stability guarantee, supplies the result below.

Workspace wsp_01M5VKMMW51TDD7AAZGGVKVBBQ received all sixty byte-identical originals, 17,961,862 bytes and 666 pages. Initial source responses at indices one, two and seven returned original_storage_unavailable HTTP 503 but later had accepted native receipts and matching owner GET identities. Those three requests were never repeated. Reviewed continuation batches first-submitted 1, 5 and 53 untouched originals and adopted one already accepted ID each. There were exactly sixty source POSTs and sixty actual OCR attempts. Initial object-storage error cause remains unknown and is not attributed to FFS.

### Successful terminal and category reuse

One inbox operation, wop_01M5VTKMFKQ0QTAMZ6NNRBMZHQ, started 10:03:01Z and completed 10:36:34Z: sixty succeeded, zero failed/deferred/withdrawn and no owner-reported problem. All sixty OCRs, summaries and classifications completed. Sixty physical references are lifecycle-confirmed and visible RAWs, with no partial hidden reference as in the earlier run. Parent owner verification downloaded and hash/size-matched all sixty original PDFs and verified the exhaustive visible catalog; every check passed.

Forty categories were created from zero, with twenty document reuse assignments across thirteen distinct categories. Occupancy is 27 singleton categories, eight with two documents, three with three and two with four, with none empty. The team ran for forty files: eighty leader calls and forty requests per each of Kimi, Sonnet and Gemini, 120 proposal calls total. Grouping by proposal purpose, file ID and AgentID proves zero explicit proposer retries; request completion is not a claim that all individual proposal payloads were syntactically valid. Each creation proves the minimum-two quorum. The first empty-catalog classification needed no provider request, so sixty classifications correspond to 59 Decisions calls. There were sixty summary calls.

### Exact financial and timing evidence

All 319 operation invocations are completed and provider-priced. Parent canonical per-call Decimal aggregation equals both native and public projections: USD 19.769440000000. Sol contributes USD 9.639697000000; Kimi USD 3.062052800000; Sonnet USD 4.021036000000; Gemini USD 2.778504000000; Decisions USD 0.196571800000; summaries USD 0.071578400000. The sixty separate OCR calls remain unpriced with null cost. Thus the complete monetary grand total is unavailable, not zero: 379 actual invocations span 61 distinct latest resource scopes. No tariff estimate or duplicate addition of native/public projections is used.

Inbox wall time is 2013 seconds, 33m33s. Workspace-intent-to-terminal time is 9320.856581 seconds, 2h35m20.856581s, explicitly including upload reconciliation and handoff pauses. Active upload phases total 1214.929 measured seconds; three interbatch gaps total 3939.375967 seconds, with a further 1063.837645 seconds between observed OCR readiness and inbox start. OCR overlaps upload and parallel model latency is not added into wall time. These intervals are not a controlled speed benchmark.

Against alpha.11, created categories decrease 56 to 40, document reuse increases three to twenty and team file-runs decrease 57 to 40. This is measured reuse/granularity, not certified semantic accuracy. Twenty-seven categories still contain one document. On the immediately previous same-model run's 36 successful files, distinct categories instead increase 28 to 30; that non-monotonic result is retained. Fresh OCR outputs and processing order differ, and the earlier alpha.11 model mix differs. The former persistent agent-failed document succeeds again.

### Validation, corrections and handoff

Parent reran 157 offline tests with no skips or weaker assertions: 121 core, 24 launcher and twelve continuation tests. Launcher coverage is 235/243 executable lines and continuation 246/295, with independent quality and security PASS before live use. Quality caught that synthetic tests mocked the actual production workspace pin; a separate unmocked regression fixed that gap before continuation. The fresh executable changes are only identity/path/module/User-Agent rebinding and the fixed new-workspace pin; historical core and prior run files retain baseline hashes.

A malformed native audit query and an overly narrow host assumption were corrected through bounded read-only extraction. Early claims of no price observations and a 259-retry grouping were rejected: canonical terminal pricing is complete for the operation, and slot=inbox is a pipeline label rather than a proposer identity. Parent recomputed the correct 120 file/AgentID groups with one call each. Generated reports distinguish pending execution from pending prices, visible RAWs from unmeasured RAW body hashes, and terminal totals from earlier provisional subtotals.

At the native 11:20:12Z snapshot, all 61 webhook events remain pending and 265 delivery attempts returned HTTP 429. No delivery or signature-verification success is claimed; this does not undo the completed inbox result. Protected report.md, metrics, per-document/category/model CSVs, exact timings and historical comparison remain under tmp/wiki-load-60-20261026-alpha13-ffs-stable. Generated data and Markdown have executable tests/coverage N/A; static checks and source/collateral hashes close the handoff. Originals, the new workspace and previous workspaces are retained. No further provider call, retry, repair or deployment follows this benchmark.

## Update 2026-10-26: cheaper proposer comparison on the complete corpus

### Fresh finite workflow and runtime settings

The user separately authorized one new sixty-document workflow after changing the proposer models in production, requesting the same metrics and an assessment of quality versus savings. The [cheap-model benchmark plan](../plans/2026-10-26-cheap-model-sixty-document-benchmark.md) retains exact scope, preparation and source gates, live observations and comparison limits. All earlier workspaces, journals, reports and completed plans remain unchanged.

Read-only configuration observation confirms proposer slots minimax/minimax-m3.1-flash, deepseek/deepseek-v4.1-flash-1017 and xiaomi/mimo-v2.6-pro. Sol remains the leader, Luna Decisions the classifier and ScaleDown the summary model; the test does not override any production setting. Release remains alpha.13 revision 36489c4.

One incidental preflight GET /readyz used a five-second bound before its contract was inspected. It timed out; later deployed-code inspection revealed unique zero-byte storage PUT/DELETE with best-effort cleanup. No additional readiness call or cleanup was made and possible orphan state is unconfirmed. The first probe cannot be represented as strictly read-only. Normal user-authorized admission and sixty successful conversions subsequently provide actual functional evidence, without bypassing ownership, durable intent or recovery safeguards.

### Functional outcome and complete traceability

New workspace wsp_01M5W95XB35JC41HWC2FRPZ32P accepted all sixty source requests at first HTTP 202, without 503, duplicate upload or continuation. Sixty actual OCR attempts completed all 666 pages over the same 17,961,862 original bytes. One inbox wop_01M5WAB4D1E3P8WYPP5YP17QXT started 14:37:59Z and completed 15:06:19Z with sixty succeeded, no failed/deferred files and no owner-reported problems. All sixty summaries and classifications completed, and sixty physical references are lifecycle-confirmed visible RAWs. Parent owner verification downloaded all sixty originals with matching SHA-256 and size and verified the entire visible catalog; every terminal/source/catalog/download check passed.

The empty workspace gained 48 categories, twelve document reuse assignments across eight categories and no empty category. Occupancy is forty categories with one document, four with two and four with three. There were 48 team file-runs and 96 leader calls; 144 proposal requests, 48 per actual cheap model, form 144 distinct file/AgentID groups with one request each and zero explicit retries. Sixty classifications require 59 provider calls because of the existing empty-catalog shortcut; sixty summaries complete 359 operation invocations. Request completion is not a claim that every proposal payload was valid; each creation establishes minimum-two quorum.

### Exact savings, unchanged-leader cost and timing

All 359 operation invocations are completed with provider-reported canonical costs. Parent per-call Decimal sum, native ledger projection and owner GET agree on USD 12.921406881000; they describe one scope and are never added together. MiniMax costs USD 0.231849795000, DeepSeek USD 0.148819892000 and MiMo USD 0.688470474000, totaling USD 1.069140161000 for proposers. Sol costs USD 11.574148000000, Decisions USD 0.204614200000 and summaries USD 0.073504520000. Sixty separate OCR calls remain unpriced with null amounts, so the complete monetary grand total is unknown, not zero; 419 actual calls span 61 distinct latest resources.

Against the successful premium baseline's known USD 19.769440000000, inbox saving is USD 6.848033119000, 34.6394896315%. Proposer-only cost decreases 89.1585448448% from USD 9.861592800000, but unchanged Sol now represents 89.5734350492% of current known spending. Eight additional category/team files require sixteen extra leader calls under the fixed two-call workflow; input/output differences also affect cost. No rate estimate or extra paid judge is used.

Native inbox wall time is 1700 seconds, 28m20s, versus prior 2013 seconds, an observed 313-second reduction. Workspace-intent-to-terminal is 2919.871983 seconds, 48m39.871983s, including a 217.595154-second OCR-ready-to-inbox-start gap, but excluding preparation begun 13:05:00Z before workspace creation. Upload active duration is 418.464 seconds and command wall duration 419.158 seconds. No long upload reconciliation pause occurred this run, so its full elapsed time is not a controlled comparison to the prior 2h35 supervised run. Provider latency remains separate from elapsed wall time.

### Catalog comparison and bounded quality judgment

All sixty original names, original SHA-256 values and actual processing positions match the premium run. Full converted OCR-text checksums are unavailable, so identical originals/order do not prove identical fresh OCR inputs. Only the three configured proposer assignments changed; the single-run comparison is informative but does not establish absolute semantic accuracy or pure model causality.

The cheap catalog is coherent and usable by metadata review, but more fragmented: 48 versus forty categories, twelve versus twenty reuse assignments, and forty versus 27 singletons. Several titles narrow reusable scope to their seed institution or industry, such as DOE Contractor Security and Compliance versus Contractor Facility and Personnel Security Compliance, Department of Justice Oversight and Delegated Authorities versus Government Agency Organization and Internal Oversight, and Broadcasting and Audiovisual Technology Careers versus Career Exploration and Occupational Information. Some separations are reasonable taxonomies: bankruptcy statistics versus case administration is coherent, not automatically worse. The career pair now splits between Broadcasting and Audiovisual Technology Careers and Regional Economic Development; without document-body review neither assignment set is gold. Food-service and public-health descriptions remain coherent. Aquatic Vegetation is a rename of an already separate premium category, not a new split from Natural Resources.

Positive document coassignment pairs change from 29 to sixteen: twelve are retained, seventeen prior pairs split and four new pairs merge. These measure partition differences, not semantic true/false positives or accuracy. Fewer categories, singleton counts and name changes alone cannot certify quality. All 48 names/descriptions and the sixty matched assignments remain available for manual review.

### Verification, limits and handoff

Parent root-Makefile checks pass 151 tests: 121 unchanged core, 24 strengthened launcher, four unmocked binding and two inert Make entrypoint tests. Launcher coverage is 235/243 executable lines and 27/30 branches; independent quality and focused security PASS precede live use. An incorrect initial test recipe and gaps in actual Make allowlist, isolated module and captured User-Agent assertions were corrected without production workarounds, skipped tests or weaker expectations. The fresh launcher changes only run/path/namespace, isolated module and User-Agent; no application code, API, schema, credential, deployment or production model was modified.

At the native 15:12:13Z snapshot, 61 webhook events remain pending and 214 delivery attempts returned HTTP 429; no delivery/signature success is claimed. Protected reports, exact timing, per-document/category/model CSVs and premium/cheap assignment comparison remain under tmp/wiki-load-60-20261026-cheap-models. Generated reports have executable tests/coverage N/A and static checks at closure. All original inputs and prior artifacts are retained. No second operation, provider trial, repair or publication follows this finite benchmark.

## Update 2026-10-30: approved model rollout and full Terra-mix benchmark

### Scope, production consent and adoption

The user requested another model-mix test, explicitly returned the clean checkout from beta to default alpha, then clarified that the local Swarm Compose had to be applied before testing. Alpha is synchronized at 56f41fdb. The [model-mix plan](../plans/2026-10-30-model-mix-sixty-document-benchmark.md) preserves the initial baseline, scope variation, separate approvals and outcome evidence. No commit, push or image release was requested or performed.

Direct operator comparison established exact byte equality outside four model values between the manager Compose and the user's edited local source. Separate yes consents covered the displayed backup/copy/chmod commands, exact deletion of the oldest conforming backup, the four-field execution-only service update, and the finite paid sixty-source/one-inbox workflow. No target SSH, API action or operational verification was delegated; subsequent subagent work was limited to local non-operational code/catalog advice.

Manager Compose and local source now match SHA bc0eab4572f3b2cfd5d312612c71324b587bdcc92db16d9a97041cbe9164233e, root:root mode 0600 remotely. Verified immediate recovery source is adjacent cp -a snapshot docker-compose.yml.bak-20261030T165912Z at SHA 1c83c3a407a2bfae6d58ccbc4800916a45605f0269159ddd2751a76f9da12fb2. Only docker-compose.yml.bak-20261025T232954Z was removed under its separate exact-path consent; three newest backups remain. Rollback is not automatic permission.

At 17:11:44Z, native READ ONLY aggregate checks found no queued/reserved jobs, active wiki operations, conversions, turns or provider invocations. The exact approved docker service update --detach=true with four --env-add entries completed at 17:16:07Z. New execution task eo61jdvki51res7139enlrywz runs on verified worker-4 with the unchanged alpha.13 digest/revision, user 100:101, read-only root and cap-drop ALL. Actual service/container settings are openai/gpt-6.1-terra leader and deepseek/deepseek-v4.1-flash-1017, mistralai/mistral-large-4-0 and anthropic/claude-haiku-5.5 proposers. Internal health returned 200, Docker health is healthy, restart/OOM counts are zero and bounded startup logs have no critical markers. All eight sibling specs/versions/tasks and every non-model execution setting match the pre-update fingerprints. No full-stack redeploy, model sync, migration, grant, secret or image change occurred. Target INFRA is maintained with the actual configuration, placement and recovery boundaries.

### Complete corpus outcome

Fresh workspace wsp_01M66XSNXWMV1562F4REW7AXN4 accepted sixty first HTTP-202 source POSTs over the same original 17,961,862 bytes. Sixty OCR attempts completed 666 pages. One operation wop_01M66Y60WZPMJ6FEZ6GKD32Y52 started 17:37:08Z and completed 18:08:08Z: sixty succeeded, zero failed/deferred and no owner-reported problem. Sixty summaries are ready with matching description checksums, sixty classifications completed and all sixty physical references are lifecycle-confirmed visible RAWs. Direct owner verification passed the exhaustive catalog and every original download's SHA-256 and size.

The new empty workspace has 48 categories and twelve document reuse assignments across nine categories, with 39 singletons, six categories with two files and three with three, no empty categories. There are 48 team file-runs, 96 Terra calls, 144 proposal calls at 48 per slot, 59 Decisions calls and sixty ScaleDown calls. Proposal-purpose/file/AgentID grouping gives 144 one-request groups and zero explicit reruns. Request completion is not proof that every individual proposal payload was valid; each category creation establishes minimum-two quorum.

One observation GET failed with transport_error. Only same-origin read-only observation was resumed; the server continued, and no source, operation, OCR or inference mutation was repeated. Execution and FFS tasks retain their expected healthy identities after the workload.

### Financial, time and catalog comparison

All 359 operation calls completed with provider-reported canonical price. Direct per-call Decimal sum equals native and public projections, never added together: USD 7.948298698000. Components are Terra USD 5.193909500000, DeepSeek USD 0.274698618000, Mistral Large USD 1.275079400000, Haiku USD 0.933882000000, Decisions USD 0.197752900000 and ScaleDown USD 0.072976280000. Sixty separate OCR calls remain unpriced with null amounts, so 419 actual invocations across 61 latest resource scopes do not yield a complete monetary grand total.

Known inbox savings are 38.4873584494% versus cheap USD 12.921406881000 and 59.7950235414% versus premium USD 19.769440000000. At the same 96-call count, Terra's observed cost is 55.1249085462% below cheap Sol's USD 11.574148000000, while the three proposers together cost more, USD 2.483660018000 versus USD 1.069140161000. Terra still represents 65.3461790673% of current known cost. These are observed components, not an isolated perfect token-matched rate or quality experiment.

Inbox duration is 1860 seconds, 31 minutes, versus cheap 1700 and premium 2013 seconds. Workspace intent to terminal is 2265.196037 seconds, 37m45.196037s, excluding preparation and deployment. Active upload took 93.466 seconds; observed OCR readiness to inbox start was 40.472795 seconds. Per-call latency sums are not wall time, and prior full supervised elapsed times include different pauses.

All sixty original hashes and processing positions match both baselines. READ ONLY source-checksum comparison finds 39 byte-identical converted Markdown sources versus cheap and 38 versus premium; remaining byte differences and single-run variability limit causal attribution. Current positive coassignment pairs total fifteen: versus cheap sixteen, nine retained/seven split/six new; versus premium 29, fourteen retained/fifteen split/one new. These are partition differences, not semantic true/false positives or accuracy labels.

Local metadata review finds a coherent, mainly lateral catalog versus cheap, with some more reusable names: the DOE-specific contractor category becomes Contractor Security and Classified Access Compliance, Justice-specific oversight becomes Inspector General Oversight and Investigations, and Elections explicitly admits results. Bankruptcy statistics and case administration are combined again. More specific sectoral categories and new immunization/theme splits remain. No user-document body or gold label was evaluated; same counts do not establish equivalent taxonomy or improved semantic quality.

### Verification and retained evidence

The fresh identity-only helper and corresponding assertions pass 151 operator-run offline tests, 235/243 executable launcher lines and 27/30 branches, with matching local advisory quality/security PASS before use. No production code or application schema changed. Generated JSON/CSV/report data have executable tests/coverage N/A, with independent structural, exact-sum, partition, link, mode and collateral checks at closure. Complete operational SSH/API work and target verification were performed by the operator directly.

The terminal webhook snapshot retains 61 pending events and 201 HTTP-429 delivery attempts; delivery/signature success is not claimed. Protected deployment, canonical audit, metrics, timings, category/document/model CSVs, both-baseline assignment comparison and report remain under tmp/wiki-load-60-20261030-model-mix. Old workspaces, originals and paid checkpoints remain intact, and the approved new runtime mix stays active. No second run, rollback, probe, repair or publication follows the completed scope.

## Update 2026-10-31: incremental 200-document run blocked by provider billing

### Scope and original preservation

The user requested 200 new originals from non-verificati, explicitly chose the same workspace, then separately approved retaining two unknown OCRs plus one rejected upload while processing only the 197 confirmed successes. The [incremental plan](../plans/2026-10-30-two-hundred-document-incremental-wiki-sync.md) preserves initial predictions, corrections, approvals, accepted native-contract adaptation, exact tool hashes and the unresolved outcome. Alpha fast-forwarded to 62f78b1 without losing prior trace edits; no application, schema, model, image or infrastructure change was made.

One frozen cohort contains 200 unique PDFs, 90,566,269 bytes. Exactly 200 serial source POSTs produced 199 accepted uploads and one source_mime_mismatch validation rejection, with no reinvocation. Native OCR completed 197 sources and 1388 pages; two jobs remain outcome_unknown, with no lease or scheduled recovery. Their public source labels remain running and must not be converted into false failed/completed evidence. The explicit subset approval permits retaining them, not repeating their OCR.

All 197 confirmed originals were moved no-clobber into verificati-pdf, preserving local inode/hash evidence; the three exceptions stay unchanged in non-verificati. Parent independent post-move and post-terminal checks rehash all 200 cohort locations plus the prior 60 originals. Counts are 835 non-verified PDFs, 257 verified PDFs and 60 untouched verified Markdown files. Verified locally means successful OCR, not completed wiki indexing; later sync deferrals do not move originals back.

Public original downloads are intentionally RAW-only, so the original helper's pre-sync download assumption was corrected before live moves: fresh owner/workspace-scoped accepted-upload SHA/length/revision metadata establishes confirmed upload identity before relocation, and actual owner-API downloads verify newly indexed RAW originals after sync. The source and accepted intent hashes match frozen inputs, and native upload acceptance already follows S3 hash verification. No public body-access rule or server state was bypassed or changed.

### Terminal sync and billing blocker

The only sync is wop_01M67TNH2T3E0EH8W8MTT4W2JH on wsp_01M66XSNXWMV1562F4REW7AXN4. Fresh native scope proved exactly 197 eligible inbox IDs, 60 previous RAW IDs, two excluded uploaded unknowns and no outbox or other pending operation. It ran from 01:54:57Z to 02:25:51Z on October 31, 1854 seconds, and ended failed: 84 succeeded and 113 deferred with wiki_orchestrator_unavailable. Outbox was skipped_empty with zero selected files.

The canonical failure is invocation ainv_01M67WDFJ3SF1G0BD60THRBZ8W, provider openrouter, requested openai/gpt-6.1-terra, managed_inbox_leader, failed http_402 at 02:25:29Z. Its source is ordinal 85, 7VDYUYI25N4D4JRD7SKH4HJVX7GYRRFJ.pdf; the following 112 were deferred before classification. This is a billing/payment eligibility rejection, not 113 semantic classification errors. The retained runtime ledger does not expose whether the cause is account balance, reservation size or a key limit. The execution container remains healthy with zero restarts/OOM and the approved model mix.

The wiki now contains 144 RAWs, preserving the old 60 plus 84 new. Categories are 97 total, 48 old plus 49 created. Among the 84 newly indexed sources, 35 reuse assignments span 25 categories: 23 documents reuse old categories and 12 reuse categories created earlier in this batch. There were 85 classifications and summaries and 50 team attempts; completed proposer requests do not imply that every returned proposal was semantically valid. Partial execution is not evidence of overall 200-document accuracy.

### Costs, verification and recovery boundary

Known current-batch cost is exactly USD 6.797690922000, reconciled by Decimal from latest canonical observations against the owner projection. Components are Terra 4.192480250000, DeepSeek 0.423046132000, Mistral Large 1.157745400000, Haiku 0.640528700000, Decisions 0.300886800000 and ScaleDown 0.083003640000. The sync has 420 invocations, 419 completed and one failed; 199 separate OCR invocations have 197 completed and two unknown. All 199 OCR calls plus the failed Terra call remain unpriced, so no complete monetary grand total or fabricated zero is claimed. Previous run expenditure is not added.

Owner verification remains failed, correctly: expected RAW 257 versus actual 144. All 84 downloadable new RAW originals pass SHA/size checks; 113 still-INBOX sources respect the native source_unavailable download boundary. The exception CSV has 116 rows, explicitly separating the two unknown OCRs, one upload rejection and 113 sync deferrals. Protected report.json, documents.csv, failures.csv and native-terminal-audit.json remain under tmp/wiki-batch-200-20261030. At the terminal snapshot 85 webhook events remain pending with 286 HTTP-429 attempts; delivery/signature success is not claimed.

Delegated helper implementation and bounded corrections pass parent root-Make 121 core plus 73 toolkit tests, with 66/66 native-receipt lines and 4/4 final freshness guard lines covered, 89.04% whole-module executable statements and final independent quality/security PASS before moves/sync. No test was skipped or weakened. Documentation/data outputs have executable tests/coverage N/A and receive exact sums/counts, location hashes, mode, Markdown/link and diff checks. The additional optional Markdown/model/category export could not be generated because the documentation fallback returned OpenRouter credits HTTP 402 while the primary remains unavailable under the session routing rule; no unrelated agent role was used as a bypass.

The run remains blocked on the 113 residual sources. No second sync, re-upload, OCR retry, model fallback, credit/top-up, key change, runtime restart, server repair, terminal-state reset, original deletion or publication was performed. Provider billing eligibility must be resolved before a separately authorized residual-only recovery; preserve the existing paid checkpoints and both unknown OCR dispositions.

## Update 2026-10-31: residual recovery reaches a new backend error

### Approval and bounded execution

After reporting an OpenRouter top-up, the user explicitly authorized the 113-source residual recovery, confirmed resumption after a connectivity interruption, and switched the implementation member from C to B. Native preflight proved exactly 113 eligible inbox IDs, 144 RAW IDs, two excluded uploaded unknowns, 97 categories and no active or foreign pending work. Prior source uploads, OCR, local moves and the terminal failed operation were not repeated or reset.

A separately tracked adapter in tmp/wiki-recovery-113-20261031 reuses the pinned reviewed client, operation-normalization and private-write helpers. Parent independently read all source/tests and ran root Make: 121 core plus 73 unchanged prior-helper plus 25 recovery tests, all PASS, with 644/696 executable statements covered and 90% branch-aware coverage. Independent quality and focused security PASS precede the one new POST. Runner SHA is e79091aa3c62e69d875814f306e6c04add0fefc8b9193c0f024d74103b92a9b3; tests bfffda793debfbe63d81013a1898a16ca24a40adabb6e1171859831038208c1d. No application, schema, model or infrastructure code changed. The [living plan](../plans/2026-10-30-two-hundred-document-incremental-wiki-sync.md) records scope proof, routing, gates and the interruption boundary.

### Verified partial result and distinct blocker

Fresh operation wop_01M69WTP4Q1SW4CJEZNWT0BHEN ran from 21:11:12Z to 21:28:15Z, 1023 seconds, and ended failed with 42 succeeded and 71 deferred internal_error. The first affected source is ordinal 43, AutoCad_Simple.pdf, wsrc_01M67DMDFWGN4ZV9BBYA27R6N2, a one-page 3015-byte original. Its classification, summary, three proposer calls and two Terra calls completed before the backend error. The subsequent 70 sources were deferred before classification. Bounded metadata/log checks do not establish the underlying technical cause.

All 201 provider invocations in this recovery completed and are priced; no new HTTP 402 or provider-failure row is present. Thus the observed blocker is distinct from the previous billing rejection. There are 22 new categories and 20 reuse assignments among the 42 newly indexed sources, yielding 119 total categories and 186 RAWs. Prior 144 RAW references and all 97 pre-recovery category IDs remain preserved. Across the original new batch, 126 of 197 OCR-successful sources are indexed and 71 remain in inbox. Unknown OCRs and the rejected upload remain excluded, with all local originals and verified Markdown unchanged.

### Financial and preservation evidence

Known recovery cost is exactly USD 7.821879098000, native canonical and public projections equal. Components are Terra 5.181319250000, DeepSeek 0.436497448000, Mistral Large 1.043081900000, Haiku 0.790095700000, Decisions 0.284654800000 and ScaleDown 0.086230000000. Combined known cost with the first sync is USD 14.619570020000, not including the earlier sixty-document comparison. Old OCR and the failed first-run observation remain unpriced; no complete grand total is asserted.

Owner verification correctly fails all-113 completion while verifying every 42 new downloadable RAW originals by hash and the exact partial catalog. Parent rehashed all 260 local original locations and verified previous paid-state/report/manifest/audit hashes unchanged. Private recovery report.json, state.json and native-terminal-audit.json remain under tmp/wiki-recovery-113-20261031. The webhook snapshot has 43 pending events and 149 HTTP-429 attempts. Generated outputs and Markdown changes have executable tests/coverage N/A with structural, link, exact-amount, count, mode and collateral checks.

No second recovery sync, source re-upload, OCR retry, original move, backend repair, model fallback or terminal-state edit was performed. The remaining 71 sources require a bounded diagnosis of internal_error and an explicitly scoped follow-up, not another credit top-up assumed from the earlier failure or blind repetition of paid work.

## Update 2026-11-01: narrow catalog-read permission repair

### Proven cause and change boundary

The user authorized diagnosis and correction before further paid work. Native file-attempt metadata proves the leader returned managed_inbox_reported_problem for AutoCad_Simple.pdf, not a category-creation request. Queue.SetFileReportedProblem's NOT EXISTS guard reads wiki_category_entries.workspace_id, type and target_id. The actual Go runtime role had no SELECT on any of them; UPDATE/SELECT on wiki_operation_files.error_message was already present. An actual-role read-only probe reproduced SQLSTATE 42501. The permission error propagated to the worker's phase-abort path and deferred the remaining sources as internal_error.

No application logic, prompt, schema structure, image or model patch was needed. A proposed restricted-role regression delegation was declined by the backend member without edits; no new local regression is claimed. The task proceeds as an infrastructure permission repair, not as direct implementation of the declined code task. Minimal canonical deployment and usage documentation now includes only the required column-level grant, with broader read/write denial checks. Executable tests/coverage are N/A for these documentation/ACL changes; Markdownlint and diff checks pass, and live permission probes provide the operational verification.

### Explicit grant and independent verification

After separate exact-command `y` consent, the operator committed only SELECT(workspace_id,type,target_id) on public.wiki_category_entries for envai_aaas_go_alpha, in envai_aaas_alpha on h-sp-db1. The transaction had a 2-second lock timeout. Post-checks confirm the three reads are granted while table-wide SELECT, description SELECT, catalog INSERT/UPDATE/DELETE and schema CREATE remain denied. SET LOCAL ROLE and the same scoped guard succeed in BEGIN READ ONLY. The full UPDATE passes EXPLAIN without ANALYZE, with no row write; the verification transaction rolls back.

No service restarted, no deployment/migration ran, and no document, paid checkpoint, operation terminal or account setting changed. Manager INFRA.md is maintained with the durable grant and verification boundary. Current source counts remain 186 RAWs, 71 eligible inbox, no outbox or active operation, and two retained unknown OCR jobs without recovery leases or retries. The business-flow retry is separate from the grant consent and has not been submitted at this checkpoint.

## Update 2026-11-01: linear category-page routing

### Summary of page-routing changes

The approved classifier now keeps its flat category-plus-new choice through
254 categories and routes larger complete catalogs through deterministic pages
of at most 255 categories. The first decision chooses a page or authoritative
`new_category`; one optional second decision selects only within that page.
A singleton maps directly. No other option, semantic backtracking, model change,
new retry policy, or paid source replay is added. The shared Decisions request
validator now rejects more than 255 choices before HTTP.

### Technical reasoning for page routing

The former builder exceeded the provider limit with 255 categories plus its
reserved new-category option. The user accepted position/routing risk and
rejected a semantic recovery loop: all categories must remain visible at the
root, and a valid routing decision is trusted. Full source, unchanged catalog
order and metadata, input-byte limits and closed responses are preserved.
Each invoked hop receives independent usage and cost observations; the decisive
hop supplies the persisted classification invocation ID. Excessive root page
choices fail locally rather than dropping categories or adding another level.
Existing provider and standard-library primitives resolve the requirement;
no dependency, API, schema, proposer-team or QUERY-batching change is needed.

### Page-routing impact assessment

Only the five Go source/test files and two wiki documentation files belong to
the reviewed delta. The prior grant documents, private corpus, runtime models,
workspace state and unrelated traces were preserved. Backend-b was the sole
eligible specialized writer: A's provider was unavailable and C user-excluded.
The parent inspected the code and ran verification independently. Deployment,
publication and another corpus run remain outside this local implementation.
The [living page-routing plan](../plans/2026-11-01-wiki-category-page-routing.md)
contains the complete baseline, routing, verification and gate ledger.

### Page-routing validation steps

Parent root-Make checks pass focused wiki/Decisions race tests and the full Go
race suite: 34 packages PASS, 2528 test/subtest events PASS, 172 existing opt-in
skips and zero failures. Go vet, Markdown and diff checks pass. Delta coverage
is 147/153 instrumented lines (96.08%) and 95/98 block statements (96.94%).
Synthetic local HTTP fixtures verify independent intents, exact full-source
transmission, scope and cost preservation; no real provider was contacted.

The frozen seven-file review package has SHA
`22bc8cefc5d7fcc88983de387700a6682474589f0eca75bae32cd44e6eeb8681`.
Independent quality-b and focused security specialist-a both PASS. The local
Podman/SELinux incompatibility required a Docker verification fallback with
pinned Go 1.26.10, ephemeral compiler tools and tests running as host UID/GID.
No project runtime or toolchain configuration was edited. Temporary containers,
project networks, cache volumes and the newly started Podman API socket/service
were removed or restored. No commit, push, deploy or production re-index ran.

## Update 2026-11-02: text-only wiki model contexts

### Summary of text-only changes

Wiki provider inputs now replace inline image data URIs with an explicit
omission marker. Decisions classification, root/page routing, QUERY, dedicated
summaries, the inbox leader and three proposers, and retrieval/outbox wiki tool
results share the policy. All transcribed text, captions, alt text, Unicode,
ordering and non-image whitespace remain complete. Normal chat vision and
native attachments are unchanged.

### Technical reasoning for the projection

The user explicitly accepts missing information present only in images to avoid
sending large base64 payloads as model text. This updates the historical
verbatim-source prompt decision above, not canonical storage: original files,
complete Markdown, source revisions/checksums and authoritative summaries
remain unchanged. The summary verifies its original checksum before deriving
the model text; byte limits then apply to the actual projected representation.
Text that remains too large still fails without truncation. Canonical reads and
ready/unknown checkpoint behavior remain unchanged. Tool descriptions disclose
that canonical checksums/byte counts do not describe the projected text.

The shared stdlib projection is delimiter-aware for multiline image payloads.
A parent inspection found that a bare URI could consume later transcription;
the delegated correction and regression cases preserve the following text.
Structured tool serialization uses a fresh JSON copy and UseNumber, preserving
integer/decimal metadata without mutating canonical values. There are no new
models, prompt versions, fallback policies, schema changes or dependencies.

### Text-only impact assessment

The frozen delta consists of 15 Go source/test files and two wiki documents.
The single eligible specialized writer was backend-b; A remained unavailable
and C user-excluded. Only the reviewed 17 files were staged and published.
Pre-existing grant documentation and trace changes were excluded. This local
operation-record extension is deliberately not staged with those unrelated
pre-existing edits. Future authorized artifact rewrites may omit visual-only
information as part of the explicitly accepted model-context tradeoff; no
semantic preservation guarantee for such rewrites is claimed.

### Text-only validation and publication

The parent independently ran the complete root-Make Go race suite after the
correction: 35 packages and 2557 test/subtest events pass, 172 existing opt-in
skips and zero failures. Vet, read-only gofmt checks for all 15 Go files,
Markdownlint with the repository's documented MD013 exception and diff checks
pass. Delta coverage is 230/260 instrumented changed lines (88.46%) and
204/219 changed-block statements (93.15%). No test was deleted or skipped;
the two policy-test updates preserve all prior non-image behavior assertions.

The frozen review package SHA-256 is
`cc69dff372246db58564e08851951aaf17fc9ac60437cc9f59758e16410d5533`.
Independent quality-b and security-specialist-a both return PASS. Temporary
verification containers, networks and test cache volumes were removed; no
production system or real provider was used for tests.

With explicit user authorization, authenticated lucanori membership in
repo-admin and its active always-bypass ruleset were independently verified
before normal direct publication. Commit
`f1a34ae89414c0c6696888f28366f11caf14ae4a` is on remote alpha, without a PR,
force-push or policy change. Release CI `41450887220` passed all eight jobs,
including golangci-lint, Go/PHP tests, Pint, edge integration and publication
of `v2.0.1-alpha.2`. Image publication is tracked in the
[living text-only plan](../plans/2026-11-02-wiki-text-only-model-context.md).
No deploy or retry of historical paid files is included in this change.
