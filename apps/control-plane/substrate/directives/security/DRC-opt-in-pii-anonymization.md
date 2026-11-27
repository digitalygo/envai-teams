---
type: security
priority: high
area: security
---

# Opt-in PII anonymization and durable encrypted dictionary

## Purpose & context

Callers need an opt-in mode (`anonymize: true`) that replaces personal data with deterministic category placeholders (`[LABEL_N]`) before any turn input reaches a language model, while returning the mapping deltas to the authenticated caller over Agent Team Protocol v3 (ATP v3) and surviving gateway restarts.

This directive defines the opt-in request contract, the authoritative per-chat and per-turn AES-256-GCM encrypted dictionary store (`pii_dictionary_scopes` and `pii_dictionary_turns`), the dedicated `PII_DICTIONARY_KEK` keyring, synchronous claim-fenced persistence before publication or model invocation, wire-only terminal enrichment, crash recovery, and the model-bound anonymization boundary. It carves out a narrow, named storage exception to [DRC-envai-aaas-chat-execution-model.md](../streaming/DRC-envai-aaas-chat-execution-model.md) and [DRC-envai-aaas-control-execution-plane.md](../infrastructure/DRC-envai-aaas-control-execution-plane.md) while keeping `execution_turn_journal`, `completions`, `chat_events`, and the Redis spool strictly metadata-only.

## Actors and roles

- **Client**: enables `anonymize: true` on `POST /api/v1/atp/v3/chats/{chat_id}/messages`, optionally supplies a `dictionary` seed overlay, consumes `turn.started` (carrying the initial sanitized input) followed by `turn.dictionary.delta` events and the enriched terminal event (`turn.completed`, `turn.cancelled`, or `turn.failed`) over ATP v3, and recovers full or per-turn mappings through the authenticated gateway dictionary endpoint.
- **Control plane (`apps/control-plane`)**: owns the schema migrations (`2026_10_17_000001_create_pii_dictionary_tables.php` and `2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php`), validates `anonymize` and `dictionary` during durable message input preparation (`App\Services\ChatAttachments\MessagePreparation`), and prunes expired dictionary rows via `App\Jobs\PrunePiiDictionaries`.
- **Execution plane (`apps/execution-plane`)**: validates turn policy at admission, coordinates the stateless PII analysis service (`internal/pii`), persists encrypted scope and turn dictionary envelopes through PgBouncer using `SELECT`, `INSERT`, and `UPDATE` only, enforces the final provider anonymization boundary across all model-bound calls, emits ATP v3 deltas, and serves authenticated dictionary recovery.
- **Stateless PII service**: analyzes UTF-8 text against a caller-supplied seed dictionary and returns `anonymized_text` plus `dictionary_delta` (`POST /api/v1/analyses`) without retaining chat state.

## Implementation requirements

### Default-off contract and idempotent input preparation

- `anonymize` is an optional strict boolean on chat message intake (`POST /api/v1/atp/v3/chats/{chat_id}/messages`), defaulting to `false` when omitted. Non-boolean values fail with `422 invalid_anonymize`.
- `dictionary` is an optional JSON object mapping canonical `[LABEL_N]` placeholders to non-empty UTF-8 original strings. Providing a non-empty `dictionary` when `anonymize` is `false` or omitted fails with `422 invalid_dictionary`; an empty `{}` is accepted.
- When `anonymize` is `false` or omitted, the execution plane instantiates no PII session or store state, makes zero calls to the PII service, and adds no runtime dependency on `PII_DICTIONARY_KEK` or the PII analyzer for unprotected turns.
- `MessagePreparation` preserves the legacy idempotency payload hash (`sha256(json_encode([message, attachment_ids]))`) when `anonymize` is `false`. When `anonymize` is `true`, it computes `hash_version: 2` over `anonymize`, `message`, `attachment_ids`, and the key-sorted canonical `dictionary`, rejecting mismatched retries with `409 idempotency_conflict`.

