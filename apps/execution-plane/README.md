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

The minimal production `gateway` container image does not include the Go toolchain. Local Go builds and tests run either inside the `gateway-dev` toolchain container through the root `Makefile` (which maps the host UID/GID via `WWWUSER` and `WWWGROUP`) or directly on the host with Go `1.26.12`. Do not use `vendor/bin/sail`.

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
- Managed wiki source summary requests (`orchestrator.SummaryRunner`, usage purpose `wiki_summary`) default to `scaledown/summarize` with `provider.only: ["scaledown"]`, `allow_fallbacks: false`. The existing local model catalog is checked before fresh admission; if primary is unavailable, the approved fallback is used only when available. A bounded five-minute process-local availability circuit selects the approved `mistralai/mistral-5-flash` fallback only for subsequent new source intents after primary outcome uncertainty or HTTP 429; `WIKI_SUMMARY_FORCE_FALLBACK=true` explicitly selects fallback for new intents. Fallback routes exclusively to `mistral/zdr`, with `zdr: true`, `require_parameters: true`, and no provider fallback. It uses strict JSON Schema with exactly one `description` string, then stores that string unchanged as canonical plain text. Ordinary Chat and Decisions routing are unaffected.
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
- **Runtime teams and permissions**: `inbox` and `outbox` teams are defined by the Go runtime and cannot be customized by callers. Delegation is foreground. The inbox proposal fanout runs its three proposers in parallel, while the legacy single-child `outbox` delegation remains sequential. In `inbox`, existing-category assignments are indexed and promoted deterministically in Go code (`upsert_raw_reference` and `confirm_inbox_file`) without invoking the `inbox` supervisor or subagent; the managed `inbox` category team runs only when `new_category` is assigned, and it only names and describes the new category. The classifier and the dedicated summary stay outside the team, and the team produces no artifacts. The tool dispatcher enforces the per-phase tool allowlist in addition to the tool schema sent to the model: `inbox` can only index RAW sources and create categories, while `outbox` can rewrite or delete artifacts but cannot create them. The managed wiki flow does not use ordinary editable chat Team or Agent definitions.
- **Deterministic GET vs Decisions QUERY**: `wiki_get_category_index` is deterministic (`all: true`, optional `type` filter, or 1-based inclusive `from`/`to` range) and checks `catalog_revision` on continuation. `wiki_query_category_index` calls `/api/alpha/decisions` (`OPENROUTER_DECISIONS_URL`, `OPENROUTER_ACCOUNT_ID`, `WIKI_DECISIONS_MAX_INPUT_BYTES` default `8388608`) with at most 200 catalog metadata questions per batch, `allow_fallbacks: false`, and no fallback to chat completions. The default `WIKI_QUERY_THRESHOLD` (`0.5`) is an uncalibrated policy threshold and does not guarantee recall; deterministic `GET` remains available to inspect excluded entries.
- **Ordered per-file inbox indexing and summaries**: `internal/wiki/worker.go`, `internal/wiki/classifier.go`, `internal/wiki/summary.go`, and `internal/orchestrator/summary.go` process one snapshotted inbox source at a time in ordinal order with no classification prepass, collective reclassification sweep, or inbox batching:
  1. Reconcile any already-completed RAW reference/confirmation or withdrawal (`recoverInbox`).
  2. Read the current category catalog (`list_categories`).
  3. Classify only that file from its full original Markdown (`Classifier.Classify` rejects `len(documents) > 1`; when the catalog is empty, `NewCategory: true` is assigned without calling `Decisions`; the summary never replaces the full original document in classification).
  4. Begin or recover the durable summary checkpoint (`begin_source_summary` on `wiki_operation_files.source_summary`) and, only when `invoke: true`, call `SummaryRunner.Summarize` against the checksum- and revision-bound source (`ReadSourceBound`) using the checkpoint-bound approved model (primary `scaledown/summarize`, fallback `mistralai/mistral-5-flash`, prompt `WIKI_SUMMARY_PROMPT_VERSION=wiki-summary-v2`, max input `4194304` bytes, no output character limit, non-streaming `Chat` with no tools or truncation; primary returns plain text, fallback strict JSON `description`; complete valid text including paragraph breaks and outer whitespace is stored, hashed, and indexed verbatim, while empty, non-UTF-8, NUL, tool-call, and missing-provenance outputs are rejected), then record `complete_source_summary` or `fail_source_summary`.
  5. When assigned to an active existing category, call `upsert_raw_reference` and `confirm_inbox_file` deterministically in code without running the supervisor or subagent.
  6. Only when `new_category` is assigned, run `ManagedRunner.RunFile`, which routes inbox work to the managed inbox category team (`internal/orchestrator/managed_inbox.go`). The runner reads the entire checksum- and revision-bound OCR Markdown and injects it directly into the leader and into each of three proposers, never as a summary, a truncation, or text forwarded by an LLM. The leader (`WIKI_SUPERVISOR_MODEL`) starts with one foreground `delegate_task`. The initial call always starts exactly three independent, parallel, tool-free proposers with the identical full bound Markdown (stable slots `managed_inbox_proposer_1` to `_3`), and a quorum is two valid proposals. The leader receives the valid proposals plus, for every slot, a safe failure kind, the HTTP status code when known, retry eligibility, and attempts used, limit, and remaining. Valid proposals are cached and never rerun. Only a later explicit `delegate_task` request from the leader can make new calls, and only for failed slots marked retry eligible. Each retry uses that slot's same configured model and the same Markdown, with no critique, no peer round, no fallback, and no replacement agent. A completed but invalid proposal or a known HTTP status below 500 is retry eligible. A 5xx, transport error, or timeout leaves the outcome unknown, so it is not blindly retried. Retries reuse `WIKI_FILE_MAX_ATTEMPTS` (the per-slot cap including the initial call, default `3`) and `WIKI_FILE_TIMEOUT` (the total team deadline, default `3m`). The leader step bound and the deadline can end the file with a technical error when the leader cannot report. With fewer than two valid proposals the leader creates no category: it may retry eligible slots within budget or call `report_problem`. Cancellation of the whole parent or claim still blocks. The leader then chooses or composes one broad, coherent final pair and alone calls the private `new_category(name, description)` tool. The server binds the file and its exact `ready` summary into the existing atomic category and RAW service (`wiki_create_category_with_raw`). The prepared RAW summary is not shown to any model, and code injects it. The worker then confirms and promotes the file deterministically (`recoverInbox`) before moving to the next file with the updated catalog. Existing-category assignments, the classifier, the dedicated `scaledown/summarize` summaries, outbox (leader plus delegated child with its legacy retry and fallback), and the legacy `ready` `wiki-summary-v1` rules are unchanged.
  7. Checkpoint invariants: `source_summary` binds `owner_nonce`, `source_checksum`, `source_revision`, `model`, `prompt_version`, and `invocation_id`; a `ready` description is authoritative over subagent arguments (enforced in Go and PHP `SourceSummaryService::authoritativeDescription`); interrupted `submitting` (`invoke: false`) and `outcome_unknown` checkpoints never replay automatically after claim loss or a new operation with the same workspace/file/source revision and checksum and defer with `provider_outcome_unknown` (no operator reset is implemented); config or source binding mismatches fail closed (completing or failing an in-flight checkpoint binds its stored nonce, source, model, and prompt version, a fresh begin must match the active configuration, and PHP accepts `wiki-summary-v1`, `wiki-summary-v2`, and the configured version only); Existing exact-bound `ready` checkpoints, including `wiki-summary-v1`, are reused without inference and keep their stored prompt version, model, hash, and text; `pending`, `submitting`, `failed`, and `unknown` checkpoints are never reset or reinvoked because the configured policy changed. The classifier and managed inbox prompts use reusable topic-level categories, prefer the best semantically fitting existing category, avoid per-filename, place, year, or legal-identifier categories unless intrinsically durable, do not force unrelated sources into a category, and use no fixed taxonomy; the server-assigned `new_category` is authoritative, and the category description differs from the RAW entry summary; managed-team call consumption for a `new_category` file is as follows. The normal path with no retries still attempts five managed-team Chat calls (two leader, three proposer), in addition to the dedicated summary and any Decisions call. Retries increase leader and slot call consumption, and each retry call is a distinct metered intent. A failed or unknown-outcome call may have been charged for an unknown amount, and an unknown price stays `pending`, never zero. This does not claim live quality or cost efficacy, which need measurement. The leader alone has `report_problem(message)`, available after the initial attempts. It chooses a free-text reason from its observations rather than a fixed offline cause, and zero or one valid proposal is not an immediate hard abort. It ends the file as `failed` without creating a category or a RAW promotion, leaves the source available to a new explicit operation, and never fakes success. The report text must be nonempty, at most 2000 Unicode characters, and free of NUL. That limit does not apply to the full source or the prepared summary. The typed error, logs, and usage carry only the machine code `managed_inbox_reported_problem`. The report text is stored only in the nullable `wiki_operation_files.error_message` column and is exposed only as an optional top-level `reported_problems: [{file_id, message}]` on the owner `GET /api/v1/workspaces/{workspace_id}/wiki/operations/{operation_id}` response. The field is omitted when there is none, and it is absent from `POST` and non-owner responses. The message is a human report of what the leader observed, not a verified provider diagnosis. Free text never enters shared `phase_results`, webhook, usage, spool, event, or completion payloads. The existing terminal webhook keeps its static failed code, so consumers follow up with the owner `GET`. Schema scope: the admission marker itself adds no new schema. The reported-problem feature does add one new incremental Laravel migration for the nullable `wiki_operation_files.error_message` column, with a 2000 character length check on PostgreSQL. It must be applied before the updated consumers run, in a future release. This documentation change does not run or deploy it. Usage agent IDs are unchanged (`managed_inbox_leader`, `managed_inbox_proposer_1`, `managed_inbox_proposer_2`, `managed_inbox_proposer_3`); summary text is omitted from the usage ledger, Redis spool, and `chat_events` traces; confirmed outbox source deletion clears all `source_summary` checkpoints for that source.
