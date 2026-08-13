---
document_type: mycelium-plan
plan_id: 2026-08-13-m3-agent-team-definitions-model-catalog
status: completed
created_at: 2026-08-13
planner: planner
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-08-13
last_updated_at: 2026-08-13
---

# M3 agent and team definitions, configuration and model catalog

## Current execution snapshot

- **Status:** Completed.
- **Baseline identity:** `2026-08-13-m3-agent-team-definitions-model-catalog`, baseline version 1, planner handoff 2026-08-13.
- **Execution baseline:** Branch `features/chat-workspace-agents-team-auth` at commit `3810a0a`, clean worktree.
- **Active phase:** None, all phases complete.
- **Last verified checkpoint:** Phase 6 complete, plan closed (see phase 6 checkpoints).
- **Last successful checks:** `make test-laravel` 1449 passed, 1 risky, 0 failures; pint PASS 342 files; cumulative security review PASS.
- **Open blockers:** None.
- **Required approvals and gates:** All resolved. Incremental quality gates PASS for slices 1 to 5; cumulative security gate PASS.
- **Quality cursor:** `quality-slice-5` PASS, artifact SHA-256 `2d9bdba2b0f3b46d7443d9d3410a1611ec8275068bc410654fe556e5f8423fb7`.
- **Next action:** None. Handoff to M6 execution plane when scheduled.

## Planner baseline

### Problem statement

Task M3 requires persistent user owned agent and team definitions in the Laravel control plane, an action-first CRUD surface for both, a `GET /api/v1/models` catalog exposing LLM models, platform defaults per role, and team aliases, and a deterministic model resolution rule reusable by the future Go gateway. Agent definitions must never expose or persist `max_tokens`. Teams must have exactly one orchestrator and configurable members with order and role. The model catalog must stay a lean availability and lifecycle catalog, distinct from the provider specific image model catalog behind `/api/v1/images/models`.

### Research and evidence

- `apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md`: team definition shape `{orchestrator, members}`, member records carry `name`, `system_prompt`, `mode`, `permission`, optional `model`; `MAX_TOKENS` forbidden on agent definitions; model cascade `request > config > default per role`; silent fallback; one year deprecation; team resolved from `chat.team_id` with platform default fallback; no per completion team override.
- `apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-streaming-interface.md`: `GET /api/v1/models` on the control plane lists LLM models and team aliases such as `envai-team-default` and `team_<ulid>`; team selection happens at chat creation.
- `apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md`: Go reads `workspaces`, `chats`, `teams`, `team_agent`, `agent_definitions` with a limited role; `chats.team_id` gets its foreign key with the team task; owner scoped validation required.
- `apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md`: Laravel owns all migrations; canonical `/api/v1` prefix.
- `docs/envai-aaas-progetto.md` §6.1 to §6.5 and §11: entity fields, agent configuration example without `max_tokens`, resolution cascade, deprecation policy, `models_defaults` listed among Go read tables, `completions` metadata only.
- Current repository state verified on branch `features/chat-workspace-agents-team-auth` at commit `3810a0a`: M2 delivered `workspaces` and `chats` with prefixed ULIDs (`wsp_`, `cht_`), composite ownership foreign keys, action-first endpoints under `/api/v1`, `HasPrefixedUlid` trait, policies, factories, Pest coverage. `chats.team_id` is a nullable 31 character soft reference awaiting the teams table. No api keys or auth tables exist yet; M2 endpoints use session `auth` middleware as the temporary boundary.
- `AGENTS.md` rules: workspace owns wiki, skills and MEMORY, not a team; chat selects the team at creation; no `MAX_TOKENS` on `agent_definitions`; migrations only from the control plane; prefixed ULIDs.

### Hypotheses, decisions, and rationale

Design decisions approved by the user:

