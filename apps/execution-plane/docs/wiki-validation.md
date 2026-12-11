# Wiki execution-plane validation

Validation snapshot: 2026-10-13. Baseline: `b590e6b8758b53346d4e0356c384585373b1b8ea`.
This report covers the managed wiki worker, Decisions adapter, managed FFS client,
legacy access gates, managed runner and ordinary-team wiki tool integration.
Durable turn/usage recovery has its own validation owner and tests.

## Current notice: text-only wiki model contexts

Wiki provider inputs now project complete canonical Markdown into text without
inline base64 image payloads. An omission marker makes clear that visual
contents were not analyzed. Classification, both page-routing hops, QUERY,
summaries, leader/proposer source messages and retrieval/outbox wiki tool results
use the projection; native chat vision and attachments remain unchanged.
Original storage, canonical reads, source checksum/revision validation and
summary checkpoint recovery remain intact. Summary binding is checked against
the original bytes before projection, and model-input byte limits apply after
projection without truncating transcribed text. Tool-result checksums and byte
counts continue to describe the canonical document. The user explicitly accepts
missing information present only in images. Synthetic checks and gate evidence
are recorded in the [text-only context plan](../../../substrate/traces/plans/2026-11-02-wiki-text-only-model-context.md);
the dated historical sections below do not establish paid-provider acceptance
or resolution of every historical HTTP 400.

## Current notice: managed inbox category team

Current code (`internal/orchestrator/managed_inbox.go`, `internal/gateway/wiki.go`) handles only `new_category` inbox files with a leader and three proposers. The leader (`WIKI_SUPERVISOR_MODEL`) starts with one foreground `delegate_task`. The initial call always starts exactly three independent, parallel, tool-free proposers with the identical complete text-only projection of the bound Markdown (stable slots `managed_inbox_proposer_1` to `_3`), and a quorum is two valid proposals. The leader receives the valid proposals plus, for every slot, a safe failure kind, the HTTP status code when known, retry eligibility, and attempts used, limit, and remaining. Valid proposals are cached and never rerun. Only a later explicit `delegate_task` request from the leader can make new calls, and only for failed slots marked retry eligible. Each retry uses that slot's same configured model and the same text-only projection, with no critique, no peer round, no fallback, and no replacement agent. A completed but invalid proposal or a known HTTP status below 500 is retry eligible. A 5xx, transport error, or timeout leaves the outcome unknown, so it is not blindly retried. Retries reuse `WIKI_FILE_MAX_ATTEMPTS` (the per-slot cap including the initial call, default `3`) and `WIKI_FILE_TIMEOUT` (the total team deadline, default `3m`). The leader step bound and the deadline can end the file with a technical error when the leader cannot report. With fewer than two valid proposals the leader creates no category: it may retry eligible slots within budget or call `report_problem`. Cancellation of the whole parent or claim still blocks. The same text-only projection of the entire checksum- and revision-bound OCR Markdown goes directly to the leader and each proposer, and the server binds the exact `ready` summary into the atomic category and RAW service. The normal path with no retries still attempts five managed-team Chat calls (two leader, three proposer), in addition to the dedicated summary and any Decisions call. Retries increase leader and slot call consumption, and each retry call is a distinct metered intent. A failed or unknown-outcome call may have been charged for an unknown amount, and an unknown price stays `pending`, never zero. This does not claim live quality or cost efficacy, which need measurement. The team only names and describes the new category; classifier and summary stay outside it, and no artifacts are produced. The team change leaves existing-category, outbox and summary responsibilities
outside the team; classification paging is described in the category-page
routing notice below. This notice was not validated by the dated sections
below, which describe earlier behavior and were not rerun for this change.

## Current notice: inbox no-replay admission marker

The existing `wiki_operations.retry_state` gains a metadata-only `InboxAdmitted` (`inbox_admitted`) map of file IDs. The admission marker itself adds no new table, schema, API or grant. It is saved durably after a valid bound-source read and before the first team provider call. On reclaim of the same operation and file, the worker first reconciles an already-applied category or RAW transition. Absent a confirmed outcome, the stored marker blocks any automatic whole-team replay, new model call and source reread, and preserves the deferred status. The marker is never cleared after an uncertain save, another file or a new explicit operation is independent, and legacy outbox state updates preserve it. This does not change the two-valid-proposal quorum or the no-critique and no-fallback rules. Current scoped verification and the unexecuted real-HTTP smoke are recorded in the [three-proposer implementation plan](../../../substrate/traces/plans/2026-10-25-inbox-category-proposal-team.md).

