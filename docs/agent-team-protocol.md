# Agent Team Protocol

Version 0.1, working draft. This document defines the Agent Team Protocol
(ATP),
protocol: the transport, envelope, endpoint set, event taxonomy, and state
model for streaming multi agent team runs over HTTP. It is a clean room
standard, not an adaptation of any existing provider protocol.

## 1. Overview

The protocol exposes a team of agents as a streaming API. A team is an
orchestrator plus a set of members, all running in one execution environment.
The caller opens a session, sends user inputs, and receives a multiplexed
event stream carrying every agent's activity.

The event namespace is deliberately neutral (`run.*`, `agent.*`,
`approval.*`) so the protocol is not tied to Envai and can be adopted by other
implementations.

## 2. Design principles

These invariants hold across the whole protocol.

- **A run is a conversation.** A run is a long lived session that accepts
  multiple user inputs, not a single request. Turns are the unit of "one user
  message to one final answer".
- **The orchestrator is the sole user facing authority.** Only the
  orchestrator emits approvals and asks the user anything. Subagents escalate
  to the orchestrator, never to the user.
- **Per branch suspension.** A tool or approval suspends only the agent that
  raised it. Sibling agents keep streaming.
- **The event stream is the source of truth.** Every client to server mutation
  that affects the conversation is echoed back as an event, so a replayed or
  forked stream is self contained.
- **A single monotonic sequence.** `seq` is the only ordering authority on a
  multiplexed stream.
- **Additive and forward compatible.** New event types and fields are ignored
  by clients that do not know them. Breaking changes bump `v`.

## 3. Transport

The canonical transport is Server-Sent Events over HTTP for the event stream,
plus a small set of HTTP endpoints for client to server control. A WebSocket
alias may be provided for latency sensitive clients, but the SSE stream is the
source of truth.

- `GET /v1/runs/{run_id}/events` returns `text/event-stream` with one `data:`
  line per event, JSON encoded.
- A client may attach or reattach with `?after=<seq>` and receive every event
  strictly after that sequence number, so a disconnect never loses state.
- A `ping` event is emitted periodically to keep proxies and load balancers
  from closing idle streams.

## 4. Envelope

Every event uses one envelope.

```json
{
  "v": 1,
  "id": "evt_01j2x8...",
  "seq": 42,
  "ts": "2026-08-17T14:00:00Z",
  "run_id": "run_01j2x7...",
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
- `id` — unique event identifier within the run. Used by fork as `event_id`.
- `seq` — monotonic integer, unique across the whole run. The only ordering
  authority.
- `ts` — RFC 3339 timestamp.
- `run_id` — the session this event belongs to.
- `agent` — the agent that produced the event. Null for `run.*` events and for
  `approval.response` (which echoes the user, not an agent).
- `type` — dotted namespace, see section 7.
- `data` — payload specific to the `type`.

## 5. Session lifecycle

A run is a conversation. It moves through these states.

```
active ──input──▶ turn in progress ──turn.completed──▶ idle ──input──▶ ...
   │                    │
   │                cancel ──▶ turn.cancelled ──▶ idle (session alive)
   │
   ├─ close ──▶ closed ──▶ deleted
   └─ TTL (no iteration for X time) ──▶ expired ──▶ deleted
