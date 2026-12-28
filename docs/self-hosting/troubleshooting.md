# Self-hosting troubleshooting

This guide helps operators and contributors diagnose startup, database, Redis spool, authentication, model catalog, and runtime errors in local Compose and self-hosted deployments.

For HTTP status codes and error payload shapes returned to API clients, see [Errors reference](../reference/errors.md).

## Local Compose and container startup

### Privileged port `80` bind failure on rootless Podman or macOS

- **Symptom**: `make ... install` or `make ... up-edge` fails with `rootlessport cannot expose privileged port 80` or `bind: address already in use`.
- **Cause**: `compose.yaml` defaults `APP_PORT` to host port `80`. Rootless container runtimes reject ports below `1024`, or another local web server is already bound to port `80`.
- **Fix**: Export an unprivileged port and matching URL in your shell before running `make`:

  ```bash
  export APP_PORT=8080
  export APP_URL=http://localhost:8080
  make COMPOSE="podman compose" DC="podman compose exec" up-edge
  ```

  Keep those exports in every shell where you run `make` lifecycle commands.

### Permission denied reading `/var/www/html/.env` inside containers

- **Symptom**: `control-plane`, `scheduler`, or `queue-worker` fails to read `.env` after you set `chmod 600 .env`.
- **Cause**: Rootless Podman user namespace mapping does not map the container runtime UID (`WWWUSER` / `WWWGROUP`) to your host UID.
- **Fix**: Configure a compatible rootless UID and GID mapping (`subuid` / `subgid` or Podman userns settings) and ensure `WWWUSER` and `WWWGROUP` match `id -u` and `id -g`. Never widen `.env` permissions (`chmod 644` or `chmod 666`) and never switch to rootful containers to work around the mapping.

### Changes to `.env` or shell exports do not take effect

- **Symptom**: You updated `OPENROUTER_API_KEY` in `.env` or exported a new port/runtime variable, restarted a container, and the process still uses the old value.
- **Cause**: `compose restart` restarts the existing container process without re-evaluating `compose.yaml` environment interpolation.
- **Fix**: Re-run `up-edge` (or `make ... gateway` if you only changed a gateway variable) so Compose recreates the affected containers:

  ```bash
  make COMPOSE="podman compose" DC="podman compose exec" up-edge
  ```

### `scheduler` or `queue-worker` exited during first boot

- **Symptom**: Right after `make ... install` and `up-edge`, `make ... ps` shows `scheduler` or `queue-worker` exited because `vendor/autoload.php` was not present when they first started.
- **Cause**: The worker containers booted before `composer install` completed in `control-plane`. Running `make ... restart` runs `compose down` and `compose up -d` without `--profile edge`, which stops the `edge` container.
- **Fix**: Restart the PHP services directly with the `edge` profile enabled:

  ```bash
  podman compose --profile edge restart control-plane scheduler queue-worker
  ```

  Docker users replace `podman` with `docker`.

### Composer fails to fetch `digitalygo/laravel-action-request`

- **Symptom**: `composer install` fails while cloning `https://github.com/digitalygo/laravel-action-request.git`.
- **Cause**: `apps/control-plane/composer.json` pulls `digitalygo/laravel-action-request` (`dev-alpha`) from GitHub over HTTPS.
- **Fix**: Verify outbound HTTPS access and GitHub credentials on your host and inside the container network.

## Gateway startup and execution-usage Redis spool

### Gateway exits immediately with `usage: Redis options and deployment spool prefix required` or probe error

