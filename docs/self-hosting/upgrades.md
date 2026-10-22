# Upgrades and rollouts

This guide explains how to upgrade a self-hosted Envai Teams deployment across releases, apply schema migrations and PostgreSQL grants safely, drain active turns, and handle rollbacks.

## Release SemVer versus wire contract version

Envai Teams separates container release tags from the HTTP wire contract version:

- **Release SemVer**: GitHub releases use `vX.Y.Z`, `vX.Y.Z-alpha.N`, or `vX.Y.Z-beta.N`. Publishing a release builds, scans, and pushes matched `control-plane`, `execution-plane`, and `edge` images in GitHub Container Registry. The workflow does not configure an image signer or attestation step. Always deploy all three components from the same release tag using their immutable `@sha256:...` digests.
- **Wire contract version**: Public Agent Team Protocol (ATP) and managed wiki routes negotiate an integer contract version via `X-Envai-Contract-Version: 3` and the `/api/v1/atp/v3/*` route namespace (see [Agent Team Protocol](../agent-team-protocol.md) and [Wiki V1 verification and review guide](../wiki-verification.md)). The contract version changes only when the public wire protocol makes an explicit breaking transition, not on every SemVer release.

Before rolling out a release that requires contract version `3`, update your client integrations and SDKs (PHP, Go, Python, and TypeScript) so they send `X-Envai-Contract-Version: 3`, verify the `X-Envai-Contract-Version: 3` response header on `2xx` responses, call `/api/v1/atp/v3/chats/*` rather than legacy `/api/v1/chats/*` mutation paths, and accept `null` for unknown USD cost fields.

## Pre-upgrade checklist

Complete these checks before stopping or replacing running containers:

1. **Inspect new migrations**: Review every file added under `apps/control-plane/database/migrations/` between your currently deployed tag and the target release tag. `2026_08_23_000001_seed_default_team.php` is inert, and demo fixtures live in the local-only, explicitly invoked `Database\Seeders\DemoTeamSeeder` (see [Production deployment](deployment.md)).
2. **Audit Go SQL queries against PostgreSQL grants**: Inspect changes under `apps/execution-plane/internal/` for new tables, columns, or `ON CONFLICT` / `FOR UPDATE` clauses. Because the Go gateway never runs DDL and has no wildcard table privileges, any new table or column accessed by Go must be added to your PostgreSQL runtime role grant script before starting the new gateway image.
3. **Back up durable stores**: Take a fresh backup of the control-plane PostgreSQL database (and the separate fake-filesystem database, if deployed) plus any private S3 buckets. Verify that your current `APP_KEY` and `EXECUTION_SIGNING_KEK` secrets are backed up alongside the database snapshot. Do not snapshot or back up Redis.
4. **Verify `EXECUTION_USAGE_REDIS_PREFIX`**: Confirm your gateway deployment configuration explicitly defines `EXECUTION_USAGE_REDIS_PREFIX` (shared by all gateway replicas in that environment) and that the shared Redis instance runs without persistence and with `maxmemory-policy noeviction`.

## Draining active work and retiring legacy disk spools

When a `gateway` process receives `SIGTERM`, it enters `coordinateShutdown`:

1. It marks the chat manager as draining (`BeginDrain()`), causing new turn requests to return `503 Service Unavailable` (`gateway_draining`).
2. It interrupts in-flight turns on that replica (`InterruptActiveTurns()`), closes open SSE streams (`CloseStreams()`), and waits up to 10 seconds for the HTTP server to finish active handlers.
3. It cancels the background usage-recovery, turn-recovery, and managed-wiki loops (waiting up to 15 seconds for an active wiki worker step before releasing the process and letting the durable PostgreSQL lease expire).

### Retiring `EXECUTION_USAGE_SPOOL_DIR` volumes

