---
status: completed
created_at: 2026-10-19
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
rationale:
  - Enforce the user-required single-source Decisions boundary independently of legacy scheduling metadata.
  - Checkpoint successful classifications per document and preserve existing uncertain-outcome recovery.
  - Prevent shared multi-document provider context without truncating source content or changing provider routing.
supporting_docs:
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - docs/contributing/testing.md
  - substrate/traces/plans/2026-10-19-single-document-decisions-classification.md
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
