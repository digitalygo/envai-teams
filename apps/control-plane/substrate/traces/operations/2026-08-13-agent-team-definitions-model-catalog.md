---
status: completed
created_at: 2026-08-13
files_edited:
  - apps/control-plane/database/migrations/2026_08_11_000001_create_agent_definitions_table.php
  - apps/control-plane/database/migrations/2026_08_11_000002_create_teams_table.php
  - apps/control-plane/database/migrations/2026_08_11_000003_create_team_agents_table.php
  - apps/control-plane/database/migrations/2026_08_11_000004_add_team_foreign_key_to_chats_table.php
  - apps/control-plane/database/migrations/2026_08_11_000005_create_models_table.php
  - apps/control-plane/database/migrations/2026_08_11_000006_create_models_defaults_table.php
  - apps/control-plane/app/Models/AgentDefinition.php
  - apps/control-plane/app/Models/Team.php
  - apps/control-plane/app/Models/TeamAgent.php
  - apps/control-plane/app/Models/LlmModel.php
  - apps/control-plane/app/Models/ModelDefault.php
  - apps/control-plane/database/factories/AgentDefinitionFactory.php
  - apps/control-plane/database/factories/TeamFactory.php
  - apps/control-plane/database/factories/LlmModelFactory.php
  - apps/control-plane/database/factories/ModelDefaultFactory.php
  - apps/control-plane/app/Actions/v1/Agent/DeleteAgentAction.php
  - apps/control-plane/app/Actions/v1/Agent/GetAgentAction.php
  - apps/control-plane/app/Actions/v1/Agent/IndexAgentAction.php
  - apps/control-plane/app/Actions/v1/Agent/StoreAgentAction.php
  - apps/control-plane/app/Actions/v1/Agent/UpdateAgentAction.php
  - apps/control-plane/app/Http/Requests/v1/Agent/DeleteAgentRequest.php
  - apps/control-plane/app/Http/Requests/v1/Agent/GetAgentRequest.php
  - apps/control-plane/app/Http/Requests/v1/Agent/IndexAgentRequest.php
  - apps/control-plane/app/Http/Requests/v1/Agent/StoreAgentRequest.php
  - apps/control-plane/app/Http/Requests/v1/Agent/UpdateAgentRequest.php
  - apps/control-plane/app/Http/Resources/v1/Agent/AgentResource.php
  - apps/control-plane/app/Http/Resources/v1/Agent/AgentCollection.php
  - apps/control-plane/app/Policies/AgentPolicy.php
  - apps/control-plane/app/Actions/v1/Team/DeleteTeamAction.php
  - apps/control-plane/app/Actions/v1/Team/GetTeamAction.php
  - apps/control-plane/app/Actions/v1/Team/IndexTeamAction.php
  - apps/control-plane/app/Actions/v1/Team/StoreTeamAction.php
  - apps/control-plane/app/Actions/v1/Team/UpdateTeamAction.php
  - apps/control-plane/app/Http/Requests/v1/Team/DeleteTeamRequest.php
  - apps/control-plane/app/Http/Requests/v1/Team/GetTeamRequest.php
  - apps/control-plane/app/Http/Requests/v1/Team/IndexTeamRequest.php
  - apps/control-plane/app/Http/Requests/v1/Team/StoreTeamRequest.php
  - apps/control-plane/app/Http/Requests/v1/Team/UpdateTeamRequest.php
  - apps/control-plane/app/Http/Resources/v1/Team/TeamResource.php
  - apps/control-plane/app/Http/Resources/v1/Team/TeamCollection.php
  - apps/control-plane/app/Policies/TeamPolicy.php
  - apps/control-plane/app/Actions/v1/Model/IndexModelAction.php
  - apps/control-plane/app/Http/Requests/v1/Model/IndexModelRequest.php
  - apps/control-plane/app/Http/Resources/v1/Model/ModelCatalogResource.php
  - apps/control-plane/app/Policies/LlmModelPolicy.php
  - apps/control-plane/app/Rules/AvailableCatalogModel.php
  - apps/control-plane/app/Rules/ForbiddenConfigKey.php
  - apps/control-plane/app/Rules/PrimaryAgentOwnedByUser.php
  - apps/control-plane/app/Rules/RequiredWithAnyUpdatableField.php
  - apps/control-plane/app/Services/ModelResolver.php
  - apps/control-plane/config/envai.php
  - apps/control-plane/app/Http/Requests/v1/Chat/StoreChatRequest.php
  - apps/control-plane/app/Providers/AppServiceProvider.php
  - apps/control-plane/routes/api.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Agent/DeleteAgentActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Agent/GetAgentActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Agent/IndexAgentActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Agent/StoreAgentActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Agent/UpdateAgentActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Team/DeleteTeamActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Team/GetTeamActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Team/IndexTeamActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Team/StoreTeamActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Team/UpdateTeamActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Model/IndexModelActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/GetChatActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/IndexChatActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/StoreChatActionTest.php
  - apps/control-plane/tests/Unit/Migrations/CreateAgentsTeamsSchemaTest.php
  - apps/control-plane/tests/Unit/Migrations/CreateModelsSchemaTest.php
  - apps/control-plane/tests/Unit/Migrations/CreateWorkspacesChatsSchemaTest.php
  - apps/control-plane/tests/Unit/Models/AgentDefinitionTest.php
  - apps/control-plane/tests/Unit/Models/LlmModelTest.php
  - apps/control-plane/tests/Unit/Models/ModelDefaultTest.php
  - apps/control-plane/tests/Unit/Models/TeamTest.php
  - apps/control-plane/tests/Unit/Models/HasPrefixedUlidTest.php
  - apps/control-plane/tests/Unit/Services/ModelResolverTest.php
  - docs/openapi.yaml
  - docs/envai-aaas-progetto.md
  - docs/envai-aaas-infra.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - apps/control-plane/substrate/traces/plans/2026-08-13-m3-agent-team-definitions-model-catalog.md