### Dictionary overlay, canonical tokens, and cumulative turn delta

- Accepted placeholder keys match `^\[([A-Za-z0-9_]+)_([1-9][0-9]{0,8})\]$` where the label belongs to the 24 canonical categories (`AGE`, `AMOUNT`, `BUILDINGNUM`, `CATASTO`, `CF`, `CITY`, `CREDITCARDNUMBER`, `DATE`, `DOCID`, `EMAIL`, `FULLNAME`, `GENDER`, `IBAN`, `ID_DOC`, `IPADDR`, `ORG`, `PIVA`, `PROVINCE`, `STREET`, `TARGA`, `TELEPHONENUM`, `TIME`, `URL`, `ZIPCODE`).
- Dictionary maps are bounded to `MaxEntries = 10000`, `MaxKeyLength = 255`, `MaxOriginalRunes = 4096` per value, `MaxAggregateRunes = 1048576` across all values, and `8 MiB` (`MaxRequestBytes` / `MaxResponseBytes`) per HTTP analysis payload.
- Originals are normalized by collapsing whitespace (including ASCII file/group/record/unit separators `0x1c..0x1f`) and applying Unicode case folding. Within any dictionary or merged state, one normalized original maps to at most one placeholder key, and one placeholder key maps to at most one original.
- The server-held chat dictionary in `pii_dictionary_scopes` is authoritative for the chat. The request `dictionary` is validated as an overlay (`mergeMappings`): matching key-value pairs are idempotent, whereas rebinding an existing placeholder to a different original or assigning a second placeholder to an already mapped normalized original fails closed with `ErrDictionaryConflict`.
- The effective turn seed is the merged server chat dictionary plus the validated request overlay. The cumulative turn `delta` stored in `pii_dictionary_turns` and emitted on the wire records only new allocations created after that effective seed and never echoes seed entries.
- Every analyzer response is verified (`validateTurnMapping`) before persistence: new delta keys must not already exist in the current dictionary or input text, must advance the category index above the highest index present in the current dictionary or input text, and must appear in `anonymized_text`, while pre-existing placeholders in the input must be preserved.

### Durable encrypted schema and least-privilege DML

- Laravel owns two dedicated PostgreSQL tables created in `2026_10_17_000001_create_pii_dictionary_tables.php` and moved to project tenancy in `2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php`:
  - `pii_dictionary_scopes`: primary key `chat_id` (`varchar(40)`), with `project_id` (`varchar(30)`), `workspace_id` (`varchar(40)`), `revision` (`bigint >= 0`), `envelope` (`text`), `expires_at` (`timestamptz`), `created_at` (`timestamptz`), and `updated_at` (`timestamptz`), indexed on `expires_at` and `['project_id', 'workspace_id', 'chat_id']` with cascading foreign keys to `workspaces(id, project_id)` and `chats(id, workspace_id, project_id)`.
  - `pii_dictionary_turns`: primary key `turn_id` (`varchar(80)`), with `chat_id` (`varchar(40)`), `project_id` (`varchar(30)`), `workspace_id` (`varchar(40)`), `api_key_id` (`varchar(30)`), `claim_token` (`varchar(80)`), `claim_fence` (`bigint >= 0`), `revision` (`bigint >= 0`), `envelope` (`text`), `expires_at` (`timestamptz`), `created_at` (`timestamptz`), and `updated_at` (`timestamptz`), indexed on `expires_at` and `['project_id', 'api_key_id']` with cascading foreign keys to `execution_turn_journal(turn_id)`, `workspaces(id, project_id)`, and `chats(id, workspace_id, project_id)`, plus a restricting foreign key to `api_keys(id, project_id)`.
- Migration `2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php` enforces a transactional preflight check (`assertNoLegacyRows`) before any schema alteration in both `up()` and `down()`: if any rows exist in `pii_dictionary_scopes` or `pii_dictionary_turns`, it throws a `RuntimeException` and aborts with zero schema changes and without deleting or backfilling rows.
- The Go execution-plane database role holds `SELECT`, `INSERT`, and `UPDATE` on `pii_dictionary_scopes` and `pii_dictionary_turns`, and never receives `DELETE` or DDL privileges.