## Current notice: leader reported problem

The leader alone has `report_problem(message)`, available after the initial attempts. It chooses a free-text reason from its observations rather than a fixed offline cause, and zero or one valid proposal is not an immediate hard abort. It ends the file as `failed` without creating a category or a RAW promotion, leaves the source available to a new explicit operation, and never fakes success. The report text must be nonempty, at most 2000 Unicode characters, and free of NUL. That limit does not apply to the full source or the prepared summary. The typed error, logs, and usage carry only the machine code `managed_inbox_reported_problem`. The report text is stored only in the nullable `wiki_operation_files.error_message` column and is exposed only as an optional top-level `reported_problems: [{file_id, message}]` on the owner `GET /api/v1/workspaces/{workspace_id}/wiki/operations/{operation_id}` response. The field is omitted when there is none, and it is absent from `POST` and non-owner responses. The message is a human report of what the leader observed, not a verified provider diagnosis. Free text never enters shared `phase_results`, webhook, usage, spool, event, or completion payloads. The existing terminal webhook keeps its static failed code, so consumers follow up with the owner `GET`. Schema scope: the admission marker itself adds no new schema. The reported-problem feature does add one new incremental Laravel migration for the nullable `wiki_operation_files.error_message` column, with a 2000 character length check on PostgreSQL. It must be applied before the updated consumers run, in a future release. This documentation change does not run or deploy it. This notice was not validated by the dated sections below, and no test run is claimed here.

## Current summary and category policy notice

Summaries now use `wiki-summary-v2` with no output character limit, and complete valid text is stored verbatim. Category assignment prefers the best semantically fitting existing reusable topic. Sections below preserve dated historical results and were not rerun for this change, so they do not measure the current policy.

## Current category-page routing notice

Catalogs up to 254 categories retain one flat category-or-`new_category` choice.
Above that count, one root question sees the complete source and full catalog
as stable pages of at most 255 categories, then chooses a page or
`new_category` directly. A selected page receives one category-only question,
with no extra option or backtracking; a singleton maps directly. The same
complete text projection and catalog snapshot are retained across the invoked hops,
with separate usage intents, cost observations and decisive invocation IDs.
Both hops enforce the input-byte limit and closed response validation. The
root page-option ceiling is checked locally; no category is silently dropped.
The shared Decisions validator rejects more than 255 choices before HTTP.
This changes neither the three-proposer policy nor QUERY's 200-question
batches. The dated results below do not validate this new flow or establish
production adoption, semantic accuracy or live provider acceptance.

## Current cardinality notice

Current code in `internal/wiki/classifier.go` and `internal/wiki/worker.go`
classifies and reclassifies one pending source at a time (`len(documents) > 1`
rejected before any provider call): each provider evaluation sends one complete transcribed-text
projection and one `file_id`-keyed `choice` question alongside the shared category
catalog (`NewCategory: true` without a provider call when the catalog is empty,
and reclassification may evaluate a pending source again after categories
change). Persisted `InboxBatchSize` (`batch_sizes.inbox`, default `25`) is only
snapshot scheduling metadata (`batch_index`), not provider request cardinality
or an operation/upload cap. Category `Query` batching (up to 200 metadata
questions) and OCR conversion are unchanged. Managed `RunFile` behavior is unchanged for outbox but not for inbox `new_category` files, which now attempt five managed-team Chat calls on the normal path with no retries (two leader provider calls and three parallel proposer calls, of which at least two proposals must be valid) in addition to the dedicated summary and any Decisions call. Explicit retries of eligible failed slots add leader and slot calls, as described in the managed inbox category team notice. The team only names and describes the new category; the classifier and summary stay outside it, and it produces no artifacts. This does not claim a cost or call-count comparison with the earlier tool loop, which needs measurement;
transcribed text is never truncated, so a single large text projection can still fail
`WIKI_DECISIONS_MAX_INPUT_BYTES` (`input_too_large`) or provider context limits.
The sections below preserve the 2026-10-13 validation baseline, dates, and
results unchanged.

## Environment and commands

- Official Go 1.26.9, archive checksum verified against the vendor release list.
- Actual isolated PostgreSQL 18.3 databases, populated by Laravel migrations.
- golangci-lint 2.13.2, installed from the Go module registry and built with Go 1.26.9.
- Paid-provider calls replaced with scripted providers or local HTTP fixtures.

From the repository root, with the isolated database's `DB_*`, `DATABASE_URL`
and `TEST_DATABASE_URL` set and the testing application key configured:

