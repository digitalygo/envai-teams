# Agent Team Protocol

**Status:** Current normative specification for the Agent Team Protocol (ATP `v: 3`). For reader-oriented entry paths and overviews, see the [documentation index](index.md), [chats and turns](concepts/chats-and-turns.md), and the [API reference](reference/api.md).

Version 0.3, working draft. This document revision defines wire envelope version
`v: 3` of the Agent Team Protocol (ATP): the transport, envelope, endpoint set,
event taxonomy, and state model for streaming multi-agent team execution over
HTTP. It is a clean-room standard, not an adaptation of any existing provider
protocol.

## 1. Overview

The protocol exposes a team of agents as a streaming API. A team is an
orchestrator plus a set of members, all running in one execution environment.
The caller sends messages to a chat and receives a multiplexed event stream
carrying every agent's activity.

The event namespace is deliberately neutral (`turn.*`, `agent.*`, `chat.*`,
`approval.*`) so the protocol is not tied to Envai and can be adopted by other
implementations.

## 2. Design principles

These invariants hold across the whole protocol.

- **A chat is the execution entity.** A chat holds one history and hosts many
  turns. There is no parallel lifecycle concept (run or session) beside it.
  Turns are the unit of "one user message to one final answer".
- **The orchestrator is the sole user-facing authority.** Only the
  orchestrator emits approvals and asks the user anything. Subagents escalate
  to the orchestrator, never to the user.
- **Per-branch suspension.** A tool or approval suspends only the agent that
  raised it. Sibling agents keep streaming.
- **The event stream is the source of truth for turn activity.** Messages,
  cancel, steer, client-tool resolutions and scheduled wakeups are reflected
  as events. Restore and fork are HTTP-only context mutations in the current
  contract and emit no dedicated event. Long-term recovery depends on persisted
  context because replay retention is bounded.
- **A single monotonic sequence per resident runtime.** Positive `seq` values
  are the ordering authority for replayable events and are continuous across
  turns while the chat stays resident. Wire-only `ping` uses `seq: 0`. The
  current Envai implementation resets the sequence after eviction or restart.
- **Additive and forward-compatible.** New event types and fields are ignored
  by clients that do not know them. Breaking changes bump `v`.

## 3. Transport

The canonical transport is Server-Sent Events over HTTP for the event stream,
plus a small set of HTTP endpoints for client-to-server control. A WebSocket
alias may be provided for latency-sensitive clients, but the SSE stream is the
source of truth.

- `GET /api/v1/atp/v3/chats/{chat_id}/events` returns `text/event-stream` with one `data:`
  line per event, JSON-encoded.
- A client may attach or reattach with `?after=<seq>` and receive retained events
  strictly after that sequence number. The current resident gateway catches up
  from its bounded replay buffer when live notifications coalesce under
  backpressure; if the next sequence is no longer retained, the live stream
  closes before sending a noncontiguous event. Clients must still detect
  sequence gaps and reconnect using their last received positive sequence.
- A `ping` event is emitted periodically to keep proxies and load balancers
  from closing idle streams.

## 4. Envelope

Every event uses one envelope.

```json
{
  "v": 3,
  "id": "evt_01j2x8...",
  "seq": 42,
  "ts": "2026-08-17T14:00:00Z",
  "chat_id": "cht_01j2x7...",
  "turn_id": "cmpl_01j2x4...",
  "agent": {
    "instance_id": "ag_01j2x6...",
    "name": "researcher",
    "role": "member",
    "parent_id": "ag_01j2x5..."
  },
  "type": "agent.text.delta",
  "data": { "delta": "..." }
}
```

- `v`: protocol version. Clients must check it against the version they
  implement.
- `id`: unique event identifier within the chat, useful for diagnostics and
  deduplication alongside `seq`.
- `seq`: positive monotonic integer, unique across the chat and continuous
  across turns. The ordering authority for replayable events. Wire-only `ping`
  uses zero and is excluded from replay ordering.
- `ts`: RFC 3339 timestamp.
- `chat_id`: the chat this event belongs to.
- `turn_id`: the orchestrator completion id of the turn; null for `ping`.
  ATP v3 flushes a wire-only readiness `ping` immediately after any replay,
  then continues emitting periodic pings while the connection stays open.
- `agent`: the agent that produced the event. Null for `turn.*` events, `ping`,
  `approval.response` (which echoes the user, not an agent), and the chat-level
  `chat.title.updated` and `chat.cron.wakeup` events.
- `type`: dotted namespace of lowercase segments that may contain underscores, see section 7.
- `data`: payload specific to the `type`.

## 5. Chat and turn lifecycle

A chat is a persistent conversation entity owned by the control plane. The
execution plane accepts messages on it and streams agent activity.

```text
chat created (control plane) ──message──▶ turn in progress ──turn.completed──▶ idle ──message──▶ ...
                                       │
                                   cancel ──▶ turn.cancelled ──▶ idle
```

- At most one active turn per chat. A message arriving while a turn is active
  is rejected with `409 turn_in_progress`; an internal `same_chat` scheduled
  wakeup is the one accepted alternative and joins the active turn instead of
  opening a second one.
- A turn can also be opened internally by a scheduled wakeup. The native `cron`
  server tool creates schedules from inside a turn, the control plane owns and
  delivers them, and the public messages API can neither create nor set the
  source of a wakeup. `turn.started.source` is `cron` only when a wakeup opens
  the turn; absence means a user message. Deployment, permissions and
  reliability limits live in `docs/envai-aaas-cron.md`.
- A turn opens when the gateway accepts a message and starts the orchestrator
  loop. It ends when the gateway emits exactly one terminal event after the
  orchestrator reaches its final state: `turn.completed`, `turn.cancelled`, or
  `turn.failed`.
- The turn is identified by the orchestrator completion id (`cmpl_<ulid>`).
  Events belonging to the turn carry this identifier so clients correlate
  activity. Every turn starts a fresh root orchestrator instance (`ag_<ulid>`),
  and every delegation starts a fresh child instance.
- Each `agent.started` is closed by exactly one `agent.done` for the same
  instance. A successful agent emits `agent.text.done` before its `agent.done`;
  foreground children close before the root, and the root closes before the turn terminal
  event, which is always the last event of the turn. Failures on the caller or
  provider path still close the turn with a coded `turn.failed`, and
  cancellation closes it with `turn.cancelled`.
- Cancel and steer apply to the active turn only and never mutate chat history.
- Loop and iteration guards bound one turn's work and reset at every new turn.
  Usage is recorded per turn and aggregated over the chat lifetime
  (informational only; no cumulative budget).
- A chat has a nullable `title` of up to 255 characters, optionally supplied on
  chat creation or set by an authorized chat update. A nonblank stored title
  skips automatic title inference.
  By default (the primary agent's `permissions.set_chat_title` is omitted or
  `true`), when the stored title is missing, the first turn generates one before the
  first assistant output and emits `chat.title.updated` only after the new
  value is persisted. If generation fails and a nonblank user message
  yields no usable value, for example when it contains only control
  characters, the gateway stores the final default `Chat`. A later
  rename follows the same rule: persist first,
  emit only on change. A write that leaves the stored title unchanged emits
  nothing. Restore does not change the title, and fork does not copy it to the
  destination. An explicit JSON boolean `permissions.set_chat_title: false`
  on the primary agent disables automatic inference and fallback, hides the
  runtime `set_chat_title` tool, and denies its execution. Existing titles are
  preserved and a missing title stays missing. Non-boolean legacy values are
  ignored, leaving title management enabled. Subagents never receive the tool.
  Authorized chat creation and updates can set a title independently of this
  permission. The ATP v3 marker `agent_set_chat_title_permission` advertises
  support for the opt-out and initial chat title in this version, without
  changing ATP v2.
- A chat is never closed by the gateway. Archival and deletion are control-plane
  concerns. Chat runtime state is evicted after 24 hours of inactivity (no
  non-ping events). The gateway attempts asynchronous best-effort context
  persistence and can hydrate later when that context is present and readable.
  Write failures do not fail the turn; load/JSON failures degrade to empty
  history, and persisted entries do not retain full prior tool-call fidelity.
- A graceful shutdown stops accepting new turns (`POST .../messages` answers
  `503 server_error` with code `gateway_draining`), interrupts resident turns,
  emits their terminal event and waits for finalization before the process
  exits. A crash or restart does not rehydrate active-turn state and therefore
  cannot guarantee an interrupted terminal event.

## 6. Endpoints

```text
POST /api/v1/atp/v3/chats/{chat_id}/messages        send a message (starts a turn)
GET  /api/v1/atp/v3/chats/{chat_id}/dictionary      recover chat dictionary or turn delta (?turn_id=<id>)
GET  /api/v1/atp/v3/chats/{chat_id}/protected-context recover certified terminal context + dictionary (?turn_id=<id>)
GET  /api/v1/atp/v3/chats/{chat_id}/events          SSE stream; ?after=<seq> for replay
POST /api/v1/atp/v3/chats/{chat_id}/cancel          stop the active turn
POST /api/v1/atp/v3/chats/{chat_id}/restore         rehydrate from client-held context (after eviction)
POST /api/v1/atp/v3/chats/{chat_id}/tool-output     resolve a client tool call
POST /api/v1/atp/v3/chats/{chat_id}/approval        resolve an approval
POST /api/v1/atp/v3/chats/{chat_id}/steer           record guidance for the active turn
POST /api/v1/atp/v3/chats/{chat_id}/fork            branch conversation into a destination chat
POST /api/v1/atp/v3/chats/{chat_id}/messages-with-model  send a message with required exact model
GET  /api/v1/atp/v3/chats/{chat_id}/client-inference-live  opt-in foreground model relay; Teams owns the tool loop
POST /api/v1/atp/v3/chats/{chat_id}/local-operations     execute whitelisted local-first server operation or resolve client subagent
GET  /api/v1/atp/v3/chats/{chat_id}/local-delegations    bound WebSocket for content-free local delegation receipts
GET  /api/v1/atp/v3/capabilities                    advertised protocol metadata
```

### Send a message

```json
POST /api/v1/atp/v3/chats/{chat_id}/messages
{
  "message": "...",
  "attachment_ids": [],
  "anonymize": false,
  "dictionary": {}
}
```

