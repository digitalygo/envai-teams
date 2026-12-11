# Attachments in team chats

Chat attachments deliver private original files directly to models that accept native file input. Uploading does not start OCR, transcription, Markdown conversion or any other extraction. The original bytes stay unchanged in private storage and reach the provider only through an authorized, hash-checked internal path.

Legacy attachments created before the native pipeline remain readable. Their existing converted derivatives stay valid, and an accepted converted input replay is served unchanged without a second paid conversion. New uploads never create conversion work.

## Upload and send

Check `GET /api/v1/atp/v3/capabilities` for `chat_attachments` before sending attachment IDs. The `chat_attachment_originals` feature confirms that selected originals are delivered as native model content parts. Earlier contract-3 servers can ignore unknown message fields; selecting contract `3` alone does not prove attachment support.

1. Upload multipart `file` to `POST /api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments` with a distinct `Idempotency-Key` per logical upload. The upload answers `202`; identical replay returns the same attachment; changed input returns `409 idempotency_conflict`.
2. Read `GET .../attachments/{attachment_id}` once. A native upload is ready when the original is durably stored and its checksum is verified. `conversion.status` is `not_required` and `derived` is `null`. No polling or conversion wait is needed.
3. Send text and ordered `attachment_ids` to `/api/v1/atp/v3/chats/{chat_id}/messages` with a stable message `Idempotency-Key`. The acknowledgment confirms the same ordered IDs, the `turn_id`, and `anonymize: true` when privacy protection is on; it never carries a per-file mode, which appears only on upload and status responses and inside the internal preparation manifest. Open the event stream before sending, as for ordinary turns.

Text-only messages with an `Idempotency-Key` use the same durable input preparation even when `CHAT_ATTACHMENTS_ENABLED` is false. Configure `CHAT_ATTACHMENTS_CONTROL_URL` and `CHAT_ATTACHMENTS_SERVICE_TOKEN` on the gateway and the matching service token on the control plane. Missing preparation service returns `503 message_idempotency_unavailable` before any turn starts; attachment IDs still require the enabled feature.

All public attachment requests require Bearer authentication and `X-Envai-Contract-Version: 3`.

```sh
curl --fail-with-body "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/chats/$CHAT_ID/attachments" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H 'X-Envai-Contract-Version: 3' \
  -H 'Idempotency-Key: invoice-upload-1' \
  -F 'file=@invoice.pdf'
```

After the returned attachment is ready, post this JSON with `Content-Type: application/json` and an independent message idempotency key:

```json
{
  "message": "Summarize this invoice.",
  "attachment_ids": ["catt_<ulid>"]
}
```

## Native delivery

The gateway resolves each selected original through the authenticated internal control-plane resolver. The resolver checks the owning project, workspace, chat, accepted input record, revision, byte length and SHA-256 before returning bytes. The gateway verifies the same hash again and the provider client verifies it once more before serialization. No client URL, storage key or public object URL is ever trusted or serialized.

A native user message becomes an ordered content-part array:

| Accepted original | Provider content part |
| --- | --- |
| PDF | `file` with `filename` and a private `data:application/pdf;base64,...` value |
| Text, Markdown, CSV, JSON, XML, YAML | `file` with the original MIME type and bytes |
| PNG, JPEG, GIF, WebP | `image_url` data URL mapping exists, but current chat upload rejects images; image-generation uploads are a separate API |
| MP3, WAV, AIFF, AAC, OGG, FLAC, M4A | `input_audio` with base64 data and format |
| MP4, MPEG, MOV, WebM | `video_url` data URL |

Chat upload currently accepts MD, TXT, CSV, PDF, MP3 and MP4 only for native delivery. DOCX and XLSX are not native chat inputs: uploading a DOCX or XLSX for native delivery is rejected at upload with `422 unsupported_native_format`, and the message stage never sees it. They remain valid original Wiki sources for a future agent tool, while new protected chat DOCX attachments are handled separately through the `docx_pdf` protected OCR path described below.

Every request that contains a PDF includes the explicit native parser plugin:

```json
{
  "plugins": [
    {
      "id": "file-parser",
      "pdf": {
        "engine": "native"
      }
    }
  ]
}
```

Omitting the plugin would let OpenRouter fall back to a paid OCR engine. The gateway therefore sets it on every request that carries a PDF, including history replay, compaction and delegated child calls. A model must advertise the required input modality in its catalog `architecture.input_modalities` (`file` for PDF, text and document parts; `image`, `audio` or `video` for the other mappings). Unknown capability, an unsupported format or a missing modality fails with a stable error before the first provider request. The gateway never silently changes the model.

