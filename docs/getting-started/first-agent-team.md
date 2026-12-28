# First agent team

This tutorial walks through selecting a tool-capable model, creating a two-agent team (`starter-orchestrator` and `starter-writer`), binding the team to a chat inside a workspace, starting a turn over Agent Team Protocol v3 (ATP v3), and reading the multiplexed Server-Sent Events (SSE) stream.

Both [Hosted quickstart](hosted.md) and [Self-hosted overview](self-hosted.md) lead here. Every step uses standard HTTP calls with Bash, `curl` (`7.76` or newer), and `jq`. Neither agent in this walkthrough needs workspace files, code execution, web search, or client tools.

## 1. Prepare your shell session

Run all commands in the same Bash session. Start with `set -o pipefail` so a failing `curl` command is not hidden by `jq`. If you have not already exported `BASE_URL` (the service origin without `/api/v1`) and `ENVAI_API_KEY` (`envai_sk_<ulid><jwt>`) in [Hosted quickstart](hosted.md) or [Self-hosted overview](self-hosted.md), the block below prompts for them:

```bash
set -o pipefail
if [ -z "${BASE_URL:-}" ]; then
  read -r -p "Service origin (without /api/v1): " BASE_URL
fi
BASE_URL="${BASE_URL%/}"
export BASE_URL
if [ -z "${ENVAI_API_KEY:-}" ]; then
  read -r -s -p "Paste envai_sk_ token: " ENVAI_API_KEY && echo
fi
export ENVAI_API_KEY
```

If any command in this tutorial returns an error or an empty identifier, stop and resolve the problem before running later commands. Every agent definition, team, workspace, and chat you create belongs to the project (`prj_<ulid>`) encoded in `ENVAI_API_KEY`. A key belonging to another project cannot access it: direct route lookups return `404`, and foreign IDs in a request body fail with `422`. See [Companies, projects, and principals](../concepts/tenancy.md) and [Errors reference](../reference/errors.md).

## 2. Select a tool-capable model

`GET /api/v1/models` returns `{ "object": "list", "data": [...], "defaults": { "orchestrator": ..., "subagent": ... } }`. The `.data` array mixes language model catalog entries (`"type": "llm"`) and your saved teams (`"type": "team"`), and automatically excludes models that are upstream-unavailable or past their sunset date.

Because the orchestrator uses tool calling to invoke `delegate_task` and `set_chat_title`, list non-deprecated LLM entries that include `"tools"` in `supported_parameters`:

```bash
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/models" \
  | jq '.data[]
    | select(.type == "llm" and (.deprecated | not) and ((.supported_parameters // []) | index("tools")))
    | {id, display_name, pricing}'
```

If this query returns no models on a self-hosted instance, an operator must synchronize the model catalog first (see [Self-hosted overview](self-hosted.md) and [Models reference](../reference/models.md)).

Review the `pricing` object in the output and pick a model ID that fits your usage budget. Enter that ID into `MODEL_ID` and verify with the same filter that it evaluates to `true`:

```bash
read -r -p "Model id for both agents: " MODEL_ID
export MODEL_ID
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/models" \
  | jq -e --arg id "$MODEL_ID" 'any(.data[]; .type == "llm" and .id == $id and (.deprecated | not) and ((.supported_parameters // []) | index("tools")))'
```

The command must print `true`. Passing `model` explicitly on both agent definitions requests `MODEL_ID` for both the orchestrator and the subagent, while still allowing the runtime model cascade to fall back later if that model becomes unavailable (see [Agents and teams](../concepts/agents-and-teams.md)).

## 3. Create the subagent and orchestrator definitions

`POST /api/v1/agents` creates an `agent_definition` and returns HTTP `201 Created` with the resource inside `.data`. Keep three rules in mind:

- `name` is required and unique per project.
- `mode` must be `"subagent"` for specialists invoked via `delegate_task`, and `"primary"` for team orchestrators.
- Setting `external_tools_enabled` to `[]` disables external client tools without changing built-in server tool permissions. The orchestrator's `set_chat_title` is enabled by default; to disable both title inference and the runtime tool, set `permissions.set_chat_title` to `false` (see [Chat title permission](../concepts/agents-and-teams.md#chat-title-permission)).

First, create the `starter-writer` subagent and capture `SUBAGENT_ID`:

```bash
SUBAGENT_ID="$(
  jq -n \
    --arg name "starter-writer" \
    --arg model "$MODEL_ID" \
    --arg prompt "You are starter-writer, a concise technical copywriter. Return only the requested paragraph in plain text." \
    '{
      name: $name,
      description: "Drafts short technical paragraphs on request.",
      system_prompt: $prompt,
      model: $model,
      mode: "subagent",
      external_tools_enabled: []
    }' \
  | curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/agents" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -H "Content-Type: application/json" \
    --data-binary @- \
  | jq -er '.data.id'
)"
export SUBAGENT_ID
echo "SUBAGENT_ID=$SUBAGENT_ID"
```

Next, create the `starter-orchestrator` primary agent and capture `ORCHESTRATOR_ID`. When the gateway resolves `delegate_task(subagent_type, ...)`, it matches `subagent_type` against the member agent definition's exact `name` (`starter-writer`), not the member's `role` label on the team:

```bash
ORCHESTRATOR_ID="$(
  jq -n \
    --arg name "starter-orchestrator" \
    --arg model "$MODEL_ID" \
    --arg prompt "You are the team orchestrator. When the user asks for a draft, call delegate_task with subagent_type set to starter-writer, wait for its result, and return a brief final answer." \
    '{
      name: $name,
      description: "Coordinates tasks and synthesizes starter-writer output.",
      system_prompt: $prompt,
      model: $model,
      mode: "primary",
      external_tools_enabled: []
    }' \
  | curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/agents" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -H "Content-Type: application/json" \
    --data-binary @- \
  | jq -er '.data.id'
)"
export ORCHESTRATOR_ID
echo "ORCHESTRATOR_ID=$ORCHESTRATOR_ID"
```

If you re-run this tutorial under the same project, creating an agent or team with an existing `name` fails with HTTP `422 Unprocessable Entity`. Either change the `--arg name` value or look up the existing resource ID with `GET $BASE_URL/api/v1/agents` (or `GET $BASE_URL/api/v1/teams`) and export it directly.

## 4. Create the team

`POST /api/v1/teams` pairs one `primary` orchestrator (`orchestrator_id`) with an array of `members` and returns HTTP `201 Created`. A team can run with `members: []`, or include subagent definitions that the orchestrator can invoke. Each member entry takes `agent_definition_id` and an optional descriptive `role` label (`writer` below); the orchestrator cannot appear in `members`.

Create `starter-team` and capture `TEAM_ID`:

```bash
TEAM_ID="$(
  jq -n \
    --arg name "starter-team" \
    --arg orchestrator_id "$ORCHESTRATOR_ID" \
    --arg subagent_id "$SUBAGENT_ID" \
    '{
      name: $name,
      description: "Primary orchestrator with one starter-writer subagent.",
      orchestrator_id: $orchestrator_id,
      members: [
        {
          agent_definition_id: $subagent_id,
          role: "writer"
        }
      ]
    }' \
  | curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/teams" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -H "Content-Type: application/json" \
    --data-binary @- \
  | jq -er '.data.id'
)"
export TEAM_ID
echo "TEAM_ID=$TEAM_ID"
```

## 5. Create a workspace and a chat

Workspaces isolate chats and workspace knowledge files within your project and never accept a `team_id`. Create a workspace with `POST /api/v1/workspaces` and capture `WORKSPACE_ID`:

```bash
WORKSPACE_ID="$(
  jq -n \
    --arg name "Starter workspace" \
    '{ name: $name }' \
  | curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/workspaces" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -H "Content-Type: application/json" \
    --data-binary @- \
  | jq -er '.data.id'
)"
export WORKSPACE_ID
echo "WORKSPACE_ID=$WORKSPACE_ID"
```

Create a chat inside that workspace with `POST /api/v1/workspaces/$WORKSPACE_ID/chats`. Every chat requires `team_id` in the request body and rejects `workspace_id`, `project_id`, `created_by_user_id`, or `user_id` in the body:

```bash
CHAT_ID="$(
  jq -n \
    --arg team_id "$TEAM_ID" \
    '{ team_id: $team_id }' \
  | curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/workspaces/$WORKSPACE_ID/chats" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -H "Content-Type: application/json" \
    --data-binary @- \
  | jq -er '.data.id'
)"
export CHAT_ID
echo "CHAT_ID=$CHAT_ID"
```

To create a chat with a title instead, include optional `title` (nullable string, maximum 255 characters) and, if desired, `compaction_threshold` in the same request:

```json
{
  "team_id": "team_01j5abcdefghjkmnpqrstvwxyz",
  "title": "Q3 rollout plan",
  "compaction_threshold": 0.95
}
```

