---
status: completed
created_at: 2026-08-10
files_edited:
  - AGENTS.md
  - apps/control-plane/app/Actions/v1/Chat/GetChatAction.php
  - apps/control-plane/app/Actions/v1/Chat/IndexChatAction.php
  - apps/control-plane/app/Actions/v1/Chat/StoreChatAction.php
  - apps/control-plane/app/Actions/v1/Workspace/GetWorkspaceAction.php
  - apps/control-plane/app/Actions/v1/Workspace/IndexWorkspaceAction.php
  - apps/control-plane/app/Actions/v1/Workspace/StoreWorkspaceAction.php
  - apps/control-plane/app/Actions/v1/Workspace/UpdateWorkspaceAction.php
  - apps/control-plane/app/Http/Requests/v1/Chat/GetChatRequest.php
  - apps/control-plane/app/Http/Requests/v1/Chat/IndexChatRequest.php
  - apps/control-plane/app/Http/Requests/v1/Chat/StoreChatRequest.php
  - apps/control-plane/app/Http/Requests/v1/Workspace/GetWorkspaceRequest.php
  - apps/control-plane/app/Http/Requests/v1/Workspace/IndexWorkspaceRequest.php
  - apps/control-plane/app/Http/Requests/v1/Workspace/StoreWorkspaceRequest.php
  - apps/control-plane/app/Http/Requests/v1/Workspace/UpdateWorkspaceRequest.php
  - apps/control-plane/app/Http/Resources/v1/Chat/ChatCollection.php
  - apps/control-plane/app/Http/Resources/v1/Chat/ChatResource.php
  - apps/control-plane/app/Http/Resources/v1/Workspace/WorkspaceCollection.php
  - apps/control-plane/app/Http/Resources/v1/Workspace/WorkspaceResource.php
  - apps/control-plane/app/Models/Chat.php
  - apps/control-plane/app/Models/User.php
  - apps/control-plane/app/Models/Workspace.php
  - apps/control-plane/app/Policies/ChatPolicy.php
  - apps/control-plane/app/Policies/WorkspacePolicy.php
  - apps/control-plane/database/factories/ChatFactory.php
  - apps/control-plane/database/factories/WorkspaceFactory.php
  - apps/control-plane/database/migrations/2026_08_10_000001_create_workspaces_table.php
  - apps/control-plane/database/migrations/2026_08_10_000002_create_chats_table.php
  - apps/control-plane/routes/api.php
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-streaming-interface.md
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/GetChatActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/IndexChatActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/StoreChatActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Workspace/GetWorkspaceActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Workspace/IndexWorkspaceActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Workspace/StoreWorkspaceActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Workspace/UpdateWorkspaceActionTest.php
  - apps/control-plane/tests/Unit/Migrations/CreateWorkspacesChatsSchemaTest.php
  - apps/control-plane/tests/Unit/Models/ChatTest.php
  - apps/control-plane/tests/Unit/Models/HasPrefixedUlidTest.php
  - apps/control-plane/tests/Unit/Models/WorkspaceTest.php
  - apps/control-plane/tests/Unit/Policies/ChatPolicyTest.php
  - apps/control-plane/tests/Unit/Policies/WorkspacePolicyTest.php
  - docs/envai-aaas-direttive.md
  - docs/envai-aaas-infra.md
  - docs/envai-aaas-progetto.md
  - docs/openapi.yaml
  - packages/contracts/README.md
rationale:
  - Establish Workspace as the persistent isolation namespace for wiki, skills, and MEMORY.md.
  - Establish Chat as the conversation namespace and persist the optional team selection on Chat rather than Workspace.
  - Enforce owner and parent integrity in PostgreSQL while exposing seven action-first control-plane endpoints under /api/v1.
  - Keep Team foreign keys, API-key authentication, scopes, completions, and Go streaming implementation in their dedicated future tasks.