- **RAW immutability and artifact CAS**: RAW sources are immutable, and every read rechecks current ownership and lifecycle even through legacy tools. Reserved managed wiki namespaces remain blocked when `WIKI_ENABLED=false`. Artifacts use stable identities, compare-and-swap (CAS) revisions, fenced leases, and idempotent receipts; category reference updates are queued asynchronously.
- **Required FFS protocol version**: branch `feat/envai-wiki-managed-v1` of `digitalygo/fake-filesystem-for-agents`, commit `16b3781b03a1b0faf05c7d7b41fd2cd87160dfde`. Having that commit in source control does not imply a deployed environment has already upgraded its FFS service.

### Wiki role models

Managed Wiki starts automatically when the gateway has the OpenRouter API key, FFS URL, and all three scoped service tokens. Set `WIKI_ENABLED=false` to force it off, or `true` to require the complete configuration. The control-plane URL defaults to `http://control-plane`; verify that the control-plane and gateway both have the required Wiki settings before enabling a dedicated deployment. Load the chat model catalog before starting the managed worker.

| Override | Managed role | Default model | Requested OpenRouter reasoning |
|---|---|---|---|
| `WIKI_SUPERVISOR_MODEL` | Inbox category leader and outbox supervisor | `openai/gpt-6.2-sol` | `medium` |
| `WIKI_SUBAGENT_MODEL` | Delegated outbox child | `mistralai/mistral-5-flash` | `high` |
| `WIKI_INBOX_PROPOSER_1_MODEL` | Inbox proposer 1 | `meta/muse-ember-1.1` | `medium` |
| `WIKI_INBOX_PROPOSER_2_MODEL` | Inbox proposer 2 | `mistralai/mistral-5-flash` | `high` |
| `WIKI_INBOX_PROPOSER_3_MODEL` | Inbox proposer 3 | `deepseek/deepseek-v4.1-flash-1214` | `high` |
| `WIKI_FALLBACK_SUBAGENT_MODEL` | Outbox fallback only | `deepseek/deepseek-v4.1-flash-1214` | `max` |

