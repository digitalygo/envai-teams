# Wiki V1 integration

**Status:** Current technical specification for Wiki V1 source lifecycle, queued inbox/outbox/sync operations, catalog reads, usage cost reporting, and `envai-webhook-v1` signature verification. For guide and reference material, see the [documentation index](index.md), [workspace knowledge](guides/workspace-knowledge.md), [API reference](reference/api.md), [wiki document conversion](wiki-conversion.md), and [wiki verification](wiki-verification.md).

The public contract is `packages/contracts/openapi.yaml`; `wiki.json` describes public metadata and the discriminated webhook union. `fixtures/wiki` contains synthetic, cross-repository examples and the exact-byte Ed25519 signature vector. PHP, Go, Python and TypeScript SDKs expose the same public wiki contract and default to explicit contract 3.

## Document lifecycle

1. POST `/api/v1/workspaces/{workspace_id}/files/sources`, multipart field `file`, with a stable `Idempotency-Key`. The original is acquired durably before HTTP 202. The response contains `file_id`, `conversion.status=queued` and `indexing.status=pending_conversion`. Optional `processing=original` stages the private original in `inbox` with `conversion.status=not_required`, `indexing.status=pending` and no conversion job or automatic analysis.
2. Poll GET `/files/sources/{file_id}`. A completed conversion moves the document to `inbox`; it does not index it, start a wiki run or emit `wiki.inbox.file.processed`.
3. Explicitly POST `/wiki/inbox/runs` with `webhook_url` and a new `Idempotency-Key`. Processing emits one logical `wiki.inbox.file.processed` only after the RAW and catalog transition is committed.
4. POST `/wiki/outbox/files` with `{file_id}` to withdraw immediately. Staging removes RAW visibility and references without starting a team, changing artifacts or emitting a wiki event. Conversion completion and delayed inbox retries cannot restore the withdrawn source.
5. Explicitly POST `/wiki/outbox/runs` to clean artifacts and delete the original and Markdown. `wiki.outbox.file.deleted` follows confirmation of both deletes.
6. POST `/wiki/syncs` runs inbox then outbox; a failed first phase does not skip the second. Outbox is snapshotted when its phase starts. New uploads after an inbox snapshot wait for a later run.

Paths above are relative to `/api/v1/workspaces/{workspace_id}` except where fully specified. All metadata responses use `{data: ...}`. Source status retains scoped tombstones. Original download at GET `/files/sources/{file_id}/download` checks current RAW visibility; it is not a public S3 URL.

Supported originals: MD/TXT, CSV, XLSX, PDF/DOCX via `mistral-ocr-latest`, MP3 and MP4 audio via direct ElevenLabs `scribe_v2`. MP4 has no frame analysis. The inclusive original limit is 1,000,000,000 bytes. There is no independent application duration limit. Provider limitations and incomplete conversion are explicit errors, never silent truncation. Stream large uploads from a local file; align proxy/PHP request-size and timeout settings with this limit.

## Queue, replay and status

A workspace has at most one active operation and 20 waiting operations. `batch_sizes.inbox` (default 25) and `batch_sizes.outbox` (default 10) are captured in each operation and configurable server-side; `batch_sizes.inbox` is preserved for wire compatibility and ignored by singleton inbox processing (`batch_index=0`, with no inbox prepass, sweep, or batching), whereas the finite outbox snapshot may span multiple batches. Every managed delegation is foreground. Documents and the outbox child run sequentially, while the three initial inbox proposals for a `new_category` file run in parallel.

Operation starts require `Idempotency-Key`. Identical replay returns the original operation, even when the queue is full; a reused key with a different payload returns 409 `idempotency_conflict`. The recipient is not replaced by replay. Capacity rejection is 429 `wiki_queue_full`, with `Retry-After: 30`; this is a retry hint, not a reservation. At most three technical attempts are permitted; ambiguous paid provider submissions must be reconciled rather than blindly repeated.

