# Console foundation

This guide covers `apps/console/`, the Next.js console: what it is allowed to do, how it reaches the API, and which root `make` targets build, test, and package it.

Normative rules live in [AGENTS.md](../../AGENTS.md), [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md), and the [Company and project tenancy directive](../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md). For general container conventions, see [Development workflow](development.md).

## Scope

The console extends the original account interface with the project management screens described in the [console design research](../../substrate/traces/research/2026-10-22-console-design-competitors.md). The original foundation was verified locally with browser tests and real Laravel/fake-filesystem services. Later UI and observability verification is recorded separately in the operation trace; those baseline checks do not establish browser verification of the new screens.

Implemented foundation:

- Login with email and password (including a password visibility toggle).
- An authenticated account dashboard for the signed-in user.
- Logout.

Implemented and locally verified onboarding, user menu, and company settings extension (see the [onboarding delivery record](../../substrate/traces/operations/2026-11-02-console-onboarding-and-company-settings.md); real email delivery and production deployment are not claimed):

- Public self-service registration at `/console/register/` creating one user, one company, and the admin membership through `POST /api/v1/auth/register`, with no automatic project, resource, or API key creation and without logging the user in. On success, the console leaves the user signed out, redirects to `/console/login/?registered=1`, and displays an Italian notice directing the user to check their inbox for the verification link and then sign in explicitly.
- Email confirmation at `/console/verify-email/`, explicitly authorized to supersede the earlier exclusion of standalone email verification landing pages. The backend sends a custom English HTML and plain-text verification email (`Verify your email for Envai Teams`, without the default Laravel mail template) whose link points to `/console/verify-email/#verification_url=<encoded signed API URL>`. The page captures the fragment into private component memory, immediately scrubs the fragment from the address bar, validates that the decoded target is a same-origin `/api/v1/auth/email/verify/usr_<ulid>/<sha1>?expires=<int>&signature=<hex>` URL, and calls the guest-capable `GET /api/v1/auth/email/verify/{id}/{hash}` endpoint without opening an authenticated session or altering any existing authenticated identity. The page renders Italian states from the actual API response (`{"data":{"email_verified":true}}` on `200 OK`): a truthful error state for invalid or expired links or network and server failures, or a verified confirmation visual with a direct link to `/console/login/` and a 10-second automatic redirect to login. Resending a verification email remains authenticated on `/console/account/` via `POST /api/v1/auth/email/verification-notification` (no public resend API).
- Company invitation acceptance and registration at `/console/invitations/accept/` using the `#token=<opaque>` URL fragment (captured in ephemeral memory and scrubbed from the address bar, never placed in query parameters, persistent storage, caches, or logs) over `POST /api/v1/invitations/accept` and `POST /api/v1/auth/register-from-invitation`, without creating an extra company (refined by the user-approved invitation resolution extension below).
- Footer user menu linking to Account (`/console/account/`), company settings (`/console/settings/company/`), and logout, plus a separate primary `Fatturazione` navigation link to `/console/settings/company/billing/` (with `/console/billing/` bookmark redirect preserved).
- Company settings at `/console/settings/company/` for existing company admins and global super admins to list, create, resend, and revoke pending company invitations through the existing `/api/v1/companies/{company_id}/invitations*` endpoints (with no company CRUD rights; the earlier company member-editing UI exclusion is superseded by the approved company users-management extension below).

Approved company invitation resolution extension for `/console/invitations/accept/` and `/console/login/` (on branch `feature/user-company-projects`, user-approved new extension documented without claiming runtime verification until verified):