Native file requests keep the existing trusted provider allowlist and disable provider fallback. The request therefore binds to the selected model and an allowed provider, with no automatic switch to an unverified route. There is no hidden OCR, transcription, Markdown extraction or text-only downgrade.

## Failure and retry

Every selected native attachment must be ready. A failed or withdrawn original returns `409 attachment_unavailable`, `409 attachment_not_ready` for a legacy pending conversion, or `409 attachment_failed` for a legacy failure. No turn starts and no file is silently omitted.

`POST .../attachments/{attachment_id}/retry` requires its own idempotency key. Native attachments cannot be retried and return `409 attachment_retry_not_permitted`; they have no conversion job to restart. Legacy failed conversions can still be retried when `conversion.retryable` permits it, or the file can be explicitly removed and the message sent with the reduced selection. Uncertain legacy provider submissions cannot be resubmitted merely because the client timed out.

Message idempotency fixes the original text, ordered IDs, revisions and checksums. Repeating the key retrieves that acceptance, including after termination, while its retained input snapshot exists. The snapshot defaults to 14 days after acceptance; it does not request a second answer. Changed payloads, including a different attachment order, require new keys.

## Protected text PDFs

Uploads accept an optional multipart field `mode`. Omitting it or using `native` keeps the native behavior above and returns no `mode` field. `protected_text` stores a digital PDF that is never projected into turn input as native content. The mode participates in upload idempotency, so a protected upload cannot be replayed as native nor the reverse; reusing the same key with a different mode or file returns `409 idempotency_conflict`. Only protected responses add `mode: protected_text`. Check the `chat_attachment_protected_text` capability on `GET /api/v1/atp/v3/capabilities` before sending `mode: protected_text`; the gateway owns discovery. The control plane additionally requires `CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED=true` and the existing `CHAT_ATTACHMENTS_ENABLED` toggle; both default to false.

```sh
curl --fail-with-body "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/chats/$CHAT_ID/attachments" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H 'X-Envai-Contract-Version: 3' \
  -H 'Idempotency-Key: protected-invoice-1' \
  -F 'file=@invoice.pdf' -F 'mode=protected_text'
```

A protected upload accepts digital PDFs only under the `protected_text` path: 5 MiB per file, 200 pages at most, and a per-turn protected total of 8 MiB aligned with the PII analyzer limit. A protected preparation or replay requires `anonymize: true` before any snapshot is accepted; without it the internal resolve returns `422 attachment_anonymization_unsupported` and no accepted raw snapshot is created. Validation runs locally with the already shipped Poppler tools (`pdfinfo`, `pdftotext`, `pdfimages -list`) through argument-array processes with timeouts, bounded stdout captured during the process, and any stderr warning or error failing closed. Extracted text is read from stdout, never written to a plaintext temporary file. No OCR, no external call and no conversion job. Encrypted or malformed PDFs fail closed. Every page must carry extractable text; a scanned or partly scanned document is rejected. Any raster image reported by `pdfimages -list` rejects the file. This is a fail-closed heuristic, not a proof: outlined vector paths that render as text can still slip through, and only the PII handling downstream is responsible for the actual content.

### Protected DOCX attachments (`docx_pdf`)

For new protected chat DOCX attachments, the original DOCX file is conserved unchanged in private storage. Instead of sending raw DOCX bytes to OCR, a local isolated renderer produces a validated PDF artifact of kind `docx_pdf` pinned to the originating attachment revision and authorized send.

- **PDF-only submission to Mistral**: only the validated `docx_pdf` PDF is admitted to Mistral OCR through a private, short-lived URL.
- **Fail-closed conversion**: if the local conversion or PDF validation is invalid or incomplete, processing aborts before any Mistral call, with no fallback to sending the original DOCX.
- **Billing and privacy**: no monetary pre-count is performed, actual processed pages are charged, privacy protection after OCR works the same as for protected PDFs, and unknown outcomes never trigger a blind provider replay.
- **Scope**: Wiki conversion, prior historical runs, and all other attachment formats remain unchanged.

Approved PII network placement: the gateway and the PII analyzer share a dedicated internal network (local Compose uses the `pii-internal` network with no published host port, and production uses the operator private analyzer segment). Protected file calls and JSON analysis calls from the same service dial the approved private or loopback IP literal in `PII_PROTECTED_FILE_IP` directly at the `PII_API_URL` endpoint port, with no environment proxy and no redirect following. A protected file turn durably sets `pin_required` on its PII dictionary scope, and forks copy the migrated marker to the destination scope; every later text-only anonymized call on a marked scope, including a forked one, then fails closed unless it uses the pinned transport. `PII_API_URL` must use the host `pii`, `localhost`, or that same IP literal; no other DNS name and no generic internal suffix is trusted. TLS name verification is unchanged. No external or public endpoint is approved for these calls. When the pin is missing, invalid, or not private or loopback, protected initialization fails closed and the `chat_attachment_protected_text` capability stays off while the default JSON analysis path remains available.

