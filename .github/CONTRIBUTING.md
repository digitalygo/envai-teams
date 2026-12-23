# Contributing

This document defines the canonical contributor workflow and engineering rules for the Envai Teams monorepo. Read it alongside [AGENTS.md](../AGENTS.md) and the relevant developer directives in [`apps/control-plane/substrate/directives/`](../apps/control-plane/substrate/directives/) and client expectations in [`apps/control-plane/substrate/expectations/`](../apps/control-plane/substrate/expectations/). For practical command recipes and subsystem guides, see the [Documentation index](../docs/index.md), [Local installation](../docs/getting-started/installation.md), [Development workflow](../docs/contributing/development.md), and [Testing guide](../docs/contributing/testing.md).

## Development setup and container workflow

Run all build, lifecycle, Artisan, Composer, Go, and test commands from the repository root through [Makefile](../Makefile) and [compose.yaml](../compose.yaml). Never use `vendor/bin/sail`, host `php artisan serve`, or legacy `docker-compose exec app` commands.

### Prerequisites and container runtime

- Install Podman with `podman compose` (preferred when available and compatible on your workstation) or Docker with `docker compose`.
- Install Node.js 22 or later on the host when running the debug UI tests, scenario consumer example or tests, or the combined `make test` target.
- You do not need PHP, Composer, Bun, or Go installed on the host for container-based API tutorials or normal container development; control-plane commands run inside `control-plane` and Go toolchain commands run inside `gateway-dev`.

Because `Makefile` defines `COMPOSE := docker compose` and `DC := docker compose exec` with `:=` (which ignores environment exports), pass `COMPOSE` and `DC` as command-line arguments on `make` when using Podman:

```bash
make COMPOSE="podman compose" DC="podman compose exec" ps
```

Docker users omit `COMPOSE` and `DC`. For first-time `.env` initialization, rootless port exports (`APP_PORT=8080` and `APP_URL=http://localhost:8080`), and starting the local stack (`make ... install`, `make ... up`, `make ... up-edge`), follow [Local installation](../docs/getting-started/installation.md). For daily PHP and Go container recipes, see [Development workflow](../docs/contributing/development.md).

### Environment configuration and secrets

- `.env` files must store **only secrets** (API keys, passwords, salts, tokens). Runtime settings such as `APP_URL`, `APP_DEBUG`, locales, log channels, service URLs, and toggles must live in versioned configuration or explicit `environment` entries in [compose.yaml](../compose.yaml).
- `compose.yaml` must **never** use `env_file`. Declare each variable explicitly under `environment` so contributors immediately see which secrets they must provide via `${VAR_NAME}` placeholders in their local `.env`.
- A single root `.env` is shared by Compose and bind-mounted into the Laravel control-plane containers.
- The tracked `.env.example` template retains some legacy non-secret entries; do not silently modify or clear `.env.example` unless your task explicitly scopes that file.
- Never commit, log, pass inline in shell command arguments, or print secrets or tokens in source code, documentation, test output, or git history.

### Database migrations and seeders

- A single PostgreSQL database serves the monorepo, and `apps/control-plane/database/migrations/` is the sole source of schema changes. Migrations must be incremental and schema-only; the Go execution plane and other services never run migrations or DDL.
- Test and demo data must live in Laravel seeder classes (`db:seed`), never in data migrations. Seeders that create known credentials must be a no-op outside `local` environments (`APP_ENV=local`).
- Never run or recommend `migrate:fresh` (`make fresh` / `make migrate-fresh`) or `db:seed` as part of normal or production startup.

## Quality baseline and code standards

### Delta tests and coverage