### AES-256-GCM envelope and dedicated `PII_DICTIONARY_KEK` keyring

- Each `envelope` column stores a JSON object `{"v":1,"kid":"<key_id>","nonce":"<base64>","ct":"<base64>"}` encrypted with AES-256-GCM using a 32-byte key from `PII_DICTIONARY_KEK` and a fresh cryptographic random nonce per write.
- Additional authenticated data (AAD) is constructed with the v2 scope-bound prefix `"envai-pii-record-v2"`, length-prefixed record kind (`"scope"` or `"turn"`), `project_id`, `workspace_id`, `chat_id`, `turn_id` (empty string for scope rows), and big-endian uint64 `revision`. Moving or copying an envelope across projects, workspaces, chats, turns, record kinds, or revisions fails GCM authentication with `ErrCorrupt`. `api_key_id` is stored on `pii_dictionary_turns` and verified on turn claims rather than embedded in the scope AAD.
- `Keyring` (`NewKeyringWithPrevious`) seals new envelopes with the active `currentID` key and decrypts existing envelopes matching either `currentID` or a configured map of previous key IDs for key rotation.
- `PII_DICTIONARY_KEK` is a dedicated secret backed up alongside `APP_KEY` and `EXECUTION_SIGNING_KEK`. It never shares key material or namespaces with the volatile Redis media unwrap keyring (`envai:media:key:*`).

### Claim-fenced synchronous persistence and wire-only terminal enrichment

- Both `PostgresStore.Begin` and `PostgresStore.Save` run inside a PostgreSQL transaction that locks the owning `chats` row (joined with `workspaces`, `projects`, and `companies` with `deleted_at IS NULL`, scoped by `chat_id`, `project_id`, and `workspace_id` using `FOR UPDATE OF c`) and the active `execution_turn_journal` row (scoped by `turn_id`, `project_id`, `workspace_id`, and `chat_id` using `FOR UPDATE`), requiring matching `api_key_id`, matching `claim_token`, matching `fence`, `status = 'running'`, and `lease_expires_at > clock_timestamp()`. Stale workers or post-terminal writes fail closed with `ErrClaim` or `ErrRevision`.
- If a chat already has rows in `pii_dictionary_turns` but no scope row in `pii_dictionary_scopes`, `Begin` fails closed with `ErrCorrupt` rather than starting from an empty dictionary.
- Every new allocation returned by the analyzer is persisted atomically to both `pii_dictionary_scopes` (incrementing scope `revision`) and `pii_dictionary_turns` (incrementing turn `revision`) before the `Turn` updates its in-memory snapshot, invokes the ATP stream `Observer` callback, or returns anonymized text to the caller.
- `turn.started` remains the first ATP v3 stream event of every turn and carries the already sanitized initial `input` (so initial anonymized input may reference newly allocated `[LABEL_N]` placeholders before the initial delta event arrives). When initial input anonymization allocates new mappings, those allocations are durably committed before `turn.started` is emitted, and the initial `turn.dictionary.delta` event is emitted immediately after `turn.started` and before any model inference or agent/tool events. Subsequent `turn.dictionary.delta` events are emitted immediately after durable commit and before any dependent prompt, tool, or assistant output content uses the newly allocated placeholders.
- Terminal event enrichment with the cumulative turn dictionary delta applies to all three terminal ATP v3 events (`turn.completed`, `turn.cancelled`, and `turn.failed`) on both the live stream and terminal recovery response copies after metadata-only persistence. `execution_turn_journal`, `completions`, `chat_events`, and the Redis spool never store plaintext PII, dictionary mappings, or encrypted dictionary envelopes. The only durable privacy metadata is `anonymize: true` and `dictionary_revision` in `execution_turn_journal.completion_payload` and the immutable `terminal_snapshot`; the `completions` table has no such columns and trace rows drop the dictionary fields.
- No PII HTTP call may be executed while holding the chat-wide state mutex.