Older gateway versions wrote pending usage and terminal observations to a local filesystem directory (`EXECUTION_USAGE_SPOOL_DIR`). Current releases replace that directory with the shared Redis spool (`EXECUTION_USAGE_REDIS_PREFIX`) as documented in [Execution usage and turn recovery](../execution-usage-recovery.md).

> [!warning]
> The current gateway binary does not import or read legacy disk spool files from `EXECUTION_USAGE_SPOOL_DIR`. Before retiring old gateway containers or deleting their spool volumes, stop new turn admission on the old replicas and allow the old version to drain and reconcile all pending disk files into PostgreSQL. Never delete unresolved disk spool evidence during rollout.

## Step-by-step upgrade sequence

Run upgrades with application consumers stopped during schema and privilege changes so old and new binaries never race against partially migrated tables or missing grants:

1. **Stop admission and scale down consumers**: Stop or scale to zero the `gateway`, `queue-worker`, `scheduler`, and `control-plane` (`CONTAINER_ROLE=app`) services so no active turns, queue jobs, or scheduled commands run during migration.
2. **Migrate the fake filesystem database (if deployed)**: If you run `digitalygo/fake-filesystem-for-agents` and the target release updates its schema, connect to the fake-filesystem database as its migration role, ensure `ALTER DEFAULT PRIVILEGES` is set for the runtime role, run the pinned one-shot `goose` migration container, and apply the post-migration grant repair block on `ALL TABLES` and `ALL SEQUENCES` in `SCHEMA public` (see [docs/envai-aaas-postgres-redis-deployment.md](../envai-aaas-postgres-redis-deployment.md)).
3. **Run control-plane Laravel migrations**: Run a one-shot container from the new pinned `ghcr.io/digitalygo/envai-teams-control-plane@sha256:...` digest with `CONTAINER_ROLE=migrate` (which executes `php artisan migrate --force --no-interaction`) using the Laravel schema-owner PostgreSQL credentials. Ensure migration `2026_10_13_100002_create_execution_turn_journal` and all subsequent release migrations complete cleanly before proceeding.
4. **Apply updated Go PostgreSQL grants**: Connect to the control-plane database and execute the idempotent `GRANT` statements for the Go runtime role covering all tables and columns required by the target release (see the grant matrix in [Production deployment](deployment.md) and [Execution usage and turn recovery](../execution-usage-recovery.md)).
5. **Start the control plane and workers**: Start the new pinned `control-plane` image for `CONTAINER_ROLE=app`, `CONTAINER_ROLE=queue-worker`, and `CONTAINER_ROLE=scheduler`.
6. **Start the execution gateway and edge proxy**: Start the new pinned `execution-plane` and `edge` images. Verify that the gateway passes its startup Redis spool probe and begins listening on `:8081`.
7. **Sync the model catalog and verify probes**: Run `php artisan models:sync-openrouter` in the control-plane `app` container and run the post-deploy checks from [Production deployment](deployment.md).

## Next alpha: shared conversion and chat attachments

The next release adds private chat attachments and improves Wiki PDF preparation and managed-file retry. Execution remains ATP contract `3`. Update coordinated SDKs before enabling attachments and check the `chat_attachments` capability. Wiki operation file outcomes also support `deferred`: that assignment could not complete, while its converted source remains resumable in inbox without repeating OCR. Deferred files count toward failed phases; pending/running files still prohibit terminal completion.

Apply `2026_10_15_100000_add_chat_attachments_and_wiki_attempts` and `2026_10_20_000001_add_original_file_pipeline_metadata` after existing migrations and before starting new consumers. The first adds chat-owned conversion inputs, immutable message snapshots, active attempt authority and persisted retry state. The second adds private accepted-input snapshots, the Wiki upload processing mode and the `not_required` conversion state for original-only sources. Existing Wiki identities and legacy converted records are preserved. Do not roll back the schema after creating chat-owned jobs or accepted snapshots: retire those obligations first or retain the additive schema when rolling back binaries.

