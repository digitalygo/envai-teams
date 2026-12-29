# HTTP API reference

Envai Teams exposes a combined HTTP and Server-Sent Events (SSE) surface across two runtime planes:

- The **control plane** (Laravel 13) serves human session authentication, company and project tenancy, API key management, the model catalog, and project-scoped CRUD operations for agent definitions, teams, shared project skills, client tools, workspaces, workspace files, managed Wiki V1 resources, chats, completion metadata, usage and logs, image generations, and public JWKS documents.
- The **execution plane** (Go gateway) serves the Agent Team Protocol (ATP) chat execution and streaming endpoints. Streaming bytes never pass through the PHP control plane.

The authoritative machine-readable specification for both planes is [`packages/contracts/openapi.yaml`](../../packages/contracts/openapi.yaml) (`docs/openapi.yaml` is maintained as a byte-identical compatibility mirror).

## Base URL and path prefix

In all examples across this documentation, `$BASE_URL` represents the root service origin (scheme, host, and optional port, such as `https://your-envai-origin.example` or `http://localhost:8111`) **without** a trailing `/api/v1`.

- **Canonical `/api/v1` prefix**: every public API endpoint on both planes lives under `$BASE_URL/api/v1/...`.
- **Root-origin JWKS exceptions**: the two public JSON Web Key Set endpoints are served at the root origin outside `/api/v1`:
  - `GET $BASE_URL/.well-known/jwks.json`
  - `GET $BASE_URL/.well-known/wiki-webhook-jwks.json`
  In `packages/contracts/openapi.yaml`, top-level `servers` entries include the `/api/v1` base path (`http://localhost:8111/api/v1` and `http://localhost:8081/api/v1`), whereas those two `.well-known` paths override `servers` at the operation level (`http://localhost:8111`) so code generators resolve them against the root origin.
- **No legacy `/v1` alias**: requests to `/v1` or `/v1/*` are rejected with `404 Not Found` and are never redirected.
- **Internal health probes**: `GET /api/v1/up` (`healthCheck`) is the public OpenAPI health endpoint. Unprefixed `GET /up` (Laravel), `GET /health` (Go gateway), and `GET /healthz` (Caddy edge) are internal container probes.

## Contract version negotiation

Canonical ATP v3 execution routes, authenticated Wiki V1 and source routes, and completion metadata reads negotiate the contract version through the `X-Envai-Contract-Version` request and response header:

```text
X-Envai-Contract-Version: 3
```

1. Send `X-Envai-Contract-Version: 3` on every request to `/api/v1/atp/v3/*`, `/api/v1/workspaces/{workspace_id}/files/sources*`, `/api/v1/workspaces/{workspace_id}/wiki/*`, and `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions*`.
2. Require `X-Envai-Contract-Version: 3` in the response headers before parsing JSON bodies or consuming an SSE stream. Negotiated responses also include `Vary: X-Envai-Contract-Version`.
3. Omitting the header defaults to legacy version `2`, which is rejected with `426 Upgrade Required` (`error.code: "contract_upgrade_required"`, header `X-Envai-Required-Contract-Version: 3`) on all `/api/v1/atp/v3/*` routes, all legacy `/api/v1/chats/{chat_id}/*` mutations, all authenticated Wiki V1 routes, and any completion page or legacy event tail containing nullable or non-USD costs.
4. Sending a malformed, duplicate, or unsupported header value (anything other than a single `2` or `3`) returns `400 Bad Request` (`error.code: "unsupported_contract_version"`).

Unrelated control-plane CRUD endpoints (`/api/v1/auth/*`, `/api/v1/companies*`, `/api/v1/projects*`, `/api/v1/invitations/*`, `/api/v1/users*`, `/api/v1/workspaces`, `/api/v1/agents`, `/api/v1/teams`, `/api/v1/tools`, `/api/v1/models`, `/api/v1/api-keys`, `/api/v1/images/*`) and the public `/.well-known/*` endpoints do not require `X-Envai-Contract-Version`.

## Combined OpenAPI operations by resource group

The tables below list every operation defined in [`packages/contracts/openapi.yaml`](../../packages/contracts/openapi.yaml), showing the full request path relative to `$BASE_URL`. For authentication rules, CSRF, and `X-Envai-Project-Id` project context resolution, see [Authentication reference](authentication.md) and [Companies, projects, and principals](../concepts/tenancy.md).