- Map every executable behavior change to at least one delta test and run those tests, plus any upstream suites they exercise, before finishing.
- All mapped delta tests must pass. Never weaken, skip, or delete a test to make a run green.
- Failures outside the delta do not block; report them as out-of-scope signals rather than fixing them inside an unrelated change.
- Keep line coverage between 80% and 100% on executable lines added or modified by the delta, and report the coverage result with the change. For control-plane endpoints (`Action`, `FormRequest`, and `Resource` classes), maintain at least 90% coverage per action suite, targeting 100%.
- For non-executable changes such as Markdown documentation, configuration files, or generated artifacts, mark executable tests and coverage N/A with a short justification.

### Contextual file length

- Treat file length as a contextual maintainability control judged together with cohesion and separability, not a numerical cap.
- Production code normally falls in the 500 to 700 line range. Cohesive tests may reasonably approach 1000 lines.
- Never thin tests, drop cases, or split cohesive fixtures or long inputs merely to reduce length.
- Split a file across multiple files only when navigation or maintainability is materially poor and a meaningful boundary by behavior or responsibility exists.

### No-comments policy

This repository enforces a strict no-comments policy across all source code, including PHP, Go, and JavaScript, with no exceptions:

- Never write code comments in any source file (no inline comments, no docblocks, and no `TODO`, `FIXME`, or `HACK` placeholders).
- Remove commented-out code, dead code, unused imports, and temporary debugging calls (`dd()`, `dump()`, `var_dump()`).
- Self-explanatory naming, strict types, and small focused functions explain the code. If code seems to need a comment, simplify it or split it into smaller units; document architectural decisions and protocols in Markdown under `docs/`.

### Code style and naming

- Follow PSR-1, PSR-12, and PSR-4 for PHP code, enforced with Laravel Pint via root `make`, and idiomatic package design for Go (`go vet ./...`). Do not change coding style or tooling configurations without prior discussion.
- Prioritize readability first and follow SOLID, DRY, KISS, and YAGNI.
- Use `PascalCase` for classes and enums, `camelCase` for methods and variables, `snake_case` for API payload fields, `slug-case` for endpoint paths, and `UPPER_SNAKE_CASE` for constants.
- Use `declare(strict_types=1);` and declare parameter, return, and property types in PHP.

Verify or apply PHP formatting through the root `Makefile`:

```bash
make COMPOSE="podman compose" DC="podman compose exec" pint ARGS="--test"
make COMPOSE="podman compose" DC="podman compose exec" pint
```

## Action-first API workflow

The Laravel control plane (`apps/control-plane/`) uses a strict action-first architecture powered by `digitalygo/laravel-action-request` (with `Lorisleiva\Actions\Concerns\AsAction`):

- **1 Action = 1 Endpoint**.
- API routes in `apps/control-plane/routes/api.php` bind directly to Action classes; never create controllers.
- Avoid N+1 queries by using eager loading and focused queries, use Form Requests for validation and policies/gates for authorization, and return API Resources (or resource-appropriate responses) for consistent JSON output.

### Route-to-action binding and action structure

Routes in `apps/control-plane/routes/api.php` reference Action classes directly:

```php
Route::prefix('v1')->group(function (): void {
    Route::get('teams', IndexTeamAction::class);
    Route::get('teams/{team}', GetTeamAction::class);
});
```

Every Action separates domain logic from HTTP transport:

- `handle()` contains the domain logic and receives validated input as an `Illuminate\Support\Collection` (never a `FormRequest`), plus any resolved models or dependencies.
- `asController()` serves as the HTTP entry point, accepts the versioned Form Request, passes `collect($request->validated())` to `handle()`, and returns an API Resource or resource-appropriate HTTP response.

The following existing Action (`apps/control-plane/app/Actions/v1/Workspace/UpdateWorkspaceAction.php`) illustrates the structure:

```php
<?php

declare(strict_types=1);

namespace App\Actions\v1\Workspace;

use App\Http\Requests\v1\Workspace\UpdateWorkspaceRequest;
use App\Http\Resources\v1\Workspace\WorkspaceResource;
use App\Models\Workspace;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateWorkspaceAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace): Workspace
    {
        $workspace->update($data->only(['name', 'metadata'])->all());

        return $workspace;
    }

    public function asController(UpdateWorkspaceRequest $request, Workspace $workspace): WorkspaceResource
    {
        return new WorkspaceResource($this->handle(collect($request->validated()), $workspace));
    }
}
```

### Exclusive scaffolding and mandatory endpoint steps

Generate new Actions, versioned Form Requests, and Pest feature tests exclusively with `make:action-request` via the root `Makefile`. **Manual creation of these files is strictly prohibited.**

```bash
make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="make:action-request Workspace Archive v1"
```

The command is illustrative: it generates an Action, a versioned Form Request, and a Pest feature test under the configured folders. Inspect the actual generator output for exact file names and paths, and see the [action-request-development skill](../.agents/skills/action-request-development/SKILL.md) for the configured `{Name}Action` pattern.

Every new control-plane endpoint must follow these steps in order:

1. Run `make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="make:action-request {Model} {Name} {version}"`.
2. Register the route in `apps/control-plane/routes/api.php` bound directly to the Action class.
3. Add authorization (via policies/gates) and validation rules in the generated Form Request.
4. Create or update the corresponding API Resource under `apps/control-plane/app/Http/Resources/`.
5. Implement `handle(Collection $data, ...)` and `asController(...)` in the Action (extracting a Service only when complex orchestration warrants it).
6. Expand the generated Pest feature test to cover all HTTP scenarios and edge cases, maintaining at least 90% coverage for the Action, Form Request, and Resource, targeting 100%.

## Shared contracts

`packages/contracts/` holds the canonical schemas and fixtures shared by both planes (see [Shared contracts overview](../packages/contracts/README.md)):

- Keep `packages/contracts/openapi.yaml`, `packages/contracts/events.json`, `packages/contracts/wiki.json`, and `packages/contracts/terminal-snapshot.json` synchronized with route and payload changes.
- Keep `docs/openapi.yaml` byte-identical to `packages/contracts/openapi.yaml`.
- Never modify `packages/contracts/events-v2.json`; it is a frozen historical ATP v2 schema verified by SHA-256. Current event contracts and examples (`packages/contracts/EXAMPLES.md`) target ATP v3 (`v: 3`).

## Testing and verification

See [Testing guide](../docs/contributing/testing.md) for full database preflight checks, scoped test commands, and real-PostgreSQL recovery suites.

### Laravel Pest tests

`RefreshDatabase` resets the target database, and `apps/control-plane/phpunit.xml` declares `DB_DATABASE=testing` without `force="true"`, so an inherited `DB_DATABASE=laravel` from the bind-mounted root `.env` can wipe your local `laravel` database. Pass `-e DB_DATABASE=testing` in `DC` for `test-laravel` and `test-php`:

```bash
make COMPOSE="podman compose" DC="podman compose exec -e DB_DATABASE=testing" test-laravel
```

Passing `-e DB_DATABASE=testing` is not by itself a complete guarantee. Before running destructive fixtures, confirm that the dedicated `testing` database exists in `pgsql`, that `db:show --database=pgsql` resolves to `testing`, and that neither an inherited `DB_URL` nor a cached `bootstrap/cache/config.php` overrides the connection target (follow the preflight commands in [Testing guide](../docs/contributing/testing.md)).

### Go execution-plane tests

`make test-go` runs `go test ./... $(ARGS)` inside `gateway-dev`, so `ARGS` adds flags across all packages:

```bash
make COMPOSE="podman compose" test-go ARGS="-race"
```

Because `test-go` fixes the package pattern to `./...`, run scoped package tests through the `go` target:

```bash
make COMPOSE="podman compose" go ARGS="test -race -count=1 ./internal/gateway ./internal/orchestrator"
```

### Combined, live-provider, and documentation checks

