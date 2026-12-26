# Production deployment

This guide covers the architecture, container images, datastore contracts, and operator procedures required to deploy Envai Teams outside local workstation development.

For a local evaluation environment on a single workstation, use [Local installation](../getting-started/installation.md) instead.

## Scope and current deployment status

This repository builds and publishes four production container images from the root Dockerfiles (`Dockerfile.control-plane`, `Dockerfile.execution-plane`, `Dockerfile.edge`, and `Dockerfile.console` target `console-runtime` with build context `apps/console`), derived from `github.repository` (`digitalygo/envai-teams`):

- `ghcr.io/digitalygo/envai-teams-control-plane`
- `ghcr.io/digitalygo/envai-teams-execution-plane`
- `ghcr.io/digitalygo/envai-teams-edge`
- `ghcr.io/digitalygo/envai-teams-console` (optional static console runtime)

The repository does not ship a turnkey production Compose file, Docker Swarm stack, or Kubernetes manifest. Root `compose.yaml` is a local development stack built around `apps/control-plane/docker/8.5` (Laravel Sail) with local bind mounts and development credentials; never deploy root `compose.yaml` in production.

Publishing a release through `.github/workflows/docker-publish-staged.yml` builds all four images as isolated job-local OCI layouts, scans and verifies all four before any registry transfer, then pushes and checks their exact digests (`@sha256:...`) before assigning tags (`dev` from `dev`, `alpha` from `alpha`, `beta` from `beta`, and `stable` from `main`). All release channels publish to the same four repositories above and always publish the version tag without the leading `v` (`X.Y.Z-<channel>.N` for `dev`, `alpha`, and `beta`, or `X.Y.Z` for `stable`) plus an immutable 12-character short-SHA pin (`<version>-<short-sha>`, which fails promotion if the tag already points to a different digest). Rolling aliases are separate from version and immutable SHA tags and only move when the release is the newest published non-draft release in its channel (checked via `sort -V` for all four channels): prerelease channels move their single channel alias (`dev`, `alpha`, or `beta`), while `stable` moves `X.Y`, `X`, and `latest` together (not per major or minor series). That workflow does not configure an image signer or attestation step, and release publication does not deploy any environment. Operators supply their own container orchestrator, secret materialization, TLS termination, and datastore provisioning.

> [!note]
> **Tenancy cutover and legacy seed remediation**: The historical seed DML in `2026_08_23_000001_seed_default_team.php`, `2026_08_23_000002_seed_models.php`, `2026_08_11_000005_create_models_table.php`, and `2026_08_11_000006_create_models_defaults_table.php` has been removed while preserving their DDL and migration filenames. All four migrations are inert: they run no catalog or demo DML in any environment, and `php artisan migrate --force` never provisions known demo credentials or model catalog rows. `DatabaseSeeder` and `DemoFixtureSeeder` are no-ops outside `APP_ENV=local`. The tenancy cutover (`2026_10_19_000001`..`000007` and `2026_10_20_000001`..`000007`) creates no backfill; follow the [Tenancy cutover and migration runbook](tenancy-cutover-runbook.md) before applying it to any environment.

Demo fixtures are written only by explicitly invoked, local-only Laravel seeders (`db:seed`), never by migrations or application startup. `Database\Seeders\DemoTeamSeeder` returns without writing outside `APP_ENV=local` and otherwise delegates to the project-aware `DemoFixtureSeeder`, so demo data belongs to a company and a project and no seeder writes user-owned rows. Model catalog rows come from `models:sync-openrouter` or the local-only `ModelCatalogSeeder`. Outside `APP_ENV=local`, every seeder that creates known credentials returns without writing.

## Configuration and upgrades

The root [`.env.example`](../../.env.example) contains only values an operator may need to supply. Normally, leave code defaults out of the deployment environment. See the [complete environment reference](../reference/environment-variables.md) for accepted values, optional overrides, and development differences. Never copy real credentials into a tracked file.

Before upgrading, preserve the existing database name and roles, application key, effective session cookie name, cache and Redis prefixes, execution usage prefix, and revocation key. Old and new replicas must share these values during a rolling update. If they were derived from the previous application name, set `SESSION_COOKIE`, `CACHE_PREFIX` and `REDIS_PREFIX` to the previous effective values before changing the name. Keep the existing file storage and email overrides if the deployment uses providers other than the defaults. Point the ingress at the new edge port `8080` or explicitly keep the old `EDGE_ADDRESS` and matching port, and set `EXECUTION_UPSTREAM` explicitly if the service is not named `execution-plane`. Apply the database migrations before using the shared cache for maintenance mode. The Laravel maintenance switch does not itself stop ATP requests routed directly to the execution plane.

