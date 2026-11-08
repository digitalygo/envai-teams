# Attachments in team chats

Chat attachments deliver private original files directly to models that accept native file input. Uploading does not start OCR, transcription, Markdown conversion or any other extraction. The original bytes stay unchanged in private storage and reach the provider only through an authorized, hash-checked internal path.

Legacy attachments created before the native pipeline remain readable. Their existing converted derivatives stay valid, and an accepted converted input replay is served unchanged without a second paid conversion. New uploads never create conversion work.

## Upload and send

Check `GET /api/v1/atp/v3/capabilities` for `chat_attachments` before sending attachment IDs. The `chat_attachment_originals` feature confirms that selected originals are delivered as native model content parts. Earlier contract-3 servers can ignore unknown message fields; selecting contract `3` alone does not prove attachment support.

1. Upload multipart `file` to `POST /api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments` with a distinct `Idempotency-Key` per logical upload. Identical replay returns the same attachment; changed input returns `409 idempotency_conflict`.
2. Read `GET .../attachments/{attachment_id}` once. A native upload is ready when the original is durably stored and its checksum is verified. `conversion.status` is `not_required` and `derived` is `null`. No polling or conversion wait is needed.
3. Send text and ordered `attachment_ids` to `/api/v1/atp/v3/chats/{chat_id}/messages` with a stable message `Idempotency-Key`. The acknowledgment confirms the same ordered IDs and `turn_id`. Open the event stream before sending, as for ordinary turns.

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

Chat upload currently accepts MD, TXT, CSV, PDF, MP3 and MP4 only. DOCX and XLSX are not claimed as native chat inputs. They remain valid original Wiki sources for a future agent tool, but uploading such a file is rejected at upload with `422 unsupported_native_format`; the message stage never sees it.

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

## Private accepted snapshots

Preparing a native message first commits a durable pending input intent with every planned private target key, then copies each original outside the SQL transaction and finalizes the input only after checksum verification. A replay resumes a pending snapshot or returns `503 attachment_input_preparation_pending`; an unfinished snapshot is never accepted. The public manifest contains only the attachment ID, original name, MIME type, revision, byte length, SHA-256, native mode and `not_required` conversion state. Storage keys, data URLs and bytes never appear in SSE events, public snapshots, restore bodies, traces, completions, journals or provider error logs.

The private snapshot is what later turns, hydration, compaction and authorized forks resolve. Withdrawing the original removes public download access and the source object, but an already accepted message keeps its private snapshot until the configured retention ends. Expired, missing, tampered or forged references fail closed before provider transport. A fork can reuse accepted private content in the same project and workspace, but it gains no authority over source-chat download endpoints.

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

## Operator configuration

The feature defaults to disabled. Set `CHAT_ATTACHMENTS_ENABLED=true` in both planes, `CHAT_ATTACHMENTS_CONTROL_URL` in the gateway and the same secret `CHAT_ATTACHMENTS_SERVICE_TOKEN` in both planes. Store the token with existing deployment secrets. Configure private S3. Legacy conversion additionally needs its existing providers, queue and scheduler.

The storage principal needs object upload, read, head and deletion permissions, including listing and deletion of versions for exact accepted-input object keys. Cleanup does not scan an unbounded prefix: every planned target key is committed before copy begins, so interrupted writes remain discoverable from their durable input intent. These defaults govern newly created attachments and do not rewrite retention on existing chat context or production data.

| Setting | Default |
| --- | --- |
| `CHAT_ATTACHMENTS_DISK` | `s3` |
| `CHAT_ATTACHMENTS_MAX_UPLOAD_BYTES` | `1000000000` |
| `CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES` | `20971520` |
| `CHAT_ATTACHMENTS_MAX_TOTAL_ORIGINAL_BYTES` | `25165824` |
| `CHAT_ATTACHMENTS_MAX_COUNT` | `10` (configurable from 1 to 10) |
| `CHAT_ATTACHMENTS_MAX_CONTEXT_BYTES` | `196608` |
| `CHAT_ATTACHMENTS_MAX_DERIVED_BYTES` | `67108864` |
| `CHAT_ATTACHMENTS_DRAFT_RETENTION_HOURS` | `24` |
| `CHAT_ATTACHMENTS_RETENTION_DAYS` | `14` |

The per-file and total native limits keep base64 payloads below practical transport limits. A file outside either limit fails with `422 attachment_original_resource_limit` before provider transport. Model capability and context length still apply. Synchronize the model catalog so `architecture.input_modalities` and `context_length` are current.

See [upgrades](../self-hosting/upgrades.md), [Wiki conversion](../wiki-conversion.md) and the [OpenAPI contract](../../packages/contracts/openapi.yaml).