```

Retention: a session lives until the client closes it or X time passes since
the last iteration, then the server deletes it. The server does not retain user
conversation data; persistence of the conversation is the client's
responsibility, and restore (section 14) exists for that purpose.

## 6. Endpoints

```
POST /v1/runs                        open a session
GET  /v1/runs                        list active sessions (workspace_id + chat_id)
GET  /v1/runs/{run_id}               status
GET  /v1/runs/{run_id}/events        SSE stream; ?after=<seq> for replay
POST /v1/runs/{run_id}/input         send a user message (starts a turn)
POST /v1/runs/{run_id}/cancel        stop the current turn
POST /v1/runs/{run_id}/close         stop everything and delete the session
POST /v1/runs/{run_id}/tool-output   resolve a client tool call
POST /v1/runs/{run_id}/approval      resolve an approval
POST /v1/runs/{run_id}/steer         inject guidance mid turn
POST /v1/runs/restore                reopen a session from client held context
POST /v1/runs/fork                   branch a session from a live run or context
GET  /v1/capabilities                event families and features emitted
```

### Open a session

```json
POST /v1/runs
{ "workspace_id": "...", "chat_id": "...", "team_id": "..." }
```

Response: `{ "run_id": "run_..." }`, then `run.started` on the events stream.

### Send input

```json
POST /v1/runs/{run_id}/input
{ "message": "..." }
```

The server emits `run.turn.started` with the message as the turn's input.

### Cancel

Stops the current turn, emits `run.turn.cancelled`. The session stays alive and
idle. In flight subagents are cancelled via context propagation.

### Close

Stops everything and deletes the session. Emits `run.closed` and terminates the
stream.

### Resolve a client tool call

```json
POST /v1/runs/{run_id}/tool-output
{ "call_id": "...", "output": "...", "is_error": false }
```

Resumes only the branch that issued the call. The server echoes
`agent.tool.result`.

### Resolve an approval

```json
POST /v1/runs/{run_id}/approval
{ "approval_id": "...", "approve": true, "reason": "..." }
```

Resumes the orchestrator, which then relays the decision to the escalating
subagent. The server echoes `approval.response`.

### Steer

```json
POST /v1/runs/{run_id}/steer
{ "text": "...", "target_agent_id": "ag_..." }
```

`target_agent_id` is optional; when omitted the guidance targets the
orchestrator. The text is delivered at the next tool boundary.

### Capabilities

Returns the event families and optional features the server emits, so a client
can adapt without hardcoding a version.

## 7. Events

### Session

- `run.started` — `{ workspace_id, team_id, model, forked_from? }`
- `run.closed` — `{}`
- `run.expired` — `{}`
- `run.failed` — `{ code, message }`
- `run.steered` — `{ text, target_agent_id? }`
- `ping` — `{}`

### Turn

- `run.turn.started` — `{ turn_id, input }`. The user message is the turn
  trigger, so there is no separate `run.input` event.
- `run.turn.completed` — `{ turn_id, usage, cost, finish_reason }`
- `run.turn.cancelled` — `{ turn_id, reason, usage }`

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
- `agent.tool.request` — `{ call_id, tool_name, args }`
- `agent.tool.result` — `{ call_id, output }`
- `agent.escalate` — `{ escalation_id, agent_id, reason, tool_name, args }`
- `agent.escalation.result` — `{ escalation_id, approve, reason }`
- `agent.artifact` — `{ artifact_id, name, media_type, size }`
- `agent.context.compacting` — `{}`
- `agent.context.compacted` — `{ new_context }`
- `agent.done` — `{ status, summary, usage, duration_ms }`
- `agent.failed` — `{ code, message }`

### Approval

- `approval.request` — `{ approval_id, origin_agent_id, tool_name, args,
  reason, deadline }`
- `approval.response` — `{ approval_id, approve, reason }`
- `approval.expire` — `{ approval_id }`

`approval.request` is emitted only by the orchestrator. `origin_agent_id` is
the orchestrator itself for self initiated approvals, or the escalating
subagent when the orchestrator escalates on its behalf.

## 8. Usage object

Every `done` and terminal event carries a `usage` object.

```json
{
  "input_tokens": 1234,
  "output_tokens": 567,
  "cost_cents": 42,
  "duration_ms": 8123,
  "sprite_ms": 1500
}
```

`agent.done`, `agent.tool.complete`, `run.turn.completed`, and
`run.turn.cancelled` all carry it. `run.turn.completed` and
`run.turn.cancelled` carry the turn total.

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
- `client` — executed by the client, which returns the result
- `knowledge` — wiki, skills, and memory read and write
- `code` — ephemeral sandbox execution (Sprite), with its own result fields

Server, knowledge, and code tools use `agent.tool.start`, optional
`agent.tool.delta`, and `agent.tool.complete`. Client tools use
`agent.tool.request` (pause the agent, ask the client) and `agent.tool.result`
(resume with the client output).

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

Compaction is surfaced as two events so clients retain exactly what restore
needs.

- `agent.context.compacting` — compaction begins.
- `agent.context.compacted` — `{ new_context }`. The summarized context that
  replaces the pruned history. This is the checkpoint from which a client
  should retain orchestrator output for a later restore.

## 14. Restore and fork

The server does not retain conversation data after a session ends. Restore and
fork let a client reconstruct or branch a session from state it holds.

### Restore

```json
POST /v1/runs/restore
{
  "workspace_id": "...",
  "chat_id": "...",
  "team_id": "...",
  "orchestrator_context": [
    { "kind": "compacted", "content": "<new_context>" },
    { "kind": "assistant", "turn_id": "turn_01", "content": "<output>" },
    { "kind": "assistant", "turn_id": "turn_02", "content": "<output>" }
  ]
}
```

The first element is the compacted context from the last
`agent.context.compacted`. Subsequent elements are the orchestrator's assistant
messages. The server reconstructs the orchestrator's state from this alone;
subagents are not restored because they are ephemeral and their synthesis is
already in the orchestrator output.

### Fork

Fork is a superset of restore with two source shapes.

```json
POST /v1/runs/fork
{
  "workspace_id": "...",
  "chat_id": "...",
  "source": {
    "type": "run_id",
    "run_id": "run_...",
    "event_id": "evt_..."   // optional
  }
}
```

```json
POST /v1/runs/fork
{
  "workspace_id": "...",
  "chat_id": "...",
  "source": {
    "type": "context",
    "orchestrator_context": [ ... ]
  }
}
```

Fork from a live run snapshots the source run's state. With only `run_id`, the
fork starts from the last completed turn. With `event_id`, the fork starts from
that exact event in the source run's history. Fork from `context` behaves like
restore but marks the new run as divergent.

Both shapes return:

```json
{ "run_id": "run_new", "forked_from": "run_old" }
```

`forked_from` also appears on the new session's `run.started`. Fork from
`event_id` requires the source run to still be live, since the server only
retains state for live sessions; dead sessions are restored from client held
context.

## 15. Extension and versioning

Three rules keep the protocol evolvable.

1. A client ignores any `type` it does not know.
2. A new field is always optional; fields are never removed or renamed within
   the same `v`.
3. A breaking change increments `v` and the previous `v` stays served for a
   deprecation window.

`GET /v1/capabilities` tells a client which families and features a server
emits, so it adapts without guessing.

## 16. Sequence examples

### Simple turn

```
run.started
run.turn.started { input: "..." }
agent.started { role: "orchestrator" }
agent.plan { plan: "..." }
agent.text.delta { delta: "..." }
agent.text.delta { delta: "..." }
agent.text.done { text: "..." }
agent.done { status: "completed", usage: {...} }
run.turn.completed { usage: {...} }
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
