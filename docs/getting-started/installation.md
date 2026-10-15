# Local installation

This guide sets up the Envai Teams stack on a Linux or macOS workstation for local API development (`APP_ENV=local`). All PHP and Go processes build and run inside containers managed from the repository root, so you do not need PHP, Composer, Go, Node.js, or Bun installed on your host machine to complete the getting-started guides.

> [!warning]
> The local Compose configuration publishes PostgreSQL, PgBouncer, Redis, Mailpit, the Laravel control plane, the Go execution gateway, and the Caddy edge proxy on host ports using development credentials. Run this stack only on a trusted local machine, never expose its ports to untrusted networks, and never treat `compose.yaml` as a production deployment.

## Prerequisites

Install these tools on your host before cloning the repository:

- A container runtime with Compose support: either Podman with an external Compose provider (`podman compose` backed by `podman-compose` or Docker Compose v2) or Docker Engine with Docker Compose v2 (`docker compose`). Prefer Podman when it is available and compatible on your workstation, without replacing Docker daemon sockets or altering host security privileges. Confirm the Compose provider works: run `podman compose version` for Podman or `docker compose version` for Docker.
- Bash, `git`, and GNU `make`.
- `curl` `7.76` or newer (the tutorials use `--fail-with-body`).
- `jq` for building JSON payloads and extracting resource identifiers.
- Outbound HTTPS access to pull container images, install Composer and Go dependencies, and call OpenRouter.
- An OpenRouter API key (`OPENROUTER_API_KEY`) with credits or access to a tool-capable model.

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

Run every command from the repository root through `make`. Do not run `vendor/bin/sail`.

## Choose your container command and host ports

The root `Makefile` defaults to `COMPOSE="docker compose"` and `DC="docker compose exec"`. To use Podman without editing tracked files, pass `COMPOSE="podman compose"` and `DC="podman compose exec"` on each `make` invocation. If you use Docker, omit both overrides and run the same `make` targets directly.

Podman needs the bind-mounted repository files, including `.env`, to be readable inside the containers, which depends on a compatible rootless UID and GID mapping. If a container cannot read `.env` with mode `600`, use a runtime setup with compatible UID mapping. Do not loosen the file permissions or switch to rootful containers to work around it.

By default, `compose.yaml` maps the control-plane HTTP container to host port `80` (`APP_PORT=80`), the Go execution gateway to `8081` (`GATEWAY_PORT=8081`), and the Caddy edge proxy to `8111` (`EDGE_PORT=8111`). Rootless Podman on Linux and many macOS configurations reject binding privileged ports below `1024`. Export unprivileged overrides in your shell before running `make`. Compose interpolates these variables for every service that uses them, not only the gateway, and they are not secrets, so keep them out of `.env`:

```bash
export APP_PORT=8080
export APP_URL=http://localhost:8080
```

Keep those exports active in every shell where you run `make` lifecycle targets (`install`, `up-edge`, `up`, `down`, or `ps`). If you also change `EDGE_PORT`, set `BASE_URL` in [First agent team](first-agent-team.md) to match.

## Configure the root environment file

Envai Teams uses a single `.env` file at the repository root. `compose.yaml` interpolates root `.env` variables for the Go gateway and bind-mounts the same file into `/var/www/html/.env` inside `control-plane`, `scheduler`, and `queue-worker`. Do not create a second `.env` file under `apps/control-plane/`.

Create `.env` from `.env.example` without overwriting an existing file, and restrict its permissions to your user account:

```bash
cp -n .env.example .env
chmod 600 .env
```

Check these settings in `.env` before starting the containers:

- Leave `APP_ENV=local`. The local developer key command used in [First agent team](first-agent-team.md) refuses to run outside `local` and `testing` environments.
- Leave `APP_KEY=` empty on a fresh clone so `make ... install` generates it automatically. If you already have a non-empty `APP_KEY` in `.env`, keep it unchanged so existing encrypted database rows remain readable.
- Set `OPENROUTER_API_KEY` to your OpenRouter secret key.

Edit the `OPENROUTER_API_KEY` line in `.env` privately in your text editor. Do not put the key in shell commands, which expose it to shell history and process listings.

### Minimal versus optional runtime settings

The minimal demo needs a valid OpenRouter key and the full local stack running (`pgsql`, `redis`, `pgbouncer`, `control-plane`, and `gateway`). Keep `WIKI_ENABLED=false` and leave the optional service secrets empty.

