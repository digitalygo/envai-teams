---
type: integration
priority: high
area: orchestration
---

# Team orchestration with delegate task tool

## Purpose and context

Envai AaaS must execute a team of agents with a single orchestrator that plans, delegates and synthesizes results. The architecture was derived from two external references: the `agno` `Team` pattern where the leader delegates through tools and the `opencode` `task` tool where delegation creates a child session with permission and model inheritance. This directive defines the mandatory implementation for team definition, the single delegation tool exposed to the orchestrator large language model, foreground and background execution modes, and the runtime guarantees for depth, permissions, model resolution, concurrency, cancellation and streaming. It complements `docs/envai-aaas-orchestrazione.md` and the monorepo contracts in `packages/contracts/`.

Ownership authority: [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) prevails. Teams, agent definitions, and chats belong to a project, and every statement below that scopes them to a user is read as project scope.

## Actors and roles

- **Orchestrator**: large language model that owns planning and synthesis. It is the only agent that can call `delegate_task`. It sees the full `workspace_id` and `chat_id` context and decides which team members to involve for the current turn.
- **Subagent**: specialized agent such as `explore`, `general` or `coder` that executes one task and returns a single final message. Subagents are defined with `name`, `system_prompt`, `model` optional, `mode` (`primary` or `subagent`) and `permission` rules. Products of this directive treat `mode: subagent` as invocable only through `delegate_task`, not selectable as the default agent.
- **Gateway**: Go service in `apps/execution-plane/internal/orchestrator` and `apps/execution-plane/internal/subagent` that intercepts `delegate_task` calls, validates depth and permissions, resolves the model, creates a child completion record, launches the subagent in a goroutine, and routes results back to the orchestrator.
- **API client**: a project API key holder that sends `POST /api/v1/atp/v3/chats/{chat_id}/messages` and receives a multiplexed stream that distinguishes orchestrator and subagent events through the `agent` envelope.

## Implementation requirements

### Team definition

- The team definition is persisted in Postgres under `apps/control-plane` and owns `{orchestrator, members: [researcher, coder, explore, ...]}`. Every member record must carry `name`, `system_prompt`, `mode`, `permission` and optional `model`. Product code must forbid exposing `MAX_TOKENS` on agent definitions.
- A team contains only agents of its own project, and the orchestrator and every member must belong to that project. The catalog `GET /api/v1/models` is global for models, and its `team_<ulid>` entries list only the teams of the caller's project. Team selection happens at chat creation through a mandatory `team_id` on `POST /api/v1/workspaces/{workspace_id}/chats`; at runtime the gateway resolves the team from `chat.team_id` and errors when it is absent. Completion requests must not accept a per completion team override. The concrete large language model for each agent is resolved at completion time according to the cascade `request > config > default per role` defined in `docs/envai-aaas-progetto.md` section 6.4.

### Single delegation tool

- The orchestrator must see exactly one tool named `delegate_task` with required fields `description`, `prompt`, `subagent_type` and optional fields `task_id` and `background`. An explicit batch variant `delegate_tasks` with `tasks: [{description, prompt, subagent_type}]` is optional. The tool description must instruct the model to choose diverse subagent types for independent tasks and to avoid duplicating delegated work.
- Multiple `delegate_task` calls emitted in the same orchestrator turn must be launched in parallel with `errgroup.WithContext`. The gateway must not serialize them.
- When the orchestrator decides that no subagent fits the task, it must use its direct tools instead of forcing a delegation.

### Child completion model

- Every delegation creates a child completion with `id` as `cmpl_<ulid>`, `workspace_id`, `chat_id`, the `project_id` and `api_key_id` inherited unchanged from the parent turn, `parent_completion_id` equal to the orchestrator completion, and `agent` equal to the resolved subagent name. The chain `parent_completion_id` is used to compute `depth` by walking parent links.

### Foreground execution

- Foreground is the default. The gateway must block the orchestrator tool call until the subagent finishes its full large language model and tool loop. The tool must remain open while the subagent reads wiki, skills and memory through the fake filesystem api and executes code through Fly.io Sprites when needed. The gateway must return `<task id="cmpl_child" state="completed"><task_result>output</task_result></task>` as the tool result. The orchestrator then sees `tool_call -> tool_result` in its context and synthesizes the user-visible answer. The subagent result must never be streamed directly to the API client without orchestrator synthesis.

