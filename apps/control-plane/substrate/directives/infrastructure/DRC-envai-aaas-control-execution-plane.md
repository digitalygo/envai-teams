---
type: integration
priority: high
area: infrastructure
---

# Control and execution plane split in the monorepo

## Purpose and context

Envai AaaS must serve configuration and streaming through separate runtimes inside a single repository. The project started from the Laravel template in `apps/control-plane` and introduced a Go gateway in `apps/execution-plane`. Without an explicit split the stream would flow through php and the fake filesystem would be treated as a database view. This directive defines the mandatory monorepo layout, the root composition file, the edge path routing contract, the single Postgres model with PgBouncer, the fake filesystem as an http api contract, and the role boundary between Laravel as owner of migrations and Go as a limited reader.

## Actors and roles

- **Control plane**: Laravel application in `apps/control-plane` on php 8.5 with Sail image `apps/control-plane/docker/8.5`. It owns all migrations, configuration for agents, teams, workspaces, chats, wiki, skills, memory, api key lifecycle and the catalog exposed through `GET /api/v1/models`. It never handles streaming bytes.
- **Execution plane**: Go application in `apps/execution-plane` with module `github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane` on Go 1.26, `chi`, `jackc/pgx`, `nhooyr/websocket` and `golang.org/x/sync/errgroup`. Package `internal/gateway` owns the http edge, `internal/orchestrator` and `internal/subagent` own team execution, `internal/fakesystem` owns the fake filesystem api client, `internal/sprites` owns Fly.io Sprite execution, `internal/completions` owns completions metadata persistence.
- **Edge**: Caddy or Traefik or Fly proxy that terminates tls, applies rate limiting and routes by path. File `infra/edge/Caddyfile` is the source of truth for the routing contract.
- **Runtime maintainer**: owns `compose.yaml` at the repository root and the `Makefile` that replaces `sail`. The maintainer must keep the root composition valid with `docker compose config` and must expose `pgbouncer` for the Go gateway.

## Implementation requirements

### Monorepo layout B

- The repository root must be `envai-api` as the single monorepo. Laravel must live in `apps/control-plane/` with `app/`, `routes/`, `database/`, `config/`, `tests/`, `composer.json`, `package.json`, `vite.config.js`, `phpunit.xml`, `bootstrap/`, `public/`, `storage/`, `resources/`, `docker/` and `substrate/`. Go must live in `apps/execution-plane/` with `cmd/gateway/main.go` plus `internal/gateway`, `internal/orchestrator`, `internal/subagent`, `internal/fakesystem`, `internal/sprites` and `internal/completions`.
- Shared contracts must live in `packages/contracts/` for the OpenAPI 3.1 document and `events.json`. The optional local fake filesystem module must live in `packages/fake-filesystem/` when vendored. The edge contract must live in `infra/edge/Caddyfile`.
- Product documents `docs/envai-aaas-progetto.md`, `docs/envai-aaas-infra.md`, `docs/envai-aaas-orchestrazione.md` and `docs/envai-aaas-direttive.md` must remain at the repository root. No new Laravel base folder may be created without approval according to `AGENTS.md`.
- The root `.env.example` must remain a valid docker compose env file and the single source for local configuration; the Laravel control plane consumes the root `.env` through a container bind mount, so no per-app env file exists.

### Root composition

- `compose.yaml` must live at the repository root and must own all services: `pgsql` on Postgres 18, `redis`, `pgbouncer` on 6432 for Go, `control-plane` built from `apps/control-plane/docker/8.5`, `gateway` built from `apps/execution-plane`, `scheduler`, `queue-worker` and optional `edge` on Caddy through the `edge` profile. No separate compose file may be kept under `apps/control-plane`.
- The gateway must connect through `DATABASE_URL` on `pgbouncer:6432` with transaction pooling. Laravel must connect directly to `pgsql:5432`. `REDIS_URL` must be `redis://redis:6379/0` for both planes. `JWKS_URL` for Go must be `http://control-plane/.well-known/jwks.json`. `SUBAGENT_DEPTH` must default to `1`.
- The control plane volume must mount `./apps/control-plane:/var/www/html`. The gateway build context must be `./apps/execution-plane`.
- The build must be reproducible with `docker compose build` and valid with `docker compose config`.

### Edge path routing

- The Caddyfile contract must route `php` paths `/api/v1/api-keys*`, `/api/v1/agents*`, `/api/v1/teams*`, `/api/v1/workspaces*`, `/api/v1/models*`, `/api/v1/memory*`, `/api/v1/wiki*`, `/api/v1/skills*` and `/.well-known/jwks.json` to `control-plane:80`. It must route `go` paths `/api/v1/runs*`, including `GET /api/v1/runs/{run_id}/events` and the `/input`, `/cancel`, `/close`, `/tool-output`, `/approval`, `/steer`, `/restore` and `/fork` control endpoints plus `GET /api/v1/capabilities`, to `gateway:8081`. All other paths fall back to `control-plane:80`. The stream must never flow through php.
- The canonical public prefix is `/api/v1` for both planes. Legacy `/v1` paths are
  not supported aliases: the edge must not route them, must not redirect them,
  and must reject them with a standard not found or method not allowed error,
  in particular for `POST` and streaming requests.
- Go `/health` and the Laravel framework `/up` remain internal probes without the
  `/api/v1` prefix. Laravel public health stays `/api/v1/up` where documented.
- In local development the client may call `control-plane:80` and `gateway:8081` directly without the edge profile. The `make up-edge` profile must enable the single entrypoint on `EDGE_PORT` 8080.

### Makefile replacing sail