Inbox admission marker: the existing `wiki_operations.retry_state` gains a metadata-only `InboxAdmitted` (`inbox_admitted`) map of file IDs, with no new table, schema, API or grant. The backend records admission durably after a valid bound-source read and before the first team provider call. When the same operation and file is reclaimed, the worker first reconciles an already-applied category or RAW transition. Without a confirmed outcome, a stored marker blocks any new model call and source reread and preserves the deferred status; the marker is never cleared after an uncertain save. Another file or a new explicit operation is independent, and legacy outbox state updates preserve the marker. This closes accidental whole-team replay after a deferred quorum failure and a later operation reclaim. It does not change the two-valid-proposal quorum or the no-critique and no-fallback rules, and it adds no automatic paid-call replay. The marker blocks only automatic whole-team replay on reclaim. An explicit leader retry of eligible slots within a running attempt is a separate, bounded mechanism. Scoped source verification and remaining integration limits are recorded in the [three-proposer implementation plan](../substrate/traces/plans/2026-10-25-inbox-category-proposal-team.md).

GET `/wiki/operations/{operation_id}` reports `queued|running|completed|failed`, phase counts, per-file outcomes, captured batch sizes and the latest cost projection. A withdrawn inbox source counts as `withdrawn`, not a processing error. When the leader reports a problem for a file, the owner response can also carry the optional top-level `reported_problems: [{file_id, message}]` (see below). An empty operation succeeds without AI calls and still gets one terminal event. Already completed files remain valid when another file makes the operation fail.

## Catalog and managed storage

GET `/wiki/categories` returns category IDs, names, descriptions and the workspace catalog revision. GET `/wiki/categories/{category_id}/index` is deterministic and does not call AI. Choose `all=true` or inclusive `from` and `to` starting at 1; `type=raw|artifact` filters entries and omission includes both. Ordering is `inserted_at`, then `entry_id`. Counts and requested/actual ranges are explicit; an out-of-range page is empty, and a full read cannot silently truncate.

Pass `catalog_revision` on subsequent pages. Mutation returns 409 `catalog_revision_changed`; restart the read. A prior revision never authorizes reading a withdrawn RAW. GET remains the exhaustive path when probabilistic Decisions QUERY excludes an entry.

Artifact creation/editing, CAS, asynchronous reference requests, Decisions QUERY and inbox/outbox confirmation are internal actor-bound runtime capabilities in V1. They are not public writer APIs. Authorized, project-scoped read-only projections of protected managed wiki namespaces are available through the existing workspace files GET endpoints; generic create, update, delete and conversion operations remain denied. Markdown authority remains in the existing FFS; application records are catalog/lifecycle metadata. Older retrieval context can produce new artifacts after withdrawal, but cannot read or reindex the withdrawn RAW.

The `/wiki` root projects `raw`, `artifacts` and `outbox` directories without requiring physical directories. `/wiki/raw` exposes functional source metadata in `wiki_sources` and standard descriptors only for non-withdrawn RAW; pending and inbox sources have no readable content. `/wiki/artifacts` lists every live artifact from domain records and managed storage, not only catalog references. `/wiki/outbox` exposes lifecycle metadata only, with no entries or content. Real file descriptors carry a `wiki` object with kind, id, revision, status and available timestamps. The SDK preserves these optional wire keys in `extra`. Reads verify workspace and project scope, catalog and inventory revisions, handles, paths, revisions and checksums; budget or revision conflicts are explicit errors. Downloads stream Markdown with repeated current-state gates, private no-store headers and verified checksums at completion.

## Costs are independent of functional outcomes

`billing.status` is `inactive`. `usage_cost` describes tracked provider consumption, never a customer price or charge. `status=complete` requires a closed scope with no unpriced invocation. Pending costs retain `totals=null`; `priced_subtotals` contains only the known portion. Amounts are decimal strings grouped by original currency. Never add different currencies, round prematurely, apply FX or change an unknown amount to zero.