### Background execution with synthetic injection

- When `background` is true the gateway must return immediately with `<task id="cmpl_child" state="running">Background task started...</task>` and close the tool. A background goroutine must wait for the child and inject a synthetic message into the parent queue for `chat_id` as `Message{role: "system", synthetic: true, text: "<task id=... state=completed><summary>Background task completed: description</summary><task_result>result</task_result></task>"}`. The injection must schedule a new orchestrator turn without requiring client polling. If `delegate_task` is called again with the same `task_id` while the child is still running, the gateway must append context to the existing child instead of creating a new child and return `Background task updated`.

### Depth limit

- The gateway must compute `depth` as the number of parents to the root. The default `subagent_depth` is `1`. When `depth >= subagent_depth` the gateway must fail with `Subagent depth limit reached (1). Increase subagent_depth to allow nested subagents.` The limit is configurable per workspace through `apps/control-plane/config/envai.php` and `apps/execution-plane/internal/subagent/config.go`.

### Permission derivation

- Subagent permissions must be derived as the intersection of parent and child rules with mandatory denies for `todowrite` and `task` when the subagent ruleset does not contain them and denies for any `primary_tools` configured for the workspace. The helper must be centralized as `deriveSubagentPermission` and reused from the gateway. The `explore` subagent must remain readonly with only `grep`, `glob`, `list`, `read`, `webfetch` and `websearch` while `general` must deny `todowrite`. Derivation also gates the native `cron` server tool: an agent sees `cron` only when its own `tools_enabled` contains it and the derived ruleset does not deny it, for the orchestrator and for subagents alike. The tool is not reserved to the root, and it never grants agents direct SQL access.

### Model resolution

- The child model must be resolved as `subagent.model ?? parent.model ?? default_per_role` where the defaults are the platform defaults for orchestrator and for subagent leaf from `GET /api/v1/models`. Model deprecation must follow the one year after release rule and the fallback must be silent with the effective model reported in `run.started`.

### Cancellation and resume

- The gateway must register every `chat_id -> []child_completion_id` mapping in memory or Redis when the deployment is multi instance. A client `cancel` via `POST /api/v1/atp/v3/chats/{chat_id}/cancel` or an abort on the server sent events stream must call `cancel()` on the parent context and propagate `ctx.Done()` to all children. A `task_id` equal to a prior `child_completion_id` must resume the same subagent session with its history and prior tool outputs.

### Streaming

- `apps/execution-plane` must multiplex orchestrator and subagent events on a single run event stream with the envelope `{v, id, seq, ts, run_id, agent: {instance_id, name, role, parent_id}, type, data}` defined in `docs/agent-team-protocol.md` section 4. Types must include at least `agent.plan`, `agent.delegated`, `agent.text.delta`, `agent.tool.start`, `agent.tool.complete`, `agent.tool.*` with `kind: code`, `agent.tool.*` with `kind: knowledge`, `agent.done` and `run.turn.completed` with `usage` and `cost_usd` aggregated per run.

## Inputs and outputs

### Input to the team orchestration layer

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| `workspace_id` | string | Yes | Isolation key for wiki, skills and memory |
| `chat_id` | string | Yes | Conversation key that owns the parent and child completions |
| `chat.team_id` | string | Yes | Persisted mandatory team selection on the chat; a missing or unresolvable team fails closed with no platform default team |
| `delegate_task.description` | string | Yes | Short title of 3 to 5 words |
| `delegate_task.prompt` | string | Yes | Detailed autonomous task for the subagent and the information it must return in its single final message |
| `delegate_task.subagent_type` | string | Yes | Registered subagent type such as `explore` or `general` |
| `delegate_task.task_id` | string | No | Prior child completion id for resume |
| `delegate_task.background` | boolean | No | True for asynchronous execution with synthetic injection |
| `subagent_depth` | integer | No | Maximum nested delegation depth, defaults to 1 |

### Output from the team orchestration layer