Grant the actual provisioned Go runtime role only the additional DML it uses:

```sql
GRANT SELECT ON chat_attachments, chat_message_inputs TO :"runtime_role";
GRANT UPDATE (attached_at, expires_at, updated_at) ON chat_attachments TO :"runtime_role";
GRANT UPDATE (accepted_at, updated_at) ON chat_message_inputs TO :"runtime_role";
GRANT SELECT, INSERT, UPDATE ON wiki_file_attempts TO :"runtime_role";
```

Existing scoped access on Wiki operations/files must cover `retry_state`, `active_attempt_id` and `attempt_fence`; extend column-restricted grants where needed. Go still performs no DDL/deletion; `chats` retains its existing column-only update grant. Cleanup remains Laravel work.

Leave `CHAT_ATTACHMENTS_ENABLED=false` until both planes, grants, private storage and SDKs are ready. New native uploads need no queue or scheduler, although legacy conversion obligations still use both. Configure the internal token and limits in [chat attachments](../guides/chat-attachments.md). Rebuilt PHP images require `qpdf` for legacy PDF preparation. No FFS schema or new managed namespace is needed for chat attachments. Native file transport requires a current model catalog with `architecture.input_modalities`; the gateway fails closed before paid transport when a model lacks the required modality.

Wiki retries use the configured primary and optional `WIKI_FALLBACK_SUBAGENT_MODEL`, with no implicit paid fallback model. Defaults: `WIKI_FILE_MAX_ATTEMPTS=3`, `WIKI_FILE_TIMEOUT=3m`, `WIKI_RETRY_BACKOFF=1s`, `WIKI_FALLBACK_COOLDOWN=30s`, `WIKI_CIRCUIT_FAILURES=3`. Successful fallback persists for subsequent documents in the same operation. Its failure schedules cooldown before returning to primary. Generic HTTP 400, document/policy/ownership errors and credential rejection do not alternate models. Supervisor unavailability reports `wiki_orchestrator_unavailable` without paid probes. Reconciliation precedes retry/exhaustion, preserving committed RAW and pending cost evidence.

## Resumed inbox direct indexing and source summaries

For releases that include direct per-file inbox indexing and durable source summaries (`feature/wiki-direct-indexing-summaries`):

