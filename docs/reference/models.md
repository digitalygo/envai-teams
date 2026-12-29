# Models

Envai exposes two separate model catalogs on the control plane:

1. **`GET /api/v1/models`**: the large language model (LLM) and team catalog used by agent definitions (`POST /api/v1/agents`) and multi-agent chat execution.
2. **`GET /api/v1/images/models`**: the canonical image-generation model catalog used by `POST /api/v1/images/generations` (documented in [Image generation](../guides/image-generation.md)).

The two catalogs are separate surfaces with separate validation. An image model alias from `/api/v1/images/models` is not validated as an `agent_definition` model, and an LLM ID from `/api/v1/models` is not accepted by `/api/v1/images/generations`. Do not rely on the catalogs forming one global ID namespace.

## 1. Querying `GET /api/v1/models`

Fetch the LLM and team catalog with your bearer token:

```bash
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/models" \
| jq .
```

The response has three top-level keys:

- `object`: always `"list"`.
- `data`: array containing both available LLM catalog entries (`"type": "llm"`) and the active project's saved teams (`"type": "team"`, included when called with a project API key or a human session passing `X-Envai-Project-Id`).
- `defaults`: platform role defaults (`{ "orchestrator": "<model_id>|null", "subagent": "<model_id>|null" }`).

### `type: "llm"` entries

LLM entries come from the control plane's `models` table, filtered to chat-capable rows where `upstream_available = true`, `sunset_at` is `null` or in the future, and `architecture` is `null`, omits `output_modalities`, or includes `"text"` in `architecture.output_modalities`, ordered by `id`:

```json
{
  "id": "anthropic/claude-sonnet-4-5",
  "object": "model",
  "created": 1759190400,
  "owned_by": "anthropic",
  "type": "llm",
  "deprecated": false,
  "sunset_at": null,
  "display_name": "Anthropic: Claude Sonnet 4.5",
  "description": "Claude Sonnet 4.5 model.",
  "canonical_slug": "anthropic/claude-sonnet-4.5",
  "hugging_face_id": null,
  "context_length": 200000,
  "max_completion_tokens": 64000,
  "pricing": {
    "prompt": "0.000003",
    "completion": "0.000015"
  },
  "catalog_pricing": {
    "prompt": 3,
    "completion": 15
  },
  "architecture": {
    "input_modalities": ["text", "image"],
    "output_modalities": ["text"],
    "tokenizer": "Claude",
    "instruct_type": null
  },
  "supported_parameters": [
    "max_tokens",
    "temperature",
    "tools",
    "tool_choice"
  ],
  "default_parameters": {
    "temperature": 1
  },
  "reasoning": null,
  "knowledge_cutoff": "2025-07-01",
  "upstream_expiration_date": null,
  "alias_target": null,
  "is_moderated": false,
  "synced_at": "2026-10-15T12:00:00.000000Z"
}
```

### `type: "team"` entries

After the LLM rows, `.data` includes each team belonging to the resolved project (`id` and `team_id` formatted as `team_<ulid>`):

```json
{
  "id": "team_01j5abcdefghjkmnpqrstvwxyz",
  "object": "model",
  "type": "team",
  "owned_by": "envai",
  "team_id": "team_01j5abcdefghjkmnpqrstvwxyz",
  "created": 1792065600,
  "deprecated": false,
  "sunset_at": null
}
```

Team entries appear in `GET /api/v1/models` for discovery:

- When creating or updating an **agent definition** (`POST /api/v1/agents` or `PUT /api/v1/agents/{agent_id}`), `model` must be `null` or the `id` of an available chat-capable `type: "llm"` entry. Passing a `team_<ulid>` ID, a Decisions-only catalog row (such as `openai/gpt-6-luna-decisions`), or an unavailable model ID as an agent's `model` fails validation with `422 validation_error` (`The selected model is not available in the catalog.`).
- Catalog rows whose `architecture.output_modalities` contains `"decisions"` without `"text"` are stored in `models` so internal services (such as OpenRouter Decisions billing quotes and model-median reservations) can resolve and quote them. They are internal and quotable, not ordinary Chat-selectable models, so `GET /api/v1/models`, `defaults`, `AvailableCatalogModel`, and Chat runtime resolution exclude them while preserving legacy rows whose `architecture` is `null` or omits `output_modalities`.
- When creating a **chat** (`POST /api/v1/workspaces/{workspace_id}/chats`), pass your team's `team_<ulid>` ID in `team_id`.

Each LLM entry exposes a separate `cost_estimate` in EUR. This estimates the historical cost per request, not the per-million-token list price. Its `aggregate` combines eligible observations for that model. `by_reasoning` maps each observed, explicitly selected reasoning level to its own estimate; historical observations without a known level only contribute to the aggregate. An `available` estimate contains decimal strings `p25`, `p75` and `p95` and the P95-based cost `band`. An `insufficient_data` estimate has no range or band. A missing reasoning key has no per-level estimate; do not borrow the aggregate as a quote for that level. When the estimate service is unavailable `cost_estimate` is null, without turning a catalog response into an error. Team rows do not carry `cost_estimate`.

## 2. Selecting models for orchestrators and subagents

### Require tool-calling support (`"tools"`)

