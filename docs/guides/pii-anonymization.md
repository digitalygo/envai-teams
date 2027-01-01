# Opt-in PII anonymization in team chats

Opt-in PII anonymization transforms new protected content into deterministic category placeholders (`[LABEL_N]`) before model reuse. The client owns the certified conversation context and complete dictionary for each chat. Envai Teams keeps encrypted per-chat and per-turn mappings temporarily for active execution and recovery, not as the client's indefinite transcript. The mapping is never sent to a language model.

## Client-owned protected history

1. Start a protected chat with `anonymize: true`, an idempotency key and the new message. A dictionary seed is optional. For an ordinary unprotected chat (`anonymize: false` or omitted), the PII service is not called.
2. After a successful terminal turn, retrieve `GET /api/v1/atp/v3/chats/{chat_id}/protected-context?turn_id={turn_id}`. The response contains the protected model-history projection, its dictionary and revision, the matching turn ID, the certified terminal event sequence and an opaque integrity receipt. Persist these together atomically in the trusted client backend. Encrypt private dictionary and transcript storage, do not log the mapping or receipt, and isolate records by tenant and chat.
3. On the next message, provide the unchanged certified response as `protected_context` and the new message as `message`. The top-level `dictionary` remains an optional append-only overlay, for additional mappings acquired after the certified snapshot (for example during an intervening failed turn). It need not duplicate the snapshot dictionary during normal operation. Existing mappings must not be rebound. Provide resume_after_seq when the client has observed a greater cursor in the same chat (such as failure events); Teams advances new live event sequence numbers from the certified/client cursor without replaying any historical tool or model work.
4. Teams validates receipt, scope, position and dictionary before using protected history. Only new material is submitted to the PII analyzer, including newly protected tool fields and newly introduced text needed for model reuse. Previous certified text is forwarded to the model as context, not reanalyzed. The full current *chat* dictionary remains separate metadata sent to the private analyzer so existing entity placeholders remain consistent. It is not sent to the model.
5. The client can resubmit its most recent certified history after the gateway's retention expires. The receipt is bound to the exact history and dictionary, and validated using the configured signing keyring without retaining that transcript indefinitely. A missing, invalid, foreign or mismatched receipt is not a trusted protected-history recovery. Do not silently downgrade to a plain context import or retry a failed turn.
6. Delete the client's transcript, dictionary, and receipt when deleting the chat. New chats use new independent dictionary scopes. Do not share placeholders across chats, or reuse a receipt for another chat.

The response is a model-history projection, not a reconstruction of user-facing messages. Keep local UI records separately, including failures and exchanges that must not be replayed as model history. Use the same idempotency key only for an identical admission, and never replay tool execution merely to recover context. Store only a successfully certified snapshot; a failed turn may produce mappings needed for authorized display, but its partial tool chain is not a certified transcript.

## Tool field policy

Tool authors explicitly decide which fields need anonymization. This applies to both client and server-side tools. Missing policy, an empty policy, or an unlisted field defaults to `none`. Existing built-in server-side tools also default to `none`; do not assume that opt-in chat anonymization alone protects an unannotated tool field.

| Mode | On a protected turn |
| --- | --- |
| `none` | Never sends this field to PII; retains original type and value. |
| `required` | Always sends the field through the protected path; cannot be disabled by an override. A required tool invocation without an active protected turn fails closed. |
| `optional` | Defaults to `none`; protect only when explicitly selected for the current admitted request or pending invocation. |

Use JSON Pointer paths; an array wildcard `*` selects elements. Declare input and output policies separately. For example, a fictitious tool can protect a response while keeping its identifier and timestamp unchanged:

```json
{
  "pii": {
    "input": {},
    "output": {
      "/id": "none",
      "/utc_time": "none",
      "/response": "required"
    }
  }
}
```

With `optional` instead of `required`, the trusted client may specify `pii_fields: ["/response"]` on `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` for that pending call. On message admission `tool_pii_fields` can select declared optional paths by tool and direction for that turn. Neither selection persists to a later message. A selection cannot disable required fields or authorize a different tool. The ability to execute tools and resolve known placeholders for authorized local execution is independent of the field policy.

The existing Wiki tools and the internal Wiki workflow retain their original unprotected behavior. Agents that need protected retrieval can explicitly enable the dedicated read-only variants wiki_read_source_pii and wiki_read_artifact_pii, instead of their plain equivalents. They use the same authorized retrieval handlers and protect only the actual document content (raw source /content or artifact /document/content). IDs, paths, revisions and technical metadata remain none. These variants require a protected turn and must not silently return an unprotected body. Protected consumers use explicitly selected Wiki catalog and retrieval tools; do not automatically offer plain catalogs that could include document-derived summaries. Enabling them does not grant write or extra workspace permissions.

