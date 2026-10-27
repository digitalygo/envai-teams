# Shared project skills

Shared project skills (`psk_<ulid>`) let you define reusable Markdown instructions once on a project (`prj_<ulid>`) and make them available to every agent team and workspace in that project. Unlike workspace skills stored in the fake filesystem, shared project skills are fixed for runtime agents: agents can list and read them at `/skills/<name>`, but cannot overwrite or delete them even when `can_write_skills` and the `write` permission are enabled.

For architecture and normative rules, see the [Shared fixed project skills directive](../../apps/control-plane/substrate/directives/orchestration/DRC-envai-project-shared-skills.md). For workspace-scoped files (`/wiki`, workspace `/skills`, and `/MEMORY.md`), see [Workspace knowledge](workspace-knowledge.md).

## How skill layers interact

Envai Teams exposes three skill layers under `/skills` and through the `skill_list` and `skill_read` tools:

| Layer | Scope | Runtime path | `skill_list` entry | Agent write access |
| --- | --- | --- | --- | --- |
| Built-in skills (`filesystem`, `read_wiki`, `read_skills`, `memory`, `execute`, `server_tools`, `write_wiki`, `create_skills`) | Platform runtime | Resolved by name in `skill_read` | `<name> (readonly)` | Never writable; names are reserved against creation in `project_skills` |
| Shared project skills (`project_skills`) | Project (`prj_<ulid>`) across all its workspaces and teams | Virtual single file `/skills/<name>` | `<name> (readonly, project)` | Never writable (`read_only` on both `skill_write` and generic `write`) |
| Workspace skills (`internal/fakesystem`) | Single workspace (`wsp_<ulid>`) | `/skills/<name>` or `/skills/<name>/SKILL.md` in the workspace fake filesystem | `<name>` | Writable when the agent has `can_write_skills: true` and derived `write` permission |

Key runtime rules:

- **Precedence (`built-in > project > workspace`)**: built-in skill names are rejected when creating or renaming a project skill. If a project skill and a workspace skill or directory have the same `<name>`, `/skills/<name>` resolves to the project skill for that turn. The workspace file is hidden for that turn without being deleted from the fake filesystem; if you later delete or rename the project skill, subsequent turns see the workspace skill again.
- **Single virtual file at `/skills/<name>`**: each project skill is mounted as a single file at `/skills/<name>` (not a `/skills/<name>/SKILL.md` directory bundle). Reading or listing `/skills/<name>/<child>` returns `not_a_directory`.
- **Per-turn snapshot**: the execution gateway loads active `project_skills` rows once per turn after key reauthorization and before title generation or paid model calls. The parent orchestrator and all delegated subagents share that immutable snapshot for the turn, while API or console edits apply starting on the next turn. If loading or validating project skills fails at turn admission, the turn fails closed with `turn.failed` code `project_skills_resolution_failed` before any paid provider call.
- **Direct orchestrator access and tool permissions**: both the parent orchestrator and delegated subagents can discover and read skills directly when their derived permissions allow it (`skill_list` requires `list` and `skill_read` requires `read`). Native read-only skill access is controlled by those `list` and `read` permissions, not by `tools_enabled`. The parent orchestrator can call `skill_list` and `skill_read` directly on the per-turn snapshot without delegating to a subagent, while generic filesystem tools (`read`, `list`, `stat`) remain subagent tools and the parent does not gain generic filesystem, wiki, write (`write` or `skill_write`), `execute`, or server tools. Runtime prompts include only guidance to discover and read skills on demand and never auto-inject full project skill Markdown content into the prompt.
- **Lifecycle and cleanup**: deleting a single workspace (`DELETE /api/v1/workspaces/{workspace_id}`) leaves `project_skills` intact. Deleting a project (`DELETE /api/v1/projects/{project_id}`) or company (`DELETE /api/v1/companies/{company_id}`) hard-deletes all `project_skills` rows for that project during the transactional access cut.

## Validation rules

| Field | Constraints |
| --- | --- |
| `name` | Required on `POST`, optional on `PUT`. 1 to 64 ASCII characters matching `^[a-z][a-z0-9_-]{0,63}$`. Must be unique within the project (`(project_id, name)`) and must not be one of the eight reserved built-in names (`filesystem`, `read_wiki`, `read_skills`, `memory`, `execute`, `server_tools`, `write_wiki`, `create_skills`). |
| `description` | Optional and nullable on `POST` and `PUT`. Up to 65,535 Unicode characters with no NUL (`\0`) bytes. |
| `content` | Required on `POST`, optional (non-null when present) on `PUT`. Valid UTF-8 Markdown up to 65,535 Unicode characters with at least one non-whitespace character and no NUL (`\0`) bytes. Leading, trailing, and internal whitespace and line breaks are preserved verbatim. |
| Prohibited body fields | `id`, `project_id`, `created_by_user_id`, `user_id`, `workspace_id`, `company_id`, `created_at`, and `updated_at` use Laravel `prohibited` validation: non-empty values are rejected with `422 Unprocessable Entity`, while null or empty values are ignored because store and update actions both whitelist only `name`, `description`, and `content`. Creation alone assigns `project_id` and nullable `created_by_user_id` from the trusted `ProjectContext`; updates never change either. |