1. Five Eloquent models plus one pivot: `AgentDefinition` (`agent_definitions`, `agt_<ulid>`), `Team` (`teams`, `team_<ulid>`), `TeamAgent` pivot (`team_agents`, composite key), `LlmModel` (`models`, canonical string id), `ModelDefault` (`models_defaults`, role key).
2. `agent_definitions` fields: `id`, `user_id`, `name` unique per owner, `description` nullable, `system_prompt`, `model` nullable without foreign key (silent fallback semantics), `mode` (`primary` or `subagent`), `tools_enabled` jsonb array of objects, `external_tools_enabled` jsonb array of objects (tools the agent may receive from the caller), `permissions` jsonb, `can_write_knowledge` boolean gating wiki writes only, `can_write_skills` boolean, `config` jsonb rejecting `max_tokens` at any nesting depth. `MEMORY.md` stays writable by all agents and gets no flag.
3. `teams` fields: `id`, `user_id`, `name` unique per owner, `description` nullable, `orchestrator_id` required with composite foreign key `(orchestrator_id, user_id)` referencing `agent_definitions(id, user_id)`. The orchestrator agent must have `mode = primary`.
4. `team_agents` pivot holds members only: `team_id`, `user_id`, `agent_definition_id`, `position` integer with unique `(team_id, position)`, `role` nullable team scoped label, unique `(team_id, agent_definition_id)`.
5. No platform agents or teams. The user rejected them after the risk assessment: platform rows would force cross owner references, downgrading owner isolation from schema enforced composite foreign keys to application enforced rules. `envai-team-default` becomes a synthetic catalog entry composed from `config/envai.php`; `chats.team_id` null resolves to the platform default team at runtime.
6. `models` table: canonical LLM catalog with `id` string primary key, `provider`, `display_name`, `released_at`, `deprecated_at` nullable, `sunset_at` nullable, timestamps. Platform managed only, seeded through migrations, no user CRUD. `deprecated` is derived: `now >= deprecated_at` and (`sunset_at` null or `now < sunset_at`). Availability for resolution: `now < sunset_at` or `sunset_at` null. Deprecated models remain usable until `sunset_at`.
7. `models_defaults` table: two rows (`orchestrator`, `subagent`) referencing `models.id`. Shared home for the catalog endpoint, the resolver, and the Go gateway read path named in progetto §11.
8. Incremental migration adds the composite foreign key `chats(team_id, user_id)` referencing `teams(id, user_id)` and `StoreChatRequest` gains owner scoped team validation.
9. Model resolution is implemented as a PHP domain service (`ModelResolver`) with cascade `request override > agent_definition.model > default per role` and silent fallback to the role default when the selected model is unavailable. The Go gateway reimplements the same rule in M6.
10. Table name is `team_agents`; documents saying `team_agent` (progetto §11, DRC auth) are aligned in phase 5.
11. Endpoints follow the M2 action-first pattern with session `auth` middleware as the temporary boundary until the api key task lands. Full CRUD for both agents and teams (five endpoints each) plus `GET /api/v1/models`, a superset of progetto §6.2 which listed no PUT for agents and no DELETE for teams; the task definition of done requires complete CRUD.

### Planned phases

Phase ordering rationale: the data layer must exist before any endpoint, policy, or resolver can be built and tested. Agents precede teams because team validation references agent definitions. The catalog and resolver come after teams because team aliases are composed from the teams table. Contract and documentation alignment closes the surface once behavior is verified. Quality and security gates run on the cumulative delta after all phases.

#### Phase 1: data layer