1. **Apply migration `2026_10_19_000001_add_source_summary_to_wiki_operation_files` before starting consumers**: Run the control-plane migration step (`CONTAINER_ROLE=migrate`) after `2026_10_15_100000_add_chat_attachments_and_wiki_attempts` and before starting updated `control-plane`, `queue-worker`, `scheduler`, or `gateway` replicas. The migration adds the nullable `jsonb` column `source_summary` on `wiki_operation_files`.
2. **Preserve historical migrations and keep demo seeding local**: Do not modify historical migrations. `2026_08_23_000001_seed_default_team.php` is inert in every environment; demo rows come only from the local-only, explicitly invoked `Database\Seeders\DemoTeamSeeder`, which preserves existing rows and never runs during `migrate` or application startup.
3. **PostgreSQL grants**: Because the Go gateway reads and mutates `wiki_operation_files.source_summary` exclusively through the internal control-plane dispatch endpoint (`/api/v1/internal/wiki/dispatch` handled by `SourceSummaryService`) rather than direct Go SQL queries, no additional Go runtime role grant is needed for `source_summary`.
4. **Align summary configuration across PHP and Go**: Keep `WIKI_SUMMARY_MODEL=scaledown/summarize` (fixed approved model; any other value fails closed), `WIKI_SUMMARY_PROMPT_VERSION=wiki-summary-v2` (`1..64` chars; `wiki-summary-v1` for earlier releases) and `WIKI_SUMMARY_MAX_INPUT_BYTES=4194304` (Go) aligned across `control-plane`, `queue-worker`, `scheduler`, and `gateway`. Mismatched model or prompt version values between planes fail closed, and a fresh begin that does not match the active configuration fails closed (`summary_configuration_invalid`, `summary_binding_mismatch`).
5. **Summary policy v2**: New generations use `wiki-summary-v2` and no output character limit; complete valid summary text, including paragraph breaks and outer whitespace, is stored, hashed, and indexed verbatim. `WIKI_SUMMARY_MAX_DESCRIPTION_CHARS` is removed; new runtimes ignore it, and it is not replaced by another limit. Existing `ready` `wiki-summary-v1` checkpoints are reused without inference and keep their stored prompt version, model, hash, and text; existing `submitting`, `failed`, and `outcome_unknown` checkpoints are never reset or reinvoked because the configured policy changed. The control plane accepts `wiki-summary-v1`, `wiki-summary-v2`, and the configured version only. Completing or failing an in-flight checkpoint binds its stored nonce, source, model, and prompt version, and wrongly supplied bindings still fail. No schema migration is required, and no previously failed work is claimed to be repaired. Swarm source prepared separately keeps existing image pins and requires new application images before any later authorized deployment.
6. **Summary checkpoint recovery and deletion**: Each `source_summary` checkpoint binds `owner_nonce`, `source_checksum`, `source_revision`, `model`, `prompt_version`, and `invocation_id`. A `ready` checkpoint survives process restarts, is reused without a second paid call, and is authoritative over worker or subagent arguments. An interrupted `submitting` (`invoke=false` on a subsequent claim) or `outcome_unknown` checkpoint is non-replayable after claim loss and defers the file with `provider_outcome_unknown`; no operator reset endpoint or command is implemented. Summary text is never stored in the usage ledger, Redis spool, or traces, and confirmed outbox source deletion clears all `source_summary` checkpoints for that source. Applying the migration does not trigger live paid calls, production deployments, or customer corpus retries.

## Client behavior across gateway restarts

Understand what survives a gateway restart and what clients must handle themselves:

- **Conversation context and metadata**: Persisted `chat_contexts`, `chat_events` (sanitized metadata only), `completions`, and `execution_turn_journal` rows live in PostgreSQL. When a client sends the next message to an existing chat after a gateway upgrade, the gateway rehydrates the conversation context from `chat_contexts` and resumes the chat history.
- **Interrupted turns**: If a turn was running when its gateway owner shut down or lost its 90-second lease (`execution_turn_journal`), the recovery loop reconciles any surviving Redis spool evidence and commits a single immutable terminal snapshot in PostgreSQL (`turn.completed` if a known completion observation existed, or `turn.failed` when interrupted without a final result).
- **Bounded SSE replay (`?after=<seq>`)**: The 10,000-event SSE replay buffer (`GET /api/v1/atp/v3/chats/{chat_id}/events?after=<seq>`) is held in gateway memory while a chat is resident. A gateway restart clears that in-memory buffer, and neither `completions` nor `execution_turn_journal` stores prompt or assistant response text. Clients that require durable full-text transcripts across server restarts must persist streamed `agent.text.done` (or `agent.text.delta`) events in their own storage.
- **Per-chat in-memory filesystem fallback**: If `FAKESYSTEM_API_URL` is unset, any files written to `/wiki`, `/skills`, or `/MEMORY.md` live only in gateway process memory and are lost when the gateway container restarts.

## Enabling feature-gated subsystems during an upgrade

Text-only agent teams do not require the managed wiki or document conversion pipeline (`WIKI_ENABLED=false`). If you plan to enable `WIKI_ENABLED=true` during an upgrade, do not copy unverified placeholder values into your environment. Complete the subsystem gates documented in [Wiki V1 integration](../wiki.md), [Wiki document conversion](../wiki-conversion.md), [Wiki V1 verification and review guide](../wiki-verification.md), and [apps/execution-plane/README.md](../../apps/execution-plane/README.md):

