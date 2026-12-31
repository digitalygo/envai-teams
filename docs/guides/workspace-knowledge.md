# Workspace knowledge

A workspace (`wsp_<ulid>`) owns knowledge that is durable and shared across its chats and agent teams when the deployment has a remote filesystem service configured. Workspace knowledge lives in a virtual filesystem (`/wiki`, `/skills`, and `/MEMORY.md`) accessed over HTTP rather than direct agent SQL queries.

Depending on how your deployment is configured, you can work with workspace knowledge through two HTTP surfaces:

1. **Workspace files API** (`/api/v1/workspaces/{workspace_id}/files*`) for direct CRUD, binary download, and Markdown-to-PDF conversion of `/MEMORY.md`, workspace `/skills/*`, and unmanaged `/wiki/*` files. (For shared, read-only skills defined once at the project level across all workspaces in a project, see [Shared project skills](project-skills.md).)
2. **Managed Wiki V1 pipeline** (`/api/v1/workspaces/{workspace_id}/files/sources*` and `/api/v1/workspaces/{workspace_id}/wiki/*`) for asynchronous document upload, OCR or audio transcription conversion, inbox and outbox runs, deterministic category indexing, and signed outgoing webhooks when Wiki V1 is enabled on the server.

This guide applies to both hosted users ([Hosted quickstart](../getting-started/hosted.md)) and self-hosted users ([Self-hosted overview](../getting-started/self-hosted.md)). Before running the examples below, export `BASE_URL`, `ENVAI_API_KEY`, and a `WORKSPACE_ID` created via `POST /api/v1/workspaces`.

```bash
set -o pipefail
```

## Storage model and deployment requirements

- **Workspaces own state, not teams**: `/wiki`, `/skills`, and `/MEMORY.md` belong to `workspace_id`. When a remote filesystem service is configured (see the warning below), multiple chats in the same workspace share the same files regardless of which `team_id` each chat uses. Without it, each chat gets its own non-shared, non-durable in-memory filesystem.
- **Ordinary files have no version history**: overwriting or deleting a file in `/skills` or `/MEMORY.md` replaces its current state. Managed Wiki Pages track a revision used to prevent conflicting edits.
- **`/MEMORY.md` cap**: `/MEMORY.md` is limited to 24,000 Unicode characters (runes), in addition to the general workspace file limits of 10,485,760 bytes (10 MiB) and 10,000 lines by default per text file. When the runtime prunes `/MEMORY.md`, it keeps the header block and prioritizes recent facts.
- **Agent write permissions**: runtime agents read workspace files through the knowledge tools that are exposed to them (`read`, `list`, `stat`, `skill_read`). Workspace skill edits use generic `write` and require both `can_write_skills` and derived `write`. Wiki retrieval and mutation use the managed Wiki tools; mutation tools require the applicable role and write permissions. Agents with derived `read` see the titles and descriptions of available skills automatically and load bodies with `skill_read(title)`. Agents cannot fall back to ordinary workspace files under `/wiki` when managed Wiki is disabled. A write to `/MEMORY.md` uses the tools available to the agent, so it can be denied when the agent has no permitted write tool.
- **Skill descriptions**: a human or agent writing `/skills/<title>` or `/skills/<title>/SKILL.md` must include a non-blank string `description` in the YAML frontmatter (at most 8192 UTF-8 bytes between the opening and closing `---` lines). Files without a description can still be read; add one when saving them next. Other files inside a skill bundle do not require frontmatter.

### Managed Wiki

When managed Wiki is available and the orchestrator can read the workspace, a read-only Wiki lookup agent is automatically available for foreground delegation. It locates relevant Sources and Pages; the orchestrator uses `read(path)` on their exact paths. Without managed Wiki, there is no legacy namespace fallback. The console displays managed Wiki artifacts as **Pages**. Their existing `/wiki/artifacts` paths and API contracts remain unchanged; ordinary chat artifacts are still under `/artifact`.

In an anonymized turn, Wiki catalog pagination and revision numbers are validated as integers and used unchanged for internal catalog requests. Those input fields are omitted from replayed model tool calls and protected tool-start events. Free-text searches and the contents returned by source reads still go through privacy protection.

### Workspace skills and the orchestrator