### Deployment, enablement and rollback

Only the approved private PII analyzer may receive protected bytes. There is no external OCR, no provider file parser and no public endpoint on this path. The control plane checks PDF eligibility locally, and the gateway sends the protected files to the private analyzer at turn time. `PII_PROTECTED_FILE_IP` is nonsecret Compose `environment` configuration for the gateway only, not a secret and not a Laravel variable. Its default is empty, so protected mode stays off until an operator supplies an approved private or loopback IP literal. The gateway dials that literal directly at the `PII_API_URL` port, ignores proxy environment variables and does not follow redirects. TLS name verification is unchanged.

Enable in this order:

1. Run the migrations that add `chat_attachments.mode` and `chat_message_inputs.protected_payload` with its version column, and `pii_dictionary_scopes.pin_required`. Existing plaintext rows stay readable, expire naturally and are never backfilled.
2. Record build proof for the PII analyzer. The deployed build must accept the multipart contract at `POST {PII_API_URL}/api/v1/analyses`, with files in the `files` field, plus `text` and `dictionary` fields, and return one result per file. A JSON-only build is not approved for protected files.
3. Deploy the control plane, scheduler, queue worker and gateway together from the same release, and drain running turns before flipping any flag. A mixed fleet is not supported.
4. Set `CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED=true` together with `CHAT_ATTACHMENTS_ENABLED=true` on all four services, and set `PII_PROTECTED_FILE_IP` on the gateway only. Restart the services. Leave both at their defaults (`false` and empty) otherwise.

The capability alone is not enough. An old control plane ignores the `mode` field, so clients must also verify that the upload and status responses echo `mode: protected_text` (the internal preparation manifest likewise carries the per-file mode, while the public message acknowledgment echoes only `attachment_ids` and `anonymize`, never a per-file mode). If the upload response has no `mode`, treat the upload as native and do not assume protected handling. Likewise, a protected upload that returns `mode: protected_text` with lifecycle `ready` and `conversion.status` `completed` means only that the eligibility check completed. Every page must carry text, any raster image rejects the file, and the control plane enforces 5 MiB per file, 8 MiB per protected turn total and 200 pages at most. PII analysis still happens at turn time. Native uploads remain the default with `conversion.status` `not_required`.

Rollback stops new use only. Set `CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED=false` on all four services to stop new protected uploads, preparations and replays: without the flag the gateway builds no file analyzer and the control plane rejects protected preparations and replays, while retained protected inputs are not served to old readers that cannot decrypt `protected_payload` or enforce the protected purpose binding. Keep the protected-aware build running. The off flag disables new PDF work only; it is not permission to remove `PII_PROTECTED_FILE_IP` or to reverse or discard either additive schema (`chat_attachments.mode`, `chat_message_inputs.protected_payload` with its version column, and `pii_dictionary_scopes.pin_required`) while protected data is retained. Removing the pin breaks every later text-only anonymized call on scopes carrying the migrated `pin_required` marker, including forked scopes that inherited it. Keep `PII_PROTECTED_FILE_IP` configured while any protected dictionary scope, retained protected input or authorized protected fork still exists, and clear it only after those states have expired.

## Private accepted snapshots

Preparing a native message first commits a durable pending input intent with every planned private target key, then copies each original outside the SQL transaction and finalizes the input only after checksum verification. A replay resumes a pending snapshot or returns `503 attachment_input_preparation_pending`; an unfinished snapshot is never accepted. The public manifest contains only the attachment ID, original name, MIME type, revision, byte length, SHA-256, native mode and `not_required` conversion state. Storage keys, data URLs and bytes never appear in SSE events, public snapshots, restore bodies, traces, completions, journals or provider error logs.

