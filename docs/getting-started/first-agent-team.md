# First agent team

This tutorial walks through creating a two-agent team (`starter-orchestrator` and `starter-writer`), binding it to a chat inside a workspace, sending a message over Agent Team Protocol v3 (ATP v3), and reading the multiplexed Server-Sent Events (SSE) stream.

A team can run with an orchestrator alone (`members: []`), but adding a `subagent` member shows how the orchestrator delegates work through its built-in `delegate_task` tool and synthesizes the result. Neither agent in this walkthrough needs filesystem, code execution, web search, or client tools.

Run every code block in order inside the same Bash shell from the repository root, after completing [Local installation](installation.md) and starting the stack with `up-edge`. If you exported port overrides such as `APP_PORT=8080` during installation, keep them exported in this shell. As in the installation guide, the `make` commands below include `COMPOSE="podman compose"` and `DC="podman compose exec"`; omit both overrides if you use Docker.

Start the shell session with `set -o pipefail` so a failing `curl` is not hidden by the `jq` after it. If any step prints an error or an empty value, stop and fix it before you continue, because later steps depend on earlier IDs.

```bash
set -o pipefail
```

## 1. Issue a local developer API key

All control-plane CRUD endpoints and execution-plane endpoints require authentication. Because `POST /api/v1/api-keys` itself requires an authenticated caller, bootstrap your first local user and Ed25519-signed API key with the `dev:api-key` Artisan command:

```bash
make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="dev:api-key"
```

In `local` and `testing` environments, `dev:api-key` creates a user (`dev+<ulid>@example.com`, password `password`) and a 30-day API key, prints a metadata table (`user id`, `email`, `password`, `api key id`, `key name`, and `expires_at`), and prints a sample `curl` command containing the one-time bearer token (`envai_sk_<ulid><jwt>`).

> [!warning]
> The token printed by `dev:api-key` is a live credential shown only once. Do not paste the command output into issues, commits, or shared logs.

Each run of `dev:api-key` without `--email` creates a new user. Because every agent, team, workspace, and chat is scoped to its owner, resources created under one key are invisible (`404` or `422`) to a key owned by a different user. If you need another key for the same local user later, pass `--email=<printed-email>` inside `ARGS`.

Set `BASE_URL` to the Caddy edge proxy and read the `envai_sk_...` token (only the token value itself, without the `Bearer` prefix or quotes) plus the `api key id` (`key_...`) into shell variables:

```bash
export BASE_URL="http://localhost:8111"
read -r -s -p "Paste envai_sk_ token: " ENVAI_API_KEY && echo
export ENVAI_API_KEY
read -r -p "Paste api key id (key_...): " API_KEY_ID
export API_KEY_ID
```

## 2. Synchronize and select a tool-capable model

Before creating agent definitions, synchronize the local model catalog with your OpenRouter account so `GET /api/v1/models` reflects current upstream availability and pricing:

```bash
make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="models:sync-openrouter"
```

`GET /api/v1/models` returns `{ "object": "list", "data": [...], "defaults": { "orchestrator": ..., "subagent": ... } }`. The `.data` array mixes LLM catalog entries (`"type": "llm"`) and your saved teams (`"type": "team"`), and automatically excludes models that are upstream-unavailable or past their sunset date.

Because the orchestrator uses tool calling to invoke `delegate_task` and `set_chat_title`, list non-deprecated LLM entries that declare `"tools"` in `supported_parameters`:

```bash
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/models" \
  | jq '.data[]
    | select(.type == "llm" and (.deprecated | not) and ((.supported_parameters // []) | index("tools")))
    | {id, display_name, pricing}'
```

Review the `pricing` fields in the output and choose a model identifier that fits your OpenRouter budget. Every turn you run in steps 6 and 8 makes live, billable OpenRouter requests.

Store your chosen model ID in `MODEL_ID` and confirm it passes the same filter as the listing. The command must print `true`:

```bash
read -r -p "Model id for both agents: " MODEL_ID
export MODEL_ID
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/models" \
  | jq -e --arg id "$MODEL_ID" 'any(.data[]; .type == "llm" and .id == $id and (.deprecated | not) and ((.supported_parameters // []) | index("tools")))'
```

Setting `model` on both agent definitions requests that model for the orchestrator and the subagent. The gateway can still fall back later if the model becomes unavailable.

## 3. Create the subagent and orchestrator definitions