- `/console/invitations/accept/#token=...` captures the raw fragment token in private component memory, immediately scrubs the fragment from the address bar via `history.replaceState`, and never places the raw token in query parameters, `localStorage`, `sessionStorage`, `window.name`, cookies, React Query keys, logs, or analytics.
- Calls the user-approved guest-capable `POST /api/v1/invitations/resolve` endpoint (over the first-party cookie session and CSRF token, with the token only in the JSON body `{ "token": "<token>" }`; unknown body fields are rejected with `422`) to resolve `{ "data": { "email", "account_exists" } }`. The call never consumes the invitation, opens no authenticated session, and never opens or replaces an authenticated identity; the CSRF bootstrap may still create an anonymous cookie session. Responses are `Cache-Control: private, no-store`, the endpoint is limited to 30 requests per 60 seconds per IP, bearer credentials answer `401`, and invalid tokens answer a generic `422`.
- A missing fragment token or a `422` resolution rejection renders a standalone invalid or expired invitation error card with no manual token field, no tabs, and no mode switcher. Other resolution failures (`419`, `429`, `5xx`, or network failures) render an error card with the matching message.
- Signed out, the page shows exactly one anonymous card chosen by `account_exists`: login when `true`, registration when `false`. The invited email is pre-filled and read-only in both forms.
- Login card: submitting calls `POST /api/v1/auth/login`, then the page reads the session afresh. Acceptance is never automatic and never happens on render: the signed-in recipient, whether signed in inline or already authenticated with the matching email, must click `Accetta l'invito`, which calls `POST /api/v1/invitations/accept`. Success clears the in-memory token and goes to `/console/account/`. A `409 Conflict` (already a member) stays on the page as a visible error with a link to the account page.
- Signed in with a different email than the invited one: the page shows an error and a link to the account page. It never signs the user out or switches the session silently. Unexpected identity changes invalidate the in-memory token.
- Registration card: `name`, read-only `email`, `password`, and `password_confirmation` with visibility toggles, no company-name field, no tabs, and no manual token input. Submitting calls `POST /api/v1/auth/register-from-invitation`, which creates the immediately verified user and invited company membership and consumes the invitation in its existing atomic backend transaction. It sends no verification email and does not log the user in. The page redirects to `/console/login/?invitation_registered=1`, where `/console/login/` shows the Italian notice `Profilo creato e invito accettato. Accedi per continuare.`, distinct from `?registered=1`. A `409 Conflict` because the account was created after resolution switches the page in place to the single login card with the locked invited email, still requiring the explicit `Accetta l'invito` click, while keeping the token in memory. There is no public-signup fallback.

Approved company users-management extension for `/console/settings/company/` (on branch `feature/user-company-projects`, superseding the earlier company member-editing exclusion without claiming implementation or runtime verification until verified):

- Real company users table for existing company admins and global super admins over the existing `GET /api/v1/companies/{company_id}/members`, `PUT /api/v1/companies/{company_id}/members/{user_id}`, and `DELETE /api/v1/companies/{company_id}/members/{user_id}` endpoints. The table lists all company memberships including the caller's own membership labelled as self, supports updating company roles between `user` and `admin` only (never global `super admin`), and supports removing a company membership (which removes that user's membership and project assignments in that company, not the user account). Existing company admin and global super admin rights and the backend `409` last-admin protection remain unchanged; the caller's own membership may be changed or removed when the backend permits, followed by immediate session and scope access revalidation.
- Non-accepted company invitations table on `/console/settings/company/` backed by `GET /api/v1/companies/{company_id}/invitations?exclude_accepted=1`, excluding accepted invitations before pagination on the existing index endpoint. The invitations table is hidden when no non-accepted invitations exist, while invitation creation (`POST /api/v1/companies/{company_id}/invitations`) stays reachable.
- Load errors render explicit error states and are never shown as empty states. Pagination controls render independently for the users table and the invitations table only when the respective response has `last_page > 1`.
- Billing stays separate at `/console/settings/company/billing/`, existing invitation token and email boundaries remain intact, and no company CRUD or project-assignment UI is added on `/console/settings/company/` (project settings has its own narrowly approved extension below).

Implemented project management:

- Session-authenticated management of agents, prompts and JSON configuration, per-agent tool assignments, team composition, shared project skills (`/console/skills/`, navigation label `Skill di progetto`), workspaces, text files, workspace skills, and `MEMORY.md`.
- A project-scoped read-only overview.
- Project API key listing, creation with a token shown once, and confirmed revocation by human sessions that already have project access, including assigned company users. Company admins and global super admins can also set an optional `spend_limit` (`amount` and `reset`) in the creation dialog, applied atomically by `POST /api/v1/api-keys`, or edit an existing key cap from the key list dialog; assigned company users keep ordinary key creation and read-only view of existing key caps in that dialog.
- Project creation by company admins or global super admins through the existing Laravel endpoint. The form requires a name and accepts an optional description; creation selects the new project without creating default resources.
- Company credit, top-up, automatic top-up, and wallet transaction screens under `/console/settings/company/billing/` (company-scoped financial settings only, not company CRUD or member management), project spend cap settings under `/console/settings/project/` (project and company scoped), and existing `/console/billing/` bookmarks redirecting company admins and global super admins to `/console/settings/company/billing/` and assigned company users to `/console/settings/project/`, governed by the [company credit and spend limits directive](../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md). Company admins and global super admins fund and configure the wallet and caps. Assigned users read their own project and key limits only, and project keys have no financial management. No personal owner, BYOK, or new roles exist. The code is implemented and off by default in versioned configuration; the settings UI is verified and active on the explicitly authorized local demo. This does not claim a production deployment or live Stripe payment. See the [billing guide](../guides/billing.md).

