---
status: completed
created_at: 2026-10-19
updated_at: 2026-10-21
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
  - apps/execution-plane/internal/wiki/classifier_policy_test.go
  - ../swarm/stacks/envai-aaas-alpha/docker-compose.yml
  - tmp/wiki-policy-verification-20261021/
rationale:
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