- **Symptom**: The `gateway` container exits at startup with `gateway init: usage: Redis options and deployment spool prefix required` or a Redis timeout/connection error.
- **Cause**: During `gateway.NewRouter`, `wireWiki` initializes `usage.NewSpool` (even when `WIKI_ENABLED=false`), validates `EXECUTION_USAGE_REDIS_PREFIX` against `^[A-Za-z0-9][A-Za-z0-9:_-]{0,127}$`, and executes a 1-second write-and-delete probe (`probe_<id>`) against Redis.
- **Fix**:
  1. Ensure `EXECUTION_USAGE_REDIS_PREFIX` is set to a valid non-empty prefix (1 to 128 characters, starting with an ASCII letter or digit, identical across all gateway replicas in the deployment).
  2. Verify `REDIS_URL` (or `REDIS_ADDR`) points to the shared nonpersistent Redis instance and that Redis is reachable within the 1-second dial/read/write timeout.
  3. Confirm Redis has `maxmemory-policy noeviction` and sufficient free memory to accept writes.

### Gateway logs report `execution spool backlog unavailable`, `usage recovery pending`, or `turn recovery pending`

- **Symptom**: Gateway logs repeatedly print `execution spool backlog unavailable`, `usage recovery pending`, or `turn recovery pending`, or new turn requests fail admission even though PostgreSQL is up.
- **Cause**: The execution gateway requires both Redis spool availability and PostgreSQL DML access to admit new paid turns and reconcile completed provider observations.
- **Fix**:
  1. Check the 30-second summary log line: `execution spool backlog invocations=N turns=N quarantined=N`.
  2. Inspect Redis connectivity and memory pressure (`INFO memory`, `INFO persistence`). Confirm no RDB or AOF persistence was enabled and memory has not hit `maxmemory`.
  3. To verify spool counts independently in Redis without touching other namespaces, run `HLEN` on `{<prefix>}:invocation:records`, `{<prefix>}:turn:records`, and `{<prefix>}:quarantine`, and compare `ZCARD` on `{<prefix>}:invocation:replay` and `{<prefix>}:turn:replay`.
  4. Never run `FLUSHDB`, `FLUSHALL`, or `CONFIG` against the shared Redis instance, and never inspect, expire, or delete keys under `envai:media:key:*`.

### Quarantined spool records (`quarantined > 0`) or `pending` usage costs after a Redis outage

- **Symptom**: The gateway backlog log shows `quarantined > 0`, or `GET /api/v1/workspaces/{id}/chats/{chat_id}/completions` / wiki operation status shows `usage_cost.status = "pending"` with `totals: null`.
- **Cause**:
  - Malformed, identity-mismatched, or conflicting spool entries are moved atomically to `{<prefix>}:quarantine` under a unique field name without a TTL and excluded from replay.
  - If Redis restarted or lost keys after an AI provider call returned but before the observation was committed to PostgreSQL, the pre-committed invocation intent in PostgreSQL remains `pending` with `null` totals (never fabricated as zero), and an expired turn without surviving Redis evidence recovers to an interrupted/failed terminal once Redis is reachable again.
- **Fix**: Inspect the quarantined entry under `{<prefix>}:quarantine` alongside the corresponding PostgreSQL rows in `execution_turn_journal`, `ai_usage_scopes`, and `ai_invocations` before removing any quarantined field manually. Never re-run a paid provider request to repair accounting metadata. See [Execution usage and turn recovery](../execution-usage-recovery.md) for the full recovery state machine.

## PostgreSQL permissions and migration ordering

### `permission denied for table ...` or `permission denied for schema public` in gateway logs

- **Symptom**: Turn admission, title generation, event tracing, or recovery fails with a PostgreSQL `42501` (`permission denied`) error on the gateway.
- **Cause**: The Go runtime role lacks a required table, column, or schema grant, or application replicas started before Laravel migrations and grant statements completed.
- **Fix**: Check which object failed and apply the exact least-privilege grant on the control-plane database (see [Production deployment](deployment.md) and [docs/envai-aaas-postgres-redis-deployment.md](../envai-aaas-postgres-redis-deployment.md)):
  - `permission denied for schema public`: run `GRANT USAGE ON SCHEMA public TO <runtime_role>;` (never grant `CREATE`).
  - `permission denied for table chats` during title update: apply the column-level grant `GRANT UPDATE (title, updated_at) ON TABLE public.chats TO <runtime_role>;`. Never grant whole-table `UPDATE` on `chats`.
  - `permission denied for table chat_events` or `completions` on the first turn: `INSERT ... ON CONFLICT` requires `GRANT SELECT (chat_id, seq) ON chat_events` and `GRANT SELECT ON completions`.
  - `permission denied` on `execution_turn_journal`, `ai_invocations`, `ai_usage_scopes`, `usage_cost_observations`, or `wiki_*`: apply the usage-recovery and managed-wiki grants from [Production deployment](deployment.md).

