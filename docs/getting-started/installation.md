# Local installation

This guide sets up the Envai Teams server stack on a Linux or macOS workstation for local development and evaluation (`APP_ENV=local`). All PHP and Go processes build and run inside containers managed from the repository root, so you do not need PHP, Composer, Go, Node.js, or Bun installed on your host machine to run the stack and complete the starter tutorial.

If you are connecting to an Envai-hosted workspace or a cluster operated by someone else, skip this page and start at [Hosted getting started](hosted.md). Hosted API consumers never clone the repository, configure `.env`, or run `make` and `artisan` commands. If you are planning a multi-node or internet-facing server rollout, read [Self-hosted getting started](self-hosted.md) and [Production deployment](../self-hosting/deployment.md) first.

> [!warning]
> The local Compose configuration publishes PostgreSQL, PgBouncer, Redis, Mailpit, the Laravel control plane, the Go execution gateway, and the Caddy edge proxy on host ports using development credentials. Run this stack only on a trusted local machine, never expose its ports to untrusted networks, and never treat `compose.yaml` as a production deployment.

## Prerequisites

Install these tools on your host before cloning the repository:

- A container runtime with Compose support: either Podman with an external Compose provider (`podman compose` backed by `podman-compose` or Docker Compose v2) or Docker Engine with Docker Compose v2 (`docker compose`). Prefer Podman when it is available and compatible on your workstation, without replacing Docker daemon sockets or altering host security privileges. Confirm the Compose provider works by running `podman compose version` for Podman or `docker compose version` for Docker. Service-name DNS resolution across Compose networks also requires a working container DNS backend (such as `aardvark-dns` when Podman uses `netavark`), so make sure your host container packaging provides it before starting the stack.
- Bash, `git`, and GNU `make`.
- `curl` `7.76` or newer (`--fail-with-body` is used in the API walkthrough).
- `jq` for formatting JSON responses and constructing request payloads.
- Outbound HTTPS access and sufficient local disk space to pull container images, install Composer and Go dependencies, download CPU Python wheels and the Hugging Face `v1.5.0` model snapshot (`rizzoaiacademy/rizzo-pii-0.3B`) during the initial `pii` image build, and reach OpenRouter. Subsequent `pii` builds reuse cached container layers, and the `pii` container runs offline at runtime (`HF_HUB_OFFLINE=1`, `TRANSFORMERS_OFFLINE=1`) without downloading from Hugging Face.
- A local checkout of the companion `envai-pii` repository for building the `pii` (`envai-pii:local`) service, placed at `../envai-pii` (or at a custom path exported via `PII_BUILD_CONTEXT`) on the compatible `feature/teams-pii-integration` branch (`0fd115c`, PR 1) or a compatible merged revision.
- An OpenRouter API key (`OPENROUTER_API_KEY`) with available credits or access to a tool-capable model.

Verify your local tool versions in Bash:

```bash
git --version
make --version
curl --version
jq --version
```

## Clone the repository

Clone the repository and work from the monorepo root directory:

```bash
git clone https://github.com/digitalygo/envai-teams.git
cd envai-teams
```

`compose.yaml` also builds the internal `pii` service (`envai-pii:local`) from `${PII_BUILD_CONTEXT:-../envai-pii}`. Place the companion `envai-pii` checkout alongside `envai-teams` at `../envai-pii` on the compatible `feature/teams-pii-integration` branch (`0fd115c`, PR 1) or a compatible merged revision, or export `PII_BUILD_CONTEXT=/path/to/envai-pii` in your shell before running `make up` or `make up-edge`.

Run every lifecycle and operational command from the repository root through `make`. Do not run `vendor/bin/sail`.

## Choose your container command and host ports

The root `Makefile` defaults to `COMPOSE="docker compose"` and `DC="docker compose exec"`. To use Podman without editing tracked files, pass `COMPOSE="podman compose"` and `DC="podman compose exec"` on each `make` invocation. If you use Docker, omit both overrides and run the same `make` targets directly.

