# Agent Team Protocol

Version 2, working draft. This document defines the Agent Team Protocol
(ATP): the transport, envelope, endpoint set, event taxonomy, and state
model for streaming multi agent teams over HTTP. It is a clean room
standard, not an adaptation of any existing provider protocol.

## 1. Overview

The protocol exposes a team of agents as a streaming API. A team is an
orchestrator plus a set of members, all running in one execution environment.
The caller sends messages to a chat and receives a multiplexed event stream
carrying every agent's activity.

A chat is the only execution entity: one chat holds one history and hosts many
turns. There is no separate lifecycle beside the chat. A turn opens when the
gateway accepts a message and ends only when the orchestrator emits its
terminal event.

The event namespace is deliberately neutral (`turn.*`, `agent.*`,
`approval.*`) so the protocol is not tied to Envai and can be adopted by other
implementations.

## 2. Design principles

These invariants hold across the whole protocol.

- **A chat is a conversation.** A chat is a durable entity that accepts many
  messages over time. Turns are the unit of "one user message to one final
  answer", and several turns share the same continuous history.
- **The orchestrator is the sole user facing authority.** Only the
  orchestrator emits approvals and asks the user anything. Subagents escalate
  to the orchestrator, never to the user.
- **Per branch suspension.** A tool or approval suspends only the agent that
  raised it. Sibling agents keep streaming.
- **The event stream is the source of truth.** Every client to server mutation
  that affects the chat is echoed back as an event, so a replayed or forked
  stream is self contained.
- **A single monotonic sequence.** `seq` is the only ordering authority on a
  multiplexed stream. It is monotonic per chat and continuous across turns.
- **Additive and forward compatible.** New event types and fields are ignored
  by clients that do not know them. Breaking changes bump `v`.

## 3. Transport

The canonical transport is Server-Sent Events over HTTP for the event stream,
plus a small set of HTTP endpoints for client to server control. A WebSocket
alias may be provided for latency sensitive clients, but the SSE stream is the
source of truth.

- `GET /api/v1/chats/{chat_id}/events` returns `text/event-stream` with one
  `data:` line per event, JSON encoded.
- A client may attach or reattach with `?after=<seq>` and receive every event
  strictly after that sequence number, so a disconnect never loses state.
  Reconnection is plain replay: there is no restore operation.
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
  "turn_id": "cmpl_01j2x9...",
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
- `id`: unique event identifier within the chat. Used by fork as `event_id`.
- `seq`: monotonic integer, unique per chat and continuous across turns. The
  only ordering authority.
- `ts`: RFC 3339 timestamp.
- `chat_id`: the chat this event belongs to.
- `turn_id`: the active turn, identified by the orchestrator completion id
  (`cmpl_<ulid>`). Null on events that are not part of a turn, for example
  `ping`.
- `agent`: the agent that produced the event. Null for `turn.*` events and
  for `approval.response` (which echoes the user, not an agent).
- `type`: dotted namespace, see section 7.
- `data`: payload specific to the `type`.

## 5. Turn lifecycle

A turn is the unit of work inside a chat: it opens when the gateway accepts a
message and ends only when the orchestrator emits its terminal event.

```
idle ──message accepted──▶ turn active ──turn.completed──▶ idle ──message──▶ ...
     │                          │
     │                     cancel ──▶ turn.cancelled ──▶ idle
     │                     error ────▶ turn.failed ──────▶ idle
     └── at most one active turn per chat
```

- A message arriving while a turn is active is rejected with 409
  `turn_in_progress`; the active turn completes unaffected.
- Subagent completion alone never ends a turn: only the orchestrator's
  terminal event (`turn.completed`, `turn.cancelled` or `turn.failed`) does.
- The turn is identified by the orchestrator completion id (`cmpl_<ulid>`),
  which appears on its events as `turn_id`, so clients correlate activity
  without any extra identifier.
- Cancel and steer apply to the active turn only and never mutate chat
  history.
- There is no TTL expiry and no close: a chat is never closed or expired by
  the gateway, and no turn is automatically deleted. Loop and iteration guards
  (`maxChildIterations`, `loopEscalateAfter`) bound one turn's work and reset
  at every new turn.
