# Chats and turns

In Envai Teams, a `workspace` (`wsp_<ulid>`) owns shared knowledge files and groups conversations, a `chat` (`cht_<ulid>`) holds one continuous conversation history bound to a single team, and a `turn` (`cmpl_<ulid>`) represents one cycle from a user message to the orchestrator's terminal event. There is no separate "run" or "session" lifecycle object.

## Workspaces and workspace-owned knowledge

Every workspace belongs to a single project (`POST /api/v1/workspaces`; human session requests pass `X-Envai-Project-Id: prj_<ulid>`):

- A workspace owns the virtual filesystem visible to agents: `/wiki`, `/skills`, and `/MEMORY.md`. The files are shared across all chats in the workspace only when the gateway is configured with a remote filesystem service. Without one, each chat falls back to its own non-shared, non-durable in-memory filesystem.
- Files have no revision history; only the current state is stored, and `/MEMORY.md` is capped at 24,000 characters with priority given to recent facts.
- Workspaces never select a team. Passing `team_id`, `project_id`, `created_by_user_id`, or `user_id` when creating or updating a workspace is rejected with `422 Unprocessable Entity`.
- Deleting a workspace (`DELETE /api/v1/workspaces/{workspace_id}`) or chat (`DELETE /api/v1/workspaces/{workspace_id}/chats/{chat_id}`) immediately cuts access, leaves content-free tombstones and accounting records, and enqueues durable content cleanup (`CleanupResource`); see [Companies, projects, and principals](tenancy.md).

See [Workspace knowledge guide](../guides/workspace-knowledge.md) for managing workspace files and wiki sources.

## Mandatory team binding on chats

Creating a chat (`POST /api/v1/workspaces/{workspace_id}/chats`) requires an explicit `team_id` in the request body (`workspace_id`, `project_id`, `created_by_user_id`, and `user_id` are prohibited in the body):

- The platform has no implicit default team. Omitting `team_id` or referencing a team outside the workspace's project fails validation (`422 Unprocessable Entity`).
- The team binding is fixed for the life of the chat. Execution requests (`POST /api/v1/atp/v3/chats/{chat_id}/messages`) and chat updates (`PUT /api/v1/workspaces/{workspace_id}/chats/{chat_id}`, which accepts `title` and `compaction_threshold`) accept no team override.
- A team that has active chats cannot be deleted until those chats are deleted.
- All authorized members and API keys of the project share the same chat conversation history, while each turn records the specific `api_key_id` that initiated it. SSE subscribers never change the payer of a turn.
- Each chat has a `title` (optional at creation, nullable, and up to 255 characters). Set it in the creation request or update it later with `PUT /api/v1/workspaces/{workspace_id}/chats/{chat_id}`. Omission or `null` on create leaves the title unset; the normal API string normalization and validation apply. An existing nonblank title skips automatic title inference. With the primary orchestrator's `permissions.set_chat_title` omitted or `true`, when a chat has no stored title on its first turn, or when the orchestrator invokes `set_chat_title`, the gateway persists the new title to `chats.title` and emits `chat.title.updated` only if the persisted value changed. Explicit `false` disables automatic title inference and the runtime title tool, leaving the stored title unchanged (including `null`); the existing chat CRUD API is unaffected. See [Chat title permission](agents-and-teams.md#chat-title-permission). If the title-generation provider request fails, the gateway uses a fallback title and the turn continues. Only a database failure while loading or persisting the title fails the turn, with code `title_update_failed`.
- A chat can optionally set `compaction_threshold` on create or update, a numeric fraction greater than zero and at most one (for example `0.95` for 95%). Omit when creating, or set `null` on update, to inherit the gateway's global threshold (code default 0.65). Omission on update preserves the stored value. The threshold is resolved with the chat each turn; it governs when compaction starts relative to the selected model context window, not the model limit or attachment admission budget. Existing relay and disabled-compaction paths remain unchanged.

For example, send the following JSON to `POST /api/v1/workspaces/{workspace_id}/chats` to create a pre-titled chat with a 95% compaction threshold:

```json
{
  "team_id": "team_01j5abcdefghjkmnpqrstvwxyz",
  "title": "Q3 rollout plan",
  "compaction_threshold": 0.95
}
```

The `201 Created` response includes the stored title and threshold. The first turn does not infer a title when the chat already has one. The primary agent may still invoke `set_chat_title` unless the agent permission explicitly denies it; manual chat updates remain authorized independently.

## Turn lifecycle and `turn_id` correlation

All ATP v3 execution endpoints require the header `X-Envai-Contract-Version: 3`:

```text
Chat idle ──POST .../messages (202 Accepted)──▶ Turn active (cmpl_<ulid>)
                                                     │
                   ┌─────────────────────────────────┼─────────────────────────────────┐
                   ▼                                 ▼                                 ▼
            turn.completed                    turn.cancelled                     turn.failed
                   │                                 │                                 │
                   └─────────────────────────────────┴─────────────────────────────────┘
                                                     │
                                                     ▼
                                                 Chat idle
```