### Gateway attempts to query tables that do not exist yet

- **Symptom**: Gateway logs report `relation "..." does not exist` during boot or turn execution.
- **Cause**: Gateway replicas were started before the control-plane one-shot migration (`CONTAINER_ROLE=migrate`) completed, or `DATABASE_URL` points to the wrong database (such as the fake-filesystem database) or lacks `search_path=public`.
- **Fix**: Stop application replicas, run the control-plane migrations to completion, apply the Go runtime role grants, verify `DATABASE_URL` and `search_path`, and restart the gateway.

### Stale Redis keys reappear after a Redis container restart

- **Symptom**: Revoked or expired keys reappear in Redis after the Redis container restarts.
- **Cause**: Even when Redis runs with `--save "" --appendonly no`, Redis still loads an existing `dump.rdb` at startup if a persistent volume or host directory containing an old dump file is mounted into the container's data directory.
- **Fix**: Remove the Redis volume mount in accordance with [docs/envai-aaas-postgres-redis-deployment.md](../envai-aaas-postgres-redis-deployment.md). Before deleting any existing `dump.rdb` on a live environment, assess whether active media generations rely on unwrap keys stored in it (removing live unwrap keys makes those active media objects permanently unreadable in fail-closed mode).

## Authentication, API keys, and ownership isolation

### `dev:api-key` fails with `This command can only run in the local or testing environment.`

- **Symptom**: Running `php artisan dev:api-key` returns exit code `1` with an environment error.
- **Cause**: `DevApiKey` is restricted to `APP_ENV=local` and `APP_ENV=testing`.
- **Fix**: In non-local environments, register a user and company via `POST /api/v1/auth/register` (with CSRF from `GET /api/v1/auth/csrf`), verify the email address, sign in via `POST /api/v1/auth/login`, create a project via `POST /api/v1/companies/{company}/projects`, and create your project API key via `POST /api/v1/api-keys` with `X-Envai-Project-Id` (see [Authentication reference](../reference/authentication.md) and [Production deployment](deployment.md)).

### Created agents, teams, workspaces, or chats are not accessible

- **Symptom**: Resources you created earlier return `404 Not Found` (`not_found`) on route lookups or `422 Unprocessable Entity` when referenced by ID in a request body.
- **Cause**: Running `php artisan dev:api-key` a second time without `--email` created a new user account, company, and project (`prj_<ulid>`). Every resource is scoped to its owning project (`project_id`), so a key belonging to a second project cannot read or bind resources owned by the first project.
- **Fix**: Use the original `ENVAI_API_KEY`, or issue a new key for the original local user's project by passing `--email=<original-user-email>` to `dev:api-key`.

### `503 Service Unavailable` (`unavailable`) on authenticated gateway endpoints

- **Symptom**: Requests to `/api/v1/atp/v3/*` return `503` with `{"error":{"type":"unavailable",...}}`.
- **Cause**: The Go auth middleware could not reach `JWKS_URL` (`http://control-plane/.well-known/jwks.json`), or could not check revocation in both Redis and PostgreSQL. A Redis failure alone does not produce `503`: the gateway falls back to the PostgreSQL `api_keys` row.
- **Fix**: Confirm `control-plane`, `redis`, `pgbouncer`, and `pgsql` are healthy and reachable from the `gateway` container network, and test `GET /.well-known/jwks.json` on the control plane.

### Revoked API key is still accepted