The tool author must classify every sensitive field, including nested results and error payloads. Omitting a path is an explicit no-anonymization decision. Protecting selected fields is not a universal data loss prevention system, and no analyzer quality guarantee is implied by workflow or schema tests.

## Boundaries, fail-closed checks, and non-goals

- **Metadata is not analyzed:** tool names, descriptions and schemas retain their registered values (with structural validation). Tool values follow the field policy above; an unannotated native or client tool does not automatically pass its arguments or results through the analyzer. New user prompts and protected attachment projections still require protection. Do not put content that needs anonymization in a filename or static tool schema. This change does not retroactively certify existing chat history.
- **Attachment OCR versus turn protection:** raw Mistral OCR during attachment upload conversion remains permitted. In an opted-in turn, anonymization runs on the extracted Markdown projection before `turn.started.input` and before any model call.
- **Conservative rejection of native files (including history):** native file attachments (`mode: "native"` / binary `Files` payloads) cannot be anonymized by the text-based PII analyzer and are conservatively rejected before any model call whenever they would otherwise be sent in an `anonymize: true` turn, including native file references carried in prior conversation history or restored context. Only text-projected attachments whose extracted Markdown passes through the turn anonymizer are permitted in protected turns.
- **No retroactive background opt-in:** independent background wiki ingestion jobs (`inbox`, `outbox`, `sync`) and earlier unprotected turns or uploads do not inherit a later turn's `anonymize: true` flag.
- **Fail-closed protected payloads (no truncation):** protected turns reject invalid or unsupported inputs explicitly rather than truncating or passing raw values through:
  - Embedded `data:` URIs (`pii.ContainsDataURI`) and base64-like payloads of 128 bytes or longer fail closed (`ErrUnsupportedJSON`).
  - Selected tool fields, including numeric values, must follow the configured policy and maintain valid types; unselected fields are not sent to PII. Invalid protected shapes fail closed rather than silently changing types.
  - Invalid tool schema structures fail closed (`ErrUnsupportedJSON`) without submitting their keys or descriptions to the analyzer.
  - Unknown or unmapped `[LABEL_N]` placeholder references in user input, history, tool arguments, or restored context fail closed (`ErrPlaceholder`).
  - Inputs or serialized provider requests exceeding `MaxRequestBytes` (`8 MiB`) or `MaxResponseBytes` (`8 MiB`), or exceeding the upstream private PII service `100,000`-character per-call text limit, fail closed without silent truncation.
- **Local resource identifier resolution only (`ResolveLocal`):** the gateway never automatically restores raw PII in model outputs, assistant titles, tool responses, search queries, code execution inputs, or outbound external/client tool arguments. During an active protected turn, `ResolveLocal` resolves known `[LABEL_N]` placeholders only on the internal workspace target identifier fields of `read`, `list`, `stat`, `write` (`path`), `wiki_read`, `wiki_write` (`page`), `skill_read` (`name`), `wiki_read_source` (`file_id`, `path`), and `wiki_confirm_inbox_file` (`path`), plus the `delegate_task` `subagent_type` selector (resolved before the authorized team lookup; an unknown placeholder fails closed, the selected agent must still be authorized, and depth and derived permissions are unchanged), and skips external URLs (`http`, `https`, `mailto:`, `data:`). This resolves the target path or page identifier after standard user, workspace, and agent permission checks without changing write permissions or de-anonymizing file content. `delegate_task` `prompt`, `description`, results, and context are never de-anonymized.
- **Provider responses are not anonymized on receipt:** assistant text, deltas, titles and summaries are not sent to the PII analyzer for presentation or local history. UTF-8, size and structural validation still apply. A provider can generate personal data on its own; this feature protects what we send to models and is not an output DLP filter. When new assistant content or a model-written summary is needed for reuse, Teams protects the new model-bound projection once. Tool calls and results follow their declared field policy. Already certified prior context is not analyzed again.
- **Wire-only terminal enrichment:** `pii_dictionary_scopes` and `pii_dictionary_turns` are the only named storage exception for encrypted dictionary state. `chat_events` trace rows (which drop the dictionary fields), the `completions` table (which has no `anonymize` or revision column), `chat_contexts`, and the Redis spool never store dictionary mappings. The only durable metadata is the `anonymize: true` flag and `dictionary_revision` inside `execution_turn_journal.completion_payload` and the immutable `terminal_snapshot`, never `dictionary_delta` or any mapping. Terminal enrichment with `anonymize: true`, `dictionary_revision`, and `dictionary_delta` is applied to all three terminal ATP v3 events (`turn.completed`, `turn.cancelled`, and `turn.failed`) only on the live SSE stream and terminal recovery wire copies.