### Crash recovery, fork, restore, and retention

- On gateway crash or restart during or after an opted-in turn, terminal recovery reads the committed turn delta from `pii_dictionary_turns` and `pii_dictionary_scopes` (`Store.Recover`).
- Authenticated clients can recover dictionary state directly from Go via `GET /api/v1/atp/v3/chats/{chat_id}/dictionary` (returning the chat dictionary map, or the turn-specific delta when `?turn_id=<turn_id>` is supplied) without depending on in-RAM SSE replay buffers.
- `Fork` locks the source and destination `chats` rows in deterministic `chat_id` order, verifies identical `project_id` and `workspace_id`, requires a live source scope and an empty destination scope (`ErrForkConflict` on existing destination state), and writes a fresh destination `pii_dictionary_scopes` row at `revision = 1` re-encrypted under the destination chat's AAD.
- `Restore` and turn execution fail closed on missing, expired (`expires_at <= clock_timestamp()`), or corrupted dictionary state (`ErrNotFound`, `ErrExpired`, `ErrCorrupt`) and reject unknown placeholder references (`ErrPlaceholder`) without silent pass-through or re-allocation of historical tokens.
- Dictionary rows carry `expires_at` defaulting to 14 days (`DefaultRetention = 14 * 24 * time.Hour`, configurable on the control plane via `PII_DICTIONARY_RETENTION_DAYS` in `config/pii.php`) and refreshed on active chat writes. `App\Jobs\PrunePiiDictionaries` deletes expired turn and scope rows in chunks of 500 on the control plane schedule.
- Because `PII_DICTIONARY_KEK` is durably backed up so active chats survive process crashes, row expiry and control-plane pruning enforce application-level retention and access control (`ErrExpired` at `expires_at <= clock_timestamp()`), not cryptographic erasure of historical PostgreSQL backups or WAL segments.

### Model-bound anonymization boundary and external tools

- In an `anonymize: true` turn, every model-bound payload passes through `Turn.Text` or `Turn.AnonymizeJSON` before `turn.started.input` is emitted and before any provider request is sent:
  - User message text and projected attachment Markdown (raw Mistral OCR during attachment conversion is explicitly permitted; anonymization applies to the extracted text before it enters the turn and models).
  - Orchestrator prompt history, system/context injections, automatic chat title generation, and context compaction requests.
  - Subagent (`delegate_task`) task descriptions, context, and results.
  - In-turn wiki helper invocations and client tool execution results (`POST .../tool-output`).
- Native file attachments (`mode: "native"` / binary `Files` payloads) cannot be anonymized by the text-based PII analyzer and are conservatively rejected before any model call whenever they would otherwise be sent in an `anonymize: true` turn, including native file references carried in prior conversation history or restored context. Text-projected attachments remain supported because their extracted Markdown and manifest metadata pass through the turn anonymizer.
- Independent background wiki ingestion jobs and earlier uploads or turns that ran outside the opted-in turn are not retroactively anonymized when a later chat turn sets `anonymize: true`.
- The gateway never automatically de-anonymizes placeholders in model responses or outbound external/client tool arguments. Local placeholder resolution (`ResolveLocal`) is an explicit allow-list restricted to internal resource target identifiers (workspace filesystem `path`, wiki `page`, skill `name`, and wiki source `file_id` and `path`) and to the `delegate_task.subagent_type` selector, which is resolved before the authorized team lookup. It is not content restoration, and it preserves all user, workspace, and write permission checks. An unknown placeholder in `subagent_type` fails closed, the resolved agent must still be authorized for the team, and delegation depth and derived permissions are unchanged. The `delegate_task` `prompt`, `description`, results, and context are never de-anonymized. Query, code, external, and client tool arguments are never automatically de-anonymized.

## Inputs & outputs

### Inputs

