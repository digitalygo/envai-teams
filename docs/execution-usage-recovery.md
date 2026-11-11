# Execution usage and turn recovery

**Status:** Current operational runbook for execution usage accounting, shared ephemeral Redis spool configuration (`EXECUTION_USAGE_REDIS_PREFIX`), and PostgreSQL turn recovery. For canonical infrastructure invariants, see [DRC-envai-aaas-control-execution-plane.md](../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md). For broader operator and reference guidance, see the [documentation index](index.md), [configuration](reference/configuration.md), [deployment](self-hosting/deployment.md), [upgrades](self-hosting/upgrades.md), and [troubleshooting](self-hosting/troubleshooting.md).

The gateway persists metadata before admitting an ordinary turn and before each tracked provider request. PostgreSQL migrations belong exclusively to Laravel. Go performs DML only.

## Deployment requirements

- Apply the control-plane migrations, including `2026_10_13_100002_create_execution_turn_journal`, before starting the gateway.
- Set `EXECUTION_USAGE_REDIS_PREFIX` explicitly in deployment configuration, for example `envai:alpha:execution-usage`. All gateway replicas in one deployment must use the same prefix and Redis database; environments must use different prefixes. Allowed characters are letters, digits, colon, underscore and hyphen (1–128 characters, starting with a letter or digit). Compose uses `envai:local:execution-usage`. This setting is required even with `WIKI_ENABLED=false`.
- Reuse the existing shared Redis via `REDIS_URL`, or `REDIS_ADDR` when the URL is empty (the existing default is `localhost:6379`). URL credentials, TLS and database selection follow the existing auth Redis configuration. The spool uses a separate client with one-second operation, dial, read, write and pool bounds and no network retries. It probes write/delete access at startup; unavailable or invalid configuration fails startup. Subsequent admission failures block new paid work, even when PostgreSQL is healthy.
- PostgreSQL and S3 are the cluster's only durable stores. Redis has no RDB, AOF, filesystem volume, snapshot or backup. Do not add another Redis or a disk fallback. Keep the shared Redis `maxmemory-policy` at `noeviction`; size and monitor memory so writes fail explicitly instead of evicting pending evidence. The application never sets a spool TTL, trims a backlog, or evicts a record to make room.
- Preserve the [shared media-key contract](../apps/control-plane/substrate/directives/images/DRC-generation-scoped-media-retention.md): media keys retain their independent absolute TTL, without refresh or durable fallback. Spool scripts touch only their own prefix and do not run `CONFIG`, `FLUSHDB`, `FLUSHALL` or media-key commands.
- Rollout replaces `EXECUTION_USAGE_SPOOL_DIR` and its volume mount with the Redis prefix. Before retiring old spool volumes, stop new admission on old replicas and drain/reconcile their pending metadata against PostgreSQL using the old version. This version does not import disk files. Do not delete unresolved old evidence as part of rollout. No schema migration is added by this replacement.
- Read-only inspection of `digitalygo/swarm/stacks/envai-aaas-alpha/docker-compose.yml` found no explicit spool prefix. A future rollout must add `EXECUTION_USAGE_REDIS_PREFIX: envai:alpha:execution-usage` to its execution environment and verify its existing Redis connection and nonpersistent Redis service. That repository is not changed or deployed by this work.
- Grant privileges to the actual provisioned Go role, without assuming a role name:
  - `SELECT`, `INSERT`, `UPDATE`: `ai_invocations`, `ai_usage_scopes`, `execution_turn_journal`, `wiki_operation_files`, and the existing `completions` projection.
  - `SELECT`, `INSERT`: append-only `usage_cost_observations` and `wiki_classifications`.
  - `SELECT`, `UPDATE`: `wiki_operations` and `wiki_workspace_state`.
  - `SELECT`: `wiki_sources`, plus the existing authenticated owner/workspace/team configuration reads.
  - Column-level `SELECT (workspace_id, type, target_id)` on `wiki_category_entries`: the managed inbox `SetFileReportedProblem` guard must exclude an already committed RAW reference. Do not grant table-wide reads, description access, or writes on this catalog table.
  - Keep the existing column-level `chats.title` / `chats.updated_at` update grant; do not grant whole-table chat updates. Row-locking reads use the corresponding existing update privilege.
  - No `DELETE` or DDL privilege is required. Schema changes run only through Laravel migrations.