The built-in `create_skills` guide covers adding a file, revising it in place, verifying the result, and deleting an explicitly authorized file. The orchestrator uses `read`, `list`, `stat`, `write` and `delete_file` on the virtual workspace directly by default. This is not access to the host filesystem or Sprite. These tools still respect the workspace's managed namespaces; artifact deletion through `delete_file` preserves the separate artifact event protocol.

In the agent editor’s **Permissions** JSON, set `"write_skills": false` on the orchestrator to forbid skill edits without disabling ordinary workspace writes, `"write": false` to forbid both workspace writes and deletions, or `"delete_file": false` to disable file deletion. Existing explicit read, list and stat denials also apply. The orchestrator's default does not grant subagents any additional permissions: a subagent still requires its derived `write` permission and `can_write_skills` to mutate skills. The catalog reflects the changes on the next turn.

`delete_file` is non-recursive and has no undo. It cannot delete protected built-in/project skills, managed Wiki objects, or directories. A remote filesystem must support `rm_file` with a valid mutation receipt; no legacy removal fallback is attempted.

> [!warning]
> Durable workspace files require the fake filesystem HTTP service (`FAKESYSTEM_API_URL`) to be configured by the service operator:
>
> - When `FAKESYSTEM_API_URL` is not configured, control-plane requests to `/api/v1/workspaces/{workspace_id}/files*` return `503 Service Unavailable` (`file_service_unavailable`), and the Go execution plane falls back to an empty in-memory filesystem created per resident chat (`fakesystem.NewMemory`). That fallback is not shared across chats and disappears on chat eviction or gateway restart.
> - Managed Wiki V1 endpoints (`/files/sources*` and `/wiki/*`) additionally require the operator to enable `WIKI_ENABLED=true`, configure private object storage and an allowed asynchronous queue driver (`database`, `redis`, `sqs`, or `beanstalkd`; the shared Redis does not preserve queued jobs across a restart), and enable any optional OCR or transcription providers. For operator setup, see [Deployment](../self-hosting/deployment.md) and [Configuration reference](../reference/configuration.md).

## 1. Manage files with the workspace files API

When creating a workspace (`POST /api/v1/workspaces`), the control plane provisions `/wiki` and `/skills` on the fake filesystem service if `FAKESYSTEM_API_URL` is configured. All path parameters on `/api/v1/workspaces/{workspace_id}/files*` must be normalized absolute paths starting with `/`, with no trailing slash (except `/` on `GET`), no `..` or `.` segments, no duplicate slashes, and no backslashes.

### List a directory or read a file

Pass `path` as a query parameter to `GET /api/v1/workspaces/{workspace_id}/files`. Passing `path=/` lists the workspace root:

```bash
curl --fail-with-body --silent --show-error -G \
  "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/files" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  --data-urlencode "path=/" \
| jq .
```

For a directory, `.data.type` is `"directory"`, `.data.entries` contains up to 500 entries sorted by `name`, and `.data.content` is omitted. For a file, `.data.type` is `"file"` and `.data.content` holds the UTF-8 text content.

### Create a file

Use `POST /api/v1/workspaces/{workspace_id}/files` to create a new file. Parent directories are created automatically; if the file already exists, the endpoint returns `409 Conflict` (`file_conflict`):

```bash
jq -n '{
  path: "/skills/release-checklist.md",
  content: "# Release checklist\n\n- Verify contract version headers.\n- Check migration status.\n"
}' \
| curl --fail-with-body --silent --show-error \
  -X POST "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/files" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  --data-binary @- \
| jq .
```

### Update a file or `/MEMORY.md`

Use `PUT /api/v1/workspaces/{workspace_id}/files` to overwrite an existing file (`404 file_not_found` if the file does not exist yet; use `POST` first when creating `/MEMORY.md` for the first time):

```bash
jq -n '{
  path: "/MEMORY.md",
  content: "# Workspace memory\n\nPrimary deployment region is eu-central.\n"
}' \
| curl --fail-with-body --silent --show-error \
  -X POST "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/files" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  --data-binary @- \
| jq .

jq -n '{
  path: "/MEMORY.md",
  content: "# Workspace memory\n\nPrimary deployment region is eu-central.\nAll execution calls use ATP v3.\n"
}' \
| curl --fail-with-body --silent --show-error \
  -X PUT "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/files" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  --data-binary @- \
| jq .
```