| Output | Type | Nullable | Description |
| --- | --- | --- | --- |
| child completion id | string | No | `cmpl_<ulid>` linkable through `parent_completion_id` |
| foreground tool result | string | No | `<task><task_result>...</task_result></task>` returned as `tool_result` |
| background running acknowledgment | string | No | `<task state="running">Background task started...</task>` |
| background synthetic message | string | No | `<task state="completed"><summary>...</summary><task_result>...</task_result></task>` injected as `synthetic: true` into the parent queue |
| multiplexed stream events | stream | No | Orchestrator and subagent events on the same server sent events run stream |
| completion metadata | record | Yes | `duration_ms`, `usage`, `cost_usd`, `content_hash` optional for billing without content persistence |

## Edge and failure cases

- **Unknown subagent type**: fail the tool with `Unknown agent type: ... is not a valid agent type` without creating a child completion.
- **Depth exceeded**: fail with the depth limit message before any permission or model work.
- **Permission escalation through delegation**: still denied when the parent had broader permissions than the subagent. The derived ruleset must not widen permissions.
- **Parent cancellation while child is running**: terminate both the parent and the child through context cancellation. A background child must not inject a synthetic completion after the parent was canceled.
- **Multiple delegations in one turn with partial failure**: return successful results for completed children and explicit errors for failed children. One failed child must not block siblings.
- **Resume with unknown task id**: fail with unknown task and create a fresh child when no id was supplied.
- **Background child never completes**: keep the running acknowledgment as the last tool output until the child finishes or is canceled. Do not synthesize a timeout completion without an explicit timeout directive.
- **Sprite isolation**: two consecutive `exec` calls from the same subagent can land on different Sprite instances with no file persistence between them.

## Acceptance criteria

- [ ] The team definition is persisted in `apps/control-plane` and the orchestrator sees exactly one tool named `delegate_task` with the fields defined above.
- [ ] Foreground delegation creates a child completion with `parent_completion_id`, validates depth and permissions, launches the subagent in a goroutine, waits, and returns `<task><task_result>` as the tool result before the orchestrator synthesizes.
- [ ] Background delegation closes the tool immediately with `state=running`, keeps a wait goroutine that injects a synthetic `state=completed` message into the parent queue, and does not require polling.
- [ ] The same `task_id` resumes the same subagent session with prior history while a new delegation without `task_id` creates a fresh child.
- [ ] Subagent permissions are derived and restricted so that `explore` remains readonly even when the parent is a primary agent with broader permissions.
- [ ] Child model resolution follows `subagent.model ?? parent.model ?? default_per_role` with the one year deprecation and silent fallback reported in `run.started`.
- [ ] Multiple delegations in the same turn run in parallel through `errgroup` and cancellation on `chat_id` propagates from parent context to all children.
- [ ] Events for orchestrator and subagents are multiplexed on one run event stream with the shared envelope and `run.turn.completed` carries aggregated `usage` and `cost_usd`.
- [ ] The gateway resolves the execution team from the mandatory `chat.team_id` with no platform default team fallback and no per completion team override.
- [ ] A team contains only agents of its own project, and child completions inherit the project and key attribution of their parent turn.
- [ ] The native `cron` tool follows `tools_enabled` exposure and derived native permission gating for the orchestrator and subagents, and no agent gains direct SQL access through it.
- [ ] Streaming endpoints are served only under the canonical `/api/v1` prefix;
      legacy `/v1` paths are rejected without redirect for `POST` and streaming
      requests.

## Constraints and non goals

- This directive does not define the full autonomous task list mode with shared `TaskList` and iterative loops from the `agno` reference. The mandatory mode is `coordinate` where the leader decides.
- This directive does not define approval gates for human in the loop on tool calls. That is an extension of the tool executor to be added after foreground and background are complete.
- This directive does not allow operating system subprocesses for subagents. Goroutine plus `errgroup` plus `context` is mandatory.

## Open questions

- Should `subagent_depth` be raised to 2 for a primary product use case or kept at 1 until a nested delegation need is proven?
- Should the batch tool `delegate_tasks` be kept as a separate tool or removed in favor of emitting multiple `delegate_task` calls in one turn?