- `.agents/skills/action-request-development` behavior and sail commands must not be invoked through `vendor/bin/sail`. `Makefile` at the root must own lifecycle commands `up`, `up-edge`, `down`, `restart`, `ps`, `logs`, php commands `php`, `artisan`, `tinker`, `migrate`, `migrate-fresh` and `fresh`, test commands `test-laravel` and alias `test-php`, `test-go`, `test` and `test-all`, formatter `pint`, `composer` and `npm` wrappers, go commands `go`, `gateway` and `gateway-logs`, and build commands `build`, `rebuild` and `clean`.
- `make migrate` must map to `docker compose exec control-plane php artisan migrate` and `make migrate-fresh` plus `make fresh` must map to `migrate:fresh --seed`. `make test-go` must map to `go test ./...` inside the `gateway` container. `make test` and `make test-all` must run Go tests first and then Laravel pest tests and fail the aggregate when either plane fails.

### Postgres ownership and roles

- Laravel must remain the only owner of migrations through `apps/control-plane/database/migrations`. The Go gateway must never run migrations. The Go role must be limited to `SELECT` and `INSERT` plus `UPDATE` on the `completions` metadata table and on wiki, skills and memory through the fake filesystem api. All Go reads for `workspaces`, `chats`, `teams` and `agent_definitions` must be scoped to `workspace_id` and `chat_id` with PgBouncer handling the transaction pool.
- `chats.team_id` is currently a soft reference without a foreign key: the `teams` table and its constraint arrive with the team task. Go resolves the execution team from `chat.team_id` and falls back to the platform default team when it is null. Completion requests accept no per completion team override.

### Fake filesystem as api

- The library `digitalygo/fake-filesystem-for-agents` in Go must be exposed as an http api inside the gateway container. Agents must not execute sql directly against wiki, skills or memory tables. All file operations `read`, `write`, `list` and `stat` must flow through `internal/fakesystem` against the Postgres backing store.

### Sprite execution

- `internal/sprites` must allocate Fly.io Sprites on demand for `exec(code, language, timeout)`, materialize only the payload that needs execution, collect `stdout`, `stderr` and `exit_code`, and discard the instance after the call. Two consecutive `exec` calls can land on different instances with no file persistence.

## Inputs and outputs

### Input to the infrastructure layer

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| `COMPOSE_FILE` | string | Yes | Must be `compose.yaml` at the repository root |
| `control-plane build context` | string | Yes | `apps/control-plane/docker/8.5` |
| `gateway build context` | string | Yes | `apps/execution-plane` |
| `DATABASE_URL` for Go | string | Yes | `postgres://sail:secret@pgbouncer:6432/laravel?sslmode=disable` |
| `DIRECT_DATABASE_URL` | string | Yes | `postgres://sail:secret@pgsql:5432/laravel?sslmode=disable` |
| `REDIS_URL` | string | Yes | `redis://redis:6379/0` |
| `JWKS_URL` | string | Yes | `http://control-plane/.well-known/jwks.json` |
| `EDGE_PORT` | integer | No | Defaults to 8080 through the `edge` profile |

### Output from the infrastructure layer

| Output | Type | Nullable | Description |
| --- | --- | --- | --- |
| `compose.yaml` validated config | file | No | `docker compose config` succeeds at the root |
| `Makefile` help output | text | No | `make help` lists all lifecycle, php, test, go and build commands |
| routing contract | file | No | `infra/edge/Caddyfile` with the php and go path sets |
| monorepo layout | directory | No | `apps/control-plane` plus `apps/execution-plane` plus shared `packages/` plus root compose and makefile |

## Edge and failure cases

- **Compose file not at root**: fail the contribution check. A compose file under `apps/control-plane` alone does not satisfy this directive.
- **Gateway connecting directly to pgsql without pgbouncer**: rejected. Pooling through 6432 is mandatory for the Go plane.
- **Edge missing the run events stream**: `GET /api/v1/runs/{run_id}/events` must use the go target with server sent events headers, otherwise the multiplexed event stream breaks.
- **Running sail instead of make**: discouraged. The repository contract is makefile based. Legacy `apps/control-plane/sail` can remain on disk but must be ignored.
- **Go running migrations**: rejected. Only the control plane migrations may mutate the Postgres schema.

## Acceptance criteria

- [ ] The repository follows monorepo layout B with `apps/control-plane` owning Laravel and `apps/execution-plane` owning Go, with `compose.yaml` and `Makefile` at the root.
- [ ] `docker compose config` succeeds at the repository root and the two planes share a single Postgres plus Redis plus pgbouncer topology.
- [ ] `infra/edge/Caddyfile` routes the php and go path sets defined above and the stream never flows through php.
- [ ] The edge serves the canonical `/api/v1` path set only: legacy `/v1` paths
      are rejected without redirect for `POST` and streaming requests.
- [ ] `Makefile` exposes `migrate`, `migrate-fresh` and `fresh` and `test-laravel`, `test-php`, `test-go`, `test`, `test-all` with the mappings defined above.
- [ ] The fake filesystem is exposed as an http api through `internal/fakesystem`, not as a direct database view for agents.
- [ ] The Go plane never runs migrations and connects through `pgbouncer:6432` while the control plane connects through `pgsql:5432`.

## Constraints and non goals

- This directive does not define the Agent Team Protocol event envelope or the run endpoint contract. That is defined in `docs/agent-team-protocol.md` and the streaming interface directive.
- This directive does not define auth or workspace isolation. That is defined in the auth directive.
- This directive does not define team orchestration. That is defined in the team orchestration directive.

## Open questions

- Should `PgBouncer` be replaced by a managed pooler in production or kept as a container in the composition for local development only?
- Should the edge contract move from Caddy to Traefik or Fly proxy for production deployment?