- **Objective:** Migrations, Eloquent models, pivot class, factories, and unit tests for `agent_definitions`, `teams`, `team_agents`, `models`, `models_defaults`, plus the `chats.team_id` foreign key migration.
- **Planner predictions:** Six new migrations under `apps/control-plane/database/migrations` with seed rows for the LLM catalog and the two defaults inside the catalog migrations (repository rule: seed through migrations). New models `AgentDefinition`, `Team`, `TeamAgent`, `LlmModel`, `ModelDefault` in `app/Models`, all persistent ones using `HasPrefixedUlid` with prefixes `agt` and `team`. Composite unique `(id, user_id)` on `agent_definitions` and `teams` to support composite outbound foreign keys, mirroring M2. Factories for all new models. Unit tests for schema, prefixes, relations, and casts. Risk: jsonb defaults and composite foreign key ordering across migrations.
- **Proposed steps:** Create migrations in dependency order (agent_definitions, teams, team_agents, chats foreign key, models, models_defaults with seeds). Implement models with relations, casts, and fillable guards. Implement factories. Add unit tests. Run migrations fresh and the unit selection.
- **Predicted verification:** `make migrate-fresh` succeeds; targeted Pest unit selection passes; `make pint` clean on touched files.
- **Completion criterion:** Orchestrator independently runs `make migrate-fresh`, the unit selection, and inspects the migration and model diffs.

#### Phase 2: agent CRUD

- **Objective:** Five action-first endpoints under `/api/v1/agents` (store, index, get, update, delete) with owner isolation and complete validation.
- **Planner predictions:** Files generated through `php artisan make:action-request` with M2 style names (`StoreAgentAction`, `StoreAgentRequest`, `StoreAgentActionTest` and so on), `AgentPolicy`, `AgentResource` and `AgentCollection`, route group with `auth` middleware. Validation rejects `max_tokens` anywhere in `config`, validates `mode` in `primary` or `subagent`, validates `model` against the catalog when provided, validates `tools_enabled` and `external_tools_enabled` as arrays of objects, forbids `user_id` in payloads. Feature tests cover 200, 201, 401, 403, 404, 422 paths and owner isolation.
- **Proposed steps:** Generate the five triplets, register routes, implement policy, resources, form request rules, action logic, and expand Pest tests to the M2 coverage bar.
- **Predicted verification:** Targeted Pest feature selection for agents passes with high coverage; `route:list` shows five agent routes; pint clean.
- **Completion criterion:** Orchestrator independently runs the agent test selection and inspects the diff for ownership and validation correctness.

#### Phase 3: team CRUD and chat team binding

- **Objective:** Five action-first endpoints under `/api/v1/teams` plus owner scoped `team_id` validation on chat creation.
- **Planner predictions:** `TeamPolicy`, `TeamResource`, `TeamCollection`. Store and update validate exactly one orchestrator with `mode = primary`, members referencing existing owner or member agents, unique members, contiguous `position` values, and owner isolation. `StoreChatRequest` validates `team_id` format, existence, and ownership; chat feature tests updated. Deleting a team referenced by chats must be handled through the foreign key behavior decided during implementation (predict `nullOnDelete` to preserve chat history with fallback to the platform default team).
- **Proposed steps:** Generate the five triplets, register routes, implement policy, resources, validation, action logic, chat binding validation, and Pest tests.
- **Predicted verification:** Targeted Pest feature selection for teams and chats passes; `route:list` shows five team routes; pint clean.
- **Completion criterion:** Orchestrator independently runs the team and chat test selection and inspects the diff.

#### Phase 4: model catalog endpoint and resolver

- **Objective:** `GET /api/v1/models` returning LLM entries with deprecation flags and `sunset_at`, platform defaults per role, and team aliases, plus the `ModelResolver` domain service with the definition of done test matrix.
- **Planner predictions:** New `config/envai.php` carrying the default team alias metadata. One action-first endpoint (`IndexModelsAction` or equivalent) producing an OpenAI compatible list extended with `deprecated`, `sunset_at`, entry `type` (`llm` or `team`), and a `defaults` object. `ModelResolver` service resolves `request override > agent_definition.model > default per role` with silent fallback for unavailable models. Tests cover the five definition of done cases: request override, config override, default, unavailable model, deprecated model still usable.
- **Proposed steps:** Create the config, generate the endpoint triplet, implement catalog composition and resolver, write unit and feature tests.
- **Predicted verification:** Targeted Pest selection for models endpoint and resolver passes; response shape validated; pint clean.
- **Completion criterion:** Orchestrator independently runs the selection and inspects the catalog response shape and resolver behavior.