### Download a file or convert Markdown to PDF

Download raw file bytes with `GET /api/v1/workspaces/{workspace_id}/files/download`:

```bash
curl --fail-with-body --silent --show-error -G \
  "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/files/download" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  --data-urlencode "path=/skills/release-checklist.md" \
  -o release-checklist.md
```

Convert a `.md`, `.markdown`, or `.txt` file in the workspace to PDF (up to 10 MiB output, throttled at 10 requests per minute) with `POST /api/v1/workspaces/{workspace_id}/files/convert-to-pdf`:

```bash
jq -n '{
  path: "/skills/release-checklist.md"
}' \
| curl --fail-with-body --silent --show-error \
  -X POST "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/files/convert-to-pdf" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/pdf" \
  -H "Content-Type: application/json" \
  --data-binary @- \
  -o release-checklist.pdf
```

### Delete a file or subdirectory

Pass `path` (and optional `recursive=true` for non-empty directories) as query parameters to `DELETE /api/v1/workspaces/{workspace_id}/files`:

```bash
curl --fail-with-body --silent --show-error -G \
  -X DELETE "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/files" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  --data-urlencode "path=/skills/release-checklist.md"
```

The endpoint returns `204 No Content`. Deleting the protected root paths `/`, `/wiki`, or `/skills` is rejected with `409 Conflict` (`file_conflict`).

### Protected managed wiki namespaces

Paths under `/wiki/inbox`, `/wiki/raw`, `/wiki/outbox`, and `/wiki/artifacts` are reserved for the managed Wiki V1 pipeline:

- Any read, write, download, PDF conversion, or delete under `/wiki/{inbox,raw,outbox,artifacts}` through `/api/v1/workspaces/{workspace_id}/files*` is rejected with `403 Forbidden` (`error.code: "managed_wiki_namespace"`).
- Directory listings of `/wiki` via `GET /api/v1/workspaces/{workspace_id}/files?path=/wiki` automatically hide `inbox`, `raw`, `outbox`, and `artifacts`.

## 2. Ingest and query documents with managed Wiki V1

When the service operator enables managed Wiki V1 (`WIKI_ENABLED=true`), you can upload source documents, convert them to canonical Markdown (`RAW`), run managed wiki teams to classify and synthesize wiki artifacts, withdraw and delete sources, and read the deterministic category catalog.

Every authenticated Wiki V1 and source endpoint requires the header `X-Envai-Contract-Version: 3` and returns `X-Envai-Contract-Version: 3` on success. Omitting the header or sending version `2` fails before any side effect with `426 Upgrade Required` (`error.code: "contract_upgrade_required"`).

### Upload a source document

Upload a file to `POST /api/v1/workspaces/{workspace_id}/files/sources` using multipart form field `file` and a unique `Idempotency-Key` header (`1` to `255` printable ASCII characters):

```bash
SOURCE_ID="$(
  curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/files/sources" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -H "X-Envai-Contract-Version: 3" \
    -H "Idempotency-Key: upload-notes-001" \
    -F "file=@./notes.md;type=text/markdown" \
  | jq -er '.data.file_id'
)"
export SOURCE_ID
echo "SOURCE_ID=$SOURCE_ID"
```

The control plane persists the original upload before returning `202 Accepted` with `.data` matching the `WikiSource` schema (`packages/contracts/wiki.json`): `file_id` (`wsrc_<ulid>`), `lifecycle: "uploaded"`, `conversion.status: "queued"`, and `indexing.status: "pending_conversion"`.

Add multipart field `processing=original` to store the private original without conversion. The response has `lifecycle: "inbox"`, `conversion.status: "not_required"` and `indexing.status: "pending"`. No conversion job, usage scope, automatic inbox run, sync or private analysis starts. The mode is part of the original idempotency fingerprint; omit it or use `processing=convert` for the existing fingerprint and pipeline. Withdrawing an original through the outbox behaves like any other source.

Supported source formats depend on operator configuration:

- Native converters handle Markdown (`.md`), plain text (`.txt`), CSV (`.csv`), and Excel workbooks (`.xlsx`).
- PDF (`.pdf`) and Word (`.docx`) conversion uses `mistral-ocr-latest` and requires verified Mistral OCR credentials and `pdfinfo` on the server.
- Audio (`.mp3` and audio-only extraction from `.mp4`) uses the asynchronous ElevenLabs `scribe_v3` API (`POST /api/v1/wiki/providers/elevenlabs/callback`) and requires verified ElevenLabs credentials, webhook configuration, `ffmpeg`, and `ffprobe`.
- The maximum upload size is 3 GB for MP3/MP4 submitted for conversion and 1 GB for other supported originals, inclusive, subject to reverse-proxy upload limits and upstream provider submission caps (such as the default 50 MB OCR document limit before account verification). Standalone images, legacy `.doc`/`.xls`, `.xlsm`, and `.pptx` are rejected.

### Poll conversion status and download the original source

Check conversion progress with `GET /api/v1/workspaces/{workspace_id}/files/sources/{file_id}`:

```bash
curl --fail-with-body --silent --show-error \
  "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/files/sources/$SOURCE_ID" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "X-Envai-Contract-Version: 3" \
| jq '.data | {file_id, lifecycle, conversion, indexing, usage_cost}'
```

- When conversion succeeds, `conversion.status` becomes `"completed"`, `lifecycle` moves to `"inbox"`, and `indexing.status` becomes `"pending"`. Completing conversion does **not** automatically index the file, run a wiki operation, or emit `wiki.inbox.file.processed`.
- Only after an explicit inbox or sync operation processes the file and commits its RAW and catalog transition does `lifecycle` become `"raw"`, `indexing.status` become the literal string `"processed"` (never `"indexed"`), and `canonical_raw_path` become active (`raw/<file_id>.md`).
- When conversion encounters an error, `conversion` may include sanitized diagnostics: `error_code` (for example `provider_limit_exceeded`, `audio_track_missing`, or `ffs_document_resource_limit`), `recoverable` (`true` only while an automatic technical retry is scheduled and eligible), and `next_retry_at`.
- `GET /api/v1/workspaces/{workspace_id}/files/sources/{file_id}/download` with `X-Envai-Contract-Version: 3` streams the original file bytes only while `lifecycle` is `"raw"` and the source has not been withdrawn. Before an inbox run promotes the file to `"raw"` (while `lifecycle` is `"uploaded"` or `"inbox"`), and again after withdrawal to the outbox or deletion, the download endpoint returns `404 Not Found` (`source_unavailable`). That `404` reflects current RAW visibility rather than an upload or conversion failure.

### Ingest multiple documents in a single inbox run

There is no multi-file upload endpoint. To ingest a batch of documents, upload each file in its own `POST /api/v1/workspaces/{workspace_id}/files/sources` request with multipart field `file` and a distinct, stable per-file `Idempotency-Key`, and retain each returned `file_id`. Use bounded client concurrency when uploading or polling, then poll `GET /api/v1/workspaces/{workspace_id}/files/sources/{file_id}` until all intended files reach `conversion.status: "completed"` (`lifecycle: "inbox"`, `indexing.status: "pending"`) before starting one explicit `POST /api/v1/workspaces/{workspace_id}/wiki/inbox/runs` operation.

When the inbox phase starts, it snapshots the sources currently in `lifecycle: "inbox"`. Any source whose conversion completes after that snapshot stays in `lifecycle: "inbox"` (`indexing.status: "pending"`) until a subsequent inbox operation runs.

