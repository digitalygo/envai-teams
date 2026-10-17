# Opt-in PII anonymization in team chats

Opt-in PII anonymization replaces personal data with deterministic category placeholders (`[LABEL_N]`) before any turn input reaches a language model. The gateway persists per-chat and per-turn dictionary mappings in PostgreSQL encrypted with AES-256-GCM under a dedicated key encryption key (`PII_DICTIONARY_KEK`) so active chats and crash recovery survive gateway restarts without placing raw PII or dictionary mappings in agent context, logs, traces, completions, or the metadata-only turn journal.

> [!note]
> **Implementation in progress:** the database schema (`pii_dictionary_scopes` and `pii_dictionary_turns`), control-plane input preparation and pruning (`App\Services\ChatAttachments\MessagePreparation` and `App\Jobs\PrunePiiDictionaries`), and the Go `internal/pii` package are in place. The Agent Team Protocol v3 (ATP v3) route and stream wiring examples below reflect the target contract while the gateway HTTP wiring is finalized.

## How opt-in anonymization works

1. **Default off (`anonymize: false`):** when `anonymize` is omitted or `false`, the gateway creates no PII state, makes zero calls to the PII service, and requires neither `PII_DICTIONARY_KEK` nor the PII analyzer on that turn.
2. **Server-authoritative dictionary with request overlay:** each opted-in chat maintains an encrypted dictionary scope in `pii_dictionary_scopes`. A caller may pass an optional `dictionary` object on message submission as an overlay on top of the server dictionary. Matching entries are idempotent; rebinding an existing `[LABEL_N]` placeholder to a different original or mapping the same normalized original to a second placeholder fails with `422`.
3. **Cumulative turn delta only:** the effective turn seed is the server dictionary merged with the validated request overlay. The per-turn `delta` stored in `pii_dictionary_turns` and emitted over ATP v3 contains only new placeholder allocations created after that effective seed.
4. **Synchronous claim-fenced persistence and stream ordering:** before sending anonymized text to any model, the gateway verifies the active turn lease and fence on `execution_turn_journal` (`FOR UPDATE`), increments the scope and turn revisions, and commits the re-encrypted AES-256-GCM envelopes to PostgreSQL. On the ATP v3 stream, `turn.started` is always emitted first with the sanitized initial `input` (which may already contain newly allocated `[LABEL_N]` placeholders); the initial `turn.dictionary.delta` follows immediately after `turn.started` and before any model inference or agent events, and any subsequent `turn.dictionary.delta` is emitted immediately after durable commit and before dependent new content is published or sent to a model.
5. **All model-bound turn paths covered:** user message text, projected attachment Markdown, orchestrator and subagent (`delegate_task`) prompts, chat title generation, context compaction, in-turn wiki helpers, and client tool results (`tool-output`) pass through the turn anonymizer before reaching any model provider, with no raw fallback on analyzer or store failure.

## Boundaries and non-goals

- **Attachment OCR:** raw Mistral OCR during attachment upload conversion remains permitted. In an opted-in turn, anonymization runs on the extracted Markdown projection before `turn.started.input` and before any model call.
- **No retroactive background opt-in:** independent background wiki ingestion jobs and earlier unprotected turns or uploads do not inherit a later turn's `anonymize: true` flag.
- **No automatic external de-anonymization:** the gateway never automatically restores raw PII in model outputs or outbound external/client tool arguments. Local placeholder resolution is limited to internal workspace filesystem and wiki reference lookups when operationally required.
- **Wire-only terminal enrichment:** `pii_dictionary_scopes` and `pii_dictionary_turns` are the only named storage exception for encrypted dictionary state; `execution_turn_journal`, `completions`, `chat_events`, and the Redis spool remain strictly metadata-only. Terminal enrichment with the cumulative turn dictionary delta is applied to all three terminal ATP v3 events (`turn.completed`, `turn.cancelled`, and `turn.failed`) on both the live stream and terminal recovery copies.

## API examples (implementation in progress)

### Sending an opted-in message with a seed overlay

All ATP v3 requests require `Authorization: Bearer <ENVAI_API_KEY>` and `X-Envai-Contract-Version: 3`. Non-boolean `anonymize` values return `422 invalid_anonymize`, and a non-empty `dictionary` when `anonymize` is not `true` returns `422 invalid_dictionary`.

```bash
curl --fail-with-body "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/messages" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H 'X-Envai-Contract-Version: 3' \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: msg-pii-1' \
  -d '{
    "message": "Prepare a summary for Mario Rossi at mario.rossi@example.com.",
    "anonymize": true,
    "dictionary": {
      "[FULLNAME_1]": "Mario Rossi"
    }
  }'
```