## API examples

### Recover and send a certified snapshot

```bash
curl --fail-with-body "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/protected-context?turn_id=$TURN_ID" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H 'X-Envai-Contract-Version: 3' \
  -o "$PROTECTED_SNAPSHOT_PATH"
```

Use a private storage path with restrictive permissions (in an application, use encrypted database storage rather than a local JSON file). To submit the next turn, set `protected_context` to the exact returned object and supply the new `message` with `anonymize: true` and a new `Idempotency-Key`. Do not send the dictionary to the provider, include it in telemetry, or reconstruct receipt contents. The combined protected admission body limit remains 8 MiB. A valid receipt avoids re-analyzing the old transcript even when it exceeds the private analyzer's per-call text limit.


### Sending an opted-in message with a seed overlay

All ATP v3 requests require `Authorization: Bearer <ENVAI_API_KEY>` and `X-Envai-Contract-Version: 3`. Non-boolean `anonymize` values (or duplicate `anonymize` JSON keys) return `422 invalid_anonymize`, and a non-empty or malformed `dictionary` (or a `dictionary` supplied when `anonymize` is not `true`) returns `422 invalid_dictionary`. When `anonymize: true` is requested on a gateway without `piiService` configured, the gateway returns `503 pii_unavailable`.

```bash
curl --fail-with-body "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/messages" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H 'X-Envai-Contract-Version: 3' \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: msg-pii-1' \
  -d '{
    "message": "Prepare a summary for Mario Rossi at mario.rossi@example.com.",
    "attachment_ids": [],
    "anonymize": true,
    "dictionary": {
      "[FULLNAME_1]": "Mario Rossi"
    }
  }'
```

Accepted response (`202 Accepted`):

```json
{
  "status": "accepted",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
  "attachment_ids": [],
  "anonymize": true
}
```

When `Idempotency-Key` is supplied with `anonymize: true`, `MessagePreparation` hashes `hash_version: 2` over `anonymize`, `message`, `attachment_ids`, and the canonical key-sorted `dictionary`. Unprotected messages (`anonymize: false` or omitted) keep the legacy `sha256([message, attachment_ids])` hash and the default `COMPLETION_BODY_LIMIT` (`1 MiB`), whereas `POST /api/v1/atp/v3/chats/{chat_id}/messages` accepts up to `8 MiB` when `anonymize: true`.

### Recovering the chat dictionary or a turn delta

If a client disconnects or a gateway replica restarts, recover the persisted dictionary from the authenticated gateway endpoint (`GET /api/v1/atp/v3/chats/{chat_id}/dictionary`) without relying on in-RAM SSE replay. Responses always include `Cache-Control: no-store`, `X-Envai-Contract-Version: 3`, and `Vary: X-Envai-Contract-Version`:

```bash
# Full authoritative dictionary map for the chat (`ChatDictionaryResponse`, operation `recoverChatDictionary`)
curl --fail-with-body "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/dictionary" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H 'X-Envai-Contract-Version: 3'

# Cumulative delta allocated during a single turn (`TurnDictionaryResponse`)
curl --fail-with-body "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/dictionary?turn_id=$TURN_ID" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H 'X-Envai-Contract-Version: 3'
```

Full chat dictionary response (`200 OK` without `turn_id`):

```json
{
  "chat_id": "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ",
  "dictionary": {
    "[EMAIL_1]": "alice@example.test",
    "[FULLNAME_1]": "Mario Rossi"
  },
  "dictionary_revision": 2
}
```

Per-turn delta response (`200 OK` with `?turn_id=cmpl_...`):

```json
{
  "chat_id": "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ",
  "turn_id": "cmpl_01J5ABCDEFGHJKMNPQRSTVWXYZ",
  "dictionary_delta": {
    "[EMAIL_1]": "alice@example.test"
  },
  "dictionary_revision": 2
}
```

Error responses on `GET /api/v1/atp/v3/chats/{chat_id}/dictionary`:

- `400 unsupported_contract_version`: malformed or unsupported `X-Envai-Contract-Version`.
- `401 unauthenticated`: missing or invalid bearer token.
- `404 not_found`: unknown or foreign `chat_id`, or no dictionary state recorded for the requested chat or `turn_id` (`ErrNotFound`).
- `422 invalid_turn_id`: `turn_id` query parameter is longer than 80 bytes (the public OpenAPI schema further constrains `turn_id` to the `cmpl_<ulid>` pattern).
- `426 contract_upgrade_required`: missing `X-Envai-Contract-Version` header (the request negotiates legacy version `2`, which `/api/v1/atp/v3/*` rejects) or an explicit `2`; the response carries `X-Envai-Required-Contract-Version: 3`.
- `503 pii_unavailable` or `503 dictionary_unavailable`: PII service not configured on the gateway (checked after chat ownership, so unknown or foreign chats still return `404`), or the stored dictionary row is expired (`expires_at <= clock_timestamp()`), corrupted (`ErrCorrupt`), or unreachable.

### Restore and fork behavior with placeholders

- **Restore (`POST /api/v1/atp/v3/chats/{chat_id}/restore`):** if the submitted `orchestrator_context` (`content` or assistant `tool_calls[].arguments`) contains no reserved `[LABEL_N]` placeholder tokens (`pii.HasPlaceholderReferences`), restore succeeds as plain text without loading or requiring PII dictionary state. If any message or tool-call argument contains a canonical `[LABEL_N]` token, the gateway recovers the chat's active `pii_dictionary_scopes` mapping and verifies every placeholder reference; missing, expired, or unmapped placeholders fail closed with `422 validation_error` (`invalid orchestrator context`). Assistant entries may carry optional `tool_calls` (`id`, `name`, `arguments`), which the OpenAPI `OrchestratorContextItem` schema documents and which are scanned for placeholders like `content`.
- **Fork (`POST /api/v1/atp/v3/chats/{chat_id}/fork`):** when the source chat has a live `pii_dictionary_scopes` row, the gateway decrypts it and re-encrypts a fresh scope row for the destination chat at `revision = 1` under the destination chat's AAD. If the source chat has no dictionary scope but its history contains `[LABEL_N]` placeholders, or if the source dictionary is expired or corrupt, fork fails closed with `422 invalid_fork_destination`.

## Canonical placeholder categories and limits

Every new analyzer call from Teams (JSON text, protected tool and Wiki fields, and pinned multipart file analysis) sends an explicit, nonempty category allowlist: `BUILDINGNUM`, `CATASTO`, `CF`, `CREDITCARDNUMBER`, `EMAIL`, `FULLNAME`, `IBAN`, `ID_DOC`, `ORG`, `PIVA`, `STREET`, `TARGA`, `TELEPHONENUM`, `ZIPCODE`. The categories `DOCID`, `CITY`, `PROVINCE`, `DATE`, `TIME`, `AMOUNT`, `URL`, `IPADDR`, `AGE` and `GENDER` are not requested for fresh allocations. Responses that try to allocate a new disabled-category token fail closed. This is a detection-category policy, not a guarantee of how a model classifies ambiguous text.

Signed historical snapshots and existing chat dictionaries are not rewritten or purged: prior placeholders retain their original canonical labels and identity, even for newly disabled categories. The analyzer can preserve existing placeholders or reuse an existing dictionary identity where its selected detection matches a prior entry; no new allocation of a disabled label is accepted. Clients should not reanalyze signed history.

Placeholder keys must match `^\[([A-Za-z0-9_]+)_([1-9][0-9]{0,8})\]$` using one of the 24 canonical category labels:

`AGE`, `AMOUNT`, `BUILDINGNUM`, `CATASTO`, `CF`, `CITY`, `CREDITCARDNUMBER`, `DATE`, `DOCID`, `EMAIL`, `FULLNAME`, `GENDER`, `IBAN`, `ID_DOC`, `IPADDR`, `ORG`, `PIVA`, `PROVINCE`, `STREET`, `TARGA`, `TELEPHONENUM`, `TIME`, `URL`, `ZIPCODE`.

| Limit | Value | Scope |
| --- | --- | --- |
| Maximum dictionary entries (`MaxEntries`) | `10000` | Go `internal/pii`, OpenAPI `PIIDictionary`, and Laravel `config/pii.php` |
| Maximum placeholder key length | `255` characters | Laravel `config/pii.php` (`pii.dictionary.max_key_length`) |
| Maximum single original value (`MaxOriginalRunes`) | `4096` characters / runes | Go `internal/pii`, OpenAPI `PIIDictionary`, and Laravel `config/pii.php` |
| Maximum aggregate original values (`MaxAggregateRunes`) | `1048576` characters (`1 MiB` runes) | Go `internal/pii` and Laravel `config/pii.php` |
| Maximum gateway protected request / analyzer HTTP body (`MaxRequestBytes`, `MaxResponseBytes`) | `8 MiB` (`8388608` bytes) | Go `POST /api/v1/atp/v3/chats/{chat_id}/messages` (`anonymize: true`) and Go-to-PII HTTP client |
| Private PII service per-call text limit | `100000` characters | Upstream `POST /api/v1/analyses` text payload limit |
| Default dictionary retention (`PII_DICTIONARY_RETENTION_DAYS`) | `14` days | Go `piiServiceFromEnv` and Laravel `config/pii.php` |