#### Phase 5: contract and documentation alignment

- **Objective:** `docs/openapi.yaml` documents the new endpoints; documents referencing `team_agent` are aligned to `team_agents`.
- **Planner predictions:** `docs/openapi.yaml` gains agents, teams, and models operations following the M2 documentation pattern. `docs/envai-aaas-progetto.md` §11 and the auth directive mention of `team_agent` become `team_agents`.
- **Proposed steps:** Delegate documentation updates with the verified endpoint surface as input; validate OpenAPI parses.
- **Predicted verification:** OpenAPI document parses as 3.1 with all references resolvable; doc diff limited to the alignment.
- **Completion criterion:** Orchestrator inspects the documentation diff and validates the OpenAPI parse.

#### Phase 6: aggregate verification and gates

- **Objective:** Full suite verification, incremental quality gate, cumulative security gate, operation record.
- **Planner predictions:** `make test-laravel` matches or improves the pre-existing baseline (M2 recorded nine pre-existing image provider failures and one risky test unrelated to this work); `make pint` clean; quality gate PASS on each slice; cumulative security review PASS.
- **Proposed steps:** Orchestrator runs the aggregate checks, freezes quality packages per slice, runs the cumulative security package, writes the operation record, and closes this plan.
- **Predicted verification:** Commands and verdicts recorded in the execution ledger.
- **Completion criterion:** All gates PASS and the closure evidence section is complete.

## Execution ledger

### Ledger rules

Checkpoints are append-only and record only material events with evidence labels: planner prediction, subagent claim, orchestrator finding, independently verified fact. Phase completion requires independently verified checks, not subagent claims alone.

### Phase 1 execution checkpoints

#### Checkpoint 2026-08-13T15:45:00Z: execution baseline validated

- **Event:** Execution start; repository baseline validated against planner predictions.
- **Planner prediction:** M2 state on branch `features/chat-workspace-agents-team-auth` with workspaces and chats composite ownership schema, action-first endpoints, and a test suite that may carry nine pre-existing image provider failures per the M2 operation record.
- **Subagent claims:** None.
- **Orchestrator finding:** Worktree clean at commit `3810a0a`. Referenced directives, progetto document, M2 migrations, models, policies, factories, and tests inspected directly. The nine image provider failures recorded by M2 no longer reproduce; commit `3810a0a` aligned their fixtures.
- **Independently verified facts:** `git status` clean; `make migrate` reports nothing to migrate; `make test-laravel` reports 1263 passed, 1 risky, 0 failures, 3802 assertions in 38.52 seconds. Docker compose stack started for the session.
- **Decision and impact:** Baseline is fully green; any new failure during M3 is a regression attributable to this work. Quality cursor set to `3810a0a`.
- **Next action:** Delegate phase 1 data layer.

#### Checkpoint 2026-08-13T16:50:00Z: phase 1 complete, quality gate PASS

- **Event:** Phase 1 data layer implemented, independently verified, and quality-gated. Phase complete.
- **Planner prediction:** Six migrations, five models plus pivot, four factories, unit tests; composite ownership foreign keys; chats team foreign key with restrict delete; lean models catalog seeded through migration.
- **Subagent claims:** 21 files created, 5 test files adapted, migrate-fresh success, 1314 then 1315 tests passing, pint PASS, four deviations (explicit pivot table name, ModelDefault test seed cleanup, chat tests updated for the new FK, model attribute defaults).
- **Orchestrator finding:** Diff inspected file by file: migrations, models, pivot, factories, and tests match the approved design exactly. Chat test adaptations are minimal fake-id to factory-row replacements forced by the new foreign key. No collateral changes outside the listed files and the excluded plan document.
- **Independently verified facts:** `make migrate-fresh` all migrations DONE with seeds; `make test-laravel` 1315 passed, 1 risky, 0 failures, 3907 assertions; targeted selection 59 passed, 135 assertions; coverage 100.0% on AgentDefinition, Team, TeamAgent, LlmModel, ModelDefault; pint PASS on all 26 delta files. Quality gate first run FAIL with three findings: missing coverage evidence, missing per-file counts, and TeamAgent mass-assignment of ownership columns. Remediation delegated: TeamAgent fillable restricted to position and role, pivot test writes converted to explicit inserts, guard-lock test added. Rerun verdict PASS on frozen package SHA-256 `2f5cd6442f8f25736ca3636a4f3908bc68c94c1ed9286ab51a749843f7e1b100`.
- **Decision and impact:** Quality cursor advanced to `quality-slice-1`. Implementation discovery recorded for phase 3: with custom pivot classes, `BelongsToMany::attach()` respects `$fillable` in this Laravel version, so pivot rows carrying `user_id` must be written through explicit inserts with server-derived ownership.
- **Next action:** Delegate phase 2 agent CRUD.