Approved project settings extension for `/console/settings/project/` (on branch `feature/user-company-projects`, narrowly superseding the earlier project-assignment UI exclusion for this page only without claiming implementation or runtime verification until verified):

- General section at the top of `/console/settings/project/` for project `name` and optional `description` editing through the existing `PUT /api/v1/projects/{project_id}` endpoint for company admins and global super admins, while ordinary assigned company users view those general fields read-only; no separate read-only project info panel is rendered.
- Admin-only project users section placed before the spending limit section, using only the existing `GET /api/v1/projects/{project_id}/members`, `PUT /api/v1/projects/{project_id}/members/{user_id}`, and `DELETE /api/v1/projects/{project_id}/members/{user_id}` endpoints. Under the unchanged backend policy, ordinary assigned users cannot read the project member list, so the section is limited to company admins and global super admins. It combines explicit project assignments with implicit company admins, shows company admins as visibly non-removable even if an explicit project assignment row exists for them, and provides a company-member name typeahead that matches existing ordinary company members across paginated company member pages without creating any new company membership or project role. The typeahead directory traversal reads at most 25 pages of 100 company members (a 2500-member bound) and fails closed with an explicit error state instead of silently truncating the candidate list. Removing a user removes only the project assignment and leaves the company membership, user account, project API keys, and project resources intact; key revocation remains explicit elsewhere (such as `/console/api-keys/`).
- Project spending limit section retaining existing rights (company admins and global super admins configure the cap; ordinary assigned users read it only), with a truthful explanatory `billing_disabled` state and explicit error handling that claim no billing activation or financial configuration change.
- Bottom project deletion section for project managers (company admins and global super admins) using the existing `DELETE /api/v1/projects/{project_id}` endpoint with client-side exact project-name confirmation and no request body. It preserves the backend `409` active-cron rejection before the access cut (without automatic cron stop, retry, or restore, while allowing deletion of the last project in a company), immediately revokes project access and descendant project API keys on success, retains content-free metadata and accounting records, and reports the asynchronous cleanup state truthfully without promising immediate physical purge.
- Adds no new API endpoints, schema changes, roles, or financial configuration, and keeps company CRUD, global `super admin` management UI, user account deletion, and company or resource transfer out of scope.

Boundaries of the extension:

- It uses existing Laravel routes, the five `/api/v1/projects/{project_id}/skills*` CRUD routes, and the user-approved non-consuming `POST /api/v1/invitations/resolve` endpoint under the unchanged permission matrix and principal rights, adding no roles or other new API rights (including the optional `exclude_accepted=1` filter on the existing `GET /api/v1/companies/{company_id}/invitations` index endpoint to exclude accepted invitations before pagination). The authorized observability extension adds a metadata-only analytics representation to the existing project logs contract, described below.
- Workspace skills, wiki, and memory are workspace-scoped. The browser never calls the fake filesystem directly; every workspace file operation goes through Laravel HTTP endpoints with project authorization. Shared project skills (`project_skills`) are a separate project-scoped configuration resource managed through `/api/v1/projects/{project_id}/skills*` and exposed to runtime agents as a read-only overlay at `/skills/<name>` without writing to the fake filesystem.
- Protected managed wiki namespaces and in-use tombstones keep their current behavior.
- No paid turns start automatically. Human sessions and project keys stay separate principals. The UI never picks up an existing key: the only key it obtains on its own is the dedicated one-hour key that the internal test chat requests after an explicit `Apri chat` click.
- No company transfer, no new `maxTokens`, and no new storage versions.
- Visual references (such as the research proposal) guide form and style only. Do not copy OpenRouter or other competitor assets.

Not authorized and not claimed as implemented:

- Management screens for company CRUD (creating, renaming, or deleting companies), editing project member assignments outside the approved `/console/settings/project/` extension above, deleting user accounts, or managing the global `super admin` flag (company membership listing, `user`/`admin` role updates, and company membership removal in `/console/settings/company/`, plus the project settings extension in `/console/settings/project/`, are separately approved above on `feature/user-company-projects` and not claimed as implemented or runtime-verified until verified).
- Dedicated password reset pages (backend password reset APIs already exist; the standalone email verification landing page at `/console/verify-email/` is implemented under explicit user authorization, and Account exposes authenticated verification resend).
- OAuth, SSO, MFA, or any new principal.

The onboarding UI was initially verified with the array mailer. The authorized local demo now captures verification, password-reset, and invitation messages through the [ResendBox sandbox](resendbox.md). Custom English verification email rendering and the `/console/verify-email/` flow are verified locally; neither custom template rendering nor the sandbox delivers email externally, and real delivery still requires a production mail transport. Mail checks use unsaved synthetic models and do not create users or memberships.