### System and public JWKS

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/api/v1/up` | `healthCheck` | Control | None | Public health check (`{"data":{"status":"up"}}`). |
| `GET` | `/.well-known/jwks.json` | `getJwks` | Control | None | Public Ed25519 signing keys (`kid: sig_<ulid>`) for API key JWTs and client tool signatures. |
| `GET` | `/.well-known/wiki-webhook-jwks.json` | `getWikiWebhookJwks` | Control | None | Public Ed25519 signing keys for outgoing Wiki V1 webhook verification. |

### Human authentication and invitations

These routes reject `Authorization` headers (`401`). State-changing session endpoints require a valid CSRF token (`X-CSRF-TOKEN`).

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/api/v1/auth/csrf` | `getAuthCsrf` | Control | Session cookie | Issue or refresh session cookie and return `data.csrf_token`. |
| `POST` | `/api/v1/auth/register` | `registerUser` | Control | Public + CSRF | Register user, create initial company and `admin` membership, and send verification email without logging in (`201 Created`). |
| `POST` | `/api/v1/auth/register-from-invitation` | `registerFromInvitation` | Control | Public + CSRF | Register user from a pending company invitation without creating an extra company. |
| `POST` | `/api/v1/auth/login` | `login` | Control | Public + CSRF | Authenticate email and password and regenerate session ID. |
| `DELETE` | `/api/v1/auth/session` | `logout` | Control | Session + CSRF | Log out and invalidate session and CSRF token (`204 No Content`). |
| `GET` | `/api/v1/auth/me` | `getAuthenticatedUser` | Control | Session | Return the authenticated `UserResource`. |
| `POST` | `/api/v1/auth/email/verification-notification` | `sendEmailVerification` | Control | Session + CSRF | Resend the email verification link for the authenticated user (`202 Accepted`). |
| `GET` | `/api/v1/auth/email/verify/{id}/{hash}` | `verifyEmail` | Control | Signed URL (guest or session) | Verify target email address using 60-minute signed URL parameters without requiring an authenticated session or changing any authenticated identity (`{"data":{"email_verified":true}}`). |
| `POST` | `/api/v1/auth/password/forgot` | `forgotPassword` | Control | Public + CSRF | Request a password reset link (`202 Accepted`). |
| `POST` | `/api/v1/auth/password/reset` | `resetPassword` | Control | Public + CSRF | Reset password using reset token and invalidate other browser sessions. |
| `POST` | `/api/v1/invitations/accept` | `acceptInvitation` | Control | Session + CSRF | Accept a company invitation as an authenticated existing user. |

### Companies, projects, memberships, usage, and platform users