The server responds `202 Accepted` with `status`, `turn_id`, `attachment_ids`
(defaulting to `[]` when omitted), and `"anonymize": true` when opt-in PII
anonymization is enabled for the turn. On opt-out turns (`anonymize: false` or
omitted), `turn.started` is the first event of the turn and neither
`turn.anonymization.started` nor `turn.anonymization.finished` is ever emitted.
On `anonymize: true` turns, under a narrow stream-ordering exception, the
gateway emits exactly one metadata-only `turn.anonymization.started` event
(`agent: null`, payload `{ "turn_id": "..." }`) as the admitted turn enters
initial anonymization before the first analyzer call (after setup and local
validation, so it is not promised if the turn is already cancelled or setup
fails, and it is not proof of processing or success). It is normally sequenced
and resident-replayable, never regenerated from terminal recovery, and carries
no input, attachments, dictionary, revision, originals, or status details. After
it, the gateway commits any newly allocated initial mappings before emitting
sanitized `turn.started` (carrying the sanitized `input`, or empty `input` on
failed privacy preflight per existing behavior) and the initial
`turn.dictionary.delta` (even when `dictionary_delta` is `{}`), keeping both
adjacent. Immediately after that atomic `turn.started` and initial
`turn.dictionary.delta` pair (and before any model calls or a terminal event),
the gateway emits exactly one metadata-only `turn.anonymization.finished` event
(`agent: null`, payload `{ "turn_id": "...", "status": "succeeded" | "failed" |
"cancelled" }`, positive `seq`, resident-replayable, never reconstructed across
restarts from journal-only historical recovery) for the admitted opt-in initial
privacy preflight outcome. Admitted preparation failures before
`turn.anonymization.started` could be emitted still emit
`turn.anonymization.finished` (`failed` or `cancelled`) once before the terminal
event, whereas rejected requests, opt-out turns, and journal-only historical
recovery emit no `turn.anonymization.finished`. Successful initial preflight
(`succeeded`) is distinct from overall turn success, so a later turn failure or
cancellation does not change or re-emit `turn.anonymization.finished`. Subsequent
`turn.dictionary.delta` events are emitted immediately after durable commit and
before dependent new content uses the newly allocated placeholders. Cancellation
and failure stay fail-closed and existing terminal events remain unchanged.

`anonymize` is opt-in only and defaults to `false`; non-boolean or duplicated
values fail with `422 invalid_anonymize`, and a malformed `dictionary`, or a
non-empty `dictionary` when `anonymize` is not `true`, fails with `422
invalid_dictionary` (an empty `{}` is accepted). On `anonymize: true` turns,
native file originals are conservatively rejected if they would reach a
provider unprotected (including in history), and dictionary mappings are never
stored in the durable spool or journal. Any v3 message body may be up to 8 MiB
at the route; without `anonymize: true` the handler still enforces the
configured `COMPLETION_BODY_LIMIT`. Rejected with `409 turn_in_progress` when
a turn is already in progress, with `503 server_error` (code
`gateway_draining`) while the gateway is draining for shutdown, and with `503
server_error` (code `pii_unavailable`) when `anonymize: true` is requested but
the PII service is not configured. When billing is enabled and the company
wallet or a project or API key cap refuses the message, the response is a typed
`402` with `{ "error": { "type": "billing_error", "code": ..., "details": {
"notice": ... } } }`: distinct from `401`/`403`, it does not revoke the key, it
never retries the message, and reads, SSE and Stop stay available. The refusal
is also emitted as `billing.limit_reached` or `billing.credit_exhausted` with a
null `turn_id` and the durable notice id as the event id, which callers must
use for deduplication. See [opt-in PII anonymization](guides/pii-anonymization.md).

### Recover and reuse protected context

After a successful protected turn, fetch
`GET /api/v1/atp/v3/chats/{chat_id}/protected-context?turn_id=<turn_id>`.
The private, no-store response contains `{turn_id, messages, dictionary_revision,
receipt, dictionary, source_seq}`. Store the entire certified context atomically on the trusted
client. Submit it unchanged as `protected_context` on a subsequent
`anonymize: true` message with an idempotency key. A top-level `dictionary` is an
optional append-only seed overlay; do not rebind signed entries. The old protected
context is retained as model history and is not sent to PII again. The receipt is
scope-bound and permits recovery after Teams retention expires while its signing
key remains accepted. It is not the plain `context-import` or context-summary receipt.
A failed or cancelled partial tool chain is not a certified successful context. Submit resume_after_seq when needed to preserve the client-observed high-water cursor including later failed-turn events across eviction; new events advance from that cursor, without re-executing prior turns.

