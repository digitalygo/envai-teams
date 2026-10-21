# Attachments in team chats

Chat attachments use the Wiki conversion engine with a distinct chat owner. Originals and canonical Markdown remain in private S3 storage. Uploads create no Wiki source, category, index entry or maintenance operation.

## Upload, convert, then send

Check `GET /api/v1/atp/v3/capabilities` for `chat_attachments` before sending attachment IDs. Earlier contract-3 servers can ignore unknown message fields; selecting contract `3` alone does not prove attachment support.

1. Upload multipart `file` to `POST /api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments` with a distinct `Idempotency-Key` per logical upload. Identical replay returns the same attachment; changed input returns `409 idempotency_conflict`.
2. Poll `GET .../attachments/{attachment_id}` until conversion completes. Upload acceptance is asynchronous and opens no chat turn. A polling timeout neither cancels conversion nor authorizes another paid submission.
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

After the returned attachment becomes ready, post this JSON with `Content-Type: application/json` and an independent message idempotency key:

```json
{
  "message": "Summarize this invoice.",
  "attachment_ids": ["catt_<ulid>"]
}
```

## Failure and retry

Every selected attachment must be ready. Pending conversion returns `409 attachment_not_ready`; failed conversion returns `409 attachment_failed`. No turn starts and no file is silently omitted. Retry the failed conversion when `conversion.retryable` permits it, or explicitly remove that file and send the reduced selection.

`POST .../attachments/{attachment_id}/retry` requires its own idempotency key. Successful conversions are reused. `recoverable` describes scheduled technical recovery; `retryable` describes permission for a new attempt. Uncertain submissions cannot be resubmitted merely because the client timed out. Recovery checks stored results, callbacks and provider identifiers first.

Message idempotency fixes the original text, ordered IDs, derivative revisions/checksums and accepted turn. Repeating the key retrieves that acceptance, including after termination, while its retained input snapshot exists. The snapshot defaults to 14 days after acceptance; it does not request a second answer. Changed payloads require new keys. Content snapshots are separate from metadata-only completions, usage, journal records and traces.

## Supported input

| Extension | Conversion | Boundaries |
| --- | --- | --- |
| `.md`, `.txt` | Native UTF-8 text | Encoding validation; no AI conversion |
| `.csv` | Native textual data | No spreadsheet execution |
| `.xlsx` | Native workbook Markdown | Coordinates, stored lexical values, formulas and caches; formulas are not executed |
| `.pdf`, `.docx` | Mistral OCR | Markdown; PDF structure and page completeness are checked |
| `.mp3` | Direct ElevenLabs Scribe | Speech transcription |
| `.mp4` | Audio extraction, then Scribe | All audio tracks mixed; no frame or visual analysis |

Other extensions are rejected. Image-generation uploads are a separate API. Conversion promises neither Office editing/layout preservation nor automatic mounting of originals in execution tools.

Originals remain unchanged. A PDF may have at most 1024 bytes of permitted whitespace/UTF-8 BOM prefix, followed by a structurally valid PDF. Empty-password encryption is removed from a private copy; password-required input returns `pdf_password_required`. OCR receives the prepared private object when preparation is necessary.

Canonical OCR Markdown retains image assets. The text-only prompt projection replaces base64 images with a notice that visual contents were not analyzed. It sends no multimodal image blocks and selects no model-specific route.

The complete textual projection must fit the context budget. There is no silent truncation, hidden page selection or automatic source summarization to make a file fit. Oversized input returns `422 attachment_context_limit_exceeded`, preserving the converted file. Conversation compaction remains explicitly signaled. The gateway consults model-catalog context lengths and uses a conservative byte-based budget with room for prompts, tools and responses.

## Isolation, retention and cost

An ID alone grants no access. Upload, status, retry, download and preparation verify the owning project, workspace and chat (`UploadChatAttachment` and `RetryChatAttachment` require a project API key). A different chat in the same workspace cannot attach the ID directly. Authorized forks can inherit conversation text but gain no authority over source-chat originals; restore text also grants no file access.

`GET .../attachments` recovers attachment metadata. `GET .../{attachment_id}/download?kind=original` downloads the original; `kind=derived` downloads canonical Markdown after conversion. `DELETE .../{attachment_id}` withdraws access immediately and retries physical cleanup. Removal does not erase information already present in messages, compaction summaries or authorized forks.

Defaults are 24 hours for drafts and 14 days for accepted attachments. `chat-attachments:cleanup` runs every ten minutes and retries cleanup of originals, derivatives, prepared objects and transport spools. Live conversion leases, checked against database time under the owner lock, delay physical deletion while access stays withdrawn. Recognized transient object or spool cleanup failures return `202` with lifecycle `deleting`; the scheduled cleanup retries physical removal. Input snapshots have matching configured retention.

OCR/transcription costs belong to upload scopes linked to the attachment. Team inference and compaction belong to the turn. Derivative reuse does not bill conversion again. Explicit conversion retries create linked accounting cycles; prior observations remain attributable. Missing tariffs and uncertain outcomes remain `pending` with null totals, never an invented zero. Customer billing remains inactive.

## Operator configuration

The feature defaults to disabled. Set `CHAT_ATTACHMENTS_ENABLED=true` in both planes, `CHAT_ATTACHMENTS_CONTROL_URL` in the gateway and the same secret `CHAT_ATTACHMENTS_SERVICE_TOKEN` in both planes. Store the token with existing deployment secrets. Configure private S3 and existing conversion providers; the durable queue and scheduler must run.

The storage principal needs object upload, read, head and deletion permissions, including deletion of recorded versions, plus bucket listing restricted to the attachment and conversion-preparation prefixes. Cleanup enumerates each source-owned prefix to recover objects stored before a lost database acknowledgment. These defaults govern newly created attachments and do not rewrite retention on existing chat context or production data.

| Setting | Default |
| --- | --- |
| `CHAT_ATTACHMENTS_DISK` | `s3` |
| `CHAT_ATTACHMENTS_MAX_UPLOAD_BYTES` | `1000000000` |
| `CHAT_ATTACHMENTS_MAX_COUNT` | `10` (configurable from 1 to 10) |
| `CHAT_ATTACHMENTS_MAX_CONTEXT_BYTES` | `196608` |
| `CHAT_ATTACHMENTS_MAX_DERIVED_BYTES` | `67108864` |
| `CHAT_ATTACHMENTS_DRAFT_RETENTION_HOURS` | `24` |
| `CHAT_ATTACHMENTS_RETENTION_DAYS` | `14` |

Provider limits can be lower than upload limits: OCR defaults to 50,000,000 bytes; audio has independent prepared-byte and duration limits. These limits do not imply segmentation. Synchronize the model catalog so context lengths are available. Server images include `qpdf`, `pdfinfo`, `ffmpeg` and `ffprobe`.

See [upgrades](../self-hosting/upgrades.md), [Wiki conversion](../wiki-conversion.md) and the [OpenAPI contract](../../packages/contracts/openapi.yaml).
