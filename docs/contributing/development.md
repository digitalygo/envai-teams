# Development workflow

This guide maps the daily contributor workflow across the Envai Teams monorepo: container commands, control-plane PHP development, execution-plane Go development, shared contracts, and documentation authoring.

Normative repository policies live in [AGENTS.md](../../AGENTS.md) and [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md). This page summarizes how those rules apply in practice against the current `Makefile` and `compose.yaml`.

## Monorepo layout and ownership boundaries

Envai Teams splits API management and real-time agent execution across two planes backed by a single PostgreSQL DBMS:

- `apps/control-plane/`: Laravel 13 on PHP 8.5. Owns all PostgreSQL migrations (`database/migrations/`), the Filament admin panel (`/admin`), model catalog synchronization, media and wiki lifecycle management, and action-first REST endpoints (`routes/api.php` and `app/Actions/v1/`).
- `apps/execution-plane/`: Go 1.26 (`cmd/gateway` and `internal/`). Serves Agent Team Protocol v3 (`/api/v1/atp/v3/*`), orchestrates primary agents and subagent goroutines, manages the Redis execution-usage spool and PostgreSQL turn journal, and runs the managed wiki worker. Also contains the isolated `/lab/v1` spike (`cmd/subagent-lab` and `internal/lab`).
- `packages/contracts/`: Canonical OpenAPI 3.1 specification (`openapi.yaml`, mirrored at `docs/openapi.yaml`), ATP v3 event JSON Schema (`events.json`), and public wiki metadata/webhook schema (`wiki.json`).
- `infra/edge/`: Caddy configuration (`Caddyfile`) and integration test script (`edge-integration-test.sh`) that route traffic by path so SSE streams never pass through PHP.

## Root `Makefile` and container workflow

Run all build, lifecycle, Artisan, Composer, Go, and test commands from the repository root through [Makefile](../../Makefile).

The active monorepo entrypoint is the root `Makefile` paired with [compose.yaml](../../compose.yaml), following the canonical contributor workflow in [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md). Never use `vendor/bin/sail`.

For initial local setup, port exports (`APP_PORT=8080` and `APP_URL=http://localhost:8080` on rootless setups), and `.env` preparation, follow [Local installation](../getting-started/installation.md).

### Podman and Docker invocation

`Makefile` defaults to `COMPOSE="docker compose"` and `DC="docker compose exec"`. As noted in [AGENTS.md](../../AGENTS.md), prefer Podman when it is available and compatible on your workstation by passing `COMPOSE` and `DC` overrides:

```bash
make COMPOSE="podman compose" DC="podman compose exec" ps
```

Docker users omit `COMPOSE` and `DC`. The `Makefile` automatically exports `WWWUSER` (`id -u`) and `WWWGROUP` (`id -g`) so files written inside bind-mounted containers (`apps/control-plane`, `apps/execution-plane`, `go.sum`, and test artifacts) remain owned by your host user rather than `root`.

## Control-plane (PHP / Laravel) development

### Action-first endpoint workflow

As defined in [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md) and [AGENTS.md](../../AGENTS.md), the control plane uses an action-first architecture (`lorisleiva/laravel-actions` and `digitalygo/laravel-action-request`) where routes in `apps/control-plane/routes/api.php` bind directly to Action classes without controllers, and each Action corresponds to a YouTrack issue.

Generate new Actions, versioned Form Requests, and Pest feature tests exclusively with the Artisan generator command via root `make` (creating those files by hand is prohibited by `.github/CONTRIBUTING.md`):

```bash
make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="make:action-request Workspace Archive v1"
```

That command scaffolds:

- `apps/control-plane/app/Actions/v1/Workspace/ArchiveWorkspaceAction.php` (with `handle(Collection $data, ...)` for domain logic and `asController(...)` for HTTP serialization)
- `apps/control-plane/app/Http/Requests/v1/Workspace/ArchiveWorkspaceRequest.php`
- `apps/control-plane/tests/Feature/Http/Actions/v1/Workspace/ArchiveWorkspaceActionTest.php`

After running the generator, register the route in `apps/control-plane/routes/api.php`, implement authorization and validation rules in the Form Request, return an API Resource from the Action, and expand the Pest feature test to cover the endpoint scenarios.

### Database migrations versus seeders

