---
type: api
priority: high
area: streaming
---

# Streaming interface with OpenAI compatible and native contracts

## Purpose and context

Envai AaaS must expose execution only as streaming and must support both standard OpenAI clients and a native Envai client that observes every agent. Without a dedicated contract the execution plane would fall back to a synchronous run endpoint and callers would lose multiplexed visibility on orchestrator and subagent work, tool calls and Sprite execution. This directive defines the mandatory pair of contracts executed on the Go plane: an OpenAI compatible server sent events surface for existing sdk clients and a native Envai surface on both server sent events and websocket with one socket per `chat_id`. It builds on `docs/envai-aaas-progetto.md` section 7 and `docs/envai-aaas-infra.md` section 4 for the edge routing that keeps the stream out of php.

## Actors and roles

- **OpenAI compatible client**: sdk based caller such as OpenAI sdk, LangChain or Vercel AI sdk that sends standard Chat Completions fields plus Envai `workspace_id` and `chat_id`. The client expects standard `chat.completion.chunk` frames multiplexed on a single server sent events connection.
- **Native Envai client**: first party dashboard or advanced caller that wants the full timeline including tool calls, wiki, skills, memory and Sprite execution plus bidirectional control for cancel and additional input mid execution.
- **Execution plane gateway**: Go service in `apps/execution-plane` that multiplexes orchestrator and subagent events, maps tool calls to the fake filesystem api and to Fly.io Sprites, and emits the unified stream for the requested `chat_id` and `workspace_id`.
- **Billing aggregator**: consumes the terminal `completion.done` event with `usage` and `cost_cents` per completion.

## Implementation requirements

### No synchronous run endpoint

- No synchronous run endpoint such as `POST /api/v1/workspaces/{id}/run` or polling on `GET /api/v1/runs/{id}` may be exposed. Every execution must be a stream. `stream: false` on the OpenAI endpoint may be kept as a final aggregation for compatibility but it is discouraged when observability is needed. History must be exposed as `GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions` for metadata only.

### OpenAI compatible surface on Go

- `POST /api/v1/chat/completions` must run on the Go gateway and accept the OpenAI body plus two Envai fields: `workspace_id` required and `chat_id` required. The request carries no `team_id`: the gateway resolves the team from `chat.team_id` with fallback to the platform default team when it is null (see the team orchestration directive). `model` identifies the orchestrator large language model; team aliases listed in `GET /api/v1/models` are selected at chat creation, not per completion. Subagent models remain those configured on `agent_definitions` with fallback to the default per subagent.
- OpenAI compatibility covers schema, body and server sent events format only,
  not the path. Clients must configure their base url on `/api/v1`. The OpenAI
  standard path `/v1` is not served and legacy `/v1` endpoints are rejected
  without redirect, in particular for `POST` and streaming requests.
- `stream: true` is the only mode that shows all events. Every `data:` line must be a valid `chat.completion.chunk` with the standard `choices[0].delta` plus Envai field `envai: {agent_id, agent_name, agent_role}` that identifies which agent produced the chunk. All chunks for orchestrator and for subagents must be multiplexed on the same server sent events connection in temporal order. Tool calls must be sent as `delta.tool_calls` with `envai.agent_id` identifying the caller. Every stream must close with `data: [DONE]` and report `usage` as `{prompt_tokens, completion_tokens, total_tokens}` plus aggregated Sprite time when available.

### Native surface on Go

- `POST /api/v1/completions/native` must expose the same stream as server sent events with Envai request body `{workspace_id, chat_id, input: {messages, context}, stream_options: {include_usage}}` and `Content-Type: text/event-stream` with `data: <event_json>` lines closed by `data: [DONE]`.
- `WS /api/v1/completions/native/ws` must expose the same event set as websocket frames with one socket per `chat_id`. More chats in parallel means more sockets on the same workspace. A websocket is bound to a single `workspace_id` plus `chat_id` pair.

### Native envelope and event types

- All native events must share the envelope `{id: evt_<ulid>, type, timestamp, workspace_id, chat_id, completion_id, parent_completion_id, agent: {id, name, role}, payload}`. The following types must be implemented and are extensible: `completion.started` with `{model, team_id, chat_id}`, `orchestrator.plan` with `{plan_markdown, steps: [{agent, goal}]}`, `orchestrator.delegate` with `{to_agent_id, task, inputs}`, `agent.started` with `{goal}`, `agent.delta` with `{text}`, `agent.reasoning` with `{text}` when exposed, `agent.tool_call` with `{tool, name, arguments, call_id}`, `agent.tool_result` with `{call_id, output, is_error, exit_code}`, `agent.code_execution` with `{language, code, stdout, stderr, exit_code, sprite_id}`, `agent.wiki_read` and `agent.wiki_write` with `{page, content}`, `agent.skill_use` and `agent.skill_write` with `{skill, action}`, `agent.memory_read` and `agent.memory_write` with `{diff}`, `agent.done` with `{summary}`, `orchestrator.done` with `{final_message}`, `completion.done` with `{usage, cost_cents, finish_reason}`, `completion.error` with `{code, message, agent_id}` and `ping` for heartbeat. All agents must emit on the same stream in temporal order.

### Cost and usage on completion close