`basis=reported|calculated|mixed|none` distinguishes provider reports from versioned-tariff calculations. A genuinely empty scope has `invocation_count=0`, `basis=none`, `totals=[]` and `priced_subtotals=[]`. Conversion costs belong to upload; inbox does not add them again. Sync unites phase invocations. Polling, HTTP replay and event redelivery are not additional AI calls.

`revision` and `as_of` identify a snapshot. A successful operation may have pending costs; failure may have positive costs. Late reconciliation changes GET usage metadata only. It does not change terminal event bytes, status, `finished_at` or event identity and does not emit a second terminal.

OpenAPI 3.0 and ATP 3 represent unknown provider amounts as null under explicit negotiation. Send `X-Envai-Contract-Version: 3` and require the success acknowledgment before decoding. ATP uses `/api/v1/atp/v3`; the namespace prevents an old backend from accepting new-contract work by ignoring headers. Legacy clients retain finite truthful numeric history/replay only; new mutations and incompatible pages/tails return 426 `contract_upgrade_required` before effects or partial output. All authenticated wiki/source endpoints require contract 3. Callback HMAC, internal service signatures and public JWKS are unchanged. Billing remains inactive.

## Signed outgoing webhooks

Common fields: `schema_version="1"`, `event_id`, `event_type`, `workspace_id`, `operation_id`, `occurred_at`.

- `wiki.inbox.file.processed`: `file_id`, monotonic `source_revision`, `canonical_raw_path`, `availability="raw"` at transition time.
- `wiki.outbox.file.deleted`: `file_id`, `source_revision`, nullable `previous_canonical_raw_path`, `lifecycle="deleted"`.
- `wiki.inbox|outbox|sync.completed|failed`: matching `status`, `phases`, `finished_at`, inactive `billing` and immutable `usage_cost` snapshot. Exactly one logical terminal per operation.

File events do not claim final operation cost. Delivery order is not guaranteed. A late `processed` must never reverse a later revision or a deleted tombstone. Before an application reads a source or runs a downstream workflow, fetch current source status and handle withdrawal/404. Downstream workflows have their own lifecycle and consumption.

Each attempt sends exactly one of each header:

- `Envai-Webhook-Id`: logical event ID
- `Envai-Webhook-Timestamp`: canonical positive decimal Unix seconds for this delivery attempt
- `Envai-Webhook-Key-Id`: trusted Ed25519 `kid`
- `Envai-Webhook-Signature`: unpadded canonical base64url of the detached 64-byte signature

The UTF-8 signing input is the following concatenation, with LF separators and no final LF:

```text
envai-webhook-v1\n{kid}\n{event_id}\n{timestamp}\n{lowercase_sha256_hex_of_exact_raw_body}
```

Never parse/reserialize the body before signature verification. Reject missing/duplicate/malformed signing headers, non-Ed25519 keys, invalid signature, wrong expected workspace and a delivery timestamp more than 300 seconds in the past or future. Resolve keys only from configured Envai origin `/.well-known/wiki-webhook-jwks.json`, never a payload URL. Cache public JWKS for 300 seconds and refresh once on unknown `kid`. The route publishes existing signing keys; it does not create credentials. Protocol domain separation prevents treating JWT/client-tool signatures as wiki signatures.

A retry retains the identical body/event ID but gets a fresh signed delivery timestamp, so old events can be delivered legitimately. The signature replay window does not replace durable event deduplication. HTTPS delivery validates every A/AAAA target and pins the resolved connection, blocks private/loopback/link-local/metadata targets and redirects, and repeats DNS validation on each attempt. Delivery retries never restart document work.

Commit a verified, scoped receipt and durable application work before acknowledging with 2xx. Deduplication key is connection + workspace + event ID; same ID with different payload is a collision. Do not perform remote side effects inside the HTTP receipt transaction. A generic process-local callback/claim cannot promise exactly-once external effects. The SDK transactional inbox adapters commit a receipt and local application-outbox insertion together: a crash before commit leaves both absent and safely retryable; after commit a retry is a duplicate. Existing generic webhook manager integrations must reconcile historical abandoned claims before migration rather than assuming a time-based reclaim makes external effects safe.

