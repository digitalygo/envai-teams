---
type: api
priority: high
area: streaming
---

# Chat based execution without runs

## Purpose and context

The run concept is removed from Envai AaaS entirely: public API, Agent Team Protocol, contracts in `packages/contracts/`, Go code in `apps/execution-plane` and documentation under `docs/`. The chat is the only execution entity: one chat holds one history and hosts many turns. No parallel lifecycle concept (run or session) exists beside it. This directive records the commissioning decision taken on 2026-08-24 and supersedes the run model sections (run model, endpoint set, restore, fork, close) of `DRC-envai-aaas-streaming-interface.md`.

Motivation: with a persistent one-to-one mapping between chat and run, exposing both identifiers repeated the same concept twice in the standard. Removing it before any client UI exists keeps the breaking contract change cheap. The chat stays the durable execution entity: the gateway traces every event without content and persists the orchestrator conversation context with content, so the system knows what it did and what it was doing even when the reference container changes or the gateway RAM is cleared, and it rehydrates on demand in a distributed deployment.

## Current precedence

Ownership authority: [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) prevails. A chat belongs to the project of its workspace. Chat state is shared by every authorized key of that project and is never owned by the first user, the first key, or the first subscriber.

The current protocol and routing follow the [control and execution plane directive](../infrastructure/DRC-envai-aaas-control-execution-plane.md). The [Agent Team Protocol](../../../../../docs/agent-team-protocol.md), [event contract](../../../../../packages/contracts/events.json), [OpenAPI contract](../../../../../packages/contracts/openapi.yaml) and [edge routing](../../../../../infra/edge/Caddyfile) describe that interface. The explicit rules in this section supersede only the older route, team and persistence wording below; other requirements remain in force.

Execution endpoints are canonical under `/api/v1/atp/v3` with header `X-Envai-Contract-Version: 3`. Legacy `/v1` paths are rejected with `404` and non canonical execution mutations fail with `426`. Endpoint tables and example paths below that show `/v1`, unversioned `/api/v1/chats/*` or `/api/v1/runs*` are historical and are not supported aliases.

The externally observable terminal event is `turn.completed`, `turn.cancelled` or `turn.failed`, following the orchestrator's final outcome and the durable journal boundary. An `agent.done` lifecycle event alone is not a turn terminal. A chat requires an explicit `team_id` fixed at creation. There is no default team, no fallback and no per turn team override, which supersedes any nullable or default team statement below.

Status: the per turn model override lifecycle below is implemented in source for ENVAS-104 and verified only with hermetic tests and fake providers, with no production or live claim. The strict model, omitted model and restart termination behavior are unchanged.

`completions`, the event trace and the Redis spool stay metadata only. Conversation history is persisted in the separate `chat_contexts` store. Cron prompt configuration and occurrence snapshots remain the narrow, bounded content exception defined under persistence layers below. All cron requirements below stay in force: opt in schedules, finite horizon, four delivery attempts, one fresh `new_chat` team inherited from the origin chat, active wakeups, no new SQL grants and no internal route through the edge.

## Actors and roles

