# Wiki document conversion

The engine also serves [chat attachments](guides/chat-attachments.md), with a distinct owner and private S3 output instead of Wiki inbox publication. The format whitelist is shared; attachments do not create Wiki sources automatically.

**Status:** Current technical specification and operator gate reference for Wiki V1 document conversion, provider limits, callback authentication, and durable recovery commands. For public usage and deployment guides, see the [documentation index](index.md), [workspace knowledge](guides/workspace-knowledge.md), [configuration](reference/configuration.md), [deployment](self-hosting/deployment.md), and [Wiki V1 integration](wiki.md).

## Scope and deployment gates

The original upload limit is exactly **1,000,000,000 bytes, inclusive**. Upload durability and conversion completion are separate. Native Markdown/text, deterministic CSV, native XLSX, PDF/DOCX OCR, MP3, and audio-only MP4 are supported. Image uploads, legacy DOC/XLS, XLSM, PPTX, and other media containers are rejected.

OCR always requests `mistral-ocr-latest`. Transcription always uses the direct ElevenLabs `scribe_v2` asynchronous API. No transcription traffic goes through OpenRouter. Both provider configurations default to unverified and fail closed before a paid submission. Supply existing authorized credentials and a dedicated ElevenLabs webhook ID/secret, then verify account limits and callback fixtures before setting the corresponding `WIKI_*_LIMITS_VERIFIED` flag. This implementation and its tests do not provision credentials, register a webhook, or make paid provider calls.

Production requires PHP ZIP, XMLReader, DOM, iconv, BCMath, plus ffmpeg, ffprobe, pdfinfo, and qpdf. Billing remains inactive. No configured tariff means pending provider cost, not zero cost.

## Durable processing

The queue message contains only the conversion-job identity. A worker acquires a renewable, fenced database claim and checks the current source lifecycle. Native processing and ffmpeg renew the claim; ffmpeg is terminated when a claim is lost or the source is withdrawn. There is no application-wide audio-duration ceiling or subprocess wall-clock ceiling.

A paid call requires a persisted conversion attempt and usage invocation before network submission. An attempt marked submitting after a crash is uncertain and is never automatically submitted again. Synchronous OCR responses and authenticated asynchronous callbacks first enter a private S3 transport spool. Database checkpoints contain only identifiers, hashes, usage, and other metadata. A failed first checkpoint can recover the already-written spool by its attempt-specific prefix and content hash; ambiguous multiple payloads require investigation.

The durable RAW text is created only in the existing FFS, with a stable mutation ID, create-if-absent, and an FFS-authoritative lease fence. Receipt lookup precedes rewriting or native regeneration. Completion atomically projects verified FFS metadata and moves an active source to inbox. It does not index the source, run a wiki team, or emit a processed event. Recovered receipts never decrease a newer lifecycle revision. Withdrawn/deleted sources remain withdrawn; late committed outputs are deleted by opaque handle with CAS, with a durable cleanup receipt or authenticated proof that that handle is absent.

`wiki:recover-conversions` recovers queued obligations, expired claims, received results, due technical retries, known-transcript retrieval, and completed-spool cleanup. Technical recovery defaults to three failures with exponential backoff; exhaustion stays visible. `wiki:prune-conversion-spools` removes expired orphan/terminal transport payloads after a default 24 hours, while preserving active recovery obligations. Spools are temporary transport, not an alternative Markdown store or content history.

## Fidelity and resource policy

- MD/TXT: preserve UTF-8 characters and original newlines. A BOM selects UTF-8/16/32; a declared Windows-1252 or ISO-8859-1 encoding is also accepted by the converter. Invalid encoding, NUL, conflicting BOM, and unsupported encodings fail explicitly. The original remains unchanged.
- CSV: strict quoting, escaped quotes, multiline fields, empty cells, ragged rows, and formula-looking strings are preserved. Delimiter detection considers comma, semicolon, tab, and pipe; ambiguous input requires an explicit delimiter. Row 1 is preserved without silently assuming it is a header. Output uses ordered, JSON-encoded row values, not interpreted formulas.
- XLSX: every worksheet, including hidden sheets, is emitted in workbook order. Sparse coordinates, stored lexical values, types, style indices, formula text/attributes, and separately marked cached values are retained. Shared formulas retain their group/reference metadata and are not recalculated. External links are not followed; macros, unsafe ZIP members, XML entities, malformed/truncated XML, and expansion attacks are rejected. Charts are not visually interpreted. Dates retain stored values and style indices rather than invented formatting.
- PDF/DOCX: all pages are requested without a page selector. PDF page counts are independently checked with pdfinfo; a bounded whitespace/BOM prefix and empty-password encryption are normalized in a private copy. Password-required or structurally corrupt PDFs fail before OCR, and the original remains immutable. OCR receives the prepared private object when normalization was necessary. DOCX completeness is based on the provider's all-pages response, not unreliable OOXML layout counts. Page order and count are validated. Images referenced by returned Markdown become embedded data URIs, avoiding expiring links. Missing assets or incomplete pages fail explicitly.
- MP3: original audio bytes are submitted after probing. MP4: ffmpeg extracts only audio; every audio track is mixed with its measured source-start offset, normalized to mono 16 kHz FLAC, and marked audio_only/visual_analysis=false. Track count, codecs, channels, start times, normalization, prepared checksum, and local duration provenance are recorded. Local probe duration and the last word timestamp are never represented as billed duration. Missing audio and no transcribable speech fail explicitly.

