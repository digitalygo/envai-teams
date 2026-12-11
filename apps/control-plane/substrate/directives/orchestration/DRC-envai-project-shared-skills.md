---
type: logic
priority: high
area: orchestration
---

# Shared fixed project skills for agent teams

## Purpose & context

Projects need reusable Markdown instructions that every agent team and workspace in the project can read without allowing runtime agents to rewrite or delete them. Before this directive, the runtime provided only hardcoded built-in skills (`apps/execution-plane/internal/orchestrator/skills/`) and workspace-owned files under `/skills` in the fake filesystem (`internal/fakesystem`). Workspace skills are isolated to a single workspace and can be modified by agents that hold `can_write_skills` and the `write` permission.

This directive defines a separate project-owned configuration resource (`project_skills`) managed through the Laravel control-plane HTTP API and the Next.js console, loaded once per turn by the Go execution gateway through its restricted PostgreSQL role, and mounted as a virtual read-only layer at `/skills/<name>` ahead of workspace skills.

Related authorities:

- [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) governs project ownership, human and API-key principals, creator audit provenance, and content cleanup on project and company deletion.
- [Auth and workspace isolation directive](../auth/DRC-envai-aaas-auth-and-workspace-isolation.md) governs project key verification and workspace fake-filesystem isolation.
- [Control and execution plane directive](../infrastructure/DRC-envai-aaas-control-execution-plane.md) governs schema ownership, least-privilege Go PostgreSQL grants through PgBouncer, and rollout ordering.
- [Team orchestration directive](DRC-envai-aaas-team-orchestration.md) governs orchestrator and subagent execution, permission derivation, and tool exposure.
- [Company and project access and accountability expectation](../../expectations/auth/EXP-company-project-access-and-accountability.md) defines the client outcomes for shared project resources and safe cleanup.

## Actors and roles

