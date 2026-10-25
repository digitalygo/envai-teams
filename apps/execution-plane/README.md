# Execution plane (`apps/execution-plane`)

Go 1.26 execution plane for Envai Teams. This module runs the production HTTP and Server-Sent Events (SSE) gateway (`cmd/gateway`), the multi-agent orchestrator and subagent runtime, the managed Wiki V1 worker, and the isolated local subagent feasibility harness (`cmd/subagent-lab` and `cmd/subagent-lab-load`).

For repository orientation and public guides, see the [root README](../../README.md), the [documentation index](../../docs/index.md), [system architecture](../../docs/concepts/architecture.md), [configuration reference](../../docs/reference/configuration.md), [development workflow](../../docs/contributing/development.md), and [testing](../../docs/contributing/testing.md).

For deterministic external-application tests without live model keys, use the separate local [scenario testing gateway](../../docs/guides/scenario-testing.md). It keeps the production ATP v3 routes and client-tool verification path; scenario controls are available only in its dedicated binary and listener.

## Package layout

```text
cmd/gateway/                 # HTTP and SSE entrypoint (:8081 by default, GATEWAY_ADDR)
cmd/scenario-gateway/        # Isolated scripted gateway and authenticated local controller
cmd/subagent-lab/            # Isolated local HTTP spike (/lab/v1, SQLite + live OpenRouter)
cmd/subagent-lab-load/       # Concurrent load driver for the local subagent lab
internal/atp/                # ATP schema validation and wire helpers
internal/auth/               # JWKS cache, Redis jti denylist, and PostgreSQL ownership checks
internal/chat/               # In-memory chat runtime: active turn, event buffer, monotonic sequence
internal/chatcontext/        # Asynchronous best-effort chat context persistence and hydration
internal/clienttools/        # User-scoped client tool registry cache, EdDSA signing, and call broker
internal/completions/        # Metadata-only PostgreSQL completion writer
internal/decisions/          # OpenRouter /api/alpha/decisions client for managed wiki queries
internal/fakesystem/         # HTTP client for fake-filesystem-for-agents
internal/gateway/            # HTTP router, ATP v3 contract negotiation, SSE/WebSocket handlers
internal/lab/                # Local subagent lab runtime, SQLite store, virtual files, metrics
internal/openrouter/         # Shared 37-provider trusted allowlist policy
internal/orchestrator/       # Root orchestrator loop, delegate_task, set_chat_title, compaction, tools
internal/orchestrator/skills/# Embedded prompt-level subagent skill instructions (go:embed)
internal/scenario/           # Strict JSON/YAML scenarios and scoped provider execution
internal/scenariohttp/       # Test-only scenario registration, reports and barriers
internal/protocol/           # Contract version selectors and legacy v2 schema validation
internal/sprites/            # Ephemeral Fly.io Sprites client (one sandbox per subagent session)
internal/subagent/           # Derived permission intersection and subagent depth checks
internal/testredis/          # Isolated Redis test helper
internal/trace/              # Sanitized metadata-only event trace writer
internal/usage/              # Shared Redis execution spool, PostgreSQL usage ledger, and turn recovery
internal/wiki/               # Managed Wiki V1 queue worker, classifier, and actor-bound tools
docs/                        # Internal engineering validation records for execution-plane subsystems
```

Built-in prompt instructions injected into runtime subagent system prompts live in [`internal/orchestrator/skills/README.md`](internal/orchestrator/skills/README.md). They are compiled into the Go binary via `go:embed` and are distinct from workspace-scoped `/skills` files stored in the fake filesystem.

## Build and test commands

The minimal production `gateway` container image does not include the Go toolchain. Local Go builds and tests run either inside the `gateway-dev` toolchain container through the root `Makefile` (which maps the host UID/GID via `WWWUSER` and `WWWGROUP`) or directly on the host with Go `1.26.10`. Do not use `vendor/bin/sail`.

From the repository root, use these `make` targets:

| Command | Purpose |
| --- | --- |
| `make test-go` | Run `go test ./... $(ARGS)` inside `gateway-dev`; `ARGS` adds flags but cannot narrow packages |
| `make go ARGS="vet ./..."` | Run any `go` subcommand inside `gateway-dev` |
| `make gateway` | Rebuild and recreate the gateway container |
| `make test-go-live-compile` | Compile the live lab suite without sending provider requests (a cold module cache can still download dependencies) |
| `make test-go-live` | Run the paid live lab acceptance suite (`-timeout 20m`, requires `OPENROUTER_API_KEY`) |
| `make test-go-live-m7` | Run live VFS and Fly.io Sprites integration tests |
| `make subagent-lab` | Run the isolated `/lab/v1` HTTP server |

To run a scoped set of packages, pass the full `go` command line, for example `make go ARGS="test -race -count=1 ./internal/gateway ./internal/orchestrator"`.

Direct Go commands from `apps/execution-plane/`:

```bash
go build ./... && go test ./...
go test -race ./internal/wiki ./internal/decisions ./internal/fakesystem ./internal/orchestrator ./internal/chat
golangci-lint run ./...
```

PostgreSQL integration tests (`TestPG*`) require `TEST_DATABASE_URL` pointing to an isolated PostgreSQL 18 database with all Laravel migrations applied. Run real-PostgreSQL race suites with serial package execution (`-p 1`) so cross-package expired-owner recovery workers do not interfere with another package's fixtures:

```bash
TEST_DATABASE_URL=postgres://... TEST_REDIS_ADDR=127.0.0.1:6379 \
  go test -p 1 -count=1 -race -timeout=180s ./...
```

For the opt-in cross-runtime test that starts real Laravel and `fake-filesystem-for-agents` HTTP servers against disposable PostgreSQL databases with scripted provider responses, see [`scripts/wiki-integration/README.md`](../../scripts/wiki-integration/README.md).

## OpenRouter trusted provider allowlist

Every OpenRouter inference request sends an explicit `provider.only` policy defined in [`internal/openrouter/policy.go`](internal/openrouter/policy.go). There is no environment variable override; changing provider routing requires a reviewed code change. The shared 37-provider allowlist (`openrouter.Policy()`, retaining all 36 previously trusted providers and adding canonical `scaledown`) applies to ordinary `Chat` and `ChatStream` calls, orchestrator and subagent turns, context compaction, managed wiki supervisor/subagent turns, managed wiki `Decisions` classification/queries, and the local subagent lab (`make subagent-lab` and `make subagent-lab-load`).

- Production chat calls and the subagent lab default send `allow_fallbacks: true` explicitly within the 37 allowed providers; turns that carry native file inputs set `allow_fallbacks: false` on the same 37-provider allowlist.
- The subagent lab honors narrower local `LAB_PROVIDER_ORDER` and `LAB_PROVIDER_ALLOW_FALLBACKS=false` settings on top of the global allowlist without widening it.
- Managed wiki Decisions requests (`/api/alpha/decisions`) send the same 37-provider `provider.only` list with `allow_fallbacks: false`.
- Managed wiki source summary requests (`orchestrator.SummaryRunner`, usage purpose `wiki_summary`) use only the fixed approved `scaledown/summarize` model (`openrouter.ScaleDownSummaryModel`) and attach a narrower purpose-scoped routing policy (`openrouter.SummaryPolicy()`: `provider.only: ["scaledown"]`, `allow_fallbacks: false`) per call without altering ordinary `Chat` or `Decisions` routing.
- If no allowed provider can serve a requested model, the upstream HTTP error is propagated without silent host or model substitution.

Catalog and metadata `GET /models` requests are not filtered by the gateway, so a model returned by the catalog can still fail at execution time if no allowed provider serves it. Base provider slugs cover standard and regional endpoints, not opt-in premium or flex service tiers (`service_tier` and `quantization` routing fields are not set). The allowlist is a data-handling trust boundary, not a guarantee of model quality, cache hits, or numerical precision.