The [OpenRouter model catalog](https://openrouter.ai/api/v1/models) lists the supported levels per model. The Mistral and DeepSeek proposers use their supported default `high` instead of `medium`, which those models don't advertise. The ordinary Mistral subagent also uses `high` because it doesn't advertise `xhigh`. The DeepSeek fallback uses `max`, which [OpenRouter documents](https://openrouter.ai/docs/guides/best-practices/reasoning-tokens#reasoning-effort-level) as the same allocation as `xhigh`. [Muse Ember 1.1](https://openrouter.ai/meta/muse-ember-1.1) is not available through EU in-region routing; deployments that use the EU-only OpenRouter endpoint need a proposer 1 override. Managed tool conversations keep any provider reasoning only in the current request history, never in persisted chat data.

Choosing a different model for a role leaves reasoning to that provider. An unset proposer uses its own default unless an installation overrides the outbox child model, in which case unspecified proposers keep inheriting that override. The compatibility setting `WIKI_MAINTENANCE_MODEL` applies independently to the supervisor and outbox child only when the corresponding role override is empty. Explicit role choices take precedence, and no setting changes customer chat teams. The requested model and the model actually served are tracked separately.

`WIKI_DECISIONS_MODEL` defaults to `openai/gpt-6-luna-decisions` on `/api/alpha/decisions`. `WIKI_SUMMARY_MODEL` remains fixed at primary `scaledown/summarize`, with fallback `mistralai/mistral-5-flash` and default prompt version `wiki-summary-v2`; `WIKI_SUMMARY_FORCE_FALLBACK` defaults to false (operator override for new source intents only). A restart resets the in-memory cooldown but not durable source checkpoint bindings; its input limit defaults to 4 MiB. Decisions and summary do not inherit any of the chat role reasoning values.

See the [configuration reference](../../docs/reference/configuration.md), [models reference](../../docs/reference/models.md) and [workspace knowledge guide](../../docs/guides/workspace-knowledge.md).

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
