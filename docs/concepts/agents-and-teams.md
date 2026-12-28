# Agents and teams

In Envai Teams, you configure individual agent blueprints (`agent_definition`) and combine them into coordinated `team` resources through the control plane (`POST /api/v1/agents` and `POST /api/v1/teams`). When a chat turn runs on the execution plane, the gateway loads the team bound to that chat and runs its orchestrator and delegated subagents as concurrent goroutines.

## Ownership and isolation

Every `agent_definition` (`agt_<ulid>`) and `team` (`team_<ulid>`) belongs to a project (`prj_<ulid>`), not to the individual user who created it:

- Agent and team `name` values must be unique within the project.
- Definitions belonging to another project are isolated: direct requests for a foreign agent or team return `404 Not Found` without leaking existence, and foreign IDs referenced in a request body (`orchestrator_id` or `members[].agent_definition_id`) are rejected with `422 Unprocessable Entity`. See [Companies, projects, and principals](tenancy.md) and [Errors reference](../reference/errors.md).
- Human session requests on `/api/v1/agents` and `/api/v1/teams` must supply `X-Envai-Project-Id: prj_<ulid>`; project API keys derive the project from the token's `sub` claim.
- Deleting an agent definition is rejected only while it is the orchestrator of a team. Deleting a member agent is allowed and removes its team membership rows. Deleting a team is rejected while active chats are still bound to it.

## Agent modes: primary versus subagent

Every agent definition requires a `mode` field (`"primary"` or `"subagent"`):

| Mode | Purpose | Built-in server tools |
| --- | --- | --- |
| `primary` | Team orchestrator (`orchestrator_id` on a team). Plans the turn, coordinates work, and synthesizes the final response for the user. | `delegate_task` (with an eligible subagent), `set_chat_title` (enabled by default), and the utilities below |
| `subagent` | Specialist member on a team (`members[]`). Executes a focused task delegated by the orchestrator and returns its final output to the parent loop. | Never receives `delegate_task` (at default depth `1`) or `set_chat_title` |

Agent definitions never expose a `MAX_TOKENS` setting. Context compaction thresholds and loop iteration limits are enforced per turn by the execution plane, not per agent definition.

## Team structure and `delegate_task` resolution

A `team` pairs exactly one `primary` agent (`orchestrator_id`) with zero or more `members`:

```json
{
  "name": "product-research-team",
  "orchestrator_id": "agt_01J8ZQ4M7N2K5P9R3T6V8X0A1B",
  "members": [
    {
      "agent_definition_id": "agt_01J8ZQ4M7N2K5P9R3T6V8X0C2D",
      "role": "writer"
    }
  ]
}
```

Keep two rules in mind when assembling teams and writing orchestrator prompts:

- Only team members whose agent definition has `mode: "subagent"` are exposed to the orchestrator's `delegate_task` tool. The orchestrator itself cannot appear in `members`. When the resolved team has no eligible subagent, the orchestrator is not offered `delegate_task` at all and answers directly.
- When the orchestrator calls `delegate_task(description, prompt, subagent_type, task_id?, background?)`, the gateway resolves `subagent_type` against the member agent definition's exact `name` (for example `starter-writer`), not the member entry's `role` label (`writer`). Use `role` as a human-readable membership label, and reference the member's `name` whenever a prompt instructs the orchestrator which `subagent_type` to call.

### Foreground and background delegation

- Foreground delegation (`background: false` or omitted) blocks the orchestrator's tool call while the child subagent runs its LLM and tool loop, then returns `<task id="cmpl_..." state="completed"><task_result>...</task_result></task>` to the orchestrator so it can synthesize a final answer. If the orchestrator emits multiple `delegate_task` calls in the same step, the gateway runs them in parallel (`errgroup`) and collects their results.
- Background delegation (`background: true`) returns `<task id="cmpl_..." state="running">Background task started...</task>` immediately so the orchestrator can continue working. When the child finishes, the gateway injects a synthetic completion message into the parent chat queue (`state="completed"`).
- Passing `task_id` set to the completion ID (`cmpl_<ulid>`) of a child that is still running sends an update to that running child. It cannot resume a completed task from history: a `task_id` that is not an active runnable task returns the structured tool error `task_not_active`.
- Delegation depth is guarded by a configured `subagent_depth` (default `1`), which allows `orchestrator -> subagent` delegation. Child agents are not given `delegate_task`, so do not design teams that rely on nested delegation.

## Single user-facing authority and multiplexed stream events

The orchestrator is the sole user-facing authority in a team: only the orchestrator owns the turn lifecycle, updates the chat title, and produces the synthesized final answer for the user.

At the wire level, however, the ATP v3 SSE stream (`GET /api/v1/atp/v3/chats/{chat_id}/events`) is a multiplexed stream of the entire team's activity:

- Both the root orchestrator and every delegated child subagent emit `agent.started`, `agent.text.delta`, `agent.text.done`, `agent.tool.*`, and `agent.done` events on the chat stream.
- Every agent-scoped event carries `agent: { instance_id, name, role, parent_id }`.
- The root orchestrator has `role: "orchestrator"` and `parent_id: null`.
- Delegated subagents carry the team member's `role` label (for example `writer`), or `leaf` when the member has no role, and `parent_id` set to the parent orchestrator's `instance_id`. Classify an event as root or child by `agent.parent_id`, not by the `role` string.

Child text deltas are visible on the SSE stream as the child works. If your client UI wants to display only the orchestrator's user-facing response in the main transcript (while showing subagents in collapsible activity cards or hiding them), filter `agent.text.delta` and `agent.text.done` on `agent.parent_id == null`.

## Model selection cascade

When a turn starts or a subagent is delegated, the Go gateway resolves the effective model from the synced catalog (`GET /api/v1/models`), silently skipping any candidate that is unavailable upstream or past its `sunset_at` timestamp.

For the root orchestrator (`ResolveOrchestratorModel`), the gateway checks candidates in this order:

1. Per-request override (when provided internally)
2. `model` configured on the orchestrator's `agent_definition`
3. Platform default for the `"orchestrator"` role (`defaults.orchestrator` in `GET /api/v1/models`)

For a delegated subagent (`ResolveMemberModel`), the gateway checks candidates in this order:

1. `model` configured on the member subagent's `agent_definition`
2. The parent orchestrator's effective resolved model for the current turn
3. Platform default for the `"subagent"` role (`defaults.subagent` in `GET /api/v1/models`)

If no root orchestrator candidate is available and no valid platform default exists, the turn fails with code `model_resolution_failed`. If a delegated child's model cannot be resolved, the `delegate_task` call returns a structured tool error to the orchestrator, which can continue the turn (for example by choosing another member or answering itself) instead of the whole turn failing. See [Models reference](../reference/models.md) for catalog filtering and deprecation rules.

## Orchestrator utilities

The orchestrator can use `execute`, `exa_search`, `exa_contents`, `calculator`, and `convert_units` directly, even on a team without subagents. They are enabled by default for the orchestrator; set the corresponding existing permission (`execute`, `websearch`, `webfetch`, `calculator`, or `unit_converter`) to `false` to disable each one. The default does not grant subagents any new permissions.

Each orchestrator `execute` call uses a fresh, isolated Sprite and does not share its files with later calls, subagents, or the workspace. Exa and Sprite require configured credentials and retain the platform's existing billing and usage checks. Calculator and unit conversion are local computations.

## Chat title permission

The primary orchestrator's `permissions.set_chat_title` controls runtime title management. The key is optional and defaults to enabled (omitted, JSON boolean `true`, or a non-boolean legacy value). Set it to the JSON boolean `false` on the agent definition through `POST /api/v1/agents` or `PUT /api/v1/agents/{agent_id}`:

```json
{
  "permissions": {
    "set_chat_title": false
  }
}
```

For an existing agent, preserve its other permission keys when submitting this object. In the Console agent editor, use **Permessi → Può impostare il titolo automatico della chat**. The switch is disabled for subagents and when the raw permissions JSON cannot be safely edited.

This disables automatic title inference and fallback updates, removes the built-in `set_chat_title` tool from the model's available tools, and denies runtime calls to that tool with `permission_denied` on turns using this primary agent. A chat's existing title is left unchanged, including a missing title. Subagents never receive the title tool, regardless of their own permission. The control affects runtime title management only; authorized callers can still set an initial title on chat creation or manually update it. Clients can discover support for this runtime opt-out and the initial title field via `agent_set_chat_title_permission` in ATP v3 capabilities.

## Tool permissions: built-in intersection versus client tools

Envai Teams applies different authorization rules to built-in platform tools and project-registered client tools:

- Built-in tools (`kind: "server"`, `"knowledge"`, or `"code"`): a delegated subagent's built-in permissions are derived by intersecting the parent orchestrator's permission set with the child subagent's permission set. Primary-only tools (`delegate_task`, `set_chat_title`) are always stripped from subagents, and `todowrite` and `task` are denied unless explicitly enabled on the child. A subagent can never gain broader built-in permissions than its parent.
- Client tools (`kind: "client"`): authorized directly per `agent_definition` without parent-child intersection. An agent (orchestrator or subagent) can invoke a client tool if and only if `{ "name": "<tool_name>" }` appears in that agent definition's `external_tools_enabled` list and the owning project has registered `<tool_name>` via `POST /api/v1/tools`. If a subagent should not call a client tool, omit it from that subagent's `external_tools_enabled`.

See [Client tools guide](../guides/client-tools.md) and [Workspace knowledge guide](../guides/workspace-knowledge.md) for configuring both tool categories.