- **Authorized human session (`UserPrincipal`)**: a verified user with access to the project (assigned company `user`, company `admin` of the project's company, or global `super admin`). Can list, read, create, update, and delete project skills through `/api/v1/projects/{project_id}/skills*` and `/console/skills/` using the existing session and CSRF flow without starting paid work.
- **Project API key (`ProjectKeyPrincipal`)**: an active `envai_sk_<ulid><jwt>` credential whose `sub` matches `{project_id}`. Holds the same CRUD rights on `/api/v1/projects/{project_id}/skills*` for its own project as it holds on project agents and teams. Rejects cross-project access with `404` and cannot manage keys or inspect company memberships.
- **Control plane (`apps/control-plane`)**: owns the `project_skills` schema migration, validates skill names and UTF-8 Markdown content, enforces project-scoped authorization, and hard-deletes project skill rows during project or company content cuts.
- **Execution plane (`apps/execution-plane`)**: queries `project_skills` (`SELECT` only) once per turn after key reauthorization and before title generation or paid provider calls, wraps the turn's workspace filesystem in an immutable read-only overlay at `/skills/<name>`, and blocks every agent write path to those fixed skills.
- **Runtime agents (orchestrator and subagents)**: the parent orchestrator can directly call native `skill_list` (when derived `list` is enabled) and `skill_read` (when derived `read` is enabled) on the per-turn snapshot without delegating to a subagent, without gaining generic filesystem (`read`, `list`, `stat`, `write`), wiki, `skill_write`, `execute`, or server tools. Delegated subagents can also read and list `/skills/<name>` through `skill_read`, `skill_list`, and the existing generic filesystem tools (`read`, `list`, and `stat`) when their derived permissions allow those tools. Neither the orchestrator nor subagents ever receive a management tool, raw API token, or write access to project skills, even when `can_write_skills` and `write` are enabled.

## Implementation requirements

### Schema and ownership invariants

- The incremental schema-only Laravel migration `2026_10_27_000001_create_project_skills_table.php` creates `project_skills` with:
  - `id` (`varchar(30)` primary key, ULID prefix `psk_`).
  - `project_id` (`varchar(30)` non-null, immutable foreign key to `projects(id)` with `restrictOnDelete()`).
  - `created_by_user_id` (`varchar(30)` nullable audit foreign key to `users(id)` with `nullOnDelete()`, indexed). Set to the authenticated user ID for human session creations and `null` for project API key creations. Never used for authorization.
  - `name` (`varchar(64)` non-null) with composite unique constraint `unique (project_id, name)`.
  - `description` (`text` nullable).
  - `content` (`text` non-null).
  - `created_at` and `updated_at` (`timestamptz`).
- The migration performs no data backfill, no seeding, and no default skill creation. Current state only is stored, with no revision history table.
- `project_id` and `created_by_user_id` are never mass-assignable from request input. Request validation applies Laravel `prohibited` to `id`, `project_id`, `created_by_user_id`, `user_id`, `workspace_id`, `company_id`, `created_at`, and `updated_at` (rejecting non-empty values with `422`), while store and update actions both whitelist only `name`, `description`, and `content` (`$data->only(['name', 'description', 'content'])`). Creation alone assigns `project_id` and nullable `created_by_user_id` via `forceFill` from the authenticated `ProjectContext`; updates never change either, so null or empty prohibited inputs are ignored and can never set or alter ownership or audit fields.

### Name, description, and content validation

- `name` must be 1 to 64 ASCII characters matching `\A[a-z][a-z0-9_-]{0,63}\z` (lowercase ASCII letter first, followed by lowercase ASCII letters, digits, underscores, or hyphens).
- `name` must not match any reserved built-in skill name: `filesystem`, `read_wiki`, `read_skills`, `memory`, `execute`, `server_tools`, `write_wiki`, or `create_skills`.
- `description` is optional and nullable; when present as a string it must be at most 65,535 Unicode characters and contain no NUL (`\0`) byte.
- `content` is required on creation (and required when present on partial `PUT`), must be valid UTF-8 of at most 65,535 Unicode characters, contain no NUL (`\0`) byte, and contain at least one non-whitespace character (`\S`). Leading, trailing, and internal whitespace and line breaks are preserved verbatim without trimming middleware.
- No multi-file skill bundles, nested paths, binary attachments, executable scripts, or per-agent skill assignments are supported on `project_skills`.

### Control-plane CRUD contract

- Five action-first endpoints live under `/api/v1/projects/{project}/skills` (scaffolded via `make:action-request ProjectSkill {Index,Get,Store,Update,Delete} v1`, bound directly in `apps/control-plane/routes/api.php`, and mirrored in `packages/contracts/openapi.yaml` and `docs/openapi.yaml`):
  - `GET /api/v1/projects/{project_id}/skills`: returns `200 OK` with `{"data": [...]}` ordered by `name ASC, id ASC`.
  - `POST /api/v1/projects/{project_id}/skills`: creates a skill and returns `201 Created` with `{"data": ProjectSkill}`.
  - `GET /api/v1/projects/{project_id}/skills/{skill_id}`: returns `200 OK` with `{"data": ProjectSkill}`.
  - `PUT /api/v1/projects/{project_id}/skills/{skill_id}`: accepts partial updates (`sometimes` on `name`, `description`, `content`) and returns `200 OK` with `{"data": ProjectSkill}`.
  - `DELETE /api/v1/projects/{project_id}/skills/{skill_id}`: locks the row in a transaction, hard-deletes it, and returns `204 No Content`.
- Route middleware matches project-scoped configuration endpoints (`human.session`, `auth.principal`, `human.session.integrity`, `human.csrf`, `project.context`, `project.live`, `verified.human`). When `X-Envai-Project-Id` is sent alongside the `{project}` route parameter or a project API key, any mismatch is rejected (`404` for human scope mismatch, `403` when a key header disagrees with `sub`).
- Every item lookup queries `where('project_id', $context->projectId())->where('id', $skillId)`. A skill ID belonging to another project or a project outside the caller's visibility returns `404 Not Found` without leaking existence.

### Per-turn execution-plane resolution and read-only overlay

- The Go `Store` implements the optional `ProjectSkillResolver` interface (`ProjectSkills(ctx context.Context, projectID string) ([]fakesystem.ProjectSkill, error)`) using the bound query:

  ```sql
  SELECT ps.name, ps.content, ps.updated_at
  FROM project_skills ps
  JOIN projects p ON p.id = ps.project_id
  JOIN companies co ON co.id = p.company_id
  WHERE ps.project_id = $1
    AND p.deleted_at IS NULL
    AND co.deleted_at IS NULL
  ORDER BY ps.name, ps.id
  ```

- The Go runtime role receives `SELECT` only on `project_skills` through PgBouncer (`:6432` transaction pooling) and never receives `INSERT`, `UPDATE`, `DELETE`, `TRUNCATE`, or DDL privileges on `project_skills`.
- In `Runtime.executeTurn`, `loadProjectSkills` runs once per turn after `ResolveTeam`, `ResolveOrchestratorModel`, and `reauthorizeAdmission()`, and before `startRoot`, `ensureChatTitle`, or any paid provider or tool call.
- If `ProjectSkills` returns a database error or `fakesystem.NewProjectSkillsFilesystem` rejects an invalid, reserved, or duplicate skill row, the turn fails closed immediately with `turn.failed` code `project_skills_resolution_failed` before any paid model invocation.
- When the project has one or more skills, `NewProjectSkillsFilesystem(st.fs, skills)` clones the byte slices into an immutable per-turn map shared by the parent orchestrator and all foreground or background subagents of that turn. Each `Read` returns a fresh defensive copy. Control-plane creations, edits, or deletions committed during a running turn take effect on subsequent turns without mutating the active turn's snapshot.
- Project skills are never persisted into the fake filesystem service (`digitalygo/fake-filesystem-for-agents`); they exist at runtime only as the in-memory per-turn overlay on top of `st.fs`.

### Skill precedence, virtual paths, and write protection

- Precedence order across the three skill layers is:
  1. **Built-in runtime skills** (`filesystem`, `read_wiki`, `read_skills`, `memory`, `execute`, `server_tools`, `write_wiki`, `create_skills`): resolved first in `skill_read`, listed as `<name> (readonly)` in `skill_list`, and reserved against creation in `project_skills`.
  2. **Project skills**: mounted at `/skills/<name>` as a single virtual Markdown file (not a `/skills/<name>/SKILL.md` directory bundle) and listed as `<name> (readonly, project)` in `skill_list`.
  3. **Workspace skills**: stored in the workspace fake filesystem partition under `/skills` (such as `/skills/<name>` or `/skills/<name>/SKILL.md`) and listed without a readonly suffix in `skill_list`.
- When a project skill and a workspace skill or directory share the same `<name>`, `/skills/<name>` resolves to the project skill for that turn (`Read` and `Stat` return the project skill file, `List("/skills")` deduplicates by name using the project entry, and `Read`/`List`/`Stat` on `/skills/<name>/<child>` return `ErrNotADirectory` mapped to `not_a_directory`). The shadowed workspace file is not deleted in the fake filesystem; if the project skill is later deleted or renamed, subsequent turns see the workspace entry again.
- Write protection in `ProjectSkillsFilesystem.Write` is enforced before delegating to the base workspace filesystem:
  - Any write targeting `/`, `/skills`, `/skills/<project-skill-name>`, or any descendant `/skills/<project-skill-name>/...` (including non-canonical slash variants such as `/skills//<name>/` before path normalization, while `..` traversal fails with `ErrInvalidPath` / `invalid_path`) returns `fakesystem.ErrReadOnly`, which both `skill_write` and generic `write` map to structured tool error `read_only`.
  - This protection holds even when the agent has `can_write_skills = true` and derived `write` permission. Writes to non-colliding workspace skill paths (`/skills/<workspace-only>`) and `/wiki` or `/MEMORY.md` continue to follow the agent's existing permissions and base filesystem rules.
- Native read-only skill access is governed by derived `list` and `read` permissions (`skill_list` requires `list`; `skill_read` requires `read`), not by `tools_enabled`: the parent orchestrator exposes only `skill_list` and `skill_read` directly in its root tool catalog when `list` and `read` are enabled (alongside existing orchestration, cron, and authorized client tools, without adding generic `read`, `list`, `stat`, `write`, `skill_write`, wiki, `execute`, or server tools), while subagents additionally expose generic `read`, `list`, and `stat` when permitted. The runtime injects only prompt guidance to discover and read skills on demand (`skill_list` and `skill_read`) and never auto-injects project skill Markdown bodies into system prompts.

### Deletion and content cleanup

- Deleting a single skill via `DELETE /api/v1/projects/{project_id}/skills/{skill_id}` hard-deletes the row from `project_skills`.
- Deleting a project (`DELETE /api/v1/projects/{project_id}`) or company (`DELETE /api/v1/companies/{company_id}`) through `ContentCutService` hard-deletes all `project_skills` rows for the affected project(s) inside the access-cut transaction (`ProjectSkill::query()->where('project_id', $projectId)->delete()`), so no Markdown content remains in PostgreSQL.
- Deleting a workspace (`DELETE /api/v1/workspaces/{workspace_id}`) or chat (`DELETE /api/v1/workspaces/{workspace_id}/chats/{chat_id}`) cleans only that workspace's or chat's content and leaves `project_skills` untouched for the rest of the project.
- Project skill Markdown content is never written to `completions`, `execution_turn_journal`, `ai_usage_scopes`, `ai_invocations`, `chat_events`, `audit_events`, or the Redis usage spool.

### Console management surface

- `apps/console` exposes `/console/skills/` under the project navigation label `Skill di progetto` (`apps/console/src/app/skills/page.tsx`).
- The view is scoped by `?company=<cmp_id>&project=<prj_id>` (`projectSkillsQueryKey(scope)` and `projectSkillQueryKey(scope, skillId)`), lists skills with client-side search across `name`, `description`, and `content`, and opens the create (`?skill=new`) and edit (`?skill=<id>`) forms.
- The editor uses a plain Markdown `<Textarea>` without rendering raw HTML, preserves whitespace, validates name format, reserved names, NUL bytes, and 65,535-character limits, guards dirty drafts and pending mutations on navigation or scope changes, and requires confirmation before deletion.
- UI badges (`Sola lettura per gli agenti`) state that project skills are read-only for runtime agents while remaining editable by authorized human sessions.

## Inputs & outputs

### Inputs

| Input | Source | Rule |
| --- | --- | --- |
| `project_id` (`prj_<ulid>`) | Route parameter `/api/v1/projects/{project_id}/skills*` (plus matching `X-Envai-Project-Id` or Bearer `sub` when present) | Must identify a live project in a live company authorized for the caller; cross-project or unauthorized lookups return `404` |
| `skill_id` (`psk_<ulid>`) | Route parameter on item endpoints | Scoped by `project_id` in the query (`404` when absent or in another project) |
| `name` | JSON request body (`POST`, optional on `PUT`) | Required string, `1..64` chars, `\A[a-z][a-z0-9_-]{0,63}\z`, not in `ProjectSkill::RESERVED_NAMES`, unique per `project_id` |
| `description` | JSON request body (`POST`, optional on `PUT`) | Optional nullable string, max `65535` chars, no NUL bytes |
| `content` | JSON request body (`POST`, optional on `PUT`) | Required non-blank UTF-8 string, max `65535` chars, no NUL bytes, whitespace preserved verbatim |

### Outputs

| Output | Destination | Rule |
| --- | --- | --- |
| `ProjectSkillResource` / `ProjectSkillCollection` | HTTP client (`GET`, `POST`, `PUT`) | `{"data": {"id", "project_id", "created_by_user_id", "name", "description", "content", "created_at", "updated_at"}}` (`200` on `GET`/`PUT`, `201` on `POST`, `204` empty body on `DELETE`) |
| Per-turn `fakesystem.ProjectSkillsFilesystem` | Orchestrator and subagents in `apps/execution-plane` | Virtual read-only `/skills/<name>` files, `<name> (readonly, project)` in `skill_list`, `read_only` on any write attempt |
| `turn.failed` (`project_skills_resolution_failed`) | ATP v3 SSE stream | Emitted before paid provider work if loading or validating `project_skills` fails |

## Edge / failure cases

- **Built-in reserved skill name (`filesystem`, `read_wiki`, `read_skills`, `memory`, `execute`, `server_tools`, `write_wiki`, `create_skills`)**: rejected by control-plane validation with `422` (`The name is reserved.`) and rejected fail-closed by `NewProjectSkillsFilesystem` if ever encountered in storage.
- **Duplicate skill name in the same project**: rejected with `422`; the same skill name in two different projects is allowed and isolated by `(project_id, name)`.
- **Blank, non-UTF-8, NUL-containing, or `> 65535` character content**: rejected with `422`.
- **Non-empty ownership or audit fields supplied in request body (`project_id`, `created_by_user_id`, `user_id`, `workspace_id`, `company_id`, `id`, timestamps)**: rejected by Laravel `prohibited` validation with `422`; null or empty values on those keys are ignored by the action attribute whitelist (`name`, `description`, `content`) and never affect `forceFill` ownership or creator audit fields.
- **Cross-project access by human session or project API key**: returns `404 Not Found` without revealing whether the skill or project exists.
- **Creator user removed from project/company or deleted**: `created_by_user_id` becomes `null` on user record deletion and never invalidates or hides the project skill.
- **Agent with `can_write_skills = true` calls `skill_write` or `write` on `/skills/<project-skill>`, `/skills/<project-skill>/child`, `/skills`, or `/`**: rejected with tool error code `read_only`; underlying workspace files are untouched.
- **Collision with a workspace skill or directory of the same name**: the project skill wins for that turn and shadows the workspace entry without deleting it; deleting the project skill restores visibility of the workspace entry on the next turn.
- **Mid-turn API edit or deletion**: the running turn keeps its initial snapshot across parent and subagents; the next turn loads the updated rows.
- **PostgreSQL error or missing `SELECT` grant on `project_skills` at turn admission**: turn fails closed with `project_skills_resolution_failed` before any paid model call.

## Acceptance criteria

- [ ] Migration `2026_10_27_000001_create_project_skills_table.php` is incremental and schema-only, creating `project_skills` with `unique (project_id, name)`, `restrictOnDelete()` on `project_id`, and `nullOnDelete()` on nullable `created_by_user_id`.
- [ ] All five CRUD endpoints under `/api/v1/projects/{project_id}/skills` authorize both verified human sessions and project API keys of `{project_id}`, enforce name, reserved-name, UTF-8, NUL, and 65,535-character rules, preserve significant whitespace, reject non-empty prohibited ownership or audit fields with `422` while ignoring any null or empty values via the action whitelist (`name`, `description`, `content`) and `ProjectContext` `forceFill`, and return `404` across project boundaries.
- [ ] The Go runtime role holds `SELECT` only on `project_skills` (verified through PgBouncer transaction pooling with `INSERT`, `UPDATE`, and `DELETE` denied with SQLSTATE `42501`), loads active project skills once per turn after key reauthorization, and fails closed with `project_skills_resolution_failed` before paid work on query or validation error.
- [ ] `ProjectSkillsFilesystem` exposes project skills at `/skills/<name>`, lists them as `<name> (readonly, project)` in `skill_list`, enforces `built-in > project > workspace` precedence without deleting shadowed workspace skills, and blocks `skill_write` and generic `write` on `/`, `/skills`, `/skills/<name>`, and `/skills/<name>/*` with `read_only` even when `can_write_skills` is true.
- [ ] The parent orchestrator root tool catalog exposes native `skill_list` when derived `list` is true and `skill_read` when derived `read` is true (gated by `list` and `read` rather than `tools_enabled`), executes direct `skill_list` and `skill_read` calls against the per-turn `ProjectSkillsFilesystem` snapshot without subagent delegation, injects only skill-discovery prompt guidance rather than full project skill bodies, and does not expose generic filesystem (`read`, `list`, `stat`, `write`), wiki, `skill_write`, `execute`, or server tools on the parent.
- [ ] Deleting a project or company hard-deletes its `project_skills` rows during the access cut, while deleting a workspace preserves `project_skills`, and no skill Markdown content is stored in usage, completion, journal, trace, audit, or Redis spool records.
- [ ] The console route `/console/skills/` (`Skill di progetto`) supports project-scoped listing, search, creation, plain-text Markdown editing, draft/pending navigation guards, and confirmed deletion over the human session API.

## Constraints / non-goals

- Project skills are single Markdown documents at `/skills/<name>`, not multi-file directories or executable bundles.
- No version history, diffing, or rollback of skill edits is stored.
- Project skills are shared across all agents, teams, and workspaces in the project; there is no per-agent or per-team skill assignment filter.
- Runtime agents cannot create, update, or delete project skills and never receive control-plane tokens or direct SQL access.
- Rollout of `2026_10_27_000001_create_project_skills_table.php` and `GRANT SELECT ON project_skills` follows the standard one-shot migration-then-grant-then-gateway sequence; schema and code changes in the repository do not automatically migrate or grant deployed environments.