All routes below require a verified human session (`verified.human`), except `GET /api/v1/projects/{project_id}/usage` and `GET /api/v1/projects/{project_id}/logs`, which accept either a verified human session or a project API key belonging to `{project_id}`.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/api/v1/companies` | `listCompanies` | Control | Verified session | List companies visible to the authenticated user. |
| `POST` | `/api/v1/companies` | `createCompany` | Control | Verified session + CSRF | Create a new company and become its `admin`. |
| `GET` | `/api/v1/companies/{company_id}` | `getCompany` | Control | Verified session | Get a visible company. |
| `PUT` | `/api/v1/companies/{company_id}` | `updateCompany` | Control | Verified session + CSRF | Rename a company (`admin` or `super admin`). |
| `DELETE` | `/api/v1/companies/{company_id}` | `deleteCompany` | Control | Verified session + CSRF | Delete a company, cut access, and enqueue content cleanup (`CleanupResource`). |
| `GET` | `/api/v1/companies/{company_id}/usage` | `getCompanyUsage` | Control | Verified session | Read paginated daily usage aggregated across a company (`admin` or `super admin`). |
| `GET` | `/api/v1/companies/{company_id}/members` | `listCompanyMembers` | Control | Verified session | List company memberships (`admin` or `super admin`). |
| `PUT` | `/api/v1/companies/{company_id}/members/{user_id}` | `updateCompanyMember` | Control | Verified session + CSRF | Update a member's company role (`user` or `admin`; protects last `admin` with `409`). |
| `DELETE` | `/api/v1/companies/{company_id}/members/{user_id}` | `deleteCompanyMember` | Control | Verified session + CSRF | Remove a company member and their project assignments in that company (protects last `admin` with `409`). |
| `GET` | `/api/v1/companies/{company_id}/invitations` | `listCompanyInvitations` | Control | Verified session | List company invitations without exposing token secrets (`admin` or `super admin`; optional `?exclude_accepted=1` excludes accepted rows before pagination, default `0`, other values return `422`). |
| `POST` | `/api/v1/companies/{company_id}/invitations` | `inviteCompanyMember` | Control | Verified session + CSRF | Create and queue a company invitation (`admin` or `super admin`). |
| `DELETE` | `/api/v1/companies/{company_id}/invitations/{invitation_id}` | `deleteCompanyInvitation` | Control | Verified session + CSRF | Revoke a pending company invitation (`204 No Content`). |
| `POST` | `/api/v1/companies/{company_id}/invitations/{invitation_id}/resend` | `resendCompanyInvitation` | Control | Verified session + CSRF | Rotate secret hash, extend expiry, and resend a pending invitation. |
| `GET` | `/api/v1/companies/{company_id}/projects` | `listCompanyProjects` | Control | Verified session | List projects in a company visible to the user. |
| `POST` | `/api/v1/companies/{company_id}/projects` | `createProject` | Control | Verified session + CSRF | Create a project in a company (`admin` or `super admin`). |
| `GET` | `/api/v1/projects/{project_id}` | `getProject` | Control | Verified session | Get a visible project. |
| `PUT` | `/api/v1/projects/{project_id}` | `updateProject` | Control | Verified session + CSRF | Update project `name` or `description` (`admin` or `super admin`). |
| `DELETE` | `/api/v1/projects/{project_id}` | `deleteProject` | Control | Verified session + CSRF | Delete a project, revoke its keys, and enqueue content cleanup (`CleanupResource`). |
| `GET` | `/api/v1/projects/{project_id}/members` | `listProjectMembers` | Control | Verified session | List explicit project member assignments (`admin` or `super admin`). |
| `PUT` | `/api/v1/projects/{project_id}/members/{user_id}` | `assignProjectMember` | Control | Verified session + CSRF | Assign a company member to a project (`admin` or `super admin`). |
| `DELETE` | `/api/v1/projects/{project_id}/members/{user_id}` | `unassignProjectMember` | Control | Verified session + CSRF | Remove a project member assignment (`204 No Content`). |
| `GET` | `/api/v1/projects/{project_id}/usage` | `getProjectUsage` | Control | Bearer or verified session | Read paginated daily usage and per-key/media breakdowns for the project. |
| `GET` | `/api/v1/projects/{project_id}/logs` | `getProjectLogs` | Control | Bearer or verified session | Read paginated sanitized `chat_events` metadata for the project. |
| `GET` | `/api/v1/users` | `listUsers` | Control | Verified session (`super admin`) | List platform user identities (`super admin` only). |
| `GET` | `/api/v1/users/{user_id}` | `getUser` | Control | Verified session (`super admin`) | Get a platform user identity (`super admin` only). |
| `PUT` | `/api/v1/users/{user_id}/platform-role` | `updateUserPlatformRole` | Control | Verified session + CSRF (`super admin`) | Update `is_super_admin` (protects last global `super admin` with `409`). |

### API keys

See [Authentication reference](authentication.md) for token format, claims, and revocation details. API key endpoints require a verified human session (`Authorization` headers are rejected with `401`) and `X-Envai-Project-Id` on root collection calls.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/api-keys` | `createApiKey` | Control | Verified session + CSRF | Create a project API key (`1h`, `1d`, `7d`, `30d`, `90d`, `180d`, `1y`, or `never`); returns one-time `data.token`. |
| `GET` | `/api/v1/api-keys` | `listApiKeys` | Control | Verified session | List API key metadata for the project in `X-Envai-Project-Id` (never returns `token`). |
| `DELETE` | `/api/v1/api-keys/{key_id}` | `deleteApiKey` | Control | Verified session + CSRF | Revoke a project API key (`204 No Content`). |

### Models

