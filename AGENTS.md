# Agents quality baseline

When edits touch the codebase, run the tests that cover the changed files before you finish. Fix every failure and re-run until all delta tests pass.

## Delta tests

- Map every behavior change to at least one test and run those tests, plus anything upstream they exercise.
- All mapped delta tests must pass. Never weaken, skip, or delete a test to make a run green.
- Failures outside the delta do not block. Report them as out-of-scope signals instead of fixing them inside an unrelated change.
- Keep coverage between 80% and 100% on the executable lines the delta adds or modifies, and report the coverage result with the change. For non-executable changes such as configuration, documentation, or generated artifacts, mark tests and coverage N/A with a short justification.

## File length

- Treat length as a contextual maintainability control, not a numerical cap. Judge it together with cohesion and separability.
- Production code normally falls in the 500 to 700 line range. Cohesive tests may reasonably approach 1000 lines.
- Never thin tests, drop cases, or split cohesive fixtures or long inputs merely to reduce length.
- Split a file across multiple files only when the file shows materially poor navigation or maintainability and a meaningful split by behavior or responsibility exists.

## Code comments

- Never write code comments. Clear naming and structure explain the code.
- If code seems to need a comment, simplify it or split it into smaller files instead.
- Use descriptive names for variables, functions, and files in place of annotation.

## Repository map and governance authorities

Envai Teams is a two-plane monorepo backed by a single PostgreSQL database. See the [documentation index](docs/index.md) ([hosted quickstart](docs/getting-started/hosted.md), [self-hosted overview](docs/getting-started/self-hosted.md), and [architecture overview](docs/concepts/architecture.md)) for full system context:

- **Control plane** (`apps/control-plane/`): Laravel 13 on PHP 8.5 (`digitalygo/laravel-action-request`). Owns all PostgreSQL schema migrations (`database/migrations/`), action-first CRUD endpoints (`routes/api.php`, `app/Actions/v1/`), API key management, `GET /.well-known/jwks.json`, and `GET /api/v1/models`.
- **Execution plane** (`apps/execution-plane/`): Go 1.26 gateway (`cmd/gateway`, `internal/gateway`, `internal/chat`, `internal/chatcontext`, `internal/orchestrator`, `internal/subagent`, `internal/fakesystem`, `internal/sprites`, `internal/completions`, `internal/usage`, `internal/trace`, `internal/wiki`, `internal/clienttools`). Serves Agent Team Protocol v3 (ATP v3) streams, orchestrates teams, and talks to the fake filesystem API and Fly.io Sprites.
- **Console** (`apps/console/`): Next.js static export under `/console` with login (including a password visibility toggle), public self-service registration (`/console/register/`, creating one user, one company, and the admin membership without auto-login and redirecting to `/console/login/?registered=1` with an Italian check-mail notice), email confirmation (`/console/verify-email/#verification_url=...`, capturing the fragment into private memory and scrubbing it from the address bar, validating the same-origin 60-minute signed `GET /api/v1/auth/email/verify/{id}/{hash}` target, calling that guest-capable endpoint without requiring an authenticated session or changing any existing authenticated identity, and rendering the actual API result in Italian with a login link and 10-second redirect on success; verification emails use custom English HTML and plain-text views with subject `Verify your email for Envai Teams`, and resend remains authenticated), invitation acceptance and registration (`/console/invitations/accept/#token`, capturing the fragment token in memory and scrubbing it from the address bar), dashboard, and logout over the existing Laravel cookie session. The console is authorized for the account session UI and, as an approved extension, for session-authenticated project management of agents, prompts and configuration, per-agent tool assignments, team composition, workspaces, files, skills, and `MEMORY.md`, plus a project-scoped read-only overview, an internal team test chat that obtains its own opaque one-hour project API key only after the user explicitly clicks Apri chat (held in private controller memory, never displayed, and never a human-session paid authorization; the manual start with an entered key remains an internal testing seam only), project creation by company admins or global super admins, project API key listing, creation through a centered settings dialog (30 days, 90 days, one year, never, or one hour) with one-time token display and copy, and revocation by authorized human sessions, a footer user menu linking to Account (`/console/account/`) and company settings (`/console/settings/company/`), company invitation listing, creation, resend, and revocation in `/console/settings/company/` for existing company admins and global super admins, and a separate primary `Fatturazione` navigation link to the existing `/console/settings/company/billing/` page (`/console/billing/` bookmark preserved; the onboarding, email verification confirmation, user menu, and company invitation UI is implemented and locally verified; custom mail rendering and local verification do not claim real external email delivery or production deployment). A further user-approved company users-management extension for `/console/settings/company/` (on branch `feature/user-company-projects`, superseding the earlier company member-editing UI exclusion without claiming implementation or runtime verification until verified) authorizes existing company admins and global super admins to view the company users table over `GET /api/v1/companies/{company_id}/members` (including the caller's own membership labelled as self), update member roles between `user` and `admin` only via `PUT /api/v1/companies/{company_id}/members/{user_id}`, and remove company memberships via `DELETE /api/v1/companies/{company_id}/members/{user_id}` (removing company membership and company project assignments, never deleting the user account, preserving the `409` last-admin protection, and revalidating access when the caller changes or removes their own membership when the backend permits), alongside a non-accepted invitations table via `GET /api/v1/companies/{company_id}/invitations?exclude_accepted=1` (excluding accepted invitations before pagination, hiding the invitations table when none exist while keeping invitation creation reachable, rendering errors as error states rather than empty states, and showing pagination independently for each table only when `last_page > 1`, with billing separate and existing invitation token and email boundaries intact). The user-approved implementation plan (phase 5) covers company credit, top-up, automatic top-up, and project and key spend cap screens, governed by the [company credit directive](apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md), which explicitly enumerates their financial rights. They are implemented and off by default; real activation is not claimed; code verification is in [docs/guides/billing.md](docs/guides/billing.md)). Apart from those financial operations, the console adds no roles, API rights, password reset UI, schema changes, automatic paid turns (opening a chat never sends a message; only an explicit Invia does), company CRUD, project-assignment UI, user account deletion, platform `super admin` management UI, company transfer, new `maxTokens`, or new storage versions; workspace knowledge always goes through Laravel HTTP project authorization, never raw fake-filesystem access from the browser. Workflow and limits live in [docs/contributing/console.md](docs/contributing/console.md); use the root `console-*` Make targets.
- **Shared contracts and edge**: `packages/contracts/` (`openapi.yaml`, `events.json`, `wiki.json`), `infra/edge/Caddyfile` (path routing), and root `compose.yaml` + `Makefile`.
- **Governance and specs**: Developer directives (`DRC-*`) live in `apps/control-plane/substrate/directives/` and client expectations (`EXP-*`) live in `apps/control-plane/substrate/expectations/` (execution traces live under `substrate/traces/` and `apps/control-plane/substrate/traces/`; there are no root `substrate/directives/` or `substrate/expectations/` folders). Ownership, tenancy, key, and attribution rules are governed by [Company and project tenancy directive](apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md), which prevails over any older user-owned statement. Always align with [.github/CONTRIBUTING.md](.github/CONTRIBUTING.md) and the relevant `DRC-*` and `EXP-*` files before planning or implementing changes, and verify current contracts against live source and `packages/contracts/` rather than older Italian design notes (`docs/envai-aaas-*.md`).
- **Product runtime prompts vs coding-agent instructions**: Runtime system prompts and built-in skills for product agents live in Go under `apps/execution-plane/internal/orchestrator/systemprompts.go` and `apps/execution-plane/internal/orchestrator/skills/`. The file `docs/envai-aaas-direttive.md` is historical product runtime background, not instructions for coding agents working on this repository.

## Core architecture and data constraints

Detailed architectural and operational rules live in [Company and project tenancy directive](apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md), [Control and execution plane directive](apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md), [Chat execution model directive](apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md), [Team orchestration directive](apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md), and [Auth and workspace isolation directive](apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md):

- **Single PostgreSQL and schema migrations**: Tables and columns are created or altered exclusively via incremental Laravel schema migrations in `apps/control-plane/database/migrations`. Test and demo data must use Laravel seeders (`db:seed`), never data migrations, and seeders creating known credentials must be a no-op outside local environments.
- **Database roles and pooling**: Laravel connects directly to `pgsql:5432`. The Go gateway connects through `pgbouncer:6432` with a restricted role, never runs migrations or DDL, and executes only scoped DML (`SELECT`, `INSERT`, `UPDATE`) on runtime tables plus a column-granted `UPDATE (title, updated_at)` on `chats` scoped to project, workspace, and chat.
- **Edge routing and canonical paths**: Streaming bytes never pass through PHP. Control-plane CRUD uses `/api/v1/*`, and execution-plane ATP v3 routes use `/api/v1/atp/v3/*` with header `X-Envai-Contract-Version: 3` ([docs/agent-team-protocol.md](docs/agent-team-protocol.md), [infra/edge/Caddyfile](infra/edge/Caddyfile)). Legacy `/v1` paths are rejected without aliases or redirects. Public root exceptions are `/.well-known/jwks.json` and `/.well-known/wiki-webhook-jwks.json`; internal health probes are Go `/health` and Laravel `/up`.
- **Knowledge, sandboxes, and persistence**: Runtime agents never run direct SQL. Workspace knowledge (`/wiki`, `/skills`, `/MEMORY.md`) flows through the internal HTTP fake-filesystem API (`internal/fakesystem`), and code execution uses ephemeral Fly.io Sprites (`internal/sprites`). The `completions` table stores turn metadata, usage, and cost only (no prompt, delta, or tool output content), while orchestrator conversation context is persisted separately for chat hydration and compaction. For Redis spooling, turn recovery, and migration ordering, follow [Control and execution plane directive](apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md) and [docs/execution-usage-recovery.md](docs/execution-usage-recovery.md).
- **Tenancy and ownership**: `company -> projects` own API keys, agents, teams, workspaces, chats (through workspaces), client tools, and media uploads and generations; users hold `user` or `admin` company memberships and a separate global super admin exists. Keys are project credentials, never users, never depend on their creator, and cannot manage keys. Each turn records its own project and key, and deletion keeps only content-free metadata and accounting after a bounded content cleanup.
- **Workspaces, chats, and agent bounds**: Workspaces own `/wiki`, `/skills`, and `/MEMORY.md` (current state only, no versioning, 12k cap on `MEMORY.md` prioritizing recent facts). Every chat requires an explicit `team_id` at creation with a foreign key to `teams`, no platform default fallback, and no per-turn team override ([Every chat is bound to a team expectation](apps/control-plane/substrate/expectations/orchestration/EXP-every-chat-is-bound-to-a-team.md)). Agent definitions never expose `MAX_TOKENS`; limits apply per turn.
- **Auth, subagents, and client tools**: Long-lived EdDSA JWT project API keys (`envai_sk_<ulid><jwt>`, subject the project) are verified by Go via cached JWKS and Redis `jti` denylist revocation (`kid` rotation). Subagents run as Go goroutines coordinated with `errgroup` and `context` cancellation, never OS subprocesses. Client tools (`kind: "client"`) are authorized per agent via `external_tools_enabled` against the project's registered tools without derived parent-child restriction ([Client tools directive](apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-client-tools.md), [docs/guides/client-tools.md](docs/guides/client-tools.md)).

## Commands and testing workflow

Use the root [Makefile](Makefile) for all container, build, Artisan, and test workflows; never use `vendor/bin/sail`. Prefer Podman over Docker when available and compatible by overriding `COMPOSE="podman compose"` and `DC="podman compose exec"` on the command line without altering socket paths or container privileges. See [docs/contributing/development.md](docs/contributing/development.md), [docs/contributing/testing.md](docs/contributing/testing.md), and `make help` for full options:

- **Stack lifecycle and Laravel tools**:

  ```bash
  make up
  make up-edge
  make down
  make artisan ARGS="migrate --help"
  make migrate
  make pint ARGS="--test"
  ```

- **Podman override** (when Podman is available and compatible):

  ```bash
  make COMPOSE="podman compose" DC="podman compose exec" ps
  ```

- **Go execution-plane tests** (`test-go` runs `go test ./...` inside `gateway-dev`; use `go` for package-scoped runs):

  ```bash
  make test-go ARGS="-race"
  make go ARGS="test -race -count=1 ./internal/gateway ./internal/orchestrator"
  ```

- **Laravel Pest tests and full suite** (`make test` runs `test-go`, `test-laravel`, and host `test-debug-ui` via `node --test debug-ui/*.test.mjs`):

  ```bash
  make DC="docker compose exec -e DB_DATABASE=testing" test-laravel ARGS="--filter=StoreTeamActionTest"
  make DC="docker compose exec -e DB_DATABASE=testing" test
  ```

- **Database safety for Pest**: `RefreshDatabase` resets the active connection. Always pass `-e DB_DATABASE=testing` and follow the preflight checks in [docs/contributing/testing.md](docs/contributing/testing.md) (dedicated `testing` database exists, `DB_URL` unset, no cached `bootstrap/cache/config.php`) before running Pest to avoid running `RefreshDatabase` against local application data.
- **Documentation-only changes**: Executable test runs and coverage are N/A; verify with static checks (`markdownlint`, link targets, and `git diff --check`).

## Development and git conventions

- **PHP (`apps/control-plane/`)**: Action-first endpoints with `digitalygo/laravel-action-request` (`lorisleiva/laravel-actions`), 1 Action = 1 endpoint = 1 YouTrack issue. Scaffold new endpoints exclusively with `make artisan ARGS="make:action-request {model} {name} {version=v1}"` and follow the mandatory workflow in [.github/CONTRIBUTING.md](.github/CONTRIBUTING.md).
- **Go (`apps/execution-plane/`)**: Idiomatic Go with `chi`, `nhooyr/websocket`, SSE via `http.Flusher`, `errgroup` for parallel delegation, and `context` for cancellation propagation.
- **Git**: Use Conventional Commits. Push directly to the resolved default branch only when the user explicitly authorizes it and all of the following are verified active: the current membership of the authenticated publishing account in the `repo-admin` team (repository permission alone is not sufficient), the applicable configured bypass, and the explicit user authorization; otherwise use a topic branch and pull request. Required gates and checks remain mandatory, sync with a clean fast-forward before work and refetch before publication, and never force-push or modify repository policies. Never assume any admin can bypass branch protection or permanently cache membership across sessions.