> [!important]
> **Coordinated limit updates:** raising `pii.dictionary.*` limits in a Laravel fork or configuration override does not raise the hardcoded Go constants (`MaxEntries = 10000`, `MaxOriginalRunes = 4096`, `MaxAggregateRunes = 1048576`, `MaxRequestBytes = 8 MiB`) or the upstream PII service `100000`-character text cap. Larger dictionary or text limits require a coordinated code update across both planes and the PII analyzer.

## Configuration, encryption, database grants, and rollout order

### Runtime environment variables

| Variable | Secret | Code default | Local Compose value | Consumer and validation |
| --- | --- | --- | --- | --- |
| `PII_API_URL` | No | Empty | `${PII_API_URL:-http://pii:5005}` (`gateway`) | Go gateway base URL for the private PII service (`http` or `https` with host, no userinfo, query, or fragment; gateway appends `/api/v1/analyses`). Local Compose targets the internal `pii` service; production deployments set the operator's private analyzer URL |
| `PII_API_TOKEN` | Yes | Empty | `${PII_API_TOKEN:-}` (`gateway`, `pii`) | Bearer token sent by `gateway` to `PII_API_URL` (non-empty, trimmed, no CR/LF). With local Compose it is a shared token that `pii` also verifies on `POST /api/v1/analyses`. For the Verda staging setup it is the Verda inference key instead (see [Verda staging setup](#verda-staging-setup-and-synthetic-smoke)) |
| `PII_DICTIONARY_KEK` | Yes | Empty | `${PII_DICTIONARY_KEK:-}` (`gateway` only) | Go gateway base64-encoded 32-byte AES-256 key encryption key for `pii_dictionary_scopes` and `pii_dictionary_turns` (never passed to `pii`) |
| `PII_DICTIONARY_KEY_ID` | No | `v1` | `${PII_DICTIONARY_KEY_ID:-v1}` (`gateway`) | Active key identifier (`kid`) sealed into new AES-256-GCM envelopes (must not duplicate a key in `PII_DICTIONARY_PREVIOUS_KEYS`) |
| `PII_DICTIONARY_PREVIOUS_KEYS` | Yes | Empty (treated as no previous keys) | `${PII_DICTIONARY_PREVIOUS_KEYS:-}` (`gateway` only) | Optional JSON object (`{"old-kid":"<base64-32-byte-key>"}`) allowing the gateway to decrypt historical envelopes after key rotation |
| `PII_DICTIONARY_RETENTION_DAYS` | No | `14` | `${PII_DICTIONARY_RETENTION_DAYS:-14}` (`gateway`, `control-plane`, `scheduler`, `queue-worker`) | Dictionary retention window in days (`>= 1`) read by both Go (`piiServiceFromEnv`) and Laravel (`config/pii.php`) |
| `PII_ANALYSIS_TIMEOUT` | No | `90s` | `${PII_ANALYSIS_TIMEOUT:-90s}` (`gateway`) | Go duration per PII analysis HTTP call (`> 0` and `<= 5m`) |
| `PII_BUILD_CONTEXT` | No | Not read by Go or PHP | `${PII_BUILD_CONTEXT:-../envai-pii}` (`pii` build) | Optional non-secret host shell override selecting the companion `envai-pii` build context for the local `envai-pii:local` image |

- **Native Go binary versus local Compose startup:** in the standalone Go binary, when `PII_API_URL`, `PII_API_TOKEN`, and `PII_DICTIONARY_KEK` are all empty, `piiServiceFromEnv` cleanly disables opt-in PII anonymization (`piiService == nil`) without logging a warning. In local development, root `compose.yaml` always starts the `pii` service (`envai-pii:local`, without a Compose profile or a published host port) on a dedicated internal network shared with `gateway`, sets `PII_API_URL` on `gateway` to `${PII_API_URL:-http://pii:5005}`, and leaves `PII_API_TOKEN` and `PII_DICTIONARY_KEK` blank until you set them in root `.env`. Because `PII_API_URL` is non-empty in local Compose while the two secrets default to empty, `piiServiceFromEnv` logs `PII anonymization opt-in disabled: invalid configuration` and keeps `piiService == nil` until both secrets are configured. In both cases, `gateway` has no hard startup `depends_on` on `pii`, unprotected turns (`anonymize: false` or omitted) make zero calls to `pii`, `GET /api/v1/atp/v3/capabilities` omits `pii_anonymization`, `turn.anonymization.started`, `turn.anonymization.finished`, and `turn.dictionary.delta`, and requests with `anonymize: true` fail closed with `503 pii_unavailable`.
- **Local companion checkout, image build, and manual secret opt-in:** root `compose.yaml` builds `envai-pii:local` from `${PII_BUILD_CONTEXT:-../envai-pii}`. Keep a local clone of `envai-pii` at `../envai-pii` (or export `PII_BUILD_CONTEXT=/path/to/envai-pii` in your shell, never in `.env`) checked out to a compatible merged revision supporting the explicit categories allowlist. The first image build requires outbound HTTPS access and local disk space to download CPU Python dependencies and the Hugging Face `v1.5.0` model weights (`rizzoaiacademy/rizzo-pii-0.3B`); subsequent builds reuse standard container layers, and the container runs offline (`HF_HUB_OFFLINE=1`, `TRANSFORMERS_OFFLINE=1`) with no runtime Hugging Face downloads. Neither `make install` nor `make up` auto-generates PII secrets or runs additional DDL beyond standard Laravel migrations. After completing the standard [local installation](../getting-started/installation.md) prerequisites (`make ... install` and `make ... up-edge`), enable local opt-in by setting `PII_API_TOKEN` (shared only between `gateway` and `pii`) and a base64-encoded 32-byte `PII_DICTIONARY_KEK` (read only by `gateway`) in root `.env` and re-running `make ... up-edge`. Production environments do not deploy root `compose.yaml`; operators point `gateway` `PII_API_URL` to their separately operated private PII analyzer service.

### Encryption, key rotation, and retention

Each row in `pii_dictionary_scopes` and `pii_dictionary_turns` stores a versioned AES-256-GCM envelope (`{"v":1,"kid":"...","nonce":"...","ct":"..."}`). The additional authenticated data (AAD) binds the v2 scope-bound prefix `"envai-pii-record-v2"`, the record kind (`"scope"` or `"turn"`), `project_id`, `workspace_id`, `chat_id`, `turn_id` (empty for scope records), and the 64-bit big-endian `revision`. Dictionary scopes are bound to `(project_id, workspace_id, chat_id)`, while `pii_dictionary_turns` also records the attributed `api_key_id` for the turn claim.

- **Dedicated KEK, separate backups, and rotation:** `PII_DICTIONARY_KEK` and `PII_DICTIONARY_PREVIOUS_KEYS` are dedicated AES-256-GCM secrets and never share key material or Redis namespaces with the volatile media unwrap keyring (`envai:media:key:*`). Store and back up `PII_DICTIONARY_KEK` (and `PII_DICTIONARY_PREVIOUS_KEYS` during rotation) in your secret manager alongside `APP_KEY` and `EXECUTION_SIGNING_KEK`, kept separate from PostgreSQL dumps and WAL archives so a database backup alone cannot decrypt dictionary envelopes. To rotate keys, move the old key into `PII_DICTIONARY_PREVIOUS_KEYS` under its previous `kid`, set a new 32-byte base64 `PII_DICTIONARY_KEK` and a new `PII_DICTIONARY_KEY_ID`, and restart the gateway. Scope envelopes are re-sealed under the active `kid` when dictionary entries change; a retention-only refresh does not rewrap them. Keep previous keys while any retained scope, turn envelope, or required backup still depends on them. Changing the active key does not rewrap all records.
- **Least-privilege PostgreSQL grants:** Laravel creates `pii_dictionary_scopes` and `pii_dictionary_turns` during `php artisan migrate` (`2026_10_17_000001_create_pii_dictionary_tables.php`) and moves them to project tenancy in `2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php` (replacing `user_id` with `project_id` and adding `api_key_id` on `pii_dictionary_turns`). Migration `2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php` enforces a transactional preflight check and aborts with no schema changes if any legacy rows exist in either table, without deleting or backfilling rows. Before starting `gateway` replicas, grant the Go runtime role `SELECT`, `INSERT`, and `UPDATE` (never `DELETE`) on both tables:

```sql
GRANT SELECT, INSERT, UPDATE ON TABLE
    public.pii_dictionary_scopes,
    public.pii_dictionary_turns
TO :"runtime_role";
```

- **Verify grants:** run the following as an administrator. Expect `true` in `scopes_dml` and `turns_dml`, and `false` in `delete_granted` and `chats_whole_table_update`. `has_table_privilege` with a comma-separated list returns `true` when any listed privilege is held, so each privilege is checked separately:

```sql
SELECT
    has_table_privilege(:'runtime_role', 'public.pii_dictionary_scopes', 'SELECT')
        AND has_table_privilege(:'runtime_role', 'public.pii_dictionary_scopes', 'INSERT')
        AND has_table_privilege(:'runtime_role', 'public.pii_dictionary_scopes', 'UPDATE') AS scopes_dml,
    has_table_privilege(:'runtime_role', 'public.pii_dictionary_turns', 'SELECT')
        AND has_table_privilege(:'runtime_role', 'public.pii_dictionary_turns', 'INSERT')
        AND has_table_privilege(:'runtime_role', 'public.pii_dictionary_turns', 'UPDATE') AS turns_dml,
    has_table_privilege(:'runtime_role', 'public.pii_dictionary_scopes', 'DELETE')
        OR has_table_privilege(:'runtime_role', 'public.pii_dictionary_turns', 'DELETE') AS delete_granted,
    has_table_privilege(:'runtime_role', 'public.chats', 'UPDATE') AS chats_whole_table_update;
```

- **Retention and pruning:** rows expire after 14 days by default (`PII_DICTIONARY_RETENTION_DAYS=14`). The control-plane job `App\Jobs\PrunePiiDictionaries` (scheduled daily in `routes/console.php` with `withoutOverlapping()`) deletes expired rows from `pii_dictionary_turns` and `pii_dictionary_scopes` in chunks of 500. Because `PII_DICTIONARY_KEK` is a durable key backed up for crash recovery, row expiry and pruning enforce application-level retention and access control (`ErrExpired` once `expires_at <= clock_timestamp()`) rather than cryptographic erasure of historical PostgreSQL backups or WAL archives.

### Rollout and activation order

Nothing in this repository auto-deploys runtime changes. Because an older gateway binary that predates `anonymize` ignores unknown JSON fields on `POST .../messages` and would run the turn unanonymized while returning a `202 Accepted` response without `"anonymize": true`, never send `anonymize: true` traffic to a mixed fleet containing pre-PII gateway replicas. Capability discovery (`pii_anonymization` in `GET /api/v1/atp/v3/capabilities`) or checking the `202` response after submission does not prevent an older replica behind a load balancer from accepting the POST request first.

Activate opt-in PII anonymization in this exact order:

1. **Upgrade both planes to compatible contract builds and drain all old gateway replicas:** stop or drain every pre-PII `gateway` replica so no replica that ignores `anonymize` remains in the load-balancer pool.
2. **Run control-plane migrations:** run `php artisan migrate --force` (`CONTAINER_ROLE=migrate`) so `2026_10_17_000001_create_pii_dictionary_tables.php` and `2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php` create and scope `pii_dictionary_scopes` and `pii_dictionary_turns` to project tenancy. If any legacy rows exist in either table, `2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php` blocks in preflight with no schema changes and does not delete or backfill rows.
3. **Apply and verify PostgreSQL grants:** grant `SELECT, INSERT, UPDATE` on `pii_dictionary_scopes` and `pii_dictionary_turns` to the Go runtime role (with `DELETE` and `CREATE` still false) and verify with `has_table_privilege`.
4. **Configure secrets and service URL:** provision `PII_API_URL`, `PII_API_TOKEN`, `PII_DICTIONARY_KEK`, optional `PII_DICTIONARY_KEY_ID` / `PII_DICTIONARY_PREVIOUS_KEYS`, `PII_DICTIONARY_RETENTION_DAYS`, and `PII_ANALYSIS_TIMEOUT` on the gateway (and `PII_DICTIONARY_RETENTION_DAYS` on the control plane, queue worker, and scheduler), then start the updated control-plane and gateway services.
5. **Enable matched consumers:** verify that `GET /api/v1/atp/v3/capabilities` advertises `"pii_anonymization"` in `features` and `"turn.anonymization.started"`, `"turn.anonymization.finished"`, and `"turn.dictionary.delta"` in `event_types`, and require `"anonymize": true` in the `202 Accepted` response on every protected message submission. SDK consumers should treat capability advertisement as optional and ignore unknown additive event types.

### Verda staging setup and synthetic smoke

The staging target is the `envai-pii-test` deployment documented in the [Verda service guide](https://github.com/digitalygo/envai-pii/blob/alpha/docs/verda-service.md). Configure the [Go gateway](../../apps/execution-plane/internal/gateway/pii.go) without changing the local Compose defaults or production settings.

- **Two different bearer tokens:** the local `pii` container verifies the shared Bearer that Compose passes to both `gateway` and `pii` as `PII_API_TOKEN`. With Verda, the provider authenticates requests (`PII_AUTH_MODE=upstream`) and the container checks no token. On the staging gateway, `PII_API_TOKEN` must be the Verda inference key, never the Verda management (cloud API) credentials and never an Envai API key. The bare root `compose.yaml` is not suitable for this key: it would share the Verda key with the local `pii` container. Use a staging deployment that gives the key only to `gateway`, and never expose it to a browser.
- **Base URL:** set `PII_API_URL=https://containers.datacrunch.io/envai-pii-test`. The [Go client](../../apps/execution-plane/internal/pii/client.go) appends `/api/v1/analyses`, so do not add the endpoint suffix yourself.
- **Keys:** keep `PII_DICTIONARY_KEK` server-side on the gateway and retain the existing valid key, since a new key cannot decrypt existing dictionary envelopes. Follow the [rollout and activation order](#rollout-and-activation-order) unchanged.
- **No raw fallback:** if the Verda call fails, times out, or returns an invalid response, the protected turn fails closed without sending raw text to a model.
- **`/health` requires the key:** Verda authenticates every route, including `/health`, so do not poll it as a readiness check (authenticated polling can keep the GPU replica warm). A plain `404` was observed when the key was absent or invalid. That observation is not definitive for every `404`: a `404` can also come from a wrong path or deployment name, so check the key and the URL before concluding anything.
- **Timeouts:** `PII_ANALYSIS_TIMEOUT` is the per-call gateway timeout (default `90s`, maximum `5m`). It is independent of Verda queue and processing times, so a cold start can exceed it. Raise it to `5m` only if the staging request budgets allow it. It is not an SLA.

#### Synthetic smoke from staging

Run these checks only from the staging environment, with synthetic data only. Real data or production use requires separate approval. Never put the Verda key, `ENVAI_API_KEY`, or `PII_DICTIONARY_KEK` in command arguments, shell history, or logs: load secrets from your secret manager or a restricted file read by the client, and enable no shell tracing. Do not log response bodies or stream events from these checks, because they contain the original synthetic values.

1. **Direct JSON POST to Verda:** configure Bearer authentication with the Verda inference key in your HTTP client and send `POST https://containers.datacrunch.io/envai-pii-test/api/v1/analyses` with the body the gateway sends, `{"text":"Contatto sintetico: prova@example.com","dictionary":{},"categories":["BUILDINGNUM","CATASTO","CF","CREDITCARDNUMBER","EMAIL","FULLNAME","IBAN","ID_DOC","ORG","PIVA","STREET","TARGA","TELEPHONENUM","ZIPCODE"]}` (the [OpenAPI contract](https://github.com/digitalygo/envai-pii/blob/alpha/docs/guardrail-openapi.yaml) selects only these categories). Expect `200`, `results[0].anonymized_text` containing the `[EMAIL_1]` placeholder instead of the email, and a `dictionary_delta` mapping `[EMAIL_1]` to the synthetic email. This call can start the GPU replica and may take longer than a warm call.
2. **Public ATP v3 submission:** with a synthetic staging project key and an existing team chat, check that `GET /api/v1/atp/v3/capabilities` advertises `pii_anonymization`, `turn.anonymization.started`, `turn.anonymization.finished`, and `turn.dictionary.delta`. Then send `POST /api/v1/atp/v3/chats/{chat_id}/messages` with `Authorization: Bearer <staging Envai API key>`, `X-Envai-Contract-Version: 3`, and a synthetic message with `"anonymize": true`. Expect `202 Accepted` with `"anonymize": true`.
3. **Stream check:** read the turn stream described in the [Agent Team Protocol](../agent-team-protocol.md). Confirm `turn.anonymization.started` is emitted once before `turn.started` with `{ "turn_id": "..." }` and `agent: null`. Confirm `turn.started.input` contains the placeholder and not the synthetic email. Verify that the initial `turn.dictionary.delta` maps the placeholder to the synthetic email. Do not log the delta. Confirm `turn.anonymization.finished` follows immediately with `{ "turn_id": "...", "status": "succeeded" }` and `agent: null`. Verify the order: `turn.anonymization.started` first, then sanitized `turn.started`, then the initial `turn.dictionary.delta` (even if its delta is empty), then `turn.anonymization.finished`, all before model or agent events.

See [DRC-opt-in-pii-anonymization.md](../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md), [chat attachments](chat-attachments.md), [deployment](../self-hosting/deployment.md), and [upgrades](../self-hosting/upgrades.md).