The ElevenLabs callback is a separate inbound provider protocol with its own HMAC, keys and event contract. A transcript callback is not a wiki file-processed event.

## Rollout and verification

Deploy only after FFS identity/CAS/fencing, current-source read gates, durable operation recovery and invocation recording are enabled together. Rollback must preserve RAW tombstone restrictions. Existing Markdown must be inventoried and explicitly imported or quarantined; it is not automatically an uploaded source with an invented S3 original.

Fixtures are synthetic and do not prove a production provider account, quota or deployed FFS version. Test local/provider fakes and database races first. Provider smoke calls, credential provisioning, production migrations and deployment require separate authorization. No billing, settlement or retroactive customer charges are part of this implementation.

## Durable terminal metadata on completion GET

The existing owner/workspace/chat-scoped completion GET may include `terminal_snapshot`: an immutable object with `event_id`, `occurred_at`, `event_type` (`turn.completed`, `turn.cancelled` or `turn.failed`) and `data`. Legacy records may omit it or return null. The data is terminal metadata only: `turn_id`, usage/cost, optional chat lifetime totals (`chat_usage`, `chat_cost`) and the applicable finish reason, cancellation reason or sanitized failure code/message. The chat totals use ATP usage fields with nullable USD costs and are frozen before the journal write, like the rest of the terminal data. Older crash-recovered snapshots may omit chat totals or have a smaller metadata set. The snapshot is not an ATP replay envelope and does not contain or recover assistant response text, input text or streamed deltas.

Late provider-cost reconciliation can advance the completion's current `usage_cost.revision` and `cost_usd` without altering snapshot identity, occurrence time or data. Read current costs from the completion, not from the immutable historical snapshot. For a tracked scope, legacy `cost_usd` is populated only for a complete USD-only total, or zero for a closed scope with no invocations; pending and non-USD/mixed-currency totals remain null. Historical records without a tracked scope preserve their existing legacy value. No currency conversion or customer charge is implied.

## Source conversion diagnostics

Source metadata may include `conversion.error_code` (sanitized machine code or null), `conversion.recoverable` (boolean) and `conversion.next_retry_at` (timestamp or null). `recoverable` is true only while an automatic technical recovery is durably scheduled and currently eligible, with attempts remaining and a source that has not completed or been withdrawn. The timestamp exposes that actual retry schedule. Initial queued work, healthy running, completed or withdrawn sources, terminal failures and exhausted retries report false/null. These fields do not promise operator repair or reveal raw provider responses. Older responses may omit the diagnostics. Example error codes include `provider_limit_exceeded`, `audio_track_missing` and `ffs_document_resource_limit`; branch on stable codes rather than free-form provider messages. A failed conversion never supplies a successful placeholder document.

## Managed attempt recovery

Classification and storage infrastructure failures defer uncommitted assignments instead of declaring every source defective. A converted inbox source can be selected in a later explicit operation without repeating OCR/transcription. Reconciliation of RAW references and mutation receipts precedes retries and claim exhaustion. Terminal operations cannot contain pending or running assignments.

