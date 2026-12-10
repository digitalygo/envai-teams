---
type: integration
priority: high
area: orchestration
---

# Team orchestration with delegate task tool

## Purpose and context

Envai AaaS must execute a team of agents with a single orchestrator that plans, delegates and synthesizes results. The architecture was derived from two external references: the `agno` `Team` pattern where the leader delegates through tools and the `opencode` `task` tool where delegation creates a child session with permission and model inheritance. This directive defines the mandatory implementation for team definition, the single delegation tool exposed to the orchestrator large language model, foreground and background execution modes, and the runtime guarantees for depth, permissions, model resolution, concurrency, cancellation and streaming. It complements `docs/envai-aaas-orchestrazione.md` and the monorepo contracts in `packages/contracts/`.

Ownership authority: [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) prevails. Teams, agent definitions, and chats belong to a project, and every statement below that scopes them to a user is read as project scope.

Status: the per turn model override, the `selectable` flag and the new model errors in this directive and in the linked [streaming interface directive](../streaming/DRC-envai-aaas-streaming-interface.md#per-turn-model-override) and [chat execution model directive](../streaming/DRC-envai-aaas-chat-execution-model.md#per-turn-model-override-lifecycle) are implemented in source for ENVAS-104 and verified only with hermetic tests and fake providers. Nothing here claims production, deployed or live provider verification. Unchanged by the feature: the global provider-backed llm catalog of `GET /api/v1/models`, omitted `model` using the configured or default cascade, `strict_model` pinning the configured root with `422 strict_model_unavailable`, and an interrupted paid turn never being rerun automatically (the durable terminal outcome is the existing completion `terminal_snapshot` when recorded, not a replayed terminal SSE frame). The public messages handler accepts the optional `model` next to `message`, `attachment_ids` and `strict_model`, and the Teams catalog syncs OpenRouter `/models/user`. The internal model route abstraction is implemented with only OpenRouter active, through an identity map. No native OpenAI or DeepSeek adapter, no provider parameter, no public provider selector, no operator configurable routing policy and no automatic cross provider failover exist, and all of them remain future work.

## Actors and roles

- **Orchestrator**: large language model that owns planning and synthesis. It is the only agent that can call `delegate_task`. It sees the full `workspace_id` and `chat_id` context and decides which team members to involve for the current turn.
- **Subagent**: specialized agent such as `explore`, `general` or `coder` that executes one task and returns a single final message. Subagents are defined with `name`, `system_prompt`, `model` optional, `mode` (`primary` or `subagent`) and `permission` rules. Products of this directive treat `mode: subagent` as invocable only through `delegate_task`, not selectable as the default agent.
- **Gateway**: Go service in `apps/execution-plane/internal/orchestrator` and `apps/execution-plane/internal/subagent` that intercepts `delegate_task` calls, validates depth and permissions, resolves the model, creates a child completion record, launches the subagent in a goroutine, and routes results back to the orchestrator.
- **API client**: a project API key holder that sends `POST /api/v1/atp/v3/chats/{chat_id}/messages` and receives a multiplexed stream that distinguishes orchestrator and subagent events through the `agent` envelope.

## Implementation requirements

### Team definition

- The team definition is persisted in Postgres under `apps/control-plane` and owns `{orchestrator, members: [researcher, coder, explore, ...]}`. Every member record must carry `name`, `system_prompt`, `mode`, `permission` and optional `model`. Product code must forbid exposing `MAX_TOKENS` on agent definitions.
- A team contains only agents of its own project, and the orchestrator and every member must belong to that project. The catalog `GET /api/v1/models` is global for models, and its `team_<ulid>` entries list only the teams of the caller's project. Team selection happens at chat creation through a mandatory `team_id` on `POST /api/v1/workspaces/{workspace_id}/chats`; at runtime the gateway resolves the team from `chat.team_id` and errors when it is absent. Completion requests must not accept a per completion team override. The concrete large language model for each agent is resolved at completion time as defined in Model resolution below.

### Single delegation tool

- For ordinary chat root turns, when the resolved team has at least one eligible subagent, the orchestrator must see exactly one tool named `delegate_task` with required fields `description`, `prompt`, `subagent_type` and optional fields `task_id` and `background`. When the resolved team has no eligible subagent, the ordinary chat root orchestrator must see no `delegate_task` tool and must answer directly. Managed runners (such as wiki maintenance) remain separate and are unaffected by this rule. An explicit batch variant `delegate_tasks` with `tasks: [{description, prompt, subagent_type}]` is optional. The tool description must instruct the model to choose diverse subagent types for independent tasks and to avoid duplicating delegated work.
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

### Model identity and client catalog formats

This section is the canonical owner of model identity, catalog and resolution semantics for text large language models only. Images are out of scope, and this section adds no image catalog. The Envai model list repository (1-1-3) is a data format reference for Envai clients only. It never restricts Envai Teams, and Teams has no runtime dependency on its availability.

- **Identity**: for the current OpenRouter backed integration, a source `provider_code` maps to the Teams llm `id` of `GET /api/v1/models` and to the `model` string of the override, as one exact string that is also the outgoing OpenRouter model id. This equality is scoped to the current OpenRouter route. The implemented internal route separates three values: the logical public model id, the adapter provider key, and the upstream requested model id. The only active mapping is the OpenRouter identity map, which sends the public id unchanged as the upstream id with provider key `openrouter`, and `owned_by` stays the model vendor, not the execution provider. Tests cover a fake nonidentity mapping only. A future native mapping is an explicit internal mapping and is never inferred from a label or by blindly stripping prefixes. Examples only: `z-ai/glm-5.3-flash` (provider folder `zai`, not `z-ai`, in [zai/models.json](https://github.com/digitalygo/1-1-3-envai-model-list/blob/d969ca3eafc2a56b8d9f041268342cc1ea2560e3/zai/models.json)) and `qwen/qwen3.8-flash` (provider folder `alibaba`, not `qwen`, in [alibaba/models.json](https://github.com/digitalygo/1-1-3-envai-model-list/blob/d969ca3eafc2a56b8d9f041268342cc1ea2560e3/alibaba/models.json)). The links are pinned to revision `d969ca3eafc2a56b8d9f041268342cc1ea2560e3`, describe the data format and carry no authority over Teams.
- **Client fields**: the source `name` is a client facing label and need not override the Teams `display_name`. `internal_code` (`openrouter/...`) is a composite client internal key. It is not a public model id, is not accepted by Teams and is not automatically stripped. Folder derived ids, family shorthand, case folding, arbitrary names, `canonical_slug` or `alias_target` translation, automatic latest resolution and successor redirects are never applied by Teams.
- **Guarantee**: the identity guarantees the exact upstream route id, not immutable weights for nondated vendor routes.
- **Provider spelling**: a provider may answer with a different canonical model spelling. The gateway keeps the requested id separately and records the actual response model unchanged. It never falsifies the observation and never treats a spelling difference as an authorized model reroute.
- **Routing**: an explicit override carries no candidate array, no alternate model and no provider request field. The `model` field cannot carry provider or upstream host overrides. The platform fixed-origin and trusted-provider policy is unchanged. The same model ID can be served by approved providers without different-model fallback. Provider and host selection is never client controlled and no provider request field is added. The existing trusted OpenRouter serving provider ceiling is unchanged, and an explicit override gets no alternative model or fallback. Only the implementation abstraction exists, not an operator configurable routing policy or automatic cross provider failover. Route, provider key and upstream id metadata stay internal. The gateway never invents an observed model: an unknown actual response model stays omitted, and a provider alias is recorded as observed, never normalized to the requested id. `requested_model` remains the selected logical model, identical to the upstream id for OpenRouter billing. Reuse of the image driver architecture for llm is not decided here.

### Catalog exposure and client filtering

- **Exposure**: `GET /api/v1/models` exposes the full provider-backed llm catalog globally under the existing access policy, plus the project scoped `team_<ulid>` entries. There is no product allowlist. The existing API availability filtering and the separate image models are unchanged, and this directive promises no execution for unknown or unavailable models.
- **Client metadata**: the 1-1-3 `default_model`, retirements and successions, product price tiers and names are optional client metadata. They are never Teams role defaults, selection authority or billing truth. A model absent or retired in a client list is not hidden or rejected by Teams. Teams availability is its own `upstream_available` and `sunset_at` metadata plus the runtime capability and context guards.
- **No list ingestion**: Teams does not import, validate, share or require a snapshot of the 1-1-3 list, has no GitHub dependency and exposes no endpoint to post or upload a list. Missing client list data never produces a Teams error.
- **`selectable` flag**: `GET /api/v1/models` keeps the current global catalog, the project filtered `team_<ulid>` entries and the role defaults, and adds a boolean `selectable` on llm entries as technical guidance. The value is true only when the runtime `upstream_available` is true, `sunset_at` is null or in the future, and base text output and tool support are known. Entries are not filtered by the flag and may remain listed as not selectable. A compatible model missing from the Envai list stays usable in Teams. A missing price alone does not disqualify a model, as the [company credit and spend limits directive](../billing/DRC-company-credit-and-spend-limits.md) defines.
- **Client use**: a client may apply its own 1-1-3 curated subset and display labels, and sends the `id`. That curation is not a compulsory global policy. A stale or missing `selectable` flag is guidance, never permission, because the gateway evaluates every request itself. The flag does not promise that every history or attachment fits: the per turn context, modality and required feature guards still run.
- **Scope limits**: selection never broadens provider accounts or authorization scopes. Execution with `model` omitted is never narrowed by the selectable flag.

### Model resolution

- **Availability**: a model is currently available when `upstream_available` is true and `sunset_at` is null or in the future. `deprecated` alone does not make a model unavailable. No release age, such as one year after release, defines availability and no new automatic retirement period exists.
- **Omitted `model`, not strict**: the configured and default cascade preserves current normal behavior with separate availability-aware resolution for root and child agents. Null-coalescing (`??`) is not an availability test; each step is evaluated for availability.
  - For the root orchestrator, resolution follows `configured orchestrator model -> orchestrator platform default` from `GET /api/v1/models`. When the configured orchestrator model is absent or unavailable, execution falls back to the orchestrator platform default. An omitted `model` never falls back to client metadata such as `default_model` from the 1-1-3 list.
  - For child subagents, resolution follows the separate availability-aware cascade `configured child model -> effective parent model -> subagent platform default` from `GET /api/v1/models`.
  - All selected effective model IDs (for both root orchestrator and child subagents) are reported on `agent.started.model`, never on `run.started`.
- **Strict or explicit override**: `strict_model: true` without `model` pins the exact configured root and returns the existing `422 strict_model_unavailable` if the configured model is missing, unavailable or unverifiable. An explicit `model` is always exact, even when `strict_model` is omitted or false, and fails with a typed model error instead of falling back. With both, the explicit model is pinned and the configured root is not also required.
- **Children**: an explicit override does not make children strict. The existing child cascade `configured child model -> parent effective model -> subagent default` stays availability aware, so a child with no configured model inherits the pinned model and a child with a configured model keeps it. Child configurations are never rewritten.

### Per turn model override semantics

The wire contract (field, errors, precedence, idempotency, events) lives in the [streaming interface directive](../streaming/DRC-envai-aaas-streaming-interface.md#per-turn-model-override) and the turn lifecycle in the [chat execution model directive](../streaming/DRC-envai-aaas-chat-execution-model.md#per-turn-model-override-lifecycle). Resolution semantics owned here:

- `model` pins the root for every ordinary orchestrator call of the admitted turn, including tool continuations and synthesis.
- Independent auxiliary calls such as compaction and title generation keep their own model policy and true cost attribution.
- The override never mutates the team, agent or chat cached default, and never applies to another turn.
- An explicit override never changes the chat team, which is fixed at creation.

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
- **Explicit model becomes unavailable after admission**: the provider race or failure follows the existing sanitized provider and `turn.failed` terminal contract with partial accounting. No substitute model is used and not every upstream outage is promised to fail before admission.
- **Model absent or retired only in a client list**: it is not rejected for that reason. A runtime available, compatible model stays executable and no successor model is substituted.
- **Child with a configured model while the root is overridden**: the child keeps its configured model when available and otherwise follows the existing availability aware cascade.

## Acceptance criteria

- [ ] The team definition is persisted in `apps/control-plane` and, for ordinary chat root turns, the orchestrator sees exactly one tool named `delegate_task` with the fields defined above when the resolved team has at least one eligible subagent, and sees no `delegate_task` tool when it has none (managed runners remain separate).
- [ ] Foreground delegation creates a child completion with `parent_completion_id`, validates depth and permissions, launches the subagent in a goroutine, waits, and returns `<task><task_result>` as the tool result before the orchestrator synthesizes.
- [ ] Background delegation closes the tool immediately with `state=running`, keeps a wait goroutine that injects a synthetic `state=completed` message into the parent queue, and does not require polling.
- [ ] The same `task_id` resumes the same subagent session with prior history while a new delegation without `task_id` creates a fresh child.
- [ ] Subagent permissions are derived and restricted so that `explore` remains readonly even when the parent is a primary agent with broader permissions.
- [ ] Omitted `model` without strict keeps the separate root and child availability-aware cascades with availability defined as `upstream_available` and `sunset_at` null or in the future, `deprecated` alone is not unavailable, all selected effective model IDs are reported on `agent.started.model` and no release age rule applies.
- [ ] When configured root A is available in the scenario, turn A without `model` runs on configured root A, an explicit `model` B on the next turn pins B for every orchestrator call of that turn including continuations and synthesis, and a following turn without `model` runs on configured root A again with no cached default mutated.
- [ ] A turn with explicit B followed by a turn with explicit C uses C only, and pre-admission rejected overrides leave no contamination of later turns.
- [ ] `strict_model` true without `model` pins the configured root, `strict_model` true or false or omitted with `model` pins the explicit model, and unavailability fails with `strict_model_unavailable` or the typed model error, never a fallback.
- [ ] Children with no configured model inherit the pinned parent effective model, children with a configured model keep it, availability aware fallback applies to children, and no child configuration is rewritten.
- [ ] In the current OpenRouter integration identity is the exact `provider_code` string: `z-ai/glm-5.3-flash` and `qwen/qwen3.8-flash` are selected by id, while `openrouter/...` internal codes, folder or family names, case variants, `canonical_slug` and `alias_target` never resolve; valid exact IDs still work even if retired only in a client list, with no automatic rewriting or redirect from predecessor to successor.
- [ ] The full provider-backed llm catalog is exposed independent of any client list, and a model outside the 1-1-3 list is executable when known, available and compatible.
- [ ] A predecessor removed by a client succession list but still runtime available stays executable, and a model retired only in a client list is not rejected, with no silent successor model substitution.
- [ ] Missing 1-1-3 data never yields `503`: `model_catalog_unavailable` appears only when the Teams catalog itself is unreadable.
- [ ] A client can map `provider_code`, `name` and `internal_code` without Teams curation, `GET /api/v1/models` marks `selectable` only for runtime available, nonexpired and base text and tool capable llm entries without filtering the others, and a stale `selectable` flag grants no permission.
- [ ] The gateway resolves every llm request through the internal router, and an abstract adapter interface test with a fake nonidentity mapping shows the logical model id and the upstream request id are separate, without shipping a native adapter.
- [ ] The active configuration contains only the OpenRouter route with identical public and upstream ids, no public provider selector or provider request field exists, and `owned_by` stays the vendor.
- [ ] A TOCTOU upstream failure after admission ends the turn through the sanitized terminal contract with partial accounting and no substitute model.
- [ ] A resident connection-only reconnect or a supported client tool pause preserves the pinned model (approvals are `409` not implemented and not delivered by ENVAS-104), an interrupted paid turn is never rerun or replayed, and the next turn is normal under the existing durable admission locks.
- [ ] Usage and cost reflect the actual provider response model and observed cost, and a provider spelling difference neither rewrites the requested id nor triggers a duplicate paid call.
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
- Which native provider adapters, such as OpenAI or DeepSeek, and which explicit internal mappings will be added after the OpenRouter only abstraction, and under what separate approval? No such adapter, public provider selector or routing policy is defined here.
- Should the batch tool `delegate_tasks` be kept as a separate tool or removed in favor of emitting multiple `delegate_task` calls in one turn?

## Smidja device-originated client inference simulator (prospective)

Status: bounded local-only simulator orchestration implemented in `apps/execution-plane/internal/orchestrator/client_inference.go`, `child.go`, `delegate.go`, `detached.go`, `loop.go`, `runtime.go`, `chattitle.go`, `compact.go`, and `strict_model.go`. Microservices, cross-repo integration, staging, and production rollout or enabling are not verified (cross-repo tests are pending user review), and nothing here claims OpenAI or ChatGPT account credentials, real device authentication, or product completion.

- **Single orchestrator**: there is no second orchestrator. Bound client-inference turns run through the same `orchestrator.Runtime` and `chat.Chat` turn loop, with `ClientInference` attached to `CompletionRequest`.
- **Root and foreground child model routing**:
  - When `root_source` is `"chatgpt_plan"`, `root_model` is required and root orchestrator inference routes over the bound live WebSocket provider without Teams catalog validation, context compaction, or LLM title generation (using the deterministic fallback title). Device inference incurs no provider credit holds and is not charged in the billing ledger; other normal platform costs (such as Sprite execution when used) still apply under normal project rules.
  - When `root_source` is `"project"`, root orchestrator inference uses normal server-side provider resolution and project billing (`root_model` validated if provided, or `strict_model` when omitted).
  - Foreground subagents configured with `config.smidja_plan_model` route their inference over the bound live WebSocket provider using `config.smidja_plan_model` with no charged device inference in the ledger. Foreground subagents without `config.smidja_plan_model` use the ordinary server-side provider and `ResolveMemberModel` (with no inherited plan model) and normal project billing. Malformed `smidja_plan_model` or a missing live WebSocket channel fails closed with `client_inference_unavailable`.
- **Bound initiator and safe native tool flow**: an orchestrator or subagent configured with `smidja_plan_model` requires the bound WebSocket initiator. Only safe native, knowledge, and code tools run on bound turns. External client tools, `steer`, queued or synthetic deliveries, background and detached plan delegations, and native file attachments are excluded and rejected with `client_inference_unavailable`.

## Local-first server operations and per-agent routing (authorized extension)

Status: authorized by explicit user decision for local-only extensions. Deterministic one-shot `LocalOperation` execution, per-agent expectation/permission helpers (`ValidateDelegateExpectation`, `ValidateLocalOperationAgainstTeam`, `(*turnState).derivePermissions` delegating to `subagent.DeriveSubagentPermission`), gateway HTTP/WebSocket handlers (`POST /api/v1/atp/v3/chats/{chat_id}/local-operations`, `GET /api/v1/atp/v3/chats/{chat_id}/local-delegations`), `turn_proof` / `X-Envai-Turn-Proof` binding on `tool-output`, and both `local_first_operations` and `local_first_delegations` capability markers are implemented in `apps/execution-plane/internal/orchestrator/local_operation.go`, `internal/orchestrator/local_delegation.go`, `internal/chat/local_operation.go`, `internal/chat/local_delegation.go`, `internal/gateway/local_operations.go`, `internal/gateway/local_delegations.go`, and `internal/gateway/handlers.go`. No staging rollout, production activation, eligibility, or real OAuth authority is claimed.

- **Deterministic rootless turn for server operations**: direct whitelisted native tools and project-hosted foreground `delegate_task` run through `orchestrator.Runtime.executeLocalOperationTurn` without root model resolution, root provider calls, root credit holds, chat title generation, or compaction calls. No local model history or streamed local tokens are accepted.
- **Per-agent catalog and expectation checks**: each team member resolves from its per-agent configuration (`config.smidja_plan_model` for client-executed subagents vs `model` for project-executed subagents). `delegate_task` requires `expected_source` (`"client"` or `"project"`) and `expected_model`, failing closed with `409 local_operation_conflict` on mismatch (`ErrLocalExpectationMismatch`). Optional `member` on native tools gates direct execution against `(*turnState).derivePermissions` (delegating to `subagent.DeriveSubagentPermission`) instead of only root orchestrator permissions.
- **Client-executed child isolation and `turn_proof` binding**: delegating to a client subagent (`config.smidja_plan_model`) never runs inference on the server and returns a content-free `client_assignment` descriptor (`200 OK`) on `POST .../local-operations`, or, when a project parent delegates to a client child, exchanges a content-free `done` receipt (`id`, `status`: `completed` | `failed`) over the `GET .../local-delegations` WebSocket. Optional `turn_proof` on `begin` (`32..128` chars from `[A-Za-z0-9_-]`) is hashed server-side with SHA-256 without logging, revoked when the socket closes or the turn ends, and required via `X-Envai-Turn-Proof` on `POST .../tool-output` during that turn. The local PC produces its own provider requests rather than sending tokens, automatic local results, or private context to Teams.
- **No server shell on client; signed reviewer reads**: client-owned shell access is never granted to the server; raw command execution (`execute`), raw file reads/writes, and `exa_contents` are rejected on `POST .../local-operations`. A server-side reviewer that needs an approved local file read or git diff uses an explicit, signed `kind: "client"` tool verified against `/.well-known/jwks.json`, returning only user-approved output through `POST /api/v1/atp/v3/chats/{chat_id}/tool-output`. Projected events and receipts are observational only, not a command queue.
