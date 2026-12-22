# Edge-laravel trusted-proxy integration

This harness boots the real Caddy edge and Laravel control plane on a dedicated container network and proves that guest redirects and signed email verification URLs keep the canonical public origin behind `EDGE_TRUSTED_PROXIES`.

## Running

Run from the repository root:

```sh
make test-edge-laravel
```

The Make target runs `bash scripts/edge-laravel-integration/run.sh`. The runtime comes from `COMPOSE` (Docker or Podman Compose). The first run builds the Sail and edge images, so allow several minutes on a cold cache.

## What it proves

- A guest `GET /` through the edge returns `302` to `/console/`. The retired `/admin` and `/admin/login` paths return `404`.
- A real `VerifyEmail` mail generates a temporary signed verification URL on the canonical HTTPS origin. The signed path and query are submitted through the edge over PHP curl inside the control-plane container. The endpoint returns `200` with `data.email_verified` equal to `true`, and the verified timestamp is persisted in the disposable database.

## Isolation

- PostgreSQL and the control plane start first. The harness reads the control-plane container IP as the immediate requester and sets it as `EDGE_TRUSTED_PROXIES` on the edge before starting the edge from the current `Dockerfile.edge` and `infra/edge/Caddyfile`. No service publishes a host port.
- The application runs from a private isolated copy of `apps/control-plane` in a mode `0700` run directory. All host environment files (`.env*`) and any cached Laravel config are excluded from the copy. If the copy has no `vendor` directory, Composer installs into the copy only.
- The application key and database password are generated per run and passed only through Compose environment. The service clears `DB_URL` and uses the `testing` database. Mail uses the `array` transport and no email is sent. Before any migration, the harness fails closed unless no cached config is present, `DB_URL` is empty, and the resolved PDO `SELECT current_database(), current_user, inet_server_addr(), inet_server_port()` matches the ephemeral `pgsql` service (`testing`, `sail`, service address, `5432`) without any writes. The helper re-verifies the same resolved identity before writing fixtures.
- The signed URL is generated and submitted inside the helper process. It is never placed on a command line and never printed.
- Teardown runs `compose down -v` for the random per-run project and removes the run directory and the edge image.

## Limits

The harness does not exercise TLS termination, the console, gateway streaming, or multi-hop forwarding. It only proves the single trusted ingress hop required for the canonical redirect and signed URL validation.