### Phase 2 execution checkpoints

#### Checkpoint 2026-08-13T18:10:00Z: phase 2 complete, quality gate PASS

- **Event:** Phase 2 agent CRUD implemented, two correction cycles applied, independently verified, and quality-gated. Phase complete.
- **Planner prediction:** Five action-first endpoints under `/api/v1/agents` with owner isolation, complete validation, policy, resources, and Pest coverage at the M2 bar.
- **Subagent claims:** 13 production files plus 5 test files; 46 initial tests then 49 and 64 after corrections; full suite 1361 then 1364 then 1379 passing; coverage 100% on all new classes; delete conflict surfaces as 422 because the renderer has no conflict type; policy registered explicitly because AgentPolicy does not match model autodiscovery.
- **Orchestrator finding:** First inspection found store `required` jsonb rules rejecting empty arrays while update accepted them, contradicting schema defaults. Corrected: the four jsonb fields became `sometimes` with the empty-payload gate moved to a key-presence implicit rule (`RequiredWithAnyUpdatableField`). Second concern (explicit null reaching NOT NULL columns) was empirically disproven by the subagent: Laravel 13 runs non-implicit rules on present-null values, so null already yields 422; regression tests were added to pin that behavior. Final diff inspected file by file: actions, requests, resources, policy, rules, route registration, and provider wiring all conform.
- **Independently verified facts:** `route:list` shows exactly the five agent routes; agent selection with coverage 64 passed, 307 assertions, 100.0% on all five Actions, five Requests, two Resources, AgentPolicy, and three Rules; full suite `make test-laravel` 1379 passed, 1 risky, 0 failures, 4214 assertions; pint PASS. Quality gate PASS on frozen package SHA-256 `b211d927f381997f73eb8315989745b8129d773847d9ae4174b6b4071e509d65`.
- **Decision and impact:** Quality cursor advanced to `quality-slice-2`. Confirmed conventions for later phases: delete conflicts use 422 `validation_error`; optional jsonb fields use `sometimes` plus presence gates; null regression tests are standard for new endpoints.
- **Next action:** Delegate phase 3 team CRUD and chat team binding.

### Phase 3 execution checkpoints

#### Checkpoint 2026-08-13T19:40:00Z: phase 3 complete, quality gate PASS