- `completion.done` must carry `usage` as `{prompt_tokens, completion_tokens, sprite_cpu_ms, sprite_ram_gb_ms}` and `cost_cents` aggregated as large language model tokens plus Sprite duration times published rates plus tool cost. Fly.io does not expose a per run cost through an official billing api so the gateway must compute Sprite cost as `duration × rates`.

### Websocket controls

- Client to server frames must be `{type: start, workspace_id, chat_id, input: {messages}}`, `{type: cancel}`, `{type: send_input, message: {role: user, content}}` and `{type: ping}`. Server to client frames must be one event per frame terminated by a `completion.done` or `completion.error` event before closing with code 1000. Authentication must be allowed through `Authorization: Bearer <jwt>` or `Sec-WebSocket-Protocol` or `?token=` query when the client cannot set headers. One `start` per socket is allowed and a new completion on the same `chat_id` is started by sending a new `start` after `completion.done`.
- Heartbeat `ping` and `pong` must run every 20 seconds on both server sent events and websocket transports.

### Catalog of teams as models

- `GET /api/v1/models` on the control plane must list both the available large language models and every team configured by the user as catalog entries. Team selection happens at chat creation through `team_id` on `POST /api/v1/workspaces/{workspace_id}/chats`; completion requests carry no team field and accept no per completion team override. History endpoints must accept filtering and pagination by `workspace_id` and `chat_id`.

## Inputs and outputs

### Input to the streaming layer

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| `workspace_id` on every completion request | string | Yes | Isolation key scoped to the caller jwt |
| `chat_id` on every completion request | string | Yes | Conversation key inside the workspace that owns the stream |
| `model` on OpenAI request | string | No | Orchestrator model identifier listed in `GET /api/v1/models` |
| `messages` | array | Yes | Chat messages where the goal is carried as a message body |
| `input.context` on native request | object | No | Arbitrary json context forwarded to the team |
| `start` frame on websocket | object | Yes | First client to server frame that opens the completion |

### Output from the streaming layer

| Output | Type | Nullable | Description |
| --- | --- | --- | --- |
| server sent events stream on OpenAI surface | stream | No | `chat.completion.chunk` frames with `envai.agent_*` and closing `usage` plus `[DONE]` |
| server sent events stream on native surface | stream | No | `data:` lines with native envelope events closed by `[DONE]` |
| websocket frames on native surface | frames | No | One event per frame per `chat_id` closed by `completion.done` or `completion.error` |
| history metadata | record | Yes | `GET /api/v1/workspaces/{id}/chats/{chat_id}/completions` returning metadata only |

## Edge and failure cases

- **Synchronous run request**: must be rejected. No polling id is issued.
- **Missing chat id on OpenAI request**: validation error before any orchestrator turn. Two different `chat_id` values on the same `workspace_id` may stream in parallel.
- **Team resolution failure**: when `chat.team_id` references a missing or unavailable team, fall back to the platform default team and report the effective team in `completion.started`. Unknown `model` falls back silently to the default per role. Unknown `subagent_type` inside `delegate_task` is handled by the orchestration directive.
- **Client cancel mid stream**: abort on server sent events or `cancel` frame on websocket must cancel the parent context and propagate `ctx.Done()` to all children before the gateway closes with `completion.error` or a terminal `completion.done`.
- **Heartbeat timeout**: close the transport after the configured idle period when the client stops sending `ping` or `pong`.

## Acceptance criteria

- [ ] No synchronous run endpoint is exposed. Every execution is a stream with metadata only history.
- [ ] `POST /api/v1/chat/completions` serves `chat.completion.chunk` with `envai.agent_*`, multiplexes orchestrator plus subagent deltas, supports `tool_calls` and closes with `usage` and `[DONE]`.
- [ ] `POST /api/v1/completions/native` serves native envelope events on server sent events with the envelope and types defined above.
- [ ] `WS /api/v1/completions/native/ws` serves the same envelope on websocket with one socket per `chat_id` and supports `start`, `cancel`, `send_input` and `ping` with immediate synthetic injection for background subagent completion.
- [ ] All native events for orchestator and subagents share one stream per `chat_id` in temporal order with `completion.done` carrying `usage` and `cost_cents` aggregated per completion.
- [ ] `GET /api/v1/models` lists both large language model identifiers and team aliases as catalog entries; team selection happens at chat creation, not per completion.
- [ ] Completion requests accept no per completion team override: the gateway resolves the team from `chat.team_id` with fallback to the platform default team.
- [ ] OpenAI compatible clients work through a base url configured on `/api/v1`;
      legacy `/v1` paths are rejected without redirect for `POST` and streaming
      requests.
- [ ] The edge routing in `infra/edge/Caddyfile` forwards the three streaming paths to the Go gateway and the stream never flows through php.

## Constraints and non goals

- This directive does not define team orchestration such as foreground versus background or permission derivation. That is defined in the team orchestration directive.
- This directive does not define auth or workspace isolation beyond `workspace_id` and `chat_id` scoping for streams.
- This directive does not define pricing invoices. It defines the per completion `usage` and `cost_cents` that billing aggregates.

## Open questions

- Should a synchronous aggregation alias with richer filtering on `GET /api/v1/models` include team capabilities plus model family and context length per entry?
- Should a future binary payload event be added for streaming file artifacts such as generated images before finalization?
