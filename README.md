# Envai AaaS — agents as a service

Monorepo: **Laravel control plane** (`app/`, `docs/envai-aaas-*.md`) + **Go execution plane** (`apps/execution-plane/`, `infra/edge/`). Stream never through php. See `docs/envai-aaas-progetto.md` (product v0.7), `docs/envai-aaas-infra.md` (infra), `docs/envai-aaas-orchestrazione.md` (orchestrator→subagent), `AGENTS.md` (agent directives).

## Laravel API app template (base)

Starter template for building Laravel APIs with an **action-first** architecture,
Docker development via **Laravel Sail**, and testing with **Pest**.

## What this template includes

- **Laravel 13** (PHP ^8.4, Sail runtime: PHP 8.5)
- PostgreSQL 18 (Alpine) + Redis (Alpine) + Mailpit — defined in `compose.yaml`
- Pest 4 for automated testing
- Laravel Pint for code style
- Laravel Boost (MCP server for this application)
- `digitalygo/laravel-action-request` for fast API endpoint scaffolding

## Locked dependency versions

| Package | Locked version |
|---|---|
| laravel/framework | v13.6.0 |
| laravel/boost | v2.4.5 |
| laravel/pint | v1.27.1 |
| laravel/sail | v1.53.0 |
| pestphp/pest | v4.4.1 |
| lorisleiva/laravel-actions | v2.10.1 |

## Services & ports

| Service | Port(s) |
|---|---|
| App (laravel.test) | `80` |
| Vite dev server | `5173` |
| Reverb (WebSocket) | `8080` |
| PostgreSQL | `5432` |
| Redis | `6379` |
| Mailpit (SMTP + dashboard) | `1025`, `8025` |

Overrides available via `APP_PORT`, `VITE_PORT`, `FORWARD_DB_PORT`,
`FORWARD_REDIS_PORT`, `FORWARD_MAILPIT_PORT`,
`FORWARD_MAILPIT_DASHBOARD_PORT`, `FORWARD_REVERB_PORT` in `.env`.

## Prerequisites

- Docker + Docker Compose
- Composer 2
- Node.js / npm

## Quick start (recommended with Sail)

```bash
composer install
cp .env.example .env
vendor/bin/sail up -d
vendor/bin/sail artisan key:generate --no-interaction
vendor/bin/sail artisan migrate --no-interaction
vendor/bin/sail npm install
vendor/bin/sail npm run dev
```

The app/API will be available at `http://localhost`
(or the port configured in `APP_PORT`).

## Sample endpoint

This template ships with a health-check endpoint:

```bash
# GET /api/v1/up — returns app status, timestamp, env
curl http://localhost/api/v1/up
```

Implementation:

| Layer | Class |
|---|---|
| Route binding | `routes/api.php` → `App\Actions\v1\System\UpSystemAction` |
| Action | `app/Actions/v1/System/UpSystemAction.php` |
| Form Request | `app/Http/Requests/v1/System/UpSystemRequest.php` |
| API Resource | `app/Http/Resources/v1/System/HealthResource.php` |
| Test | `tests/Feature/Http/Actions/v1/System/UpSystemActionTest.php` |
| OpenAPI spec | `docs/openapi.yaml` |

## Endpoint workflow (action-first)

This template follows this flow:

1. Scaffold Action + Form Request + test via the dedicated command.
2. Register the API route directly to the Action class — **no controllers**.
3. Complete validation and authorization rules in the Form Request.
4. Implement business logic in `handle()` and HTTP entry in `asController()`.
5. Extend the generated Pest test for real-world scenarios.

Scaffolding command:

```bash
vendor/bin/sail artisan make:action-request {Model} {Name} {version=v1} --no-interaction
```

Example:

```bash
vendor/bin/sail artisan make:action-request User Index v1 --no-interaction
```

## Useful commands

```bash
# Tests
vendor/bin/sail artisan test --compact

# PHP lint/format
vendor/bin/sail bin pint --dirty --format agent

# Start Docker stack
vendor/bin/sail up -d

# Stop Docker stack
vendor/bin/sail stop
```

## Reference structure

| Directory / file | Purpose |
|---|---|
| `app/Actions/` | Action-first API endpoints |
| `app/Http/Requests/` | Form Requests (validation + authorization) |
| `app/Http/Resources/` | API Resources (JSON transformation) |
| `tests/Feature/Http/Actions/` | Action feature tests |
| `routes/api.php` | Route-to-Action bindings |
| `docs/openapi.yaml` | OpenAPI 3 specification |
| `compose.yaml` | Docker Compose services |
| `docker/8.5/` | Sail PHP 8.5 runtime |

## Contributing

Before contributing, read:

- `.github/CONTRIBUTING.md`
- `AGENTS.md`

## License

Distributed under the MIT License.