See [Models reference](models.md) for catalog filtering, role defaults, and fallback rules.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/api/v1/models` | `listModels` | Control | Bearer or verified session | List available LLM catalog entries (`type: "llm"`), project teams (`type: "team"`, when project context is present), and platform role defaults. |

### Agents

Human session requests on `/api/v1/agents` require `X-Envai-Project-Id: prj_<ulid>`.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/agents` | `createAgent` | Control | Bearer or verified session | Create a project agent definition (`agt_<ulid>`, `mode: "primary" \| "subagent"`). |
| `GET` | `/api/v1/agents` | `listAgents` | Control | Bearer or verified session | List agent definitions in the project. |
| `GET` | `/api/v1/agents/{agent_id}` | `getAgent` | Control | Bearer or verified session | Get an agent definition in the project. |
| `PUT` | `/api/v1/agents/{agent_id}` | `updateAgent` | Control | Bearer or verified session | Update an agent definition (`config.max_tokens` is prohibited). |
| `DELETE` | `/api/v1/agents/{agent_id}` | `deleteAgent` | Control | Bearer or verified session | Delete an agent definition (`204 No Content`). |

### Teams

Human session requests on `/api/v1/teams` require `X-Envai-Project-Id: prj_<ulid>`.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/teams` | `createTeam` | Control | Bearer or verified session | Create a project team (`team_<ulid>`) with `orchestrator_id` and `members`. |
| `GET` | `/api/v1/teams` | `listTeams` | Control | Bearer or verified session | List teams in the project. |
| `GET` | `/api/v1/teams/{team_id}` | `getTeam` | Control | Bearer or verified session | Get a team and its ordered members. |
| `PUT` | `/api/v1/teams/{team_id}` | `updateTeam` | Control | Bearer or verified session | Update a team's metadata, orchestrator, or members. |
| `DELETE` | `/api/v1/teams/{team_id}` | `deleteTeam` | Control | Bearer or verified session | Delete a team (`204 No Content`; returns `422` if active chats still reference the team). |

### Client tools

See [Client tools](../guides/client-tools.md) for registration, agent authorization, and signature verification. Human session requests on `/api/v1/tools` require `X-Envai-Project-Id: prj_<ulid>`.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/tools` | `createProjectTool` | Control | Bearer or verified session | Register a project-scoped client tool (`twl_<ulid>`). |
| `GET` | `/api/v1/tools` | `listProjectTools` | Control | Bearer or verified session | List registered client tools in the project. |
| `GET` | `/api/v1/tools/{name}` | `getProjectTool` | Control | Bearer or verified session | Get a single client tool in the project by `name`. |
| `PUT` | `/api/v1/tools/{name}` | `updateProjectTool` | Control | Bearer or verified session | Update `description`, `parameters`, or `timeout_seconds` of a client tool. |
| `DELETE` | `/api/v1/tools/{name}` | `deleteProjectTool` | Control | Bearer or verified session | Delete a client tool (`204 No Content`). |

### Project skills

