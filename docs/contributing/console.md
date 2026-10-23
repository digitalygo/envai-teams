# Console foundation

This guide covers `apps/console/`, the Next.js console: what it is allowed to do, how it reaches the API, and which root `make` targets build, test, and package it.

Normative rules live in [AGENTS.md](../../AGENTS.md), [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md), and the [Company and project tenancy directive](../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md). For general container conventions, see [Development workflow](development.md).

## Scope

The console extends the original account interface with the project management screens described in the [console design research](../../substrate/traces/research/2026-10-22-console-design-competitors.md). The implemented scope below has been verified locally with both browser tests and the real Laravel and fake-filesystem services.

Implemented foundation:

- Login with email and password.
- An authenticated account dashboard for the signed-in user.
- Logout.

Implemented project management:

- Session-authenticated management of agents, prompts and JSON configuration, per-agent tool assignments, team composition, workspaces, text files, skills, and `MEMORY.md`.
- A project-scoped read-only overview.
- Project API key listing, creation with a token shown once, and confirmed revocation by human sessions that already have project access, including assigned company users.
- Project creation by company admins or global super admins through the existing Laravel endpoint. The form requires a name and accepts an optional description; creation selects the new project without creating default resources.

Boundaries of the extension:

- It reuses existing Laravel endpoints and the unchanged permission matrix. It adds no roles, API rights, backend endpoints, or contracts.
- Skills, wiki, and memory are workspace-scoped. The browser never calls the fake filesystem directly; every file operation goes through Laravel HTTP endpoints with project authorization.
- Protected managed wiki namespaces and in-use tombstones keep their current behavior.
- No paid turns start automatically. Human sessions and project keys stay separate principals, and the UI never picks up a key on its own.
- No company transfer, no new `maxTokens`, and no new storage versions.
- Visual references (such as the research proposal) guide form and style only. Do not copy OpenRouter or other competitor assets.

Not authorized and not claimed as implemented:

- Management screens for companies, members, and invitations.
- Signup, invitation, email verification, or password reset pages. Sign in with an account that already exists.
- OAuth, SSO, MFA, or any new principal.

The historical tenancy delivery statement of "no new frontend" stays true for that delivery. The [tenancy directive](../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md) records this extension as the current scope.

`/admin` stays reachable only by super admins through Laravel. The console never replaces it. The full permission matrix and the separation between human sessions and project API keys are unchanged.

## What exists

The project overview shows observed costs for today in UTC, invocation and recorded-turn counts, resource counts, and recent metadata events. Account details remain on the Account page. Company and project selectors preserve scope in URL query parameters. Authorized admins can open Nuovo progetto below the project selector or from the no-projects empty state; the creation page needs a company but no existing project. Failed submissions preserve the draft, and navigation is guarded while dirty or pending. Other accounts do not receive a creation action; Laravel remains authoritative for every request. An explicit unavailable scope shows an error instead of silently selecting another project. Agent and team editors support create, edit, and confirmed deletion. Workspace screens support create/edit and file browsing, text editing, confirmed deletion, skills under `/skills/<name>/SKILL.md`, and `/MEMORY.md`. The tool editor assigns agent tool names; it does not register project client tools. File operations use Laravel, never the raw fake-filesystem API.

## Architecture

| Aspect | Behavior |
| --- | --- |
| Framework | Next.js App Router with `output: 'export'` (static files only) |
| Base path | `/console`, with `trailingSlash: true` |
| Pages | `/console/` (redirect), `/console/login/`, `/console/dashboard/`, `/console/account/`, `/console/agents/`, `/console/team/`, `/console/workspace/`, `/console/projects/new/`, `/console/api-keys/` |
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

No bearer API key is used to manage keys or authenticate the console. Human sessions and project keys stay separate principals. The Chiavi API section uses the existing project-scoped Laravel session endpoints and fixed `completions:write` scope. Expiry choices are 30 days, 90 days, one year, or never. The creation token is kept only in local ephemeral UI state and is not put in query or mutation cache, storage, URLs, or logs; dismissing it or leaving its scope removes it. Copying over HTTP may require manual selection because the clipboard API needs a secure context. Revocation requires a working Laravel Redis denylist connection, independently of `CACHE_STORE`.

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