Inbox processes snapshotted files one at a time in ordinal order with no classification prepass, collective reclassification sweep, or batching. For each file, the worker: (1) reconciles any already-completed RAW reference and confirmation or source withdrawal, (2) reads the current category catalog, (3) classifies only that file from a text-only projection of its complete bound Markdown (`Decisions` is skipped when the catalog is empty, assigning `new_category`; the summary never replaces the original document in classification), (4) begins or recovers the per-file catalog description checkpoint (`wiki_operation_files.source_summary`) and, only when `invoke=true`, calls the fixed approved `scaledown/summarize` model (`WIKI_SUMMARY_MODEL=scaledown/summarize`, prompt `WIKI_SUMMARY_PROMPT_VERSION=wiki-summary-v2`, max input `4,194,304` bytes, no output character limit, plain-text non-streaming Chat with no tools, `response_format`, or truncation, routed via a dedicated purpose-scoped `provider.only=["scaledown"]` policy with `allow_fallbacks=false` while ordinary Chat and Decisions policies remain unchanged), (5) deterministically upserts the RAW catalog reference and confirms promotion to `raw` in code when classified into an active existing category without invoking the supervisor or subagent, and (6) runs the managed inbox leader only when `new_category` is assigned. The leader starts with one foreground `delegate_task`. The initial call always starts exactly three independent, parallel, tool-free proposers with the identical complete text-only projection of the bound Markdown (stable slots `managed_inbox_proposer_1` to `_3`), and a quorum is two valid proposals. The leader receives the valid proposals plus, for every slot, a safe failure kind, the HTTP status code when known, retry eligibility, and attempts used, limit, and remaining. Valid proposals are cached and never rerun. Only a later explicit `delegate_task` request from the leader can make new calls, and only for failed slots marked retry eligible. Each retry uses that slot's same configured model and the same text-only projection, with no critique, no peer round, no fallback, and no replacement agent. A completed but invalid proposal or a known HTTP status below 500 is retry eligible. A 5xx, transport error, or timeout leaves the outcome unknown, so it is not blindly retried. Retries reuse `WIKI_FILE_MAX_ATTEMPTS` (the per-slot cap including the initial call, default `3`) and `WIKI_FILE_TIMEOUT` (the total team deadline, default `3m`). The leader step bound and the deadline can end the file with a technical error when the leader cannot report. With fewer than two valid proposals the leader creates no category: it may retry eligible slots within budget or call `report_problem`. Cancellation of the whole parent or claim still blocks. With at least two valid proposals it calls `new_category` itself, and the server atomically creates the category with its first RAW entry and the exact `ready` summary plus deterministic confirmation before advancing to the next file with the updated catalog. The normal path with no retries still attempts five managed-team Chat calls (two leader, three proposer), in addition to the dedicated summary and any Decisions call. Retries increase leader and slot call consumption, and each retry call is a distinct metered intent. A failed or unknown-outcome call may have been charged for an unknown amount, and an unknown price stays `pending`, never zero. This does not claim live quality or cost efficacy, which need measurement.

### Text-only model contexts

Wiki model inputs replace inline base64 image payloads with an explicit omission
marker. Transcribed text, alt text, captions, Unicode, paragraph order and outer
whitespace are retained without truncation. Visual contents are not analyzed;
information present only in images may therefore be absent from model results.
Ordinary text/base64, external links and native chat attachment handling are not
changed by this wiki policy.

The projection applies to classification and both page-routing hops, QUERY,
dedicated summaries, the inbox leader and its proposers, and model-facing wiki
tool results used by retrieval and outbox. Original files, complete stored RAW
and artifact Markdown, canonical reads and source checksums/revisions remain
unchanged. Summary checksums are verified against the original content before
projection. Checksums and byte counts returned in projected wiki tool results
still describe the canonical stored document, not the projected text.

Input-byte limits apply to the representation actually sent to the model.
Transcribed text that remains oversized is still rejected, never shortened.
Prepared summaries retain their exact stored output and provenance; ready and
unknown checkpoints are not reset or replayed. This policy neither retries
historical failures nor guarantees that every provider HTTP 400 is resolved.

### Category-page routing

Catalogs with up to 254 categories keep one flat choice among those categories
and `new_category`. Larger catalogs are sent in full, in their existing order,
as deterministic pages of at most 255 categories. The first choice selects a
page or authoritative `new_category`. A selected page gets at most one further
choice among only its categories, without `new_category`, other, backtracking,
or semantic re-evaluation. A singleton page maps directly to its category.
Each invoked hop receives the same complete text projection, preserves the catalog
snapshot and usage scope, checks the configured input-byte limit, and records
its own invocation and cost. The decisive hop supplies the classification's
invocation ID. Invalid identities, replies, excessive root page choices, and
oversized requests fail without truncation or automatic replay. This does not
change proposer retries, classifier models, QUERY batching, or source lifecycle.