Orchestrator agents (`mode: "primary"`) use tool calling to invoke `delegate_task` when the resolved team has an eligible subagent, `set_chat_title` (unless the primary agent's `permissions.set_chat_title` is explicitly `false`), and any enabled client tools. Subagent members (`mode: "subagent"`) use tool calling for workspace knowledge (`read`, `list`, `stat`, `write`, `wiki_*`, `skill_*`), code execution (`execute`), server tools (`exa_search`, `exa_contents`, `calculator`, `convert_units`), and client tools.

When selecting a model from `GET /api/v1/models`, filter for non-deprecated `type: "llm"` entries that include `"tools"` in `supported_parameters`:

```bash
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/models" \
| jq '.data[]
  | select(.type == "llm" and (.deprecated | not) and ((.supported_parameters // []) | index("tools")))
  | {id, display_name, context_length, pricing}'
```

### OpenRouter reasoning effort

A managed OpenRouter agent may set config.reasoning_effort to default, none, minimal, low, medium, high, xhigh or max. Omit the field for upstream default behavior. A child uses its own configuration, not its parent's effort. Explicit levels are forwarded only on managed server-side requests and require support from the selected OpenRouter route. Client-inference plans keep their own settings. ATP v3 messages with an explicit exact model may supply `reasoning_effort`: omission preserves agent configuration, whereas `default` explicitly requests upstream default. The model catalog exposes `reasoning_efforts`, supported concrete levels based on upstream model metadata and curated route parameter support. An empty list means no verifiable concrete support; mandatory reasoning excludes `none`. Endpoint-specific level lists are not published, so the upstream route must still accept the selected parameter (no provider-parameter downgrade).

### Prohibited `max_tokens` agent configuration

On `POST /api/v1/agents` and `PUT /api/v1/agents/{agent_id}`, the optional `config` object accepts an arbitrary dictionary but explicitly forbids `max_tokens` (in any letter case). Do not assume that settings such as `temperature` or `timeout_seconds` are honored at runtime unless you have verified that behavior in your deployment. Token and iteration bounds are enforced at the turn level by the execution plane, not per agent definition.

## 3. Runtime model resolution cascade and deprecation

An agent definition's `model` field is nullable. At turn execution time, the Go gateway resolves the concrete LLM for each agent instance using a role-specific cascade against PostgreSQL:

### Orchestrator cascade

1. Per-turn requested exact model override (`model` in ATP v3 messages).
2. The orchestrator `agent_definition.model`.
3. The platform default for role `"orchestrator"` (`defaults.orchestrator` in `GET /api/v1/models`).

### Subagent (member) cascade

1. The member `agent_definition.model`.
2. The parent orchestrator's resolved effective model for the current turn.
3. The platform default for role `"subagent"` (`defaults.subagent` in `GET /api/v1/models`).

### Availability checks and silent fallback

At each step of the cascade, the gateway checks whether the candidate model exists in `models` with `upstream_available = true`, `sunset_at IS NULL OR sunset_at > now()`, and chat capability (`architecture IS NULL`, no `output_modalities` key, or `"text"` in `architecture.output_modalities`). Platform defaults in `models_defaults` and Go wiki startup checks (`WIKI_SUPERVISOR_MODEL`, `WIKI_SUBAGENT_MODEL`, `WIKI_FALLBACK_SUBAGENT_MODEL`, `WIKI_SUMMARY_MODEL`, and `WIKI_INBOX_PROPOSER_*_MODEL`) enforce the same chat-capability check so Decisions-only catalog rows are never selected for Chat execution:

- **Deprecated models (`deprecated: true`)**: remain available and selectable until their `sunset_at` timestamp passes.
- **Unavailable or sunset models**: if an agent's configured `model` has become upstream-unavailable or passed `sunset_at` since the agent was created, the gateway silently skips it and falls back to the next candidate in the cascade.
- **Observed effective model**: every `agent.started` event on the ATP stream reports the actual resolved `model` in `data.model`.
- **Missing root default**: if no orchestrator candidate is available and the platform default for the orchestrator role is unset in `models_defaults`, the turn fails with `turn.failed` (`data.code: "model_resolution_failed"`).
- **Unresolved child model**: if a delegated child's model cannot be resolved, `delegate_task` returns a structured tool error to the orchestrator, which can continue the turn instead of the whole turn failing.

## 4. Availability, pricing metadata, and catalog sync

- **Catalog presence is not an upstream quota guarantee**: appearing in `GET /api/v1/models` means the model was available in OpenRouter when the catalog was last synchronized. It does not guarantee that the deployment's OpenRouter account currently has credit budget, provider key access, or rate-limit capacity for that model. If the upstream provider rejects a fatal orchestrator call during a turn, the gateway closes the turn with `turn.failed` (`data.code: "provider_error"`). A rejected child request is returned to the orchestrator as a tool error, and a failed title request falls back to a generated title.
- **Pricing metadata**: LLM pricing is upstream metadata (per token) kept separately from catalog_pricing, which contains numeric tariffs **per million tokens**, or null when the curated catalog provides no tariff. Consumers calculate each token component as token count × rate ÷ 1,000,000. The separate cost_estimate concerns historical request costs in EUR, not list prices per million.
- **Operator-managed synchronization**: models:sync-openrouter loads the GitHub catalog from digitalygo/envai-teams-models at main by default, including in self-hosted installs. Set ENVAI_MODEL_CATALOG_REPOSITORY (for example acme/team-models) and optionally ENVAI_MODEL_CATALOG_REF to use a different public GitHub repository or revision. Sync discovers openrouter model files at one immutable Git commit, then intersects their IDs with the deployment account’s OpenRouter model list and reads matching endpoint limits and capabilities for restricted entries. An empty routing.only adds no catalog provider restriction; separately protected flows retain their own protections. Decisions and the built-in Wiki summary remain internal. Failed catalog fetches, invalid snapshots and unconfirmed shrinkage leave the last database snapshot intact.
