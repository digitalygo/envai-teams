---
type: api
priority: high
area: streaming
---

# Chat based execution without runs

## Purpose and context

The run concept is removed from Envai AaaS entirely: public API, Agent Team Protocol, contracts in `packages/contracts/`, Go code in `apps/execution-plane` and documentation under `docs/`. The chat is the only execution entity: one chat holds one history and hosts many turns. No parallel lifecycle concept (run or session) exists beside it. This directive records the commissioning decision taken on 2026-08-24 and supersedes the run model sections (run model, endpoint set, restore, fork, close) of `DRC-envai-aaas-streaming-interface.md`.

Motivation: with a persistent one-to-one mapping between chat and run, exposing both identifiers repeated the same concept twice in the standard. Removing it before any client UI exists keeps the breaking contract change cheap. The chat stays the durable execution entity: the gateway traces every event without content and persists the orchestrator conversation context with content, so the system knows what it did and what it was doing even when the reference container changes or the gateway RAM is cleared, and it rehydrates on demand in a distributed deployment.

Ownership authority: [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) prevails. A chat belongs to the project of its workspace. Chat state is shared by every authorized key of that project and is never owned by the first user, the first key, or the first subscriber.

## Actors and roles

- **Client**: a project API key holder that works on the workspace and chat resources of its project (resources managed on the control plane by authorized project members), sends messages to a chat, consumes the chat event stream, steers or cancels the active turn, restores a chat from client held context, and forks a chat by creating the destination chat first.
- **Execution plane gateway**: resolves the team from `chat.team_id`, keys the active turn and the event sequence by `chat_id`, multiplexes orchestrator and subagent events, writes the event trace and the conversation context, and writes completion metadata.
- **Orchestrator**: sole user facing authority. Its `completed` event terminates the current turn.
- **Subagent**: unchanged. Delegation through `delegate_task` keeps depth, permissions, model cascade and foreground/background semantics defined in `DRC-envai-aaas-team-orchestration.md`.

## Implementation requirements

### Single execution entity

- Every public endpoint, contract field, schema, event envelope field, Go identifier and documentation section named after run or session is removed. The words run and session must not survive as conversation lifecycle concepts in route segments, JSON fields, event names, Go package names or Go type names.
- The Go package `apps/execution-plane/internal/run` is dissolved. Its responsibilities (turn management, event buffering, workspace filesystem binding) move into chat-scoped components; concrete naming is left to the implementer. Tests move with the code.
- Restore is the client driven rehydration path: `POST /api/v1/chats/{chat_id}/restore` takes the `orchestrator_context` in the body and rebuilds the orchestrator from it. The gateway also hydrates automatically from its own persisted context when the chat is reloaded.

### Persistence layers

Three durable layers per chat, all owned by control plane migrations under `apps/control-plane`. `completions` stays as it is: one metadata row per turn with no content.

#### Event trace

- Every event of every chat is appended to a durable trace log without its content. The trace stores the envelope (`chat_id`, `seq`, `turn_id`, `type`, `ts`, `agent`) plus a metadata only payload: usage, cost, finish reason, error code, call id, tool name, tool kind, status, duration. Content bearing fields (text, delta, input, output, result, arguments, plan, summary) are never written to the trace.
- The trace is the audit trail of what the system did: it answers what happened, when, by which agent and at what cost, never what was said. It is append only and never rewritten.

#### Conversation context

- The gateway persists the orchestrator conversation context with content: user messages, orchestrator messages, orchestrator tool calls and their results, delegated tasks, and subagent results (foreground tool results and background synthetic summaries). This is the message history the orchestrator works from and the hydration source.
- The context is persisted incrementally as it grows, one record per chat holding the current context: the last compact plus the messages emitted after it.
- On compaction the persisted context is replaced by the compacted context: the new durable state is the compact plus the messages emitted after it, never the full history. This keeps the persisted context bounded without dropping the summary of what the agents did.

#### Compaction trigger

- Compaction triggers on total context size, never on message count, byte size or any other proxy: when the tokens of the orchestrator prompt (system prompt plus history plus tool definitions) reach a configurable percentage of the resolved model context window, default 80 percent. Token usage comes from the provider reported prompt tokens of the last completion and falls back to an estimate for messages not yet sent; the threshold is configurable globally or per workspace.
- On trigger the gateway emits `agent.context.compacting`, produces the compacted context, emits `agent.context.compacted` carrying the new context, and replaces the persisted context with the compact plus the messages after the compact point. Hard truncation of history remains only as a safety backstop when compaction has not run yet.

### Hydration

- The orchestrator is hydrated from the persisted conversation context whenever the gateway loads a chat: after the idle eviction, after a container change or a RAM clear, or on the next message following a restart.
- Restore is the client driven path: `POST /api/v1/chats/{chat_id}/restore` takes the `orchestrator_context` in the body, the compacted context first followed by orchestrator assistant messages, and rebuilds the orchestrator from it. A restore overwrites the persisted context of the destination chat.