- `batch_sizes.inbox` (default `25`) is retained on the operation record for wire compatibility only and is ignored by singleton inbox grouping (`batch_index=0`, with no inbox prepass, collective reclassification sweep, or batching); it is not a provider request size, upload limit, or per-operation document cap. Do not split a corpus into one operation per 25 files. The workspace queue limit (`1` active operation and `20` queued operations before `429 wiki_queue_full`) also counts waiting wiki operations, not uploaded source files.
- Inbox processes each snapshotted source sequentially in ordinal order: for each file, the worker reconciles any completed RAW transition or withdrawal, reads the current category catalog, classifies only that file using its full original Markdown (`Decisions` is skipped when the category catalog is empty, assigning `new_category`; the summary never replaces the full source in classification), generates or reuses the durable catalog entry description via the checkpoint-bound approved summary model (primary `scaledown/summarize`, fallback `mistralai/mistral-5-flash` only for newly admitted intents after positive local catalog availability selection or primary circuit/explicit override; fallback routes exclusively to `mistral/zdr`, uses strict JSON schema `description` parsed into canonical plain text, and never replays uncertain prior checkpoints; `WIKI_SUMMARY_PROMPT_VERSION=wiki-summary-v2`, max input `4,194,304` bytes, no truncation, tools, or ordinary Chat/Decisions policy changes), deterministically upserts the RAW catalog reference and confirms promotion to `raw` in code when classified into an active existing category without invoking the supervisor or subagent, and runs the managed inbox category team only when `new_category` is assigned before moving to the next file with the updated catalog. In that team the leader (`WIKI_SUPERVISOR_MODEL`) starts with one foreground `delegate_task`. The initial call always starts exactly three independent, parallel, tool-free proposers with the identical full bound Markdown (stable slots `managed_inbox_proposer_1` to `_3`), and a quorum is two valid proposals. The leader receives the valid proposals plus, for every slot, a safe failure kind, the HTTP status code when known, retry eligibility, and attempts used, limit, and remaining. Valid proposals are cached and never rerun. Only a later explicit `delegate_task` request from the leader can make new calls, and only for failed slots marked retry eligible. Each retry uses that slot's same configured model and the same Markdown, with no critique, no peer round, no fallback, and no replacement agent. A completed but invalid proposal or a known HTTP status below 500 is retry eligible. A 5xx, transport error, or timeout leaves the outcome unknown, so it is not blindly retried. Retries reuse `WIKI_FILE_MAX_ATTEMPTS` (the per-slot cap including the initial call, default `3`) and `WIKI_FILE_TIMEOUT` (the total team deadline, default `3m`). The leader step bound and the deadline can end the file with a technical error when the leader cannot report. With fewer than two valid proposals the leader creates no category: it may retry eligible slots within budget or call `report_problem`. Cancellation of the whole parent or claim still blocks. The same entire checksum- and revision-bound OCR Markdown is injected directly into the leader and every proposer, never as a summary, a truncation, or text forwarded by an LLM. With at least two valid proposals the leader chooses or composes one broad, coherent final pair and alone calls the private `new_category(name, description)` tool. The server binds the file and its exact `ready` summary into the existing atomic category and first RAW entry service, and the worker confirms and promotes the file deterministically. The prepared summary is not visible to any model, and code injects it. The classifier, existing-category path, outbox, dedicated summaries, and legacy `ready` `wiki-summary-v1` rules are unchanged.
- A complete valid summary, including paragraph breaks and outer whitespace, is stored and indexed verbatim. Existing `ready` `wiki-summary-v1` checkpoints are reused without inference and keep their stored prompt version, model, hash, and text; existing `submitting`, `failed`, and `outcome_unknown` checkpoints are never reset or reinvoked because the configured policy changed. Completing or failing an in-flight checkpoint binds its stored nonce, source, model, and prompt version; a fresh begin must match the active configuration.
- Category names and descriptions define reusable topics and prefer the best semantically fitting existing category, with no per-filename, place, year, or legal-identifier categories unless intrinsically durable, no forced fits for unrelated sources, and no fixed taxonomy. The server-assigned `new_category` is authoritative and chat cannot override it, and the category description differs from the RAW entry summary. Existing categories are not renamed or merged.
- Managed-team call consumption for a `new_category` file: The normal path with no retries still attempts five managed-team Chat calls (two leader, three proposer), in addition to the dedicated summary and any Decisions call. Retries increase leader and slot call consumption, and each retry call is a distinct metered intent. A failed or unknown-outcome call may have been charged for an unknown amount, and an unknown price stays `pending`, never zero. This does not claim live quality or cost efficacy, which need measurement. Usage metadata lists the calls under individual agent IDs (`managed_inbox_leader`, `managed_inbox_proposer_1` to `managed_inbox_proposer_3`). This design does not claim a measured change in category counts, and deterministic tests do not establish real-model naming quality.