- **Managed fake filesystem**: Deploy the compatible `fake-filesystem-for-agents` service supporting artifact CAS revisions, lease fencing, and current-source RAW read gates, and configure `FAKESYSTEM_API_URL`, `WIKI_FFS_SERVICE_TOKEN`, `FAKESYSTEM_MANAGED_TOKEN`, and `FAKESYSTEM_OUTBOX_TOKEN`. Existing unmanaged Markdown in the filesystem is not automatically adopted as an uploaded source; inventory and import or quarantine it explicitly.
- **Private S3 storage and asynchronous queues**: Configure `WIKI_SOURCE_DISK=s3` with private S3 credentials (`AWS_*`) for original source files and temporary conversion transport spools, and set `QUEUE_CONNECTION` to one of the allowed asynchronous drivers (`database`, `redis`, `sqs`, or `beanstalkd`) with `CONTAINER_ROLE=queue-worker` and `CONTAINER_ROLE=scheduler` active. The shared Redis is non-persistent, so using it as the queue backend does not preserve queued jobs across a restart; use the `database` queue or another persistent backend you already operate if you need that.
- **Explicit role, classifier, and summary models**: Set `WIKI_SUPERVISOR_MODEL`, `WIKI_SUBAGENT_MODEL`, and `WIKI_DECISIONS_MODEL` (defaults to `openai/gpt-6-luna-decisions` on `/api/alpha/decisions`) in the gateway environment, keep `WIKI_SUMMARY_MODEL` at the fixed approved `scaledown/summarize` model (`WIKI_SUMMARY_PROMPT_VERSION=wiki-summary-v2`, `WIKI_SUMMARY_MAX_INPUT_BYTES=4194304`; `WIKI_SUMMARY_MAX_DESCRIPTION_CHARS` is obsolete and can be removed), and verify your OpenRouter account has access to the configured supervisor, subagent, and Decisions models under the shared 37-provider allowlist (which includes canonical `scaledown` alongside the original 36 trusted providers) and to `scaledown/summarize` under its narrower dedicated `provider.only: ["scaledown"]`, `allow_fallbacks: false` routing policy.
- **OCR and audio transcription gates**: PDF/DOCX conversion (`mistral-ocr-latest`) and MP3/MP4 transcription (ElevenLabs `scribe_v2`) default to `WIKI_MISTRAL_LIMITS_VERIFIED=false` and `WIKI_ELEVENLABS_LIMITS_VERIFIED=false` and fail closed before paid submission. Verify provider account limits, configure the dedicated ElevenLabs HMAC webhook (`POST /api/v1/wiki/providers/elevenlabs/callback`), and confirm live callback delivery before setting those verification flags to `true`.

## Rollback procedures and limitations

- **No automatic `down()` migrations in production**: Never run `php artisan migrate:rollback` or `migrate:fresh` against a production database. Several migrations drop or reshape columns and tables irreversibly.
- **Image-only rollback**: If a release introduced no schema changes (or only additive, backward-compatible schema changes) and you need to revert to the previous version, stop the application replicas, redeploy the previous release's pinned `@sha256:...` digests for `control-plane`, `execution-plane`, and `edge`, and verify that the Go runtime role grants still match the reverted binary.
- **Database restore rollback**: If an upgrade applied an incompatible schema migration that cannot be served by the previous binary, stop all application replicas, evaluate any new turns or records written since the upgrade window began, restore your pre-upgrade PostgreSQL backup, and re-verify the Go runtime role grants and the `media_storage_objects` journal.
- **Never restore Redis**: Do not restore Redis from a snapshot during a rollback. Leave Redis running without persistence; `api-keys:sync-deny-list` repopulates the `jti` denylist from PostgreSQL, and any in-flight media generations whose volatile unwrap keys were lost fail closed as designed.
- **Preserve managed wiki access restrictions**: If managed wiki sources were withdrawn or deleted before a rollback, rollback must not reopen public or agent read access to withdrawn RAW paths or tombstoned sources.