### Retention and eviction

- A chat's runtime state (the in memory object, its subscribers and its loaded history) is evicted after 24 hours since the last recorded non ping event. Ping heartbeats never reset this window.
- The trace and the persisted context are not deleted on eviction: eviction frees memory only. The chat is hydrated again from the persisted context when the client reconnects or sends the next message.
- Durable pruning is control plane work: dedicated Laravel queued jobs on a cron schedule prune the event trace and the conversation context past the configured retention windows. The gateway never deletes persisted rows.
- No cumulative per chat budget exists: a chat is never expired, throttled or refused because of its accumulated turns, usage or history. Usage per chat is display only, aggregated over its completions.

### Endpoint mapping

The paths below record the historical unversioned replacement. Canonical execution routes live under `/api/v1/atp/v3/chats/{chat_id}/*` with `X-Envai-Contract-Version: 3`, unversioned mutation paths answer `426`, and no `/v1` alias exists.

| Removed operation | Replacement |
| --- | --- |
| `POST /api/v1/runs` | `POST /api/v1/chats/{chat_id}/messages`; accepting a message implicitly opens a turn |
| `GET /api/v1/runs` | dropped; chat listings remain a control plane concern |
| `POST /api/v1/runs/restore` | `POST /api/v1/chats/{chat_id}/restore` with the `orchestrator_context` in the body |
| `POST /api/v1/runs/fork` | `POST /api/v1/chats/{chat_id}/fork` with `destination_chat_id` |
| `GET /api/v1/runs/{run_id}` | dropped; chat state is observable through its event stream |
| `GET /api/v1/runs/{run_id}/events` | `GET /api/v1/chats/{chat_id}/events`, same SSE semantics and `?after=<seq>` replay |
| `POST /api/v1/runs/{run_id}/input` | folded into `POST /api/v1/chats/{chat_id}/messages`; use steer to redirect a live turn |
| `POST /api/v1/runs/{run_id}/cancel` | `POST /api/v1/chats/{chat_id}/cancel`, cancels the active turn |
| `POST /api/v1/runs/{run_id}/close` | dropped; a chat is never closed by the gateway, archival stays control plane CRUD |
| `POST /api/v1/runs/{run_id}/tool-output` | `POST /api/v1/chats/{chat_id}/tool-output` |
| `POST /api/v1/runs/{run_id}/approval` | `POST /api/v1/chats/{chat_id}/approval` |
| `POST /api/v1/runs/{run_id}/steer` | `POST /api/v1/chats/{chat_id}/steer` |

Request bodies lose the routing identifiers (`workspace_id`, `chat_id`) which move to the path. The edge router (`infra/edge/Caddyfile`) must send `/api/v1/chats/*` to the gateway while `/api/v1/workspaces/*/chats` keeps reaching the control plane for CRUD.

### Project scope, attribution, and deletion

- Go authorizes every request against the project of the key, the workspace, and the chat before using any cached chat object. A chat runtime object stores project, workspace, and chat, never a user or a single key.
- Each accepted message captures `(project_id, api_key_id)` as immutable provenance of that turn before any paid call. Successive turns on the same chat may carry different keys without splitting the history. Subscribers and the keys that cancel, steer, or resolve tool output never become the payer, and their action key is recorded separately.
- The same provenance is written to the turn journal, completions, usage scopes, the event trace, terminal snapshots, and the Redis spool. Subagent and background turns inherit it.
- Deleting a chat, workspace, project, or company cuts access at once and then removes `chat_contexts` content and every other conversation content through a bounded, durable, idempotent Laravel cleanup. Event trace rows, completions, and usage stay as content-free metadata. The gateway never deletes persisted rows and evicts runtime state on the access cut.

### Turn model

- At most one active turn per chat. A message arriving while a turn is active is rejected with 409 `turn_in_progress`.
- A turn opens when the gateway accepts a message and starts the orchestrator loop. It ends only when the orchestrator emits its final `completed` event. Subagent completion alone never ends a turn.
- The turn is identified by the orchestrator completion id (`cmpl_<ulid>`). Events belonging to the turn carry this identifier so clients correlate activity without any run id.
- Cancel and steer apply to the active turn only and never mutate chat history.
- Loop and iteration guards (hard iteration cap on subagent loops, repetitive-loop escalation) bound one turn's work and reset at every new turn. Usage is recorded per turn and aggregated over the chat lifetime, so clients can read both the cost of each exchange and the conversation total. Context reduction keeps long lived conversations viable.
- If the gateway restarts while a turn is active, the stream reports the interrupted turn with a terminal event before new messages are accepted. On the next connection the chat is hydrated from the persisted context.

### Event sequencing

- Sequence numbers are monotonic per `chat_id` and continuous across turns: replay with `?after=<seq>` returns the full chat tail regardless of how many turns have passed.
- The event trace carries the same sequence, so the live stream and the durable trace stay aligned; the conversation context remains the hydration source.

### Fork