The historical tenancy delivery statement of "no new frontend" stays true for that delivery. The [tenancy directive](../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md) records this extension as the current scope.

`/admin` stays reachable only by super admins through Laravel. The console never replaces it. The full permission matrix and the separation between human sessions and project API keys are unchanged.

## What exists

The project overview shows observed costs for today in UTC, invocation and recorded-turn counts, resource counts, and recent metadata events. Account details remain on the Account page. Company and project selectors preserve scope in URL query parameters. Authorized admins can open Nuovo progetto beside the inline company/project selectors in the header or from the no-projects empty state; the creation page needs a company but no existing project. Failed submissions preserve the draft, and navigation is guarded while dirty or pending. Other accounts do not receive a creation action; Laravel remains authoritative for every request. An explicit unavailable scope shows an error instead of silently selecting another project. Agent and team editors support create, edit, and confirmed deletion. Shared project skills (`/console/skills/`, sidebar label `Skill di progetto`) support project-scoped listing, search, creation, plain-text Markdown editing, and confirmed deletion (see below). Workspace screens support create/edit and file browsing, text editing, confirmed deletion, workspace skills under `/skills/<name>/SKILL.md`, and `/MEMORY.md`. The tool editor assigns agent tool names; it does not register project client tools. File operations use Laravel, never the raw fake-filesystem API.

## Architecture

| Aspect | Behavior |
| --- | --- |
| Framework | Next.js App Router with `output: 'export'` (static files only) |
| Base path | `/console`, with `trailingSlash: true` |
| Pages | `/console/` (redirect), `/console/login/`, `/console/register/`, `/console/verify-email/`, `/console/invitations/accept/`, `/console/dashboard/`, `/console/activity/`, `/console/activity/explore/`, `/console/events/`, `/console/account/`, `/console/agents/`, `/console/team/`, `/console/team/test/`, `/console/skills/`, `/console/workspace/`, `/console/projects/new/`, `/console/api-keys/`, `/console/settings/project/`, `/console/settings/company/`, `/console/settings/company/billing/`, `/console/billing/` (bookmark redirect) |
| Authentication | Existing Laravel cookie session and CSRF API, called from the browser |
| Not used | NextAuth, server-side rendering, user data fetched at build time |
| Language | A single Italian message catalog (`apps/console/messages/it/`) |
| Tooling | Bun for dependencies and scripts, Node.js for the runtime of the tools |
| Production runtime | Static files served by Caddy (`Dockerfile.console`, target `console-runtime`) |

The browser calls same-origin relative URLs through `apps/console/src/lib/api/client.ts` (`baseURL: '/api/v1'`, `withCredentials: true`). The login flow in `apps/console/src/lib/auth/service.ts`:

1. `GET /api/v1/auth/csrf` returns a CSRF token.
2. `POST /api/v1/auth/login` with the `X-CSRF-TOKEN` header sets the session cookie.
3. `GET /api/v1/auth/me` loads the user for the dashboard.
4. Logout fetches a fresh CSRF token and calls `DELETE /api/v1/auth/session`. An already expired session counts as closed.
5. Public registration (`POST /api/v1/auth/register`) does not open an authenticated session or seed authenticated client state; `/console/register/` navigates to `/console/login/?registered=1`, and `/console/verify-email/` consumes `#verification_url=...` in private memory to call the signed `GET /api/v1/auth/email/verify/{id}/{hash}` endpoint (`{"data":{"email_verified":true}}`) before redirecting to `/console/login/` after 10 seconds. Invitation acceptance at `/console/invitations/accept/#token=...` resolves the fragment token in memory via `POST /api/v1/invitations/resolve`, then shows one login card (explicit `Accetta l'invito` click required after login, then `/console/account/`) or one registration card via `POST /api/v1/auth/register-from-invitation`, which accepts the invitation in its backend transaction without opening an authenticated session and redirects to `/console/login/?invitation_registered=1`.

Authenticated screens share a single persistent App Router route-group layout (`apps/console/src/app/(management)/layout.tsx`, rendered through `ManagementLayout`, `ManagementShell`, and `ManagementUserProvider`) while keeping all public `/console/...` URLs unchanged. `ManagementLayout` derives `projectScoped` from the current pathname (`isProjectScopedPath`) so project-scoped pages and account or company pages stay inside one mounted shell. The initial cold session check (`GET /api/v1/auth/me` before `isFetchedAfterMount` resolves) renders the themed full-screen status view and remains separate from normal in-app navigation. Once the shell is mounted, normal pathname navigation between authenticated routes keeps the shell frame and sidebar in place without flashing a full-screen loader, triggers a background session revalidation (`refetch`) on pathname change, and preserves cold-entry freshness, `401` unauthenticated cache clearing and `/console/login/` redirect, window-focus and network-reconnect revalidation, unverified-email gating, and existing company and project scope authorization.