| Input | Source | Validation |
| --- | --- | --- |
| `anonymize` | `POST /api/v1/atp/v3/chats/{chat_id}/messages` | Optional strict boolean (`false` default); non-boolean rejected with `422 invalid_anonymize` |
| `dictionary` | `POST /api/v1/atp/v3/chats/{chat_id}/messages` | Optional map of `[LABEL_N]` to original string (`<= 10000` entries, value `<= 4096` runes, total values `<= 1048576` runes); rejected when `anonymize` is not `true` |
| `PII_DICTIONARY_KEK` | Gateway environment | Base64-encoded 32-byte AES-256 key paired with key ID (`kid`) and optional previous keys for rotation |
| `PII_DICTIONARY_RETENTION_DAYS` | Control-plane environment (`config/pii.php`) | Integer days (`>= 1`, default `14`) |

### Outputs

| Output | Destination | Guarantee |
| --- | --- | --- |
| `pii_dictionary_scopes` and `pii_dictionary_turns` envelopes | PostgreSQL via PgBouncer | AES-256-GCM encrypted with scope/turn/revision AAD, committed before wire emission or model use |
| Incremental `turn.dictionary.delta` and terminal delta | SSE stream (`turn.dictionary.delta`, `turn.completed`, `turn.cancelled`, `turn.failed`) and `GET /api/v1/atp/v3/chats/{chat_id}/dictionary` | `turn.started` is emitted first with sanitized `input`, followed immediately by the initial `turn.dictionary.delta` before any inference/agent events; all three terminal events carry the cumulative post-seed turn delta on live and recovery copies while terminal journal and trace remain metadata-only |
| Anonymized provider payloads | Model providers | All string values replaced with canonical `[LABEL_N]` tokens; roles and structural IDs preserved |

## Edge / failure cases

| Scenario | Condition | Expected handling |
| --- | --- | --- |
| Non-empty `dictionary` with `anonymize: false` or omitted | Caller supplies `dictionary` without opting in | Reject with `422 invalid_dictionary` before turn creation |
| Conflicting seed or overlay | Request overlay rebinds an existing `[LABEL_N]` key or maps an existing normalized original to a second key | Fail closed with `ErrDictionaryConflict` (`422`) before any model call |
| Analyzer emits invalid or colliding placeholder | Upstream returns unknown category, non-advancing index, unmapped output token, or drops an input token | Fail closed with `ErrInvalidResponse` / `ErrPlaceholder`; do not persist or call models |
| Stale worker or expired turn lease | `execution_turn_journal` token, fence, status, or `lease_expires_at` check fails during `Begin` or `Save` | Abort transaction with `ErrClaim` or `ErrRevision` |
| Tampered ciphertext or cross-scope copy | Envelope fails AES-256-GCM authentication against `(kind, project_id, workspace_id, chat_id, turn_id, revision)` AAD | Fail closed with `ErrCorrupt` |
| Native files in a protected turn (including history) | `anonymize: true` turn would send `mode: "native"` / `Files` payloads from the current message or prior history/restored context | Conservatively reject before any model call |
| Expired dictionary row accessed | `expires_at <= clock_timestamp()` on `Begin`, `Save`, `Recover`, or `Fork` | Fail closed with `ErrExpired`; `PrunePiiDictionaries` deletes expired rows asynchronously |
| Gateway crash mid-turn or before client receives terminal | In-memory chat state lost | Reconstruct dictionary state from `pii_dictionary_scopes` and `pii_dictionary_turns` via `Recover` and serve via `GET /api/v1/atp/v3/chats/{chat_id}/dictionary` |

## Acceptance criteria