rationale:
  - Establish persistent user-owned agent and team definitions with schema-enforced owner isolation and a deterministic model resolution cascade.
  - Expose full action-first CRUD for agents and teams plus the OpenAI-compatible model catalog with team aliases.
  - Keep the LLM catalog platform-managed and distinct from the provider-specific image catalog; keep the platform default team out of the database after an approved risk decision.
supporting_docs:
  - ../../directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - ../../directives/streaming/DRC-envai-aaas-streaming-interface.md
  - ../../directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - ../../directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - ../../traces/plans/2026-08-13-m3-agent-team-definitions-model-catalog.md
  - ../../traces/operations/2026-08-10-workspace-chat-data-isolation.md
  - ../../../../../docs/envai-aaas-progetto.md
  - ../../../../../docs/envai-aaas-infra.md
  - ../../../../../docs/openapi.yaml
  - ../../../../../AGENTS.md
  - ../../../../../.github/CONTRIBUTING.md
---

# Agent and team definitions, configuration and model catalog (M3)

## Summary of changes

Delivered task M3: persistent agent and team definitions, complete owner-isolated CRUD for both, the OpenAI-compatible `GET /api/v1/models` catalog with per-role platform defaults and team aliases, and the deterministic model resolution cascade reused by the future Go gateway. The schema enforces ownership isolation through composite foreign keys; the LLM catalog is platform-managed through seeded migrations; `envai-team-default` is a synthetic catalog entry from config.

## Technical reasoning

Design was approved in conversation with the commissioning user before implementation: five models plus a pivot (`agent_definitions`, `teams`, `team_agents`, `models`, `models_defaults`), `external_tools_enabled` as an array of objects mirroring `tools_enabled`, `can_write_knowledge` gating wiki writes only (memory stays open to all agents), split `can_write_skills`, no platform agents or teams after a risk assessment concluded they would downgrade schema-enforced isolation to application-enforced rules, `position` derived server-side from member array order, and the resolver cascade `request override > agent_definition.model > role default` with silent fallback for unavailable models and one-year deprecation visibility.

M2 conventions carried over: prefixed ULIDs (`agt_`, `team_`, 31-character team keys matching the pre-existing `chats.team_id`), composite unique `(id, user_id)` plus composite same-owner foreign keys, action-first endpoints generated with `make:action-request`, policies, resources, and Pest coverage at 100 percent for every new class.

Key implementation facts discovered and recorded: custom pivot `attach()` respects `$fillable` in this Laravel version, so pivot rows carrying `user_id` are written through explicit inserts with server-derived ownership; team deletion re-anchors referencing chats to a null `team_id` (runtime fallback to the platform default team) inside a transaction instead of relying on the restrict foreign key; the `team_agent` table name in the product documents was aligned to the implemented `team_agents`.

## Impact assessment

- The execution plane (M6) can read `agent_definitions`, `teams`, `team_agents`, and `models_defaults` directly through its limited role; the resolver service is the reference implementation of the cascade it must replicate.
- Chat creation now validates team existence and ownership; chats may reference only the owner's teams, and a null reference means the platform default team.
- No user CRUD exists for the models catalog; availability, deprecation, and sunset are platform-managed through migrations.
- No `max_tokens` can enter an agent definition at any nesting depth; the four jsonb fields accept omitted and empty values with schema defaults.
- The OpenAPI contract documents the new surface and validates as OpenAPI 3.1.

## Validation steps

- Full Laravel suite: 1449 passed, 1 risky (pre-existing), 0 failures, 4553 assertions; session baseline was 1263 passed with the same risky test.
- Pint PASS on 342 files; `git diff --check` clean; `route:list` verified for all 11 new endpoints.
- Coverage 100 percent on every new executable class across all slices.
- Five incremental quality gates, all PASS on frozen packages with verified hashes; two code findings (TeamAgent mass assignment, orchestrator-member overlap on update) and two contract findings (wrong owner prefixes in the OpenAPI schemas) were found, corrected, and re-gated.
- Cumulative security review PASS on the frozen package SHA-256 `0cbb2110799de3b529d4bd6e6aac61331eccb420b9fed7a2e17473207e5a181c`, hash re-verified immediately before closure.
- OpenAPI validation: `swagger-cli validate` valid; 17 paths, 51 schemas, all references resolvable.