- Run `make COMPOSE="podman compose" DC="podman compose exec -e DB_DATABASE=testing" test` (or `test-all`) to execute `test-go`, `test-laravel`, and `test-debug-ui` (`node --test debug-ui/*.test.mjs` on the host, which requires host Node.js).
- Run live-provider suites (`test-go-live`, `test-go-live-m7`, `subagent-lab`, `subagent-lab-load`) only on explicit opt-in, forwarding secret keys by environment variable name only:
  - `test-go-live`, `subagent-lab`, and `subagent-lab-load` call the live OpenRouter API and honor the budget caps `LAB_LIVE_MAX_REQUESTS` and `LAB_LIVE_MAX_COST_USD`.
  - `test-go-live-m7` is a separate opt-in. It only forwards `ENVAI_VFS_TEST=1` and `ENVAI_SPRITES_TEST=1` and runs the `internal/fakesystem` and `internal/sprites` tests, which may create billable Fly.io Sprites or remote calls. The `LAB_*` caps do not apply to it, so run it only with deliberate authorization and provider-side budget controls.
  - `test-go-live-compile` compiles the tagged live suite without executing it, so it sends no provider requests, although dependency downloads may use the network.
- Validate documentation-only changes statically (Markdown linting, relative link checks, `bash -n` on shell snippets, and `git diff --check`) without database mutations or paid API calls.

## Git workflow and pull requests

### Branching and publication

- `main` tracks stable releases, `beta` is used for pre-release testing, `alpha` is used for active development, and `dev` is the development release channel used to test containers before promotion to `alpha`. Credentialed release workflows require a protected branch ref (`github.ref_protected == "true"`); `.github/workflows/release.yml` refuses to publish from an unprotected ref. The release channels are `main` (stable), `beta` (`vX.Y.Z-beta.N`), `alpha` (`vX.Y.Z-alpha.N`), and `dev` (`vX.Y.Z-dev.N`). Always resolve the repository's configured default branch dynamically rather than hardcoding `alpha` when publishing.
- Use topic branches (`feature/description`, `fix/description`, `refactor/description`, or `hotfix/description`) and open a pull request instead of committing directly to `main`, `beta`, `alpha`, or `dev`.
- Perform a clean fast-forward sync before starting work and refetch before publication. Never force-push, never modify repository branch or protection policies, and never skip required gates or checks.
- Pushing conventional commits directly to the resolved default branch is permitted only when the user explicitly authorizes it and all of the following are verified active: the authenticated publishing account's current membership in the `repo-admin` team (repository permission alone is not sufficient, and membership is never assumed from earlier sessions), the applicable configured bypass, and the explicit user authorization; otherwise, use a topic branch and pull request.

### Commit messages

Format commit messages according to Conventional Commits:

```text
<type>[optional scope]: <description>

[optional body]

[optional footer(s)]
```

Supported types: `feat:`, `fix:`, `docs:`, `style:`, `refactor:`, `perf:`, `test:`, `build:`, `ci:`, and `chore:`. Reference related issues in the footer (for example, `Closes #123`).

Reserve `docs:` strictly for documentation-only changes. In release automation, `docs:` commits are not release-eligible on their own, although normal CI workflows still run on the push or pull request and any commit range that also contains release-eligible commits will still cut a release. Never add CI skip markers to commits.

### Pull request process

- Before submitting a pull request, sync your branch cleanly with the target branch, run the mapped delta tests and `make ... pint ARGS="--test"`, remove any debug or dead code, and update shared contracts (`packages/contracts/` and `docs/openapi.yaml`) and documentation when behavior changes.
- In the pull request description, explain what changed and why, note any migration or contract considerations, and record the verification commands executed (or the N/A justification for non-executable changes).
- During review, keep feedback constructive and focused on code and behavior, respond to review comments before merge, and check [Documentation index](../docs/index.md), [Development workflow](../docs/contributing/development.md), and existing issues or pull requests when questions arise.