- [ ] Sending a message with `anonymize` omitted or `false` makes zero calls to the PII analyzer, touches neither `pii_dictionary_scopes` nor `pii_dictionary_turns`, and preserves legacy `chat_message_inputs.payload_hash` values.
- [ ] Sending a non-boolean `anonymize` or a non-empty `dictionary` when `anonymize` is not `true` fails with `422` (`invalid_anonymize` or `invalid_dictionary`).
- [ ] `PostgresStore.Begin` and `PostgresStore.Save` verify the active `execution_turn_journal` `api_key_id`, claim token, fence, `status = 'running'`, and `lease_expires_at > clock_timestamp()` under `FOR UPDATE` (alongside the `(chat_id, project_id, workspace_id)` chat lock), encrypt payloads with AES-256-GCM and `envai-pii-record-v2` scope/turn/revision AAD, and commit before the observer emits ATP events or any model receives text.
- [ ] Effective turn seed merges the authoritative `pii_dictionary_scopes` map with the request overlay without rebinding keys or duplicating normalized originals, and turn `delta` contains only newly allocated mappings after the effective seed.
- [ ] In an opted-in turn, user input, text-projected attachment projections, orchestrator and subagent requests, title generation, context compaction, in-turn wiki helpers, and client tool results contain only anonymized `[LABEL_N]` placeholders and never raw PII, while native file payloads (`Files` / `mode: "native"`) that would otherwise be sent in the turn (including prior history or restored context) are conservatively rejected before any model call.
- [ ] `turn.started` is always the first ATP v3 event of the turn and carries the sanitized initial `input`; any initial `turn.dictionary.delta` is emitted immediately after `turn.started` and before any model inference or agent/tool events, and subsequent `turn.dictionary.delta` events are emitted immediately after durable commit before any dependent new content is published or sent to a model.
- [ ] `execution_turn_journal`, `completions`, `chat_events`, and Redis spool keys contain no PII plaintext, dictionary mappings, or dictionary ciphertext; all three terminal events (`turn.completed`, `turn.cancelled`, and `turn.failed`) are enriched with the cumulative turn dictionary delta only on the live wire and recovery copies.
- [ ] `Fork` re-encrypts the live source scope dictionary with the destination chat's AAD at `revision = 1`, and `Recover` restores the full chat dictionary or per-turn delta across gateway restarts while rejecting expired or corrupted rows fail-closed.
- [ ] `App\Jobs\PrunePiiDictionaries` deletes only rows with `expires_at <= now()` in `pii_dictionary_turns` and `pii_dictionary_scopes`, while the Go database role holds `SELECT`, `INSERT`, and `UPDATE` only (no `DELETE`).

## Constraints / non-goals

- Anonymization is pseudonymization at the model boundary, not a guarantee that arbitrary model output contains no personal data.
- Activation requires draining every pre-PII gateway replica first, because an older binary ignores `anonymize` and a capability or acknowledgment check cannot protect a mixed load-balanced pool.
- Dictionary retention is read by both planes (`PII_DICTIONARY_RETENTION_DAYS`, default 14) and pruned by a daily control-plane job.

- Raw Mistral OCR during attachment upload conversion is permitted; this directive does not require local OCR or retroactive anonymization of prior uploads or independent background wiki ingestion jobs.
- The gateway never performs automatic outbound de-anonymization for external or client tools.
- Expiry and pruning of `pii_dictionary_scopes` and `pii_dictionary_turns` provide bounded application retention (default 14 days), not cryptographic erasure of historical PostgreSQL backups or WAL archives.
- **Narrow Console test-chat display exception**: under explicit user approval (superseding only the prior Console no-display constraint for `/console/team/test/` without altering any gateway outbound de-anonymization prohibition, and without claiming live verification or production deployment), the Console internal team test chat may read the full chat dictionary on demand via the existing project-key `GET /api/v1/atp/v3/chats/{chat_id}/dictionary` endpoint with no client-side persistence. Turns default to masked `[LABEL_N]` placeholders with an explicit per-turn show/hide toggle; originals may render only as ephemeral, inert text within confirmed processed terminal user text and the final completed root assistant response, never in logs, storage, transcripts, outbound requests, chat titles, or tool payloads, and must revert to masked placeholders on unavailability, disconnect, or expiry.