- Fork copies conversation context from a source chat into a destination chat. The client creates the destination chat first through the control plane (`POST /api/v1/workspaces/{workspace_id}/chats`), choosing the team there, then calls fork referencing it by `destination_chat_id`.
- The gateway validates that the destination chat exists, belongs to the same workspace and project, and has no history and no active turn. Violations answer 422.
- After a successful fork, sending the first message to the destination chat starts execution from the copied history of the source chat at the fork point. The two chats evolve independently afterwards.

### Contracts and documentation

- `packages/contracts/openapi.yaml` and `packages/contracts/events.json` describe only chat based operations. Envelope and schema fields rename `run_id` to `chat_id` and add the turn completion id where correlation is needed. The OpenAPI major version bumps because the endpoint set breaks.
- `docs/agent-team-protocol.md` is rewritten around chat and turn vocabulary.
- `docs/envai-aaas-progetto.md`, `docs/envai-aaas-infra.md`, `docs/envai-aaas-orchestrazione.md` and `docs/envai-aaas-subagent-lab.md` lose every run and session lifecycle reference.

## Inputs & Outputs

Inputs:

- Message: the user input payload previously sent to run open or input, minus the routing identifiers moved to the path.
- Restore: `orchestrator_context` in the body, the compacted context first followed by orchestrator assistant messages.
- Fork: `destination_chat_id` referencing a freshly created chat.
- Steer, cancel, tool output, approval: unchanged payloads, addressed to the chat.

Outputs:

- SSE event stream with the existing envelope shape, renamed identifiers and the turn completion id.
- Durable event trace per chat: every event, metadata only, append only.
- Durable conversation context per chat: orchestrator messages with content, compacted on trigger.
- Errors: 401 unauthenticated, 404 unknown chat or chat outside the caller's project, 409 `turn_in_progress`, 422 validation including invalid fork destination.

## Reference schema

Proposed tables owned by control plane migrations; naming and column details may be refined during implementation.

```sql
create table chat_events (
    id uuid primary key,
    chat_id uuid not null references chats (id),
    workspace_id uuid not null,
    seq bigint not null,
    turn_id text,
    type text not null,
    ts timestamptz not null,
    agent jsonb,
    data jsonb not null default '{}',
    unique (chat_id, seq)
);
create index chat_events_chat_idx on chat_events (chat_id);

create table chat_contexts (
    chat_id uuid primary key references chats (id),
    workspace_id uuid not null,
    context jsonb not null,
    compact_at_seq bigint,
    updated_at timestamptz not null default now()
);
```

`chat_events.data` carries metadata only fields; `chat_contexts.context` holds the compacted context plus the messages after the compact point and is replaced on compaction.

## Edge / Failure Cases

- Message or fork while a turn is active: 409, the active turn completes unaffected.
- Unknown chat id or chat outside the caller's project: 404, fail closed with existence not leaked.
- Fork destination missing, in another workspace, already carrying history, or holding an active turn: 422.
- Two concurrent forks into the same destination chat: the first wins, the second observes non-empty history and answers 422.
- Gateway restart during a turn: terminal interruption event is emitted before new messages are accepted, and the chat is hydrated from the persisted context on the next connection.
- Gateway restart after the idle window: the runtime state is gone but the persisted context remains, so the chat hydrates and continues as if never evicted.
- Trace or context write failure: the turn continues, the failure is logged and surfaced through observability; a lost trace entry degrades audit, a lost context entry degrades the next hydration and must be retried.

## Constraints / Non-goals

- `completions` remains metadata only with no content; the trace adds an event level audit trail without content, and the context is the only durable place holding conversation content.
- `delegate_task` semantics, depth, permissions and billing are untouched.
- The Fly.io Sprite code sandbox keeps its own internal session type; the naming ban targets the conversation lifecycle concept only.

## Acceptance Criteria

- [ ] `grep -ri "run_id\|/api/v1/runs"` across `packages/contracts/`, `docs/` and `apps/execution-plane` returns no matches.
- [ ] Every kept operation of the old run endpoint set is reachable under `/api/v1/chats/{chat_id}`, and close and standalone list are gone.
- [ ] A second message during an active turn answers 409 and the active turn completes unaffected.
- [ ] Event sequence numbers continue monotonically across consecutive turns of the same chat.
- [ ] Every event is traced durably without its content bearing fields; the conversation context is persisted incrementally with content.
- [ ] Compaction triggers on total orchestrator context tokens at the configured threshold of the model context window, emits `agent.context.compacting` and `agent.context.compacted`, and replaces the persisted context with the compact plus post compact messages.
- [ ] Restore rebuilds the orchestrator from the `orchestrator_context` in the body; reconnection hydrates the orchestrator from the persisted context after eviction, container change or RAM clear.
- [ ] A chat is evicted after 24 hours since its last non ping event; ping heartbeats do not reset the window.
- [ ] Fork into a fresh chat replays the source history and the two chats diverge independently afterwards.
- [ ] `make test-go` passes with no run named package, type or function remaining.
