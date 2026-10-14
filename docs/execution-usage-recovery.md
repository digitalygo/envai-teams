# Execution usage and turn recovery

The gateway persists metadata before admitting an ordinary turn and before each tracked provider request. PostgreSQL migrations belong exclusively to Laravel. Go performs DML only.

## Deployment requirements

- Apply the control-plane migrations, including `2026_10_13_100002_create_execution_turn_journal`, before starting the gateway.
- Set `EXECUTION_USAGE_SPOOL_DIR=/var/lib/envai/usage` and mount the persistent usage volume at that path. The directory must be absolute, writable by the gateway, and mode `0700`; files use `0600`. Startup fails when the required directory is absent from configuration, unsafe, or unwritable. There is no temporary-directory fallback.
- A node-local persistent POSIX volume is supported, including Docker Swarm. Retain and reattach each node’s original volume when recovering that node’s returned provider observations. Atomic rename, file/directory fsync, and advisory locks are required locally; no globally shared filesystem is required. Rescheduling on another node does not copy the old local volume. Until the old evidence is recovered, its costs remain explicitly pending; a destroyed volume cannot be reconstructed by this implementation.
- Grant privileges to the actual provisioned Go role, without assuming a role name:
  - `SELECT`, `INSERT`, `UPDATE`: `ai_invocations`, `ai_usage_scopes`, `execution_turn_journal`, `wiki_operation_files`, and the existing `completions` projection.
  - `SELECT`, `INSERT`: append-only `usage_cost_observations` and `wiki_classifications`.
  - `SELECT`, `UPDATE`: `wiki_operations` and `wiki_workspace_state`.
  - `SELECT`: `wiki_sources`, plus the existing authenticated owner/workspace/team configuration reads.
  - Keep the existing column-level `chats.title` / `chats.updated_at` update grant; do not grant whole-table chat updates. Row-locking reads use the corresponding existing update privilege.
  - No `DELETE` or DDL privilege is required. Schema changes run only through Laravel migrations.
- Observe free space, filesystem health, and the sanitized `usage recovery pending` / `turn recovery pending` logs. A storage or database admission failure must block new untracked paid requests.

## Persisted metadata

`execution_turn_journal` stores turn, owner, workspace, chat and team identity; claim and monotonic fence; lease; functional status; timestamps; a completion projection; and one immutable terminal metadata snapshot. A partial unique index permits one running turn per chat across gateway instances.

The terminal snapshot contains `event_id`, `event_type`, `occurred_at`, and `data`. Ordinary terminal data includes the cumulative chat totals calculated before persistence. Recovery can reconstruct observed usage and a failed terminal when an owner disappeared without a known result. `Completion GET` exposes the stored snapshot and separately exposes the latest ledger projection. Reconciliation never changes the terminal identity, functional status, finish time, or data.

The journal and spool contain no prompts, user/assistant messages, generated response text, Markdown, or tool output. Error text in persisted terminal data is fixed platform text. Existing chat-context and trace behavior is unchanged; this is not full response-text or ATP sequence replay after restart.

## Recovery behavior

- Turn acceptance atomically records the running journal, usage scope, and compatibility completion before `StartTurn` accepts work.
- Provider preparation commits an invocation intent before the HTTP request. Ordinary and managed scopes validate their own authoritative claim, fence, phase where applicable, and database lease. Expiry is checked after blocking locks and before commit.
- Provider observations are written with file fsync, atomic rename, and directory fsync before ledger application. A database outage after a known response replays the same observation; it never reruns AI. If the spool fails after a response but the database is available, the known observation is still persisted there.
- PostgreSQL is the sole authority for a published functional terminal. A locally fsynced terminal is retry evidence, not permission to emit `completed`. During a database outage the chat waits for metadata recovery. If another node commits an interrupted/failed terminal first, every node uses that same immutable identity and data; a late local success cannot replace it.
- The turn owner renews a 90-second lease every 20 seconds. Active provider observations renew their independent 90-second leases in the recovery loop. An expired owner cannot renew or initiate new work. A late real observation for an already-started request can still reconcile its original invocation.
- Recovery scans bounded rotating spool batches. Before synthesizing a failed expired turn, it checks that turn's exact local spool key, so local known evidence outside the current batch is considered. With independent node volumes, the first successful database terminal transaction is canonical, whether a recovered known result or an inferred interruption. Terminal writes and completion projections commit together.
- Unknown provider outcomes remain explicit pending amounts. Missing scopes do not produce a complete-zero result. Scope closure waits for actually started requests; title, compaction, and child requests use the same ledger. A late known price revises current usage without another terminal event.
- Chat uses the durable terminal identity if terminal persistence loses authority. It does not invent a conflicting in-memory fallback event. During temporary failure it retries metadata recovery only; draining stops local waiting while the persistent journal remains recoverable.

Successful outbox records and proven obsolete admission reservations are removed with compare-before-delete under a per-volume lock shared by processes using that local volume. Interrupted atomic-write temporary files are removed only while holding that lock. Malformed and conflicting entries are quarantined as `.rejected-*`, and other entries continue to recover. Investigate these metadata records and the corresponding database row before any manual cleanup; do not replay the provider request to repair accounting.

If both PostgreSQL and durable storage fail after a response, the system cannot promise preservation of that response's cost observation. It fails the observation explicitly and retains the previously committed invocation, whose outcome becomes pending after lease recovery. It never substitutes zero or automatically repeats the paid request.

## Verification

The suite uses Laravel migrations against PostgreSQL 18 and synthetic providers, with the Go race detector. It covers database outages and fresh-recorder recovery, observation deduplication and conflict quarantine, actual separate-process spool writes, two independent-node spools with partition/expiry/terminal races and late-cost reconciliation, bounded-batch terminal precedence, lease expiry while waiting for row locks, owner/workspace/phase mismatches, cancellation with late title/compaction evidence, immutable emitted terminal identity and data across recovery, nullable cost fields, and actual serialized ATP contract validation.

Run the real-PostgreSQL full Go suite with `go test -p 1 -count=1 -race ./...` after the Laravel migrations. Package processes otherwise share one integration database while exercising global expired-owner recovery; one package can legitimately recover another package’s deliberately expired fixture. Serial package execution isolates those scenarios. The tests still use independent database connections, concurrent goroutines, and separate processes where required. Run the ordinary no-database full race suite with normal parallel package execution.

### Verified implementation gate

Verified with Go 1.26.9, PostgreSQL 18 and Laravel migrations executed with PHP 8.4.24:

```sh
cd apps/control-plane
php artisan migrate --force --no-interaction
cd ../execution-plane
go test -p 1 -count=1 -race -timeout=180s -coverpkg=./internal/usage,./internal/completions,./internal/orchestrator,./internal/chat,./internal/gateway -coverprofile=coverage.out ./...
go vet ./...
golangci-lint run ./...
go tool cover -func=coverage.out
```

The PostgreSQL process and `TEST_DATABASE_URL` must remain available throughout the command. The ordinary no-database gate is `go test -count=1 -race -timeout=180s ./...` with no test database URL and normal parallel package execution.

All gates pass; golangci-lint 2.13.2 reports zero issues. Owned durability delta coverage is **1,152 / 1,422 executable lines (81.01%)** and **1,051 / 1,213 statements (86.64%)**. The calculation intersects changed lines with Go coverage blocks, includes all new owned production files, excludes test files, and merges duplicate instrumentation blocks by their maximum execution count. Documentation and deployment configuration are non-executable; coverage is not applicable to them.