Safety/resource limits are separate from the original upload limit. Defaults: OOXML expansion 2 GB, 100,000 entries, 8 MiB per expanded part; XLSX 1,000 sheets, 100,000 cells per sheet, 100,000 shared strings, 16 MiB shared-string text, and 1 MiB XML nodes. CSV limits are 1 MiB per cell, 8 MiB per row, and 100,000 columns. Provider responses/callbacks default to 8 MiB. The FFS JSON document cap defaults to 64 MiB. Parsing and serialization caps additionally shrink to available PHP memory with a safety reserve and conservative expansion factor. Exceeding a limit produces an explicit recoverable resource error; no partial output is published as complete.

Provider defaults pending account verification are 50,000,000 bytes for OCR and 1,000,000,000 prepared-audio bytes / 36,000 seconds for transcription. These are provider submission limits, not a second application upload or duration cap. This version does not silently segment or truncate oversized audio: it preserves the original and reports `provider_limit_exceeded`. Full segment manifests/reassembly would require an explicit implementation and compatibility validation before activation.

## Callback authentication and recovery

The dedicated endpoint is `POST /api/v1/wiki/providers/elevenlabs/callback`. It uses the ElevenLabs HMAC secret, independently of outgoing wiki webhooks and owner JWT authentication. Verification uses the exact raw request bytes and `t=<timestamp>,v0=<HMAC-SHA256>`; both stale and excessively future timestamps are rejected. The tolerance defaults to 1,800 seconds. Verification precedes payload use.

The handler supports two explicitly documented success variants: `speech_to_text_transcription` with `data.transcription`, and `speech_to_text.completed` with direct or nested transcript data. Unknown event/failure variants are rejected rather than guessed. The provider documentation currently presents these inconsistent variants; authenticated live fixtures remain a deployment gate.

Correlation checks account scope, local attempt/invocation/source identities, a per-attempt nonce, and any previously bound provider request/transcription IDs. Callback-before-submit-ack, exact/semantic duplicates, conflicting result bodies, stale acknowledgements, and late callbacks after deletion are covered by tests. Successful HTTP acknowledgement follows durable spool and metadata acquisition; a queue-dispatch crash is recoverable from the persisted obligation.

`request_id` and `transcription_id` are never interchangeable. Only an already-known transcription ID can be retrieved with the documented transcript GET endpoint. A 404 means unavailable, not documented job progress, and does not trigger automatic polling or a new AI submission. The delayed known-ID fallback defaults to 15 minutes after acceptance. With `enable_logging=false`, transcript retrieval is disabled because provider storage is unavailable in that mode. A request with no known transcript ID remains explicitly pending/uncertain until an authenticated result arrives or an operator resolves it.

## Cost evidence

Every actual provider submission has one durable usage invocation. Callback redelivery, known-transcript retrieval, spool recovery, and FFS receipt recovery do not create another AI invocation. OCR records actual pages/bytes and any returned resolved model. Transcription records provider-reported `audio_duration_secs` when present; missing duration remains unknown. Partial usage on failed calls is retained without pretending it is a complete final price.

Tariffs are optional, account-specific configuration snapshots captured before submission. A tariff must identify account, exact applicable model, unit, ID/version, currency, decimal unit price, minimum units, and rounding step. Calculation uses decimal arithmetic and preserves its provenance and formula. OCR pricing requires a returned resolved model; a stable requested `scribe_v2` can match its explicit tariff without inventing a resolved-model field. No list price, account credit balance, FX rate, markup, wallet, or customer charge is fabricated.

## Official API references checked on 2026-10-13

- [Mistral OCR API](https://docs.mistral.ai/api/endpoint/ocr)
- [Mistral document processor](https://docs.mistral.ai/studio/document-processing/basic_ocr)
- [ElevenLabs create transcript](https://elevenlabs.io/docs/api-reference/speech-to-text/convert)
- [ElevenLabs asynchronous transcription guide](https://elevenlabs.io/docs/eleven-api/guides/how-to/speech-to-text/batch/webhooks)
- [ElevenLabs retrieve transcript](https://elevenlabs.io/docs/api-reference/speech-to-text/get)
- [ElevenLabs webhook authentication](https://elevenlabs.io/docs/eleven-api/resources/webhooks)
- [Official Python HMAC verifier](https://github.com/elevenlabs/elevenlabs-python/blob/main/src/elevenlabs/webhooks_custom.py)

Tests use synthetic documents, local ffmpeg/pdfinfo, HTTP fakes, private filesystem fakes, and real PostgreSQL. They do not prove live provider quota, tariff applicability, delivery retry guarantees, or production account readiness.

## Durable queue requirement

Conversion producers dispatch only to configured database, Redis, SQS, or Beanstalkd queue drivers. Inline, null, deferred, background, unknown, and composite failover drivers do not run conversion during upload or callback requests. The durable conversion row and callback spool remain recoverable. `wiki:recover-conversions` exits unsuccessfully with `async_queue_required` until a supported durable connection is configured. Composite failover is deliberately rejected because a fallback can execute inline or lack durable delivery.

## Claim and terminal-state safety

Authoritative conversion claim decisions use the PostgreSQL wall clock after row locks are acquired. Renewal cannot resurrect an expired claim, and provider preparation/submission revalidates after accounting lock waits. Duplicate queue deliveries respect the durable retry deadline and exhaustion budget. Failure, completion, and withdrawal close usage scope atomically with their terminal state; eligible technical retries leave the scope open. Prepared intents cancelled before any submission retain an audit row marked `cancelled` / `provider_not_submitted`, without inventing a provider-reported cost. Authenticated new callback results can reopen exhausted result-processing eligibility without authorizing another paid submission.