For a production stack with the companion filesystem named `fake-filesystem`, set `FAKESYSTEM_API_URL=http://fake-filesystem:8080` where needed. An installation that keeps the local in-memory fallback should leave this URL unset. The companion service has its own file limits; Envai Teams does not change those remotely.

Protected file processing remains opt-in in the public images. For an installation deliberately using the experimental anonymization service with synthetic data, provide the analyzer and dictionary configuration and explicitly set `CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED=true` and/or `CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED=true` where applicable. These switches prepare the platform; they do not enable anonymization for turns that did not opt in.

## Preflight decisions before go-live

Resolve and record these architectural requirements before starting production services:

1. **Legacy seed remediation and tenancy tightening (`2026_10_20_000007_tighten_project_tenancy.php`)**: Confirm that production migrations create schema only, never insert known demo credentials or catalog rows, and that demo fixtures stay in explicitly invoked local-only seeders (`DemoFixtureSeeder`, `DemoTeamSeeder`). Note that `2026_10_20_000007_tighten_project_tenancy.php` rejects any pre-existing legacy rows with `project_id IS NULL` or `api_key_id IS NULL` via a transactional failure without backfilling or deleting data (see [Tenancy cutover and migration runbook](tenancy-cutover-runbook.md)).
2. **Release image pinning**: Pin `control-plane`, `execution-plane`, `edge`, and (when console is deployed) `console` to the matched immutable `@sha256:...` digests produced by the same release tag. Never mix component versions or deploy mutable branch tags.
3. **PgBouncer transaction pooling**: The repository contract (`AGENTS.md` and `DRC-envai-aaas-control-execution-plane.md`) requires the Go execution gateway to connect through PgBouncer on port `6432` in `transaction` pool mode (`DATABASE_URL`), while the Laravel control plane connects directly to PostgreSQL (`5432`). An observed alpha deployment connected Go directly to PostgreSQL as an explicit alpha-only deviation; a production deployment must either run PgBouncer in transaction mode in front of PostgreSQL or formally supersede that directive before go-live.
4. **Shared nonpersistent Redis**: Provision a single shared Redis instance with `--save "" --appendonly no`, `maxmemory-policy noeviction`, no RDB snapshots, no AOF, no persistent volume mount, and no backups.
5. **Workspace fake filesystem (`FAKESYSTEM_API_URL`)**: When empty, the gateway falls back to a non-durable, per-chat in-memory filesystem. Persistent workspace files (`/wiki`, `/skills`, `/MEMORY.md`) and managed wiki operations need a remote companion filesystem service. The observed companion deployment in the [PostgreSQL and Redis deployment runbook](../envai-aaas-postgres-redis-deployment.md) runs `digitalygo/fake-filesystem-for-agents` with its own PostgreSQL database and a one-shot `goose` migration image. That is an observed architecture, not a repository-wide binding rule: it conflicts with the contract that only Laravel migrations create tables, so it requires an approved schema ownership decision. Choose a compatible companion deployment and resolve schema ownership under the existing contract before go-live. Neither the Go gateway nor the companion runtime executes DDL at request time.
6. **TLS and private networking**: Terminate public HTTPS in front of the edge proxy, keep PostgreSQL, PgBouncer, Redis, and upstream container ports (`control-plane:80`, `gateway:8081`, and `console:8080` when console is enabled) on private internal networks (only `edge` and `console` need to share a private network; do not publish `console`'s internal port `8080`), and configure TLS verification (`DB_SSLMODE` for Laravel and `sslmode` in `DATABASE_URL` for Go) whenever database or Redis traffic crosses an untrusted network boundary. Set `EDGE_TRUSTED_PROXIES` on `edge` to the space-separated IP addresses or CIDRs of the immediate TLS-terminating ingress peers that connect to `edge` (for example `EDGE_TRUSTED_PROXIES="203.0.113.10 203.0.113.0/24"`), and make `edge` reachable only from those peers. The default is empty, which trusts no peers. Never use broad ranges such as `0.0.0.0/0`, and never list an address that untrusted clients can originate from. The ingress MUST overwrite `X-Forwarded-Proto` and `X-Forwarded-Port` to the public scheme and port and MUST preserve the public `Host` header so `edge` can forward the canonical origin. Restrict direct access to the control plane port: Laravel trusts forwarded headers from every direct peer, so any bypass around `edge` and the ingress could forge the public origin.
7. **Environment segregation**: Never reuse database names, role names, passwords, `APP_KEY`, `EXECUTION_SIGNING_KEK`, or `EXECUTION_USAGE_REDIS_PREFIX` values from local or alpha environments.

## Production container images and roles

All four production images run as non-root users and expose internal HTTP listeners designed to sit behind TLS termination and private container networking.

| Component | Image | User | Listener and healthcheck | Runtime roles and entrypoint |
| --- | --- | --- | --- | --- |
| Control plane | `ghcr.io/digitalygo/envai-teams-control-plane` | `www-data` | Port `80` (`cap_net_bind_service` on `/usr/sbin/apache2`); healthcheck runs `/usr/local/bin/envai-healthcheck` | Entrypoint `/usr/bin/tini -- /usr/local/bin/envai-entrypoint` switches on `CONTAINER_ROLE` (`app`, `queue-worker`, `scheduler`, or `migrate`) |
| Execution plane | `ghcr.io/digitalygo/envai-teams-execution-plane` | `gateway` | `GATEWAY_ADDR` (default `:8081`); healthcheck probes `http://127.0.0.1:8081/health` | Runs `/usr/local/bin/gateway` (no Go compiler or development toolchain in the final image) |
| Edge proxy | `ghcr.io/digitalygo/envai-teams-edge` | `65534:65534` | `EDGE_ADDRESS` (default `:8080`); healthcheck probes `http://127.0.0.1${EDGE_ADDRESS:-:8080}/healthz` | Runs custom Caddy with `/etc/caddy/Caddyfile`, routing to `CONTROL_UPSTREAM` (`control-plane:80`), `EXECUTION_UPSTREAM` (`execution-plane:8081`), and `CONSOLE_UPSTREAM` (`console:8080`); `EDGE_TRUSTED_PROXIES` defaults to empty (trust no peers) |
| Console (optional) | `ghcr.io/digitalygo/envai-teams-console` | `65534:65534` | Port `8080` (Caddy, no `cap_net_bind_service`; do not publish `console`'s internal port `8080`); healthcheck probes `http://127.0.0.1:8080/console/` | Built from `Dockerfile.console` (`target: console-runtime`, build context `apps/console`); serves static `/srv` assets on a private network shared with `edge` |

### Control-plane `CONTAINER_ROLE` modes

Deploy the same pinned `ghcr.io/digitalygo/envai-teams-control-plane` image digest across four distinct orchestrator services or jobs by setting `CONTAINER_ROLE`:

- `CONTAINER_ROLE=app` (default): runs `apache2-foreground` to serve the REST API, `/.well-known/jwks.json`, and `/.well-known/wiki-webhook-jwks.json`. `/usr/local/bin/envai-healthcheck` curls `http://127.0.0.1:80/up`.
- `CONTAINER_ROLE=queue-worker`: runs `php artisan queue:work --timeout="${QUEUE_WORKER_TIMEOUT:-180}"`. Required for asynchronous media generation, webhook delivery, and wiki source conversion. Wiki conversion requires one of the allowed asynchronous queue drivers (`database`, `redis`, `sqs`, or `beanstalkd`). Using the shared non-persistent Redis as the queue backend does not preserve queued jobs across a Redis restart, so choose the `database` queue or another persistent backend you already operate when restart durability matters. Healthcheck verifies `pgrep -f "artisan queue:work"`.
- `CONTAINER_ROLE=scheduler`: runs `php artisan schedule:work` to execute scheduled maintenance (`api-keys:sync-deny-list` every minute, `models:sync-openrouter` hourly with `onOneServer()`, media and wiki recovery every minute, and daily chat, spool, and PII dictionary pruning). Healthcheck verifies `pgrep -f "artisan schedule:work"`.
- `CONTAINER_ROLE=migrate`: runs one-shot `php artisan migrate --force --no-interaction` and exits. Run this as a pre-deploy job using the schema-owner database credentials while application replicas are stopped or scaled to zero.

### Edge routing contract

`infra/edge/Caddyfile` enforces the path boundary between the two planes so SSE and execution traffic never pass through PHP:

- `/healthz` responds `200 OK` directly from Caddy.
- `/v1` and `/v1/*` return `404 Not Found` without redirects.
- `/console` and extensionless `/console/<page>` paths redirect with `308` to trailing-slash paths, and `/console/*` proxies unconditionally to `CONSOLE_UPSTREAM` (default `console:8080`). API-only deploys that omit `console` should not expose `/console` externally. When `console` is deployed, `edge` and `console` share a private network, do not publish `console`'s internal port `8080`, and all `/api/v1/*` and Laravel session/CSRF routes remain same-origin through the edge proxy.
- `/api/v1/chats*`, `/api/v1/capabilities`, and `/api/v1/atp/v3/*` proxy to `EXECUTION_UPSTREAM` (`execution-plane:8081`) with `flush_interval -1` and `stream_timeout 0` for unbuffered SSE streaming.
- `/api/v1/api-keys*`, `/api/v1/agents*`, `/api/v1/teams*`, `/api/v1/workspaces*`, `/api/v1/tools*`, `/api/v1/models*`, `/api/v1/memory*`, `/api/v1/wiki*`, `/api/v1/internal/wiki*`, `/api/v1/skills*`, `/api/v1/images*`, `/.well-known/jwks.json`, `/.well-known/wiki-webhook-jwks.json`, and fallback paths proxy to `CONTROL_UPSTREAM` (`control-plane:80`). These are proxy matchers, not registered routes: for example `/api/v1/memory*` and `/api/v1/skills*` match no control-plane endpoint, and workspace files and wiki operations are served under `/api/v1/workspaces/...`.
- Edge access logs redact `signature` and `callback_token` query parameters to `REDACTED` and delete `X-Envai-Turn-Proof` (and defensively the retired `X-Envai-Simulator-Device` header) request headers (along with the CSRF token headers) from the logged request, on success and failure alike, without stripping them from the proxied request: the execution gateway still receives `X-Envai-Turn-Proof` unchanged. Neither the gateway nor the bundled edge proxy ever logs these secret values (the gateway hashes the turn proof before comparing it). Any proxy or ingress configured outside this repository in front of `edge` MUST redact `X-Envai-Turn-Proof` from its own access logs and MUST NOT log its value, and MUST also redact `X-Envai-Simulator-Device` if legacy clients still send it.
- Forwarded header trust is decided only by the immediate TCP peer address (`remote_ip` and the `servers > trusted_proxies static` global option), never by `X-Forwarded-For`, `X-Forwarded-Host`, or `Forwarded` header values, so a client cannot gain trust by claiming a trusted address in those headers. `EDGE_TRUSTED_PROXIES` is a space-separated list of explicit ingress IP addresses or CIDRs and defaults to empty, which trusts no peers. Only when the immediate peer matches that list does `edge` accept `X-Forwarded-Proto` and `X-Forwarded-Port` from the ingress (for example `https` and `443` over plain HTTP to `edge`). `edge` deletes incoming `X-Forwarded-For`, `X-Forwarded-Host`, and `Forwarded` before proxying, so even a trusted ingress cannot supply them; Caddy synthesizes `X-Forwarded-For` from the immediate peer address and `X-Forwarded-Host` from the unchanged `Host` header, and ignores `Forwarded` for origin purposes. From any other peer, forwarded proto claims are replaced with the direct connection scheme and forwarded port claims are dropped so Laravel falls back to the unchanged `Host` header and its port. The ingress MUST overwrite `X-Forwarded-Proto` and `X-Forwarded-Port` to the public scheme and port and MUST preserve the public `Host` header. Do not hardcode `https` or `443` in front of `edge`: the direct scheme and the `Host` port fallback must be preserved for direct and nonstandard-port access. Restrict direct access to the control plane port so forwarded claims can only arrive through `edge` and the configured ingress.

## PostgreSQL architecture and least-privilege grants

Envai Teams uses a single PostgreSQL 18 DBMS:

- For the Envai AaaS database, the Laravel control plane is the sole schema owner (`apps/control-plane/database/migrations`). No other service creates or alters tables in that database.
- The Go execution gateway never runs migrations or DDL. It connects through PgBouncer (`6432`, `POOL_MODE=transaction`, `AUTH_TYPE=scram-sha-256`) using a dedicated least-privilege runtime role with `search_path` set to `public`.
- If you adopt the observed `fake-filesystem-for-agents` companion deployment, the runbook provisions a separate database on the same PostgreSQL instance with its own migration-owner role (which owns the `ltree` extension and runs `goose`) and its own runtime DML role, and denies cross-database `CONNECT` between the AaaS roles and the companion roles. Treat this as an observed alpha companion layout that needs an approved schema ownership decision before you reuse it; do not read it as a mandatory production rule.

### Provisioning roles and schema permissions

Every PostgreSQL role must be created with `LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION` and a distinct `scram-sha-256` password:

- Revoke `ALL ON DATABASE <db> FROM PUBLIC` on both databases and grant `CONNECT` only to that database's owner and runtime roles.
- After connecting to the control-plane database, revoke `CREATE ON SCHEMA public` from `PUBLIC` and from the Go runtime role, and grant only `USAGE ON SCHEMA public` to the Go runtime role.
- Never grant `ALL PRIVILEGES`, `DELETE`, or DDL privileges on the control-plane database to the Go runtime role.

### Current Go runtime role grant matrix

After running the control-plane Laravel migrations (through `2026_10_20_000007_tighten_project_tenancy` and `2026_10_27_000001_create_project_skills_table`), grant the Go runtime role the exact table and column privileges required by the current SQL queries in `apps/execution-plane/internal/` (see also [Tenancy cutover and migration runbook](tenancy-cutover-runbook.md) and [Execution usage and turn recovery](../execution-usage-recovery.md)):

| Tables | Granted privileges for the Go runtime role | Why the privilege is required |
| --- | --- | --- |
| `workspaces`, `teams`, `agent_definitions`, `team_agents`, `models_defaults`, `models`, `project_tools`, `project_skills`, `api_keys`, `projects`, `companies` | `SELECT` | Authenticated project, company, workspace, team, model, client-tool, shared project-skill (`Store.ProjectSkills`), and key authorization reads (Go never receives write access to `project_skills` or access to `users`, `sessions`, `password_reset_tokens`, or `company_invitations`) |
| `signing_keys` | Column-level `SELECT (id, algorithm, public_key, execution_private_key_envelope, is_active, activated_at, created_at, updated_at)` | Active signing key envelope reads for client-tool request signing |
| `chats` | `SELECT`, plus column-level `UPDATE (title, updated_at)` | Chat lookup and first-turn title persistence (`chat.title.updated`). PostgreSQL requires `UPDATE` on at least one column for `SELECT ... FOR UPDATE` (see the [PostgreSQL `SELECT` documentation](https://www.postgresql.org/docs/current/sql-select.html)), so the column-level grant is sufficient and whole-table `UPDATE` stays ungranted |
| `chat_events` | `INSERT`, plus column-level `SELECT (chat_id, seq)` | `INSERT ... ON CONFLICT (chat_id, seq) DO NOTHING` requires `SELECT` on the conflict target columns, not the full table |
| `chat_contexts`, `completions`, `ai_invocations`, `ai_usage_scopes`, `execution_turn_journal`, `chat_message_inputs`, `chat_attachments`, `wiki_operations`, `wiki_sources`, `wiki_operation_files`, `wiki_file_attempts` | `SELECT`, `INSERT`, `UPDATE` | Conversation context hydration, metadata-only completion upserts (`ON CONFLICT (id) DO UPDATE`), turn journal leases/fences, chat attachment preparation, managed wiki operations/attempts, and per-invocation usage recovery |
| `pii_dictionary_scopes`, `pii_dictionary_turns` | `SELECT`, `INSERT`, `UPDATE` (never `DELETE`) | Encrypted per-chat dictionary scopes (`project_id`, `workspace_id`, `chat_id`) and per-turn deltas with attributed `api_key_id` for opt-in PII anonymization (`internal/pii`); reads and fork/recover use `SELECT`, new revisions use `INSERT`, and claim-fenced revision bumps use `UPDATE`. The role also relies on the existing `SELECT` on `chats` and the `SELECT`, `UPDATE` on `execution_turn_journal` for the claim-fence lock. Whole-table `UPDATE` on `chats` remains ungranted |
| `usage_cost_observations`, `wiki_classifications` | `SELECT`, `INSERT` | Append-only provider cost observations and wiki classification records |
| `wiki_workspace_state` | `SELECT`, `UPDATE` | Managed wiki workspace state updates |
| `wiki_category_entries` | Column-level `SELECT (workspace_id, type, target_id)` | The `SetFileReportedProblem` guard checks that no RAW reference is already committed before persisting a managed inbox problem; descriptions and table-wide reads remain ungranted |

Apply these grants while connected to the control-plane database after migrations finish and before starting `gateway` replicas:

```sql
GRANT USAGE ON SCHEMA public TO :"runtime_role";
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE CREATE ON SCHEMA public FROM :"runtime_role";

GRANT SELECT ON
  chats, workspaces, teams, agent_definitions, team_agents,
  models_defaults, models, project_tools, project_skills, api_keys,
  projects, companies
TO :"runtime_role";

GRANT SELECT (
  id, algorithm, public_key, execution_private_key_envelope,
  is_active, activated_at, created_at, updated_at
) ON signing_keys TO :"runtime_role";

GRANT UPDATE (title, updated_at) ON TABLE public.chats TO :"runtime_role";
GRANT SELECT (workspace_id, type, target_id) ON TABLE public.wiki_category_entries TO :"runtime_role";

GRANT INSERT ON chat_events TO :"runtime_role";
GRANT SELECT (chat_id, seq) ON chat_events TO :"runtime_role";

GRANT SELECT, INSERT, UPDATE ON
  chat_contexts, completions, ai_invocations, ai_usage_scopes,
  execution_turn_journal, chat_message_inputs, chat_attachments,
  wiki_operations, wiki_sources, wiki_operation_files, wiki_file_attempts
TO :"runtime_role";

GRANT SELECT, INSERT, UPDATE ON
  pii_dictionary_scopes, pii_dictionary_turns
TO :"runtime_role";

GRANT SELECT, INSERT ON
  usage_cost_observations, wiki_classifications
TO :"runtime_role";

GRANT SELECT, UPDATE ON
  wiki_workspace_state
TO :"runtime_role";
```

Verify the PII tables with `has_table_privilege` after the grants: `SELECT`, `INSERT`, and `UPDATE` on `pii_dictionary_scopes` and `pii_dictionary_turns` must be true, `DELETE` must be false, and `has_table_privilege(runtime_role, 'chats', 'UPDATE')` must stay false. The `pii_dictionary_*` grants and migrations (`2026_10_17_000001_create_pii_dictionary_tables` and `2026_11_06_000001_move_pii_dictionary_to_project_tenancy`, which blocks if any legacy rows exist without deleting or backfilling data) are required only before you set the `PII_*` gateway variables, but granting them with the rest of the matrix is harmless because the tables stay unused while the feature is disabled.

### Opt-in PII anonymization settings and backups

Opt-in PII anonymization is disabled until the gateway receives `PII_API_URL` (non-secret), `PII_API_TOKEN` (secret), and `PII_DICTIONARY_KEK` (secret, base64 of 32 bytes). Optional settings are `PII_DICTIONARY_KEY_ID` (default `v1`), `PII_DICTIONARY_PREVIOUS_KEYS` (secret JSON object of retired key IDs to base64 keys), `PII_ANALYSIS_TIMEOUT` (default `90s`, maximum `5m`), and `PII_DICTIONARY_RETENTION_DAYS` (default `14`, read by the gateway, the queue worker, and the scheduler). Compose passes these values through, and `.env.example` ships only blank secrets; nothing binds a VPN URL or token automatically. Keep the dictionary key material in your secret manager and back it up separately from PostgreSQL dumps and WAL archives, never in Redis and never inside the volatile media keyring (`envai:media:key:*`). See [Opt-in PII anonymization](../guides/pii-anonymization.md) for rotation and the activation order.

For the full parameterized `psql` provisioning scripts (Session A on the administration database, Session B on the control-plane database, and Session C on the fake-filesystem database, using `\getenv` and `ON_ERROR_STOP=1` so passwords never appear in process arguments), see [docs/envai-aaas-postgres-redis-deployment.md](../envai-aaas-postgres-redis-deployment.md). Because the repository has no automatic grant generator, re-verify the SQL sources in `apps/execution-plane/internal/` whenever a release adds migrations or queries. For `wiki_category_entries`, verify column-level `SELECT` on `workspace_id`, `type`, and `target_id`, while table-wide `SELECT`, access to `description`, and catalog write privileges remain denied. Missing this guard read can turn an otherwise valid `report_problem` into PostgreSQL `42501` and defer the remaining inbox batch.

## Shared Redis and execution usage recovery

All services share a single nonpersistent Redis instance configured with:

```text
redis-server --save "" --appendonly no
```

Enforce these operational rules from [Execution usage and turn recovery](../execution-usage-recovery.md) and the media retention contract:

- **No persistence or volume mounts**: Do not mount a persistent data directory, RDB file, or AOF directory into Redis. Even with `--save ""`, Redis loads an existing `dump.rdb` at startup if one is present on disk, which can resurrect expired media unwrap keys or stale denylist state.
- **Memory policy**: Keep `maxmemory-policy` at `noeviction` and monitor memory usage so writes fail explicitly instead of evicting live keys.
- **Deployment-unique spool prefix**: Set `EXECUTION_USAGE_REDIS_PREFIX` explicitly in the gateway environment (for example `envai:prod:execution-usage`). Every gateway replica in one deployment must share the same prefix and Redis database, and different environments must use distinct prefixes. The value must be 1 to 128 characters matching `^[A-Za-z0-9][A-Za-z0-9:_-]{0,127}$`. This setting is required even when `WIKI_ENABLED=false`.
- **Fail-closed startup and admission**: At startup, the gateway initializes a dedicated Redis client for the usage spool (1-second dial, read, write, and pool timeouts, with no network retries) and executes a write-and-delete probe (`probe_<id>`). If Redis or the prefix is invalid or unreachable, gateway startup fails closed. If Redis becomes unavailable later, the gateway blocks new paid turn admission even when PostgreSQL is healthy.
- **Namespace separation and TTLs**: The same Redis instance holds three namespaces:
  1. Revoked API-key JWT identifiers in `DENY_LIST_KEY` (`envai-auth:denied-jti`), reconciled every minute by `api-keys:sync-deny-list`.
  2. Generation-scoped media unwrap keys under `ENVAI_MEDIA_KEY_PREFIX` (`envai:media:key:`), which carry an independent absolute 2-hour TTL without refresh or durable fallback.
  3. Execution usage and turn recovery hashes/sorted sets under `{<EXECUTION_USAGE_REDIS_PREFIX>}:*`, which never use a TTL and are removed by atomic byte-for-byte compare-delete once reconciled to PostgreSQL (or moved to `{<prefix>}:quarantine` on conflict). Spool Lua scripts never run `CONFIG`, `FLUSHDB`, `FLUSHALL`, or touch media keys.

### Durability boundary and accepted loss

PostgreSQL and private S3 are the only durable stores in the cluster. Redis holds ephemeral retry evidence between an upstream AI provider response and the PostgreSQL ledger commit:

- Before accepting a turn or sending a paid provider request, the gateway commits durable intent rows in PostgreSQL (`execution_turn_journal`, `ai_usage_scopes`, `ai_invocations`, and `completions`).
- When a provider call returns, the gateway writes the observation to the Redis spool before applying it to PostgreSQL. If PostgreSQL is temporarily unreachable, gateway replicas replay the observation from Redis without re-running the AI call.
- If Redis restarts or loses keys before a returned observation or terminal event is committed to PostgreSQL, that in-flight observation can be permanently lost. Already committed PostgreSQL observations, completion projections, and immutable terminal snapshots survive. Unresolved invocation intents remain in PostgreSQL as `pending` with `null` cost totals rather than fabricated zero costs, and an expired turn without surviving Redis evidence recovers to an interrupted/failed terminal once Redis connectivity returns. Recovery never repeats an ambiguous paid provider request.

## Provisioning the first production account, super admin, and project API key

In production (`APP_ENV=production`), `php artisan dev:api-key` is disabled, the legacy `/admin` panel is retired, and `POST /api/v1/api-keys` requires a verified human cookie session with `X-Envai-Project-Id`.

To bootstrap the first user account, global super admin, project, and project API key:

1. Obtain a session cookie and CSRF token from `GET /api/v1/auth/csrf`, register the initial user and company through `POST /api/v1/auth/register`, verify the user's email address via the signed verification link, and then sign in through `POST /api/v1/auth/login` to establish an authenticated human session (see [Authentication reference](../reference/authentication.md)).
2. Grant the first global `super admin` flag to that existing user by running the audited administrative command inside a running `control-plane` (`CONTAINER_ROLE=app`) container:

   ```bash
   read -r -p "Control-plane container name: " CONTROL_PLANE_CONTAINER
   read -r -p "Existing user email: " ADMIN_EMAIL
   podman exec -it "$CONTROL_PLANE_CONTAINER" php artisan envai:grant-super-admin "$ADMIN_EMAIL"
   ```

   Docker users replace `podman` with `docker`. Other orchestrators (`kubectl exec`, Swarm) need an equivalent command. `envai:grant-super-admin` runs inside a serialized PostgreSQL advisory lock transaction (`GlobalAdminLock`), succeeds only when zero super admins currently exist, sets `is_super_admin = true`, and records a content-free audit event in `audit_events`. Once bootstrapped, the platform always retains at least one super admin (`PUT /api/v1/users/{user}/platform-role` rejects demoting the last remaining super admin with `409 Conflict`). Do not pass literal passwords on the command line, and complete this only after confirming the seeding contract above.
3. Using your verified human session, create a project in your company via `POST /api/v1/companies/{company}/projects` (`prj_<ulid>`).
4. Call `POST /api/v1/api-keys` with your session cookie, `X-CSRF-TOKEN`, and `X-Envai-Project-Id: prj_<ulid>` to issue a project API key (`envai_sk_<ulid><jwt>`), and copy `data.token` immediately from the `201 Created` response (see [Authentication reference](../reference/authentication.md) and [Tenancy cutover and migration runbook](tenancy-cutover-runbook.md)).

## Synchronizing the model catalog

Before users can create agents or run turns, populate the `models` table from your server's `OPENROUTER_API_KEY`:

```bash
read -r -p "Control-plane container name: " CONTROL_PLANE_CONTAINER
podman exec -it "$CONTROL_PLANE_CONTAINER" php artisan models:sync-openrouter
```

Docker users replace `podman` with `docker`; other orchestrators need an equivalent command.

Keep the `CONTAINER_ROLE=scheduler` service running so `models:sync-openrouter` continues refreshing upstream availability and pricing every hour. See [Models reference](../reference/models.md) for catalog filtering and default model resolution.

## Backups and secret custody

- **PostgreSQL and S3**: Back up the control-plane PostgreSQL database (and the separate fake-filesystem database, if deployed) along with any private S3 buckets used for media or wiki source storage. Treat database dumps (`pg_dump`, `pg_dumpall`, WAL archives, and PITR snapshots) as confidential material.
- **Cryptographic keys**: Back up `APP_KEY` and `EXECUTION_SIGNING_KEK` in your secret manager alongside your database backups. Restoring a PostgreSQL backup without the matching `APP_KEY` makes encrypted control-plane columns unreadable, and losing `EXECUTION_SIGNING_KEK` prevents the gateway from unwrapping active Ed25519 signing keys in `signing_keys`.
- **Exclude Redis from backups**: Never snapshot, replicate, or restore Redis. Restoring an old Redis image can reintroduce expired media unwrap keys (violating the 2-hour generation-scoped media retention boundary) and overwrite current `jti` revocation state. After a Redis restart or a PostgreSQL restore, `api-keys:sync-deny-list` rebuilds the `jti` denylist from PostgreSQL while the gateway falls back to checking `api_keys.revoked_at` in PostgreSQL.

## Readiness verification checklist

After deploying the stack, verify each boundary before handing the service origin to API consumers:

1. **Liveness and edge routing**:
   - `GET /healthz` on the edge proxy returns `200 OK`.
   - `GET /api/v1/up` through the edge proxy returns `200` with `{"data":{"status":"up"}}`.
   - `GET /health` on the internal gateway listener (`:8081`) returns `200` with `{"status":"up"}`.
   - `GET /v1/models` on the edge proxy returns `404 Not Found` (confirming legacy `/v1/*` rejection).
   - When `console` is deployed, `GET /console/` through the edge proxy returns `200 OK`, and `console`'s internal port `8080` is not published.
   - Forwarded headers: from the configured ingress peer, `X-Forwarded-Proto: https` and `X-Forwarded-Port: 443` over plain HTTP reach the control plane (verify signed URLs use the public scheme and port), while `X-Forwarded-For` arrives as the immediate peer address, `X-Forwarded-Host` arrives as the unchanged `Host` header, and `Forwarded` is ignored for origin; from any other peer, the same proto and port claims are ignored, the scheme stays the direct one, and the `Host` header including any nonstandard port is unchanged. Sending `X-Forwarded-For` that claims a whitelisted address grants no proto or port trust. With `EDGE_TRUSTED_PROXIES` unset, all such proto and port claims are ignored.
2. **Public key publication and client-tool signing**:
   - `GET /.well-known/jwks.json` returns `200` with a non-empty `keys` array (`Ed25519` public keys).
   - Run `/usr/local/bin/gateway check-client-tool-signing` inside the `gateway` container/environment after provisioning, key rotation, or database restore. It fails closed and verifies `EXECUTION_SIGNING_KEK`, active envelope decryption, Ed25519 signing, and JWKS key matching, though it does not prove end-to-end client-tool delivery.
3. **Contract negotiation and authentication**:
   - `GET /api/v1/atp/v3/capabilities` with `Authorization: Bearer <token>` and `X-Envai-Contract-Version: 3` returns `200`, echoes `X-Envai-Contract-Version: 3` in the response headers, and returns `"contract_version": 3`.
   - Calling `GET /api/v1/atp/v3/capabilities` without `X-Envai-Contract-Version: 3` returns `426 Upgrade Required` (`contract_upgrade_required`).
   - Only when you have enabled opt-in PII anonymization: the same capabilities response lists `pii_anonymization` in `features` and `turn.dictionary.delta` in `event_types`. When the `PII_*` settings are absent, both are omitted by design.
4. **Project isolation and revocation**:
   - Creating a test API key and revoking it via `DELETE /api/v1/api-keys/{id}` returns `204 No Content`, and subsequent requests using that token return `401 Unauthorized` on both the control plane and the execution gateway.
5. **Model catalog and turn accounting**:
   - `GET /api/v1/models` returns synced `"type": "llm"` entries.
   - Gateway logs emit `execution spool backlog invocations=0 turns=0 quarantined=0` every 30 seconds without `execution spool backlog unavailable`, `usage recovery pending`, or `turn recovery pending` errors.

See [Upgrades and rollouts](upgrades.md) for zero-ddl-race upgrade ordering and [Self-hosting troubleshooting](troubleshooting.md) for operational diagnostics.