The private snapshot is what later turns, hydration, compaction and authorized forks resolve. Protected-text inputs follow the same snapshot and acceptance fence discipline: the internal preparation returns a manifest entry with `mode: protected_text`, the neutral name `protected.pdf`, `completed` conversion and the original hash, size and revision, but never appends the file bytes, name or extracted text to the prepared input. The raw protected filename is not written to the manifest, snapshot plan, private snapshot metadata, prepared input, or model-facing history; it remains only on the authorized original upload and download records. The gateway's PII handling owns the bytes. To keep accepted payloads out of plaintext storage, every new durable input with `anonymize: true` seals its message and prepared input in a single authenticated-encrypted `protected_payload` column bound to project, workspace, chat and input scope, marked with `protected_payload_version: 1`. The plaintext `message` and `prepared_input` columns stay empty for these rows, and preparation responses decrypt and return them only on the private internal route with `Cache-Control: no-store`. Rows created before the version column remain readable from their plaintext columns; no backfill is performed, so historical rows keep their plaintext until they are pruned by the retention discipline, while a sealed row with a missing or tampered envelope fails closed. The internal content resolver has two alternatives: without a purpose only native entries are readable and no turn binding is carried; with `purpose: protected_text` the caller must also supply `turn_id`, `claim_token` and `fence`, which are compared against the current running unexpired `execution_turn_journal` row for the same project, workspace, chat, turn and attributed active API key whose completion payload has `anonymize: true`, matching the retained accepted input. Protected bytes are never fetchable through the default native resolver. Withdrawing the original removes public download access and the source object, but an already accepted message keeps its private snapshot until the configured retention ends. Expired, missing, tampered or forged references fail closed before provider transport. A fork can reuse accepted private content in the same project and workspace, but it gains no authority over source-chat download endpoints.

## Compaction, delegation and restore

Compaction includes native file parts in its summarization request, so the summary can retain file meaning. After compaction the working history keeps the retained last user message and its file references. Delegated subagents receive the same native references rather than a text projection, and each resolved child model is capability-checked. Retries and hydration restore file references from the private persisted context.

Public restore accepts conversation text only. It cannot create file authority or reference an attachment directly; any restored turn that needs a file must come from an authenticated message preparation.

## Isolation, retention and cost

An ID alone grants no access. Upload, status, retry, download and preparation verify the owning project, workspace and chat (`UploadChatAttachment` and `RetryChatAttachment` require a project API key). A different chat in the same workspace cannot attach the ID directly. Authorized forks can inherit conversation text but gain no authority over source-chat originals; restore text also grants no file access.

Accepted history is authorized by the current request, not by the credential that created it. Each private native file reference in the persisted context carries `origin_api_key_id`, the project API key that accepted the message, as provenance only. It never authorizes anything: every content resolution request carries `api_key_id` of the key authenticated for the current turn, and the resolver checks it against the project. A current valid key of the same project can therefore read the accepted history of that project's chat. A key of a foreign project cannot, and the creating key being revoked or rotated does not remove access for other valid keys of the same project. Verified human sessions can read metadata and manage drafts only where project authorization allows. They do not authorize paid upload or retry: `UploadChatAttachment` and `RetryChatAttachment` still require a project API key.

`GET .../attachments` recovers attachment metadata. `GET .../{attachment_id}/download?kind=original` downloads the original; `kind=derived` is available only for legacy converted records. `DELETE .../{attachment_id}` withdraws access immediately and retries physical cleanup. Removal does not erase an accepted private snapshot before its retention expires, and it never erases information already present in compaction summaries or authorized forks.

Defaults are 24 hours for drafts and 14 days for accepted attachments. Each message intent captures its draft retention and accepted retention values; cleanup uses the immutable creation or acceptance time and those captured values, including at the exact expiry boundary. `chat-attachments:cleanup` runs every ten minutes and retries cleanup of originals, legacy derivatives, private accepted inputs and transport spools. Private input cleanup uses the durable planned target keys and keeps the intent until every key is deleted, so one failed deletion does not discard other cleanup obligations. Live conversion leases for legacy records, checked against database time under the owner lock, delay physical deletion while access stays withdrawn. Recognized transient cleanup failures return `202` with lifecycle `deleting`; the scheduled cleanup retries physical removal.

Native uploads create no upload usage scope and no conversion cost. Team inference and compaction belong to the turn. Legacy derivative reuse does not bill conversion again. Missing tariffs and uncertain outcomes remain `pending` with null totals, never an invented zero. Customer billing remains inactive.

## Original Wiki sources

The workspace source upload accepts an optional `processing` field. Omit it or use `convert` for the existing conversion pipeline. Use `processing=original` to store the private original, stage the Wiki source in `inbox` with `conversion.status=not_required` and `indexing.status=pending`, and create no conversion job, usage scope, wiki run, sync or automatic analysis. The mode participates in the new original idempotency fingerprint; the default convert fingerprint is unchanged for existing clients. Outbox withdrawal behaves normally.