## Manage project skills over the HTTP API

All five endpoints live under `$BASE_URL/api/v1/projects/{project_id}/skills` and accept either:

- A **project API key** (`Authorization: Bearer <token>`) whose `sub` is `$PROJECT_ID`.
- A **verified human cookie session** authorized on `$PROJECT_ID` (with `X-CSRF-TOKEN` on `POST`, `PUT`, and `DELETE`).

Set your service origin and project ID, and read your project API key silently in an interactive Bash shell with `xtrace` disabled (`set +x`) so the secret is never echoed to stdout, shell history, or trace logs. The examples below pass the `Authorization` header through Bash process substitution (`--header @<(printf 'Authorization: Bearer %s\n' "$ENVAI_API_KEY")`), which uses the `printf` shell builtin and passes only a `/dev/fd/...` descriptor path in `curl` process arguments while keeping standard input (`--data-binary @-`) free for JSON request bodies:

```bash
set +x
set -o pipefail
export BASE_URL="http://localhost:8111"
export PROJECT_ID="prj_01j5abcdefghjkmnpqrstvwxyz"
read -r -s -p "Project API key: " ENVAI_API_KEY
printf '\n'
```

### 1. Create a project skill (`POST /api/v1/projects/{project_id}/skills`)

```bash
SKILL_ID="$(
  jq -n '{
    name: "release-policy",
    description: "Mandatory release checklist for all project teams.",
    content: "# Release policy\n\n- Verify contract version 3 headers.\n- Run delta tests before opening a pull request.\n"
  }' \
  | curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/projects/$PROJECT_ID/skills" \
    --header @<(printf 'Authorization: Bearer %s\n' "$ENVAI_API_KEY") \
    -H "Accept: application/json" \
    -H "Content-Type: application/json" \
    --data-binary @- \
  | jq -er '.data.id'
)"
export SKILL_ID
echo "SKILL_ID=$SKILL_ID"
```

The endpoint returns `201 Created` with `.data` containing `id` (`psk_<ulid>`), `project_id`, `created_by_user_id` (`null` when created with a project API key, or the user ID when created from a human session), `name`, `description`, `content`, `created_at`, and `updated_at`.

### 2. List project skills (`GET /api/v1/projects/{project_id}/skills`)

```bash
curl --fail-with-body --silent --show-error \
  "$BASE_URL/api/v1/projects/$PROJECT_ID/skills" \
  --header @<(printf 'Authorization: Bearer %s\n' "$ENVAI_API_KEY") \
  -H "Accept: application/json" \
| jq .
```

The response returns `200 OK` with `.data` as an array ordered by `name` ascending, then `id` ascending.

### 3. Get a single project skill (`GET /api/v1/projects/{project_id}/skills/{skill_id}`)

```bash
curl --fail-with-body --silent --show-error \
  "$BASE_URL/api/v1/projects/$PROJECT_ID/skills/$SKILL_ID" \
  --header @<(printf 'Authorization: Bearer %s\n' "$ENVAI_API_KEY") \
  -H "Accept: application/json" \
| jq .
```

If `{skill_id}` does not exist or belongs to another project, the endpoint returns `404 Not Found`.

### 4. Update a project skill (`PUT /api/v1/projects/{project_id}/skills/{skill_id}`)

`PUT` accepts partial updates (`name`, `description`, and `content` are each optional when updating):

```bash
jq -n '{
  description: "Updated release and rollout policy.",
  content: "# Release policy\n\n- Verify contract version 3 headers.\n- Apply migrations and Go SELECT grants before starting gateway replicas.\n"
}' \
| curl --fail-with-body --silent --show-error \
  -X PUT "$BASE_URL/api/v1/projects/$PROJECT_ID/skills/$SKILL_ID" \
  --header @<(printf 'Authorization: Bearer %s\n' "$ENVAI_API_KEY") \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  --data-binary @- \
| jq .
```

### 5. Delete a project skill (`DELETE /api/v1/projects/{project_id}/skills/{skill_id}`)

```bash
curl --fail-with-body --silent --show-error \
  -X DELETE "$BASE_URL/api/v1/projects/$PROJECT_ID/skills/$SKILL_ID" \
  --header @<(printf 'Authorization: Bearer %s\n' "$ENVAI_API_KEY") \
  -H "Accept: application/json"
```

The endpoint hard-deletes the row and returns `204 No Content`.

When you finish running the commands, clear the token variable from your shell:

```bash
unset ENVAI_API_KEY
```

## Manage project skills in the console

Signed-in users with project access can manage shared project skills in the web console at `/console/skills/?company=<cmp_id>&project=<prj_id>` (**Skill di progetto** in the sidebar):

- Search skills by name, description, or Markdown content, or click **Crea skill** (`?skill=new`) to open the creation form.
- Edit the skill name, optional description, and plain-text Markdown content in a `<Textarea>` (the console never renders skill Markdown as raw HTML and preserves whitespace).
- Badges (`Sola lettura per gli agenti`) indicate that agents read the skill without write access, while authorized human sessions can edit or delete it with confirmation.
- Unsaved drafts and in-flight saves or deletes are guarded against accidental navigation or scope switching.

See [Console foundation](../contributing/console.md) for the full console architecture and workflow.
