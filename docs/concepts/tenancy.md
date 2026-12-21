# Companies, projects, and principals

Envai Teams organizes resources, credentials, and usage accounting around companies and projects rather than individual user accounts. A company owns projects, a project owns every operational resource and API key, and people collaborate across companies and projects through explicit memberships.

> [!note]
> The user, company, and project tenancy model is implemented on `feature/user-company-projects` pending final verification gates. See the [Tenancy cutover and migration runbook](../self-hosting/tenancy-cutover-runbook.md) for rollout prerequisites and current verification status.

## Ownership hierarchy

Every operational resource belongs to a single project inside a company:

```mermaid
flowchart TD
  Company[Company - cmp_ulid] --> Project[Project - prj_ulid]
  Project --> Keys[API keys - key_ulid]
  Project --> Agents[Agent definitions - agt_ulid]
  Project --> Teams[Teams - team_ulid]
  Project --> Skills[Project skills - psk_ulid]
  Project --> Tools[Client tools - twl_ulid]
  Project --> Media[Image uploads and generations - upl_ulid / igr_ulid]
  Project --> Workspaces[Workspaces - wsp_ulid]
  Workspaces --> Chats[Chats - cht_ulid]
  Workspaces --> Wiki[Workspace files and wiki sources]
  Chats --> Attachments[Chat attachments and turns]
```

- **Company (`cmp_<ulid>`)**: top-level organizational boundary with a required `name`. Requires no tax identifier, domain, slug, or global name uniqueness.
- **Project (`prj_<ulid>`)**: belongs to one company (`company_id`), requires a `name`, and accepts a nullable `description`.
- **Project-owned resources**: API keys (`api_keys`), agent definitions (`agent_definitions`), teams (`teams`), shared project skills (`project_skills`), workspaces (`workspaces`), client tools (`project_tools`), image uploads (`image_uploads`), and image generation requests (`image_generation_requests`) carry a non-null `project_id`. See [Shared project skills](../guides/project-skills.md) for how `project_skills` are mounted read-only at `/skills/<name>` across all workspaces and teams in the project.
- **Workspace and chat descendants**: chats (`chats`), team members (`team_agents`), completions, turn journals, usage scopes, invocations, chat contexts, chat events, chat attachments, and wiki sources/operations carry `project_id` enforced by composite foreign keys so a chat, its workspace, and its team always agree on the same project.
- **No cross-project or cross-company transfers**: project ownership and a project's `company_id` are immutable. No request body, header, or route parameter can move a resource to another project or move a project to another company.
- **Creator is audit provenance only**: `created_by_user_id` and `actor_user_id` are nullable audit columns (`ON DELETE SET NULL`) with no authorization meaning. Removing a user from a project or company, or deleting the user record, never deletes, revokes, or invalidates the keys or resources that person created.
- **Platform-scoped catalogs**: upstream AI provider credentials and the LLM and image model catalogs (`GET /api/v1/models` and `GET /api/v1/images/models`) remain platform-wide. `GET /api/v1/models` filters its `"type": "team"` entries to the caller's project when a project context is present.

## Human roles and principals

The platform separates human sessions from project credentials:

1. **`UserPrincipal` (human session)**: an authenticated person signed in with email and password over a first-party cookie session (`auth:web`). Permissions are evaluated live on every request from current database memberships and flags.
2. **`ProjectKeyPrincipal` (project API key)**: an automated integration authenticating with `Authorization: Bearer envai_sk_<ulid><jwt>`. It represents the target project (`sub: "prj_<ulid>"`) and key (`jti: "key_<ulid>"`) only, never resolves to a `User`, and never inherits the creator's memberships or admin roles.

### Company roles and global super admin

A user can belong to multiple companies at the same time and hold a different role in each company (`company_memberships.role`):

- **Company `user`**: sees only the projects explicitly assigned to them in that company (`project_memberships`). Within an assigned project, a `user` has full create, read, update, and delete access to all project resources (agents, teams, workspaces, chats, files, and client tools), can create, list, and revoke any API key of that project, and can read that project's usage and logs.
- **Company `admin`**: sees and manages every project in that company without needing `project_memberships` rows. Manages company details, members, roles, invitations, projects, and project member assignments, and reads aggregated company usage (`GET /api/v1/companies/{company}/usage`).
- **Global `super admin` (`users.is_super_admin = true`)**: a platform-level flag separate from company roles. Can inspect and manage all companies, projects, and platform user identities (`/api/v1/users*`), update global super-admin flags (`PUT /api/v1/users/{user}/platform-role`), and access the `/admin` panel. Never granted through registration, invitations, profile updates, or company membership endpoints.