See [Shared project skills](../guides/project-skills.md) for validation rules and runtime read-only behavior at `/skills/<name>`. Routes are project-scoped via `{project_id}` and accept either a project API key (`Bearer`) or a verified human session authorized on `{project_id}` (with CSRF on `POST`, `PUT`, and `DELETE`).

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/api/v1/projects/{project_id}/skills` | `listProjectSkills` | Control | Bearer or verified session | List shared skills in the project ordered by `name` and `id`. |
| `POST` | `/api/v1/projects/{project_id}/skills` | `createProjectSkill` | Control | Bearer or verified session | Create a shared project skill (`psk_<ulid>`, `201 Created`). |
| `GET` | `/api/v1/projects/{project_id}/skills/{skill_id}` | `getProjectSkill` | Control | Bearer or verified session | Get a shared project skill in `{project_id}` (`404` across projects). |
| `PUT` | `/api/v1/projects/{project_id}/skills/{skill_id}` | `updateProjectSkill` | Control | Bearer or verified session | Partially update a shared project skill's `name`, `description`, or `content`. |
| `DELETE` | `/api/v1/projects/{project_id}/skills/{skill_id}` | `deleteProjectSkill` | Control | Bearer or verified session | Hard-delete a shared project skill (`204 No Content`). |

### Workspaces and workspace files

See [Workspace knowledge](../guides/workspace-knowledge.md) for `/wiki`, `/skills`, and `/MEMORY.md` usage. Human session requests on `/api/v1/workspaces` require `X-Envai-Project-Id: prj_<ulid>`, and `POST .../files/convert-to-pdf` requires a project API key (`Bearer`).

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/workspaces` | `createWorkspace` | Control | Bearer or verified session | Create a project workspace (`wsp_<ulid>`; `team_id` is prohibited). |
| `GET` | `/api/v1/workspaces` | `listWorkspaces` | Control | Bearer or verified session | List workspaces in the project. |
| `GET` | `/api/v1/workspaces/{workspace_id}` | `getWorkspace` | Control | Bearer or verified session | Get a workspace. |
| `PUT` | `/api/v1/workspaces/{workspace_id}` | `updateWorkspace` | Control | Bearer or verified session | Update a workspace's `name` or `metadata`. |
| `DELETE` | `/api/v1/workspaces/{workspace_id}` | `deleteWorkspace` | Control | Bearer or verified session | Delete a workspace, cut access, and enqueue content cleanup (`CleanupResource`). |
| `GET` | `/api/v1/workspaces/{workspace_id}/files` | `indexWorkspaceFiles` | Control | Bearer or verified session | Read a file or list a directory (`?path=/...`). |
| `POST` | `/api/v1/workspaces/{workspace_id}/files` | `createWorkspaceFile` | Control | Bearer or verified session | Create a workspace file (`path`, `content`). |
| `PUT` | `/api/v1/workspaces/{workspace_id}/files` | `updateWorkspaceFile` | Control | Bearer or verified session | Overwrite an existing workspace file (`path`, `content`). |
| `DELETE` | `/api/v1/workspaces/{workspace_id}/files` | `deleteWorkspaceFile` | Control | Bearer or verified session | Delete a workspace file or directory (`?path=/...&recursive=false`). |
| `GET` | `/api/v1/workspaces/{workspace_id}/files/download` | `downloadWorkspaceFile` | Control | Bearer or verified session | Download raw bytes of a workspace file (`?path=/...`). |
| `POST` | `/api/v1/workspaces/{workspace_id}/files/convert-to-pdf` | `convertWorkspaceFileToPdf` | Control | Bearer (project key) | Convert a `.md`, `.markdown`, or `.txt` file to PDF (`path`). |

### Chat attachments

These control-plane routes require authentication, `X-Envai-Contract-Version: 3`, and an enabled `chat_attachments` capability. Upload and retry require a project API key (`Bearer`) and separate `Idempotency-Key` values; verified human sessions cannot start paid work. See [chat attachments](../guides/chat-attachments.md).

| Method | Path from `$BASE_URL` | `operationId` | Summary |
| --- | --- | --- | --- |
| `POST` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments` | `uploadChatAttachment` | Upload one immutable native original; return ready metadata with `conversion.status=not_required`. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments` | `listChatAttachments` | Recover attachment metadata for this chat. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments/{attachment_id}` | `getChatAttachment` | Read lifecycle, conversion diagnostics and attributed cost. |
| `DELETE` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments/{attachment_id}` | `deleteChatAttachment` | Withdraw immediately and clean private objects; accepted snapshots keep their retention. |
| `POST` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments/{attachment_id}/retry` | `retryChatAttachment` | Native retry returns `409 attachment_retry_not_permitted`; eligible legacy failed conversions can still be retried. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments/{attachment_id}/download?kind=original` | `downloadChatAttachment` | Download the original; `kind=derived` remains available only for legacy converted records. |

Send ready ordered `attachment_ids` with the message and a stable message `Idempotency-Key`. Unsupported formats, missing model modalities, invalid references and integrity failures block the turn before paid transport. The acknowledgment confirms the same IDs and turn; `turn.started` adds a metadata-only attachment manifest while its displayed input remains the user's text. Compatible models receive the original bytes as native content parts. PDF requests force the `native` file-parser engine, and native file requests disable provider fallback. There is no automatic Wiki indexing, OCR, transcription or model change.

### Managed Wiki V1