- **Client**: a project API key holder that works on the workspace and chat resources of its project (resources managed on the control plane by authorized project members), sends messages to a chat, consumes the chat event stream, steers or cancels the active turn, restores a chat from client held context, and forks a chat by creating the destination chat first.
- **Control plane scheduler**: owns chat crons, the occurrence delivery ledger and the prompt and settings snapshots in Laravel; it scans due occurrences and drives internal delivery, and it never handles the event stream.
- **Execution plane gateway**: resolves the team from `chat.team_id`, keys the active turn and the event sequence by `chat_id`, multiplexes orchestrator and subagent events, writes the event trace and the conversation context, and writes completion metadata.
- **Orchestrator**: sole user facing authority. Its final outcome drives the turn terminal event `turn.completed`, `turn.cancelled` or `turn.failed`.
- **Subagent**: unchanged. Delegation through `delegate_task` keeps depth, permissions, model cascade and foreground/background semantics defined in the [team orchestration directive](../orchestration/DRC-envai-aaas-team-orchestration.md#model-resolution).

## Implementation requirements

### Single execution entity

- Every public endpoint, contract field, schema, event envelope field, Go identifier and documentation section named after run or session is removed. The words run and session must not survive as conversation lifecycle concepts in route segments, JSON fields, event names, Go package names or Go type names.
- The Go package `apps/execution-plane/internal/run` is dissolved. Its responsibilities (turn management, event buffering, workspace filesystem binding) move into chat-scoped components; concrete naming is left to the implementer. Tests move with the code.
- Restore is the client driven rehydration path: `POST /api/v1/chats/{chat_id}/restore` takes the `orchestrator_context` in the body and rebuilds the orchestrator from it. The gateway also hydrates automatically from its own persisted context when the chat is reloaded.

### Persistence layers

Three durable layers per chat, all owned by control plane migrations under `apps/control-plane` (plus the opt-in encrypted PII dictionary tables `pii_dictionary_scopes` and `pii_dictionary_turns` when a turn enables PII anonymization under [DRC-opt-in-pii-anonymization.md](../security/DRC-opt-in-pii-anonymization.md)). `completions` stays as it is: one metadata row per turn with no content.

Chat crons add two control plane owned durable records: the schedule with its prompt configuration, and one delivery ledger row per occurrence with its prompt and settings snapshot. This is the narrow exception to the content rule: prompt configuration and occurrence snapshots may carry content. The exception is bounded and never outlives its purpose: snapshots are deleted when the occurrence reaches a terminal state and the schedule prompt is deleted when the schedule reaches a terminal state, both within a bounded cleanup window. `completions`, the event trace and the logs stay metadata only; the wakeup prompt is a stream field only and the durable trace keeps identifiers and times without the prompt text.

#### Event trace

- Every event of every chat is appended to a durable trace log without its content. The trace stores the envelope (`chat_id`, `seq`, `turn_id`, `type`, `ts`, `agent`) plus a metadata only payload: usage, cost, finish reason, error code, call id, tool name, tool kind, status, duration. Content bearing fields (text, delta, input, output, result, arguments, plan, summary) are never written to the trace.
- The trace is the audit trail of what the system did: it answers what happened, when, by which agent and at what cost, never what was said. It is append only and never rewritten.

#### Conversation context

- The gateway persists the orchestrator conversation context with content: user messages, orchestrator messages, orchestrator tool calls and their results, delegated tasks, cron wakeup messages, and subagent results (foreground tool results and background synthetic summaries). This is the message history the orchestrator works from and the hydration source.
- The context is persisted incrementally as it grows, one record per chat holding the current context: the last compact plus the messages emitted after it.
- On compaction the persisted context is replaced by the compacted context: the new durable state is the compact plus the messages emitted after it, never the full history. This keeps the persisted context bounded without dropping the summary of what the agents did.

#### Compaction trigger

- Compaction triggers on total context size, never on message count, byte size or any other proxy: when the tokens of the orchestrator prompt (system prompt plus history plus tool definitions) reach a configurable percentage of the resolved model context window, default 65 percent. Token usage comes from the provider reported prompt tokens of the last completion and falls back to an estimate for messages not yet sent; the threshold is configurable globally or per workspace.
- On trigger the gateway emits `agent.context.compacting`, produces the compacted context, emits `agent.context.compacted` carrying the new context, and replaces the persisted context with the compact plus the messages after the compact point.

#### Provider history construction

- The parent provider request, in production and in the lab, must not omit messages because of a 48-message limit, a 256 KiB limit or any substituted arbitrary count or byte cap. It includes the full current working history: the compact summary when one exists, the post-compact tail, and every message of a chat that has not been compacted, in original order with tool calls bound to their results.
- Semantic compaction stays token-triggered as defined above. When compaction is unavailable, disabled, failed or produces an empty result, request construction must not fall back to silent slicing or truncation of history.
- The context window comes from the selected model’s `models.context_length`, resolved independently for each turn. Missing or invalid catalog metadata fails explicitly before provider execution when compaction is enabled.
- The resolved model context window and the native file resource rejection safeguards remain separate controls. Removing the legacy fixed 256 KiB aggregate history guard does not remove them.
- This rule does not state that the lab has a compactor, and it does not change child deduplication, error hygiene, tool output safety truncation, retention, schemas or endpoints.

### Hydration

- The orchestrator is hydrated from the persisted conversation context whenever the gateway loads a chat: after the idle eviction, after a container change or a RAM clear, or on the next message following a restart.
- Restore is the client driven path: `POST /api/v1/chats/{chat_id}/restore` takes the `orchestrator_context` in the body, the compacted context first followed by orchestrator assistant messages, and rebuilds the orchestrator from it. A restore overwrites the persisted context of the destination chat.

### Retention and eviction

- A chat's runtime state (the in memory object, its subscribers and its loaded history) is evicted after 24 hours since the last recorded non ping event. Ping heartbeats never reset this window.
- The trace and the persisted context are not deleted on eviction: eviction frees memory only. The chat is hydrated again from the persisted context when the client reconnects or sends the next message.
- Durable pruning is control plane work: dedicated Laravel queued jobs on a cron schedule prune the event trace, the conversation context, and expired opt-in PII dictionary rows (`pii_dictionary_scopes` and `pii_dictionary_turns`) past the configured retention windows. The gateway never deletes persisted rows. Pruning and every chat, workspace, project, or company deletion path must respect the active source and destination guard: while a chat has an active schedule, a non-terminal occurrence (as origin or `new_chat` destination), or an associated admitted turn still non-terminal, its row, its context and its history are protected and deletion answers 409 before any tombstone cut or content cleanup intent is created. Delivery ledger states (`delivered`, `failed`, `cancelled`, prompt purge, retry budget, and the 300-second admission grace) are unchanged, and a terminal delivery occurrence does not mean the actual Go turn execution has ended; both the source context and any `new_chat` destination stay protected while the exact admitted execution (`project_id`, `execution_api_key_id`, `workspace_id`, `chat_id` and `team_id`, `turn_id`) remains running. An expired lease is never durable terminal proof. Canonical `execution_turn_journal` terminal state (`completed`, `failed`, `cancelled`) for that exact execution allows the bounded scanner to reap and release the guard even if late usage accounting in `ai_usage_scopes` is still open for that execution key (never the origin key A on an injected turn, a subscriber, or the human creator); any contradictory or unavailable proof stays conservative, a missing journal with a matching scoped open usage row keeps protection, and both missing after the old admission grace leaves the unconfirmed record terminal without provider replay or a new forever-orphan policy. Pending metadata GC never discards an active execution reference before the bounded scanner releases the guard after terminal state.
- No cumulative per chat budget exists: a chat is never expired, throttled or refused because of its accumulated turns, usage or history. Usage per chat is display only, aggregated over its completions. Company credit and project or key spend caps defined in the [company credit and spend limits directive](../billing/DRC-company-credit-and-spend-limits.md) are not per chat budgets: they apply to the company, project, and paying key, never to the accumulated history of one chat.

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
- Deleting a chat, workspace, project, or company is blocked with 409 before any tombstone is written while any target chat (or descendant chat of a target workspace, project, or company) is protected by an active cron schedule, a non-terminal occurrence, or an associated admitted turn still non-terminal. Once no guard blocks deletion, the deletion cuts access at once and removes `chat_contexts` content, cron schedule and occurrence prompt text, and every other conversation content within the bounded 60-second cleanup SLA through a durable, idempotent Laravel cleanup intent so no prompt text survives under a deleted parent. Event trace rows, completions, usage, and content-free terminal cron metadata stay as content-free records. Removing or deleting the human creator of an API key or resource never deletes or revokes the key or its cron schedules. The gateway never deletes persisted rows and evicts runtime state on the access cut.

### Turn model

- At most one active turn per chat. A public message arriving while a turn is active is rejected with 409 `turn_in_progress`; a `same_chat` cron wakeup is the only accepted alternative and is injected into the active turn instead.
- A turn opens when the gateway accepts a message or a cron wakeup and starts the orchestrator loop. It ends only with the terminal event `turn.completed`, `turn.cancelled` or `turn.failed`. An `agent.done` event or subagent completion alone never ends a turn.
- The turn is identified by the orchestrator completion id (`cmpl_<ulid>`). Events belonging to the turn carry this identifier so clients correlate activity without any run id.
- Cancel and steer apply to the active turn only and never mutate chat history.
- Loop and iteration guards (hard iteration cap on subagent loops, repetitive-loop escalation) bound one turn's work and reset at every new turn. Usage is recorded per turn and aggregated over the chat lifetime, so clients can read both the cost of each exchange and the conversation total. Context reduction keeps long lived conversations viable.
- If the gateway restarts while a turn is active, see Per turn model override lifecycle below: a graceful shutdown emits an interrupted terminal event while the old process is alive, whereas after a restart or crash the old journal is reconciled without rerun, hydration restores persisted context only without rehydrated events or paid calls, and durable terminal state is read from the completion snapshot if recorded.

### Per turn model override lifecycle

The wire contract is owned by the [streaming interface directive](DRC-envai-aaas-streaming-interface.md#per-turn-model-override) and identity, catalog and resolution by the [team orchestration directive](../orchestration/DRC-envai-aaas-team-orchestration.md#model-identity-and-client-catalog-formats). This section owns turn isolation, reconnection and restart.

- After authentication, existence checks, and input shape validation, lookup and policy comparison for an existing admitted request key occur before any fresh catalog or model-selection checks, so subsequent catalog outages, model retirements or availability changes cannot reject a same-policy replay.
- An admitted idempotent retry keeps its override and returns the original `202` admission with the original `turn_id` before any catalog check, without fresh catalog selection, without new paid work or history append, and without a new charge, even after the turn is terminal. It does not promise terminal SSE frames: SSE live and replay come only from the retained in-memory buffer of a resident chat. The durable terminal outcome is read through the existing completion `GET` `terminal_snapshot`, only when journal closure or reconciliation has recorded it. `CompletionTerminalSnapshot` is terminal metadata, not an ATP envelope, and carries no response content. No new result endpoint, no persistent SSE reconstruction and no full response recovery exist.
- Submitting the same key with a different or omitted `model`, or differing `strict_model`, answers `409 idempotency_conflict`.
- Existing general busy and error semantics remain unchanged, and existing admission handling is retained without adding silent retry or rerun behavior.
- A cron wakeup injected into the active turn through `same_chat` stays under the pinned model of that turn. A separate new turn, whether human, cron, delivery or synthetic, never inherits an override.
- While the gateway and chat stay resident, a connection-only reconnect with `?after=<seq>` can replay the retained in-memory events and continue on the pinned selected model, and a supported client tool pause and resume preserves the pinned model. A gateway restart or eviction loses the replay buffer and gives no `seq` continuity. Approvals currently answer `409` not implemented and are not delivered by ENVAS-104, so no approval resume is promised.
- An interrupted paid turn is never rerun automatically, and hydration or replay never restarts a paid call. A real graceful shutdown emits one interrupted terminal event while the old process is alive. After a crash or restart the old journal is reconciled without rerun and the original terminal SSE frame may not be delivered, with the durable outcome read from the completion `terminal_snapshot` when recorded and no immediate snapshot promised before lease recovery. Hydration restores conversation context only, not the active execution or the event buffer. The next message is a normal new turn subject to the existing durable admission locks (it can answer `409 turn_in_progress` until recovery), and its model is chosen by its own `model` field.
- Compaction and title generation are independent auxiliary calls with their own model policy and true cost attribution, and they never change the pinned model.

### Scheduled wakeups (cron)

Chat crons are the internal scheduling path for turns and the only exception to the public message rules.

- A cron definition carries either an interval or a daily `daily_at` time (`HH:mm`) in an IANA timezone, aware of daylight saving transitions, plus a prompt and a target mode. Schedules are finite: the horizon is `created_at + CHAT_CRON_MAX_DURATION_DAYS` (positive integer, default 30), anchored at creation and never renewable by an update. An `until` value stops new scheduled dates; it does not revoke deliveries already pending.
- Target modes are `same_chat` and `new_chat`. `same_chat` delivers into the origin chat: with a turn active the wakeup is accepted immediately and consumed as a synthetic message at the next safe point of that same turn, and with no active turn it opens a new turn. `new_chat` creates one fresh chat per occurrence, in the same workspace, bound at creation to the team explicitly inherited from the origin chat, with empty history and never a fork. Wakeups are never coalesced: every accepted occurrence is a distinct message, including simultaneous ones.
- The public path is unchanged. A human message during an active turn still answers 409 `turn_in_progress` and one active turn per chat remains. The wakeup is internal: it is not addressable through the public messages API and there is no steer alias for it.
- Delivery attempts are bounded to one initial attempt plus three retries (four total) per occurrence. A pending occurrence may deliver after `until` or after the horizon; after the retry budget is exhausted that single occurrence is permanently failed and never recovered, while later independent scheduled dates still run.
- The entry point exposed to agents is the native `cron` server tool. It is exposed only when `tools_enabled` includes `cron` and it is gated by derived native permissions for the orchestrator and for subagents alike; it is not reserved to the root and it never grants agents direct SQL access.
- Cron schedules and occurrences carry immutable origin `(project_id, api_key_id)` provenance from the turn that created the schedule (`2026_10_25_000001_create_project_chat_crons_tables.php`, ordered after project tenancy tightening with no legacy `usr_` ownership or backfill). When an occurrence opens a new idle turn (`turn_started`), the origin key A must still be active and becomes the immutable payer (`execution_api_key_id = api_key_id`) of that turn. When a `same_chat` occurrence is injected into an active turn (`turn_injected`) started by key B of the same project, the active turn keeps B as its immutable payer (`execution_api_key_id`), `input`, and `source`, while the cron origin key A is recorded separately as the wakeup action actor (`ActorAPIKeyID`); both A and B must be active in the project at admission. After key revocation or project/company deletion, new occurrence deliveries and new provider work are rejected, while already admitted work may reconcile metadata without scheduling or repeating provider work.
- Manual management is workspace-scoped under `/api/v1/workspaces/{workspace_id}/crons` (list with optional `origin_chat_id` and `status` filters, detail `GET`, `PATCH`, and `DELETE`), authorized by the existing project access rules for an active project API key or an authorized human session (with no paid execution start, no key borrowing, and no new UI or role rights). Updates affect future scheduled occurrences only; materialized occurrences keep their immutable prompt and settings snapshot, and `project_id`, `api_key_id`, `workspace_id`, `origin_chat_id`, and `team_id` never change. `DELETE` fences occurrences that are not yet admitted so they never start; it never cancels a turn already admitted, which stays under the existing cancel API.
- The control plane owns the cron migration, CRUD, occurrence ledger, and prompt and settings snapshots. The two planes communicate through HMAC-signed internal HTTP in both directions (`ENVAI_CRON_SERVICE_SECRET`), and internal calls additionally require originating work and scope proof (`project_id`, `api_key_id`, `claim_token`, and `fence` matching the running turn journal and open usage scope on `POST /internal/v1/crons/tool`; on `POST /internal/v1/crons/occurrences/{occurrence_id}/admit`, the persisted `dispatching` occurrence lease `lease_token`, active origin project, key A, parents, and target chat scope, plus `execution_api_key_id == api_key_id` before the gateway creates the new turn journal and usage scope on `turn_started`, or active execution key B together with a running target turn in `execution_turn_journal` with live lease and open `ai_usage_scopes` in the same scope on `turn_injected`). The gateway receives no new SQL grants through this path.
- Delivery is observable through a dedicated `chat.cron.wakeup` event, emitted once when an occurrence is accepted and carrying the real chat and turn identifiers, the cron and occurrence ids, the scheduled and delivered times, the prompt, the target mode and the dispatch mode (`turn_started` when it opens a new turn, `turn_injected` when it joins the active one). An injected wakeup emits no second `turn.started`; `turn.started` carries `source: cron` only when it opens a new turn, absence means a human message, and the public messages API cannot set the source.

### Event sequencing

- Sequence numbers are monotonic per `chat_id` and continuous across turns within the current resident retained buffer: replay with `?after=<seq>` returns the retained buffer of the resident chat. Gateway restart or eviction resets the in-memory buffer and sequence without cross-restart sequence continuity, and no full-history reconstruction exists.
- The event trace records events durably for audit using the same sequence, but is metadata only and does not reconstruct or restore a lost SSE stream; persisted conversation context remains the hydration source for chat history.

### Fork

- Fork copies conversation context from a source chat into a destination chat. The client creates the destination chat first through the control plane (`POST /api/v1/workspaces/{workspace_id}/chats`), choosing the team there, then calls fork referencing it by `destination_chat_id`.
- The gateway validates that the destination chat exists, belongs to the same workspace and project, and has no history and no active turn. Violations answer 422.
- After a successful fork, sending the first message to the destination chat starts execution from the copied history of the source chat at the fork point. The two chats evolve independently afterwards.

### Contracts and documentation

- `packages/contracts/openapi.yaml` and `packages/contracts/events.json` describe only chat based operations. Envelope and schema fields rename `run_id` to `chat_id` and add the turn completion id where correlation is needed. The OpenAPI major version bumps because the endpoint set breaks. The contract adds the `chat.cron.wakeup` event and the optional `source` on `turn.started`.
- `docs/agent-team-protocol.md` is rewritten around chat and turn vocabulary and documents `chat.cron.wakeup` and the optional `source` on `turn.started`.
- `docs/envai-aaas-progetto.md`, `docs/envai-aaas-infra.md`, `docs/envai-aaas-orchestrazione.md` and `docs/envai-aaas-subagent-lab.md` lose every run and session lifecycle reference.

## Inputs and outputs

Inputs:

- Message: the user input payload previously sent to run open or input, minus the routing identifiers moved to the path.
- Cron wakeup: an internal control plane delivery, in `same_chat` mode against the origin chat or in `new_chat` mode creating one fresh chat.
- Restore: `orchestrator_context` in the body, the compacted context first followed by orchestrator assistant messages.
- Fork: `destination_chat_id` referencing a freshly created chat.
- Steer, cancel, tool output, approval: unchanged payloads, addressed to the chat.

Outputs:

- SSE event stream with the existing envelope shape, renamed identifiers and the turn completion id.
- `chat.cron.wakeup` on the stream once per accepted cron occurrence, with the real chat and turn and the dispatch mode.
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

`chat_events.data` carries metadata only fields, including explicitly recorded, whitelisted reasoning effort values (never reasoning text); `chat_contexts.context` holds the compacted context plus the messages after the compact point and is replaced on compaction.

## Edge and failure cases

- Message or fork while a turn is active: 409, the active turn completes unaffected.
- Unknown chat id or chat outside the caller's project: 404, fail closed with existence not leaked.
- Fork destination missing, in another workspace, already carrying history, or holding an active turn: 422.
- Two concurrent forks into the same destination chat: the first wins, the second observes non-empty history and answers 422.
- Gateway restart during a turn: an interrupted turn is never rerun automatically and makes no paid replay. A graceful shutdown emits one interrupted terminal event while the old process is alive, whereas after a crash or restart the old journal is reconciled without rerun and the original terminal SSE frame may not be delivered. Hydration restores persisted context only without restoring the event buffer, durable terminal state is read from the completion snapshot if recorded, and new messages remain subject to existing durable admission locks (answering 409 until recovery completes).
- Gateway restart after the idle window: the runtime state is gone but the persisted context remains, so the chat hydrates and continues as if never evicted.
- Compaction unavailable, disabled, failed or empty with a long history: the full working history is still sent in order without silent slicing or truncation; rejection due to context or resource limits occurs explicitly through the model context window or native file resource safeguards rather than silent message omission, while existing authorization, billing, cancellation, and provider failures remain unchanged as appropriate.
- Trace or context write failure: the turn continues, the failure is logged and surfaced through observability; a lost trace entry degrades audit, a lost context entry degrades the next hydration and must be retried.
- Cron occurrence while the origin chat is busy: accepted into the active turn immediately in `same_chat` mode, while a public message still answers 409 and one active turn remains.
- Occurrence pending at `until` or at the horizon: it may still deliver, and after the initial attempt plus three retries that single occurrence is permanently failed and not recovered while later independent dates keep running.
- Ambiguous failure while creating the destination chat of a `new_chat` occurrence: the retry reuses the already created chat and never creates a second one.
- Delete or prune racing an active cron guard: chat, workspace, project, or company deletion fails closed with 409 before any tombstone is written while an active schedule, a non-terminal occurrence, or an associated admitted turn still non-terminal exists on the chat or any descendant chat, and `PruneChatContexts` skips guarded contexts; `DELETE` on the cron fences unadmitted occurrences and leaves an admitted turn to the cancel API.

## Constraints and non-goals

- `completions` remains metadata only with no content; the trace adds an event level audit trail without content, and the context is the only durable place holding conversation content, apart from the narrow cron exception defined under Persistence layers and the named opt-in AES-256-GCM encrypted PII dictionary tables (`pii_dictionary_scopes` and `pii_dictionary_turns`) governed by [DRC-opt-in-pii-anonymization.md](../security/DRC-opt-in-pii-anonymization.md) (with PII mappings never written to the durable spool or journal).
- `delegate_task` semantics, depth, permissions and billing are untouched.
- The Fly.io Sprite code sandbox keeps its own internal session type; the naming ban targets the conversation lifecycle concept only.
- Cron adds no public alias for the internal wakeup; source and destination protection is a domain and database guard that blocks chat and ancestor deletion with 409 before tombstoning, and the public message rules keep their 409 behavior.
- Cron adds no new SQL grants for the gateway and no internal route through the edge; the control plane keeps ownership of migrations, CRUD and writes.

## Acceptance criteria

- [ ] `grep -ri "run_id\|/api/v1/runs"` across `packages/contracts/`, `docs/` and `apps/execution-plane` returns no matches.
- [ ] Every kept operation of the old run endpoint set is reachable under `/api/v1/chats/{chat_id}`, and close and standalone list are gone.
- [ ] An explicit `model` on turn A does not affect turn B without `model`, and an explicit B followed by an explicit C uses C only, with pre-admission rejected overrides leaving no contamination.
- [ ] An idempotent retry evaluated before fresh catalog checks keeps its override after the turn is terminal, returning the original `202` admission and `turn_id` without new paid work, with durable terminal state read only from the existing completion `terminal_snapshot` when recorded, and the same key with a different or omitted `model` or differing `strict_model` answers `409 idempotency_conflict`.
- [ ] A `same_chat` cron wakeup injected into an active turn stays under that turn pinned model, and a new cron, delivery or synthetic turn never inherits an override.
- [ ] A resident connection-only reconnect and a supported client tool resume preserve the pinned model; approval resume is not implemented (`409`) and is not claimed.
- [ ] After a gateway restart or crash the interrupted turn is not rerun and hydration and replay make no paid call. A graceful shutdown emits one interrupted terminal while the old process is alive, a crash reconciles the old journal and may not deliver the original terminal SSE, and the next message is a normal new turn subject to existing durable admission locks.
- [ ] A second message during an active turn answers 409 and the active turn completes unaffected.
- [ ] Event sequence numbers continue monotonically across consecutive turns of the same resident chat, with no continuity promised across restart or eviction.
- [ ] Every event is traced durably without its content bearing fields; the conversation context is persisted incrementally with content.
- [ ] Compaction triggers on total orchestrator context tokens at the configured threshold of the model context window, emits `agent.context.compacting` and `agent.context.compacted`, and replaces the persisted context with the compact plus post compact messages.
- [ ] A parent provider request for a history above 48 messages or 256 KiB, in production and in the lab, contains every working history message in order with tool calls bound to results, and a disabled, failed or empty compaction produces no silent slicing fallback.
- [ ] Restore rebuilds the orchestrator from the `orchestrator_context` in the body; reconnection hydrates the orchestrator from the persisted context after eviction, container change or RAM clear.
- [ ] A chat is evicted after 24 hours since its last non ping event; ping heartbeats do not reset the window.
- [ ] Fork into a fresh chat replays the source history and the two chats diverge independently afterwards.
- [ ] `make test-go` passes with no run named package, type or function remaining.
- [ ] A public message during an active turn still answers 409 `turn_in_progress`, while a `same_chat` cron wakeup is accepted immediately into the active turn or opens the next turn, and one active turn per chat remains.
- [ ] `new_chat` occurrences create one fresh chat per occurrence in the same workspace with the explicitly inherited origin team and empty history, never a fork, and a retry reuses the created chat.
- [ ] Schedules are finite through `CHAT_CRON_MAX_DURATION_DAYS` (default 30, anchored to `created_at`, not renewable by updates) plus an optional `until`, and support a positive interval or a daily `daily_at` time (`HH:mm`) in an IANA timezone with daylight saving awareness.
- [ ] Pending occurrences may deliver after `until` or the horizon within an initial attempt plus three retries; a permanently failed occurrence is not recovered while later independent dates keep running.
- [ ] Prompt configuration and occurrence snapshots live only in control plane owned tables, are cleaned up within a bounded window on terminal state, and `completions`, the event trace and the logs stay metadata only with the prompt stripped from the trace.
- [ ] The gateway receives no new SQL grants; the cron path uses scoped internal authenticated HTTP in both directions, and the native `cron` tool is exposed only through `tools_enabled` and derived native permissions for the orchestrator and subagents.
- [ ] Active cron guards block chat, workspace, project, and company deletion with 409 before any tombstone cut and exclude guarded contexts from pruning until no active schedule, no non-terminal occurrence, and no associated admitted turn still non-terminal remain; once deletion is allowed, cron prompt text is cleared within the bounded 60-second cleanup SLA.
- [ ] The workspace-scoped list, detail, `PATCH` and `DELETE` cron endpoints update only future occurrences, keep pending snapshots frozen, fence unadmitted jobs on delete and never cancel an already admitted turn.
- [ ] `chat.cron.wakeup` is emitted once per accepted occurrence with the real chat and turn and `dispatch_mode` `turn_started` or `turn_injected`; an injected wakeup emits no second `turn.started`, and `turn.started` carries `source: cron` only when it opens a new turn.
