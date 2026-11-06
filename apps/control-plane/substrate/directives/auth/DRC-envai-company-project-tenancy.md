---
type: security
priority: critical
area: auth
---

# Company and project tenancy, principals, and attribution

## Purpose & context

Envai Teams moves the ownership boundary from the individual user to the project. A company owns projects, a project owns every operational resource, and an API key is a credential of the project, never an identity of the person who created it. This directive is the explicit authority for that model. It defines the data ownership graph, the two principals (human session and project key), the permission matrix, per-turn key attribution, internal service proof, deletion and content cleanup, the interaction with generation-scoped media retention, and the schema, grant, and seeding rules that make the model enforceable.

Precedence rule: wherever another directive describes a resource, key, tool, quota, chat, or completion as owned by a user (`user_id`, `sub` as a user, "the user's", "owned by the caller"), this directive prevails and the other statement is read as project-scoped. The directives reconciled with this one are:

- [Auth and workspace isolation directive](DRC-envai-aaas-auth-and-workspace-isolation.md) for the key lifecycle, JWKS, and workspace and chat isolation mechanics.
- [Control and execution plane directive](../infrastructure/DRC-envai-aaas-control-execution-plane.md) for PostgreSQL ownership, grants, Redis spool, and rollout ordering.
- [Client tools directive](../streaming/DRC-envai-aaas-client-tools.md) for client tool registration and authorization.
- [Chat execution model directive](../streaming/DRC-envai-aaas-chat-execution-model.md) and [Streaming interface directive](../streaming/DRC-envai-aaas-streaming-interface.md) for chat execution and the ATP v3 surface.
- [Team orchestration directive](../orchestration/DRC-envai-aaas-team-orchestration.md) for team membership and delegation, and [Shared fixed project skills directive](../orchestration/DRC-envai-project-shared-skills.md) for project-scoped read-only skills (`project_skills`).
- [Generation-scoped media retention directive](../images/DRC-generation-scoped-media-retention.md) for the media retention boundary that this directive must not weaken.
- [Company credit and spend limits directive](../billing/DRC-company-credit-and-spend-limits.md) for the company wallet, project and key spend caps, and the financial rights below.

The business outcomes are defined in [Company project access and accountability expectation](../../expectations/auth/EXP-company-project-access-and-accountability.md). This directive states how they are implemented.

Status: this directive is the normative target. It does not assert that the control plane, the execution plane, or the schema already implement it. Each requirement is verified by the slice that implements it.

## Actors and roles

### Human roles

- **User**: company membership role `user`. Sees only the projects assigned to them in that company. Has full create, read, update, and delete access to the shared resources of an assigned project and may create, list, and revoke that project's API keys.
- **Admin**: company membership role `admin`. Sees and manages every project of that company without needing per-project assignment rows, manages members, roles, invitations, and project assignments of that company, and creates, updates, and deletes projects.
- **Super admin**: global platform flag on the user, separate from company roles. Operates on every company and project and is the only role that can set the global flag or use `/admin`. Never granted by registration, invitation, profile update, or membership APIs.
- A person may hold a different role in each company at the same time. Roles belong to the membership, not to the person.

### Credential principals

- **UserPrincipal**: an authenticated human session. Powers are computed on each request from current company memberships, project assignments, and the global flag. Roles are never read from a token or cached beyond the request.
- **ProjectKeyPrincipal**: an active project API key. It carries the immutable project and the key identifier only. It is not a `User`, it does not consult the creator or any membership, and it never inherits admin or super admin powers, including when the creator was a super admin.

### Services and threat actors

- **Control plane**: Laravel service that owns identity, tenancy, key issuance, and schema.
- **Execution plane**: Go gateway that validates project keys, authorizes the project, workspace, and chat graph, and captures the attribution of every turn.
- **Internal services**: PHP and Go callers of the internal wiki dispatch and chat attachment resolve endpoints, authenticated by configured service bearer tokens.
- **Threat actors**: a removed collaborator who still holds a copied key (a deliberate residual, closed only by explicit revocation), a user of company A probing company B or an unassigned project, a key of project A probing project B, a super admin session sharing a browser with a key bearer, and a forged internal caller declaring a project it does not own.

### Permission matrix

| Operation | User | Admin | Super admin | Project key |
| --- | --- | --- | --- | --- |
| Create a new company (becomes its admin) | Yes | Yes | Yes | No |
| Manage company members, roles, invitations | No | Own company | All | No |
| Create, update, delete projects | No | Own company | All | No |
| Manage project assignments | No | Own company | All | No |
| CRUD project resources | Assigned projects | All company projects | All | Own project only |
| Create, list, revoke project API keys | Assigned projects | All company projects | All | No |
| Start paid work | Via a project key | Via a project key | Via a project key | Own project only |
| Read project usage and logs | Assigned projects | All company projects | All | Own project only |
| Read aggregated company usage | No | Own company | All | No |
| Manage company credit, top-ups, and spend caps | No (reads own limits) | Own company | All | No |
| Manage platform identities and the global flag | No | No | Yes, audited | No |
| List companies, users, or memberships | Own visibility | Own company | All | No |

## Implementation requirements

### Ownership model