- Observe Redis memory, connectivity, and the sanitized `usage recovery pending` / `turn recovery pending` logs. A storage or database admission failure must block new untracked paid requests.

## Persisted metadata

`execution_turn_journal` stores turn, owner, workspace, chat and team identity; claim and monotonic fence; lease; functional status; timestamps; a completion projection; and one immutable terminal metadata snapshot. A partial unique index permits one running turn per chat across gateway instances.

The terminal snapshot contains `event_id`, `event_type`, `occurred_at`, and `data`. Ordinary terminal data includes the cumulative chat totals calculated before persistence. Recovery can reconstruct observed usage and a failed terminal when an owner disappeared without a known result. `Completion GET` exposes the stored snapshot and separately exposes the latest ledger projection. Reconciliation never changes the terminal identity, functional status, finish time, or data.

The journal and spool contain no prompts, user/assistant messages, generated response text, Markdown, or tool output. Error text in persisted terminal data is fixed platform text. Existing chat-context and trace behavior is unchanged; this is not full response-text or ATP sequence replay after restart.

## Recovery behavior

- Turn acceptance atomically records the running journal, usage scope, and compatibility completion before `StartTurn` accepts work.
- Provider preparation commits an invocation intent before the HTTP request. Ordinary and managed scopes validate their own authoritative claim, fence, phase where applicable, and database lease. Expiry is checked after blocking locks and before commit.
- Provider observations are written atomically to the shared Redis hash and replay index before ledger application. A database outage after a known response replays the same observation; it never reruns AI. If the spool fails after a response but the database is available, the known observation is still persisted there.
- PostgreSQL is the sole authority for a published functional terminal. A Redis terminal is retry evidence, not permission to emit `completed`. During a database outage the chat waits for metadata recovery. If another node commits an interrupted/failed terminal first, every node uses that same immutable identity and data; a late local success cannot replace it.
- The turn owner renews a 90-second lease every 20 seconds. Active provider observations renew their independent 90-second leases in the recovery loop. An expired owner cannot renew or initiate new work. A late real observation for an already-started request can still reconcile its original invocation.
- Recovery scans bounded rotating spool batches. Before synthesizing a failed expired turn, it reads that turn's exact shared spool key, including evidence outside the current batch. Redis reads happen before acquiring database row locks. A separate, bounded transaction rechecks running status, expiry, token and fence under `FOR UPDATE SKIP LOCKED`. If a new result arrives after the read, the first successful PostgreSQL terminal transaction remains canonical, whether a recovered known result or an inferred interruption. Terminal writes and completion projections commit together.
- Unknown provider outcomes remain explicit pending amounts. Missing scopes do not produce a complete-zero result. Scope closure waits for actually started requests; title, compaction, and child requests use the same ledger. A late known price revises current usage without another terminal event.
- Chat uses the durable terminal identity if terminal persistence loses authority. It does not invent a conflicting in-memory fallback event. During temporary failure it retries metadata recovery only; draining stops local waiting while the persistent journal remains recoverable.

Redis stores JSON fields keyed by existing `invocation_<id>` and `turn_<id>` identifiers in `{<prefix>}:invocation:records` and `{<prefix>}:turn:records`. Each kind has a `:replay` sorted set; `{<prefix>}:sequence` assigns monotonically increasing replay positions. Atomic Lua selection reads at most 100 records and rotates them to the back before database work, so failed oldest entries and concurrent clients cannot monopolize replay. Rewrites retain their position. Independent gateway clients can replay the same evidence; PostgreSQL observation hashes and immutable terminal/fence checks decide authority and idempotency.

Successful observations, terminals and obsolete reservations are removed with atomic byte-for-byte compare-delete in both direct completion and replay paths. A stale cleanup or quarantine cannot remove a newer value. Malformed, identity-mismatched or conflicting evidence moves atomically to `{<prefix>}:quarantine` under a unique field; it is excluded from replay and retained without TTL. Investigate the metadata and corresponding PostgreSQL row before any manual cleanup. Never repeat a provider request to repair accounting.

### Backlog visibility

