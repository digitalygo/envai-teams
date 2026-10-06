# Envai AaaS — agents as a service

Monorepo: **Laravel control plane** (`apps/control-plane/`, `docs/envai-aaas-*.md`) + **Go execution plane** (`apps/execution-plane/`, `infra/edge/`). Stream never through php. Single Postgres via PgBouncer, JWT long-lived with JWKS.

See `docs/envai-aaas-progetto.md` (product v0.7), `docs/envai-aaas-infra.md` (infra v1.0), `docs/envai-aaas-orchestrazione.md` (orchestrator→subagent), `docs/envai-aaas-direttive.md` (directives), `docs/agent-team-protocol.md` (ATP) and `docs/envai-api-sdk-foundation.md` (language-neutral SDK foundation). See `AGENTS.md` for contributor rules.

## Quick start

```bash
cp .env.example .env
make install   # pgsql+redis up, composer install, key:generate, migrate
make up        # control-plane :80, gateway :8081, pgbouncer :6432
make artisan ARGS="migrate --help"
make test
```

With edge proxy (single entrypoint :8080 -> path routing, stream bypasses php):

```bash
make up-edge
```

## Makefile (replaces sail)

| Command | What |
|---|---|
| `make up` / `make down` / `make restart` / `make ps` / `make logs` | lifecycle |
| `make artisan ARGS="migrate"` / `make php ARGS="--version"` | run inside control-plane |
| `make test` / `make pint` | pest + pint |
| `make composer ARGS="require ..."` / `make npm ARGS="install"` | inside control-plane |
| `make gateway` / `make gateway-logs` / `make go ARGS="version"` | Go gateway |

Former `vendor/bin/sail` is replaced by `make`. If you still have `sail` in `apps/control-plane/sail`, ignore it.

## Structure

```text
envai-teams/                       # monorepo root (this repo)
├── apps/control-plane/            # Laravel php 8.5 — control plane, owner of migrations
│   ├── app/Actions/v1/Image/      # image generation (7 providers already merged)
│   ├── docker/8.5/                # Sail php image
│   └── database/migrations/
├── apps/execution-plane/          # Go — gateway + team + fake filesystem + Sprites
│   ├── cmd/gateway/
│   └── internal/{gateway,orchestrator,subagent,fakesystem,sprites,completions}/
├── packages/contracts/            # shared OpenAPI + event types
├── packages/fake-filesystem/      # (Go module, digitalygo/fake-filesystem-for-agents)
├── infra/edge/Caddyfile           # path routing: /api/v1/* -> php, /api/v1/chat|completions -> Go
├── compose.yaml                   # root, all services + pgbouncer + edge
├── Makefile                       # replaces sail
└── docs/envai-aaas-*.md
```

## Services & ports (see compose.yaml)

| Service | Port |
|---|---|
| control-plane (Laravel) | `APP_PORT` 80 |
| gateway (Go) | `GATEWAY_PORT` 8081 |
| edge (Caddy, profile `edge`) | `EDGE_PORT` 8080 |
| pgsql (Postgres 18) | `FORWARD_DB_PORT` 5432 |
| pgbouncer (Go via :6432) | `FORWARD_PGBOUNCER_PORT` 6432 |
| redis | `FORWARD_REDIS_PORT` 6379 |
| mailpit | `1025` + `8025` |

## Laravel API app template (base)

Starter template for building Laravel APIs with an **action-first** architecture.

## What this template includes

- **Laravel 13** (PHP ^8.4, Sail runtime: PHP 8.5)
- PostgreSQL 18 (Alpine) + Redis (Alpine) + Mailpit — defined in `compose.yaml` (root, with pgbouncer + gateway + edge)
- Pest 4, Pint, Boost
- `digitalygo/laravel-action-request` for fast API endpoint scaffolding

## Useful commands (via Makefile, not sail)

```bash
make test --compact          # was vendor/bin/sail artisan test
make pint                    # was vendor/bin/sail bin pint --dirty
make up                      # was vendor/bin/sail up -d
make down                    # was vendor/bin/sail stop
make artisan ARGS="migrate"  # was vendor/bin/sail artisan migrate
```

## Reference structure

| Directory / file | Purpose |
|---|---|
| `apps/control-plane/app/Actions/` | Action-first API endpoints |
| `apps/control-plane/app/Http/Requests/` | Form Requests |
| `apps/control-plane/app/Http/Resources/` | API Resources |
| `apps/control-plane/tests/Feature/Http/Actions/` | Action feature tests |
| `apps/control-plane/routes/api.php` | Route-to-Action bindings |
| `packages/contracts/openapi.yaml` | Combined OpenAPI 3.1 contract for both planes |
| `packages/contracts/events.json` | ATP event envelope and payload schemas |
| `docs/agent-team-protocol.md` | ATP narrative specification |
| `docs/envai-api-sdk-foundation.md` | Language-neutral SDK implementation base |
| `compose.yaml` | Docker Compose at root |
| `apps/control-plane/docker/8.5/` | Sail PHP 8.5 runtime |

## Contributing

Before contributing, read:

- `.github/CONTRIBUTING.md`
- `AGENTS.md`

## License

Distributed under the MIT License.