- The hierarchy is `company -> projects -> api_keys, agent_definitions, teams, workspaces, project client tools, project skills, image uploads, image generation requests`, and `workspaces -> chats`.
- A project owns: API keys, agent definitions, teams, workspaces, the chat descendants of its workspaces, client tools, shared project skills (`project_skills`), and media uploads and generations. Workspace wiki sources, workspace skills, memory, chat attachments, completions, and conversation context inherit the project from their parent workspace or chat and are never freely re-parentable. Shared project skills belong directly to the project (`project_id`), are managed via `/api/v1/projects/{project_id}/skills*` and `/console/skills/`, and are exposed to runtime agents as a per-turn read-only virtual overlay at `/skills/<name>` ahead of workspace skills without persisting into the fake filesystem; deleting a project or company hard-deletes its `project_skills` rows, whereas deleting a single workspace retains `project_skills`.
- A team contains only agents of its own project. A chat uses a workspace and a team of the same project. `team_id` is mandatory at chat creation and immutable afterwards. There is no default team, no fallback team, and no per-turn or per-message override.
- Project ownership of a resource is immutable. No body field, header, or route parameter moves a resource between projects or a project between companies.
- The creator of a key or resource is recorded as nullable audit provenance with no cascade and no authorization meaning. Deleting or removing the creator never deletes, revokes, or alters the resource or the key.
- A project requires a `name`. `description` is nullable. No company tax identifier, domain, slug, or name uniqueness is required.
- The fake filesystem stays partitioned by workspace. Project ownership never merges the partitions of different workspaces, and runtime agents never run direct SQL.
- Provider and model accounts stay platform level. Project ownership does not rescope provider credentials, the model catalog, or provider accounts. `GET /api/v1/models` remains a global catalog whose team entries are filtered to the caller's project.

### Data model invariants

Table and column names below are indicative. The invariants are normative.

| Entity | Invariants |
| --- | --- |
| `users` | Global identity with a globally unique normalized email. `is_super_admin` defaults to false and is never mass-assignable from public or membership input. |
| `companies` | Name, timestamps, deletion state. `created_by_user_id` is audit only. |
| `company_memberships` | `company_id`, `user_id`, `role` in `user` or `admin`, unique per pair. Only accepted memberships exist. |
| `projects` | `company_id`, required `name`, nullable `description`, timestamps, deletion state, composite unique `(id, company_id)`. |
| `project_memberships` | Unique `(project_id, user_id)` with composite foreign keys proving the project and the user membership share the same company. Admins do not need rows. |
| `company_invitations` | Company, normalized email, proposed role, token hash only, expiry, state, inviter audit, accepted user and time. Grants nothing before acceptance. |
| Project resources | Non-null `project_id` on API keys, agent definitions, teams, workspaces, client tools, project skills (`project_skills`), image uploads, and image generation requests once the rollout completes. |
| `chats`, `team_agents` | Denormalized `project_id` used by composite foreign keys so a chat, its workspace, and its team agree on the project, and a team and its member agents agree on the project. |
| Execution and usage records | `project_id` and `api_key_id` on journal, completions, usage scopes, and invocations, tied by composite foreign keys that prove the key belongs to the project. |

- Rows without a project are never valid for active resources. Columns added nullable during transition do not authorize any user-owner fallback.
- Removing a company membership atomically removes that user's assignments to projects of that company. It never removes resources or keys created by that person.
- Accounting parents (`completions`, usage scopes, invocations, aggregates) keep restrict semantics toward tombstoned parents. Cascades from user, workspace, and chat to accounting rows are converted away. Removing a user, archiving a project, or cleaning content never deletes consumption or cost history.

### Human identity and sessions