Podman requires the bind-mounted repository files, including `.env` with mode `600`, to be readable inside the containers. That depends on a compatible rootless UID and GID mapping (`WWWUSER` and `WWWGROUP` default to `id -u` and `id -g` in `Makefile`). If a container cannot read `.env` with mode `600`, fix the rootless UID and GID mapping in your container runtime rather than widening file permissions or switching to rootful containers.

By default, `compose.yaml` maps the control-plane HTTP container to host port `80` (`APP_PORT=80`), the Go execution gateway to `8081` (`GATEWAY_PORT=8081`), and the Caddy edge proxy to `8111` (`EDGE_PORT=8111`); the `pii` container listens only on `:5005` inside its dedicated internal Compose network and publishes no host port. Rootless Podman on Linux and many macOS setups reject binding privileged ports below `1024`. Export unprivileged overrides (and `PII_BUILD_CONTEXT` if your `envai-pii` checkout is not at `../envai-pii`) in your shell before running `make`. Compose interpolates these variables across every service that references them, and because they are runtime or build settings rather than secrets, keep them in your shell environment rather than `.env`:

```bash
export APP_PORT=8080
export APP_URL=http://localhost:8080
```

Keep those exports active in every new shell where you run `make` lifecycle commands (`install`, `up-edge`, `up`, `down`, or `ps`).

## Configure the root environment file

Envai Teams uses a single `.env` file at the repository root. `compose.yaml` interpolates variables from root `.env` for the Go gateway and bind-mounts the same file to `/var/www/html/.env` inside `control-plane`, `scheduler`, and `queue-worker`. Do not create a second `.env` file under `apps/control-plane/`.

Create `.env` from `.env.example` without overwriting an existing file, and restrict its permissions to your user account:

```bash
cp -n .env.example .env
chmod 600 .env
```

Open `.env` in your text editor and check these values before starting the stack:

- Local Compose supplies `APP_ENV=local` and keeps the local `laravel` database, file storage and Mailpit defaults. You do not need to copy these values into `.env`.
- Leave `APP_KEY=` empty on a fresh clone so `make ... install` generates it once. If your `.env` already has a non-empty `APP_KEY`, keep it unchanged so existing encrypted database values remain readable.
- Set `OPENROUTER_API_KEY` to your OpenRouter secret key.

Edit `OPENROUTER_API_KEY` directly in your text editor. Do not pass secret keys as shell command arguments or inline scripting snippets, which leak credentials into shell history and process listings.

### Minimal versus optional runtime settings

A minimal local text-agent evaluation requires a valid `OPENROUTER_API_KEY`, the companion `envai-pii` build context for `compose.yaml`, and the local Compose containers (`pgsql`, `redis`, `mailpit`, `pgbouncer`, `control-plane`, `scheduler`, `queue-worker`, `pii`, `gateway`, and `edge`). Keep `WIKI_ENABLED=false` and leave the optional subsystem credentials blank:

- `FAKESYSTEM_API_URL`: when empty, the Go gateway falls back to an isolated in-memory filesystem created per chat. That fallback is sufficient for text-only turns, but files written to `/wiki`, `/skills`, or `/MEMORY.md` exist only inside that single chat's resident memory, disappear on idle eviction or gateway restart, and are never shared across chats or visible to the control plane. `compose.yaml` does not start a remote fake-filesystem service.
- `WIKI_ENABLED`: local Compose defaults to `false`. Enable it once you have deployed a compatible remote fake-filesystem service, private S3 storage, and scoped Wiki service tokens.
- `SPRITES_TOKEN`: required only when subagents invoke the sandboxed `execute` tool on Fly.io Sprites.
- `EXECUTION_SIGNING_KEK`: required only to sign outgoing client-tool invocations. When empty, the gateway starts normally with client-tool signing disabled.
- `PII_API_TOKEN` and `PII_DICTIONARY_KEK`: `make up` and `make up-edge` always start the internal `pii` service (`envai-pii:local`) on a dedicated internal network with `gateway` (no Compose profile, no published host port, and no hard startup `depends_on` from `gateway` to `pii`) and set `PII_API_URL` on `gateway` to `${PII_API_URL:-http://pii:5005}`. When `PII_API_TOKEN` and `PII_DICTIONARY_KEK` are left blank in `.env`, `gateway` logs `PII anonymization opt-in disabled: invalid configuration` at startup and keeps opt-in anonymization disabled: default turns (`anonymize: false` or omitted) make zero calls to `pii`, while `anonymize: true` returns `503 pii_unavailable`. Nothing auto-generates PII secrets. To enable `anonymize: true` locally, set a non-empty `PII_API_TOKEN` (shared only by `gateway` and `pii`) and a base64-encoded 32-byte `PII_DICTIONARY_KEK` (read only by `gateway`) in `.env` and re-run `make ... up-edge`; see [Opt-in PII anonymization](../guides/pii-anonymization.md).
- `EXA_API_KEY` and media provider keys (such as `REPLICATE_API_TOKEN` or `OPENAI_API_KEY`): optional and unused in the starter tutorial.

