# Agent Team Protocol

Version 0.2, working draft. This document revision defines wire envelope version
`v: 2` of the Agent Team Protocol (ATP): the transport, envelope, endpoint set,
event taxonomy, and state model for streaming multi-agent team execution over
HTTP. It is a clean-room standard, not an adaptation of any existing provider
protocol.

## 1. Overview

The protocol exposes a team of agents as a streaming API. A team is an
orchestrator plus a set of members, all running in one execution environment.
The caller sends messages to a chat and receives a multiplexed event stream
carrying every agent's activity.

The event namespace is deliberately neutral (`turn.*`, `agent.*`,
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
  cancel, steer and client-tool resolutions are reflected as events. Restore
  and fork are HTTP-only context mutations in the current contract and emit no
  dedicated event. Long-term recovery depends on persisted context because
  replay retention is bounded.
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

- `GET /api/v1/chats/{chat_id}/events` returns `text/event-stream` with one `data:`
  line per event, JSON-encoded.
- A client may attach or reattach with `?after=<seq>` and receive retained events
  strictly after that sequence number. Clients must detect sequence gaps because
  an implementation may bound replay retention or drop live fan-out under
  backpressure.
- A `ping` event is emitted periodically to keep proxies and load balancers
  from closing idle streams.

## 4. Envelope

Every event uses one envelope.

```json
{
  "v": 2,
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

- `v` — protocol version. Clients must check it against the version they
  implement.
- `id` — unique event identifier within the chat, useful for diagnostics and
  deduplication alongside `seq`.
- `seq` — positive monotonic integer, unique across the chat and continuous
  across turns. The ordering authority for replayable events. Wire-only `ping`
  uses zero and is excluded from replay ordering.
- `ts` — RFC 3339 timestamp.
- `chat_id` — the chat this event belongs to.
- `turn_id` — the orchestrator completion id of the turn; null for `ping`.
- `agent` — the agent that produced the event. Null for `turn.*` events, `ping`,
  and `approval.response` (which echoes the user, not an agent).
- `type` — dotted namespace, see section 7.
- `data` — payload specific to the `type`.

## 5. Chat and turn lifecycle

A chat is a persistent conversation entity owned by the control plane. The
execution plane accepts messages on it and streams agent activity.

```
chat created (control plane) ──message──▶ turn in progress ──turn.completed──▶ idle ──message──▶ ...
                                       │
                                   cancel ──▶ turn.cancelled ──▶ idle
```

- At most one active turn per chat. A message arriving while a turn is active
  is rejected with `409 turn_in_progress`.
- A turn opens when the gateway accepts a message and starts the orchestrator
  loop. It ends when the gateway emits exactly one terminal event after the
  orchestrator reaches its final state: `turn.completed`, `turn.cancelled`, or
  `turn.failed`.
- The turn is identified by the orchestrator completion id (`cmpl_<ulid>`).
  Events belonging to the turn carry this identifier so clients correlate
  activity.
- Cancel and steer apply to the active turn only and never mutate chat history.
- Loop and iteration guards bound one turn's work and reset at every new turn.
  Usage is recorded per turn and aggregated over the chat lifetime
  (informational only; no cumulative budget).
- A chat is never closed by the gateway. Archival and deletion are control-plane
  concerns. Chat runtime state is evicted after 24 hours of inactivity (no
  non-ping events). The gateway attempts asynchronous best-effort context
  persistence and can hydrate later when that context is present and readable.
  Write failures do not fail the turn; load/JSON failures degrade to empty
  history, and persisted entries do not retain full prior tool-call fidelity.
- A graceful shutdown can emit a terminal event for turns still resident in
  memory. A crash or restart does not rehydrate active-turn state and therefore
  cannot guarantee an interrupted terminal event.

## 6. Endpoints

```
POST /api/v1/chats/{chat_id}/messages        send a message (starts a turn)
GET  /api/v1/chats/{chat_id}/events          SSE stream; ?after=<seq> for replay
POST /api/v1/chats/{chat_id}/cancel          stop the active turn
POST /api/v1/chats/{chat_id}/restore         rehydrate from client-held context (after eviction)
POST /api/v1/chats/{chat_id}/tool-output     resolve a client tool call
POST /api/v1/chats/{chat_id}/approval        resolve an approval
POST /api/v1/chats/{chat_id}/steer           record guidance for the active turn
POST /api/v1/chats/{chat_id}/fork            branch conversation into a destination chat
GET  /api/v1/capabilities                    advertised protocol metadata
```

### Send a message

```json
POST /api/v1/chats/{chat_id}/messages
{ "message": "..." }
```

The server emits `turn.started` with the message as the turn's input.
Rejected with `409` when a turn is already in progress.

### Stream events

`GET /api/v1/chats/{chat_id}/events` returns the chat event stream. Replay with
`?after=<seq>` to receive retained events strictly after that sequence number.
A client detects any missing sequence and must not silently accept a partial
history. In the current Envai implementation retention is an in-memory window
of 10,000 events; eviction or restart discards it and resets `seq` to 1 without
an epoch or cursor-expired signal. Resume across those boundaries is therefore
not guaranteed by this snapshot.

### Cancel

Stops the active turn, emits `turn.cancelled`. The chat stays idle; new
messages are accepted. In-flight subagents are cancelled via context
propagation.

### Resolve a client tool call

```json
POST /api/v1/chats/{chat_id}/tool-output
{ "call_id": "...", "output": "...", "is_error": false }
```

Resumes only the branch that issued the call. The server echoes
`agent.tool.result`. Resolution is single-use by `call_id` while the turn stays
active: duplicate submissions return `409`. The broker and tombstones are
discarded at the terminal event, after which the same `call_id` returns `404`.
This is not transparent HTTP idempotency and does not reveal the original
outcome after an ambiguous response.

Every `agent.tool.request` carries an EdDSA signature so the client can verify
the request originated from the execution plane before executing. The signature
covers the exact UTF-8 bytes `call_id + "\n" + tool_name + "\n" +
canonical_json(args)`, where only `args` is canonicalized per RFC 8785. It is
signed with the same Ed25519 key family that signs API key JWTs and verified
with the public key from `/.well-known/jwks.json`.

### Resolve an approval

```json
POST /api/v1/chats/{chat_id}/approval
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
POST /api/v1/chats/{chat_id}/steer
{ "text": "...", "target_agent_id": "ag_..." }
```

`target_agent_id` is optional; when omitted the guidance targets the
orchestrator. ATP intends delivery at the next tool boundary. The Envai `alpha`
implementation only validates the active turn and emits `turn.steered`; it does
not inject the text into the running LLM loop, so clients must not present the
event as proof that execution changed.

### Restore

```json
POST /api/v1/chats/{chat_id}/restore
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

### Fork

```json
POST /api/v1/chats/{chat_id}/fork
{ "destination_chat_id": "cht_..." }
```

Copies conversation context from the source chat into the destination chat.
The client creates the destination chat first through the control plane
(`POST /api/v1/workspaces/{workspace_id}/chats`), choosing the team there. The
gateway validates that the destination chat exists, belongs to the same
workspace and user, and has no history and no active turn. The source must also
be idle; an active source turn answers `409`, while destination validation
violations answer `422`.

After a successful fork, sending the first message to the destination chat
starts execution from the copied history of the source chat at the fork point.
The two chats evolve independently afterwards.

### Capabilities

Returns protocol metadata and positive feature discovery. The current Envai
`alpha` response is not an exhaustive parser allowlist: `event_types` advertises
approval events although approval resolution is unavailable, omits some valid
schema events, and `families` contains only `turn` and `agent`. Clients must use
`features` to enable optional behavior, continue parsing additive schema events,
and never infer approval support from event names alone.

## 7. Events

### Chat and turn

- `turn.started` — `{ turn_id, input }`. The user message is the turn trigger.
- `turn.completed` — `{ turn_id, usage, cost, chat_usage, chat_cost, finish_reason }`
- `turn.cancelled` — `{ turn_id, reason, usage, cost, chat_usage, chat_cost }`
- `turn.failed` — `{ turn_id, code, message, usage, cost, chat_usage, chat_cost }`
- `turn.steered` — `{ turn_id, text, target_agent_id? }`
- `ping` — `{}`

`events.json` normatively requires complete `Usage` objects. The current Envai
`alpha` runtime can emit `chat_usage` without `duration_ms` and an interrupted
`turn.failed` with an empty `usage`; those are implementation defects and do
not validate against the schema. Clients should surface the raw envelope as a
protocol violation rather than fabricate missing usage values.

### Agent

- `agent.started` — `{ name, role, model, parent_id }`
- `agent.plan` — `{ plan }`
- `agent.text.delta` — `{ delta }`
- `agent.text.done` — `{ text }`
- `agent.reasoning.delta` — `{ delta }`
- `agent.reasoning.done` — `{ text }`
- `agent.delegated` — `{ child_instance_id, child_name, mode, title, task }`
- `agent.tool.start` — `{ call_id, tool_name, kind, args }`
- `agent.tool.delta` — `{ call_id, delta }`
- `agent.tool.complete` — `{ call_id, result, is_error, usage }`
- `agent.tool.request` — `{ call_id, tool_name, kind, args, signature }`
- `agent.tool.result` — `{ call_id, output, is_error }`
- `agent.escalate` — `{ escalation_id, agent_id, reason, tool_name, args }`
- `agent.escalation.result` — `{ escalation_id, approve, reason }`
- `agent.artifact` — `{ artifact_id, name, path, media_type, size }`
- `agent.context.compacting` — `{}`
- `agent.context.compacted` — `{ new_context }`
- `agent.done` — `{ status, summary, usage, duration_ms }`
- `agent.failed` — `{ code, message }`

`agent.artifact` carries a workspace-relative `path` next to the artifact id,
name, media type, and size. The event is emitted by the `generate_image` tool
once per generated image, and by `register_artifact` for artifacts an agent
creates itself.

### Approval

- `approval.request` — `{ approval_id, origin_agent_id, tool_name, args,
  reason, deadline }`
- `approval.response` — `{ approval_id, approve, reason }`
- `approval.expire` — `{ approval_id }`

`approval.request` is emitted only by the orchestrator. `origin_agent_id` is
the orchestrator itself for self-initiated approvals, or the escalating
subagent when the orchestrator escalates on its behalf.

## 8. Usage object

Every `done` and terminal event carries a `usage` object.

```json
{
  "input_tokens": 1234,
  "output_tokens": 567,
  "cost_usd": 0.42,
  "duration_ms": 8123,
  "sprite_ms": 1500
}
```

`agent.done`, `agent.tool.complete`, `turn.completed`, and
`turn.cancelled` all carry it. `turn.completed` and
`turn.cancelled` carry the turn total.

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
`instance_id`.

## 10. Tool model

All tool activity uses one event family, `agent.tool.*`, with a `kind`
discriminator.

```
kind ∈ { server, client, knowledge, code }
```

- `server` — executed by the platform
- `client` — executed by the client, which returns the result. Signed with
  EdDSA so the client verifies the request before executing.
- `knowledge` — wiki, skills, and memory read and write
- `code` — ephemeral sandbox execution (Sprite), with its own result fields

Server, knowledge, and code tools use `agent.tool.start`, optional
`agent.tool.delta`, and `agent.tool.complete`. Client tools use
`agent.tool.request` (pause the agent, ask the client) and `agent.tool.result`
(resume with the client output).

`generate_image` is a `server` tool with an asynchronous completion model:
the call submits the generation to the control-plane image API with a webhook
callback, then the agent branch suspends (per-branch, non-blocking for the
stream) until the gateway receives the provider webhook, or the configured
timeout fires and the gateway performs one final authenticated status check.
The result carries the generation id and the `/artifact` paths of the stored
images, each also announced with an `agent.artifact` event.

`register_artifact` is a `server` tool available to every agent without a
permission gate. It takes a required `path` referencing an existing file under
`/artifact`, plus an optional `name` (defaults to the file basename) and an
optional `media_type` (defaults to a type derived from the extension). The tool
verifies that the file exists, emits one `agent.artifact` event with the
workspace-relative path, and returns the artifact descriptor. Agents should
call it after writing a durable artifact under `/artifact`.

### Client tool signature

Every `agent.tool.request` with `kind: "client"` carries a `signature` block:

```json
{
  "call_id": "tc_01j5...",
  "tool_name": "send_email",
  "kind": "client",
  "args": { "to": "user@example.com", "body": "..." },
  "signature": {
    "alg": "EdDSA",
    "kid": "sig_01j5...",
    "sig": "base64url_no_padding..."
  }
}
```

The canonical payload for verification is:

```
call_id + "\n" + tool_name + "\n" + canonical_json(args)
```

Where `canonical_json` follows RFC 8785 (sorted keys, no whitespace outside
strings). The client verifies with the public key from
`/.well-known/jwks.json`, matching `signature.kid`.

### Client tool registration and permissions

Client tools are **workspace-scoped resources** registered by the caller on the
control plane (`POST /api/v1/workspaces/{workspace_id}/tools`). A tool carries a
name, JSON Schema parameters, description, and an optional timeout (default
120s). Once registered, the tool is assigned to agents through
`agent_definition.external_tools_enabled`, an array of `AgentTool` objects.
Each object requires at least `{ "name": "<tool_name>" }`; it is not a flat
array of strings.

An agent sees a client tool only when:

1. An object in `agent_definition.external_tools_enabled` has the tool name, and
2. The tool is registered on the workspace.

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

- `agent.delegated` — `{ child_instance_id, child_name, mode, title, task }`.
  `mode` is `foreground` or `background`; `title` is the short task title and
  `task` is the full prompt sent to the child.
- `agent.started` — the child begins streaming its own full lifecycle.

The child streams with the same `agent.*` events as the orchestrator. Foreground
mode means the parent emits no further events of its own until the child
completes; background mode means parent and child interleave.

## 12. Approval and escalation

Approval is a two-hop model. Only the orchestrator talks to the user.

```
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

## 13. Context compaction

Compaction is surfaced as two events so clients retain exactly what fork needs.

- `agent.context.compacting` — compaction begins.
- `agent.context.compacted` — `{ new_context }`. The summarized context that
  replaces the pruned history. This is the checkpoint from which a client
  should retain orchestrator output for a later restore or fork.

## 14. Restore

Restore rehydrates the in-memory state of a chat evicted after 24h inactivity
from context the client retained. Persistence is asynchronous best-effort, so
the accepted response is not a durability acknowledgement. Automatic hydration
on reconnection uses stored context only when it is present and readable;
load/JSON failures degrade to empty history and prior tool-call fidelity is not
fully preserved.

```json
POST /api/v1/chats/{chat_id}/restore
{
  "orchestrator_context": [
    { "kind": "compacted", "content": "<compacted_context>" },
    { "kind": "assistant", "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz", "content": "<output>" }
  ]
}
```

The first element is the compacted context from the last
`agent.context.compacted`. Subsequent elements are the orchestrator's assistant
messages. Subagents are not restored — they are ephemeral and their synthesis
is already in the orchestrator output. After restore, the next message starts
a turn from the reconstructed orchestrator state.

## 15. Fork

Fork copies conversation history from a source chat into a freshly created
destination chat. The client creates the destination chat first through the
control plane, then calls fork on the source chat.

```json
POST /api/v1/chats/{chat_id}/fork
{ "destination_chat_id": "cht_..." }
```

The gateway validates:
- The destination chat exists, belongs to the same workspace and user.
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

`GET /api/v1/capabilities` tells a client which families and features a server
emits, so it adapts without guessing.

## 17. Sequence examples

### Simple turn

```
turn.started { input: "..." }
agent.started { role: "orchestrator" }
agent.plan { plan: "..." }
agent.text.delta { delta: "..." }
agent.text.delta { delta: "..." }
agent.text.done { text: "..." }
agent.done { status: "completed", usage: {...} }
turn.completed { usage: {...} }
```

### Delegation

```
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

```
agent.escalate { agent_id: "ag_researcher", reason: "write to wiki" }
approval.request { origin_agent_id: "ag_researcher", tool_name: "write_wiki" }
approval.response { approve: true }              // echoed from the endpoint
agent.escalation.result { approve: true }
agent.tool.start { tool_name: "write_wiki", kind: "knowledge" }
agent.tool.complete { result: "...", usage: {...} }
```

### Client tool

```
agent.tool.request { call_id: "...", tool_name: "lookup_order", kind: "client", signature: {...} }
agent.tool.result { call_id: "...", output: "..." }   // echoed from tool-output
```

### Fork

```
POST /api/v1/chats/cht_src/fork { "destination_chat_id": "cht_dst" }
→ 200 OK

POST /api/v1/chats/cht_dst/messages { "message": "continue from here" }
turn.started { input: "continue from here" }
agent.started { role: "orchestrator" }
...
```