When `Idempotency-Key` is supplied with `anonymize: true`, `MessagePreparation` hashes `hash_version: 2` over `anonymize`, `message`, `attachment_ids`, and the canonical key-sorted `dictionary`. Unprotected messages (`anonymize: false` or omitted) keep the legacy `sha256([message, attachment_ids])` hash.

### Recovering the chat dictionary or a turn delta

If a client disconnects or a gateway replica restarts, recover the persisted dictionary from the authenticated gateway endpoint without relying on in-RAM SSE replay:

```bash
# Full authoritative dictionary map for the chat
curl --fail-with-body "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/dictionary" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H 'X-Envai-Contract-Version: 3'

# Cumulative delta allocated during a single turn (excludes the effective turn seed)
curl --fail-with-body "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/dictionary?turn_id=$TURN_ID" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H 'X-Envai-Contract-Version: 3'
```

Unknown, foreign, or expired (`expires_at <= clock_timestamp()`) records fail closed.

## Canonical placeholder categories and limits

Placeholder keys must match `^\[([A-Za-z0-9_]+)_([1-9][0-9]{0,8})\]$` using one of the 24 canonical category labels:

`AGE`, `AMOUNT`, `BUILDINGNUM`, `CATASTO`, `CF`, `CITY`, `CREDITCARDNUMBER`, `DATE`, `DOCID`, `EMAIL`, `FULLNAME`, `GENDER`, `IBAN`, `ID_DOC`, `IPADDR`, `ORG`, `PIVA`, `PROVINCE`, `STREET`, `TARGA`, `TELEPHONENUM`, `TIME`, `URL`, `ZIPCODE`.

| Limit | Value |
| --- | --- |
| Maximum dictionary entries (`MaxEntries`) | `10000` |
| Maximum placeholder key length | `255` characters |
| Maximum single original value (`MaxOriginalRunes`) | `4096` runes |
| Maximum aggregate original values (`MaxAggregateRunes`) | `1048576` runes |
| Maximum analysis HTTP request / response body | `8 MiB` (`8388608` bytes) |
| Default dictionary retention (`PII_DICTIONARY_RETENTION_DAYS`) | `14` days |

## Encryption, database grants, and retention

Each row in `pii_dictionary_scopes` and `pii_dictionary_turns` stores a versioned AES-256-GCM envelope (`{"v":1,"kid":"...","nonce":"...","ct":"..."}`). The additional authenticated data (AAD) binds `"envai-pii-record-v1"`, the record kind (`"scope"` or `"turn"`), `user_id`, `workspace_id`, `chat_id`, `turn_id` (empty for scope records), and the 64-bit big-endian `revision`. Forking a chat decrypts the live source scope and re-encrypts it at `revision = 1` under the destination chat's AAD.

- **Dedicated KEK and rotation:** configure `PII_DICTIONARY_KEK` with a base64-encoded 32-byte key and key identifier (`kid`). `Keyring` supports decrypting previous key IDs during key rotation while sealing all new writes with the current key. Never reuse the volatile Redis media unwrap keyring (`envai:media:key:*`). Back up `PII_DICTIONARY_KEK` alongside `APP_KEY` and `EXECUTION_SIGNING_KEK`.
- **Least-privilege PostgreSQL grants:** Laravel creates `pii_dictionary_scopes` and `pii_dictionary_turns` during `php artisan migrate`. Before starting `gateway` replicas, grant the Go runtime role `SELECT`, `INSERT`, and `UPDATE` (never `DELETE`) on both tables:

```sql
GRANT SELECT, INSERT, UPDATE ON TABLE
    public.pii_dictionary_scopes,
    public.pii_dictionary_turns
TO envai_gateway;
```

- **Retention and pruning:** rows expire after 14 days by default (`PII_DICTIONARY_RETENTION_DAYS=14` in `apps/control-plane/config/pii.php`). The control-plane job `App\Jobs\PrunePiiDictionaries` deletes expired rows from `pii_dictionary_turns` and `pii_dictionary_scopes` in chunks of 500. Because `PII_DICTIONARY_KEK` is a durable key backed up for crash recovery, row expiry and pruning enforce application-level retention and access control rather than cryptographic erasure of historical PostgreSQL backups or WAL archives.

See [DRC-opt-in-pii-anonymization.md](../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md), [chat attachments](chat-attachments.md), and [deployment](../self-hosting/deployment.md).