- Usage is recorded per turn and aggregated per chat over the chat lifetime.
  Aggregation is informational only: no cumulative budget exists, so a chat is
  never expired, throttled or refused because of its accumulated turns, usage
  or history.
- If the gateway restarts while a turn is active, the stream reports the
  interrupted turn with a terminal event before new messages are accepted.

## 6. Endpoints

All execution endpoints live under `/api/v1/chats/{chat_id}`. The lifecycle
operations of previous versions (open, list, status, restore, close) do not
exist.

```
POST /api/v1/chats/{chat_id}/messages     send a user message (opens a turn)
GET  /api/v1/chats/{chat_id}/events       SSE stream; ?after=<seq> for replay
POST /api/v1/chats/{chat_id}/cancel       stop the active turn
POST /api/v1/chats/{chat_id}/steer        inject guidance mid turn
POST /api/v1/chats/{chat_id}/tool-output  resolve a client tool call (not implemented)
POST /api/v1/chats/{chat_id}/approval     resolve an approval (not implemented)
POST /api/v1/chats/{chat_id}/fork         copy this chat's history into a destination chat
GET  /api/v1/capabilities                event families and features emitted
```

### Send a message

```json
POST /api/v1/chats/{chat_id}/messages
{ "message": "..." }
```

Accepting the message opens a turn: the server emits `turn.started` and starts
the orchestrator loop. If a turn is already active, the server answers 409
`turn_in_progress`.

### Replay events

`GET /api/v1/chats/{chat_id}/events` with optional `?after=<seq>` replays the
chat's event history from that sequence on. Sequence numbers continue across
turns, so the full chat tail is always available.

### Cancel

`POST /api/v1/chats/{chat_id}/cancel` stops the active turn and emits
`turn.cancelled`. The chat stays live; the next message opens a new turn. In
flight subagents are cancelled via context propagation. If no turn is active,
the server answers 409 `no_turn_in_progress`.

### Steer

```json
POST /api/v1/chats/{chat_id}/steer
{ "text": "...", "target_agent_id": "ag_..." }
```

`target_agent_id` is optional; when omitted the guidance targets the
orchestrator. The text is delivered at the next tool boundary. Steer applies
to the active turn only and never mutates chat history.

### Resolve a client tool call

```json
POST /api/v1/chats/{chat_id}/tool-output
{ "call_id": "...", "output": "...", "is_error": false }
```

Resumes only the branch that issued the call. The server echoes
`agent.tool.result`. Not implemented yet: the endpoint answers 409
`not implemented` until the feature ships.

### Resolve an approval

```json
POST /api/v1/chats/{chat_id}/approval
{ "approval_id": "...", "approve": true, "reason": "..." }
```

Resumes the orchestrator, which then relays the decision to the escalating
subagent. The server echoes `approval.response`. Not implemented yet: the
endpoint answers 409 `not implemented` until the feature ships.

### Fork

```json
POST /api/v1/chats/{chat_id}/fork
{ "destination_chat_id": "cht_..." }
```

Copies this chat's history into a destination chat. The client creates the
destination chat first on the control plane
(`POST /api/v1/workspaces/{workspace_id}/chats`), choosing its team there. The
gateway validates that the destination chat exists, belongs to the same
workspace and user, and has no history and no active turn; violations answer
422. After a successful fork the two chats evolve independently.

### Capabilities

Returns the event families and optional features the server emits, so a client
can adapt without hardcoding a version.

## 7. Events

### Turn

- `turn.started`: `{ message, model }`. The user message opens the turn and
  `model` is the orchestrator model resolved for it.
- `turn.completed`: `{ usage, cost, finish_reason, chat_usage, chat_cost }`.
  Terminal.
- `turn.cancelled`: `{ reason, usage }`. Terminal.
- `turn.failed`: `{ code, message }`. Terminal.
- `turn.steered`: `{ text, target_agent_id? }`
- `ping`: `{}`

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
- `agent.tool.request`: `{ call_id, tool_name, args }`
- `agent.tool.result`: `{ call_id, output }`
- `agent.escalate`: `{ escalation_id, agent_id, reason, tool_name, args }`
- `agent.escalation.result`: `{ escalation_id, approve, reason }`
- `agent.artifact`: `{ artifact_id, name, media_type, size }`
- `agent.context.compacting`: `{}`
- `agent.context.compacted`: `{ new_context }`
- `agent.done`: `{ status, summary, usage, duration_ms }`
- `agent.failed`: `{ code, message }`