- Workspace filesystem (`FAKESYSTEM_API_URL`): when empty, the gateway creates a separate in-memory filesystem for each chat. It is enough for text-only turns. Files written to `/wiki`, `/skills`, or `/MEMORY.md` exist only in that chat's gateway memory, are lost on eviction or gateway restart, and are not shared with other chats or the control plane. If you set `FAKESYSTEM_API_URL`, it must point to a separate compatible HTTP service; `compose.yaml` does not start one.
- Managed wiki (`WIKI_ENABLED`): defaults to `false`. Keep it `false` unless a remote workspace filesystem and wiki worker tokens are configured.
- Code execution (`SPRITES_TOKEN`): needed only when agents use the sandboxed `execute` tool.
- Client tool signing (`EXECUTION_SIGNING_KEK`): needed only for signed client tool requests. When empty, the gateway starts with client-tool signing disabled.
- Search and media provider keys (for example `EXA_API_KEY` and `REPLICATE_API_TOKEN`): optional and unused in the starter tutorial.

### What local persistence stores

Both services share the `laravel` database in the `pgsql` container. Only the control plane runs migrations; the gateway connects through `pgbouncer`. Completion records hold metadata, and conversation context is saved asynchronously so a restarted chat can rehydrate it. See [execution usage and recovery](../execution-usage-recovery.md) for the exact guarantees.

## Install dependencies and run migrations

Run the `install` target from the repository root. It builds and starts `pgsql`, `redis`, and `control-plane`, runs `composer install` inside the PHP container, generates `APP_KEY` if empty, and executes `php artisan migrate`:

```bash
make COMPOSE="podman compose" DC="podman compose exec" install
```

Docker users can run `make install` without the `COMPOSE` and `DC` variables. You do not need to run `db:seed` or `migrate:fresh` during installation.

## Start the full stack with the edge proxy

Start all services including the Caddy edge router on port `8111`:

```bash
make COMPOSE="podman compose" DC="podman compose exec" up-edge
```

Inspect the running containers:

```bash
make COMPOSE="podman compose" DC="podman compose exec" ps
```

You should see `pgsql`, `redis`, `mailpit`, `pgbouncer`, `control-plane`, `scheduler`, `queue-worker`, `gateway`, and `edge` running.

## Verify health probes

Check the Caddy edge proxy, the Laravel control plane (routed through the edge), and the Go execution gateway:

```bash
curl --fail-with-body --silent --show-error http://localhost:8111/healthz && echo
curl --fail-with-body --silent --show-error http://localhost:8111/api/v1/up | jq -e '.data.status == "up"'
curl --fail-with-body --silent --show-error http://localhost:8081/health | jq -e '.status == "up"'
```

The first command prints `OK`, and both `jq -e` assertions print `true` with exit code `0`.

These probes verify HTTP routing and container liveness only. The Go gateway initializes database, Redis, JWKS, and OpenRouter connections lazily when API traffic arrives, so passing `/health` does not verify that `OPENROUTER_API_KEY` is valid. You will validate OpenRouter connectivity by syncing the model catalog in the next guide.

## Stopping and managing the stack

To stop the containers while keeping your PostgreSQL volume intact:

```bash
make COMPOSE="podman compose --profile edge" DC="podman compose exec" down
```

The `--profile edge` override makes sure the optional `edge` container stops too. With Docker, run `make COMPOSE="docker compose --profile edge" down`.

Avoid `make ... clean` (`compose down -v`) and `make ... fresh` (`php artisan migrate:fresh --seed`) unless you intentionally want to destroy your local database and all created API keys, agents, teams, workspaces, and chats.

## Troubleshooting

- Port `80` bind error (`rootlessport cannot expose privileged port 80` or `address already in use`): export `APP_PORT=8080` and `APP_URL=http://localhost:8080` in your shell as described above, then re-run `make COMPOSE="podman compose" DC="podman compose exec" up-edge`.
- Changes to `.env` are not picked up by running containers: restarting a container does not re-evaluate `compose.yaml` environment interpolation. Re-run `make COMPOSE="podman compose" DC="podman compose exec" up-edge` so Compose recreates any container whose environment changed.
- `scheduler` or `queue-worker` exited during first boot before `vendor/autoload.php` existed: `make ... restart` runs `compose down` and `compose up -d` without `--profile edge`, which stops the `edge` proxy. Restart the PHP workers directly with the `edge` profile enabled instead:

  ```bash
  podman compose --profile edge restart control-plane scheduler queue-worker
  ```

  Docker users replace `podman` with `docker` in that command.

- Composer fails to fetch `digitalygo/laravel-action-request`: `apps/control-plane/composer.json` installs `digitalygo/laravel-action-request` (`dev-alpha`) from `https://github.com/digitalygo/laravel-action-request.git`. If `composer install` cannot clone that repository, check your outbound network and GitHub credentials for access to that VCS URL.

## Next step

Continue to [First agent team](first-agent-team.md) to issue a local API key, sync the OpenRouter model catalog, create an orchestrator and subagent team, and stream your first turn over ATP v3.