- Sending a message to `POST /api/v1/atp/v3/chats/{chat_id}/messages` returns HTTP `202 Accepted` with `{ "status": "accepted", "turn_id": "cmpl_<ulid>" }` and starts the root orchestrator loop.
- Every turn-scoped event on `GET /api/v1/atp/v3/chats/{chat_id}/events` carries that `turn_id` (`cmpl_<ulid>`) so clients can correlate orchestrator and subagent events belonging to the same exchange.
- At most one turn can run on a chat at a time. A second `POST .../messages` while a turn is active returns `409 Conflict` (`turn_in_progress`). Calling `POST /api/v1/atp/v3/chats/{chat_id}/cancel` while a turn is active returns `202 Accepted` and propagates context cancellation to the orchestrator and all child subagents; calling `/cancel` when the chat is idle returns `409 Conflict` (`no_turn_in_progress`).
- Each `agent.started` event is closed by one `agent.done` for the same `agent.instance_id`. A child subagent's `agent.done` closes only that child branch. The turn itself ends only when the gateway emits the single terminal event (`turn.completed`, `turn.cancelled`, or `turn.failed`) after the root orchestrator finishes.
- Iteration caps, loop-detection guards, and delegation depth limits apply within a single turn and reset on the next turn. A chat never expires or slows down because of its total age or accumulated turn count.

## Event sequencing, bounded replay, and context persistence

Events on a chat stream carry a positive monotonic integer `seq` (`1, 2, 3, ...`) across turns while the chat runtime stays resident in gateway memory (`ping` heartbeats use `seq: 0` and are excluded from replay):

- Bounded replay window: attaching to `GET /api/v1/atp/v3/chats/{chat_id}/events?after=<seq>` replays buffered events with sequence numbers strictly greater than `<seq>`. The gateway retains up to 10,000 events in memory per resident chat.
- Idle eviction and restarts: a chat runtime is evicted from gateway memory after 24 hours without non-ping events, and a gateway restart clears in-memory state. Either boundary discards the in-memory replay buffer and resets `seq` to `1`. `?after=<seq>` is for short-lived reconnects and tailing, not permanent transcript storage.
- Context persistence and compaction: the gateway asynchronously persists the orchestrator's working context on a best-effort basis so a reloaded chat can hydrate its history. When the orchestrator prompt reaches the configured fraction of the model's context window (default 65 percent), the gateway emits `agent.context.compacting`, summarizes earlier history, emits `agent.context.compacted` with `new_context`, and replaces the stored context with the summary plus subsequent messages.
- Restore and fork: clients that retain `new_context` and subsequent orchestrator assistant messages can explicitly rehydrate an evicted chat via `POST /api/v1/atp/v3/chats/{chat_id}/restore`. To branch a conversation, create an empty chat in the same workspace (`POST /api/v1/workspaces/{workspace_id}/chats`) and call `POST /api/v1/atp/v3/chats/{chat_id}/fork` with `{ "destination_chat_id": "cht_..." }` while both chats are idle.

## Usage metadata, nullable costs, and completion records

Events that report resource consumption (`agent.done`, `agent.tool.complete`, `turn.completed`, `turn.cancelled`, and `turn.failed`) include a `usage` object (`input_tokens`, `output_tokens`, `cost_usd`, `duration_ms`, and optional metrics such as `sprite_ms`). Terminal turn events also report `chat_usage` and `chat_cost` (informational totals for the current resident runtime, which reset on eviction or restart).

Under ATP v3 (`X-Envai-Contract-Version: 3`):

- `usage.cost_usd`, terminal `cost`, and `chat_cost` can be `null` when upstream provider cost is still pending or involves non-USD currencies. `null` means unknown or pending, never `0`.
- `usage.usage_cost` and `usage.billing` are optional structured fields. Root `agent.done` and `agent.tool.complete` events usually carry only the base usage fields, while terminal turn events and child events can carry `usage_cost` (`status` set to `"pending"` or `"complete"`, `basis`, `scope_status`, `revision`, `totals`, and `priced_subtotals` with decimal-string amounts per currency) and `billing` (`{"status": "inactive"}`, provider consumption tracking, not customer billing). Do not assume every consumption event contains them, and treat an unknown or pending `null` cost as unknown, never `0`.
- `GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions` (with `X-Envai-Contract-Version: 3`) returns durable per-turn metadata records and an optional immutable `terminal_snapshot` containing the terminal event's metadata. Completion records never store user prompts, assistant text, or tool outputs.

## Feature discovery via `capabilities`

Query `GET /api/v1/atp/v3/capabilities` with `X-Envai-Contract-Version: 3` to inspect the server's active protocol features:

- Check `capabilities.features` (`replay`, `fork`, `restore`, `ping`, `background_delegation`, `client_tools`, `chat_title`, and `agent_set_chat_title_permission`, plus `chat_attachments`, `chat_attachment_originals` and `wiki_original_sources` when enabled) before enabling optional client behaviors.
- Do not infer feature availability from event names declared in `events.json` alone. For example, `steer` and `approval` are absent from `capabilities.features` (`POST .../steer` records `turn.steered` without injecting text into the active LLM loop, and `POST .../approval` returns `409 Conflict`).

## References

- [Agent Team Protocol specification](../agent-team-protocol.md)
- [Combined OpenAPI 3.1 contract](../../packages/contracts/openapi.yaml)
- [ATP v3 event JSON Schema](../../packages/contracts/events.json)
- [HTTP API reference](../reference/api.md) and [Errors reference](../reference/errors.md)