Inbox admission marker: the existing `wiki_operations.retry_state` gains a metadata-only `InboxAdmitted` (`inbox_admitted`) map of file IDs, with no new table, schema, API or grant. The backend records admission durably after a valid bound-source read and before the first team provider call. When the same operation and file is reclaimed, the worker first reconciles an already-applied category or RAW transition. Without a confirmed outcome, a stored marker blocks any new model call and source reread and preserves the deferred status; the marker is never cleared after an uncertain save. Another file or a new explicit operation is independent, and legacy outbox state updates preserve the marker. This closes accidental whole-team replay after a deferred quorum failure and a later operation reclaim. It does not change the two-valid-proposal quorum or the no-critique and no-fallback rules, and it adds no automatic paid-call replay. The marker blocks only automatic whole-team replay on reclaim; an explicit leader retry of eligible slots within a running attempt is a separate, bounded mechanism. Scoped verification and remaining integration limits are recorded in the [three-proposer implementation plan](../../substrate/traces/plans/2026-10-25-inbox-category-proposal-team.md).

### Leader reported problem

The leader alone has `report_problem(message)`, available after the initial attempts. It chooses a free-text reason from its observations rather than a fixed offline cause, and zero or one valid proposal is not an immediate hard abort. It ends the file as `failed` without creating a category or a RAW promotion, leaves the source available to a new explicit operation, and never fakes success. The report text must be nonempty, at most 2000 Unicode characters, and free of NUL. That limit does not apply to the full source or the prepared summary. The typed error, logs, and usage carry only the machine code `managed_inbox_reported_problem`. The report text is stored only in the nullable `wiki_operation_files.error_message` column and is exposed only as an optional top-level `reported_problems: [{file_id, message}]` on the owner `GET /api/v1/workspaces/{workspace_id}/wiki/operations/{operation_id}` response. The field is omitted when there is none, and it is absent from `POST` and non-owner responses. The message is a human report of what the leader observed, not a verified provider diagnosis. Free text never enters shared `phase_results`, webhook, usage, spool, event, or completion payloads. The existing terminal webhook keeps its static failed code, so consumers follow up with the owner `GET`. Schema scope: the admission marker itself adds no new schema. The reported-problem feature does add one new incremental Laravel migration for the nullable `wiki_operation_files.error_message` column, with a 2000 character length check on PostgreSQL. It must be applied before the updated consumers run, in a future release. This documentation change does not run or deploy it.

- Proposer models come from `WIKI_INBOX_PROPOSER_1_MODEL`, `WIKI_INBOX_PROPOSER_2_MODEL`, and `WIKI_INBOX_PROPOSER_3_MODEL`, set independently in Compose or versioned configuration (not `.env`). The leader uses `WIKI_SUPERVISOR_MODEL`. Ordinary editable chat Team and Agent definitions are not used by this managed flow. No new UI is involved. The reported-problem feature adds the optional `reported_problems` field to the owner operation `GET` and one new migration described in the leader reported problem section.
- Each per-file summary checkpoint (`wiki_operation_files.source_summary`) binds `owner_nonce`, `source_checksum`, `source_revision`, `model`, `prompt_version`, and `invocation_id`. A `ready` description is authoritative over subagent input (`summary_description_mismatch` on conflict), while an interrupted `submitting` (`invoke=false` on a subsequent claim) or `outcome_unknown` checkpoint is non-replayable after claim loss (`provider_outcome_unknown`, with no operator reset implemented), and source or configuration mismatches fail closed. Summary text is never recorded in the usage ledger, Redis spool, or traces, and confirmed outbox deletion clears all stored summaries for that source.
- OCR conversion, outbox batching (`batch_sizes.outbox`, default `10`), and `wiki_query_category_index` relevance queries (which batch up to 200 catalog metadata questions per request) are unchanged. Neither source content nor summary output is ever truncated, so a single large source can still fail byte bounds (`input_too_large`, `summary_input_too_large`) or provider context limits.

### Run inbox, outbox, and sync operations

Wiki operations are asynchronous and queued per workspace (at most 1 active operation and 20 waiting operations per workspace; exceeding queue capacity returns `429 wiki_queue_full` with `Retry-After: 30`). Starting an operation requires `X-Envai-Contract-Version: 3`, an `Idempotency-Key` header, and a JSON body with `webhook_url`:

Choose an operation:

- **Process inbox sources** (`POST /api/v1/workspaces/{workspace_id}/wiki/inbox/runs`): indexes converted `inbox` sources into `raw` and updates wiki categories and artifacts. Emits `wiki.inbox.file.processed` only after each source's RAW and catalog transition commits, and `wiki.inbox.completed` or `wiki.inbox.failed` when the operation finishes.
- **Withdraw a source to the outbox** (`POST /api/v1/workspaces/{workspace_id}/wiki/outbox/files`): sends `{ "file_id": "$SOURCE_ID" }` with `X-Envai-Contract-Version: 3` (`200 OK`). Staging immediately removes RAW visibility and catalog references without starting an AI operation or emitting a webhook.
- **Run outbox cleanup** (`POST /api/v1/workspaces/{workspace_id}/wiki/outbox/runs`): cleans or rewrites dependent wiki artifacts, deletes the original file and RAW Markdown, and emits `wiki.outbox.file.deleted` after both deletes are confirmed.
- **Run a combined sync** (`POST /api/v1/workspaces/{workspace_id}/wiki/syncs`): runs the `inbox` phase followed by the `outbox` phase in a single operation (`kind: "sync"`).

Operations call your `webhook_url` after the work finishes. Operations may consume tracked upstream provider calls and record that consumption under `usage_cost`, while an empty operation with no AI calls (`invocation_count: 0`) has no AI consumption; platform billing remains inactive (`billing: { "status": "inactive" }`). The webhook URL must be a real public HTTPS endpoint that you own and that the server can reach, because the server validates it against server-side request forgery (SSRF) rules before it starts the operation. A placeholder such as `example.com` is not expected to work. Enter your own receiver URL when prompted:

```bash
read -r -p "Your public HTTPS webhook receiver URL: " WEBHOOK_URL
OPERATION_ID="$(
  jq -n \
    --arg webhook_url "$WEBHOOK_URL" \
    '{ webhook_url: $webhook_url }' \
  | curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/wiki/inbox/runs" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -H "Content-Type: application/json" \
    -H "X-Envai-Contract-Version: 3" \
    -H "Idempotency-Key: inbox-run-001" \
    --data-binary @- \
  | jq -er '.data.operation_id'
)"
export OPERATION_ID
echo "OPERATION_ID=$OPERATION_ID"
```

The same `webhook_url` rules apply to outbox runs and syncs.

Poll any operation with `GET /api/v1/workspaces/{workspace_id}/wiki/operations/{operation_id}`:

```bash
curl --fail-with-body --silent --show-error \
  "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/wiki/operations/$OPERATION_ID" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "X-Envai-Contract-Version: 3" \
| jq '.data | {operation_id, kind, status, phase, phases, usage_cost, reported_problems}'
```

### Read the deterministic category catalog

List workspace wiki categories and the current `catalog_revision` with `GET /api/v1/workspaces/{workspace_id}/wiki/categories`:

```bash
curl --fail-with-body --silent --show-error \
  "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/wiki/categories" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "X-Envai-Contract-Version: 3" \
| jq .
```

Read entries inside a category with `GET /api/v1/workspaces/{workspace_id}/wiki/categories/{category_id}/index`. This endpoint is deterministic and does not make AI calls. Supply either `all=true` or an inclusive 1-based range (`from` and `to`), an optional `type` filter (`raw` or `artifact`), and optional `catalog_revision` to guard paginated reads against concurrent catalog mutations (`409 catalog_revision_changed`):

```bash
curl --fail-with-body --silent --show-error -G \
  "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/wiki/categories/$CATEGORY_ID/index" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  --data-urlencode "from=1" \
  --data-urlencode "to=50" \
  --data-urlencode "catalog_revision=3" \
| jq .
```

## 3. Outgoing wiki webhooks and usage cost metadata

### Verify outgoing wiki webhook signatures

Each outgoing delivery attempt to your `webhook_url` carries four headers:

- `Envai-Webhook-Id`: logical event ID (`evt_...`)
- `Envai-Webhook-Timestamp`: Unix timestamp in seconds for the delivery attempt
- `Envai-Webhook-Key-Id`: Ed25519 key ID (`kid`) published at `GET $BASE_URL/.well-known/wiki-webhook-jwks.json`
- `Envai-Webhook-Signature`: unpadded base64url Ed25519 signature (64 bytes)

Verify the detached signature against the public key from `/.well-known/wiki-webhook-jwks.json` over this exact UTF-8 string (using the raw HTTP request body bytes before JSON parsing, with `\n` separators and no trailing newline):

```text
envai-webhook-v1\n<kid>\n<event_id>\n<timestamp>\n<lowercase_sha256_hex_of_exact_raw_body>
```

