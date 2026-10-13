# Wiki execution-plane validation

Validation snapshot: 2026-10-13. Baseline: `b590e6b8758b53346d4e0356c384585373b1b8ea`.
This report covers the managed wiki worker, Decisions adapter, managed FFS client,
legacy access gates, managed runner and ordinary-team wiki tool integration.
Durable turn/usage recovery has its own validation owner and tests.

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
existing client-tool timeout race failed once under concurrent load and passed
its focused rerun and the subsequent full suite. No failing test was weakened.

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

The 2026-10-13 security-only follow-up moves both Go module directives and all
three Go Docker stages from 1.26.8 to 1.26.9, without changing dependency versions
or module checksums. The edge minimum-version gate and parsing fixtures are
aligned; regressions also reject a matching image/manifest pair on vulnerable
1.26.8 and require both modules to meet the new floor.

Revalidation with Go 1.26.9 passed the execution-plane full uncached race suite
(29 packages; database-dependent cases skip without `TEST_DATABASE_URL`), vet,
golangci-lint (0 issues), static gateway build and live-suite compile-only check.
The gateway build metadata reports `go1.26.9` and `CGO_ENABLED=0`.
`govulncheck` v1.9.0 reports no execution-plane vulnerabilities against the
2026-10-08 Go vulnerability database. All 239 repository Python tests, Python
compilation, actionlint, shell syntax and diff checks pass.

Coverage for the pin/configuration/documentation changes is N/A: no application
logic changed. The strengthened shell floor is exercised by the passing and
rejecting provenance regression tests. Docker is absent, so image build and
container integration verification remain CI gates.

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
durable usage spool volume.
The required FFS managed protocol is published at commit
`16b3781b03a1b0faf05c7d7b41fd2cd87160dfde` on
`digitalygo/fake-filesystem-for-agents:feat/envai-wiki-managed-v1`; publication is
not evidence of production deployment.