All authenticated routes in this table require `X-Envai-Contract-Version: 3`. Upload, outbox staging, and inbox/outbox/sync runs require a project API key (`Bearer`). See [Workspace knowledge](../guides/workspace-knowledge.md) and [Wiki V1 integration](../wiki.md).

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/workspaces/{workspace_id}/files/sources` | `uploadWikiSource` | Control | Bearer (project key) | Upload a source document (`multipart/form-data`, `Idempotency-Key` required; optional `processing` of `convert` or `original`). |
| `GET` | `/api/v1/workspaces/{workspace_id}/files/sources/{file_id}` | `getWikiSource` | Control | Bearer or verified session | Get source conversion, lifecycle, indexing, and `usage_cost` metadata. |
| `GET` | `/api/v1/workspaces/{workspace_id}/files/sources/{file_id}/download` | `downloadWikiSource` | Control | Bearer or verified session | Download the original uploaded source while in RAW visibility. |
| `POST` | `/api/v1/workspaces/{workspace_id}/wiki/outbox/files` | `withdrawWikiSource` | Control | Bearer (project key) | Withdraw a source to the outbox (`file_id`). |
| `POST` | `/api/v1/workspaces/{workspace_id}/wiki/inbox/runs` | `createWikiInboxRun` | Control | Bearer (project key) | Queue an inbox operation (`webhook_url`, `Idempotency-Key` required). |
| `POST` | `/api/v1/workspaces/{workspace_id}/wiki/outbox/runs` | `createWikiOutboxRun` | Control | Bearer (project key) | Queue an outbox operation (`webhook_url`, `Idempotency-Key` required). |
| `POST` | `/api/v1/workspaces/{workspace_id}/wiki/syncs` | `createWikiSyncRun` | Control | Bearer (project key) | Queue a combined inbox-then-outbox sync operation (`webhook_url`, `Idempotency-Key` required). |
| `GET` | `/api/v1/workspaces/{workspace_id}/wiki/operations/{operation_id}` | `getWikiOperation` | Control | Bearer or verified session | Get operation status, phase outcomes, and `usage_cost`. |
| `GET` | `/api/v1/workspaces/{workspace_id}/wiki/categories` | `listWikiCategories` | Control | Bearer or verified session | List workspace wiki categories and `catalog_revision`. |
| `GET` | `/api/v1/workspaces/{workspace_id}/wiki/categories/{category_id}/index` | `getWikiCategoryIndex` | Control | Bearer or verified session | Read deterministic category index entries (`all=true` or `from`/`to`, optional `type` and `catalog_revision`). |

### Chats and completion metadata

Completion endpoints support contract negotiation (`X-Envai-Contract-Version: 3` exposes nullable `cost_usd`, `billing`, `usage_cost`, and `terminal_snapshot`).

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/workspaces/{workspace_id}/chats` | `createChat` | Control | Bearer or verified session | Create a chat (`cht_<ulid>`) bound to a mandatory `team_id` in the same project, with optional nullable `title` (max 255) and `compaction_threshold` (e.g. `0.95`). A nonblank title skips automatic inference. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats` | `listChats` | Control | Bearer or verified session | List chats in a workspace. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}` | `getChat` | Control | Bearer or verified session | Get a chat record (including server-managed nullable `title`). |
| `PUT` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}` | `updateChat` | Control | Bearer or verified session | Update a chat's `title` (`team_id`, `workspace_id`, and `project_id` are immutable). |
| `DELETE` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}` | `deleteChat` | Control | Bearer or verified session | Delete a chat, cut access, and enqueue content cleanup (`CleanupResource`). |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions` | `listCompletions` | Control | Bearer or verified session | List turn completion metadata records (no message content). |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions/{completion_id}` | `getCompletion` | Control | Bearer or verified session | Get a single completion metadata record and optional `terminal_snapshot`. |

### Chat execution and capabilities (ATP)