See [Configuration reference](../reference/configuration.md) for the full list of environment variables and defaults.

### What local persistence stores

The control plane and execution plane share the `laravel` database inside `pgsql`. Only the Laravel control plane runs schema migrations; the Go gateway connects through `pgbouncer` on port `6432` and performs DML only. Turn journal rows and completion records store metadata without prompt or response text, while conversation context is persisted to `chat_contexts` on a best-effort, asynchronous basis, so a chat can usually rehydrate across restarts but full history is not guaranteed. See [Execution usage and turn recovery](../execution-usage-recovery.md) for durability details.

## Install dependencies and run migrations

Run the `install` target from the repository root. It builds and starts `pgsql`, `redis`, and `control-plane`, runs `composer install` inside the PHP container, generates `APP_KEY` if empty, and runs `php artisan migrate`:

```bash
make COMPOSE="podman compose" DC="podman compose exec" install
```

Docker users run `make install` without the `COMPOSE` and `DC` overrides. Do not run `db:seed` or `migrate:fresh` during setup.

## Start the full stack with the edge proxy

Start all services, including the Caddy edge router on host port `8111`:

```bash
make COMPOSE="podman compose" DC="podman compose exec" up-edge
```

Confirm all containers are running:

```bash
make COMPOSE="podman compose" DC="podman compose exec" ps
```

You should see `pgsql`, `redis`, `mailpit`, `pgbouncer`, `control-plane`, `scheduler`, `queue-worker`, `pii`, `gateway`, and `edge` in the running state.

## Verify health probes

Check the Caddy edge proxy, the Laravel control plane (through the edge proxy), the Go execution gateway, and the internal `pii` service (which has no published host port and is probed through `compose exec`):

```bash
curl --fail-with-body --silent --show-error http://localhost:8111/healthz && echo
curl --fail-with-body --silent --show-error http://localhost:8111/api/v1/up | jq -e '.data.status == "up"'
curl --fail-with-body --silent --show-error http://localhost:8081/health | jq -e '.status == "up"'
podman compose exec -T pii python -c "import urllib.request; print(urllib.request.urlopen('http://127.0.0.1:5005/health', timeout=4).read().decode())" | jq -e '.status == "ok" and .model_loaded == true'
```

The first command prints `OK`, and the three `jq -e` checks print `true` with exit status `0` (Docker users replace `podman compose` with `docker compose` on the `pii` probe).

During process initialization, the Go gateway configures the execution-usage Redis spool (`EXECUTION_USAGE_REDIS_PREFIX`, set to `envai:local:execution-usage` in `compose.yaml`) and executes a startup write-and-delete probe against Redis. If Redis is unreachable or the prefix is invalid, the gateway fails closed before listening on `:8081`. By contrast, PostgreSQL pool connections, JWKS key fetches, and OpenRouter requests run on demand when API requests arrive. Passing `/health` therefore confirms container liveness and Redis spool initialization, not PostgreSQL query permissions or `OPENROUTER_API_KEY` validity.

## Synchronize the OpenRouter model catalog

Populate the control-plane model catalog from your OpenRouter account so `GET /api/v1/models` can validate model selections when you create agents:

```bash
make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="models:sync-openrouter"
```

