---
type: api
priority: high
area: streaming
---

# Chat based execution without runs

## Purpose and context

The run concept is removed from Envai AaaS entirely: public API, Agent Team Protocol, contracts in `packages/contracts/`, Go code in `apps/execution-plane` and documentation under `docs/`. The chat is the only execution entity: one chat holds one history and hosts many turns. No parallel lifecycle concept (run or session) exists beside it. This directive records the commissioning decision taken on 2026-08-24 and supersedes the run model sections (run model, endpoint set, restore, fork, close) of `DRC-envai-aaas-streaming-interface.md`.

Motivation: with a persistent one-to-one mapping between chat and run, exposing both identifiers repeated the same concept twice in the standard. Removing it before any client UI exists keeps the breaking contract change cheap. No control plane schema change is required: `completions` is already scoped by `workspace_id` and `chat_id` and carries no run column, and chat resources stay owned by Laravel.

## Actors and roles

- **Client**: owns workspace and chat resources on the control plane, sends messages to a chat, consumes the chat event stream, steers or cancels the active turn, and forks a chat by creating the destination chat first.
- **Execution plane gateway**: resolves the team from `chat.team_id`, keys the active turn and the event sequence by `chat_id`, multiplexes orchestrator and subagent events, and writes completion metadata.
- **Orchestrator**: sole user facing authority. Its `completed` event terminates the current turn.
- **Subagent**: unchanged. Delegation through `delegate_task` keeps depth, permissions, model cascade and foreground/background semantics defined in `DRC-envai-aaas-team-orchestration.md`.

## Implementation requirements

### Single execution entity

- Every public endpoint, contract field, schema, event envelope field, Go identifier and documentation section named after run or session is removed. The words run and session must not survive as conversation lifecycle concepts in route segments, JSON fields, event names, Go package names or Go type names.
- The Go package `apps/execution-plane/internal/run` is dissolved. Its responsibilities (turn management, event buffering, workspace filesystem binding) move into chat-scoped components; concrete naming is left to the implementer. Tests move with the code.
- Restore disappears as an operation: reconnecting to a conversation is plain replay through the chat event stream.

### Endpoint mapping

| Removed operation | Replacement |
|---|---|
| `POST /api/v1/runs` | `POST /api/v1/chats/{chat_id}/messages`; accepting a message implicitly opens a turn |
| `GET /api/v1/runs` | dropped; chat listings remain a control plane concern |
| `POST /api/v1/runs/restore` | dropped; reconnection is `GET /api/v1/chats/{chat_id}/events?after=<seq>` |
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

### Turn model

- At most one active turn per chat. A message arriving while a turn is active is rejected with 409 `turn_in_progress`.
- A turn opens when the gateway accepts a message and starts the orchestrator loop. It ends only when the orchestrator emits its final `completed` event. Subagent completion alone never ends a turn.
- The turn is identified by the orchestrator completion id (`cmpl_<ulid>`). Events belonging to the turn carry this identifier so clients correlate activity without any run id.
- Cancel and steer apply to the active turn only and never mutate chat history.
- Loop and iteration guards (hard iteration cap on subagent loops, repetitive-loop escalation) bound one turn's work and reset at every new turn. Usage is recorded per turn and aggregated over the chat lifetime, so clients can read both the cost of each exchange and the conversation total. Aggregation is informational only: no cumulative budget exists, so a chat is never expired, throttled or refused because of its accumulated turns, usage or history. Context reduction keeps long lived conversations viable.
- If the gateway restarts while a turn is active, the stream reports the interrupted turn with a terminal event before new messages are accepted. No expiry timers carry over from the run model.

### Event sequencing

- Sequence numbers are monotonic per `chat_id` and continuous across turns: replay with `?after=<seq>` returns the full chat tail regardless of how many turns have passed.
- Retention requirements from the superseded streaming directive carry over unchanged.

### Fork

- Fork copies conversation context from a source chat into a destination chat. The client creates the destination chat first through the control plane (`POST /api/v1/workspaces/{workspace_id}/chats`), choosing the team there, then calls fork referencing it by `destination_chat_id`.
- The gateway validates that the destination chat exists, belongs to the same workspace and user, and has no history and no active turn. Violations answer 422.
- After a successful fork, sending the first message to the destination chat starts execution from the copied history of the source chat at the fork point. The two chats evolve independently afterwards.

### Contracts and documentation

- `packages/contracts/openapi.yaml` and `packages/contracts/events.json` describe only chat based operations. Envelope and schema fields rename `run_id` to `chat_id` and add the turn completion id where correlation is needed. The OpenAPI major version bumps because the endpoint set breaks.
- `docs/agent-team-protocol.md` is rewritten around chat and turn vocabulary.
- `docs/envai-aaas-progetto.md`, `docs/envai-aaas-infra.md`, `docs/envai-aaas-orchestrazione.md` and `docs/envai-aaas-subagent-lab.md` lose every run and session lifecycle reference.

## Inputs & Outputs

Inputs:

- Message: the user input payload previously sent to run open or input, minus the routing identifiers moved to the path.
- Fork: `destination_chat_id` referencing a freshly created chat.
- Steer, cancel, tool output, approval: unchanged payloads, addressed to the chat.

Outputs:

- SSE event stream with the existing envelope shape, renamed identifiers and the turn completion id.
- Errors: 401 unauthenticated, 404 unknown or foreign chat, 409 `turn_in_progress`, 422 validation including invalid fork destination.

## Edge / Failure Cases

- Message or fork while a turn is active: 409, the active turn completes unaffected.
- Unknown chat id or chat owned by another user: 404, fail closed with existence not leaked.
- Fork destination missing, in another workspace, already carrying history, or holding an active turn: 422.
- Two concurrent forks into the same destination chat: the first wins, the second observes non-empty history and answers 422.
- Gateway restart during a turn: terminal interruption event is emitted before new messages are accepted.

## Constraints / Non-goals

- No control plane migration: `chats` and `completions` schemas stay as they are.
- `delegate_task` semantics, depth, permissions and billing are untouched.
- The Fly.io Sprite code sandbox keeps its own internal session type; the naming ban targets the conversation lifecycle concept only.

## Acceptance Criteria

- [ ] `grep -ri "run_id\|/api/v1/runs"` across `packages/contracts/`, `docs/` and `apps/execution-plane` returns no matches.
- [ ] Every kept operation of the old run endpoint set is reachable under `/api/v1/chats/{chat_id}`, and restore, close and standalone list are gone.
- [ ] A second message during an active turn answers 409 and the active turn completes unaffected.
- [ ] Event sequence numbers continue monotonically across consecutive turns of the same chat.
- [ ] Fork into a fresh chat replays the source history and the two chats diverge independently afterwards.
- [ ] `make test-go` passes with no run named package, type or function remaining.