No bearer API key is used to manage keys or authenticate the console. Human sessions and project keys stay separate principals. The Chiavi API section uses the existing project-scoped Laravel session endpoints and fixed `completions:write` scope. The `Crea chiave` button opens a centered settings dialog (name and expiry: one hour, 30 days, 90 days, one year, or never; the manual default stays 30 days, plus an optional `spend_limit` `amount` and `reset` fieldset for company admins and global super admins applied atomically by `POST /api/v1/api-keys`). Assigned company users still create keys without a cap. Each listed key also opens a `Limite di spesa` dialog where company admins and global super admins can edit the key cap and assigned company users can view it in read-only mode. A successful `201` response switches the creation dialog to a one-time reveal with copy. The creation token is kept only in local ephemeral UI state and is not put in query or mutation cache, storage, URLs, or logs; closing the dialog or leaving its scope removes it. Copy uses the Clipboard API when available and falls back to the legacy `document.execCommand('copy')` on the selected field; success is reported only when a method actually succeeds, otherwise the field stays selected for manual copy (for example over plain HTTP, where the clipboard API needs a secure context). Dialogs are native modals centered on both axes with bounded, scrollable content; the events side sheet stays anchored to the right. Revocation requires a working Laravel Redis denylist connection, independently of `CACHE_STORE`.

## Shared project skills (`/console/skills/`)

The `Skill di progetto` navigation item opens `/console/skills/?company=…&project=…` and calls the session-authenticated `/api/v1/projects/{project_id}/skills*` endpoints (see [Shared project skills guide](../guides/project-skills.md) and the [Shared fixed project skills directive](../../apps/control-plane/substrate/directives/orchestration/DRC-envai-project-shared-skills.md)):

- The list view scopes TanStack Query keys to `(companyId, projectId)`, filters skills client-side across `name`, `description`, and `content`, and opens `?skill=new` for creation or `?skill=<id>` for editing.
- Client-side form validation (`apps/console/src/lib/skills/form-state.ts`) checks the ASCII `name` (`^[a-z][a-z0-9_-]{0,63}$` and not in the eight reserved built-in skill names), optional `description` length (`<= 65535` Unicode characters), and non-blank UTF-8 Markdown `content` (`<= 65535` Unicode characters and no NUL bytes) in a plain `<Textarea>` without rendering raw HTML or autosaving; the Laravel control plane remains authoritative for full request validation, including rejecting NUL bytes in `description`, project-scoped name uniqueness, and prohibited payload fields.
- UI notices and badges (`Sola lettura per gli agenti`) state that project skills are read-only for runtime agents at `/skills/<name>` (`built-in > project > workspace` precedence, applied on the next turn), while the editor itself remains enabled for authorized human sessions.
- Unsaved drafts and pending save or delete mutations use the shared navigation and scope guards, and deletion requires a confirmation dialog. Workspace file management under `/console/workspace/` remains separate.

## Internal team test chat

`Prova team` on a persisted team opens `/console/team/test/?company=…&project=…&team_id=…`. Select a workspace explicitly. Opening a fresh chat uses the existing Laravel session/CSRF CRUD endpoint with the selected team; no model message is sent at creation. Sending is an explicit, potentially billable action and may modify workspace knowledge through the team's configured tools.

The chat shows an explicit `Apri chat` button and no key field. Clicking it is the only trigger: the console uses the verified human session and CSRF token to call the existing `POST /api/v1/api-keys` with a descriptive name, the fixed `completions:write` scope, and the fixed `1h` expiry (a server-side 3600 second lifetime). No password or manual key entry is involved. Only then are capabilities checked, the chat created, and the SSE stream opened. Opening never sends a message: the separate, explicit `Invia` action is the sole paid trigger, and the session itself never authorizes paid work. Mounting, rendering, re-rendering, remounting, and retries never issue a key, and a failed or stale attempt is never retried automatically.

The issued token is an opaque private credential. It exists only in the private field of the mounted chat controller, which receives it from the one-time `201` response, never shows it, and never keeps it in React state, public snapshots, query/mutation cache, browser storage, URLs, logs, or server settings. The controller tracks only the exact key ID it issued and the original project, and never selects or revokes any pre-existing key. Bearer ATP calls omit session cookies and the key cannot manage keys.