supporting_docs:
  - ../../directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - ../../directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - ../../directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - ../../directives/streaming/DRC-envai-aaas-streaming-interface.md
  - ../../../../../docs/envai-aaas-progetto.md
  - ../../../../../docs/envai-aaas-infra.md
  - ../../../../../docs/openapi.yaml
  - ../../../../../AGENTS.md
  - ../../../../../.github/CONTRIBUTING.md
---

# Workspace and chat data isolation

## Summary of changes

Added the Workspace and Chat persistence foundation to the Laravel control plane. Workspace owns persistent knowledge state, while Chat belongs to one Workspace and stores the nullable team selection used by the future execution runtime.

Seven action-first endpoints now create, list, read, and update workspaces and create, list, and read nested chats under the canonical `/api/v1` surface. Product documentation, directives, and the OpenAPI contract were aligned with the same model.

## Technical reasoning

Workspace uses `wsp_<ulid>` and Chat uses `cht_<ulid>` through `HasPrefixedUlid`. Both primary keys remain 30-character strings and no UUID columns were introduced.

The database enforces ownership with `workspaces(id, user_id)` uniqueness and a composite foreign key from `chats(workspace_id, user_id)`. This prevents a chat from declaring an owner different from its workspace owner. Composite indexes support owner-scoped workspace lists, workspace-scoped chat lists, and future Go lookups.

`team_id` moved from Workspace to Chat. It is currently a nullable, indexed 31-character soft reference because the Team table and model do not exist yet. The future Team task must add owner-scoped validation and the foreign key before the execution runtime resolves persisted teams. A null value means the future runtime will select the platform default team.

The endpoints use the existing Laravel session `auth` middleware and owner policies as a temporary control-plane boundary. API-key JWT authentication and capability scopes were explicitly deferred to the dedicated authentication task. Owner and parent identifiers are prohibited in request payloads and assigned through Eloquent relationships.

All Action, Form Request, and feature-test triplets were generated with `make:action-request` before implementation. Nested Chat detail uses scoped route binding, so a Chat cannot be resolved through a sibling Workspace even when both workspaces have the same owner.

## Impact assessment

- Wiki, skills, and memory can use `workspace_id` as their future persistent namespace.
- Multiple `cht_` records can coexist under one Workspace without crossing nested API boundaries.
- Workspace no longer carries team configuration. Chat creation accepts nullable `team_id`.
- Go still performs no migrations and its current streaming handlers remain stubs.
- No completion content, completion metadata table, wiki versioning, skill versioning, memory versioning, or Sprite storage was added.
- Team existence checks, Team ownership checks, JWT API keys, scopes, and completion history remain future work.

## Validation steps

- Ran `make migrate`; it completed without pending migrations.
- Ran `make migrate-fresh`; all migrations, including Workspace and Chat, and the seeder completed successfully.
- Ran the canonical M2 Pest selection: 87 tests passed with 268 assertions.
- Ran feature coverage: 47 tests passed with 197 assertions; every M2 Action, Form Request, and Resource reported 100 percent coverage.
- Ran Laravel Pint in check mode across 276 files; it passed.
- Verified exactly seven Workspace and Chat routes under `/api/v1` with `route:list`.
- Parsed `docs/openapi.yaml` as OpenAPI 3.1 and resolved all 48 references across seven M2 operations plus the health endpoint.
- Ran `git diff --check`; it passed.
- Ran the full Laravel suite: 1,250 tests passed, 9 unrelated image-provider tests failed, and 1 test was risky. The same nine failures were reproduced with and without the final strict-types correction and do not intersect the M2 delta.
- Ran Composer audit. It reported 17 advisories in unchanged dependencies; no dependency or lock file changed in this operation.
- Incremental quality review passed for cumulative delta SHA-256 `88cc61cddeb3c1e027cb58cf92e8aa142a3785ca6a27604f63303041472f74b3`.
- Cumulative security review passed for the matching frozen delta.