### Approval

- `approval.request`: `{ approval_id, origin_agent_id, tool_name, args,
  reason, deadline }`
- `approval.response`: `{ approval_id, approve, reason }`
- `approval.expire`: `{ approval_id }`

`approval.request` is emitted only by the orchestrator. `origin_agent_id` is
the orchestrator itself for self initiated approvals, or the escalating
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
`turn.cancelled` all carry it. `turn.completed` and `turn.cancelled` carry the
turn total. On individual events `sprite_ms` reports only the duration of the
single execution and is informational; the authoritative billing values are
the turn totals (`sprite_cpu_ms`, `sprite_ram_gb_ms`), computed from Sprite
uptime times the published rates.

Terminal turn events also carry the chat aggregates:

- `chat_usage`: cumulative usage over all turns of the chat, the sum over the
  chat's completions.
- `chat_cost`: the same sum expressed in dollars.

These aggregates are display only: no cumulative budget is enforced, so a chat
is never expired, throttled or refused because of its accumulated usage.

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

- `server`: executed by the platform
- `client`: executed by the client, which returns the result
- `knowledge`: wiki, skills, and memory read and write
- `code`: ephemeral sandbox execution (Sprite), with its own result fields

Server, knowledge, and code tools use `agent.tool.start`, optional
`agent.tool.delta`, and `agent.tool.complete`. Client tools use
`agent.tool.request` (pause the agent, ask the client) and `agent.tool.result`
(resume with the client output).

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
completes; background mode means parent and child interleave.

## 12. Approval and escalation

Approval is a two hop model. Only the orchestrator talks to the user.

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
  `agent.escalation.result`, resuming or fail closed the subagent.
- An approval that reaches its `deadline` emits `approval.expire` and the
  branch fails closed.

## 13. Context compaction

Compaction keeps long lived chats viable by summarizing pruned history. It is
surfaced as two events so clients can follow the chat's context across turns.

- `agent.context.compacting`: compaction begins.
- `agent.context.compacted`: `{ new_context }`. The summarized context that
  replaces the pruned history.

Compaction never closes or expires the chat; it only reduces the context the
agents work with.

## 14. Fork

Fork copies conversation context from a source chat into a destination chat
(see section 6). There is no lineage field and no second identifier: after the
fork the two chats are independent records that evolve separately.

## 15. Extension and versioning

Three rules keep the protocol evolvable.

1. A client ignores any `type` it does not know.
2. A new field is always optional; fields are never removed or renamed within
   the same `v`.
3. A breaking change increments `v` and the previous `v` stays served for a
   deprecation window.

Version 2 removes the separate lifecycle: the endpoint set, envelope and event
names are all chat based. `GET /api/v1/capabilities` tells a client which
families and features a server emits, so it adapts without guessing.

## 16. Sequence examples

### Simple turn

```
turn.started { message: "...", model: "anthropic/claude-sonnet-4" }
agent.started { role: "orchestrator" }
agent.plan { plan: "..." }
agent.text.delta { delta: "..." }
agent.text.delta { delta: "..." }
agent.text.done { text: "..." }
agent.done { status: "completed", usage: {...} }
turn.completed { usage: {...}, chat_usage: {...}, chat_cost: ... }
```

### A second turn, same chat

The sequence keeps counting across turns, so replay after a disconnect resumes
at the exact event the client last saw.

```
seq 41: ping
seq 42: turn.started { message: "..." }
seq 43: agent.started { role: "orchestrator" }
seq 44: agent.plan { plan: "..." }
seq 45: agent.text.delta { delta: "..." }
seq 46: agent.text.done { text: "..." }
seq 47: agent.done { status: "completed", usage: {...} }
seq 48: turn.completed { usage: {...}, chat_usage: {...} }
```

### Delegation

```
agent.delegated { child_name: "researcher", mode: "foreground", title: "Raccogli traffico", task: "Raccogli i dati di traffico degli ultimi 7 giorni" }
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
agent.tool.request { call_id: "...", tool_name: "lookup_order", kind implied client }
agent.tool.result { call_id: "...", output: "..." }   // echoed from tool-output
```