### Permission matrix

| Operation | Company `user` | Company `admin` | Global `super admin` | Project API key |
| --- | --- | --- | --- | --- |
| Create a new company (`POST /api/v1/companies`, becomes its `admin`) | Yes | Yes | Yes | No (`401`) |
| Manage company details, members, roles, and invitations | No (`403`) | Own company | All companies | No (`401`) |
| Create, update, or delete projects | No (`403`) | Own company | All companies | No (`401`) |
| Assign or remove project members (`/api/v1/projects/{project}/members*`) | No (`403`) | Own company | All companies | No (`401`) |
| CRUD project resources (agents, teams, workspaces, chats, tools, files) | Assigned projects | All company projects | All projects | Own project only |
| Create, list, or revoke project API keys (`/api/v1/api-keys*`) | Assigned projects | All company projects | All projects | No (`401`) |
| Start paid work (chat turns, media, wiki runs, conversions) | Via a project key (`403` on session) | Via a project key (`403` on session) | Via a project key (`403` on session) | Own project only |
| Read project usage and logs (`/api/v1/projects/{project}/{usage,logs}`) | Assigned projects | All company projects | All projects | Own project only |
| Read aggregated company usage (`GET /api/v1/companies/{company}/usage`) | No (`403`) | Own company | All companies | No (`401`) |
| List users or update `is_super_admin` (`/api/v1/users*`) | No (`403`) | No (`403`) | Yes (audited) | No (`401`) |

## Registration, invitations, and admin continuity

### Public registration versus company invitations