```sh
cd apps/control-plane
APP_ENV=testing php artisan migrate --force --no-interaction
cd ../execution-plane
go test -race ./...
go test -race -coverprofile=/tmp/ep-owned-final.cover \
  ./internal/wiki ./internal/decisions ./internal/fakesystem \
  ./internal/orchestrator ./internal/chat
go test -race ./internal/orchestrator \
  -run TestLegacyKnowledgeToolsCannotTraverse -count=1
go vet ./...
golangci-lint run --max-same-issues=0 --max-issues-per-linter=0 ./...
cd ../..
git diff --check -- apps/execution-plane
```

All commands passed. The full race suite also passed without a database, with
DB-dependent tests skipped by their explicit environment guard. An initial
existing client-tool timeout race exposed a scheduler-dependent fixture. The
approved follow-up replaces it with controlled time and synchronized contenders:
30,000 race iterations and the concurrent full suite passed. The separate real
timeout test remains unchanged; no failing assertion was weakened.

## Coverage

Actual PostgreSQL/race run, statement coverage:

| Package | Coverage |
| --- | ---: |
| `internal/wiki` | 85.5% |
| `internal/decisions` | 88.4% |
| `internal/fakesystem` | 91.1% |
| `internal/orchestrator` | 90.2% |
| `internal/chat` | 90.1% |

The last focused orchestrator run, without DB-dependent journal tests, reports
88.8% and includes the additional traversal regression. Its coverage blocks
replace the orchestrator blocks in the combined delta calculation below.

Owned executable delta: **1,134/1,304 changed-block statements (87.0%)** and
**1,420/1,730 instrumented changed lines (82.1%)**.

Method: compare each production Go file against the preserved baseline using
`difflib.SequenceMatcher`; take inserted/replaced current line ranges. For each
Go coverprofile block intersecting those ranges, count its instrumented
statements once, covered when its execution count is positive. Independently
union the changed line numbers intersecting covered/all instrumented block
ranges. This conservative line-range measure includes braces within blocks;
it does not claim compiler-level instruction coverage. Test files are excluded.
The owned set is `internal/wiki/**`, `internal/decisions/**`, FFS
`managed.go`, `legacy_isolation.go`, `config.go`, `remote.go`, and orchestrator
`managed_run.go`, `wiki_tools.go`, `child.go`, `loop.go`, `tools.go`.
Documentation and prompt Markdown have no executable-line denominator.

## Exercised boundaries

- Twelve concurrent claimers, workspace FIFO, busy-workspace fairness, immutable
  phase snapshots, empty phases, expired claims, fencing and three-attempt cap.
- Fresh DB clock after waiting on a held operation row lock; heartbeat loss
  cancels an in-flight run and stale claims cannot finalize it.
- Inbox 26-file batching and new-category reclassification; sync proceeds to
  outbox after inbox failure; withdrawn sources remain distinct from failures.
- Recovery of persisted references and cleanup checkpoints without AI replay;
  ambiguous running/submitting calls become explicit unknown failures.
- Exact long/Unicode source reads, complete inventories beyond legacy caps,
  checksum/revision failures, CAS receipts, expired-lease renewal and stale
  revision rejection. Nonempty deletion does not bind SHA256 of empty content.
- Dedicated Decisions HTTP wire/model, closed choices, 200-question batches,
  explicit partial QUERY failures and deterministic GET without provider calls.
- Forged/background/multiple managed delegation rejection at dispatch; ordinary
  read/write permissions, injected hidden tool rejection and wiki tool events.
- Legacy read/write/stat/list gates, disabled-feature isolation and traversal
  rejection through both wiki and skill tools.
- Actual chat-enriched runtime terminal JSON validated against the shared ATP
  schema: pending and unavailable prices remain null; billing stays inactive.
- Cancellation with a late title/compaction result: one frozen terminal,
  contribution scope remains open until settlement, no subsequent parent call.

Actual Laravel + FFS HTTP + Go worker transport smoke instructions and evidence
are in [`scripts/wiki-integration/README.md`](../../../scripts/wiki-integration/README.md).
That smoke must be rerun after cross-runtime authority/schema changes.

## Toolchain security refresh

The 2026-10-13 Go-toolchain follow-up moves both Go module directives and all
three Go Docker stages from 1.26.8 to 1.26.9. This toolchain-only change does not
alter dependency versions; the separate edge dependency correction is below. The edge minimum-version gate and parsing fixtures are
aligned; regressions also reject a matching image/manifest pair on vulnerable
1.26.8 and require both modules to meet the new floor.