Lifecycle: when the controller is idle (closing, unmounting, changing workspace/team/project/session, failed initialization, or a late or stale issuance response), it makes one best-effort revocation of exactly that key and clears the local token. While a turn is active, submitting, stopping, or in an unknown outcome, closing does not revoke the key or cancel the turn: the work continues, the local token is cleared, and the one-hour expiry is the fail-safe. A failed revocation is not retried and the key stays bounded by that expiry. An authorization failure also clears the local credential. Manual project keys keep the 30 day, 90 day, one year, and never choices, and the manual `start(apiKey)` entry point remains an internal testing seam, not part of the interface.

The browser calls same-origin `/api/v1/atp/v3/*` with Bearer authorization, `X-Envai-Project-Id`, and `X-Envai-Contract-Version: 3`. Fetch streaming checks status, content type, and version acknowledgement, refuses redirects, and omits session cookies. Capabilities and project identity are checked before chat creation. Subscribe before sending; reconnect resumes the positive sequence cursor without resubmitting a message. Unknown mutation outcomes block automatic retry. Stop calls the real cancellation endpoint and waits for a terminal event; closing the page or aborting its stream does not stop server work.

The presentation adapts the controlled conversation pattern from the Next.js kit at `cb2e016a6b76a0f6306ccff0b3753ae7cb178300`: user bubbles, coordinator response, collapsible tool/member activity above streamed Markdown, and send/stop in the composer. It deliberately does not reuse the kit's stable ATP v2 transport. Streamdown 2.6.0 is the only new direct dependency; raw HTML, remote media, and non-HTTP(S) links are disabled. Tool arguments, outputs, and hidden reasoning are not rendered, and client tools are never executed by this panel.

This first scope opens fresh chats only. The API exposes no persistent text-transcript endpoint; RAM replay is bounded and may have gaps or restart resets. Missing history is surfaced explicitly rather than presented as complete. Attachments, steering, approval decisions, client-tool result submission, and transcript restoration across reload are outside this feature. The project Eventi/Attività pages remain available for sanitized telemetry.

The separate private preview replaces both the Axios API adapter and native ATP transport with deterministic in-memory fixtures. It never issues or asks for a real key or calls a production backend. Preview scaffolding is not part of the product source.

## Edge routing

[infra/edge/Caddyfile](../../infra/edge/Caddyfile) is the only place where `/console/*` and `/api/v1/*` meet:

- `/console` redirects to `/console/` with 308, and extensionless `/console/<page>` paths redirect to `/console/<page>/`.
- `/console/*` is proxied to the `console` service (`CONSOLE_UPSTREAM`, default `console:8080`).
- `/api/v1/auth*` is proxied to the control plane with `Cache-Control: no-store`.
- Other `/api/v1/*` families keep their existing routing.

Because the browser needs the console and the API on the same origin for cookies and CSRF, a working login exists only through the edge.

## Local workflow

Run everything from the repository root through [Makefile](../../Makefile). Keep secrets in the root `.env`; do not print them or pass credentials on the command line. Prefer Podman when available:

```bash
make COMPOSE="podman compose" DC="podman compose exec" console-install
```

Docker users omit `COMPOSE` and `DC`. Console commands use containerized Node.js and Bun tooling, a separate browser-test image, or a static-image build through the root Makefile; no host Node.js or Bun is needed. The root `make test` target now includes `console-test`, and `console-test` depends on `console-install`, so the frozen-lockfile install runs automatically.

| Target | What it does |
| --- | --- |
| `console-install` | `bun install --frozen-lockfile` in the `console-tooling` container |
| `console-lint` | ESLint |
| `console-formatcheck` | Prettier check |
| `console-typecheck` | TypeScript `--noEmit` |
| `console-test` | Vitest unit tests with coverage |
| `console-build` | Static export, copied to `apps/console/out/` |
| `console-e2e` | Playwright browser tests in the `console-e2e` container (no network) |
| `console-image` | `compose build console`, the production runtime image |
| `console-dev` | Next.js development server, preview only (see below) |
| `test-console-make` | Checks Makefile defaults and overrides for the console targets |
| `test-edge` | Runs `console-build`, then the edge and console image integration test |

The tooling containers write to `apps/console/.container-work-<uid>` and `apps/console/node_modules`. Bun uses a separate writable cache at `/bun-cache`, backed by the sibling `.container-work-<uid>-bun-cache` directory so it stays outside source linting and the bounded `/tmp` mount. These are local artifacts. The build tooling has a 4 GB memory limit; the static production console has a separate 256 MB limit. `CONSOLE_USERNS_MODE` defaults to `keep-id` when `COMPOSE` contains `podman` and to `private` otherwise.

### Dev server preview