Original staging is off by default. `WIKI_ORIGINAL_SOURCES_ENABLED` is the single shared switch, declared in `compose.yaml` for the control plane and the gateway and defaulting to `false`. Set the same literal lowercase `true` in both planes, because the gateway accepts only that exact value. The switch needs no new token or credential.

- **Independent of the managed Wiki**: the flag does not start the Go Wiki worker, the fake filesystem companion, an external provider or the model catalog, and it does not change `WIKI_ENABLED`. Full Wiki behavior is unchanged.
- **Originals only**: with `WIKI_ENABLED=false` and the flag on, the control plane accepts `processing=original` only, and a `convert` upload is rejected. While both switches are off, the Wiki source surface stays closed.
- **Capability**: `GET /api/v1/atp/v3/capabilities` advertises `wiki_original_sources` on contract 3 when `WIKI_ENABLED=true` or `WIKI_ORIGINAL_SOURCES_ENABLED=true`. Contract 2 never advertises it.
- **Private storage**: originals stay in the configured private disk (`WIKI_SOURCE_DISK`, default `s3`). No public object URL, storage key or byte payload is exposed, and original staging adds no Wiki download extension beyond the existing source read.
- **Project guard preserved**: upload and source read still require the owning project and workspace. A foreign project cannot stage or read a source.
- **No spend at staging time**: staging an original creates no conversion job, queue work, indexing, usage scope, wiki run or provider call, so nothing is billed before an explicit paid turn. Only the source metadata of the staged original is retained.

## Operator configuration

The feature defaults to disabled. Set `CHAT_ATTACHMENTS_ENABLED=true` in both planes, `CHAT_ATTACHMENTS_CONTROL_URL` in the gateway and the same secret `CHAT_ATTACHMENTS_SERVICE_TOKEN` in both planes. Store the token with existing deployment secrets. Configure private S3. Legacy conversion additionally needs its existing providers, queue and scheduler. Protected text PDFs additionally need `CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED=true` on the control plane, scheduler, queue worker and gateway together, plus `PII_PROTECTED_FILE_IP` on the gateway only. Both stay off by default and do not change native behavior.

Original Wiki sources additionally need `WIKI_ORIGINAL_SOURCES_ENABLED=true` on the control plane and the gateway together. It is a non-secret switch that needs no new token or credential, stays off by default, leaves the managed Wiki untouched, and does not change the native attachment path. Originals are stored in the private `WIKI_SOURCE_DISK` (default `s3`), keep the existing project and workspace guard, and spend nothing at staging time.

The storage principal needs object upload, read, head and deletion permissions, including listing and deletion of versions for exact accepted-input object keys. Cleanup does not scan an unbounded prefix: every planned target key is committed before copy begins, so interrupted writes remain discoverable from their durable input intent. These defaults govern newly created attachments and do not rewrite retention on existing chat context or production data.

| Setting | Default |
| --- | --- |
| `CHAT_ATTACHMENTS_DISK` | `s3` |
| `WIKI_ORIGINAL_SOURCES_ENABLED` | `false` (originals-only staging, control plane and gateway) |
| `CHAT_ATTACHMENTS_MAX_UPLOAD_BYTES` | `1000000000` |
| `CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES` | `20971520` |
| `CHAT_ATTACHMENTS_MAX_TOTAL_ORIGINAL_BYTES` | `25165824` |
| `CHAT_ATTACHMENTS_MAX_COUNT` | `10` (configurable from 1 to 10) |
| `CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED` | `false` |
| `PII_PROTECTED_FILE_IP` | empty (protected stays off) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_BYTES` | `5242880` (5 MiB) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_TOTAL_BYTES` | `8388608` (8 MiB, aligned with PII) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_PAGES` | `200` |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_EXTRACTED_BYTES` | `16777216` |
| `CHAT_ATTACHMENTS_MAX_CONTEXT_BYTES` | `196608` |
| `CHAT_ATTACHMENTS_MAX_DERIVED_BYTES` | `67108864` |
| `CHAT_ATTACHMENTS_DRAFT_RETENTION_HOURS` | `24` |
| `CHAT_ATTACHMENTS_RETENTION_DAYS` | `14` |

The per-file and total native limits keep base64 payloads below practical transport limits. A file outside either limit fails with `422 attachment_original_resource_limit` before provider transport. Model capability and context length still apply. Synchronize the model catalog so `architecture.input_modalities` and `context_length` are current.

See [upgrades](../self-hosting/upgrades.md), [Wiki conversion](../wiki-conversion.md) and the [OpenAPI contract](../../packages/contracts/openapi.yaml).