Every 30 seconds the gateway reports aggregate counts using the existing sanitized operational logs: `execution spool backlog invocations=N turns=N quarantined=N`. Live admission reservations contribute to these counts. Redis failure emits `execution spool backlog unavailable`; recovery failures retain the existing pending log signals. Logs contain no record bodies or provider payloads. Alert on a sustained growing backlog, any quarantine, repeated recovery/unavailable signals, Redis memory pressure, or key-store loss. A zero count after a Redis wipe does not prove all costs were reconciled: inspect PostgreSQL pending scopes and expired turns as well.

For an independently checked count, use `HLEN` on the two `:records` hashes and the `:quarantine` hash under the exact deployment prefix. Compare `ZCARD` on each `:replay` set with its hash count. Do not inspect, expire, purge or back up the shared media-key namespace to diagnose accounting.

### Accepted loss

Redis is ephemeral retry evidence. A Redis restart, wipe or key loss before PostgreSQL commit can permanently lose a returned observation or pending terminal. Previously committed invocation intents remain, with unknown/pending costs and null totals rather than fabricated zero prices. An expired turn without remaining evidence becomes interrupted/failed after Redis access is restored, through PostgreSQL recovery; Redis alone never authorizes a successful terminal. Already committed PostgreSQL observations, completion projections and immutable terminal snapshots survive Redis loss. A surviving real late observation can still reconcile its original invocation without another paid call.

If Redis is unavailable after an already-running call returns, the gateway still attempts the direct PostgreSQL write. If both stores fail, response evidence cannot be promised; the prior committed intent stays pending. Restore availability without enabling persistence or restoring a Redis backup. During Redis outage, expired terminal recovery waits rather than infer interruption from an unreadable spool.

## Verification

The suite uses Laravel migrations against isolated PostgreSQL 18 and synthetic providers. Spool tests use miniredis by default; set `TEST_REDIS_ADDR` to an isolated real Redis to run the same tests against it. Tests only use unique spool prefixes; the data-loss case deletes its own keys, never the database or media keys.

```sh
cd apps/control-plane
APP_ENV=testing php artisan migrate --force --no-interaction
cd ../execution-plane
TEST_DATABASE_URL=postgres://... TEST_REDIS_ADDR=127.0.0.1:6379 \
  go test -p 1 -count=1 -race -timeout=180s -coverprofile=coverage.out ./...
go vet ./...
golangci-lint run ./...
go build ./...
```

Run real-PostgreSQL tests with serial package execution (`-p 1`): packages share global expired-owner recovery, so one package can otherwise recover another package's deliberately expired fixture. Within each package the tests still use independent connections and concurrent workers. Run the no-database full race suite with normal package parallelism. Paid-provider credentials are unnecessary; optional live-provider and Laravel/FFS transport tests retain their existing separate gates.

Coverage and executed gates for this replacement are recorded with the published change. Configuration and documentation are non-executable; coverage is not applicable to them.

### Replacement validation (2026-10-15)

Passed locally with Go 1.26.9, PostgreSQL 18.6 (all Laravel migrations applied using PHP 8.5.11), Redis 8.10.2 running without RDB/AOF, and golangci-lint 2.13.2:

- Full Go race suite without a test database, using miniredis fixtures.
- Full Go race suite with isolated real PostgreSQL and Redis, serial package execution; the changed integration packages also passed after the final connection-timeout adjustment.
- Full `go vet ./...`, `go build ./...`, and `golangci-lint run ./...` (zero issues).
- All 249 release/configuration Python tests, all 150 debug UI Node tests, the real debug proxy/gateway contract with race detection and five repetitions, and `docker compose config --quiet`.
- Changed executable-line coverage: **163/177 (92.09%)**; intersecting statement coverage: **180/196 (91.84%)**. This intersects changed/new production lines with Go coverage blocks and merges duplicate blocks by maximum execution count, including the test Redis fixture helper. Documentation and deployment configuration are non-executable.

The new cases exercise independent shared clients and concurrent replay, two-process atomic writes, stale cleanup/quarantine versus newer writes, bounded fair batches, network outage with healthy PostgreSQL, PostgreSQL outage/recovery, Redis evidence loss with surviving PostgreSQL costs/terminals, terminal recovery races/idempotency, malformed JSON/identity quarantine, and a live row-lock probe proving Redis reads precede PostgreSQL locks. Optional paid-provider and separately configured Laravel/FFS transport suites were not enabled; no provider credentials were used. Dependency proxy failures were resolved locally using source archives verified against the pinned Go module checksums; dependency files and CI gates are unchanged.