`POST /api/v1/agents` creates an `agent_definition` and returns HTTP `201` with the record inside `.data`. Keep these validation rules in mind:

- `name` is required and must be unique among your agent definitions.
- `mode` must be `"subagent"` for specialists invoked via `delegate_task`, and `"primary"` for team orchestrators.
- Leave `external_tools_enabled` as `[]`. The execution plane still gives the orchestrator the built-in `delegate_task` and `set_chat_title` server tools.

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

Next, create the `starter-orchestrator` primary agent and capture `ORCHESTRATOR_ID`. When the gateway resolves `delegate_task(subagent_type, ...)`, it matches `subagent_type` against the member agent definition's `name` (`starter-writer`), not the member's `role` string on the team:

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

## 4. Create the team

`POST /api/v1/teams` binds one `primary` agent (`orchestrator_id`) and an array of `members`. A member entry takes `agent_definition_id` and an optional `role` label; the orchestrator cannot also appear in `members`.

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

Workspaces isolate files and conversations per user and never take a `team_id`. Create a workspace with `POST /api/v1/workspaces` and capture `WORKSPACE_ID`:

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

Now create a chat inside that workspace with `POST /api/v1/workspaces/$WORKSPACE_ID/chats`. Every chat requires `team_id` in the request body and prohibits `workspace_id` and `user_id` in the body:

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

## 6. Start a turn over ATP v3

All execution-plane requests under `/api/v1/atp/v3/*` require the header `X-Envai-Contract-Version: 3`. Calling legacy `/api/v1/chats/{chat_id}/*` mutation paths or omitting the version header fails before turn admission with HTTP `426 Upgrade Required` (`contract_upgrade_required`).

Send your first message to `POST /api/v1/atp/v3/chats/$CHAT_ID/messages` and capture `TURN_ID`:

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

The command must print `true` and a `TURN_ID` starting with `cmpl_`. An accepted response (`{ "status": "accepted", "turn_id": "cmpl_..." }`) means the gateway admitted the message. A zero `curl` exit code or a `202` status is never proof that the turn has finished. Only a terminal event does that.

On the first turn of a chat without a title, the gateway also runs title generation (persisting the title and emitting `chat.title.updated`), so a delegated first turn performs multiple upstream model calls (title generation, orchestrator planning, subagent execution, and orchestrator synthesis).

## 7. Stream and replay turn events

Because the gateway buffers up to 10,000 events in memory per resident chat, you can attach to `GET /api/v1/atp/v3/chats/$CHAT_ID/events?after=0` in the same shell right after `POST .../messages` to replay every event from sequence `1` and continue streaming live:

```bash
curl --fail-with-body --silent --show-error --no-buffer -i \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: text/event-stream" \
  -H "X-Envai-Contract-Version: 3" \
  "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/events?after=0"
```

Before you read any events, confirm the response headers include `HTTP/1.1 200 OK`, `X-Envai-Contract-Version: 3`, and `Content-Type: text/event-stream`. If the version header is missing, stop. The body is a series of `data: {...}` lines, each a JSON envelope with `v: 3`. The [ATP v3 event JSON Schema](../../packages/contracts/events.json) defines every payload.

### How to read the events

Models are nondeterministic, so wording, tool choices, and whether the orchestrator delegates at all vary by run. Do not expect a fixed order. Look for these events:

| Event | What it tells you |
| --- | --- |
| `turn.started` | The turn began. |
| `agent.started` | An agent instance started. Use `agent.name` and `parent_id` to tell the root orchestrator (`parent_id: null`) from a child, for example `starter-writer`. |
| `agent.delegated` | The orchestrator handed work to a subagent. Seen only if the model delegates. |
| `agent.text.delta` and `agent.text.done` | Streamed and final text from an agent. |
| `agent.done` | One agent finished. A child's `agent.done` closes only that child. |
| `chat.title.updated` | Optional. Appears when the first turn generates a chat title. |
| `agent.tool.start` and `agent.tool.complete` | Tool activity. The root orchestrator may emit these for `set_chat_title`. `delegate_task` does not emit them. |
| `turn.completed`, `turn.failed`, or `turn.cancelled` | Exactly one of these ends the turn. |

The turn succeeded when the orchestrator's final response arrives and the stream then emits `turn.completed`. The subagent path is visible only when you see `agent.delegated` followed by a child `agent.started`.

Keep three stream rules in mind:

- A child subagent's `agent.done` closes only that child branch. The turn remains active until the gateway emits `turn.completed`, `turn.cancelled`, or `turn.failed` after the root orchestrator finishes.
- The SSE stream stays open after `turn.completed` and emits `ping` (`seq: 0`) every 15 seconds. Once you see `turn.completed`, `turn.failed`, or `turn.cancelled`, press `Ctrl+C` to stop `curl`. Closing your SSE client only unsubscribes your reader. It never cancels an in-flight turn.
- `?after=<seq>` replays events from the gateway's bounded in-memory window (10,000 events while the chat runtime stays resident before 24-hour idle eviction or a gateway restart). It is not a permanent full-text transcript endpoint.

## 8. Send a follow-up message or cancel a turn

One chat holds one continuous conversation history across many turns. After the first turn reaches `turn.completed`, send a follow-up message to the same `$CHAT_ID`:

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

To read only the new events, replace `0` in the events URL with the last positive `seq` you saw. Ignore `ping` events (`seq: 0`), and keep using the same chat:

```bash
read -r -p "Last seq seen: " LAST_SEQ
curl --fail-with-body --silent --show-error --no-buffer \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: text/event-stream" \
  -H "X-Envai-Contract-Version: 3" \
  "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/events?after=$LAST_SEQ"
```

If you ever need to stop an active turn before it completes, call `POST /api/v1/atp/v3/chats/$CHAT_ID/cancel`:

```bash
curl --fail-with-body --silent --show-error \
  -X POST "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/cancel" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "X-Envai-Contract-Version: 3"
```

When a turn is running, `/cancel` returns `202 Accepted` and propagates cancellation to the orchestrator and any running subagents, closing the turn with `turn.cancelled`. When the chat is already idle, `/cancel` returns `409 Conflict` with code `no_turn_in_progress`.

## Troubleshooting common errors

| Status or event | Code or error type | Cause and fix |
| --- | --- | --- |
| `401 Unauthorized` | `unauthenticated` | Missing, malformed, expired, or revoked `Authorization: Bearer <token>` header. Verify `$ENVAI_API_KEY` contains the full `envai_sk_...` token. |
| `404 Not Found` | `not_found` | The chat, workspace, or resource does not exist or belongs to a different user (for example, after running `dev:api-key` a second time without `--email`). |
| `409 Conflict` | `turn_in_progress` / `no_turn_in_progress` | `POST .../messages` arrived while a turn was still active on the chat, or `POST .../cancel` was called after the turn already finished. Wait for the terminal `turn.*` event before sending the next message. |
| `422 Unprocessable Entity` | `validation_error` | Invalid payload: duplicate agent or team `name` for the same user, missing `team_id` on chat creation, prohibited `team_id` on workspace creation, prohibited `user_id` or `workspace_id` in body, or a `model` ID absent from the synced catalog. |
| `426 Upgrade Required` | `contract_upgrade_required` | Missing `X-Envai-Contract-Version: 3` header or calling a legacy `/api/v1/chats/...` mutation path instead of `/api/v1/atp/v3/chats/...`. |
| `503 Service Unavailable` | `unavailable` or `gateway_draining` | `unavailable` means a service behind authentication (JWKS, Redis, or the database) could not be reached. `gateway_draining` means the gateway is shutting down. Check `make ... ps`. Some backing-store failures can surface as other statuses such as `404`, so read the error code. |
| SSE `turn.failed` | for example `model_resolution_failed`, `team_resolution_failed`, or `provider_error` | The turn was accepted but failed while running. `.data.message` is generic (`turn failed`), so read `.data.code` and check the local gateway logs (`make ... gateway-logs`) without sharing credentials. |

## Cleanup

When you finish testing, you can revoke the local API key (returns `204 No Content`) and clear the shell variables:

```bash
curl --fail-with-body --silent --show-error \
  -X DELETE "$BASE_URL/api/v1/api-keys/$API_KEY_ID" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json"
unset ENVAI_API_KEY API_KEY_ID
```

## Where to go next

- Read the [Agent Team Protocol specification](../agent-team-protocol.md) for full details on event envelopes, background delegation, context compaction, restore, and fork.
- Browse the [Combined OpenAPI 3.1 specification](../../packages/contracts/openapi.yaml) and [ATP v3 event JSON Schema](../../packages/contracts/events.json) for all endpoints and payload schemas.
- Return to the [documentation index](../index.md).