Reject deliveries with missing or duplicate headers, timestamps more than 300 seconds in the past or future, or an unknown `workspace_id`, and deduplicate by `(workspace_id, event_id)`. A complete synthetic test vector is available in [`packages/contracts/fixtures/wiki/webhook-signature.json`](../../packages/contracts/fixtures/wiki/webhook-signature.json).

### Pending and complete provider cost projections

Source records, operation records, and outgoing operation terminal events include `billing: { "status": "inactive" }` and a `usage_cost` object:

- `usage_cost` reports tracked upstream provider consumption (such as OCR, audio transcription, and wiki model calls), not a customer invoice or settlement charge. Even though platform billing is inactive (`billing.status: "inactive"`), source conversions and wiki operations may consume tracked upstream provider calls when those providers run.
- When all invocations in a closed scope are priced, `usage_cost.status` is `"complete"` and `usage_cost.totals` lists per-currency decimal strings (`[{ "currency": "USD", "amount": "0.01234000" }]`). An empty zero-invocation scope (`invocation_count: 0`, such as a native Markdown upload or an empty operation with no AI calls) has no AI consumption and reports `status: "complete"`, `basis: "none"`, `totals: []`, and `priced_subtotals: []`.
- When a provider has not yet reported final cost or no tariff is configured for a provider invocation, `usage_cost.status` remains `"pending"`, `usage_cost.totals` is `null`, and `usage_cost.priced_subtotals` holds only the known portion. Never treat `null` as zero.

To compute the aggregate provider consumption across an ingestion workflow:

1. Deduplicate scopes by resource ID because conversion consumption belongs to each source's upload scope (`GET /api/v1/workspaces/{workspace_id}/files/sources/{file_id}`) and wiki agent consumption belongs to each operation scope (`GET /api/v1/workspaces/{workspace_id}/wiki/operations/{operation_id}`). An inbox or sync operation never re-includes upload conversion costs.
2. Read only the latest `usage_cost` per unique `file_id` and `operation_id` by taking the newest projection by `usage_cost.revision` (and `usage_cost.as_of`) from the current `GET` resource. Never sum repeated `GET` polls of the same resource, never add per-file webhook deliveries (`wiki.inbox.file.processed` and `wiki.outbox.file.deleted` carry no `usage_cost`), and never add an outgoing terminal webhook's immutable `usage_cost` snapshot on top of the operation's `GET` response, because late provider reconciliation can advance `usage_cost.revision` on `GET` without mutating historical webhook payloads.
3. Group amounts by their original `currency` code and add the decimal strings with exact base-10 decimal arithmetic (no binary floating-point math, no premature rounding, and no cross-currency FX conversion).
4. Keep incomplete scopes explicit when aggregating across resources, because upload OCR or transcription cost on a source can remain `status: "pending"` (`totals: null`) even after the inbox operation that indexed that source has `status: "completed"` and `usage_cost.status: "complete"`. While any included `file_id` or `operation_id` has `usage_cost.status: "pending"`, you can sum `priced_subtotals` per currency as a known partial subtotal (a later authoritative provider observation can replace earlier pricing) and report each incomplete source or operation (and optionally its `pending_invocation_count`, which counts unpriced or pending invocations within that scope), but do not report the result as a complete grand total until every included scope has `usage_cost.status: "complete"`.

## Technical references

For complete state machines, conversion limits, and verification evidence, see:

- [Wiki V1 integration](../wiki.md) for the full source lifecycle, catalog invariants, and webhook delivery rules.
- [Wiki document conversion](../wiki-conversion.md) for format fidelity rules, OCR and audio callback verification, and resource caps.
- [Wiki V1 verification and review guide](../wiki-verification.md) for cross-runtime test coverage and rollout gates.
- [Configuration reference](../reference/configuration.md) for server-side environment variables, including the operator-configured wiki runtime model variables (`WIKI_SUPERVISOR_MODEL`, `WIKI_SUBAGENT_MODEL`, `WIKI_INBOX_PROPOSER_1_MODEL` to `WIKI_INBOX_PROPOSER_3_MODEL`, `WIKI_DECISIONS_MODEL`, `WIKI_SUMMARY_MODEL`, and `WIKI_SUMMARY_FORCE_FALLBACK`).