For selection criteria and operational history, see the [OpenRouter trusted provider policy operation record](../../substrate/traces/operations/2026-10-06-openrouter-trusted-provider-policy.md) and the [OpenRouter provider routing documentation](https://openrouter.ai/docs/features/provider-routing).

## Execution usage spool and turn recovery

Apply all control-plane Laravel migrations before starting or updating the gateway, even when `WIKI_ENABLED=false`, because the usage ledger and `execution_turn_journal` apply to all turns and providers.

- Pending usage observations and turn terminals use the shared nonpersistent Redis instance configured by `REDIS_URL` (or `REDIS_ADDR`, default `localhost:6379`) and a required deployment-specific `EXECUTION_USAGE_REDIS_PREFIX` (`envai:local:execution-usage` in `compose.yaml`).
- At startup, `usage.NewSpool` probes write and compare-delete access on Redis. Missing prefix configuration or an unreachable Redis spool fails gateway startup, and subsequent spool admission failures block new paid work even when PostgreSQL is reachable.
- Redis runs without volumes, RDB, AOF, snapshots, or backups; PostgreSQL and S3 are the only durable stores. Losing Redis can leave in-flight provider costs `pending` and active turns interrupted, while records already committed to PostgreSQL remain authoritative.
- `billing.status` remains `inactive`. Unknown provider prices are reported as `pending` with `totals: null` (`cost_usd: null` in ATP v3), never fabricated as zero.

Full operational requirements and failure semantics are documented in [`docs/execution-usage-recovery.md`](../../docs/execution-usage-recovery.md).

## Managed wiki worker and VFS compatibility

The managed wiki runtime uses the relational catalog in the Laravel control plane and stores Markdown in `fake-filesystem-for-agents` (FFS) through its managed HTTP API. No `index.md`, log file, or YAML catalog file is written into the workspace filesystem.

- **Queue and fencing**: the Go worker claims FIFO operations from PostgreSQL with renewable leases and fencing tokens (`WIKI_OPERATION_LEASE`, default `90s`, minimum `6s`; `WIKI_POLL_INTERVAL`, default `1s`). At most one operation runs per workspace at a time. A `sync` operation runs `inbox` and then snapshots and runs `outbox` even if the `inbox` phase fails. Default persisted batch sizes are 25 for `inbox` and 10 for `outbox`; `InboxBatchSize` (`25`, `batch_sizes.inbox`) is preserved for operation payload compatibility and ignored by singleton inbox grouping (`batch_index=0`, with no inbox prepass, collective reclassification sweep, or batching), while `OutboxBatchSize` (`10`) still partitions outbox execution. Ambiguous paid provider submissions are never replayed automatically during recovery.
- **Runtime teams and permissions**: `inbox` and `outbox` teams are defined by the Go runtime and cannot be customized by callers. Every delegation is foreground and sequential. In `inbox`, existing-category assignments are indexed and promoted deterministically in Go code (`upsert_raw_reference` and `confirm_inbox_file`) without invoking the `inbox` supervisor or subagent; the managed `inbox` team runs only when `new_category` is assigned. The tool dispatcher enforces the per-phase tool allowlist in addition to the tool schema sent to the model: `inbox` can only index RAW sources and create categories, while `outbox` can rewrite or delete artifacts but cannot create them.
- **Deterministic GET vs Decisions QUERY**: `wiki_get_category_index` is deterministic (`all: true`, optional `type` filter, or 1-based inclusive `from`/`to` range) and checks `catalog_revision` on continuation. `wiki_query_category_index` calls `/api/alpha/decisions` (`OPENROUTER_DECISIONS_URL`, `OPENROUTER_ACCOUNT_ID`, `WIKI_DECISIONS_MAX_INPUT_BYTES` default `8388608`) with at most 200 catalog metadata questions per batch, `allow_fallbacks: false`, and no fallback to chat completions. The default `WIKI_QUERY_THRESHOLD` (`0.5`) is an uncalibrated policy threshold and does not guarantee recall; deterministic `GET` remains available to inspect excluded entries.
- **Ordered per-file inbox indexing and summaries**: `internal/wiki/worker.go`, `internal/wiki/classifier.go`, `internal/wiki/summary.go`, and `internal/orchestrator/summary.go` process one snapshotted inbox source at a time in ordinal order with no classification prepass, collective reclassification sweep, or inbox batching:
  1. Reconcile any already-completed RAW reference/confirmation or withdrawal (`recoverInbox`).
  2. Read the current category catalog (`list_categories`).
  3. Classify only that file from its full original Markdown (`Classifier.Classify` rejects `len(documents) > 1`; when the catalog is empty, `NewCategory: true` is assigned without calling `Decisions`; the summary never replaces the full original document in classification).
  4. Begin or recover the durable summary checkpoint (`begin_source_summary` on `wiki_operation_files.source_summary`) and, only when `invoke: true`, call `SummaryRunner.Summarize` against the checksum- and revision-bound source (`ReadSourceBound`) using `scaledown/summarize` (`WIKI_SUMMARY_MODEL=scaledown/summarize`, prompt `WIKI_SUMMARY_PROMPT_VERSION=wiki-summary-v2`, max input `4194304` bytes, no output character limit, non-streaming plain-text `Chat` with no tools, `response_format`, or truncation; complete valid text including paragraph breaks and outer whitespace is stored, hashed, and indexed verbatim, while empty, non-UTF-8, NUL, tool-call, and missing-provenance outputs are rejected), then record `complete_source_summary` or `fail_source_summary`.
  5. When assigned to an active existing category, call `upsert_raw_reference` and `confirm_inbox_file` deterministically in code without running the supervisor or subagent.
  6. Only when `new_category` is assigned, run `ManagedRunner.RunFile` so the supervisor delegates in foreground to the subagent, the subagent atomically creates the category and first RAW reference (`wiki_create_category_with_raw` with the authoritative summary description) and confirms (`wiki_confirm_inbox_file`), and application code verifies confirmation (`recoverInbox`) before moving to the next file with the updated catalog.
  7. Checkpoint invariants: `source_summary` binds `owner_nonce`, `source_checksum`, `source_revision`, `model`, `prompt_version`, and `invocation_id`; a `ready` description is authoritative over subagent arguments (enforced in Go and PHP `SourceSummaryService::authoritativeDescription`); interrupted `submitting` (`invoke: false`) and `outcome_unknown` checkpoints never replay automatically after claim loss and defer with `provider_outcome_unknown` (no operator reset is implemented); config or source binding mismatches fail closed (completing or failing an in-flight checkpoint binds its stored nonce, source, model, and prompt version, a fresh begin must match the active configuration, and PHP accepts `wiki-summary-v1`, `wiki-summary-v2`, and the configured version only); Existing `ready` `wiki-summary-v1` checkpoints are reused without inference and keep their stored prompt version, model, hash, and text; `pending`, `submitting`, `failed`, and `unknown` checkpoints are never reset or reinvoked because the configured policy changed. The classifier and managed inbox prompt use reusable topic-level categories, prefer the best semantically fitting existing category, avoid per-filename, place, year, or legal-identifier categories unless intrinsically durable, do not force unrelated sources into a category, and use no fixed taxonomy; the server-assigned `new_category` is authoritative, and the category description differs from the RAW entry summary; summary text is omitted from the usage ledger, Redis spool, and `chat_events` traces; confirmed outbox source deletion clears all `source_summary` checkpoints for that source.
- **RAW immutability and artifact CAS**: RAW sources are immutable, and every read rechecks current ownership and lifecycle even through legacy tools. Reserved managed wiki namespaces remain blocked when `WIKI_ENABLED=false`. Artifacts use stable identities, compare-and-swap (CAS) revisions, fenced leases, and idempotent receipts; category reference updates are queued asynchronously.
- **Required FFS protocol version**: branch `feat/envai-wiki-managed-v1` of `digitalygo/fake-filesystem-for-agents`, commit `16b3781b03a1b0faf05c7d7b41fd2cd87160dfde`. Having that commit in source control does not imply a deployed environment has already upgraded its FFS service.

### Wiki role models

Managed wiki model settings are separated by role and apply identically to the internal `inbox` and `outbox` teams (they do not affect customer chat teams, `agent_definitions`, or `/api/v1/models` defaults):

- `WIKI_SUPERVISOR_MODEL` configures the orchestrator (supervisor) for `inbox` (`new_category` assignments) and `outbox`.
- `WIKI_SUBAGENT_MODEL` configures the delegated child subagent for `inbox` (`new_category` assignments) and `outbox`.
- `WIKI_DECISIONS_MODEL` configures the `/api/alpha/decisions` client used for `wiki_query_category_index` and per-file source classification; if unset or blank after whitespace trimming, it defaults to `openai/gpt-6-luna-decisions`.
- `WIKI_SUMMARY_MODEL` configures the per-file inbox catalog description summarizer (`orchestrator.SummaryRunner` and PHP `SourceSummaryService`); it defaults to and is fixed at the approved `scaledown/summarize` model (`WIKI_SUMMARY_PROMPT_VERSION=wiki-summary-v2`, `WIKI_SUMMARY_MAX_INPUT_BYTES=4194304`), and any other model value or plane mismatch fails closed. `WIKI_SUMMARY_MAX_DESCRIPTION_CHARS` is obsolete and ignored; it is not replaced by another character limit.

All values are trimmed of leading and trailing whitespace. When `WIKI_ENABLED=true`, both chat roles (`WIKI_SUPERVISOR_MODEL` and `WIKI_SUBAGENT_MODEL`) are required and have no hardcoded paid default in code or `compose.yaml`. `WIKI_MAINTENANCE_MODEL` is supported only as an independent fallback for either missing chat role; setting `WIKI_SUPERVISOR_MODEL` alone does not populate `WIKI_SUBAGENT_MODEL`.

Never write non-secret runtime settings into the root `.env` file (which is reserved for secrets and not loaded via `env_file` in `compose.yaml`). Export them in the shell interpolated by `compose.yaml` or use an untracked local Compose override, then recreate the `gateway` container so the Go process reads the updated environment at startup:

```bash
read -r -p "Supervisor model id (see GET /api/v1/models): " WIKI_SUPERVISOR_MODEL
read -r -p "Subagent model id (see GET /api/v1/models): " WIKI_SUBAGENT_MODEL
export WIKI_SUPERVISOR_MODEL WIKI_SUBAGENT_MODEL
make gateway
```

Pick model IDs from the live catalog (see the [models reference](../../docs/reference/models.md)). Leave `WIKI_DECISIONS_MODEL` unset to use its default, or export it the same way to override it.

For the full environment variable catalog, see the [configuration reference](../../docs/reference/configuration.md) and [workspace knowledge guide](../../docs/guides/workspace-knowledge.md).

## Subagent lab spike

`cmd/subagent-lab` and `cmd/subagent-lab-load` implement an isolated local feasibility and load harness under `/lab/v1` backed by local SQLite (`modernc.org/sqlite`). It is not the production Envai Teams API.

- Parent and child agents run as goroutines in a single Go process, never OS subprocesses.
- Provider responses on 2xx are capped at 4 MiB per byte read (`io.LimitReader`, permanent non-retried error on overflow), and non-2xx error bodies are bounded and redacted at 4 KiB.
- Architecture, `/lab/v1` endpoints, SQLite schema, budget guards, and recorded run evidence are documented in [`docs/envai-aaas-subagent-lab.md`](../../docs/envai-aaas-subagent-lab.md).

## Internal validation records

The `docs/` directory inside `apps/execution-plane/` holds internal engineering validation reports for specific execution-plane changes. Treat these files as point-in-time verification evidence, not public API contracts or production readiness guarantees:

- [`docs/cost-presence-validation.md`](docs/cost-presence-validation.md) covers distinguishing reported zero cost from unknown/missing provider cost.
- [`docs/protocol-v3-validation.md`](docs/protocol-v3-validation.md) covers ATP v3 selector negotiation, legacy v2 finite replay, and `426` upgrade enforcement.
- [`docs/scaledown-classifier-validation.md`](docs/scaledown-classifier-validation.md) covers `/api/alpha/decisions` classifier routing, pricing, and pre-release calibration gates.
- [`docs/wiki-validation.md`](docs/wiki-validation.md) covers managed wiki queue recovery, CAS/fencing, and execution-plane test coverage.