Revalidation with Go 1.26.9 passed the execution-plane full uncached race suite
(29 packages; database-dependent cases skip without `TEST_DATABASE_URL`), vet,
golangci-lint (0 issues), static gateway build and live-suite compile-only check.
The gateway build metadata reports `go1.26.9` and `CGO_ENABLED=0`.
`govulncheck` v1.9.0 reports no execution-plane vulnerabilities against the
2026-10-08 Go vulnerability database. All 241 repository Python tests, Python
compilation, actionlint, shell syntax and diff checks pass.

Coverage for the pin/configuration/documentation changes is N/A: no application
logic changed. The strengthened shell floor is exercised by the passing and
rejecting provenance regression tests. Docker is absent, so image build and
container integration verification remain CI gates.

### Edge HTTP/2 dependency

The patched Go compiler does not update the separately linked `golang.org/x/net`
module. Package and binary scans of the original `v0.59.0` edge build confirmed
HTTP/2 findings [GO-2026-6617](https://pkg.go.dev/vuln/GO-2026-6617),
[GO-2026-6612](https://pkg.go.dev/vuln/GO-2026-6612),
[GO-2026-6611](https://pkg.go.dev/vuln/GO-2026-6611),
[GO-2026-6610](https://pkg.go.dev/vuln/GO-2026-6610) and
[GO-2026-6603](https://pkg.go.dev/vuln/GO-2026-6603).
Only edge's `golang.org/x/net` is upgraded to the fixed `v0.60.0`, with its two
verified checksums added. Its transitive requirements are unchanged. The edge
provenance gate and regression fixtures enforce the new `v0.60.0` minimum.

Edge module verification, race-enabled package compilation (no local test files),
vet, static Caddy build and both default/Swarm Caddy configuration validations
pass. The built binary reports `go1.26.9`, `golang.org/x/net v0.60.0` and
`CGO_ENABLED=0`; its real `caddy build-info` passes the extracted production
provenance gate. The 13 targeted upstream HTTP/2 security/trailer tests
(33 cases including subtests) pass with `-race -count=1`.
The final full source `govulncheck` succeeds with zero reachable vulnerabilities
and zero affected imported packages. It reports one module-only advisory,
[GO-2026-5932](https://pkg.go.dev/vuln/GO-2026-5932), for unmaintained OpenPGP
packages that this binary does not import (`go list -deps` confirms no OpenPGP
packages). That advisory has no fixed release, so an unrelated crypto upgrade
would not address it. A first uncapped source scan was killed by the environment
(exit 137); the successful final scan used `GOMAXPROCS=2` and
`GOMEMLIMIT=768MiB`. The final binary scanner still reports wildcard OpenPGP symbols (exit 3),
while the complete source/package reachability checks exclude those packages.
This is not treated as a clean binary-scanner result.

## Release limits

No deployment, merge, live provider request or new credential was performed by
this validation. Account access to the exact Decisions model and corpus-based
QUERY calibration remain explicit release gates. The default relevance
threshold is an uncalibrated policy; GET remains the complete fallback.
Already-read information may remain in conversation context during withdrawal;
there is no semantic context fence or Markdown citation validator.

The execution-plane and edge module/toolchain pins now use the
[Go 1.26.9 security release](https://go.dev/doc/devel/release#go1.26.9). The
official `golang:1.26.9-alpine3.24` multi-platform image is pinned to
`sha256:3082400e369fa24d5fc60bca20edab3f6d604e0c5a690ec66b295eff4dd87ade`,
verified against the [official Docker Hub tag API](https://hub.docker.com/v2/namespaces/library/repositories/golang/tags/1.26.9-alpine3.24)
and registry manifest on 2026-10-13. Both the index content hash and its
linux/amd64 and linux/arm64 configuration blobs were checked; each declares
`GOLANG_VERSION=1.26.9` and `GOTOOLCHAIN=local`.
The edge provenance gate rejects toolchains older than 1.26.9. Apply Laravel
migrations before gateway upgrade even with wiki disabled, and configure the
shared ephemeral Redis spool with a deployment-specific
`EXECUTION_USAGE_REDIS_PREFIX`; see [the recovery runbook](../../../docs/execution-usage-recovery.md).
The required FFS managed protocol is published at commit
`16b3781b03a1b0faf05c7d7b41fd2cd87160dfde` on
`digitalygo/fake-filesystem-for-agents:feat/envai-wiki-managed-v1`; publication is
not evidence of production deployment.