`console-dev` starts `next dev` on an ephemeral host port bound to `127.0.0.1` (container port 3000). Find the mapped port with your runtime, for example `podman ps`, and open `/console/` on that port.

> [!warning]
> The preview port serves only the console. There is no `/api/v1` behind it, so the login form cannot succeed there. Use it for layout and copy work only. A real login works only through the edge.

### Real login through the edge

Bring up the stack with the edge profile, which also builds the `console` image:

```bash
make COMPOSE="podman compose" DC="podman compose exec" up-edge
```

Then open `/console/login/` on the edge origin (host port `EDGE_PORT`, default `8111`; see [Local installation](../getting-started/installation.md) for port overrides). Sign in with an existing account.

For a local account, the existing `DemoFixtureSeeder` creates demo data, but it is a no-op unless `APP_ENV=local`. Run it explicitly and only when you want it:

```bash
make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="db:seed --class=DemoFixtureSeeder"
```

Read the account email and password from the seeder source. This guide does not copy credentials. Nothing seeds, resets, or runs `migrate:fresh` automatically. Management requires a verified email; Account provides a resend action using the existing Laravel verification flow, so mail delivery must be configured. File browsing requires `FAKESYSTEM_API_URL` to point to a working service. Standard editing limits are 1 MiB and 1000 lines, with 12000 Unicode characters for memory; the server remains authoritative. Binary upload, rename/move, standalone folder creation, and paid conversions are not implemented. Downloads depend on the backend storage configuration.

## Tests

- Unit and component tests live in `apps/console/tests/` and run with Vitest and Testing Library. `console-test` enforces coverage through the Vitest configuration.
- Browser tests live in `apps/console/e2e/` and run Playwright against the static export served by `e2e/static-server.mjs`. They stub the API at the browser level, so they prove console behavior, not Laravel behavior.
- Real Laravel login through the edge is verified manually or by a leader run, not by `console-e2e`.
- Test counts and coverage figures change often. Read them from the command output instead of from documentation.

## Production image and CI

`Dockerfile.console` has these stages:

| Target | Purpose |
| --- | --- |
| `console-tooling` | Node.js 24 plus pinned Bun for lint, test, build, and the dev server |
| `console-e2e-tooling` | Tooling plus Playwright Chromium |
| `console-build` | Installs dependencies and builds the static export |
| `console-runtime` | Caddy (no Node.js, no `cap_net_bind_service`) serving `/srv` on port 8080 as user `65534:65534`; this is the Compose `console` service image |
| `console-runtime-prebuilt` | Same runtime, but copies an existing export from the `console-export` build context. Used by `test-edge` |

The workflow `.github/workflows/console-ci.yml` runs install, lint, format check, typecheck, tests with coverage, build, `console-e2e`, and a `console-runtime` image build. `.github/workflows/release.yml` calls it as the `Console CI` job, and the release publish job depends on it.

Two limits matter:

- The console image is built by CI and by `make console-image`, but it is not published. `.github/workflows/docker-publish.yml` builds and scans exactly three existing components (control-plane, execution-plane, and edge), and no registry publish exists for the console.
- Having the workflow in the repository does not mean it has passed on GitHub. Local verification does not replace a GitHub run, and the workflow only counts as green after it runs on a pushed branch.

## Change checklist

Before you finish a console change, run `console-lint`, `console-formatcheck`, `console-typecheck`, `console-test`, `console-build`, and `console-e2e`, plus `test-edge` when you touch `Dockerfile.console`, the edge `Caddyfile`, or routing. For documentation-only changes, tests and coverage are N/A: run `markdownlint`, check link targets, and run `git diff --check`.

## Activity and appearance

The Attività page reads full retained-row project observability aggregates; its separate consumptions analysis reads existing project-scoped usage. Eventi reads paginated sanitized event records. A validated inclusive UTC period is limited to 90 days. Complete daily report pages are required before totals are shown; monetary sums use exact decimal arithmetic, keep currencies separate, and do not merge media costs into invocation costs. Unknown costs are not zero-cost requests. The main dashboard keeps operational charts directly visible; the separate usage link opens `/console/activity/explore/` with period, key, metric and currency preserved. A compact period picker offers 7/30/90-day UTC presets and validated custom dates, discarding unapplied drafts on dismissal. The dedicated analysis chart switches between invocations, recorded turns and observed spend in one explicitly selected currency. Selecting a day updates the summary; selecting a key applies the server-side usage filter. The all-project key ranking stays independent of the selected key and follows the selected day. Reset controls remove selections, while the daily table provides exact values and an alternative to chart buttons. Keys identify credentials/integrations, not people.