The command prints how many models were created, updated, or marked upstream-unavailable. If `models:sync-openrouter` fails, stop here: verify `OPENROUTER_API_KEY` in `.env`, re-run `make COMPOSE="podman compose" DC="podman compose exec" up-edge` so Compose recreates the containers with the updated environment, and repeat the sync command until it succeeds.

## Issue a local API key and export client variables

Project CRUD and execution endpoints accept a project bearer token (`Authorization: Bearer envai_sk_...`), and `POST /api/v1/api-keys` itself requires a verified human session with `X-Envai-Project-Id`. For local development (`APP_ENV=local`), bootstrap a test user, company (`Dev workspace`), project (`Dev project`), and 30-day Ed25519-signed project API key in one step with `dev:api-key`:

```bash
make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="dev:api-key"
```

`dev:api-key` creates a local user (`dev+<ulid>@example.com`), a company, and a project (`prj_<ulid>`), prints a metadata table (`user id`, `email`, `project id`, `password`, `api key id`, `key name`, and `expires_at`), and prints a sample `curl` command containing the one-time bearer token (`envai_sk_<ulid><jwt>`).

> [!warning]
> The `envai_sk_...` value printed by `dev:api-key` is a live credential displayed only once. Do not paste the command output into issues, commits, or shared terminal logs.

Running `dev:api-key` again without `--email` creates a brand-new user account, company, and project. Because agents, teams, workspaces, client tools, and chats are strictly scoped to their owning project (`project_id`), resources created under one project's key are not accessible to a different project's key (`404 Not Found` on route lookups or `422 Unprocessable Entity` on body references; see [Errors reference](../reference/errors.md)). To issue an additional key for the same local project later, pass `--email=<printed-email>` inside `ARGS`.

In non-local environments, `dev:api-key` is disabled; create a user and company via `POST /api/v1/auth/register`, verify the email address, sign in via `POST /api/v1/auth/login`, create a project via `POST /api/v1/companies/{company}/projects`, and mint keys via `POST /api/v1/api-keys` with `X-Envai-Project-Id` (see [Authentication reference](../reference/authentication.md) and [Production deployment](../self-hosting/deployment.md)).

Export `BASE_URL` (the full origin without `/api/v1`, matching `EDGE_PORT` if you changed it) and store your `envai_sk_...` token (without the `Bearer` word or quotes) in `ENVAI_API_KEY`:

```bash
export BASE_URL="http://localhost:8111"
read -r -s -p "Paste envai_sk_ token: " ENVAI_API_KEY && echo
export ENVAI_API_KEY
```

Confirm your client variables work against the synced catalog through the edge proxy:

```bash
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/models" \
  | jq -e '.object == "list" and (.data | length > 0)'
```

When that command prints `true`, your local server is ready for client API traffic.

## Stopping and managing the stack

To stop all containers while preserving your PostgreSQL data volume:

```bash
make COMPOSE="podman compose --profile edge" DC="podman compose exec" down
```

Passing `--profile edge` ensures the optional `edge` container is stopped alongside the default services. Docker users run `make COMPOSE="docker compose --profile edge" down`.

Avoid `make ... clean` and `make ... fresh` unless you intend to erase local data. `clean` runs `compose down -v`, which removes the volumes. `fresh` (alias `migrate-fresh`) runs `php artisan migrate:fresh --seed`, which drops and recreates every table but leaves the volume in place. Either way, all API keys, agents, teams, workspaces, and chats are lost.

If `scheduler` or `queue-worker` exited during the very first boot before `composer install` finished, do not run `make ... restart`, which stops the `edge` profile. Instead, restart the PHP containers directly with the `edge` profile enabled:

```bash
podman compose --profile edge restart control-plane scheduler queue-worker
```

Docker users replace `podman` with `docker` in that command. For additional startup, port, and permission diagnostics, see [Self-hosting troubleshooting](../self-hosting/troubleshooting.md).

## Next step

With `BASE_URL` and `ENVAI_API_KEY` exported in your shell, continue to [First agent team](first-agent-team.md) to create an orchestrator and subagent team, bind a chat, and stream your first turn over Agent Team Protocol v3.