Use the actual team ID from the previous step. The stored nonblank title skips first-turn title inference; omission or `null` leaves the chat untitled until it is set.

## 6. Start a turn over ATP v3

Canonical ATP v3 execution requests live under `/api/v1/atp/v3/*` and require the header `X-Envai-Contract-Version: 3`. Omitting the version header or calling legacy `/api/v1/chats/{chat_id}/*` mutation paths fails before turn admission with HTTP `426 Upgrade Required` (`contract_upgrade_required`).

Send a message to `POST /api/v1/atp/v3/chats/$CHAT_ID/messages` and capture `TURN_ID`:

```bash
TURN_RESPONSE="$(
  jq -n \
    --arg msg "Ask starter-writer via delegate_task to write a two-sentence overview of Server-Sent Events, then give me a one-sentence takeaway." \
    '{ message: $msg }' \
  | curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/messages" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -H "Content-Type: application/json" \
    -H "X-Envai-Contract-Version: 3" \
    --data-binary @-
)"
echo "$TURN_RESPONSE" | jq .
echo "$TURN_RESPONSE" | jq -e '.status == "accepted"' \
  && TURN_ID="$(echo "$TURN_RESPONSE" | jq -er '.turn_id')" \
  && export TURN_ID \
  && echo "TURN_ID=$TURN_ID"
```

The command prints `true` and a `TURN_ID` prefixed with `cmpl_`. HTTP `202 Accepted` (`{ "status": "accepted", "turn_id": "cmpl_..." }`) confirms only that the gateway admitted the turn. It does not mean the turn finished; completion is signaled only by a terminal event on the SSE stream.

By default, on the first turn of a chat without a title, the gateway also runs title generation (persisting the title and emitting `chat.title.updated`), which makes an additional model call and contributes to turn usage and cost. If that title request fails, the gateway uses a fallback title and the turn continues. With the primary agent's `permissions.set_chat_title: false`, the gateway skips both inference and fallback title updates, with the title tool disabled as well.

## 7. Stream and replay turn events

While a chat runtime remains resident in memory, the gateway buffers up to 10,000 events. Connect to `GET /api/v1/atp/v3/chats/$CHAT_ID/events?after=0` right after starting the turn to replay buffered events from `seq: 1` and continue tailing live events:

```bash
curl --fail-with-body --silent --show-error --no-buffer -i \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: text/event-stream" \
  -H "X-Envai-Contract-Version: 3" \
  "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/events?after=0"
```

Before consuming `data:` lines from the stream, check the response headers at the top of the output and confirm HTTP `200`, `X-Envai-Contract-Version: 3`, and `Content-Type: text/event-stream`. Each `data:` line is a JSON envelope with `"v": 3` validated by the [ATP v3 event JSON Schema](../../packages/contracts/events.json).

### How to interpret the event stream

Language models are nondeterministic, so whether the orchestrator calls `delegate_task` on a given prompt is not guaranteed. Evaluate the stream using these rules:

| Event | Meaning |
| --- | --- |
| `turn.started` | The turn opened with your input message (`turn_id` matches `TURN_ID`). |
| `agent.started` | An agent instance started. Check `agent.name` and `agent.parent_id`: the root orchestrator has `parent_id: null`, whereas a delegated child carries the orchestrator's `instance_id` in `parent_id`. |
| `agent.delegated` | The orchestrator invoked `delegate_task`. Together with a matching child `agent.started` (`agent.name: "starter-writer"`), this proves delegation occurred. |
| `agent.text.delta` and `agent.text.done` | Streamed chunks and final text from the agent identified in the envelope's `agent` object (`agent.name` and `agent.parent_id`). |
| `agent.tool.start` and `agent.tool.complete` | Built-in server, knowledge, or code tool activity. The root orchestrator may emit these for `set_chat_title` or other tools, and child agents may emit them for their own tools, but `delegate_task` itself emits `agent.delegated` rather than `agent.tool.start` or `agent.tool.complete`. |
| `chat.title.updated` | Emitted after the gateway persists a new chat title (`agent: null`). |
| `agent.done` | One agent instance finished. A child subagent's `agent.done` closes only that child branch, never the turn. |
| `turn.completed`, `turn.cancelled`, or `turn.failed` | Exactly one terminal event closes the turn after the root orchestrator finishes. |

A turn succeeded when the root orchestrator emits its final answer and the stream closes the turn with `turn.completed`.

Keep three operational details in mind when reading the stream:

- The SSE connection stays open after `turn.completed` and emits `ping` (`seq: 0`) every 15 seconds. Once you see `turn.completed`, `turn.cancelled`, or `turn.failed`, press `Ctrl+C` to disconnect `curl`. Disconnecting an SSE reader only unsubscribes that client; it never cancels a running turn.
- `?after=<seq>` replays from a bounded in-memory buffer of 10,000 events while the chat runtime stays resident. Idle eviction after 24 hours without non-ping events or a gateway restart clears the buffer and resets `seq` to `1`, so `?after=<seq>` is not a permanent history API.
- Durable completion records at `GET $BASE_URL/api/v1/workspaces/$WORKSPACE_ID/chats/$CHAT_ID/completions` (pass `X-Envai-Contract-Version: 3`) store turn usage metadata and an optional immutable `terminal_snapshot` of terminal metadata, not full message transcripts.

## 8. Send a follow-up message or cancel an active turn

A chat preserves one conversation history across multiple turns. After the first turn emits `turn.completed`, send a follow-up message to the same `$CHAT_ID`:

```bash
jq -n \
  --arg msg "Now condense that takeaway into five words." \
  '{ message: $msg }' \
| curl --fail-with-body --silent --show-error \
  -X POST "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/messages" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  --data-binary @- \
| jq .
```

To stream only events from the new turn onward, pass the last positive `seq` number you observed (ignoring `ping` events where `seq` is `0`):

```bash
read -r -p "Last positive seq seen: " LAST_SEQ
curl --fail-with-body --silent --show-error --no-buffer \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: text/event-stream" \
  -H "X-Envai-Contract-Version: 3" \
  "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/events?after=$LAST_SEQ"
```

If you need to stop an in-flight turn before it finishes, call `POST /api/v1/atp/v3/chats/$CHAT_ID/cancel`:

```bash
curl --fail-with-body --silent --show-error \
  -X POST "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/cancel" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "X-Envai-Contract-Version: 3"
```

When a turn is active, `/cancel` returns `202 Accepted`, cancels the orchestrator and any running subagents, and closes the turn with `turn.cancelled`. Calling `/cancel` when no turn is running returns `409 Conflict` with code `no_turn_in_progress`. Sending a new message while a turn is still running returns `409 Conflict` with code `turn_in_progress`.

## Troubleshooting common client errors

- `401 Unauthorized` (`unauthenticated`): missing, malformed, expired, or revoked `Authorization: Bearer <token>` header.
- `403 Forbidden` (`access_denied`), `404 Not Found` (`not_found`), or `422`: the target ID does not exist or belongs to a different project (`404` on route lookups, `422` on request body references). See [Errors reference](../reference/errors.md).
- `409 Conflict` (`turn_in_progress` or `no_turn_in_progress`): wait for the active turn's terminal `turn.*` event before posting a new message, or only call `/cancel` while a turn is active.
- `422 Unprocessable Entity` (`validation_error`): duplicate agent or team `name` in your project, missing `team_id` on chat creation, prohibited `team_id` on workspace creation, or a `model` ID absent from `GET /api/v1/models`.
- `426 Upgrade Required` (`contract_upgrade_required`): missing `X-Envai-Contract-Version: 3` header or calling a legacy `/api/v1/chats/...` mutation route.
- `503 Service Unavailable` (`unavailable` or `gateway_draining`): an HTTP response. Inspect `.error.code` (or `.error.type` when no code is present) in the JSON body.
- SSE `turn.failed` (`model_resolution_failed`, `team_resolution_failed`, `provider_error`, `title_update_failed`): an event on the stream after `202 Accepted`. Inspect `.data.code` in the event payload.

See [Errors reference](../reference/errors.md), and [Troubleshooting](../self-hosting/troubleshooting.md) if you operate the server.

## Optional shell cleanup

When you finish your session, you can clear the token from your current shell environment without revoking the server-side API key:

```bash
unset ENVAI_API_KEY
```

If you created a disposable key specifically for testing and want to revoke it permanently, see [Authentication reference](../reference/authentication.md).

## Next steps

- Read [Architecture](../concepts/architecture.md), [Agents and teams](../concepts/agents-and-teams.md), and [Chats and turns](../concepts/chats-and-turns.md) for the rules behind delegation, permissions, and turn state.
- Explore [Client tools](../guides/client-tools.md), [Workspace knowledge](../guides/workspace-knowledge.md), and [Image generation](../guides/image-generation.md).
- Check the [HTTP API reference](../reference/api.md) and [Agent Team Protocol specification](../agent-team-protocol.md).