- **Public registration (`POST /api/v1/auth/register`)**: runs in one database transaction that creates the `User` (with a normalized lowercase trimmed email), creates one initial `Company` (`company_name`), and grants the user `admin` membership in that company. It creates no default project, agent, team, workspace, client tool, or API key, does not authenticate the user into a session, and sends a custom English Envai Teams verification email (`Verify your email for Envai Teams`) whose `/console/verify-email/#verification_url=...` link wraps the 60-minute signed `GET /api/v1/auth/email/verify/{id}/{hash}` URL. The signed verification endpoint marks the target user verified without requiring an authenticated session or altering any existing authenticated identity and returns `{"data":{"email_verified":true}}` with no PII; the user signs in explicitly via `POST /api/v1/auth/login`.
- **Additional companies (`POST /api/v1/companies`)**: any authenticated user with a verified email can create additional companies and becomes `admin` of each created company.
- **Inviting collaborators (`POST /api/v1/companies/{company}/invitations`)**: a company `admin` or `super admin` invites a normalized email address with a proposed role (`user` or `admin`). The server generates a random secret token, stores only its SHA-256 hash (`token_hash`), sets `expires_at` (default 7 days via `ENVAI_INVITATION_EXPIRY_DAYS`), and queues an encrypted notification after commit. Listing invitations (`GET .../invitations`) never exposes the token. Resending (`POST .../invitations/{invitation}/resend`) rotates the secret hash and extends expiry; deleting (`DELETE .../invitations/{invitation}`) revokes a pending invitation.
- **Accepting an invitation**:
  - **New user without an account (`POST /api/v1/auth/register-from-invitation`)**: accepts `token`, `name`, `email` (must match the invitation's normalized email), `password`, and `password_confirmation`. Creates the user profile (marking `email_verified_at` immediately), creates the `CompanyMembership` in the inviting company, and marks the invitation `accepted` without creating a separate personal company. If an account with that email already exists, the endpoint returns `409 Conflict` (`An account with this email already exists. Log in to accept the invitation.`) and never links the existing account to the submitted password.
  - **Existing user (`POST /api/v1/invitations/accept`)**: requires an authenticated human session whose normalized user email matches the invitation email. Creates the `CompanyMembership` (marking the user's email verified if not already verified) and creates no extra company.
  - **Invalidation when inviter loses authority**: if the user who sent a pending invitation is removed from the company or demoted from `admin`, their pending invitations for that company are invalidated before acceptance (`422`), while already accepted memberships remain intact.
- **Project assignments (`PUT /api/v1/projects/{project}/members/{user}` and `DELETE .../{user}`)**: invitations grant company membership only. For members with the `user` role, a company `admin` or `super admin` assigns specific projects after invitation acceptance. Removing a user from a company (`DELETE /api/v1/companies/{company}/members/{user}`) atomically deletes their `project_memberships` in that company while leaving their created resources and API keys untouched.

### Continuity protections: last company admin and last global super admin

- **Last company admin protection**: every active company must retain at least one `admin`. Attempting to demote (`PUT /api/v1/companies/{company}/members/{user}`) or remove (`DELETE /api/v1/companies/{company}/members/{user}`) the last `admin` of a company locks the company's admin memberships in a transaction and rejects the request with `409 Conflict`. Explicitly deleting the company (`DELETE /api/v1/companies/{company}`) is a separate administrative action and is not blocked by last-admin protection.
- **First super admin bootstrap and last global super admin protection**:
  - No migration or production seeder grants `is_super_admin`. An operator grants the first global super admin to an existing user account via `make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="envai:grant-super-admin {email}"` (or `php artisan envai:grant-super-admin {email}` inside the `control-plane` container), which acquires a shared transaction-scoped PostgreSQL advisory lock (`GlobalAdminLock`), verifies that no super admin exists yet, sets `is_super_admin = true`, and writes an audit event (`actor_type: "system"`).
  - Once at least one super admin exists, `PUT /api/v1/users/{user}/platform-role` acquires the same advisory lock, re-reads the caller's live `is_super_admin` flag, and locks the target user row. A super admin can promote another user or step down (`is_super_admin: false`) when at least one other super admin remains. Any request that would leave zero global super admins (including self-demotion or concurrent demotion requests) is rejected with `409 Conflict` and recorded in `audit_events` (`result: "failure"`, `reason: "last_super_admin"`).

## Project context and paid-work boundaries

### Resolving project context (`X-Envai-Project-Id`)

- **Human session on root collections**: when calling `/api/v1/agents`, `/api/v1/teams`, `/api/v1/workspaces`, `/api/v1/tools`, or `/api/v1/api-keys` with a cookie session, you must pass the target project ID (`prj_<ulid>`) in the `X-Envai-Project-Id` header. Omitting the header returns `422 validation_error` (`The X-Envai-Project-Id header is required.`). Supplying a project outside your visibility returns `404 not_found`. On `GET /api/v1/models`, `X-Envai-Project-Id` is optional: when omitted, a human session receives only the global `"type": "llm"` catalog and `defaults`; when supplied, the response also includes that project's `"type": "team"` entries.
- **Human session on route-scoped endpoints**: on `/api/v1/workspaces/{workspace}/*`, `/api/v1/agents/{agent}`, `/api/v1/teams/{team}`, `/api/v1/tools/{tool}`, `/api/v1/api-keys/{apiKey}`, and `/api/v1/projects/{project}/{usage,logs}`, the control plane resolves the project from the route model (or from `X-Envai-Project-Id` when provided) and verifies that every route parameter belongs to the same project (`404 not_found` on any mismatch). There is no mutable `current_project_id` stored in the session.
- **Project API key (`Authorization: Bearer envai_sk_...`)**: derives its project directly from the token's `sub` (`prj_<ulid>`). You do not need to send `X-Envai-Project-Id` with a bearer token; if you do send `X-Envai-Project-Id` and its value differs from the key's project, the request is rejected with `403 access_denied` (`The project header does not match the API key project.`).

### Paid work versus management boundaries

- **Starting paid work requires a project API key**: only a valid `ProjectKeyPrincipal` can initiate operations that incur provider, conversion, or sandbox usage (ATP v3 chat turns on `POST /api/v1/atp/v3/chats/{chat_id}/{messages,fork,restore}`, image uploads and generations on `POST /api/v1/images/{uploads,generations}`, workspace file PDF conversions on `POST /api/v1/workspaces/{workspace}/files/convert-to-pdf`, chat attachment uploads and retries on `POST /api/v1/workspaces/{workspace}/chats/{chat}/attachments*`, and wiki source uploads, outbox staging, and inbox/outbox/sync runs on `POST /api/v1/workspaces/{workspace}/{files/sources,wiki/*}`). Calling any of those endpoints with a human session returns `403 access_denied`. The server never invents or borrows a key on behalf of a browser session.
- **Managing identity, tenancy, and API keys requires a human session**: `/api/v1/auth/*`, `/api/v1/companies*`, `/api/v1/projects/{project}`, `/api/v1/projects/{project}/members*`, `/api/v1/invitations/accept`, `/api/v1/users*`, and `/api/v1/api-keys*` reject `Authorization` headers with `401 unauthenticated`.

## Attribution, accounting, and reporting

### Per-turn and per-operation origin provenance

- Every billable operation captures `(project_id, api_key_id)` immutably at admission before any upstream provider request is sent, and persists that provenance across `execution_turn_journal`, `completions`, `ai_usage_scopes`, `ai_invocations`, `chat_events`, `chat_message_inputs`, `chat_attachments`, `wiki_sources`, `wiki_operations`, `image_uploads`, `image_generation_requests`, and the Redis spool.
- **Shared chat history, per-turn payer**: a chat belongs to the workspace and project, and all keys of that project share the same conversation history. Each turn records its own initiating `api_key_id`. SSE subscribers (`GET /api/v1/atp/v3/chats/{chat_id}/events`) never become the payer for a turn started by another key.
- **Separate control-action key**: `cancel`, `steer`, and `tool-output` requests on an active turn may be sent by another valid key of the same project. The gateway records the caller in `chat_events.actor_api_key_id` without overwriting the turn's origin `api_key_id`.
- **Idempotent retries preserve origin attribution**: repeating an idempotent request (such as a wiki upload/run, chat attachment upload/retry, keyed chat message, or `POST /api/v1/images/generations` with an optional `Idempotency-Key` header within the 2-hour live generation window) with the same payload returns the original resource and keeps the original `api_key_id`, even if retried with a different valid key of the same project. Reusing the same idempotency key with a different payload returns `409 Conflict`.

### Usage and log endpoints

Authorized project members (`user` assigned to the project, company `admin`, or `super admin`) and active keys of the project can query project usage and sanitized execution logs:

- **`GET /api/v1/projects/{project}/usage`**: returns paginated daily usage buckets (`date`, `totals`, `invocation_count`, `unknown_invocations`, `not_submitted_invocations`, `completion_count`, `by_api_key`, and `media` totals/observations). Supports optional query parameters `from` (`YYYY-MM-DD`), `to` (`YYYY-MM-DD`, maximum 365-day window configured by `ENVAI_REPORTING_MAX_DAYS`, default 30 days), `api_key_id`, `page`, and `per_page` (default 100, default max 200).
- **`GET /api/v1/projects/{project}/logs`**: returns paginated sanitized `chat_events` metadata for the project (`id`, `project_id`, `api_key_id`, `actor_api_key_id`, `chat_id`, `workspace_id`, `seq`, `turn_id`, `type`, `ts`, `agent`, `data`). Prompts, message text, and tool outputs are stripped by `TraceMetadata`. Supports optional `from`, `to` (up to 365 days by default), `chat_id`, `api_key_id` (matches either `api_key_id` or `actor_api_key_id`), `type`, `page`, and `per_page` (default 100, default max 200).
- **`GET /api/v1/companies/{company}/usage`**: reserved to company `admin` members of `{company}` and global `super admin` users (human session only). Returns the same daily usage structure aggregated across all projects of the company (including a `by_project` breakdown per day) and accepts an optional `project_id` filter in addition to `from`, `to`, `api_key_id`, `page`, and `per_page`.

Accounting rules across both usage endpoints:

- **No double counting**: provider invocation costs come from `ai_invocations` joined with canonical `usage_cost_observations` (`provider_reported` preferred over `tariff_calculated`), while `completions` contributes turn completion counts (`completion_count`) and `media_billing_aggregates` contributes image generation totals.
- **Exact decimals and separate currencies**: currency totals are normalized decimal strings grouped by ISO currency code (`[{ "currency": "USD", "amount": "0.040000" }]`) and are never summed across different currencies.
- **Unknown costs stay unknown**: invocations without a priced observation increment `unknown_invocations` (never coerced to `0`), invocations cancelled before provider submission (`provider_not_submitted`) increment `not_submitted_invocations`, and image generations without a known price or currency increment `media.unknown_observations` or `media.unknown_currency_observations` (`currency = 'XXX'`).

## Deletion, tombstones, and content cleanup

Deleting a company (`DELETE /api/v1/companies/{company}`), project (`DELETE /api/v1/projects/{project}`), workspace (`DELETE /api/v1/workspaces/{workspace}`), or chat (`DELETE /api/v1/workspaces/{workspace}/chats/{chat}`) performs an immediate transactional access cut followed by asynchronous physical content removal:

### 1. Immediate access cut and content-free tombstones (`ContentCutService`)

- Inside a database transaction that acquires ordered row locks and the exclusive workspace content advisory lock (`pg_advisory_xact_lock(hashtext('envai.workspace.content'), hashtext(workspace_id))`), the control plane soft-deletes (`deleted_at`) the target and its active descendants.
- All API keys of a deleted project or company have `revoked_at` set and their `name` replaced with `deleted-<id>`. Project and company memberships and pending invitations in the deleted scope are removed.
- User-authored strings on tombstoned rows are scrubbed in place: `chats.title` is set to `null`, `workspaces.name` to `deleted-<id>` and `metadata` to `[]`, `agent_definitions` (`system_prompt`, `description`, `model`, `tools_enabled`, `external_tools_enabled`, `permissions`, `config`), `teams` (`name`, `description`), `project_tools` (`name`, `description`, `parameters`), `projects` (`name`, `description`), and `companies` (`name`) are scrubbed to content-free tombstones, and `project_skills` rows for the deleted project or company are hard-deleted immediately (`DELETE /api/v1/workspaces/{workspace}` leaves `project_skills` intact).
- Accounting records (`completions`, `ai_usage_scopes`, `ai_invocations`, `usage_cost_observations`, and `media_billing_aggregates`) use `RESTRICT` foreign keys toward tombstoned parents and are never deleted when a user, chat, workspace, project, or company is removed.

### 2. Observable cleanup intents (`content_cleanup_intents`)

- The delete endpoint enqueues durable `cln_<ulid>` intent rows (`kind` in `chat`, `workspace`, `project`, or `company`, initial `status: "pending"`, and `deadline_at` set to `now + ENVAI_CLEANUP_DEADLINE_SECONDS`, default 60 seconds), dispatches `ProcessContentCleanup` after commit, and returns `200 OK` with a `CleanupResource`:

```json
{
  "data": {
    "resource_type": "workspace",
    "resource_id": "wsp_01j5abcdefghjkmnpqrstvwxyz",
    "cleanup": [
      {
        "id": "cln_01j5abcdefghjkmnpqrstvwxyz",
        "kind": "workspace",
        "status": "pending",
        "attempts": 0,
        "deadline_at": "2026-10-20T12:01:00.000000Z",
        "started_at": null,
        "finished_at": null,
        "last_error_code": null
      }
    ]
  }
}
```

- Workers delete `chat_contexts`, `chat_message_inputs`, chat attachments and S3 objects, wiki sources/artifacts and S3 objects, fake-filesystem workspace files, and active project media graphs. Go fake-filesystem writes acquire the corresponding shared advisory lock (`pg_advisory_xact_lock_shared`) and re-verify that the workspace, project, and company are not deleted so late runtime writes cannot resurrect deleted files.
- An intent transitions to `completed` only after all underlying content and child intents are confirmed removed. If a step fails or exceeds `deadline_at`, the intent remains `pending` for retry and logs `content_cleanup_pending` or `content_cleanup_overrun` warnings; workers never restore a deleted resource.

## Related documentation

- [Authentication reference](../reference/authentication.md) for session cookies, CSRF headers, project API key JWT claims, and `X-Envai-Project-Id` examples.
- [HTTP API reference](../reference/api.md) for the complete endpoint inventory.
- [Tenancy cutover and migration runbook](../self-hosting/tenancy-cutover-runbook.md) for schema migrations `000001` through `000007`, PostgreSQL grants, and rollout ordering.