- **Symptom**: `DELETE /api/v1/api-keys/{id}` succeeded, but the gateway still accepts the token.
- **Cause**: The gateway caches only positive (revoked) verdicts, so a cached entry can only deny a token. A token that is not cached as revoked is checked against the Redis denylist and then against the PostgreSQL `api_keys` row, and a revoked row is rejected. There is no documented grace period. Unexpected acceptance therefore points to a mismatch: the token belongs to a different key or `jti` than the one you revoked, `control-plane` and `gateway` use different PostgreSQL databases, or a mixed deployment sends requests to an origin that serves an older gateway.
- **Fix**: Confirm the token's key ID matches the revoked key, that both planes read the same database (and the same `REDIS_URL`, `REDIS_DB`, and `DENY_LIST_KEY`), and that every gateway replica behind the origin runs the same release. Keep `CONTAINER_ROLE=scheduler` running `api-keys:sync-deny-list` every minute to repopulate the Redis denylist.

## Model catalog, contract negotiation, and turn execution

### `426 Upgrade Required` (`contract_upgrade_required`)

- **Symptom**: Requests to execution-plane or wiki endpoints fail with HTTP `426`.
- **Cause**: The request omitted `X-Envai-Contract-Version: 3`, sent a different contract version, or targeted a legacy `/api/v1/chats/{chat_id}/*` mutation route instead of `/api/v1/atp/v3/chats/{chat_id}/*`. (Requests to `/v1/*` without `/api` return `404 Not Found` at the edge proxy.)
- **Fix**: Send `X-Envai-Contract-Version: 3` on every request and use `/api/v1/atp/v3/*` for ATP routes.

### `422 Unprocessable Entity` (`The selected model is not available in the catalog.`)

- **Symptom**: Creating or updating an agent definition fails validation on the `model` field with `The selected model is not available in the catalog.`
- **Cause**: The model catalog in PostgreSQL is empty or out of date, or the requested model ID is marked upstream-unavailable or past its sunset date. Deprecated models remain selectable until they sunset.
- **Fix**: Run `make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="models:sync-openrouter"` (or `php artisan models:sync-openrouter` inside the control-plane container), then query `GET /api/v1/models` and pick an available entry with `"type": "llm"`, preferably with `"deprecated": false`.

### SSE stream emits `turn.failed`

- **Symptom**: `POST /api/v1/atp/v3/chats/{chat_id}/messages` returns `202 Accepted`, but the SSE stream ends with `turn.failed`.
- **Cause**: The turn failed during execution. The public `.data.message` field is fixed (`turn failed`), while `.data.code` identifies the failure category (such as `model_resolution_failed`, `team_resolution_failed`, `provider_error`, or `title_update_failed`). A failed title-generation provider request does not fail the turn because the gateway uses a fallback title, but a database failure while loading or persisting the title does.
- **Fix**:
  1. Read `.data.code` from the `turn.failed` event payload.
  2. Inspect the gateway logs (`make ... gateway-logs` locally) for the underlying error without pasting credentials into shared channels.
  3. Remember that every OpenRouter request enforces the shared 37-provider `provider.only` allowlist in `apps/execution-plane/internal/openrouter/policy.go` (which includes canonical `scaledown` alongside the original 36 trusted providers, while `scaledown/summarize` uses its narrower `provider.only: ["scaledown"]`, `allow_fallbacks: false` summary policy). If a model in `GET /api/v1/models` is served only by providers outside that allowlist, OpenRouter rejects the request with a provider routing error; select a model backed by an allowed provider.

## Workspace filesystem, media encryption, and managed wiki

### Workspace files (`/wiki`, `/skills`, `/MEMORY.md`) vanish between chats or after restart

- **Symptom**: Files written by an agent in one chat are not visible in another chat in the same workspace, or disappear when `gateway` restarts.
- **Cause**: `FAKESYSTEM_API_URL` is empty, so the gateway is using its per-chat in-memory filesystem fallback.
- **Fix**: Deploy and configure the remote `fake-filesystem-for-agents` HTTP service (`FAKESYSTEM_API_URL`) if you need durable, workspace-shared files.