- Human authentication is email and password over first-party cookie sessions served behind the same edge, using the standard Laravel session and CSRF machinery. No custom cryptographic authentication, OAuth, SSO, or MFA is introduced.
- Login regenerates the session identifier. Logout invalidates the session and CSRF token. The session branch must run real session and CSRF middleware in the API group, and tests must prove login, cookie, and CSRF end to end rather than relying on `actingAs()`.
- Email addresses are normalized and globally unique. Email verification and password reset are mandatory flows. Public registration must not be exposed before both exist.
- Login, registration, company creation, invitation, and password reset are rate limited. Failed authentication never reveals whether an email exists.
- A presented bearer is validated as a project key only. If it fails, the request fails with 401 and never falls back to a session in the same browser, so a super admin session cannot be inherited by a key request.
- No new user interface is delivered by the tenancy delivery. The surface is JSON API for the existing frontend. The later `apps/console` foundation (see the console contributor guide in `docs/contributing/console.md`) added a basic account session UI (login, dashboard, logout) over the existing cookie session and CSRF endpoints. The approved extension lets the console manage project resources (agents, prompts and configuration, per-agent tool assignments, team composition, shared project skills at `/console/skills/`, workspaces, files, workspace skills, and `MEMORY.md`) and show a project-scoped read-only overview, always as the signed-in human through the existing session. It adds no principal, role, or API right: every action is authorized by the unchanged matrix above and session-versus-key separation stays unchanged. Workspace skills, wiki, and memory remain workspace-scoped, and fake-filesystem access happens only through Laravel HTTP endpoints with project authorization, never as raw fake-filesystem calls from the browser, while shared project skills (`project_skills`) are project-scoped configuration managed through `/api/v1/projects/{project_id}/skills*` and mounted read-only for agents at `/skills/<name>`. Protected managed wiki namespaces and in-use tombstones keep their current behavior. A separately requested console extension also permits project creation by company admins or global super admins through the existing session-authenticated company projects endpoint; it grants no new API rights and creates no default project resources. A further separately requested extension permits project API key listing, creation with one-time token display, and revocation by any human session already authorized on the project, including assigned company users. The token remains ephemeral local UI state, outside query or mutation cache, persistent browser storage, URLs, and logs, and is discarded on dismissal, navigation, scope or user change, or logout. Key creation uses a centered settings dialog and then a one-time reveal with copy. The internal team test chat is a further explicitly requested extension: after the user clicks `Apri chat`, an authorized human session requests one ordinary project key with the fixed `completions:write` scope and the `1h` expiry through the same endpoint, and the key is then used as a normal project bearer. The one-time issuance response goes to the authorized client and needs no visual display in the chat, and the manual key page keeps its one-time reveal. The chat controller keeps the token as an opaque private credential, tracks only the exact issued key ID and original project, makes one best-effort revocation of that key when idle at close, unmount, failed initialization, or a stale response, and does not revoke the key or cancel work when a turn is active, submitting, stopping, or in an unknown outcome, relying on local clearing and the one-hour expiry. Issuance is a human action and never authorizes paid work: opening a chat sends no message, and only the explicit send action starts a paid turn. Existing custom project keys may still use 30 days, 90 days, one year, or never, and no short lifetime is forced on them. A further explicitly requested console extension (implemented and locally verified, without claiming real email delivery or production deployment) adds a login password visibility toggle, public self-service registration (`/console/register/`, creating one user, one company, and the admin membership with no automatic project, resource, or key, without logging the user in, and redirecting to `/console/login/?registered=1` with an Italian check-mail notice), guest-accessible signed email verification (`GET /api/v1/auth/email/verify/{id}/{hash}`, 60-minute expiry, verifying the target user without requiring an authenticated session or altering any existing authenticated identity, rejecting bearer tokens with 401 and invalid, expired, changed-email, or missing-user links with 403, and returning the exact minimal `{"data":{"email_verified":true}}` payload with no PII) paired with custom English Envai Teams HTML and plain-text verification emails (`Verify your email for Envai Teams`, without the default Laravel mail template) that wrap the signed API URL at `/console/verify-email/#verification_url=<encoded signed URL>` where the console captures the fragment into private memory, scrubs the address bar, validates the same-origin verification target, and shows the actual Italian verification result with a login link and 10-second redirect on success (resend remains session-authenticated on `POST /api/v1/auth/email/verification-notification`), invitation acceptance and registration (`/console/invitations/accept/#token`, reading the fragment token into memory, scrubbing the URL, and using the existing `POST /api/v1/invitations/accept` and `POST /api/v1/auth/register-from-invitation` endpoints with no extra company), a footer user menu linking to Account (`/console/account/`) and company settings (`/console/settings/company/`), company invitation listing, creation, resend, and revocation in `/console/settings/company/` for existing company admins and global super admins, and a separate primary `Fatturazione` link to `/console/settings/company/billing/` (keeping the `/console/billing/` bookmark redirect), using the existing backend email verification and password reset APIs without adding a password reset UI, new roles, new endpoints, schema changes, or new financial behavior. A further explicitly requested and approved company users-management extension for `/console/settings/company/` (on branch `feature/user-company-projects`, superseding the earlier company member-editing UI exclusion without claiming implementation or runtime verification until verified) authorizes existing company admins and global super admins to manage the real company users table through the existing `GET /api/v1/companies/{company_id}/members`, `PUT /api/v1/companies/{company_id}/members/{user_id}`, and `DELETE /api/v1/companies/{company_id}/members/{user_id}` endpoints (listing all company memberships including the caller's own membership labelled as self, updating company roles between `user` and `admin` only, and removing a company membership and its project assignments in that company without deleting the user account, while keeping existing company admin and global super admin rights and the `409` last-admin protection unchanged and revalidating access when the caller updates or removes their own membership when the backend permits) alongside the non-accepted company invitations table through `GET /api/v1/companies/{company_id}/invitations?exclude_accepted=1` (excluding accepted invitations before pagination on the existing index endpoint, hiding the invitations table when none exist while keeping invitation creation reachable, rendering load errors as error states rather than empty states, and rendering pagination controls independently for each table only when its own `last_page > 1`, with billing kept separate at `/console/settings/company/billing/`, existing invitation token and email boundaries intact, and no company CRUD or project-assignment UI outside the approved `/console/settings/project/` extension below). No key is issued by signup, project creation, mount, rendering, or automatic retry.
- **Approved `/console/settings/project/` extension** (on branch `feature/user-company-projects`, narrowly superseding the earlier project-assignment UI exclusion for this page only without claiming implementation or runtime verification until verified): general project `name` and optional `description` editing through the existing `PUT /api/v1/projects/{project_id}` endpoint for company admins and global super admins while ordinary assigned company users view those general fields read-only, with no separate read-only project info panel; an admin-only project users section before the spending limit section using only the existing `GET /api/v1/projects/{project_id}/members`, `PUT /api/v1/projects/{project_id}/members/{user_id}`, and `DELETE /api/v1/projects/{project_id}/members/{user_id}` endpoints (unreadable to ordinary assigned users under the unchanged policy), combining explicit project assignments with implicit company admins, marking company admins as visibly non-removable even if an explicit project assignment row exists, offering a company-member name typeahead matching existing ordinary company members across paginated pages without creating a new company membership or project role, and removing only the project assignment on delete while leaving the company membership, user account, project API keys, and project resources intact (key revocation remains explicit elsewhere); project spending limit controls retaining their existing rights with a truthful explanatory `billing_disabled` state and explicit error handling without claiming billing activation or any financial change; and bottom project deletion via the existing `DELETE /api/v1/projects/{project_id}` endpoint for project managers only, with client-side exact-name confirmation, no request body, the `409` active-cron protection before the access cut (no automatic cron stop, retry, or restore, and the last project in a company may be deleted), immediate access and project key revocation, retained content-free metadata and accounting, and a truthful asynchronous cleanup state without promising immediate physical purge. It adds no new API endpoints, schema changes, roles, or financial configuration, and preserves the exclusions for company CRUD, global `super admin` management UI, user account deletion, company or resource transfer, and other unrelated screens.

### Registration, invitations, and company bootstrap

- Public registration runs in one transaction that creates the user, one company, and the admin membership, without authenticating the user into a session, and sends the verification email. It creates no project, agent, team, workspace, tool, or API key.
- Any authenticated user can create further companies and becomes admin of each. Admins never create companies on behalf of another user.
- An invitation uses a cryptographically random token, stores only its hash, is delivered after commit, expires (initially seven days, configurable), and can be revoked or resent. Resend replaces the previous secret. Lists and responses never return the token. Queued delivery jobs carrying the secret are encrypted and short lived, and tokens never appear in logs.
- An existing user accepts after authenticating with the matching email. A new recipient uses the dedicated acceptance registration that creates the profile and the membership in the existing company, and creates no extra company. An invitation never links an existing account to a password presented by the invitee, and never grants super admin.
- Acceptance is atomic and concurrency safe: one membership, no extra company, single consumption. Replay, expiry, revocation, wrong email, archived company, and an inviter who lost invite power each have a defined rejection. Pending invitations of a user who lost the power to invite are invalidated, accepted memberships are untouched.
- The admin assigns projects after acceptance. Invitations carry no project grants in the first version.
- The first super admin is enabled through an explicit, audited administrative command. No password, flag, or super admin identity is written by a migration or by a production seeder.
- Once at least one super admin exists, the last global super admin cannot be demoted, including by self-demotion, while self-demotion is allowed when another super admin remains. The pre-bootstrap zero-super-admin state stays unchanged, with no automatic creation, new UI, new endpoints, or user-deletion API. Every global flag mutation and the bootstrap command run in a serialized transaction that acquires the same shared transaction-scoped PostgreSQL advisory lock before locking user rows (with no new table or schema required), re-reads the authenticated human actor's current `is_super_admin` flag before evaluating the remaining super admin count (the system bootstrap command has no human actor to recheck), rejects any demotion that would leave zero super admins with 409, and writes a content-free audit event with actor, target user, action, result, timestamp, and request identifier.
- The last admin of a company is protected. Demotion, removal, and account removal of the last admin are rejected with 409, evaluated inside one transaction that locks the company's admin memberships so concurrent requests cannot both succeed.

### Project key credential

- Keys keep the `envai_sk_<ulid><jwt>` form, EdDSA signing, `kid` rotation, `jti` as `key_<ulid>`, optional `exp`, and capability scopes. The token is shown once and only its hash is persisted.
- The subject is the project identifier, not a user. The token carries `token_use` `project_api_key`, `iss` `envai-teams`, and `aud` `envai-project-api`, which both runtimes validate identically. The token carries no workspace, chat, company, or role claims.
- Verification in both planes requires, in addition to the signature and expiry: the typed token claims, an active key row whose `jti`, hash, and project agree with the subject, a project and company that are not deleted, and no revocation. Old `usr_` subjects and tokens without `token_use` `project_api_key` are rejected with no legacy mode.
- Key validity never depends on the creator. The creator's membership is not checked on use, including after the creator leaves the project, loses the company membership, or is deleted. A key stays valid until an authorized person revokes it or the project or company is deleted.
- A key never impersonates a `User`, never reads companies, users, or memberships, and never creates, lists, or revokes keys.
- JWKS publication, rotation, the positive Redis `jti` denylist, local positive-verdict caching of about ten seconds, PostgreSQL fallback on Redis miss or error, and `api-keys:sync-deny-list` reconciliation keep working as defined in the auth directive. No PHP call is made per streamed chunk.
- Explicit revocation or project or company deletion rejects new work with that key immediately and closes open subscriptions that belong to the revoked key without closing subscriptions of other valid keys, within the bounds in the resolved defaults.

### Project context and request authorization

- Human requests on root collections (`/agents`, `/teams`, `/workspaces`, `/tools`, `/api-keys`, and project-scoped usage and logs) name the project explicitly with the `X-Envai-Project-Id` header. There is no mutable `current_project_id` in the session.
- A project key derives its project from the credential. A presented `X-Envai-Project-Id` that differs from the key's project is rejected. A bearer never overrides the project scope.
- Routes already addressed through a project or parent verify that every identifier agrees on the same project. Policies and queries scope by project in the query itself, not through a global lookup followed by a late filter.
- Owner and project fields are not writable through request bodies. Chat update accepts only the allowed fields and never `team_id`, `workspace_id`, or `project_id`.
- Response semantics: 401 without valid credentials, 404 for resources outside the caller's scope without confirming existence, 403 for a forbidden operation inside an authorized scope, 409 for state conflicts, 422 for invalid payloads, 429 for rate limits.
- Every endpoint is one Action, one route, and one issue, scaffolded with the generator defined in the contributing guide. The route inventory under `/api/v1` includes `auth`, `companies`, `projects`, `invitations`, `users`, project usage and logs, company usage, workspace delete, and chat update and delete. Legacy `/v1` aliases are never added.

### Paid work, key management, and session boundaries

- Starting paid work requires a project key: chat messages, image generation, wiki ingestion, attachment conversion, and any operation that calls a provider, a Sprite, or a billed tool. A human session cannot start paid work. No key is invented, defaulted, or borrowed from the creator.
- Sessions may fund the company wallet when authorized by the company credit directive, but funding is never paid AI work and a session never starts it. Project keys have no financial management.
- Sessions manage identity, tenancy, and keys: login, companies, memberships, invitations, projects, assignments, key creation, listing, and revocation, plus authorized reads of usage and logs.
- A project key cannot manage keys. Creating, listing, and revoking keys requires a session whose user has access to the project, and such a user manages every key of the project, not only the ones they created.
- Authentication and administrative events without a key (login, registration, invitation) are audited as human or platform events, never attributed to an invented key. Audit records identify the actor (human or key), company or project when applicable, action, target, result, timestamp, and request identifier, and contain no secret or content.

### Attribution and accounting

- Provenance is `(project_id, api_key_id, origin_type, origin_id)` plus workspace, chat, and turn when applicable. A human actor, when known from an authorized session, is separate. Key usage never attributes an action to the key's creator.
- Provenance is captured immutably at admission of a turn, upload with conversion, wiki operation, or image generation, before any paid call. The chat runtime holds only project, workspace, and chat. Each turn holds its own key. The chat conversation stays shared and is never split by key.
- SSE subscribers are never the payer. A subscriber key distinct from the key that started the turn does not change attribution. Subagents, background tasks, and internal requests inherit the immutable provenance of their turn.
- An idempotent retry, including with a different valid key of the same project, returns the original outcome and keeps the original attribution. A different payload under the same idempotency key remains a conflict. For image generation `POST`, this behavior is opt-in through an optional `Idempotency-Key` request header (an absent header keeps the existing new-operation semantics): the live generation graph stores only the hash of that opaque client header as indexed routing metadata unique on `(project_id, idempotency_key_hash)`, compares the incoming payload against the existing generation-encrypted `request_payload` without storing a plaintext or prompt-derived fingerprint column, returns the original generation and its origin `api_key_id` without re-dispatching or triggering another provider bill when the payload matches, and returns 409 when the payload differs. The guarantee is bounded to the live generation graph's lifetime; once the graph expires (`now >= expires_at`), loses its Redis unwrapping key, or is hard-purged, an expired live row cannot be decrypted or replayed and after purge the identifier is forgotten so the same header may identify a new operation.
- Cancel, steer, and tool-output may be sent by another key of the same project. The action key is recorded separately and never rewrites the turn key.
- The same provenance is validated across `execution_turn_journal`, `completions`, `ai_usage_scopes`, `ai_invocations`, the event trace, the Redis spool, terminal snapshots, and asynchronous jobs. Jobs persist their origin and workers rebuild it from the persisted intent, never from a mutable current state. A spool entry or legacy record that is missing provenance or inconsistent with it is quarantined, never reassigned.
- After revocation, new paid work is refused. Recovery may complete metadata of work already admitted without repeating an ambiguous provider request. Results already stored stay readable by another valid key of the same project.
- Totals never count `completions` and `ai_invocations` projections of the same work twice. Each cost category has one canonical source, costs are exact decimals, an unobserved cost stays unknown and is never stored as zero, and currencies are never mixed.
- Conversation context stays separate from trace, journal, and logs. Those contain metadata only: no prompts, tokens, passwords, tool output, or attachments.
- Usage and log endpoints are paginated, time-bounded, and authorized by project. Company aggregates are reserved to admins of that company and super admins.

### Internal service calls

- The internal wiki dispatch and chat attachment resolve endpoints keep the service bearer verification already performed with constant-time comparison inside `DispatchWikiRequest` and `ResolveChatAttachmentRequest`. The absence of route middleware is not an absence of authentication, and no second equivalent mechanism is introduced.
- The service tokens remain distinct from public project keys, with documented rotation. A public project key presented as a service token is rejected.
- In addition to the service bearer, the payload must carry the project and key provenance and the existing proof of the originating work (lease, fence, journal, turn, or operation, as the contract defines). A declared project identifier alone is never accepted as proof.
- Missing or wrong token, public key used as service token, and provenance inconsistent with the persisted parent or journal are rejected.

### Deletion, tombstones, and content cleanup

- Deleting a company, project, workspace, or chat revokes access immediately and transactionally: the resource is marked deleted and excluded from every query, key verification, and policy. Descendant keys stop authorizing, open subscriptions close, and caches and in-memory chat state are invalidated.
- A tombstone and the accounting records retain metadata only: identifiers, project, company, key, timestamps, state, and usage and cost. Prompts, messages, conversation context, tool output, wiki, skills, memory, attachments, uploaded files, and other user-authored content are removed. Any retained column is explicitly content-free in the schema. Soft deletion is an access cut, never permission to keep prompts, history, or files indefinitely.
- Content removal is a durable, idempotent cleanup intent processed by bounded jobs in Laravel. The intent has an observable state, a configurable maximum duration (default 60 seconds), and an alert on overrun, and stays pending until removal is confirmed. Workers never restore a deleted resource. Cleanup covers `chat_contexts`, workspace knowledge through the fake filesystem HTTP API, chat attachments and sources, S3 objects, storage prefixes, caches, and job payloads.
- The Go execution plane never deletes persisted rows. It reacts to the access cut and cache invalidation and holds no `DELETE` grant.
- Deleting a company is an explicit act by an admin or super admin. It is never a side effect of removing or demoting members, and the last-admin protection does not apply to it.
- Media generations keep their own hard purge and two hour deadline regardless of project, workspace, or chat deletion state.

### Media retention interaction

- The generation request and its graph carry `project_id` and `api_key_id` as non-content routing and authorization metadata, plus the optional hashed `Idempotency-Key` routing metadata (`idempotency_key_hash`, unique with `project_id` while the graph lives). They may be indexed, are not encrypted content, live only inside the graph, and are hard-deleted with it at `expires_at`. They are not copied into the object journal or any structure that outlives the graph, and no permanent deduplication state or per-generation audit record survives purge.
- Uploads and generations belong to the project of the caller. Quota is aggregated per project with the existing advisory lock discipline. A generation binds only uploads of its own project, and cross-project binding is rejected.
- The only surviving media accounting is an aggregate keyed by project, key, UTC day of admission, currency, and cost category, holding exact decimal totals and counters of priced and unknown observations. It holds no generation, request, attempt, provider, or webhook identifier and no per-generation log.
- The aggregate is updated in the same transaction as finalization or observation, applying only the difference against a contribution marker kept on the graph, so duplicate callbacks, fallback, and polling never count twice. Purge reads only already stored non-content metadata, never decrypts after expiry or key loss, and is never delayed to reconstruct a bill. Costs not observed remain unknown.
- Individual media logs follow the same purge. Removing only an identifier does not make a per-generation log retainable. The temporary content-free journal required for S3 deletion remains the only exception, and it is removed once deletion is confirmed.
- Download links already issued remain explicit time-bounded capabilities within the media window and do not imply membership. Any change to authenticated-only downloads is a separate decision.

### Admin panel and legacy surfaces

- `/admin` is reachable only by super admins. The Filament API key resource and any user-scoped key creation page are retired. No new panel is built, and key management stays on the session-authenticated API. The `apps/console` session UI, including its project management extension, is not an admin panel and does not change `/admin` access.
- No code path, factory, scenario, development command, or fixture may keep a user-scoped resource, key, or tool. Fixtures never print credentials.

### Schema authority, grants, seeding, and rollout

- Laravel migrations in `apps/control-plane/database/migrations` are the single schema authority. They are incremental and schema-only. The Go runtime never runs DDL and receives no `CREATE`, `DELETE`, or whole-table `UPDATE` on `chats`.
- Go keeps restricted DML through PgBouncer. New Go reads of project or company tables are granted only where a query needs them. Go has no access to passwords, sessions, invitations, or reset tokens. `chats` stays limited to `SELECT` and `UPDATE (title, updated_at)`, scoped by project, workspace, and chat.
- The legacy seed-migration files `2026_08_23_000001_seed_default_team.php` and `2026_08_23_000002_seed_models.php` lose only their DML and demo credentials, and `2026_08_11_000005_create_models_table.php` loses only its catalog `INSERT` (its `Schema::create` DDL stays). Any catalog-default seed DML, such as the `models_defaults` insert in `2026_08_11_000006_create_models_defaults_table.php`, is removed the same way and its DDL stays. Their file identities and historical DDL remain untouched, and the catalog is then initialized by the explicit bootstrap below. Other historical migrations that transform data are not rewritten by this directive. Demo data and any seeder that creates known credentials live in Laravel seeders, and `DatabaseSeeder` is a no-op outside `local`.
- The model catalog is initialized by an explicit bootstrap, a dedicated seeder or `models:sync-openrouter`, before executions are enabled. It is never a data migration.
- No new migration performs DML, a backfill, creates a default project, truncates, or seeds. The only legacy migrations edited are the seed-DML files named above. Transitional nullable columns are tightened by a final schema-only migration that rejects legacy rows without project with an explicit transactional failure and never deletes or assigns them.
- Existing data is not migrated. A reset of any existing database requires a specific environment, target, and operational consent, and this directive neither prescribes nor authorizes `migrate:fresh` or a `FLUSHALL` on shared Redis, nor deleting S3 or fake filesystem data. A spool created for old tenants is never reused with recreated tenants.
- No intermediate phase of the rollout is deployable. Edge routing keeps streaming bytes out of PHP and sends session and tenancy paths to Laravel.

### Unchanged boundaries

- ATP v3 stays under `/api/v1/atp/v3/*` with `X-Envai-Contract-Version: 3`. Legacy `/v1` paths are rejected without alias or redirect.
- Client tool authorization stays `agent_definition.external_tools_enabled` without derived restrictions, with signature, timeout, and idempotency semantics unchanged.
- The fake filesystem workspace boundary, the single shared PostgreSQL with PgBouncer for Go, and the volatile Redis rules are unchanged except where this directive adds provenance.
- `completions` stay metadata-only. Agent definitions never expose `MAX_TOKENS`. Subagents stay goroutines.

## Inputs & outputs

### Inputs

| Input | Source | Rule |
| --- | --- | --- |
| Session cookie and CSRF token | Human client | Required for tenancy and key management endpoints |
| `X-Envai-Project-Id` | Human client | Required on root project collections, must match every parent identifier |
| `Authorization: Bearer envai_sk_...` | Integrator | Validated as a project key only, no session fallback |
| `Idempotency-Key` (optional on image generation `POST`) | Integrator | Opaque header hashed onto the live generation graph (`unique(project_id, hash)`); absent header creates a new generation |
| Internal service bearer | PHP and Go services | Constant-time compared, plus provenance and originating work proof |
| Invitation token | Invited person | Hashed lookup, single use, expiry enforced |

### Outputs

| Output | Destination | Rule |
| --- | --- | --- |
| Project key token | Authorized human, once | Never listed or logged, only its hash is persisted |
| Per-turn attribution | Journal, completions, usage, trace, spool | `(project_id, api_key_id)` immutable per turn |
| Audit event | Platform audit | Actor, scope, action, target, result, request identifier, no secret |
| Tombstone and accounting rows | PostgreSQL | Content-free metadata only |
| Media billing aggregate | PostgreSQL | Project, key, day, currency, category, decimal totals, no generation identifier |

## Edge / failure cases

- **Creator removed or deleted**: keys and resources stay valid and intact, the session loses the removed access.
- **Key from project A on project B resource**: 404 without existence leak, even for a key created by a super admin.
- **Header project differs from key project**: rejected, never overridden.
- **Super admin session and key bearer in the same browser**: the bearer is validated alone, a failure never falls back to the session.
- **Last admin removed or demoted concurrently**: exactly one request can leave the company with at least one admin, the other receives 409.
- **Last global super admin demoted or concurrent super admin demotions**: serialized with bootstrap and a fresh check of the actor's `is_super_admin` flag; self-demotion succeeds when another super admin remains, any request that would leave zero super admins receives 409 with a content-free audit event for the target user, and a second request racing after its actor was demoted fails the fresh authority check.
- **Invitation replay, wrong email, expired, revoked, concurrent acceptance**: single membership, no extra company, defined rejection.
- **Redis unavailable during revocation check**: PostgreSQL decides, a revoked key never revives.
- **Two keys on one chat**: successive turns carry their own keys, subscribers do not change the payer.
- **Retry with another key**: the original attribution and outcome are returned. On image generation `POST` with `Idempotency-Key`, a matching payload within the live window replays the original generation and origin `api_key_id` without a new dispatch or provider charge, a different payload returns 409, an expired or key-lost live graph cannot be decrypted or replayed, and after hard purge the header is forgotten and starts a new operation.
- **Crash and replay**: recovery rebuilds provenance from the persisted intent and never repeats an ambiguous paid request.
- **Spool or legacy record without provenance or inconsistent**: quarantined, not reassigned.
- **Cleanup worker failure**: access stays cut, the intent stays pending and observable, content is never restored.
- **Media purge racing finalization**: the transactional guard picks one winner, the aggregate is updated only by the live side.
- **Legacy rows without project at final tightening**: the migration fails transactionally and changes nothing.

## Acceptance criteria

- [ ] A person holds independent `user` or `admin` roles across several companies, and a global super admin flag is never settable through public, invitation, profile, or membership input.
- [ ] A company `user` reaches only assigned projects, and an admin reaches all projects of their own company only.
- [ ] Public registration creates user, company, and admin membership atomically with no project, agent, team, or key. Invitation acceptance creates a membership and no extra company.
- [ ] Email verification and password reset exist before public registration is exposed, and login, logout, and CSRF are proven through real cookie flows.
- [ ] The last admin of a company cannot be removed or demoted, including under concurrent requests.
- [ ] Once bootstrapped, the last global super admin cannot be demoted (including by self-demotion) and concurrent global flag mutations serialized with bootstrap and a fresh actor authority check never leave zero super admins, returning 409 and recording a content-free audit event targeting the affected user while allowing self-demotion when another super admin remains.
- [ ] Project keys use a project subject with `token_use`, `iss`, and `aud` checked as defined in the resolved defaults, never resolve to a `User`, never check the creator's membership, and survive the creator's removal and deletion.
- [ ] Legacy user-subject tokens are rejected, and no revoked key revives when Redis is unavailable.
- [ ] A project key cannot create, list, or revoke keys or read companies, users, or memberships, and a session cannot start paid work.
- [ ] A session may create a `1h` project key for the console test chat only after an explicit user click, the token stays an opaque private credential outside React state, public snapshots, caches, storage, URLs, logs, and server persistence, idle close revokes exactly the issued key once, and no automatic paid turn exists: opening a chat sends nothing and only explicit send starts paid work.
- [ ] Human root collection requests require an explicit project header, and a bearer cannot override project scope.
- [ ] Every paid operation records project and key at admission before the provider call, and the same provenance appears in journal, completions, usage scopes, invocations, trace, spool, and asynchronous jobs.
- [ ] A subscriber key distinct from the initiating key never becomes the payer, and an idempotent retry with another key keeps the original attribution (on image generation `POST`, via optional `Idempotency-Key` hashed on the live graph and verified against the generation-encrypted `request_payload`, replaying without re-dispatch or re-billing, returning 409 on payload mismatch, and expiring with the two-hour graph purge).
- [ ] Internal wiki dispatch and attachment resolve keep their constant-time service bearer checks, reject public keys as service tokens, and require provenance proof beyond a declared project.
- [ ] Revocation, open subscription, admission boundary, and cleanup overrun behaviors match the resolved defaults and their tests.
- [ ] Deleting a company, project, workspace, or chat cuts access at once, leaves only content-free tombstones and accounting, and removes content through a bounded, durable, observable cleanup with no indefinite soft-deleted prompts, history, or files.
- [ ] Accounting rows are never removed by user, workspace, chat, or content cleanup.
- [ ] Media generations still hard purge at two hours with encrypted content, project and key metadata inside the graph expire with it, and only the project, key, day, currency aggregate survives without generation identifiers.
- [ ] `/admin` is reachable only by super admins and no user-scoped key UI remains.
- [ ] No new migration contains DML, a backfill, or a default project, the targeted legacy seed migrations (including the catalog `INSERT` of `2026_08_11_000005_create_models_table.php`) keep their DDL and lose only their seed DML, demo seeding is local only, and the model catalog has an explicit bootstrap.
- [ ] No fallback or default team exists, no user-scoped tool registry remains normative, ATP v3 stays under `/api/v1/atp/v3`, and no `/v1` alias exists.

## Constraints / non-goals

- No new frontend, panel, OAuth, SSO, or MFA in the tenancy delivery; this stays the historical delivery statement. The approved extension permits the `apps/console` account session UI plus session-authenticated project management of agents, prompts and configuration, per-agent tool assignments, team composition, shared project skills (`/console/skills/`), workspaces, files, workspace skills, and `MEMORY.md`, and a project-scoped read-only overview. It does not authorize screens for company CRUD or project-assignment editing outside the approved `/console/settings/project/` extension below, user account deletion, platform `super admin` management, password reset pages, OAuth, SSO, or MFA, company transfer, billing or credit screens beyond the approved company credit, top-up, automatic top-up, and spend cap screens, which are governed by the company credit directive, carry its enumerated financial rights, and are implemented and off by default until operator activation, automatic paid turns, new `maxTokens`, new storage versions, or new roles and API rights. These remain unimplemented unless separately requested. Project creation in the console has been separately requested and approved for company admins and global super admins, without extending company CRUD or project-assignment UI outside `/console/settings/project/`. Project API key listing, creation with one-time token display, and revocation have also been separately requested and approved for authorized human sessions under the unchanged permission matrix, including the explicit-click one-hour key issued for the internal test chat. A further separately requested and approved extension (implemented and locally verified, without claiming real external email delivery or production deployment) covers the login password visibility toggle, public registration at `/console/register/` (redirecting to `/console/login/?registered=1` without auto-login), the user-authorized email verification confirmation page at `/console/verify-email/#verification_url=...` (superseding any earlier standalone verification page exclusion while keeping password reset pages out of scope), invitation acceptance and registration at `/console/invitations/accept/#token` (in-memory fragment capture and URL scrub, no extra company), the footer user menu linking to Account and company settings, company invitation management (list, create, resend, and revoke) at `/console/settings/company/` for existing company admins and global super admins only, and a separate primary `Fatturazione` link to `/console/settings/company/billing/` (`/console/billing/` bookmark preserved), over existing endpoints and schema without new roles or financial behavior. A further separately requested and approved company users-management extension for `/console/settings/company/` (on branch `feature/user-company-projects`, superseding the earlier company member-editing UI exclusion without claiming implementation or runtime verification until verified) covers the real company users table (`GET`, `PUT`, and `DELETE /api/v1/companies/{company_id}/members*`, showing all company memberships including the caller's own membership labelled as self, updating roles between `user` and `admin` only, and removing company memberships without deleting user accounts, keeping existing admin/super-admin rights and `409` last-admin protection unchanged and revalidating access when the caller updates or removes their own membership when the backend permits) and the non-accepted invitations table (`GET /api/v1/companies/{company_id}/invitations?exclude_accepted=1`, excluding accepted invitations before pagination, hiding the invitations table when none exist while keeping invitation creation reachable, distinguishing errors from empty states, and rendering pagination independently per table only when `last_page > 1`, with billing separate and existing invitation token and email boundaries intact), while keeping company CRUD and project-assignment UI outside the approved `/console/settings/project/` extension below out of scope. Registration and CRUD of project client tools are not implemented by the agent tool-assignment editor.
- **Approved `/console/settings/project/` extension** (on branch `feature/user-company-projects`, narrowly superseding the earlier project-assignment editing and UI exclusion in this section for `/console/settings/project/` only, without claiming implementation or runtime verification until verified): general project `name` and optional `description` editing via the existing `PUT /api/v1/projects/{project_id}` endpoint for company admins and global super admins (read-only for ordinary assigned users, with no separate read-only project info panel); an admin-only project users section before the spending limit section over the existing `GET /api/v1/projects/{project_id}/members`, `PUT /api/v1/projects/{project_id}/members/{user_id}`, and `DELETE /api/v1/projects/{project_id}/members/{user_id}` endpoints (unreadable to ordinary assigned users under the unchanged policy), combining explicit project assignments with implicit company admins, marking company admins as visibly non-removable even if an explicit row exists, matching existing ordinary company members across pages via a name typeahead without creating new company memberships or project roles, and removing only the project assignment while leaving the company membership, user account, project API keys, and project resources intact (with key revocation explicit elsewhere); project spending limit controls retaining their existing rights, truthful explanatory `billing_disabled` state, and explicit error handling without claiming billing activation or financial configuration changes; and bottom project deletion via the existing `DELETE /api/v1/projects/{project_id}` endpoint for project managers only, with client-side exact-name confirmation, no request body, the `409` active-cron protection before the access cut (no automatic cron stop, retry, or restore, and the last project in a company may be deleted), immediate access and project key revocation, retained content-free metadata and accounting, and a truthful asynchronous cleanup state without promising immediate physical purge. It adds no new API endpoints, schema changes, roles, or financial configuration, and preserves the exclusions for company CRUD, global `super admin` management UI, user account deletion, company or resource transfer, and other unrelated screens.
- No project transfer between companies and no resource transfer between projects.
- No backfill or automatic migration of pre-existing personal data.
- No rescope of model or provider accounts and no per-project provider credentials.
- No extension of media retention, no permanent per-generation audit record, and no change to the signed download capability model.
- No authenticated-only media download in this scope.
- No reset of any database or shared store is authorized by this directive.

## Resolved defaults and tests

These defaults close the technical questions left open by earlier drafts. Each is normative and has a mapped test.

| Decision | Default | Required test |
| --- | --- | --- |
| Project key claims | `token_use` is `project_api_key`, `iss` is `envai-teams`, `aud` is `envai-project-api`, `sub` is the project ID (`prj_<ulid>`), and `jti` is the key ID (`key_<ulid>`). The payload carries no human, role, company, workspace, or chat claim. | Both planes accept a token with exactly these claims and reject a wrong or missing `token_use`, `iss`, or `aud`, a `usr_` subject, and any role or human claim used for authorization. |
| New requests after revocation | Rejected immediately, with no grace window. | A request sent after the revocation commit receives 401 on every replica, including with Redis unavailable. |
| Open SSE subscriptions | Authorization is revalidated at most every 5 seconds. Only subscribers of the revoked key are closed, and subscribers of other valid keys stay open. | A revoked-key subscription closes within 5 seconds, a second key subscription on the same chat stays open. |
| Provider work after revocation | No new provider work starts after the next admission boundary (turn admission, subagent spawn, tool dispatch, retry). Work already paid for is reconciled into usage and cost metadata and is never repeated. | A turn revoked mid-flight starts no new provider call at its next boundary, and its already-paid usage is recorded exactly once. |
| Cleanup overrun alert | Default 60 seconds, configurable. Access is cut immediately at deletion. | A cleanup running past the configured duration raises the alert, and the same test with a changed configuration moves the threshold. |
| Cleanup completion state | The intent stays pending and observable until content removal is confirmed, and is never reported completed earlier. Soft-deleted content is never preserved indefinitely, so a failing cleanup keeps retrying and alerting instead of being closed. | A failing worker leaves the intent pending, access stays cut, and a later success after confirmed removal marks it completed. |