- **Schema migrations**: All PostgreSQL table and column changes belong in incremental Laravel migrations under `apps/control-plane/database/migrations/`. Run pending migrations with `make ... migrate`.
- **Seeders**: Per [AGENTS.md](../../AGENTS.md), test and demo data belong in Laravel seeder classes (`db:seed`), never in data migrations, and any seeder that creates known credentials acts as a no-op outside local environments.

### Code formatting with Pint

Format modified PHP files or verify formatting with Laravel Pint through `make`:

```bash
make COMPOSE="podman compose" DC="podman compose exec" pint
make COMPOSE="podman compose" DC="podman compose exec" pint ARGS="--test"
```

## Execution-plane (Go) development

The production `gateway` container image (`Dockerfile.execution-plane`) is a minimal Alpine image containing only `/usr/local/bin/gateway` and CA certificates. It has no Go compiler or development toolchain.

All local Go commands run through the reusable `gateway-dev` service defined in `compose.yaml`, which mounts `./apps/execution-plane` at `/src` and `./packages/contracts` at `/packages/contracts:ro` while caching modules and build artifacts in named volumes (`gateway-dev-gomod` and `gateway-dev-gocache`):

```bash
make COMPOSE="podman compose" go ARGS="version"
make COMPOSE="podman compose" go ARGS="vet ./..."
make COMPOSE="podman compose" go ARGS="build ./..."
```

When you modify Go code under `apps/execution-plane/` or change gateway runtime variables, rebuild and recreate the running `gateway` container without disturbing PostgreSQL:

```bash
make COMPOSE="podman compose" gateway
```

Follow the gateway logs with:

```bash
make COMPOSE="podman compose" gateway-logs
```

### Database and SQL rules in Go

- The Go gateway connects through PgBouncer (`pgbouncer:6432`) in transaction pool mode and never executes DDL or `DELETE` statements on the control-plane database.
- The authorized gateway write on `chats` documented in [AGENTS.md](../../AGENTS.md) is the column-level update of `title` and `updated_at`, scoped to the authenticated owner, workspace, and chat.
- Whenever a change in `apps/execution-plane/internal/` introduces queries against a new table, column, or `ON CONFLICT` / `FOR UPDATE` target, verify that the PostgreSQL runtime role grant list in [Production deployment](../self-hosting/deployment.md) and [Execution usage and turn recovery](../execution-usage-recovery.md) covers the required DML privileges.

## Contracts and configuration rules

- **Shared contracts**: When an API change affects routes, request payloads, response structures, or event schemas, keep `packages/contracts/openapi.yaml` (and `docs/openapi.yaml`), `packages/contracts/events.json`, and `packages/contracts/wiki.json` synchronized with the PHP and Go implementations.
- **Environment variables**: Per [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md), `compose.yaml` never uses `env_file`. Declare container environment variables explicitly in `compose.yaml`, keep non-secret defaults in versioned configuration, and reserve `.env` for secrets (see [Configuration reference](../reference/configuration.md)).
- **Code comments and file size**: Both [AGENTS.md](../../AGENTS.md) and [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md) enforce a no-comments policy in PHP and Go source files (relying on clear naming and small functions rather than inline comments) and contextual file-length discipline (typically 500 to 700 lines for production code).

## Documentation authoring

Public and operational documentation lives in `docs/` as standard CommonMark/GFM Markdown (with Obsidian callouts such as `> [!warning]` permitted):

- Start each file with a single level-1 heading (`#`) in sentence case, progress heading levels without skipping (`#`, `##`, `###`), and never use em dashes or title case.
- Tag every fenced code block with a language identifier (`bash`, `sql`, `json`, `text`) and use relative `.md` links between documentation pages.
- Documentation edits can be validated without starting containers, mutating databases, reading `.env` secrets, or making paid provider requests, which is the safer recipe.
- Check Markdown formatting and shell syntax locally with portable tools before committing:

```bash
markdownlint --disable MD013 -- docs/
git diff --check
```

## Git and pull request workflow

Follow the branching, Conventional Commits (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `ci:`, `chore:`), and pull request guidelines in [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md) and [AGENTS.md](../../AGENTS.md). Next, read [Testing guide](testing.md) to run the Go, Laravel, and integration test suites safely.