- **Event:** Phase 3 team CRUD and chat team binding implemented, one quality-driven correction applied, independently verified, and quality-gated. Phase complete.
- **Planner prediction:** Five team endpoints with exactly one primary orchestrator, member order and roles, owner isolation, chats re-anchored to null on team delete, owner-scoped team_id on chat creation, Pest coverage.
- **Subagent claims:** 14 production files plus 5 test files; team selection 46 then 49 passing; full suite 1427 then 1430 passing; coverage 100%; delete nulls chat references inside a transaction; member pivot writes via explicit inserts with derived positions; team_id on chats validated for existence and ownership.
- **Orchestrator finding:** First quality gate FAIL found a real invariant gap: changing `orchestrator_id` without `members` could make a persisted member the orchestrator. Remediated in `UpdateTeamRequest::after()` with a persisted-member branch and three regression tests. Two further gate FAILs were package defects (imprecise line counts, pre-remediation coverage), resolved by re-freezing exact evidence. Final code inspected file by file and conforms.
- **Independently verified facts:** `route:list` shows exactly five team routes; team plus chat-binding selection with coverage after remediation 59 passed, 294 assertions, 100.0% on all new classes including the remediated UpdateTeamRequest; full suite `make test-laravel` 1430 passed, 1 risky, 0 failures, 4474 assertions; pint PASS. Quality gate PASS on frozen package SHA-256 `ab4878802c6259bd0a1a1498b235efab85b75b2c3e1d6ccad5a9fa9cf16a37a7`.
- **Decision and impact:** Quality cursor advanced to `quality-slice-3`. Lesson recorded for later slices: freeze coverage evidence only after the final correction of the slice, and always supply exact per-file numstat.
- **Next action:** Delegate phase 4 model catalog endpoint and resolver.

### Phase 4 execution checkpoints

#### Checkpoint 2026-08-13T21:00:00Z: phase 4 complete, quality gate PASS

- **Event:** Phase 4 model catalog endpoint and resolver implemented, one quality-driven correction applied, independently verified, and quality-gated. Phase complete.
- **Planner prediction:** `GET /api/v1/models` with llm entries, deprecation flags and sunset_at, role defaults, team aliases including the synthetic `envai-team-default`; `ModelResolver` service covering the definition of done matrix; config/envai.php.
- **Subagent claims:** 8 files created, 2 shared files touched; 19 tests; coverage 100%; response shape matches the documented contract; generator deviation (`Model Index v1` produces the phase 2/3 naming); defensive resolver returns empty string when a role default row is missing.
- **Orchestrator finding:** First quality gate FAIL demanded an API Resource for the catalog action (repository convention, mirroring the existing image catalog resource) and coverage evidence for LlmModelPolicy. Remediated with `ModelCatalogResource` (byte-identical response body) and a coverage rerun including the policy. Final code inspected: resolver cascade matches the approved design exactly; catalog composition has no cross-user leakage and no N+1; removed models excluded; deprecated models visible and flagged.
- **Independently verified facts:** `route:list` shows `GET api/v1/models` distinct from the image catalog route; phase-4 selection with coverage 19 passed, 79 assertions, 100.0% on IndexModelAction, IndexModelRequest, ModelCatalogResource, LlmModelPolicy, ModelResolver; full suite `make test-laravel` 1449 passed, 1 risky, 0 failures, 4553 assertions; pint PASS. Quality gate PASS on frozen package SHA-256 `9e0ef87295b233f97b3a4886993d635819b42265e1bf424f5719d5a67df3745e`.
- **Decision and impact:** Quality cursor advanced to `quality-slice-4`. Definition of done resolver matrix fully covered by tests.
- **Next action:** Delegate phase 5 documentation and OpenAPI alignment.

### Phase 5 execution checkpoints

#### Checkpoint 2026-08-13T22:30:00Z: phase 5 complete, quality gate PASS

- **Event:** Phase 5 OpenAPI contract and documentation alignment implemented, two correction cycles applied, independently verified, and quality-gated. Phase complete.
- **Planner prediction:** docs/openapi.yaml gains agents, teams, and models operations; `team_agent` references aligned to `team_agents`; contract validates.
- **Subagent claims:** 11 operations and 19 schemas added; four one-word renames; validation with swagger-cli; deviations flagged on chat staleness, unreachable 403 on POST /agents, and tool restrictions forcing YAML edits through scripted exact-match replacement.
- **Orchestrator finding:** First quality gate FAIL found two real contract bugs (owner described with `agt_<ulid>`/`team_<ulid>` instead of `usr_<ulid>`) plus two package metadata gaps; chat staleness and the unreachable 403 were corrected in a follow-up. Second gate FAIL was a remaining metadata gap. All remediated; final diffs inspected passage by passage, including verification that scripted YAML edits produced exactly the intended content.
- **Independently verified facts:** `swagger-cli validate` valid; YAML parse openapi 3.1.0 with 17 paths and 51 schemas; greps confirm corrected owner wording; `git diff --check` clean; numstat and line counts regenerated after corrections. Quality gate PASS on frozen package SHA-256 `2d9bdba2b0f3b46d7443d9d3410a1611ec8275068bc410654fe556e5f8423fb7`.
- **Decision and impact:** Quality cursor advanced to `quality-slice-5`. All five implementation phases now pass their incremental quality gates.
- **Next action:** Phase 6 aggregate verification and cumulative security gate.