Event filters use exact type, chat ID and originating/actor API key ID with server pagination. The compact event table opens a native modal side sheet from a row, with keyboard activation, Escape/backdrop dismissal, focus return and navigation within the loaded page. Scope/filter/page changes close the sheet; removed records cannot reopen later without another selection. Details expose selected typed metadata only, never prompts or tool output. Optional per-event tokens and millisecond durations must not be added across overlapping events. Logs are best-effort and normally retained for 30 days, so they are not a billing ledger. Global token/cache/model-spend aggregates are not exposed by this page. Both pages have explicit refresh actions. Period, key, metric, currency, selected day and event pagination/filter state live in scoped URLs, so Back/Forward restores them. Activity links to events for the selected day or period and key. Invalid periods and recognizable secret tokens in key-ID filters fail closed; only credential IDs belong in URLs. Direct report links must include both company and project IDs; the existing canonicalization of incomplete scope links resolves the default context and drops other parameters.

The user-approved Envai app palette follows the zinc/orange reference theme in [the pinned frontend source](https://github.com/digitalygo/1-1-2-envai-fe/blob/03bc44c965b81f4fe1e91b7e400dcfae1027d86b/app/globals.css#L90-L156), with contrast adaptations and distinct text/fill roles. By explicit user approval superseding the earlier no-storage, until-remount appearance rule, the console persists a browser-profile local appearance preference under the `localStorage` key `envai-console-appearance`, strictly allowlisted to `light`, `dark`, or `system` (`apps/console/src/lib/theme/appearance.ts`, `use-appearance.ts`, and `components/theme/appearance-boundary.tsx`). The default preference is `system`, which follows `(prefers-color-scheme: dark)` and applies live OS or browser scheme updates only while automatic (`system`) mode is active. Manual `light` or `dark` selections persist across in-app navigation and full page reloads, with an explicit header action to reset back to `system` and a safe in-memory fallback when browser storage is unavailable or denied. Public routes (`/console/`, `/console/login/`, `/console/register/`, `/console/verify-email/`, and `/console/invitations/accept/`) always retain the `light` appearance, while authenticated routes apply the resolved appearance on `<html data-page-appearance="…">` (seeded before hydration by `appearanceBootScript` and synchronized by `AppearanceBoundary`) and `data-console-theme` on the shell so the initial cold session check is themed before the shell chrome renders. No server-side account preference is stored, and tokens, credentials, and secrets are never written to browser storage. The multi-palette design playground and synthetic fixture adapter belong only to the separate private preview and must not be shipped as production authentication or settings.

## Operational activity reporting extension

The authorized observability extension replaces the lightweight Activity overview with directly visible retained-event charts. `/activity/explore` remains the separate exact-decimal daily usage analysis; `/events` remains paginated sanitized rows and a detail sheet. The product calls real project-scoped APIs and never imports the separate preview adapter or falls back to synthetic data.

`GET /api/v1/projects/{project}/logs?view=analytics` is an additive representation of the existing logs action and authorization. The omitted/default `view=events` behavior remains unchanged. Analytics accepts inclusive UTC `from`/`to` up to 90 days and optional project-owned API-key/chat filters. It rejects pagination and type filters rather than silently sampling. Key matching is origin OR actor, not cost attribution. One parameterized PostgreSQL aggregate covers all retained matching rows, with bounded top-50 groups plus exact remainders, zero-filled days, and a transaction-local query timeout. It does not add a route, migration, principal, permission, collector or paid execution.

Charts classify observed tool opening events, separate turn/agent/explicit-tool failures, measured built-in-tool and terminal-turn durations, and the five exact knowledge-read tool names. Missing and invalid durations are not zero. Failure scopes overlap and cannot be summed as incidents or used as an error rate. A recorded tool error is not every failed shell exit. Reads are calls, not unique files or all physical I/O. Trace retention/drop behavior and the configured retention window are visible; zero retained rows does not prove no historical execution. No prompt, argument, result, path or raw payload is aggregated. Existing billing reports remain authoritative for their distinct accounting scope.

Envai app uses the browser-profile `envai-console-appearance` preference (`light`, `dark`, or default `system` with live updates in automatic mode, explicit `system` reset, safe in-memory fallback, and `light` forced on public auth/onboarding paths) described above, superseding the earlier until-remount no-storage behavior without adding account preferences or credential storage. The isolated preview palette laboratory mirrors the system default while retaining manual experiments, never becoming product configuration.

The PHP/PostgreSQL aggregate delta must be executed against an isolated testing database and meet repository coverage gates before being described as runtime-verified. Source inspection, JSON schema tests, synthetic preview tests and successful static export alone are not evidence of a real database query or rendered-browser pass.