### Leader reported problem

The leader alone has `report_problem(message)`, available after the initial attempts. It chooses a free-text reason from its observations rather than a fixed offline cause, and zero or one valid proposal is not an immediate hard abort. It ends the file as `failed` without creating a category or a RAW promotion, leaves the source available to a new explicit operation, and never fakes success. The report text must be nonempty, at most 2000 Unicode characters, and free of NUL. That limit does not apply to the full source or the prepared summary. The typed error, logs, and usage carry only the machine code `managed_inbox_reported_problem`. The report text is stored only in the nullable `wiki_operation_files.error_message` column and is exposed only as an optional top-level `reported_problems: [{file_id, message}]` on the owner `GET /api/v1/workspaces/{workspace_id}/wiki/operations/{operation_id}` response. The field is omitted when there is none, and it is absent from `POST` and non-owner responses. The message is a human report of what the leader observed, not a verified provider diagnosis. Free text never enters shared `phase_results`, webhook, usage, spool, event, or completion payloads. The existing terminal webhook keeps its static failed code, so consumers follow up with the owner `GET`. Schema scope: the admission marker itself adds no new schema. The reported-problem feature does add one new incremental Laravel migration for the nullable `wiki_operation_files.error_message` column, with a 2000 character length check on PostgreSQL. It must be applied before the updated consumers run, in a future release. This documentation change does not run or deploy it.

A complete valid summary, including paragraph breaks and outer whitespace, is stored, hashed, and written to the RAW index entry verbatim. Output is still rejected when empty, not valid UTF-8, containing NUL, containing tool calls, or lacking invocation provenance, and input source bytes, checksum, and revision remain bounded. Checkpoints created under `wiki-summary-v1` that are already `ready` are reused without inference and keep their stored prompt version, model, hash, and text; `pending`, `submitting`, `failed`, and `unknown` checkpoints are never reset or reinvoked because the configured policy changed. Completing or failing an in-flight checkpoint binds the stored nonce, source, model, and prompt version, and wrongly supplied bindings still fail; a fresh begin must match the active configuration (`summary_binding_mismatch`). The control plane accepts `wiki-summary-v1`, `wiki-summary-v2`, and the configured version, not arbitrary historical versions. The summary checkpoint rules need no schema migration.

Category names and descriptions are reusable topic definitions: the classifier and managed inbox prompt prefer the best semantically fitting existing category, never create one per filename, place, year, or legal identifier unless it is itself a durable topic, do not force unrelated sources into a category, and use no fixed taxonomy. A server-assigned `new_category` is authoritative and the chat cannot override it. The category description defines topic scope and differs from the authoritative RAW entry summary. Existing categories are not renamed or merged.

Each `source_summary` checkpoint binds `owner_nonce`, `source_checksum`, `source_revision`, `model`, `prompt_version`, and `invocation_id`. A `ready` description is authoritative over any worker or subagent input (`summary_description_mismatch` on conflict). An interrupted `submitting` (`invoke=false` on a later claim) or `outcome_unknown` checkpoint is non-replayable after claim loss (`provider_outcome_unknown`), and no operator reset endpoint is implemented; source or configuration mismatches fail closed. Summary text is never written to the usage ledger, Redis spool, or traces, and confirmed outbox source deletion clears all `source_summary` checkpoints for that source.

For the outbox only, optional model fallback uses only `WIKI_FALLBACK_SUBAGENT_MODEL` configured by the operator. The new inbox has no fallback model: a retry of an eligible failed proposal slot uses that slot's same configured model. Primary/fallback state persists within the operation; a fallback failure observes cooldown before returning to primary. File-attempt IDs and fences are distinct from the stable logical assignment and each paid invocation. A superseded attempt cannot authorize new tools or paid calls; late usage evidence remains separately attributable. Duration, attempt, exponential backoff and circuit limits are described in [upgrades](self-hosting/upgrades.md). Generic document, policy, ownership and credential errors do not switch models. Supervisor unavailability does not trigger paid probes.