### Workspace → File returns 503

- The console reads and writes workspace files through Laravel. The gateway's in-memory fallback does not serve the console. If Laravel has no reachable companion filesystem, listing and editing return `503 file_service_unavailable`, even if the workspace itself exists.
- For a local file-editor test, start a separate compatible `digitalygo/fake-filesystem-for-agents` instance with its own disposable storage, check its `/readyz` endpoint, and set `FAKESYSTEM_API_URL` where Laravel and the gateway can reach it. Apply the URL to the local processes or containers and retry Workspace → File. Do not expose the companion's raw HTTP service to the browser or the public network.
- The managed Wiki additionally needs `WIKI_ENABLED=true`, configured private storage and scoped service credentials. Verify the setup using a new local workspace and non-customer content; use the [Wiki integration harness](../contributing/testing.md#live-fake-filesystem-and-flyio-sprites-tests) for the full indexing lifecycle.

### Generated images or media become unreadable before two hours

- **Symptom**: Media download endpoints fail closed before the 2-hour retention window expires.
- **Cause**: When `ENVAI_MEDIA_ENCRYPTION_ENABLED=true`, per-generation unwrap keys live exclusively in volatile Redis (`envai:media:key:*`) with a 2-hour absolute TTL and no durable fallback. A Redis restart or eviction permanently destroys the unwrap key for active generations.
- **Fix**: Ensure Redis does not restart unexpectedly and has enough memory under `noeviction`. Unreadable objects from before the Redis restart cannot be decrypted and will be cleaned up by `ReclaimMediaStorageObjects`.

### `wiki:recover-conversions` exits with `async_queue_required`

- **Symptom**: Scheduled or manual `php artisan wiki:recover-conversions` fails with `async_queue_required`.
- **Cause**: `QUEUE_CONNECTION` is configured to an inline or otherwise unsupported driver (`sync`, `null`, `deferred`, `background`, or `failover`). The command requires one of the allowed asynchronous drivers: `database`, `redis`, `sqs`, or `beanstalkd`.
- **Fix**: Set `QUEUE_CONNECTION` to an allowed asynchronous driver and ensure `CONTAINER_ROLE=queue-worker` is running. Selecting the shared non-persistent Redis as the queue backend does not preserve queued jobs across a Redis restart. If you need restart durability, use the `database` queue (the `.env.example` default) or another persistent backend you already operate, rather than adding another Redis or persistence layer.

### `GET /api/v1/wiki/providers/elevenlabs/callback` returns `500` (`server_error`) instead of `405`

- **Symptom**: Sending a `GET` request (for example from a browser check or uptime probe) to `/api/v1/wiki/providers/elevenlabs/callback` returns HTTP `500` with `{"error":{"type":"server_error","message":"An unexpected error occurred."}}` instead of `405 Method Not Allowed`.
- **Cause**: This is a known exception-mapping defect. In `apps/control-plane/routes/api.php`, `/api/v1/wiki/providers/elevenlabs/callback` is registered as `POST`-only (`ReceiveElevenLabsCallbackAction`), and `Symfony\Component\HttpKernel\Exception\MethodNotAllowedHttpException` is not explicitly listed in the `api/*` exception renderers in `apps/control-plane/bootstrap/app.php`, so it falls through to the generic `Throwable` renderer (`500 server_error`).
- **Fix**: The actual producer repair is a separate reviewed exception-mapping change in `apps/control-plane/bootstrap/app.php` to handle `MethodNotAllowedHttpException` in the `api/*` exception renderers. As an operational workaround until that runtime repair is shipped, do not use `/api/v1/wiki/providers/elevenlabs/callback` as a readiness probe; use the standard health endpoints (`/up` on the control plane and `/health` on the execution gateway) instead. Do not send unauthenticated, unsigned, or synthetic `POST` bodies to test the callback route, and never weaken or bypass `ElevenLabs-Signature` verification (validating the `POST` callback path requires a signed `ElevenLabs-Signature` request under a separately authorized provider callback test).