For the field policy of registered/native tools, see the
[PII guide](guides/pii-anonymization.md#tool-field-policy). Missing policy and
unlisted fields default to `none`. Tool authors may declare `required` or
`optional` on selected input/output paths. The current message's `tool_pii_fields`
and a pending call's `tool-output.pii_fields` can select declared optional paths;
these selections cannot turn off required fields and do not persist across turns.

### Recover dictionary

```text
GET /api/v1/atp/v3/chats/{chat_id}/dictionary
GET /api/v1/atp/v3/chats/{chat_id}/dictionary?turn_id=cmpl_...
```

Returns `200 OK` with `Cache-Control: no-store` and the authenticated caller's
current chat dictionary (`{ chat_id, dictionary, dictionary_revision }`) when
`turn_id` is omitted, or the cumulative post-seed delta allocated during a
specific turn (`{ chat_id, turn_id, dictionary_delta, dictionary_revision }`)
when `?turn_id=<turn_id>` is supplied. Unknown or foreign chats and turns
return `404 not_found`, a `turn_id` longer than 80 characters returns `422
invalid_turn_id`, and unconfigured, expired, or corrupted dictionary state
returns `503` (`pii_unavailable` or `dictionary_unavailable`). The route is
read-only but still a v3 route: a request without
`X-Envai-Contract-Version: 3` negotiates legacy version `2` and receives `426
contract_upgrade_required`, and a malformed or unsupported header value
receives `400 unsupported_contract_version`. Ownership is resolved before PII
configuration, so an unknown or foreign chat returns `404` even when the PII
service is not configured. Full request and response examples are in the
[PII anonymization guide](guides/pii-anonymization.md#recovering-the-chat-dictionary-or-a-turn-delta).

### Scheduled wakeups

Scheduled wakeups are internal and add no public message path and no public
create endpoint. The control plane owns the finite schedule and the occurrence
ledger, the gateway exposes the native `cron` server tool (`create`, `list`,
`cancel`) to enabled agents, and each occurrence is delivered through an
HMAC-signed private HTTP call under `/internal/v1/crons/*` that the edge blocks
with `404` and that is absent from `openapi.yaml`. The wakeup is never
addressable through `POST /api/v1/atp/v3/chats/{chat_id}/messages` or any other
public endpoint, and its internal admission is idempotent per occurrence.

- `same_chat` delivers into the origin chat. When a turn is active the wakeup
  is injected into it and emits only `chat.cron.wakeup` with
  `dispatch_mode: "turn_injected"`, never a second `turn.started`; otherwise it
  opens a new turn with `turn.started.source: "cron"`.
- `new_chat` creates one fresh chat per occurrence in the same workspace, bound
  to the team explicitly inherited from the origin chat, with empty history and
  never a fork.
- The prompt reaches the orchestrator as the turn input or as a synthetic
  message at the next safe point. The `input` and `source` of an already active
  turn are never rewritten. When a wakeup opens a new idle turn
  (`turn_started`), the schedule's origin project API key must still be active
  and is recorded as the immutable turn payer; when a `same_chat` wakeup joins
  an active turn (`turn_injected`) started by another key of the same project,
  the active turn keeps its existing payer, `input`, and `source` while the
  schedule's origin key is recorded separately as the wakeup action actor, and
  both keys must be active at admission.
- A human message during an active turn still answers `409 turn_in_progress`.
- Usage and cost of a cron turn follow section 8: an unknown provider cost
  stays `null` and is never defaulted to zero or presented as billing.

Each accepted occurrence emits one `chat.cron.wakeup` event (section 7); the
turn still opens or joins the usual lifecycle and ends with the usual terminal
event. Both `chat.cron.wakeup` and `turn.started.source` are optional additive
`v: 3` surface: clients that do not know them ignore them. Manual management is
limited to control-plane list, detail, update and delete under
`/api/v1/workspaces/{workspace_id}/crons`. The deployment steps, the finite
limits and the explicit reliability limits are documented in
`docs/envai-aaas-cron.md`.

### Stream events

`GET /api/v1/atp/v3/chats/{chat_id}/events` returns the chat event stream. An
existing authorized chat can open its stream and receive the readiness ping
before its first message, even when the default root model cannot be resolved.
Opening or replaying the stream does not resolve a model, invoke a provider, or
reserve credits. Model selection and billing admission happen when a turn is
requested. Replay with
`?after=<seq>` to receive retained events strictly after that sequence number.
A client detects any missing sequence and must not silently accept a partial
history. In the current Envai implementation retention is an in-memory window
of 10,000 events; eviction or restart discards it and resets `seq` to 1 without
an epoch or cursor-expired signal. Resume across those boundaries is therefore
not guaranteed by this snapshot.

### Cancel

Stops the active turn and emits `turn.cancelled`. The chat stays idle; new
messages are accepted. Cancellation propagates to the whole agent tree, and the
gateway keeps a five-second finalization grace so every emitted `agent.started`
still closes with `agent.done` and the turn reaches its terminal event even
when a provider or dependency does not return. Late callbacks after
finalization cannot mutate the closed turn.

### Resolve a client tool call

```json
POST /api/v1/atp/v3/chats/{chat_id}/tool-output
{ "call_id": "...", "output": "...", "is_error": false }
```

Resumes only the branch that issued the call. The server echoes
`agent.tool.result`. Resolution is single-use by `call_id` while the turn stays
active: duplicate submissions return `409`. The broker and tombstones are
discarded at the terminal event, after which the same `call_id` returns `404`.
This is not transparent HTTP idempotency and does not reveal the original
outcome after an ambiguous response.

Every `agent.tool.request` carries an EdDSA signature so the client can verify
the request originated from the execution plane before executing. The legacy
signature covers the exact UTF-8 bytes `call_id + "\n" + tool_name + "\n" +
canonical_json(args)`, where only `args` is canonicalized per RFC 8785. It is
signed with the same Ed25519 key family that signs API key JWTs and verified
with the public key from `/.well-known/jwks.json`. When
`client_tool_scope_signature_v1` is configured, new signing-enabled foreground
ATP v3 `agent.tool.request` events (including `anonymize: true` turns) also
carry an optional additive `signature.scoped` block (`{ version: 1, kid, sig }`)
binding the request to the authoritative envelope `chat_id` and `turn_id`, while
detached task wrappers, historical events, and frozen ATP v2 retain legacy
signatures unchanged (see section 10).

### Resolve an approval

```json
POST /api/v1/atp/v3/chats/{chat_id}/approval
{ "approval_id": "...", "approve": true, "reason": "..." }
```

Resumes the orchestrator, which then relays the decision to the escalating
subagent. The server echoes `approval.response`.

This is the normative ATP flow. The Envai `alpha` implementation currently
registers the endpoint but returns `409` until approval resolution is enabled;
clients must require an explicit `approval` entry in `capabilities.features`, not
merely the presence of approval event types, before presenting it as available.

### Steer

```json
POST /api/v1/atp/v3/chats/{chat_id}/steer
{ "text": "...", "target_agent_id": "ag_..." }
```

`target_agent_id` is optional and must be a well-formed `ag_<ulid>` instance
id. Omitted or `null` targets the orchestrator, and the emitted `turn.steered`
payload then omits the field; an explicit malformed or empty value answers
`422 validation_error`. ATP intends delivery at the next tool boundary. The
Envai `alpha` implementation validates the active turn, records the guidance
and emits `turn.steered`; it does not inject the text into the running LLM
loop, so clients must not present the event as proof that execution changed.
`turn.steered` is emitted, but `steer` is absent from `capabilities.features`.

### Restore

```json
POST /api/v1/atp/v3/chats/{chat_id}/restore
{
  "orchestrator_context": [
    { "kind": "compacted", "content": "<compacted_context>" },
    { "kind": "assistant", "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz", "content": "<output>" }
  ]
}
```

Rehydrates the in-memory orchestrator from client-held context after the chat
runtime state was evicted. The first element is the compacted context emitted by
the latest `agent.context.compacted`; subsequent elements are the orchestrator's
assistant messages. Subagents are not restored because they are ephemeral and
their synthesis is already in the orchestrator output.

Restore schedules persistence asynchronously and the accepted response does not
acknowledge durable storage. Reconnection can hydrate from the gateway's stored
context when available and readable; DB/JSON failures degrade to empty history.
Restore is the explicit path for client-held context across an eviction window.
When `orchestrator_context` contains no canonical `[LABEL_N]` placeholder
references, restore completes without consulting PII dictionary storage; when
any entry or assistant tool-call argument references a `[LABEL_N]` token, the
gateway recovers the chat's active dictionary scope and rejects missing,
expired, or unmapped references with `422 validation_error`.

### Fork

```json
POST /api/v1/atp/v3/chats/{chat_id}/fork
{ "destination_chat_id": "cht_..." }
```

Copies conversation context from the source chat into the destination chat.
The client creates the destination chat first through the control plane
(`POST /api/v1/workspaces/{workspace_id}/chats`), choosing the team there. The
gateway validates that the destination chat exists, belongs to the same
workspace and project, and has no history and no active turn. The source must also
be idle; an active source turn answers `409`, while destination validation
violations answer `422`. When the source chat holds a live PII dictionary
scope, fork re-encrypts the dictionary at `revision = 1` under the destination
chat's additional authenticated data (AAD); if the source history contains
`[LABEL_N]` placeholders without a valid live source dictionary, fork fails
closed with `422`.

After a successful fork, sending the first message to the destination chat
starts execution from the copied history of the source chat at the fork point.
The two chats evolve independently afterwards.

### Capabilities

Returns protocol metadata and positive feature discovery. The current Envai
`alpha` response advertises the base emitted event types:
`ping`, `turn.started`, `chat.title.updated`, `chat.cron.wakeup`,
`billing.limit_reached`, `billing.credit_exhausted`,
`turn.completed`, `turn.cancelled`,
`turn.failed`, `turn.steered`, `agent.started`, `agent.text.delta`,
`agent.text.done`, `agent.delegated`, `agent.tool.start`, `agent.tool.complete`,
`agent.tool.request`, `agent.tool.result`, `agent.context.compacting`,
`agent.context.compacted`, `agent.done`, and `agent.artifact` (under contract
version 3), plus `turn.anonymization.started`, `turn.anonymization.finished`,
and `turn.dictionary.delta` when opt-in PII anonymization is configured on the
gateway, and `task.started`, `task.event`, `task.completed`,
`task.failed`, `task.cancelled`, `chat.delivery.queued`, and
`chat.delivery.delivered` when native detached tasks are enabled. `families`
contains `turn`, `agent` and `chat` (plus `task` when native detached tasks
are enabled), and `features` lists `replay`, `fork`, `restore`, `ping`,
`background_delegation`, `client_tools`, `chat_title`, `agent_set_chat_title_permission`, `turn_reasoning_effort_override`, `turn_max_output_tokens_override`, `cron`, and
`agent_artifacts`, plus the enabled attachment, original-source, native task,
`local_first_operations`, `local_first_delegations`, `pii_anonymization`, `protected_client_context_v1`, `tool_pii_policy_v1`, and `client_tool_scope_signature_v1` features (plus `client_context_import_v1` and `client_context_summary_v1` when signed client-tool scope and durable admission are configured, and `client_inference_relay` when enabled); `steer` and `approval`
are notably absent even though `turn.steered` and the `approval.*` shapes exist
in the schema. Clients must use `features` to enable optional behavior, treat
`event_types` as the current emitted union rather than a parser allowlist, and
never infer approval support from event names alone.

## 7. Events

`events.json` declares the full set of ATP v3 event types. The current gateway
emits and advertises the base turn, agent, chat, cron, billing, and artifact
types (plus `turn.anonymization.started`, `turn.anonymization.finished`, and
`turn.dictionary.delta` when `pii_anonymization` is configured and `task.*` /
`chat.delivery.*` when native detached tasks are enabled); the other declared
types are reserved and schema-valid but not emitted. The sections below describe
the full taxonomy.

### Chat and turn

- `turn.anonymization.started`: `{ turn_id }`. Emitted exactly once per
  admitted `anonymize: true` turn as it enters initial anonymization before the
  first analyzer call (after setup and local validation, so it is not promised
  if already cancelled or if setup fails). Envelope binds the real `chat_id` and
  `turn_id` with `agent: null`; normally sequenced and resident-replayable,
  never regenerated from terminal recovery, and advertised only when PII
  anonymization is configured. Metadata-only (not proof of processing or
  success, and no input, attachments, dictionary, revision, originals, or status
  details). Opt-out turns never emit it; after it, sanitized `turn.started`
  (empty on failed privacy preflight per existing behavior) and initial
  `turn.dictionary.delta` stay adjacent before inference.
- `turn.started`: `{ turn_id, input, source?, attachments? }`. The message that
  triggered the turn is the `input` (sanitized with `[LABEL_N]` placeholders
  when `anonymize: true`, or empty on failed privacy preflight). `source` is
  `cron` only when a scheduled wakeup opened the turn; absence means a user
  message, and the public messages API cannot set the field. An injected wakeup
  emits no second `turn.started`.
- `turn.dictionary.delta`: `{ turn_id, dictionary_delta, dictionary_revision }`.
  Emitted on `anonymize: true` turns adjacent to and immediately after
  `turn.started` (even when `dictionary_delta` is `{}`) and before any model
  inference or agent events, and again after each durable commit that allocates
  new post-seed placeholders before dependent content uses them.
- `turn.anonymization.finished`: `{ turn_id, status }` where `status` is
  `succeeded`, `failed`, or `cancelled`. Emitted exactly once per admitted
  `anonymize: true` turn for the initial privacy preflight outcome, immediately
  after the atomic `turn.started` and initial `turn.dictionary.delta` pair (when
  emitted) and before any model calls or a terminal event, including admitted
  preparation failures before `turn.anonymization.started` could be emitted.
  Envelope uses the same project/chat/turn binding with `agent: null`, positive
  `seq`, and normal resident replay, and is never reconstructed across restarts
  from journal-only historical recovery. Metadata-only (no input, attachments,
  dictionary, revision, originals, or extra details), advertised only when PII
  anonymization is configured, and never emitted for rejected requests or
  opt-out turns. Successful initial preflight (`succeeded`) is distinct from
  overall turn success and is not changed or re-emitted by later turn failure or
  cancellation.
- `turn.completed`: `{ turn_id, usage, cost, chat_usage, chat_cost, finish_reason, anonymize?, dictionary_revision?, dictionary_delta?, billing?, usage_cost? }`
- `turn.cancelled`: `{ turn_id, reason, usage, cost, chat_usage, chat_cost, anonymize?, dictionary_revision?, dictionary_delta?, billing?, usage_cost? }`
- `turn.failed`: `{ turn_id, code, message, usage, cost, chat_usage, chat_cost, anonymize?, dictionary_revision?, dictionary_delta?, billing?, usage_cost? }`
- `turn.steered`: `{ turn_id, text, target_agent_id? }`
- `chat.title.updated`: `{ title }`. The persisted chat title changed. `agent`
  is null, `turn_id` is the current turn, and `title` is a nonblank single-line
  string of at most 255 Unicode code points. The event is emitted during the
  turn after the write succeeds and never for an unchanged title.
- `chat.cron.wakeup`: `{ cron_id, occurrence_id, scheduled_at, delivered_at,
  prompt, target_mode, dispatch_mode }`. A scheduled occurrence was accepted.
  `agent` is null, `seq` is positive and `turn_id` is the real target turn.
  `target_mode` is `same_chat` or `new_chat`; `dispatch_mode` is `turn_started`
  when the wakeup opened the new turn and `turn_injected` when it joined the
  active one. The prompt is a stream field only: the durable trace keeps the
  identifiers and times without it.
- `ping`: `{}`
- `billing.limit_reached`: `{ reason, scope, currency, reset_at?, amount?,
  remaining? }`. A project or API key spend cap refused paid work. `agent` is
  null; `turn_id` is null when the refusal happened before the turn was
  admitted and the real turn id when the refusal hit a running turn. `amount`
  and `remaining` describe the refusal's own scope only; `reset_at` is null for
  a lifetime cap. The event never replaces the single terminal event of an
  admitted turn. `reason` is `limit_reached`, `limit_insufficient` or
  `limit_reserved`.
- `billing.credit_exhausted`: `{ reason, scope, currency }`. Company credit
  refused paid work. Carries no amounts: the company balance and sibling
  consumption are never exposed on the stream. `agent` is null and `turn_id`
  follows the same pre-turn and mid-turn rule as `billing.limit_reached`.
  `reason` is `financial_review_required`, `credit_exhausted`,
  `credit_reserved`, `credit_insufficient` or `credit_unavailable`.

On `anonymize: true` turns, all three terminal events (`turn.completed`,
`turn.cancelled`, and `turn.failed`) include `anonymize: true`,
`dictionary_revision`, and the cumulative post-seed `dictionary_delta` on the
live wire and terminal recovery copies, while `chat_events` trace rows,
`completions`, `execution_turn_journal`, and Redis spool keys never store
dictionary mappings. The only durable privacy metadata is `anonymize: true` and
`dictionary_revision` inside `execution_turn_journal.completion_payload` and the
immutable `terminal_snapshot`; the `completions` table has no such columns, and
trace rows drop the dictionary fields.

Known payloads validate strictly; an unknown `type` still validates as a plain
envelope. `Usage` is mandatory on every event that carries it; its provider cost may be unknown,
with extra metric keys accepted; see section 8.

### Agent

- `agent.started`: `{ name, role, model, parent_id }`
- `agent.plan`: `{ plan }`
- `agent.text.delta`: `{ delta }`
- `agent.text.done`: `{ text }`
- `agent.reasoning.delta`: `{ delta }`
- `agent.reasoning.done`: `{ text }`
- `agent.delegated`: `{ child_instance_id, child_name, mode, title, task }`
- `agent.tool.start`: `{ call_id, tool_name, kind, args }`
- `agent.tool.delta`: `{ call_id, delta }`
- `agent.tool.complete`: `{ call_id, result, is_error, usage }`
- `agent.tool.request`: `{ call_id, tool_name, kind, args, signature }`
- `agent.tool.result`: `{ call_id, output, is_error }`
- `agent.escalate`: `{ escalation_id, agent_id, reason, tool_name, args }`
- `agent.escalation.result`: `{ escalation_id, approve, reason }`
- `agent.artifact`: `{ artifact_id, name, media_type, size }`
- `agent.artifact.mutation`: `{ artifact_id, path, operation }`. ATP v3 only. `operation` is `created`, `updated` or `deleted` for a committed ordinary `/artifact/` file mutation. `artifact_id` is a scoped incarnation key, stable across overwrite and delete and distinct on recreate. It is distinct from `agent.artifact`, which remains the manual `register_artifact` and generated media event. A detached child mutation reaches the chat as the nested `event_payload` of `task.event` with `event_type` set to `agent.artifact.mutation`. Legacy v2 replay does not contain this event.
- `agent.context.compacting`: optional `turn_id`, `reason`, `context_tokens`,
  `threshold_tokens`, `window_tokens` and `threshold`; see section 13.
- `agent.context.compacted`: `{ new_context, turn_id?, context_tokens? }`
- `agent.done`: `{ status, summary, usage, duration_ms }`
- `agent.failed`: `{ code, message }`

### Approval

- `approval.request`: `{ approval_id, origin_agent_id, tool_name, args,
  reason, deadline }`
- `approval.response`: `{ approval_id, approve, reason }`
- `approval.expire`: `{ approval_id }`

`approval.request` is emitted only by the orchestrator. `origin_agent_id` is
the orchestrator itself for self-initiated approvals, or the escalating
subagent when the orchestrator escalates on its behalf.

## 8. Usage object

`agent.done`, `agent.tool.complete`, `turn.completed`, `turn.cancelled` and
`turn.failed` all carry a `usage` object. Structural completeness does not imply complete provider cost.

```json
{
  "input_tokens": 1234,
  "output_tokens": 567,
  "cost_usd": 0.42,
  "duration_ms": 8123,
  "sprite_ms": 1500
}
```

`input_tokens`, `output_tokens`, `cost_usd` and `duration_ms` are mandatory;
`sprite_ms`, `sprite_ram_gb_ms` and `tool_calls` are optional and extra metric
keys are accepted. `agent.done` carries that instance's own usage (root direct
usage, child own usage) and tool usage is normalized with its own duration. The
terminal turn event carries the turn total with every agent's usage counted
once. `turn.completed`, `turn.cancelled` and `turn.failed` also carry
`chat_usage` and `chat_cost`: resident lifetime totals inclusive of the turn,
informational only, with no cumulative budget. `chat_usage.duration_ms` is the
sum of the terminal turn wall durations with idle time excluded, and the totals
live in the resident chat runtime: hydration or eviction resets them, so they
are not durable billing.

### 8.1 Wiki V1 prebilling compatibility migration

OpenAPI 3.0 and ATP 3 explicitly version nullable provider costs. New `usage.cost_usd`, terminal `cost` and `chat_cost` may be null when unknown. Keys remain present; null never means zero. Send exactly one `X-Envai-Contract-Version: 3` header and require the same response acknowledgment before parsing. New execution uses `/api/v1/atp/v3`; an old server cannot accidentally accept these operations by ignoring the selector. SDKs check capabilities first, reject missing/mismatched acknowledgment, and never downgrade or resubmit ambiguous mutations.

Absent selectors select legacy 2. Malformed, duplicate or unsupported selectors fail 400 `unsupported_contract_version`. Old execution mutations fail 426 `contract_upgrade_required` before turn admission or provider work. Legacy `/api/v1/capabilities` retains the original v2 shape. Legacy `/api/v1/chats/{id}/events` returns a finite historical snapshot only, validates the complete requested tail before SSE 200 and fails426 for mixed/new/non-numeric history. No partial tail or rewritten version is returned. V3 replay may contain immutable original valid v2 envelopes alongside new v3 envelopes; validate each against its original schema (`events-v2.json` or `events.json`).

Completion GET/list uses the same selector. Legacy2 receives only truthful numeric original-compatible fields; any unrepresentable selected row rejects the entire page 426. Contract 3 exposes current nullable usage and terminal metadata. Public authenticated wiki/source endpoints require 3; public JWKS, internal signed dispatch and provider HMAC callbacks keep their own authentication contracts. Success acknowledges the version and varies on the selector. Errors requiring upgrade include `X-Envai-Required-Contract-Version: 3`.

Accepted version is persisted in the turn journal and retry evidence before provider work. New terminal snapshots record `v` and `accepted_protocol_version`. Historical committed bytes/IDs are never rewritten. Recovery with unknown cost uses 3, preserving accepted 2 provenance when needed; invalid legacy stored payloads fail closed. Late reconciliation does not create a second terminal.

`usage.billing = {"status":"inactive"}` and `usage.usage_cost` are additive typed metadata. Terminal data may also carry the same snapshot directly. `usage_cost` uses `status` (`pending|complete`), `basis` (`reported|calculated|mixed|none`), `scope_status` (`open|closed`), `revision`, `as_of`, `invocation_count`, `pending_invocation_count`, `totals` and `priced_subtotals`. Totals are lists of `{currency, amount}` with decimal-string amounts in the original provider currency. Pending `totals` is null; priced subtotals are only the known portion. A truly empty closed scope has complete/none and empty lists.

Functional terminal status does not wait for accounting. Late title/compaction may leave a scope open. Durable reconciliation advances GET metadata revisions without changing historical terminal bytes or emitting a second functional terminal. This is provider consumption, not customer billing. See [Wiki integration](wiki.md) and `packages/contracts/wiki.json` for invariants and examples.

## 9. Agent model

An agent in the stream is an instance, not a definition. A team may run two
instances of the same role in parallel, so `instance_id` is unique per running
agent, `name` identifies the role, and `parent_id` links the tree.

```json
{
  "instance_id": "ag_...",
  "name": "researcher",
  "role": "member",
  "parent_id": "ag_...",
  "model": "..."
}
```

The root orchestrator has `parent_id: null`. The tree is reconstructed from
`parent_id`, and parallel instances of the same role are distinguished by
`instance_id`. A fresh root instance starts at every turn, and delegation
creates fresh child instances; an instance does not survive its turn.

## 10. Tool model

All tool activity uses one event family, `agent.tool.*`, with a `kind`
discriminator.

```text
kind ∈ { server, client, knowledge, code }
```

- `server`: executed by the platform
- `client`: executed by the client, which returns the result. Signed with
  EdDSA so the client verifies the request before executing.
- `knowledge`: wiki, skills, and memory read and write
- `code`: ephemeral sandbox execution (Sprite), with its own result fields

Server, knowledge, and code tools use `agent.tool.start`, optional
`agent.tool.delta`, and `agent.tool.complete`. Client tools use
`agent.tool.request` (pause the agent, ask the client) and `agent.tool.result`
(resume with the client output).

### Client tool signature

Every `agent.tool.request` with `kind: "client"` carries a `signature` block.
Legacy `signature` (`alg`, `kid`, `sig`) is always preserved for additive
compatibility. When `client_tool_scope_signature_v1` is configured, new
signing-enabled foreground ATP v3 `agent.tool.request` events (including
privacy-protected `anonymize: true` turns) also carry an optional nested
`signature.scoped` block:

```json
{
  "call_id": "tc_01j5...",
  "tool_name": "send_email",
  "kind": "client",
  "args": { "to": "user@example.com", "body": "..." },
  "signature": {
    "alg": "EdDSA",
    "kid": "sig_01j5...",
    "sig": "base64url_no_padding...",
    "scoped": {
      "version": 1,
      "kid": "sig_01j5...",
      "sig": "base64url_no_padding..."
    }
  }
}
```

The legacy canonical payload for verification is:

```text
call_id + "\n" + tool_name + "\n" + canonical_json(args)
```

The scoped preimage for `signature.scoped` is:

```text
"envai-teams:client-tool:scope:v1\n" + chat_id + "\n" + turn_id + "\n" + call_id + "\n" + tool_name + "\n" + canonical_json(args)
```

Where `chat_id` and `turn_id` are the authoritative envelope values and
`canonical_json` follows RFC 8785 (sorted keys, no whitespace outside strings,
no trailing newline). The client verifies with the public key from
`/.well-known/jwks.json`, matching `signature.kid` (or `signature.scoped.kid`).

Strict recipients must require `signature.scoped`, validate `version == 1`,
verify the Ed25519 cryptographic signature, and match both envelope `chat_id`
and `turn_id` to the expected local context before resolving or executing, with
no fallback to the legacy signature when scoped proof is missing or invalid.
Verification errors and diagnostics must not disclose raw `args` or signing
keys. Detached task wrappers (`task.event` wrapping `agent.tool.request`, where
envelope `turn_id` is `null`), historical events, and frozen ATP v2 are outside
the scope of `signature.scoped` and retain legacy signature behavior unchanged.

### Client tool registration and permissions

Client tools are **project-scoped resources** registered by the caller on the
control plane (`POST /api/v1/tools`) and shared across every workspace of the
project. A tool carries a name, JSON Schema parameters, description, and an
optional timeout (default 120s). Once registered, the tool is assigned to
agents through `agent_definition.external_tools_enabled`, an array of
`AgentTool` objects. Each object requires at least
`{ "name": "<tool_name>" }`; it is not a flat array of strings.

An agent sees a client tool only when:

1. An object in `agent_definition.external_tools_enabled` has the tool name, and
2. The owning project has registered that tool in its `project_tools` registry.

The external tools list is the sole authorization mechanism for client tools:
if `coder` has `send_email`, instances of that agent definition can call it.
There is no derived built-in permission that removes a client tool. If a member
must not call a client tool, do not include it in that member definition.

### Client tool timeout

Each client tool has a configurable `timeout_seconds` (default 120). If
`tool-output` does not arrive within the timeout, the gateway emits
`agent.tool.result` with `is_error: true`; there is no `code` field. The current
implementation places a serialized error object containing `tool_timeout` in
the string field `output`. The timeout starts before signature generation and
the request event carries no deadline or remaining duration.

`tool-output` is resolved at most once by `call_id` during the active turn:
duplicates and late outputs return `409`. After the terminal event the broker
and tombstones are gone and the same id returns `404`; clients must not treat
an ambiguous network failure as automatically retry-safe.

## 11. Delegation

Delegation is not a distinct event type. The orchestrator spawning a member is
`agent.delegated` on the parent side and `agent.started` on the child side,
linked by `parent_id`.

- `agent.delegated`: `{ child_instance_id, child_name, mode, title, task }`.
  `mode` is `foreground` or `background`; `title` is the short task title and
  `task` is the full prompt sent to the child.
- `agent.started`: the child begins streaming its own full lifecycle.

The child streams with the same `agent.*` events as the orchestrator. Foreground
mode means the parent emits no further events of its own until the child
completes. Native background tasks use the chat-level task envelope described below; their lifecycle can outlive the parent turn. Their task admission is announced by `task.started`.

## 12. Approval and escalation

Approval is a two-hop model. Only the orchestrator talks to the user.

```text
subagent ─agent.escalate─▶ orchestrator ─approval.request─▶ user
    ◀agent.escalation.result─       ◀approval.response─
```

- A subagent that needs a decision emits `agent.escalate` and suspends
  (state `waiting_decision`).
- The orchestrator may resolve the escalation internally, deny it by policy, or
  surface it to the user as `approval.request`.
- `approval.request` carries `origin_agent_id` so the client can render who
  asked. It always originates from the orchestrator.
- The user resolves via the approval endpoint, echoed as `approval.response`.
- The orchestrator relays the outcome to the subagent via
  `agent.escalation.result`, resuming or fail-closing the subagent.
- An approval that reaches its `deadline` emits `approval.expire` and the
  branch fails closed.

The current gateway emits none of these events: `POST .../approval` returns
`409` and no `approval.*` type is advertised in `capabilities`.

## 13. Context compaction

Compaction is surfaced as two events so clients retain exactly what fork needs.

- `agent.context.compacting`: compaction begins. All fields are optional
  telemetry: `turn_id`, `reason`, `context_tokens`, `threshold_tokens`,
  `window_tokens` and `threshold`. `context_tokens` is the pre-compaction
  estimate, `threshold_tokens` is `window_tokens × threshold`, and `threshold`
  is a fraction in `(0, 1]`. Clients must not require any of them.
- `agent.context.compacted`: `{ new_context, turn_id?, context_tokens? }`.
  `new_context` is the summarized context that replaces the pruned history and
  is the checkpoint a client should retain for a later restore or fork.
  `context_tokens` repeats the pre-compaction estimate, not the size of the
  summary.

## 14. Restore

Restore rehydrates the in-memory state of a chat evicted after 24h inactivity
from context the client retained. Persistence is asynchronous best-effort, so
the accepted response is not a durability acknowledgement. Automatic hydration
on reconnection uses stored context only when it is present and readable;
load/JSON failures degrade to empty history and prior tool-call fidelity is not
fully preserved.

```json
POST /api/v1/atp/v3/chats/{chat_id}/restore
{
  "orchestrator_context": [
    { "kind": "compacted", "content": "<compacted_context>" },
    { "kind": "assistant", "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz", "content": "<output>" }
  ]
}
```

The first element is the compacted context from the last
`agent.context.compacted`. Subsequent elements are the orchestrator's assistant
messages (assistant entries may also carry optional `tool_calls` with `id`,
`name`, and `arguments`, as documented by the OpenAPI
`OrchestratorContextItem` schema). Legacy plain-text context without
canonical `[LABEL_N]` placeholder tokens bypasses PII dictionary recovery;
context containing `[LABEL_N]` references requires a valid non-expired chat
dictionary mapping for every referenced placeholder. Subagents are not restored:
they are ephemeral and their synthesis is already in the orchestrator output.
After restore, the next message starts a turn from the reconstructed
orchestrator state.

## 15. Fork

Fork copies conversation history from a source chat into a freshly created
destination chat. The client creates the destination chat first through the
control plane, then calls fork on the source chat.

```json
POST /api/v1/atp/v3/chats/{chat_id}/fork
{ "destination_chat_id": "cht_..." }
```

The gateway validates:

- The destination chat exists, belongs to the same workspace and project.
- The destination chat has no history and no active turn.

After a successful fork, sending the first message to the destination starts
execution from the copied history. The two chats evolve independently
afterwards.

## 16. Extension and versioning

Three rules keep the protocol evolvable.

1. A client ignores any `type` it does not know.
2. A new field is always optional; fields are never removed or renamed within
   the same `v`.
3. A breaking change increments `v` and the previous `v` stays served for a
   deprecation window.

`GET /api/v1/atp/v3/capabilities` tells a client which families and features a server
emits, so it adapts without guessing. The base response lists the current turn,
agent, chat, cron, billing, and artifact events, and features `replay`, `fork`,
`restore`, `ping`, `background_delegation`, `client_tools`, `chat_title`, `agent_set_chat_title_permission`, `turn_reasoning_effort_override`, `turn_max_output_tokens_override`, `cron`,
and `agent_artifacts`. Opt-in PII anonymization adds `turn.anonymization.started`,
`turn.anonymization.finished`, `turn.dictionary.delta`, and `pii_anonymization`
(SDK consumers should check capabilities optionally and ignore additive event
types they do not recognize; ATP v2 is unchanged). Native task opt-in adds the
task and delivery events and
features listed below. When the corresponding pipelines are enabled it also lists
`chat_attachments`, `chat_attachment_originals`, `wiki_original_sources`, and
`client_tool_scope_signature_v1`; ATP v3 can also advertise `local_first_operations`, `local_first_delegations`, `client_context_import_v1`, `client_context_summary_v1` (when signed client-tool scope and durable admission are configured), and (when enabled) `client_inference_relay`; declaration-only types in `events.json` are
valid but not advertised.

## 17. Sequence examples

The sequences below are normative protocol examples. The current gateway emits
only the runtime-advertised types listed in section 7 (plus
`turn.anonymization.started`, `turn.anonymization.finished`, and
`turn.dictionary.delta` when PII anonymization is configured and `task.*` /
`chat.delivery.*` when native detached tasks are enabled); for example it does
not emit
`agent.plan` or the approval family. The blocks omit `ping` and the first-turn
`chat.title.updated` unless they are the subject.

### Simple turn

```text
turn.started { input: "..." }
agent.started { role: "orchestrator" }
agent.plan { plan: "..." }
agent.text.delta { delta: "..." }
agent.text.delta { delta: "..." }
agent.text.done { text: "..." }
agent.done { status: "completed", usage: {...} }
turn.completed { usage: {...} }
```

### Scheduled wakeup

A scheduled wakeup opened by the native `cron` server tool. The wakeup event
follows `turn.started` and carries the real target ids. When a `same_chat`
wakeup joins an active turn instead, only the wakeup event is emitted, with
`dispatch_mode: "turn_injected"`, and there is no second `turn.started`.

```text
turn.started { turn_id: "cmpl_...", input: "...", source: "cron" }
chat.cron.wakeup { cron_id: "cron_...", occurrence_id: "occ_...", scheduled_at: "...", delivered_at: "...", prompt: "...", target_mode: "same_chat", dispatch_mode: "turn_started" }
agent.started { role: "orchestrator" }
agent.text.done { text: "..." }
agent.done { status: "completed", usage: {...} }
turn.completed { usage: {...} }
```

### Delegation

```text
agent.delegated { child_name: "researcher", mode: "foreground", title: "Gather traffic", task: "Gather last 7 days of traffic data" }
agent.started { name: "researcher", role: "member", parent_id: "..." }
agent.reasoning.delta { delta: "..." }
agent.tool.start { tool_name: "read_wiki", kind: "knowledge" }
agent.tool.complete { result: "...", usage: {...} }
agent.text.delta { delta: "..." }
agent.done { status: "completed", usage: {...} }
agent.text.delta { delta: "final synthesis" }   // orchestrator resumes
```

### Escalation to approval

```text
agent.escalate { agent_id: "ag_researcher", reason: "write to wiki" }
approval.request { origin_agent_id: "ag_researcher", tool_name: "write_wiki" }
approval.response { approve: true }              // echoed from the endpoint
agent.escalation.result { approve: true }
agent.tool.start { tool_name: "write_wiki", kind: "knowledge" }
agent.tool.complete { result: "...", usage: {...} }
```

### Client tool

```text
agent.tool.request { call_id: "...", tool_name: "lookup_order", kind: "client", signature: {...} }
agent.tool.result { call_id: "...", output: "..." }   // echoed from tool-output
```

### Opted-in PII turn

```text
POST /api/v1/atp/v3/chats/cht_01.../messages { "message": "Email mario@example.com", "anonymize": true }
→ 202 Accepted { "status": "accepted", "turn_id": "cmpl_01...", "attachment_ids": [], "anonymize": true }

turn.anonymization.started { turn_id: "cmpl_01..." }
turn.started { input: "Email [EMAIL_1]" }
turn.dictionary.delta { dictionary_delta: { "[EMAIL_1]": "mario@example.com" }, dictionary_revision: 1 }
turn.anonymization.finished { turn_id: "cmpl_01...", status: "succeeded" }
agent.started { role: "orchestrator" }
agent.text.delta { delta: "...[EMAIL_1]..." }
turn.completed { anonymize: true, dictionary_revision: 1, dictionary_delta: { "[EMAIL_1]": "mario@example.com" }, ... }
```

The dictionary events are wire-only. After a disconnect, recover the mapping
through `GET /api/v1/atp/v3/chats/{chat_id}/dictionary`.

### Fork sequence

```text
POST /api/v1/atp/v3/chats/cht_src/fork { "destination_chat_id": "cht_dst" }
→ 200 OK

POST /api/v1/atp/v3/chats/cht_dst/messages { "message": "continue from here" }
turn.started { input: "continue from here" }
agent.started { role: "orchestrator" }
...
```

## Durable terminal metadata on completion GET

The existing project/workspace/chat-scoped completion GET may include `terminal_snapshot`: an immutable object with `event_id`, `occurred_at`, `event_type` (`turn.completed`, `turn.cancelled` or `turn.failed`) and `data`. Legacy records may omit it or return null. The data is terminal metadata only: `turn_id`, usage/cost, optional chat lifetime totals (`chat_usage`, `chat_cost`), optional `anonymize: true` and `dictionary_revision` on privacy-protected turns, and the applicable finish reason, cancellation reason or sanitized failure code/message. The chat totals use ATP usage fields with nullable USD costs and are frozen before the journal write, like the rest of the terminal data. Older crash-recovered snapshots may omit chat totals or have a smaller metadata set. The snapshot is not an ATP replay envelope and never contains or recovers assistant response text, input text, streamed deltas, or `dictionary_delta` mappings (recover mappings via `GET /api/v1/atp/v3/chats/{chat_id}/dictionary`).

Late provider-cost reconciliation can advance the completion's current `usage_cost.revision` and `cost_usd` without altering snapshot identity, occurrence time or data. Read current costs from the completion, not from the immutable historical snapshot. For a tracked scope, legacy `cost_usd` is populated only for a complete USD-only total, or zero for a closed scope with no invocations; pending and non-USD/mixed-currency totals remain null. Historical records without a tracked scope preserve their existing legacy value. No currency conversion or customer charge is implied.

## Native detached tasks and result delivery

Contract 3 capabilities include `detached_background`, `native_deliveries`,
`cross_team_delegation`, `delegated_job_lifecycle`, `delegation_notify_origin` and
`phase_classification`, `finite_choice_classification`, `independent_jobs` and
`originless_deliveries`.
The additive `chat_attachment_direct_text_pii` feature advertises protected direct
text for canonical TXT and Markdown attachments on `anonymize: true` turns. It is
off by default, requires the direct-text flag on both planes, and does not add a
public upload mode or any OCR attempt or charge for TXT or Markdown. Existing
non-protected TXT and Markdown attachments keep their native behavior, and the
protected OCR feature remains separate for its supported formats.
Workflow consumers must require `delegated_job_lifecycle` before relying on final
delegated-job outcomes. `cross_team_delegation` alone does not establish that job
boundary. The feature is additive within contract 3. The machine-readable integration
summary is [smidja-native.json](../packages/contracts/smidja-native.json); request
and response schemas remain in [OpenAPI](../packages/contracts/openapi.yaml).

`delegate_task` with `background: true` creates a task with its own cancellation,
client-tool broker and accounting scope. The parent turn can finish while that task
continues. Foreground delegation still waits. Whether the caller waits is separate
from scheduler concurrency. The optional `scheduling` value is `parallel` (default)
or `sequential`. Sequential detached tasks serialize within the same project/chat;
parallel tasks can coexist. The shared limits are eight running and forty admitted
tasks. This is not a FIFO workflow phase scheduler. Cancel of a turn affects its foreground work; use
`POST /chats/{chat_id}/tasks/{task_id}/cancel` with `{"subtree": true}` to cancel a
detached task and its descendants. Cancellation also marks an already terminal task
cancelled, removes any queued notification and prevents late results from waking
the parent. Cancellation is best effort for external effects.

Detached activity has a null envelope `turn_id`. `task.started` identifies
`task_id` and `origin_turn_id`; `task.event` wraps child events in `event_type` and
`event_payload`. For a wrapped `agent.tool.request`, envelope `turn_id` is
`null`, so `signature.scoped` is not present; verify its legacy `signature` and
submit its output to that execution chat’s `tool-output` endpoint. Its broker
remains available after the parent terminal. A final `task.completed`,
`task.failed` or
`task.cancelled` contains the task status and integral output. No child event is
appended to the old terminal turn, and task usage is accounted separately.

`POST /chats/{chat_id}/delegations` invokes the team bound to an existing target
chat in the same project and workspace scope. It takes `workspace_id`, `event_id`,
`origin_turn_id`, `target_chat_id` and `prompt`, and returns the task and target turn
IDs. The returned `task_id` identifies the entire delegated job, while `turn_id`
identifies only the initial target coordinator turn. An active target returns 409;
it is not an accepted delegation.

If the initial coordinator acknowledges work and finishes while detached children
continue, the origin task stays `running`. After that coordinator is terminal and
all pending children in its cohort have finished, Envai batches their results into
one target synthesis turn. If synthesis delegates more children, the job remains
running through another cohort and synthesis. Only a coordinator turn with no
pending children or child results finalizes `task.completed` and its complete
output on the origin. The native completion path then delivers that result to the
origin chat. Optional `result_turn_id` on the task snapshot and terminal task event
identifies the final coordinator turn, independently of the initial receipt turn.
The terminal task `output` is the complete final job output associated with that
final coordinator, not the initial acknowledgment.

When `origin_turn_id` belongs to a delegated job, a new delegation can attach only
to its currently active coordinator turn. A new request against a past coordinator
turn is rejected with 422 `validation_error`; it cannot reopen or extend the job.
An exact duplicate event ID still replays its original receipt.

The initial target `turn.completed` is not the workflow phase outcome. A workflow
consumer waits for the origin `task.completed` or a terminal origin task status
from `GET /chats/{chat_id}/tasks/{task_id}` before classifying the final output.
Keep the target-chat SSE subscription open through the job terminal for client
tools, including detached children and later synthesis turns. Target tool activity
stays on that target stream and is not forwarded as origin `task.event` wrappers;
post its tool outputs to the target chat.

With the `delegation_notify_origin` capability, delegation requests may set
`notify_origin: false` to suppress automatic result delivery and the resulting
origin model wake. The default is true. This option leaves origin task terminal
events, GET status, complete `output` and `result_turn_id` available; target child
cohorts and synthesis proceed normally. Workflow managers can consume the final
task result and decide when to send their own native delivery to the CEO. Omitted
`notify_origin` and explicit true are equivalent for idempotency. Changing the
effective boolean for an existing event ID returns 409.

`POST /chats/{chat_id}/deliveries` accepts external workflow results with
`workspace_id`, `event_id`, `task_id`, `status` and `output`, with optional
`origin_turn_id` and `strict_model`. With `originless_deliveries`, omission of the
origin permits the first notification in a newly created project chat. When supplied,
the origin must be known to this resident chat. Strict model true requires the
configured root model when the delivery is admitted; a referenced strict origin
cannot be downgraded by false or omission. An unavailable model fails the receipt
without inference or tools.
Status is `completed`, `blocked`, `failed` or `cancelled`. The known origin turn
correlates the result; it need not still be active. The server returns 202 and a
receipt with status `queued`, `delivered`, `cancelled` or `failed`. A cancelled
receipt means task cancellation removed a pending notification. A failed receipt
includes an optional generic `error` when the delivery turn could not be admitted.
Task status exposes `delivery_error` if the native notification failed, while
preserving the original task output. Exact retries return `duplicate: true`;
reusing an event ID with changed content returns 409. An idle chat starts a new
system-input turn. A busy chat queues the result until its terminal boundary, then
starts a new turn with the result. `chat.delivery.queued` acknowledges enqueueing;
`chat.delivery.delivered` supplies the new `delivery_turn_id`. The old origin turn
is never reopened.

With `independent_jobs`, `POST /chats/{chat_id}/jobs` admits a native job in an
owned workflow execution chat without a parent turn or user conversation. Supply
`workspace_id`, `request_id`, `prompt` and optional `strict_model` (default false).
The 202 receipt contains `task_id` and the initial coordinator `turn_id`. Its root
task snapshot and terminal event use an empty `origin_turn_id`. The native
cohort and synthesis lifecycle above applies unchanged. Follow `task.completed`
or GET task for the full final output and `result_turn_id`; the first turn terminal
is only an acknowledgment if children remain. Keep this execution chat's SSE open
for root and detached client-tool requests. No result notification automatically
wakes another chat. A workflow manager can later create an owned notification chat
and deliver the final output natively with no origin turn.

An independent job's identical `request_id` and payload return the same receipt
while resident. A changed prompt or strict policy conflicts with HTTP 409; a busy
chat also returns 409. Strict policy is checked before admission and preserved for
synthesis. Cancellation uses the existing task endpoint with optional subtree.
Request IDs are nonempty and limited to 128 bytes; prompts are nonempty and the
request body limit is 1 MiB. These jobs use the same resident recovery boundaries
as delegated jobs, not durable exactly-once execution.

Delivery receipts, deduplication, known-origin correlations and task status are
retained only while the chat remains resident in the gateway. `GET
/chats/{chat_id}/tasks/{task_id}` may return 404 `task_unknown` after restart or
eviction. This means the outcome is unknown, not that the work never ran. Clients
must retain outputs and receipts and must not blindly repeat paid or effectful
work. No durable exactly-once execution or replay window is promised.

The authenticated [phase classification endpoint](guides/phase-classification.md)
reuses the Decisions adapter and accounts usage separately. It has durable admission
by `request_id`, but does not retain response text; an admitted duplicate returns
409 rather than making another provider call. All paths above are relative to
`/api/v1/atp/v3`, require the contract-version header and the existing bearer key.

## Strict root model selection

The `strict_model` capability enables optional `strict_model: true` on message and
cross-team delegation requests. The default false preserves the existing model
fallback cascade. On a message without `model`, true requires an explicitly
configured, verifiably available root orchestrator model and returns 422 `validation_error` with code
`strict_model_unavailable` before admitting work, inference or tool execution if
that requirement is not met. No model name is hardcoded. This policy covers the
root coordinator; child agents retain their existing model-resolution behavior.
Native origin wake turns inherit the origin turn policy, and delegated-job
synthesis preserves the target job policy. This contract does not certify live
availability of any particular provider model.

`agent.started.model` reports the selected logical model ID. For OpenRouter, the
only active adapter, it is identical to the upstream request ID; a future adapter
may map it to a different upstream ID, so do not treat it as the raw upstream ID.
Root `agent.done.requested_model` preserves that selection. Optional root
`agent.done.model` reports the last nonempty model ID returned by the provider;
canonical aliases or suffixes may differ from the requested ID. If the provider
reports no model, this actual-model field is omitted. Strict selection prevents
resolver fallback; it does not reject provider canonicalization.

Message `Idempotency-Key` fingerprints include the effective strict-model policy.
Omitted and false preserve the previous non-strict fingerprint. Changing policy
for an existing key returns 409 `idempotency_conflict`, including after acceptance;
a replay cannot upgrade or downgrade an admitted turn. Delegation event-ID
deduplication likewise treats a changed strict-model flag as conflicting input.

### Per-message model selection

`POST /chats/{chat_id}/messages-with-model` enforces the same exact-model
contract while requiring `model` (`422 invalid_model` when omitted), leaving
`POST /chats/{chat_id}/messages` intact for callers where `model` is optional.

`POST /chats/{chat_id}/messages` accepts an optional `model`:
an exact, case-sensitive, nonempty string copied from the `id` of an llm
entry of `GET /api/v1/models`. `turn_model_override` is advertised on every v3
response of `GET /api/v1/atp/v3/capabilities` independent of `native-tasks-v1`
and is never advertised on legacy v2. It is an additive discovery marker for
clients meeting both old and new server deployments, not a mandatory negotiation
switch for existing callers of the exact `model` field and not a precondition
enforced by the server. Deploy homogeneous gateway fleets before new clients
rely on `GET /api/v1/atp/v3/capabilities`, because old gateway builds ignore
unknown `model` fields and a different replica receiving `POST` can disagree.
It is independent of `strict_model`. With `strict_model: true`
and no `model`, the configured root is pinned. With `model`, that model is pinned
whether `strict_model` is omitted, false or true, and the configured root is not also
required. The field exists only on messages, not on cross-team delegation or delivery
endpoints, whose strict semantics above are unchanged.

The model is used for every ordinary root call of that turn, including tool
continuations and synthesis, and never changes the team, agent or chat default. A
later turn without `model` returns to normal resolution. Children and auxiliary calls
such as compaction and title generation keep their own model policies.

There is no fallback to another model. Failures before admission return no turn, no
history append, no provider call and no credit reservation:

| Condition | Status | `error.code` |
| --- | --- | --- |
| `model` is null, not a string, empty or padded | 422 | `invalid_model` |
| Id absent from the Teams catalog | 422 | `unknown_model` |
| Known id that is upstream unavailable or past sunset | 422 | `model_unavailable` |
| Available id that cannot serve the request, including an exact native attachment whose modality the root cannot accept | 422 | `model_incompatible` |
| Teams catalog unreadable | 503 | `model_catalog_unavailable` |

`attachment_context_limit_exceeded` remains the size guard only. A provider failure
after admission ends the turn through the sanitized terminal events, with partial
costs recorded and no substitute model.

The message `Idempotency-Key` fingerprint binds `model`, and omission is distinct
from any explicit value. Admission lookup and fingerprint comparison run before fresh
catalog selection, so a matching replay returns the original `202` admission and
`turn_id` with no new paid call, history append or cost, while a different or
omitted `model` returns 409 `idempotency_conflict`. Replay does not promise terminal
SSE frames: live and replayed events come only from the retained in-memory buffer of
a resident chat, which restart or eviction discards (see the sequence reset above).
An interrupted paid turn is never rerun. The durable terminal outcome is read from the
existing completion GET `terminal_snapshot` when journal closure or reconciliation has
recorded it. That snapshot is terminal metadata, not an ATP envelope, and carries no
response content. A graceful shutdown emits one interrupted terminal while the old
process is alive, whereas after a crash the old journal is reconciled and the original
terminal frame may not be delivered. A connection-only reconnect to a resident chat and
a supported client tool pause keep the pinned model; approvals currently return 409 and
are not delivered by this change. Gating of `agent.done`
diagnostics by `native-tasks-v1` is unchanged.

`GET /api/v1/models` marks llm entries with a boolean `selectable`. It is guidance
only, never permission, and clients choose their own list. Internally, the gateway
separates the logical model ID, the adapter provider key and the upstream requested ID
(for example logical `vendor/model`, provider `openrouter`, upstream `vendor/model`).
No API field selects a provider, and native provider adapters are future work.

### Per-message root reasoning effort

ATP v3 advertises `turn_reasoning_effort_override`. Both message routes accept
optional `reasoning_effort` only with an explicit exact `model` on managed
OpenRouter. Omission retains configured root effort; `default` explicitly
selects upstream defaults (omits the reasoning parameter). Concrete values
`none`, `minimal`, `low`, `medium`, `high`, `xhigh`, and `max` require
membership in the model's `reasoning_efforts` array from `GET /api/v1/models`.
An empty list indicates unknown or unsupported concrete levels; a mandatory
reasoning model excludes `none`. The catalog reflects authoritative upstream
model-level effort metadata and curated route parameter support, not unpublished
endpoint-specific effort enums. Explicit levels require upstream parameter
support; no silent substitution or provider-parameter downgrade is allowed.

Invalid types, values, missing model, or unsupported selections return 422
(`invalid_reasoning_effort` or `unsupported_reasoning_effort`) before
admission. The selected effort is pinned for all ordinary root calls within the
turn, including tool continuations; children keep their own configuration.
A later turn may choose another level, or omit it. No change is made to agent
or chat defaults. Client inference and native local-operation/delegation routes
do not accept this override. Model availability and catalog errors keep their
existing behavior; route/catalog changes after admission fail rather than
silently replacing the requested effort.

When explicit, `202 Accepted`, `turn.started`, root `agent.started` and
the terminal turn event echo `reasoning_effort`; root `agent.done` echoes
`requested_reasoning_effort`. These fields describe the requested policy,
not measured provider reasoning. Existing unmodified requests omit these
fields. Idempotency keys distinguish each explicit value from omission,
including `default`; changed values conflict (409), matching replays preserve
the original admitted policy even when attachment preparation or anonymization
is used. Explicit selections are validated before fresh durable input preparation.
If current catalog/route validation fails, a matching already-accepted retained
input can be read via a dedicated internal replay-only endpoint; it never creates
or repairs input snapshots, and no mutable resolver fallback is attempted.
Existing fingerprints are unchanged when omitted. Clients must negotiate the
capability against a homogeneous gateway/control-plane deployment; old gateways
may ignore an unknown request field and old control planes cannot verify replay.


### Exact per-turn maximum output

`turn_max_output_tokens_override` advertises optional `max_output_tokens` on
both ordinary ATP v3 message routes. It must be a positive JSON integer and
requires an exact `model`. The selected managed OpenRouter route must support
the literal `max_tokens` request parameter and have a known positive catalog
`max_completion_tokens` limit at least as large as the requested cap. Unknown
support, limit or route must not be guessed. Invalid input returns 422
`invalid_max_output_tokens`; an unsupported cap returns 422
`unsupported_max_output_tokens`. Omission preserves existing behavior.

The explicit cap is pinned to each ordinary root provider request in the
admitted turn and its tool continuations. It does not change children or
later turns, and is not a promised output length. `202 Accepted`, `turn.started`,
root `agent.started`, and terminal turn events echo `max_output_tokens` when
explicit; root `agent.done` reports `requested_max_output_tokens`. A provider
length stop or incomplete response under the explicit cap fails the turn with
`max_output_tokens_incomplete`; clients must not accept a partial result as a
successful response. Idempotency distinguishes each explicit cap from omission
and prevents subsequent policy changes. A matching accepted retained replay
returns the admitted policy without a fresh provider request.

### Client-owned context import

Clients that own their local conversation (for example Pi) negotiate
`client_context_import_v1`. To resume a client-selected local context in a
fresh server chat, use a dedicated single-orchestrator plain client-tool team
with signed client-tool scope. Server-side tools and delegation permissions
are not imported or enabled by history. Send:

```http
POST /api/v1/atp/v3/chats/{chat_id}/context-import
Authorization: Bearer <project-key>
Content-Type: application/json
```

```json
{
  "messages": [
    {"role": "user", "content": "Inspect this example."},
    {"role": "assistant", "content": "The example has two items."}
  ]
}
```

The only permitted roles are `user`, `assistant`, and `tool`. History begins
with nonblank user text. Assistant entries carry text and may include a nonempty
`tool_calls` array, with `{id, name, arguments}` objects and JCS-compatible JSON
argument objects. Historical call IDs are unique printable ASCII (1–128 bytes),
and tool names are stable client aliases matching `pi_[a-f0-9]{40}`. Each tool
entry has string `content` and exactly one `tool_call_id` matching an outstanding
call; all pending calls must be resolved by following tool entries before the
next user or assistant entry. Duplicate, unknown, null or incorrectly cased
fields, system messages, missing content, unsupported PII placeholder references,
and incomplete tool history are rejected. Tool history is inert: no historical
tool runs, server permission, signed scope, billing or completion is created
by this import. The complete JSON body is limited to 8 MiB, at most 4096
entries, 64 tool calls per assistant entry and 128 KiB per tool result (UTF-8
bytes). No attachments, dictionary, anonymization or other context authority
may be imported.

The `200` response has `Cache-Control: no-store` and
`{"status":"imported","chat_id":"cht_…","context_digest":"<64 lowercase hex characters>"}`.
The digest is SHA-256 of RFC 8785 JCS-canonicalized **messages array** (not
the wrapping object). Store it only as a receipt. Import is allowed solely in a
fresh unused chat, before any turn or other context. Exact same-key and digest
may replay read-only while still pending; different key/digest, consumed
receipt or non-fresh chat produces `409 context_import_conflict`. Malformed
history produces `422 invalid_context_import`; ineligible team/policy returns
`422 context_import_policy`; unavailable durable infrastructure returns
`503 context_import_unavailable`. Unsupported clients must not silently fall
back to a mutable legacy restore.

Consume the import once via the first ordinary exact-model message on either
ATP v3 message route, with the same project key, the returned `context_digest`
and `Idempotency-Key`. No attachments or anonymization; the imported chat stays
plain. The receipt is atomically consumed at admission. Matching accepted
replay preserves the exact original turn; a different or omitted receipt on
that first request conflicts. Later ordinary turns omit the receipt except
when explicitly replaying the original accepted turn. `202 Accepted` echoes
the digest only when explicitly supplied. Importing does not itself run inference.

### Standalone client context summary

`client_context_summary_v1` is a distinct option for clients that need a native
summary of a larger local context rather than importing its history. Create a
fresh dedicated single-orchestrator chat with **all** tools disabled, including
client tools, and send an ordinary exact-model ATP v3 message with
`context_summary: true` and `Idempotency-Key`. This is strictly opt-in: false,
null and strings are rejected, and absence is ordinary behavior. The request
is plain, without attachments, context digest, anonymization or dictionary.
One standalone summary is allowed for the fresh chat. No tool execution,
delegation, or server-side compaction is enabled by the marker.

The full request has an 8 MiB hard byte cap. Admission estimates provider input
and output against the exact model's catalog context window, including the
server system prompt; a larger-than-estimated window is never assumed. Use
an explicit supported `max_output_tokens` when a smaller output reserve is
appropriate. `202 Accepted` echoes `context_summary: true` only when explicitly
admitted. The marker is part of the idempotency fingerprint, and an exact
accepted replay does not run inference again. A new summary cannot reuse a
consumed chat even after execution journal retention expires.

Deploy these capabilities with a homogeneous updated gateway, execution and
control plane, running the database migrator **before** the execution plane.
The existing `chat_contexts` table receives four nullable internal columns:
`client_import_digest`, `client_import_api_key_id`, `client_import_consumed_at`,
and `client_summary_consumed_at`; existing contexts have nulls and no public
chat schema or new database grant is introduced. Exact internal preparation
and read-only replay carry the digest, summary marker and output cap only
when present. Older planes cannot safely negotiate these policies; clients
must not treat unknown fields as proof of support.

### Native task extension negotiation

Native clients should send `X-Envai-Extensions: native-tasks-v1` together with contract version 3 on all execution-plane requests, including message writes, capability discovery and every SSE connection, reconnect and replay. Message writes use the extension to select detached background execution; without it, background children retain the legacy parent-bound lifecycle. Explicit delegation endpoints select native job semantics. Every ATP request that passes contract negotiation acknowledges supported extensions in `X-Envai-Extensions`; `Vary` includes that header. Parsing is case-sensitive: comma-separated tokens across repeated header values are trimmed, and only the exact token `native-tasks-v1` enables the extension. Unknown tokens are ignored. Contract 2 never enables it and remains historical-read-only. Missing opt-in adds no error to explicitly native delegation, delivery, task or classification routes. Check the acknowledgment before using native tasks.

Without this opt-in, discovery retains the `turn`, `agent`, and `chat` families and omits native task features and event types. SSE projects `task.*` and `chat.delivery.*` to ignorable `chat.extension` events with empty data and null agent/turn, and removes `requested_model` and `model` from `agent.done`. With the extension, discovery and SSE expose the full native job surface and model diagnostics. Existing background consumers must opt in to receive detached results and client tool requests.

Projection is per connection for both retained replay and live events. The canonical log is unchanged; original sequence numbers and IDs are retained, including placeholders, preserving cursor continuity. Resume using the last received positive sequence. Switching extension mode requires an earlier replay cursor to recover previously projected events. Advance the cursor for unknown events as required by ATP.

`strict_model: true` admission is enforced independently of the extension header. To observe selected and provider-reported model diagnostics, opt in on SSE. Without opt-in the diagnostics remain available in the canonical retained log for a subsequent opted-in replay; they are not silently discarded. No additional capability response fields are introduced for old clients.

Completion HTTP resources retain detached task accounting metadata but expose `terminal_snapshot` only for turn journal records. Use the native task endpoint and events for task outcomes.

### Detached task wiki authority and schema migration

Apply the Laravel migration `2026_10_31_100001_add_detached_task_journal_kind`
before enabling native tasks. Existing journal records remain `execution_kind=turn`;
the one-running-turn constraint still applies to foreground chat turns. Detached
tasks have separate `execution_kind=task` records, claim tokens, fences, leases,
and usage scopes. A parent terminal does not revoke its detached tasks. Wiki tool
calls and filesystem reads use the task actor, including after the parent finishes.
Without an execution journal, a runtime with wiki enabled rejects detached task
execution before calling the child provider.

Cancellation closes the task's authority scope immediately, preventing new wiki
operations and provider invocations, and stops lease renewal. It does not fabricate
a zero-usage terminal: settlement persists the consumed usage, while an expired
uncooperative task is recovered as failed with an uncertain outcome. Recovery never
repeats provider calls. Task journal snapshots contain metadata only and remain
separate from chat turn terminal snapshots. Rollback requires all overlapping task
and turn executions to finish before restoring the original unique index.

### Live client inference relay

When `ENVAI_CLIENT_INFERENCE_RELAY_ENABLED` is unset or `true` (default), v3
`GET /api/v1/atp/v3/capabilities` advertises `client_inference_relay` and
`GET /api/v1/atp/v3/chats/{chat_id}/client-inference-live` accepts a WebSocket
upgrade with normal project `Authorization: Bearer envai_sk_...` and
`X-Envai-Contract-Version: 3`. Set `ENVAI_CLIENT_INFERENCE_RELAY_ENABLED=false`
to disable the relay (`404 not_found`). Browser `Origin` headers are rejected
with `403`, and URL query credentials are rejected with `401`. Use HTTPS for
events and tool outputs and WSS for inference outside local testing.

- **Separate bound socket**: the `client-inference-live` WebSocket is distinct
  from `GET /api/v1/atp/v3/chats/{chat_id}/events` SSE streams. Turn lifecycle
  and output events flow over SSE, while inference requests and responses flow
  over the bound WebSocket.
- **Explicit start and wire frames**: the client starts the turn by sending a
  strict JSON `begin` frame (`type: "begin"`, `mode: "live"`, non-blank
  `message`, `root_source: "chatgpt_plan"`, exact `root_model`, opaque
  `turn_proof` of 32 to 128 characters from `[A-Za-z0-9_-]`, and optional
  `client_tools` allowlist). The gateway checks only length and character set
  without base64url-decoding `turn_proof`; clients are recommended to generate a
  fresh unpadded base64url-encoded 32-byte random value. After admission, the
  gateway replies with `{"type":"accepted","turn_id":"cmpl_..."}` and sends
  `infer` requests; the client returns `delta` and terminal `result`, or typed
  `error`.
- **Orchestration, proof, and credential isolation**: Teams owns the
  conversation, orchestration, server tool dispatch, and event stream. Allowed
  device tools in `client_tools` emit signed `agent.tool.request` events over
  SSE and return results via `POST /api/v1/atp/v3/chats/{chat_id}/tool-output`
  with the originating API key and matching `X-Envai-Turn-Proof`. Do not log
  `turn_proof`; the gateway hashes it with SHA-256 and revokes it when the
  socket closes or the turn ends. Provider credentials and private reasoning
  events stay on the device, while transcripts and returned tool data cross into
  Teams. Disconnecting the WebSocket ends the bound turn without falling back to
  another provider. Native file attachments and detached relay calls are not
  supported. See [Client inference relay](guides/client-inference-relay.md).

## Local-first server operations

Contract 3 with the `native-tasks-v1` extension advertises the
`local_first_operations` feature. A local client that already holds the
conversation may invoke one explicit server operation per request:

```text
POST /api/v1/atp/v3/chats/{chat_id}/local-operations
X-Envai-Contract-Version: 3
X-Envai-Extensions: native-tasks-v1
X-Envai-Turn-Proof: <32..128 char secret from [A-Za-z0-9_-]>
```

Every `POST /local-operations` request requires a single `X-Envai-Turn-Proof` header (`32` to `128` characters from `[A-Za-z0-9_-]`), checked before body decoding or team precheck; missing, duplicate, or malformed headers fail closed with `401 invalid_turn_proof`. On accepted turns (`202 Accepted`), the gateway hashes the proof with SHA-256 without logging and binds the digest to the turn (the bundled edge proxy deletes the header from its access logs without stripping it from the proxied request, and any externally configured proxy in front of the edge MUST redact the same header from its own logs), requiring a matching single `X-Envai-Turn-Proof` header on any resulting `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` during that turn (`409 local_delegation_unavailable` on missing, mismatched, oversized, or ended-turn proof). The JSON body is a strict object (`tool` and `arguments`, plus `expected_source` and `expected_model` required for `delegate_task` and rejected on direct native tools, and optional `member` for native-tool permission gating or matching `arguments.subagent_type` on `delegate_task`) with no other fields;
`arguments` is a strict JSON object (duplicate fields are rejected) bounded by
the gateway body limit (80 KiB) and an explicit arguments bound (64 KiB). Requests without the
`native-tasks-v1` extension answer `422 native_tasks_required`; malformed or
non-whitelisted requests answer `422 invalid_local_operation` (or `422 unknown_agent` for unknown members) before any chat turn is created, so they
have no provider calls and no side effects. Source or model expectation mismatches fail closed with `409 local_operation_conflict`.

The whitelist contains only read-only operations plus foreground delegation:
`wiki_list_categories`, `wiki_get_category_index`, `wiki_search_artifacts`,
`wiki_read_artifact`, `calculator`, `exa_search` restricted to a single
`query` argument, and `delegate_task` in foreground with an exact
`subagent_type` naming a member of the team bound to the chat and an exact
`prompt`. Raw command execution, raw file reads and writes, URL fetching,
background or scheduled delegation, task updates, and writes of any kind are
rejected. Direct tools are gated by the bound orchestrator permissions
(`list`, `read`, `calculator`, `websearch`); delegated children keep the
existing native parent and child permission intersection. Wiki operations require the managed Wiki service.

No model runs for the initiating side of a local operation. The server
admission, target and key reauthorization, and the normal journalled chat turn
lifecycle still apply, but the root is deterministic and one-shot: there is no
root model resolution, provider call, credit hold, chat title call, or
compaction call, and no local model history or streamed tokens are accepted or
sent by this endpoint. The response for an accepted server operation is the
standard `202 {"status": "accepted", "turn_id": ...}`; observe the result on
the ordinary SSE stream (`agent.tool.start`, `agent.tool.complete`,
`agent.text.done`, and the turn terminal events). A project subagent delegated
this way starts fresh with the exact prompt and its exact saved model through
the normal billable child path, including admission, reservation, and
settlement, and its ordinary signed client tools remain available through the
existing broker.

A delegated member configured with `config.smidja_plan_model` is a client
subagent: it never runs on the server. The gateway answers directly with
`200`, after verified chat and team resolution and with no server model call,
no turn, and no transcript, with this content-free descriptor:

```json
{"status": "client_assignment", "agent": "<exact configured member name>", "model": "<exact configured model>"}
```

The client independently verifies its local roster and consent before running
the assignment locally; the descriptor carries no prompt, result, or
subscription authority. A malformed `config.smidja_plan_model` fails closed
with `client_inference_unavailable`.

Retries are not replay-safe: the endpoint carries no idempotency key, and a
repeated request starts a new turn, so clients must not retry a billable
delegation blindly.

### Architectural and trust boundaries

- **Exact delegate expectations (`POST .../local-operations`)**: `delegate_task`
  requests require `expected_source` (`"client"` or `"project"`) and
  `expected_model` (exact configured `config.smidja_plan_model` or `model`) and
  fail closed with `409 local_operation_conflict` when the resolved team member's
  per-agent catalog entry disagrees (`ErrLocalExpectationMismatch`). Direct
  native tools reject `expected_source` and `expected_model` (`422 invalid_local_operation`).
- **Optional `member` for native tools**: native tools accept an optional
  `member` name so direct tool execution is gated against that member's derived
  permissions (`(*turnState).derivePermissions` delegating to
  `subagent.DeriveSubagentPermission`) rather than only the root
  orchestrator's permissions. When `member` is supplied on `delegate_task`, it
  must match `arguments.subagent_type`.
- **Data and credential isolation**: the local PC produces its own provider
  requests, not OAuth or subscription tokens; Teams never receives, stores, or
  brokers OpenAI or ChatGPT Plan tokens, and no real OAuth, staging rollout, or
  deployment activation is claimed. No streamed local inference tokens,
  automatic local execution results, or private local context are sent to Teams.
- **No server shell on client; signed reviewer reads**: client-owned shell
  access is never granted to the server. When a server-side reviewer or project
  subagent needs an approved local file read or git diff, it requests a signed
  `kind: "client"` tool verified against `/.well-known/jwks.json` and receives
  only the user-approved output via `POST /api/v1/atp/v3/chats/{chat_id}/tool-output`.
- **Observability only**: SSE streams and `GET .../local-delegations` expose
  projected events and content-free receipts only, never a server-to-client
  command queue.

## Local-first delegations from a project root

Contract 3 with the `native-tasks-v1` extension advertises the separate
`local_first_delegations` feature. The server
never dials out: the local client opens one authenticated inbound WebSocket
with the existing project bearer token on the exact socket that initiated the
turn:

```text
GET /api/v1/atp/v3/chats/{chat_id}/local-delegations
X-Envai-Contract-Version: 3
X-Envai-Extensions: native-tasks-v1
Authorization: Bearer <project-api-key>
```

The handshake answers `422 native_tasks_required` without the extension,
`426` on the wrong contract version, and rejects browser `Origin` headers and
URL query credentials. The first text frame must be exactly

```json
{"type": "begin", "message": "...", "model": "<optional exact root model>", "turn_proof": "<optional 32..128 char secret from [A-Za-z0-9_-]>", "members": [{"agent": "<exact member name>", "model": "<exact client model>"}]}
```

No other fields are accepted, so no provider credential, OAuth token,
or shell request can ride this socket. `turn_proof` is an optional per-turn
secret (`32` to `128` characters from `[A-Za-z0-9_-]`): when present, the
server hashes it with SHA-256 without logging or returning it, binds the digest
to the active turn, revokes it when the initiating WebSocket closes or the turn
ends, and requires a matching single `X-Envai-Turn-Proof` header on
`POST /api/v1/atp/v3/chats/{chat_id}/tool-output` during that turn (the same
`X-Envai-Turn-Proof` matching rule applies to turns started via
`POST /local-operations`). If `turn_proof` is omitted on `begin`, or if
`X-Envai-Turn-Proof` is missing, oversized (>128 bytes), mismatched, or revoked,
bound `tool-output` calls fail closed with `409 local_delegation_unavailable`.
Both `local-delegations` and `local-operations` bound turns forbid all
background and detached delegation (`run_in_background`, detached delegation, and
`task_id` wake), while ordinary turns remain unaffected. The message is bounded to 128 KiB, at
most 16 members may be declared, and every member must name a subagent of the
team bound to the chat whose configured `config.smidja_plan_model` equals the
declared model exactly; a project (server-run) member, an unknown name, a
duplicate, or a malformed client configuration rejects the `begin` with an
`invalid_request` error frame before any turn starts. An optional root
`model` must validate against the model catalog; when omitted, the configured
strict orchestrator model is used. This is a user-initiated project-model turn
with the normal admission, billing, and retention rules: the root always runs
on the project provider, and a peer, cron, or synthetic delivery can never
start it or attach a delegation socket to it.

After billing and turn admission succeed, the server sends
`{"type": "accepted", "turn_id": "..."}` before any assignment is disclosed.
When the project root delegates in the foreground to a declared client
member, the server reauthorizes the key and chat target, then sends exactly
`{"type": "assign", "id": "ld_<opaque>", "agent": "...", "model": "...", "task": "<delegate prompt>"}`
on the originating socket: no parent history, no provider prompt, and no
tools are included. Assignment ids are opaque and single-use; at most 16
assignments may be pending, the task is bounded to 60000 bytes, and one
assignment waits at most 5 minutes. The client answers only
`{"type": "done", "id": "...", "status": "completed"}` or `"failed"`:
streamed tokens, result text, tool calls, and usage are all rejected, and a
duplicate, mismatched, or revoked acknowledgement fails the assignment
without being accepted as completed. The root receives a fixed server-side
receipt (`completed` or `failed`, never local content) as the foreground tool
result and in the child `agent.text.done`/`agent.done` summary; the local
child records zero token usage and zero cost, so a project is never billed for
local execution or for a missing device. Remote-run project children keep
their existing foreground authorization; signed `kind: "client"` tools keep
their existing authorization and are unaffected; there is no device-side
shell protocol.

Foreign steering (a different API key) and synthetic deliveries are rejected
while such a turn is active, and all background or detached delegation
(including to a project member) and task updates stay unavailable for the
whole turn, so no delegation can outlive the originating socket or dispatch
paid work from a stale team configuration.
Closing the exact initiating socket invalidates future assignments and wakes
pending ones as failed receipts, but it does not cancel the project-owned
turn: history and events are retained and recoverable over the ordinary SSE
stream, and a reconnected or later socket cannot retroactively authorize
assignments for a turn it did not initiate. Server-to-client frames on this
socket are limited to `accepted`, `assign`, and `error` (`invalid_request`,
`invalid_assignment`, `model_unavailable`, `turn_in_progress`,
`billing_denied`, `billing_unavailable`, `unauthorized`, `session_unavailable`,
`cancelled`); client-to-server frames after `begin` are limited to `done`.
