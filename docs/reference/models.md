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

## 2. Selecting models for orchestrators and subagents

### Require tool-calling support (`"tools"`)

Orchestrator agents (`mode: "primary"`) use tool calling to invoke `delegate_task` when the resolved team has an eligible subagent, `set_chat_title`, and any enabled client tools. Subagent members (`mode: "subagent"`) use tool calling for workspace knowledge (`read`, `list`, `stat`, `write`, `wiki_*`, `skill_*`), code execution (`execute`), server tools (`exa_search`, `exa_contents`, `calculator`, `convert_units`), and client tools.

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

### Prohibited `max_tokens` agent configuration

On `POST /api/v1/agents` and `PUT /api/v1/agents/{agent_id}`, the optional `config` object accepts an arbitrary dictionary but explicitly forbids `max_tokens` (in any letter case). Do not assume that settings such as `temperature` or `timeout_seconds` are honored at runtime unless you have verified that behavior in your deployment. Token and iteration bounds are enforced at the turn level by the execution plane, not per agent definition.

## 3. Runtime model resolution cascade and deprecation

An agent definition's `model` field is nullable. At turn execution time, the Go gateway resolves the concrete LLM for each agent instance using a role-specific cascade against PostgreSQL:

### Orchestrator cascade

1. Per-turn requested model override (internal runtime field; public `POST /api/v1/atp/v3/chats/{chat_id}/messages` accepts only `message` and does not expose a per-message model override).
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
- **Pricing metadata**: the `pricing` field on `type: "llm"` entries (and `price_classes` on `GET /api/v1/images/models`) is upstream catalog metadata and may be `null` or contain string/object rate descriptors. It is informational and is not a customer invoice.
- **Operator-managed synchronization**: API consumers never supply an `OPENROUTER_API_KEY` or run catalog sync commands. On self-hosted deployments, the operator runs `models:sync-openrouter`, which queries the authenticated OpenRouter endpoint `GET /models/user` (with `Authorization: Bearer $OPENROUTER_API_KEY`, `limit`, `offset`, and `output_modalities=all`) and keeps models locally where `architecture.output_modalities` includes `"text"` or `"decisions"`. Decisions-only entries remain internal and quotable for Decisions calls without appearing in `GET /api/v1/models` or ordinary Chat selection. If an upstream fetch, pagination check, snapshot validation, or shrink confirmation fails, synchronization aborts before the database write transaction and preserves existing `models` rows and their current `upstream_available` availability; see [Deployment](../self-hosting/deployment.md) and [Configuration reference](../reference/configuration.md).