### Phase 6 execution checkpoints

#### Checkpoint 2026-08-13T23:20:00Z: aggregate verification and gates complete, plan closed

- **Event:** Final aggregate verification run, cumulative security gate PASS, operation record written, plan closed. All phases complete.
- **Planner prediction:** Full suite matches or improves the baseline; all quality gates PASS; cumulative security review PASS; operation record and closure.
- **Subagent claims:** Security reviewer verdict PASS on the cumulative package.
- **Orchestrator finding:** All worktree content inspected across phases; no drift between the last quality checkpoint and the frozen cumulative package; worktree equals the latest quality checkpoint with no unreviewed delta.
- **Independently verified facts:** Final `make test-laravel` 1449 passed, 1 risky, 0 failures, 4553 assertions; pint PASS 342 files; cumulative security package SHA-256 `0cbb2110799de3b529d4bd6e6aac61331eccb420b9fed7a2e17473207e5a181c` recomputed immediately before closure and identical to the frozen artifact; 81 files in the package; security verdict PASS valid against the unchanged hash.
- **Decision and impact:** M3 definition of done satisfied: CRUD agent/team completo e owner-isolated; un team ha esattamente un orchestratore e member configurabili; GET /api/v1/models restituisce LLM, default per ruolo e team alias; test coprono request override, config override, default, modello indisponibile, modello deprecated; nessuna config agente contiene max_tokens.
- **Next action:** None. Handoff to M6 execution plane when scheduled.

## Plan-variation ledger

## Closure evidence

### Final outcome

Task M3 delivered and closed on branch `features/chat-workspace-agents-team-auth` (commit base `3810a0a`). 81 files in the cumulative delta: 6 migrations with seeds, 6 models and pivot classes, 4 factories, 16 actions, 16 form requests, 8 resources, 4 policies, 6 rules, 1 resolver service, 1 config file, 20 new test files plus 4 adapted test files, the OpenAPI contract, three documentation alignments, and the living plan and operation record under traces. All five planned phases completed with independently verified checks.

### Quality and security evidence

- Quality gate slices 1 to 5: all PASS after corrective cycles. Package hashes: slice 1 `2f5cd6442f8f25736ca3636a4f3908bc68c94c1ed9286ab51a749843f7e1b100`, slice 2 `b211d927f381997f73eb8315989745b8129d773847d9ae4174b6b4071e509d65`, slice 3 `ab4878802c6259bd0a1a1498b235efab85b75b2c3e1d6ccad5a9fa9cf16a37a7`, slice 4 `9e0ef87295b233f97b3a4886993d635819b42265e1bf424f5719d5a67df3745e`, slice 5 `2d9bdba2b0f3b46d7443d9d3410a1611ec8275068bc410654fe556e5f8423fb7`.
- Corrective cycles: TeamAgent mass-assignment guard plus explicit pivot inserts; orchestrator-member overlap blocked on update; OpenAPI owner prefix corrections; catalog API resource adoption.
- Cumulative security review: PASS on package SHA-256 `0cbb2110799de3b529d4bd6e6aac61331eccb420b9fed7a2e17473207e5a181c`, hash recomputed and identical before closure.
- Full suite: 1449 passed, 1 risky (pre-existing), 0 failures; coverage 100 percent on all new executable classes; pint PASS 342 files; swagger-cli validate valid.

### Operation record

- `substrate/traces/operations/2026-08-13-agent-team-definitions-model-catalog.md`