Execution-plane endpoints require `Authorization: Bearer envai_sk_...` (web session cookies are not accepted). Canonical `/api/v1/atp/v3/*` routes require `X-Envai-Contract-Version: 3`.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/messages` | `sendChatMessage` | Execution | Bearer | Send a user message and start a turn (`202 Accepted`). Optional exact `model`, root-only `reasoning_effort` and `max_output_tokens` (require exact model), `context_digest` on first imported turn, `context_summary: true` on fresh tool-free summary, `attachment_ids`, strict boolean `anonymize` (default `false`), and `dictionary` seed overlay; see [PII anonymization](../guides/pii-anonymization.md). |
| `GET` | `/api/v1/atp/v3/chats/{chat_id}/dictionary` | `recoverChatDictionary` | Execution | Bearer | Recover the chat's current encrypted-at-rest dictionary, or the delta of one turn with `?turn_id=<id>`. Always `Cache-Control: no-store`; `503` when PII is not configured. |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/messages-with-model` | `sendChatMessageWithModel` | Execution | Bearer | Send a user message with a required exact `model` (`422 invalid_model` when omitted), with optional root-only `reasoning_effort`, `max_output_tokens`, imported receipt or standalone summary marker. |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/context-import` | `importClientContext` | Execution | Bearer | Import inert complete client history into a fresh dedicated plain chat (`200` immutable JCS digest receipt, no inference). Requires `client_context_import_v1`; consume once by exact-model message with receipt and Idempotency-Key. |
| `GET` | `/api/v1/atp/v3/chats/{chat_id}/client-inference-live` | `connectClientInferenceRelay` | Execution | Bearer | Opt-in foreground relay. Teams orchestrates and uses the normal client-tool result endpoint. |
| `GET` | `/api/v1/atp/v3/chats/{chat_id}/events` | `streamChatEvents` | Execution | Bearer | Stream or replay (`?after=<seq>`) ATP events over SSE (`text/event-stream`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/cancel` | `cancelChatTurn` | Execution | Bearer | Cancel the active turn (`202 Accepted`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/steer` | `steerChatTurn` | Execution | Bearer | Record guidance (`turn.steered`) for the active turn; does not inject into the running LLM loop (`steer` is not in `capabilities.features`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/tool-output` | `resolveChatTool` | Execution | Bearer (+ `X-Envai-Turn-Proof` on bound turns) | Resolve a pending client tool call (`204 No Content`, single-use per `call_id`). Bound `local-delegations` and `local-operations` turns require a matching `X-Envai-Turn-Proof` header (`409 local_delegation_unavailable` on mismatch); ordinary turns are unaffected. |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/approval` | `resolveChatApproval` | Execution | Bearer | Reserved approval endpoint; currently returns `409 Conflict` (`approval` is not in `capabilities.features`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/fork` | `forkChat` | Execution | Bearer | Copy conversation context into a newly created destination chat (`destination_chat_id`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/restore` | `restoreChat` | Execution | Bearer | Rebuild in-memory orchestrator state from `orchestrator_context` (assistant entries may carry `tool_calls`; `[LABEL_N]` references require a live chat dictionary). |
| `GET` | `/api/v1/atp/v3/capabilities` | `getCapabilities` | Execution | Bearer | Advertised ATP v3 protocol version, families, 18 base emitted event types, tool kinds, and features. `turn_reasoning_effort_override` and `turn_max_output_tokens_override` advertise exact-model root policies. `client_context_import_v1` and `client_context_summary_v1` advertise plain durable context import and a tool-free standalone summary when signed client scope and durable admission are configured. `agent_set_chat_title_permission` advertises the primary-agent title-management opt-out and initial chat title support. `turn.dictionary.delta` and the `pii_anonymization` feature appear only when the gateway has PII anonymization configured, and `chat_attachments` only when attachments are enabled. |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/local-operations` | `executeLocalOperation` | Execution | Bearer + `native-tasks-v1` + `X-Envai-Turn-Proof` | Execute a whitelisted read-only server operation (`202`) or resolve a client subagent assignment (`200 client_assignment`) with `expected_source`/`expected_model`, optional `member` gating, required single `X-Envai-Turn-Proof` (`401 invalid_turn_proof`), and proof-bound `tool-output` (`409 local_delegation_unavailable`). |
| `GET` | `/api/v1/atp/v3/chats/{chat_id}/local-delegations` | `connectLocalDelegations` | Execution | Bearer + `native-tasks-v1` | Bound WebSocket (`101`) exchanging content-free `done` receipts when a project parent delegates to a client child; forbids all background/detached delegation during the bound turn. |
| `GET` | `/api/v1/chats/{chat_id}/events` | `streamChatEventsLegacy` | Execution | Bearer | Legacy finite historical SSE replay (rejects v3 or nullable-cost tails with `426`). |
| `GET` | `/api/v1/capabilities` | `getCapabilitiesLegacy` | Execution | Bearer | Legacy capabilities read endpoint. |

> [!note]
> The Go router also registers legacy `POST /api/v1/chats/{chat_id}/{messages,cancel,steer,tool-output,approval,fork,restore}` handlers only to reject them before side effects with `426 Upgrade Required` (`contract_upgrade_required`). Always call `/api/v1/atp/v3/...`.

### Images, artifacts, webhooks, and local test routes

See [Image generation](../guides/image-generation.md) for the client workflow. `POST /api/v1/images/uploads` and `POST /api/v1/images/generations` require a project API key (`Bearer`).

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/api/v1/images/models` | `listImageModels` | Control | Bearer or verified session | List the canonical image model catalog, providers, price classes, and `model_settings`. |
| `POST` | `/api/v1/images/uploads` | `uploadImage` | Control | Bearer (project key) | Upload a staged input image (`upl_<ulid>`, 2-hour staging window, single-generation binding). |
| `GET` | `/api/v1/images/generations` | `listImageGenerations` | Control | Verified session only | List permanent non-content image generation metadata summaries for the project (`created_at DESC, id DESC`, cursor-paginated with `per_page` default 20 and maximum 50, strict absolute RFC 3339 date bounds, canonical cursor, `Cache-Control: private, no-store`). |
| `POST` | `/api/v1/images/generations` | `createImageGeneration` | Control | Bearer (project key) | Start an asynchronous image generation (`igr_<ulid>`, `202 Accepted`, 2-hour retention window, optional `Idempotency-Key`). |
| `GET` | `/api/v1/images/generations/{record}` | `getImageGeneration` | Control | Bearer or verified session | Get image generation lifecycle status, normalized result, and signed artifact download URLs. |
| `GET` | `/api/v1/images/history/{record}` | `getImageGenerationHistory` | Control | Verified session only | Get a single permanent non-content image generation metadata summary (`Cache-Control: private, no-store`). |
| `GET` | `/api/v1/artifacts/download` | `downloadArtifact` | Control | Signed URL query | Download a generated artifact before `expires_at` (`generation`, `artifact`, `expires`, `signature`). |
| `POST` | `/api/v1/webhooks/providers/{provider}` | `handleProviderWebhook` | Control | Provider signature | Inbound callback endpoint for upstream image providers (`fal`, `replicate`, `bfl`, etc.). |
| `POST` | `/api/v1/tests/images/generate` | `testGenerateImage` | Control | Local/testing only | Bootstrap dry-run test route restricted to `local` and `testing` environments (`404` elsewhere). |

### Internal service and provider callback routes

`apps/control-plane/routes/api.php` also registers internal service-to-service and provider callback routes that use constant-time service token or HMAC verification rather than caller project API keys:

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/internal/wiki/dispatch` | `internalWikiDispatch` | Control | `WIKI_SERVICE_TOKEN` + provenance proof | Internal wiki dispatch between Go and Laravel. |
| `POST` | `/api/v1/internal/chat-attachments/resolve` | `internalChatAttachmentResolve` | Control | `CHAT_ATTACHMENTS_SERVICE_TOKEN` + provenance proof | Internal chat attachment preparation and idempotent message resolution. |
| `POST` | `/api/v1/wiki/providers/elevenlabs/callback` | `receiveElevenLabsCallback` | Control | ElevenLabs HMAC signature | Inbound ElevenLabs webhook callback for audio transcription. |

## Authoritative schemas and fixtures

Instead of copying full JSON Schema definitions, use the canonical contract files in `packages/contracts/`:

- [`packages/contracts/openapi.yaml`](../../packages/contracts/openapi.yaml): OpenAPI 3.1.0 request, response, parameter, and error schemas.
- [`packages/contracts/events.json`](../../packages/contracts/events.json): ATP v3 event envelope and per-event payload definitions (`v: 3`).
- [`packages/contracts/events-v2.json`](../../packages/contracts/events-v2.json): Immutable historical ATP v2 event schema (`v: 2`).
- [`packages/contracts/wiki.json`](../../packages/contracts/wiki.json): Wiki V1 `WikiSource`, `WikiOperation`, `Categories`, `CategoryIndex`, `UsageCost`, and `WikiWebhookEvent` schemas.
- [`packages/contracts/terminal-snapshot.json`](../../packages/contracts/terminal-snapshot.json): `CompletionTerminalSnapshot` schema for `data.terminal_snapshot` on `GET .../completions/{completion_id}`.
- [`packages/contracts/EXAMPLES.md`](../../packages/contracts/EXAMPLES.md) and [`packages/contracts/fixtures/`](../../packages/contracts/fixtures/): Synthetic ATP v3, completion terminal, control-plane HTTP, and Wiki V1 payloads.
