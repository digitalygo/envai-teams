# Configuration reference

This reference documents the environment variables and versioned runtime settings used across Envai Teams. For the complete Italian-language catalog of all environment variables across the monorepo, see [Environment variables catalog (Italian)](environment-variables.md).

## Three configuration categories

Keep these three categories separate when configuring clients, local workstations, and self-hosted servers:

1. **Client environment variables (`BASE_URL`, `ENVAI_API_KEY`)**: Used only by API callers, `curl` commands, and SDKs. Server containers never read `BASE_URL` or `ENVAI_API_KEY`.
2. **Server secrets (`.env` locally, external secret files in production)**: Credentials, passwords, webhook secrets, service tokens, and cryptographic keys (`APP_KEY`, `OPENROUTER_API_KEY`, `DB_PASSWORD`, `EXECUTION_SIGNING_KEK`, provider keys).
3. **Non-secret server runtime settings (versioned config)**: Ports, internal service URLs, timeouts, batch sizes, feature flags, and model identifiers declared in `compose.yaml`, `apps/control-plane/config/*.php`, and Go `ConfigFromEnv` defaults.

### How `.env`, `.env.example`, and `compose.yaml` interact

Per [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md), `compose.yaml` never uses `env_file`. Instead:

- `compose.yaml` declares every container variable explicitly under `environment` and bind-mounts the single root `.env` file to `/var/www/html/.env` inside `control-plane`, `scheduler`, and `queue-worker` (read-only on the two worker services).
- Root `.env` is reserved for secrets. Although `.env.example` retains several legacy Laravel local settings (`APP_NAME`, `APP_ENV`, `APP_DEBUG`, `APP_URL`, `DB_*`, `SESSION_*`, `QUEUE_CONNECTION`, and `WIKI_*`), newer execution-plane settings such as `WIKI_SUPERVISOR_MODEL`, `WIKI_SUBAGENT_MODEL`, `WIKI_INBOX_PROPOSER_1_MODEL` to `WIKI_INBOX_PROPOSER_3_MODEL`, `WIKI_DECISIONS_MODEL`, and `EXECUTION_USAGE_REDIS_PREFIX` are intentionally omitted or commented out in `.env.example` so non-secret runtime configuration stays in `compose.yaml` or shell exports rather than `.env`.
- Several gateway variables in `compose.yaml` are hardcoded directly in the `gateway` service definition rather than read from `.env` placeholders: `GATEWAY_ADDR` (`:8081`), `DATABASE_URL` (`postgres://${DB_USERNAME:-sail}:${DB_PASSWORD:-secret}@pgbouncer:6432/${DB_DATABASE:-laravel}?sslmode=disable`), `DIRECT_DATABASE_URL` (present in `compose.yaml` but not read by any Go code), `REDIS_URL` (`redis://redis:6379/0`), `JWKS_URL` (`http://control-plane/.well-known/jwks.json`), and `EXECUTION_USAGE_REDIS_PREFIX` (`envai:local:execution-usage`). Editing those names in `.env` will not override the hardcoded values in `compose.yaml`.
- Neither `agent_definitions` nor the Go execution gateway supports a per-agent `MAX_TOKENS` environment variable; token limits apply only at the turn and conversation-compaction level (`CHAT_COMPACTION_THRESHOLD`, using the selected model context length).

## Client environment variables

API consumers and the [First agent team](../getting-started/first-agent-team.md) walkthrough use these shell variables on the client machine:

| Variable | Example or format | Purpose |
| --- | --- | --- |
| `BASE_URL` | `http://localhost:8111` | Full service origin without a trailing slash or `/api/v1` suffix |
| `ENVAI_API_KEY` | `envai_sk_<ulid><jwt>` | One-time bearer token sent in `Authorization: Bearer $ENVAI_API_KEY` |

## Local container and build overrides

`Makefile` and `compose.yaml` read these host-side variables when starting local containers. `COMPOSE` and `DC` are the exception: the `Makefile` assigns them with `:=`, so exported environment values are ignored and you must pass them on the command line (for example `make COMPOSE="podman compose" DC="podman compose exec" ps`). Export only the other host variables in your shell rather than writing them into `.env`:

| Variable | Default in `Makefile` / `compose.yaml` | Purpose |
| --- | --- | --- |
| `COMPOSE` | `docker compose` | Compose command invoked by `Makefile` (`podman compose` for Podman) |
| `DC` | `docker compose exec` | Exec command invoked by `Makefile` (`podman compose exec` for Podman) |
| `WWWUSER` | `$(shell id -u)` (`1000` fallback in Compose) | Host UID mapped into `control-plane`, `scheduler`, `queue-worker`, and `gateway-dev` |
| `WWWGROUP` | `$(shell id -g)` (`1000` fallback in Compose) | Host GID mapped into container builds and `gateway-dev` |
| `APP_PORT` | `80` | Host port forwarded to `control-plane:80` (export `8080` on rootless setups) |
| `GATEWAY_PORT` | `8081` | Host port forwarded to `gateway:8081` |
| `EDGE_PORT` | `8111` | Host port forwarded to `edge:80` when `--profile edge` is active |
| `FORWARD_DB_PORT` | `5432` | Host port forwarded to `pgsql:5432` |
| `FORWARD_PGBOUNCER_PORT` | `6432` | Host port forwarded to `pgbouncer:6432` |
| `FORWARD_REDIS_PORT` | `6379` | Host port forwarded to `redis:6379` |
| `FORWARD_REVERB_PORT` | `8082` | Host port forwarded to `control-plane` Reverb port (`REVERB_PORT:-8080`) |
| `FORWARD_MAILPIT_PORT` | `1025` | Host port forwarded to `mailpit:1025` (SMTP) |
| `FORWARD_MAILPIT_DASHBOARD_PORT` | `8025` | Host port forwarded to `mailpit:8025` (HTTP UI) |
| `VITE_PORT` | `5173` | Host and container port for Vite dev server |
| `PII_BUILD_CONTEXT` | `../envai-pii` | Local build context directory for the `pii` (`envai-pii:local`) container image (compatible `feature/teams-pii-integration` branch at `0fd115c`, PR 1, or a compatible merged revision) |

## Core control-plane, edge, and datastore settings

These variables configure the Laravel control plane (`apps/control-plane/config/*.php` and `Dockerfile.control-plane`), PostgreSQL, PgBouncer, Redis, and the Caddy edge proxy (`Dockerfile.edge` and `infra/edge/Caddyfile`):

| Variable | Secret | Default in code or `.env.example` | Consumer and behavior |
| --- | --- | --- | --- |
| `APP_ENV` | No | `local` (`.env.example`), `production` (`config/app.php`) | Laravel environment name; `dev:api-key` runs only when `APP_ENV` is `local` or `testing` |
| `APP_KEY` | Yes | Empty in `.env.example` | 32-byte base64 Laravel encryption key (`php artisan key:generate`); keep unchanged across upgrades and restores |
| `APP_DEBUG` | No | `true` (`.env.example`), `false` (`config/app.php`) | Laravel debug mode; always set `false` outside local development |
| `APP_URL` | No | `http://localhost` | Base URL used by Laravel URL generation and public storage links |
| `CONTAINER_ROLE` | No | `app` (`Dockerfile.control-plane`) | Production entrypoint selector: `app`, `queue-worker`, `scheduler`, or `migrate` |
| `QUEUE_WORKER_TIMEOUT` | No | `180` (`Dockerfile.control-plane`) | Timeout in seconds passed to `php artisan queue:work --timeout=...` |
| `QUEUE_CONNECTION` | No | `database` (`.env.example`), `sync` (`phpunit.xml`) | Laravel queue driver; wiki conversion requires one of the allowed asynchronous drivers (`database`, `redis`, `sqs`, or `beanstalkd`). The shared Redis is non-persistent, so using it for the queue does not preserve queued jobs across a restart; use `database` or another persistent backend you already operate if you need that |
| `CACHE_STORE` | No | `database` (`.env.example`), `array` (`phpunit.xml`) | Laravel cache store |
| `SESSION_DRIVER` | No | `database` (`.env.example`), `array` (`phpunit.xml`) | Laravel web session driver (used by the `/admin` Filament panel) |
| `DB_CONNECTION` | No | `pgsql` (`.env.example`), `sqlite` (`config/database.php`) | Primary database connection name |
| `DB_HOST` | No | `pgsql` (`.env.example`), `127.0.0.1` (`config/database.php`) | PostgreSQL host for direct Laravel connections |
| `DB_PORT` | No | `5432` | PostgreSQL port |
| `DB_DATABASE` | No | `laravel` (`.env.example`), `testing` (`phpunit.xml`) | PostgreSQL database name |
| `DB_USERNAME` | No | `sail` (`.env.example`), `root` (`config/database.php`) | PostgreSQL role used by Laravel (schema owner in production) |
| `DB_PASSWORD` | Yes | `secret` (local dev only) | Password for `DB_USERNAME` |
| `DB_SSLMODE` | No | `prefer` (`config/database.php`) | PostgreSQL SSL mode for Laravel connections |
| `REDIS_CLIENT` | No | `phpredis` | PHP Redis extension driver |
| `REDIS_HOST` | No | `redis` (`.env.example`), `127.0.0.1` (`config/database.php`) | Shared nonpersistent Redis host |
| `REDIS_PORT` | No | `6379` | Shared Redis port |
| `REDIS_PASSWORD` | Yes | `null` | Shared Redis password when authentication is enabled |
| `REDIS_DB` | No | `0` (`config/database.php`) | Redis database index for `default`, `media_keyring`, and `denylist` connections |
| `REDIS_URL` | Yes (if credentials included) | Unset in PHP, `redis://redis:6379/0` in `compose.yaml` (`gateway`) | Optional full Redis connection URL |
| `DENY_LIST_KEY` | No | `envai-auth:denied-jti` | Redis set key storing revoked API-key `jti` values (must match between PHP and Go) |
| `EDGE_ADDRESS` | No | `:80` (`infra/edge/Caddyfile`) | Listen address for the Caddy edge proxy |
| `CONTROL_UPSTREAM` | No | `control-plane:80` | Upstream control-plane `host:port` for the Caddy edge proxy |
| `EXECUTION_UPSTREAM` | No | `gateway:8081` | Upstream execution-plane `host:port` for the Caddy edge proxy |

## Core execution-plane (Go gateway) and model catalog settings

These variables configure the Go gateway (`apps/execution-plane/cmd/gateway`, `internal/auth`, `internal/subagent`, `internal/orchestrator`, `internal/chat`, `internal/trace`, `internal/usage`) and control-plane model catalog sync (`apps/control-plane/config/envai.php`):

| Variable | Secret | Default in code | Compose value (`gateway`) | Purpose |
| --- | --- | --- | --- | --- |
| `GATEWAY_ADDR` | No | `:8081` | `:8081` (hardcoded) | HTTP listen address for `cmd/gateway` |
| `DATABASE_URL` | Yes | `postgres://localhost:6432/postgres?sslmode=disable` | `postgres://${DB_USERNAME:-sail}:${DB_PASSWORD:-secret}@pgbouncer:6432/${DB_DATABASE:-laravel}?sslmode=disable` (hardcoded) | PostgreSQL DSN for the Go gateway (must route through PgBouncer `:6432` in transaction mode) |
| `REDIS_ADDR` | No | `localhost:6379` | Unused when `REDIS_URL` is set | Redis `host:port` used by Go when `REDIS_URL` is empty |
| `EXECUTION_USAGE_REDIS_PREFIX` | No | None (required at startup) | `envai:local:execution-usage` (hardcoded) | Deployment-unique Redis hash-tag prefix (`1..128` chars matching `^[A-Za-z0-9][A-Za-z0-9:_-]{0,127}$`); probed with write/delete at startup |
| `JWKS_URL` | No | `http://control-plane/.well-known/jwks.json` | `http://control-plane/.well-known/jwks.json` (hardcoded) | Control-plane Ed25519 JWKS endpoint (cached for 5 minutes) |
| `JWKS_REFRESH_COOLDOWN` | No | `10s` | `10s` (code default) | Minimum interval between unknown-`kid` JWKS refetch attempts |
| `DENY_CACHE_MAX_ENTRIES` | No | `10000` | `10000` (code default) | Maximum positive `jti` revocation verdicts cached in gateway memory (10s TTL) |
| `COMPLETION_BODY_LIMIT` | No | `1048576` (1 MiB) | `1048576` (code default) | Maximum JSON request body size in bytes on gateway POST endpoints |
| `OPENROUTER_API_KEY` | Yes | Empty | `${OPENROUTER_API_KEY:-}` | Server-side OpenRouter API key used by `models:sync-openrouter` (PHP) and live turns/classifications (Go) |
| `OPENROUTER_BASE_URL` | No | `https://openrouter.ai/api/v1` | `${OPENROUTER_BASE_URL:-https://openrouter.ai/api/v1}` | Base URL for OpenRouter chat and model catalog requests |
| `OPENROUTER_ACCOUNT_ID` | No | `default` | `${OPENROUTER_ACCOUNT_ID:-default}` | Account identifier recorded on usage ledger invocations |
| `SUBAGENT_DEPTH` | No | `1` | `${SUBAGENT_DEPTH:-1}` | Maximum delegation nesting depth (`1` allows `orchestrator -> subagent` only; must be `>= 1`) |
| `CHAT_COMPACTION_THRESHOLD` | No | `0.65` (Go fallback) | `${CHAT_COMPACTION_THRESHOLD:-0.65}` (Compose fallback) | Fraction (`(0, 1]`) of the selected model’s `models.context_length` that triggers context compaction; history is never silently sliced. To change it, export a valid fraction in the shell or deployment environment (not the secrets-only `.env`), then recreate the gateway with `make gateway` |
| `CHAT_IDLE_EVICT` | No | `24h` | `24h` (code default) | Idle duration before a resident chat is evicted from gateway memory |
| `CHAT_TRACE_QUEUE` | No | `4096` | `4096` (code default) | Bounded async queue capacity for `chat_events` trace persistence |
| `CHAT_TRACE_FLUSH_INTERVAL` | No | `250ms` | `250ms` (code default) | Flush interval for the async `chat_events` writer |
| `CHAT_TRACE_BATCH` | No | `64` | `64` (code default) | Maximum events written per flush cycle |
| `CHAT_TRACE_WRITE_TIMEOUT` | No | `5s` | `5s` (code default) | Per-insert timeout for `chat_events` persistence |
| `ENVAI_CHAT_EVENT_RETENTION_DAYS` | No | `30` (`config/envai.php`) | `30` (code default) | Days before `PruneChatEvents` deletes old `chat_events` rows |
| `ENVAI_CHAT_CONTEXT_RETENTION_DAYS` | No | `14` (`config/envai.php`) | `14` (code default) | Days before `PruneChatContexts` deletes inactive `chat_contexts` rows |
| `ENVAI_PASSWORD_RESET_URL` | No | `null` (`config/envai.php`) | Unset | Optional frontend URL prefix for password reset emails |
| `ENVAI_INVITATION_EXPIRY_DAYS` | No | `7` (`config/envai.php`) | `7` (code default) | Days before a pending company invitation expires |
| `ENVAI_INVITATION_LANDING_URL` | No | `<APP_URL>/invitations/accept` | Code default | Frontend landing URL included in company invitation emails |
| `ENVAI_CLEANUP_DEADLINE_SECONDS` | No | `60` (`config/envai.php`) | `60` (code default) | Seconds before an open `content_cleanup_intents` row emits a `content_cleanup_overrun` warning |
| `ENVAI_REPORTING_MAX_DAYS` | No | `90` (`config/envai.php`) | `90` (code default) | Maximum date window (`from`..`to`) on project/company usage and project log queries (`ENVAI_REPORTING_DEFAULT_DAYS=30`, `ENVAI_REPORTING_PER_PAGE=31`, `ENVAI_REPORTING_MAX_PER_PAGE=90`, `ENVAI_REPORTING_MAX_LOG_PER_PAGE=100`) |
| `ENVAI_MODEL_CATALOG_CONNECT_TIMEOUT` | No | `5` (`config/envai.php`) | `5` (code default) | Connect timeout in seconds for `models:sync-openrouter` |
| `ENVAI_MODEL_CATALOG_TIMEOUT` | No | `30` (`config/envai.php`) | `30` (code default) | Request timeout in seconds for `models:sync-openrouter` |
| `ENVAI_MODEL_CATALOG_MAX_ATTEMPTS` | No | `3` (`config/envai.php`) | `3` (code default) | Retry attempts for `models:sync-openrouter` (with `ENVAI_MODEL_CATALOG_RETRY_DELAY_MS=250` and `ENVAI_MODEL_CATALOG_MAX_RETRY_AFTER=30`) |
| `ENVAI_MODEL_CATALOG_SHRINK_PERCENT` | No | `20` (`config/envai.php`) | `20` (code default) | Catalog shrink guard threshold percentage during sync (`ENVAI_MODEL_CATALOG_PAGE_SIZE=500`, `ENVAI_MODEL_CATALOG_MAX_PAGES=20`) |
| `ENVAI_MODEL_CATALOG_LOCK_KEY` | No | `envai:model-catalog:openrouter-sync` | Code default | Cache lock key preventing concurrent model catalog syncs (`ENVAI_MODEL_CATALOG_LOCK_SECONDS=900`) |

## Optional subsystem settings

The groups below are optional for minimal text-only agent teams. Configure them only when enabling the corresponding capability.

### Workspace fake filesystem (`FAKESYSTEM_*`)

Defined in `apps/control-plane/config/envai.php` and `apps/execution-plane/internal/fakesystem/config.go`:

| Variable | Secret | Default | Purpose |
| --- | --- | --- | --- |
| `FAKESYSTEM_API_URL` | No | Empty | Base URL of the `fake-filesystem-for-agents` HTTP service; when empty, the Go gateway uses a non-durable, isolated in-memory filesystem per chat |
| `FAKESYSTEM_HTTP_TIMEOUT` | No | `30` (PHP seconds) / `30s` (Go duration) | Timeout per HTTP call to the fake filesystem service |
| `FAKESYSTEM_MAX_CONTENT_BYTES` | No | `1048576` | Control-plane read/write content byte cap (alongside `FAKESYSTEM_MAX_LINES=1000`, `FAKESYSTEM_MAX_MEMORY_CHARS=12000`, `FAKESYSTEM_MAX_ENTRIES=500`, `FAKESYSTEM_MAX_BINARY_BYTES=10485760`) |

### Sandboxed code execution and tool pricing (`SPRITES_*`, `SPRITE_*`, `TOOL_CALL_USD`)

Defined in `apps/execution-plane/internal/sprites/config.go` and `apps/execution-plane/internal/completions/pricing.go`:

| Variable | Secret | Default | Purpose |
| --- | --- | --- | --- |
| `SPRITES_TOKEN` | Yes | Empty | Bearer token for Fly.io Sprites; required only when subagents invoke `execute` |
| `SPRITES_API_URL` | No | `https://api.sprites.dev` | Fly.io Sprites API base URL |
| `SPRITE_ORG` | No | `personal` | Fly.io organization identifier |
| `SPRITES_HTTP_TIMEOUT` | No | `120s` | Per-request timeout for Sprite execution calls |
| `SPRITE_CPU_USD_PER_HOUR` | No | `0.0385` | Hourly CPU rate used in completion cost calculation |
| `SPRITE_RAM_USD_PER_GB_HOUR` | No | `0.021875` | Hourly RAM GB rate used in completion cost calculation |
| `TOOL_CALL_USD` | No | `0.001` | Flat USD rate per tool invocation in completion cost calculation |

### Client tool request signing (`EXECUTION_SIGNING_KEK`)

Defined in `apps/control-plane/config/services.php` and `apps/execution-plane/internal/gateway/router.go`:

| Variable | Secret | Default | Purpose |
| --- | --- | --- | --- |
| `EXECUTION_SIGNING_KEK` | Yes | Empty | Base64-encoded 32-byte key-encryption key used to wrap and unwrap Ed25519 signing keys in `signing_keys`; when unset or invalid, the gateway starts with client-tool signing disabled and fails closed (`ErrSignerNotConfigured`) if a turn invokes a client tool |

Set `EXECUTION_SIGNING_KEK` before the control plane creates signing keys, or wrap keys that already exist by running `make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="envai:rewrap-signing-keys"` (or `php artisan envai:rewrap-signing-keys` inside the `control-plane` container; add `--force` only to recreate existing envelopes, not for normal provisioning). After the control plane has the value, recreate the `gateway` container so it reads the same KEK. Provide the value through your secret manager or root `.env`, never as a literal in a command line.

After provisioning, key rotation, or a database restore, verify the gateway signing configuration inside the `gateway` container or environment:

```bash
podman compose exec gateway /usr/local/bin/gateway check-client-tool-signing
```

This command runs offline from any LLM, fails closed (exiting nonzero on a missing or invalid `EXECUTION_SIGNING_KEK`, a missing or corrupt active envelope in `signing_keys`, or an unavailable or mismatched JWKS key), and outputs stage-only diagnostics without exposing keys, signatures, or connection strings. It checks gateway configuration, envelope decryption, Ed25519 signing, and JWKS public-key verification, but it does not prove end-to-end client-tool delivery during a turn.

### Opt-in PII anonymization (`PII_*`)

Defined in `apps/execution-plane/internal/gateway/pii.go` and `apps/control-plane/config/pii.php`. In the standalone Go binary, opt-in anonymization is cleanly disabled without a warning when `PII_API_URL`, `PII_API_TOKEN`, and `PII_DICTIONARY_KEK` are all empty. In local development, root `compose.yaml` always starts the internal `pii` service (`envai-pii:local`, built from `${PII_BUILD_CONTEXT:-../envai-pii}`, with no Compose profile and no published host port) on a dedicated internal network shared with `gateway`, sets `PII_API_URL` on `gateway` to `${PII_API_URL:-http://pii:5005}`, and has no hard startup `depends_on` from `gateway` to `pii`. Because `.env.example` leaves `PII_API_TOKEN` and `PII_DICTIONARY_KEK` blank and nothing auto-generates them, a newly started local `gateway` sees a populated `PII_API_URL` with empty secrets, logs `PII anonymization opt-in disabled: invalid configuration`, and keeps opt-in disabled (`anonymize: false` or omitted turns make zero calls to `pii`, and `anonymize: true` fails closed with `503 pii_unavailable`) until both secrets are configured in root `.env`.

| Variable | Secret | Default in code | Compose value | Consumers | Purpose |
| --- | --- | --- | --- | --- | --- |
| `PII_API_URL` | No | Empty | `${PII_API_URL:-http://pii:5005}` | `gateway` | Base URL of the private PII analysis service (the gateway appends `/api/v1/analyses`). Local Compose defaults to `http://pii:5005` on the dedicated internal network; production deployments set the operator's private analyzer URL |
| `PII_API_TOKEN` | Yes | Empty | `${PII_API_TOKEN:-}` | `gateway`, `pii` | Shared bearer token authenticating `gateway` requests to `pii` (`POST /api/v1/analyses`); must be set manually in `.env` before opt-in works |
| `PII_DICTIONARY_KEK` | Yes | Empty | `${PII_DICTIONARY_KEK:-}` | `gateway` | Base64 of 32 bytes; AES-256-GCM key for `pii_dictionary_scopes` and `pii_dictionary_turns` (read only by `gateway`, never passed to `pii`); must be set manually in `.env` before opt-in works |
| `PII_DICTIONARY_KEY_ID` | No | `v1` | `${PII_DICTIONARY_KEY_ID:-v1}` | `gateway` | Identifier of the active key |
| `PII_DICTIONARY_PREVIOUS_KEYS` | Yes | Empty | `${PII_DICTIONARY_PREVIOUS_KEYS:-}` | `gateway` | Optional JSON object of retired key IDs to base64 32-byte keys, used by `gateway` to decrypt older envelopes during rotation |
| `PII_DICTIONARY_RETENTION_DAYS` | No | `14` | `${PII_DICTIONARY_RETENTION_DAYS:-14}` | `gateway`, `control-plane`, `queue-worker`, `scheduler` | Retention in days (`>= 1`); the daily `PrunePiiDictionaries` job deletes expired rows |
| `PII_ANALYSIS_TIMEOUT` | No | `90s` | `${PII_ANALYSIS_TIMEOUT:-90s}` | `gateway` | Per analysis HTTP call timeout (`> 0`, at most `5m`) |
| `PRIVACY_APPROVED_BUDGETMIND_PROJECT_ID` | No (operator-private config) | Empty (disabled) | `${PRIVACY_APPROVED_BUDGETMIND_PROJECT_ID:-}` | `gateway` | Server-owned switch for the single approved BudgetMind read-tool exception; see [Approved BudgetMind project exception](#approved-budgetmind-project-exception) below |

`.env.example` lists only blank secrets (`PII_API_TOKEN`, `PII_DICTIONARY_KEK`, `PII_DICTIONARY_PREVIOUS_KEYS`); Compose supplies the non-secret defaults (`PII_API_URL`, `PII_DICTIONARY_KEY_ID`, `PII_DICTIONARY_RETENTION_DAYS`, `PII_ANALYSIS_TIMEOUT`, and the host-side build context `${PII_BUILD_CONTEXT:-../envai-pii}`). Only `PII_API_TOKEN` is shared between `gateway` and `pii`; `PII_DICTIONARY_KEK` and `PII_DICTIONARY_PREVIOUS_KEYS` are passed exclusively to `gateway`. Size limits (`10000` dictionary entries, `4096` characters per original, `1048576` aggregate characters, `8 MiB` protected bodies, `100000` characters per analyzer call) are code constants, so Laravel `pii.dictionary.*` values do not raise the Go limits. Back up `PII_DICTIONARY_KEK` separately from PostgreSQL and Redis. See [Opt-in PII anonymization](../guides/pii-anonymization.md) for the activation order and [Production deployment](../self-hosting/deployment.md) for the PostgreSQL grants.

#### Approved BudgetMind project exception

`PRIVACY_APPROVED_BUDGETMIND_PROJECT_ID` is private, server-owned operator configuration only: set it in the deployment environment (or the root `.env` that Compose interpolation reads), never from a client, model output, tool name or kind, or serialized state. The canonical `gateway` service in `compose.yaml` interpolates `${PRIVACY_APPROVED_BUDGETMIND_PROJECT_ID:-}`, so the exception is default-off until an operator explicitly configures a project. The value must be exactly one strict `prj_<ulid>` project id (surrounding whitespace is trimmed); the gateway validates it at startup and fails closed on any other shape. At turn time it is confirmed against the trusted authenticated turn scope, so an identically named client tool in any other project receives no exception.

When configured, the exception covers only bounded protected display buffering for the authenticated user: in a protected turn, genuine foreground parent/child display text is fully buffered under the code bound (`pii.MaxRequestBytes`, 8 MiB), validated for UTF-8, size, and unsafe binary forms before any chunk is published, and only then shown to the authorized authenticated chat audience; unknown, malformed, or trailing bracket literals (such as `[wide_header_1]` or an unmapped `[EMAIL_999]`) are ordinary display text and are shown unchanged, while known-placeholder validation remains in force for tool-call arguments and every model-bound context. Over-bound or invalid buffered text fails closed with nothing published. Title generation, compaction, detached and background delegates, and reasoning or other destinations keep masking.

The exception does not apply to model-inbound content: everything sent back to the model (later history, tool outputs, compaction, and title generation) still passes the provider-bound anonymization boundary, except that only known bounded paging fields of a proposal verified in the same trusted project may skip semantic scanning in later in-turn history, via unexported provenance. Restored or imported history cannot mint that provenance (a serialized and restored tool call loses its mark and keeps full scanning), and unverified, other-kind, and cross-project history keeps full scanning.

For a verified approved proposal, the gateway accepts only a bounded supported-provider tool call id (`call_` or `toolu_` prefix, ASCII alphanumeric suffix), rejects repeated provider ids within one response, and mints one opaque gateway correlation token per call. That token replaces the provider id in both the protected assistant copy and the protected tool result copy bound for history and later model requests, so the original provider id never reaches durable history, the next prompt, or diagnostics. The signed client-tool dispatch is unchanged: it still carries the original approved arguments and its own broker-generated signed call id. Re-keying is safe for OpenRouter because chat completion requests are stateless: the next request simply echoes the assistant `tool_calls` id and the matching tool `tool_call_id` supplied by the gateway, and OpenRouter does not require that id to match a server-side issued call. The assistant and tool copies stay linked by the same opaque token within the turn, and both marks are bound to the exact project, turn, and approved tool; the result mark carries no raw arguments.

Setting this variable does not promote any pre-existing diagnostic artifact to user-visible output: the older `pii_protection_failed` log diagnostic stays log-only, and no such promotion is done or claimed by this activation path.

### Web search, image generation, media custody, and S3 storage

Defined in `apps/execution-plane/internal/orchestrator/exa.go`, `apps/control-plane/config/services.php`, `apps/control-plane/config/envai.php`, and `apps/control-plane/config/filesystems.php`:

- **Web search (Go execution plane)**: `EXA_API_KEY` (or fallback alias `EXA_API_TOKEN`) enables the `websearch` and `webfetch` tools against Exa. When unset, invoking those tools returns a structured `exa_not_configured` error without blocking gateway startup.
- **Image generation providers (PHP control plane)**: `REPLICATE_API_TOKEN` (`REPLICATE_BASE_URL=https://api.replicate.com/v1`, `REPLICATE_WEBHOOK_SECRET`), `VERTEX_AI_API_KEY`, `OPENAI_API_KEY` (`OPENAI_BASE_URL=https://api.openai.com`), `FAL_API_KEY` (`FAL_BASE_URL=https://queue.fal.run`, `FAL_WEBHOOK_USER_ID`, `FAL_WEBHOOK_JWKS_CACHE_TTL=86400`, `FAL_WEBHOOK_TIMESTAMP_TOLERANCE=300`, `FAL_WEBHOOK_VERIFICATION_TIMEOUT=10`), `BLACK_FOREST_LABS_API_KEY` (`BLACK_FOREST_LABS_BASE_URL=https://api.bfl.ai`, `BLACK_FOREST_LABS_WEBHOOK_SECRET`), `RECRAFT_API_KEY` (`RECRAFT_BASE_URL=https://external.api.recraft.ai`), and `BYTEPLUS_API_KEY` (`BYTEPLUS_BASE_URL=https://ark.ap-southeast.bytepluses.com/api/v3`). A new image generation requires every provider in its primary and fallback chain to have its credential, webhook binding where applicable, and a valid HTTP base URL, plus `APP_URL` for asynchronous callback URLs. Otherwise it fails closed with `503 provider_configuration_error` before a reservation or provider request. See [image generation](../guides/image-generation.md#provider-readiness-and-configuration).
- **Generation-scoped media encryption and journal leases (`config/envai.php`)**: `ENVAI_MEDIA_ENCRYPTION_ENABLED` (`false`), `ENVAI_MEDIA_KEY_CONNECTION` (`media_keyring`), `ENVAI_MEDIA_KEY_PREFIX` (`envai:media:key:`), `ENVAI_MEDIA_LOOKUP_SECRET` (secret HMAC key for media identifier lookup), `ENVAI_MEDIA_STORAGE_PREFIX` (`media/v1/local`), `ENVAI_MEDIA_JOURNAL_WRITE_LEASE_SECONDS` (`300`), `ENVAI_MEDIA_JOURNAL_RECLAIM_LEASE_SECONDS` (`120`), `ENVAI_MEDIA_JOURNAL_PENDING_GRACE_SECONDS` (`900`), `ENVAI_MEDIA_JOURNAL_RECLAIM_BATCH` (`50`), `ENVAI_MEDIA_JOURNAL_RECLAIM_OVERLAP_MINUTES` (`30`), and `ENVAI_IMAGE_UPLOAD_QUOTA_LOCK_SECONDS` (`60`).
- **Private S3 storage (`config/filesystems.php`)**: `FILESYSTEM_DISK` (`local`), `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_DEFAULT_REGION` (`us-east-1`), `AWS_BUCKET`, `AWS_URL`, `AWS_ENDPOINT`, `AWS_USE_PATH_STYLE_ENDPOINT` (`false`), `AWS_MUP_THRESHOLD` (`67108864`), `AWS_MAX_RETRIES` (`2`), `AWS_CONNECT_TIMEOUT` (`5`), and `AWS_REQUEST_TIMEOUT` (`30`).

### Chat attachments and native originals (`CHAT_ATTACHMENTS_*`)

Defined in `apps/control-plane/config/chat_attachments.php`, the Go attachment client, and the gateway capability map. Native uploads need private storage and the internal resolver, not a conversion queue. Legacy converted records keep using the existing conversion providers. See [chat attachments](../guides/chat-attachments.md) for the behavior and the full limit table.

| Variable | Secret | Default | Purpose |
| --- | --- | --- | --- |
| `CHAT_ATTACHMENTS_ENABLED` | No | `false` | Enables attachment endpoints, preparation and the `chat_attachments` and `chat_attachment_originals` features |
| `CHAT_ATTACHMENTS_CONTROL_URL` | No | `http://control-plane` | Internal control-plane base URL used by the gateway resolver |
| `CHAT_ATTACHMENTS_SERVICE_TOKEN` | Yes | Empty | Shared internal bearer token for preparation and accepted-content resolution |
| `CHAT_ATTACHMENTS_DISK` | No | `s3` | Private storage disk for originals and accepted snapshots |
| `CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES` | No | `20971520` | Per-file native transport limit |
| `CHAT_ATTACHMENTS_MAX_TOTAL_ORIGINAL_BYTES` | No | `25165824` | Total native original bytes in one provider request |
| `CHAT_ATTACHMENTS_RETENTION_DAYS` | No | `14` | Accepted private snapshot retention |
| `CHAT_ATTACHMENTS_DOCX_PDF_URL` | No | `http://docx-renderer:3000` on `protected-ocr-worker` when unset | Trusted internal base URL of the isolated LibreOffice renderer. Only `protected-ocr-worker` receives it from Compose and shares the internal `docx-renderer-internal` network with `docx-renderer`; an explicit empty value disables DOCX to PDF rendering and fails closed. Start the renderer with the `docx-pdf` profile alongside `protected-ocr-worker`, for example `docker compose --profile docx-pdf up -d docx-renderer protected-ocr-worker` |
| `CHAT_ATTACHMENTS_DOCX_PDF_TIMEOUT_SECONDS` | No | `120` | Bounded renderer request timeout in seconds |
| `CHAT_ATTACHMENTS_DOCX_PDF_MAX_INPUT_BYTES` | No | `5242880` | Maximum staged DOCX bytes sent to the renderer; keep the renderer `API_BODY_LIMIT` at least this large plus multipart overhead |
| `CHAT_ATTACHMENTS_DOCX_PDF_MAX_OUTPUT_BYTES` | No | `67108864` | Maximum streamed renderer PDF bytes accepted before the transfer aborts |

### Smidja client inference simulation (`SMIDJA_PLAN_SIMULATION_*`)

Defined in `apps/execution-plane/internal/gateway/client_inference.go`. Disabled by default; intended only for TLS or loopback local simulator testing against an exact disposable project without real OpenAI or ChatGPT Plan tokens. Note that `compose.yaml` does not declare these variables on `gateway` or `gateway-dev`, so host shell `export` alone does not pass them into containers unless declared or injected. See [Smidja client inference simulator](../guides/smidja-simulator.md) for local setup and exclusions.

| Variable | Secret | Default | Purpose |
| --- | --- | --- | --- |
| `SMIDJA_PLAN_SIMULATION_ENABLED` | No | `false` | Enables `GET /api/v1/atp/v3/chats/{chat_id}/client-inference` and project-scoped `smidja_client_inference_simulation` when set literally to `true` alongside valid project ID and device SHA-256 values |
| `SMIDJA_PLAN_SIMULATION_PROJECT_ID` | No | `""` | Exact disposable canonical project ID (`prj_<26-char ULID>`) permitted to see `smidja_client_inference_simulation` and connect to `client-inference` |
| `SMIDJA_PLAN_SIMULATION_DEVICE_SHA256` | No (digest) | `""` | Comma-separated lowercase 64-character hex SHA-256 digest(s) of the ASCII unpadded base64url-encoded 32-byte `X-Envai-Simulator-Device` secret |

### Chat cron scheduling and wakeups (`ENVAI_CRON_SERVICE_SECRET`, `CHAT_CRON_*`, `CRON_*`)

Defined in `apps/control-plane/config/envai.php` (`crons` section) and `apps/execution-plane/internal/cron/client.go`. See [docs/envai-aaas-cron.md](../envai-aaas-cron.md) for the scheduling contract, project and API-key provenance rules, and deployment steps:

| Variable | Secret | Default | Purpose |
| --- | --- | --- | --- |
| `ENVAI_CRON_SERVICE_SECRET` | Yes | Empty | Shared raw ASCII secret (`>= 32` bytes) used for HMAC-SHA256 signing and verification on `/internal/v1/crons/*` between control plane (`control-plane`, `scheduler`, `queue-worker`) and Go `gateway`; when unset or shorter than 32 bytes, both planes fail closed with `503` |
| `CHAT_CRON_MAX_DURATION_DAYS` | No | `30` (`config/envai.php`) | Maximum schedule horizon in days (`created_at + CHAT_CRON_MAX_DURATION_DAYS`, positive integer, exported via `compose.yaml`) |
| `CHAT_CRON_TERMINAL_RETENTION_DAYS` | No | `30` (`config/envai.php`) | Days before `chat-crons:scan` prunes terminal `chat_cron_occurrences` metadata rows |
| `CRON_GATEWAY_URL` | No | `http://gateway:8081` (`config/envai.php`) | Internal Go gateway base URL called by Laravel occurrence delivery jobs |
| `CRON_CONTROL_PLANE_URL` | No | `http://control-plane` (`internal/cron/client.go`) | Internal control-plane base URL called by Go for the native `cron` tool and occurrence resolution/admission |

### Managed wiki, Decisions classifier, and document conversion (`WIKI_*`, `MISTRAL_API_KEY`, `ELEVENLABS_API_KEY`)

Defined in `apps/execution-plane/internal/gateway/wiki.go`, `apps/control-plane/config/wiki.php`, and `apps/control-plane/config/wiki_conversion.php`. See [Wiki V1 integration](../wiki.md), [Wiki document conversion](../wiki-conversion.md), [apps/execution-plane/README.md](../../apps/execution-plane/README.md), and [ScaleDown wiki classifier](../../apps/execution-plane/docs/scaledown-classifier-validation.md) for deployment gates:

| Variable | Secret | Default | Consumer and behavior |
| --- | --- | --- | --- |
| `WIKI_ENABLED` | No | `false` | Enables managed wiki endpoints in PHP and the background wiki worker in Go |
| `WIKI_ORIGINAL_SOURCES_ENABLED` | No | `false` (`compose.yaml` for `control-plane` and `gateway`, `.env.example`) | Shared non-secret switch for originals-only Wiki source staging (`processing=original`) while `WIKI_ENABLED=false`. It needs no new token or credential. It does not start the Go wiki worker, the fake filesystem companion, an external provider or the model catalog, and it does not change `WIKI_ENABLED`, so full Wiki behavior is unchanged. The gateway advertises `wiki_original_sources` on contract 3 only, when `WIKI_ENABLED=true` or `WIKI_ORIGINAL_SOURCES_ENABLED=true`; set the literal lowercase `true`, because the gateway accepts only that exact value. Originals stay in the private `WIKI_SOURCE_DISK` (default `s3`), keep the existing project and workspace guard, add no Wiki download extension, and create no conversion job, queue work, indexing, usage scope or provider call, so staging spends nothing |
| `WIKI_CONTROL_PLANE_URL` | No | `http://control-plane` (`.env.example` / `compose.yaml`) | Internal control-plane base URL called by the Go wiki worker (required when `WIKI_ENABLED=true`) |
| `WIKI_SERVICE_TOKEN` | Yes | Empty | Shared internal bearer token authenticating Go wiki worker requests to `/api/v1/internal/wiki/*` |
| `WIKI_FFS_API_URL` | No | Falls back to `FAKESYSTEM_API_URL` | Control-plane fake-filesystem base URL in `config/wiki.php` |
| `WIKI_FFS_SERVICE_TOKEN` | Yes | Empty | Control-plane service token for managed fake-filesystem calls (`WIKI_FFS_TIMEOUT=20`) |
| `FAKESYSTEM_MANAGED_TOKEN` | Yes | Empty | Go wiki worker token for managed retrieval and inbox filesystem calls |
| `FAKESYSTEM_OUTBOX_TOKEN` | Yes | Empty | Go wiki worker token for managed outbox filesystem calls |
| `WIKI_SUPERVISOR_MODEL` | No | Empty (required when `WIKI_ENABLED=true`) | Model ID for the managed inbox category leader (`new_category` files only) and the `outbox` supervisor (set via Compose/shell, not `.env`) |
| `WIKI_SUBAGENT_MODEL` | No | Empty (required when `WIKI_ENABLED=true`) | Model ID for the delegated `outbox` child and the fallback for any blank `WIKI_INBOX_PROPOSER_*_MODEL` slot (set via Compose/shell, not `.env`) |
| `WIKI_INBOX_PROPOSER_1_MODEL`, `WIKI_INBOX_PROPOSER_2_MODEL`, `WIKI_INBOX_PROPOSER_3_MODEL` | No | In code, blank inherits the resolved `WIKI_SUBAGENT_MODEL`; root `compose.yaml` and the authorized Swarm source set each to `openai/gpt-6-luna` | Independent model IDs for the three parallel, tool-free category proposers used only for `new_category` inbox files. The initial call always attempts all three with stable slot identity, and at least two valid proposals are required. Only a later explicit leader request can retry a failed, retry-eligible slot with the same model, within `WIKI_FILE_MAX_ATTEMPTS` and `WIKI_FILE_TIMEOUT`; there is no fallback, replacement, critique, or peer round. A failed call may still have been charged for an unknown amount. Each slot is a literal in Compose, not a shell or `.env` override placeholder, and is edited on its own. Changing one slot does not affect its siblings, the leader, outbox, the classifier, or summaries. Ordinary chat Team and Agent definitions are not used. The request ID stays as configured, and the existing usage layer records the actual served model |
| `WIKI_MAINTENANCE_MODEL` | No | Empty | Legacy fallback model ID used independently for `WIKI_SUPERVISOR_MODEL` or `WIKI_SUBAGENT_MODEL` when either is blank (proposer slots then inherit the resolved subagent model if blank) |
| `WIKI_DECISIONS_MODEL` | No | `openai/gpt-6-luna-decisions` | Model ID sent to `OPENROUTER_DECISIONS_URL` (`https://openrouter.ai/api/alpha/decisions`) for `wiki_query_category_index` and source classification; synced into `models` by `models:sync-openrouter` (`GET /models/user` with `output_modalities=all`, keeping `"text"` or `"decisions"` locally) for internal Decisions quoting without exposing Decisions-only rows in `GET /api/v1/models` or Chat selection |
| `WIKI_SUMMARY_MODEL` | No | `scaledown/summarize` | Fixed approved model ID for per-file inbox catalog descriptions in PHP (`config/wiki.php`, `SourceSummaryService`) and Go (`internal/gateway/wiki.go`, `orchestrator.SummaryRunner`). Must equal `scaledown/summarize` (`<= 255` chars) and match stored checkpoints; any other value or PHP/Go mismatch fails closed (`summary_configuration_invalid`, `summary_binding_mismatch`). Calls use non-streaming plain-text Chat with no `tools`, `response_format`, or truncation and a dedicated purpose-scoped `provider.only: ["scaledown"]`, `allow_fallbacks: false` policy without changing ordinary Chat or Decisions routing |
| `WIKI_SUMMARY_PROMPT_VERSION` | No | `wiki-summary-v2` | Non-empty prompt version identifier (`1..64` chars) bound into each new `wiki_operation_files.source_summary` checkpoint in PHP and Go. Existing `ready` `wiki-summary-v1` checkpoints are reused without inference and keep their stored prompt version, model, hash, and text; existing `submitting`, `failed`, and `outcome_unknown` checkpoints are never reset or reinvoked because the configured policy changed. PHP accepts `wiki-summary-v1`, `wiki-summary-v2`, and the configured version only; completing or failing an in-flight checkpoint uses its stored binding, and wrongly supplied bindings or a fresh begin that does not match the active configuration fail closed (`summary_binding_mismatch`) |
| `WIKI_SUMMARY_MAX_INPUT_BYTES` | No | `4194304` (4 MiB) | Maximum complete source UTF-8 byte length accepted by Go `SummaryRunner` (`1..67108864`); oversized sources fail with `summary_input_too_large` without truncation |
| `WIKI_SUMMARY_MAX_DESCRIPTION_CHARS` | No | removed | Obsolete. Current runtimes no longer read it, so it can be removed or ignored in existing environments. It is not replaced by another character limit: complete valid summary text, including paragraph breaks and outer whitespace, is stored verbatim, while empty, non-UTF-8, NUL, tool-call, and missing-provenance outputs are still rejected |
| `WIKI_FILE_MAX_ATTEMPTS` | No | `3` (`compose.yaml` and code default; accepted `1..10`) | Per-file managed attempt cap. For the inbox category team it is also the per-proposer-slot cap including the initial call, and it bounds the leader step count |
| `WIKI_FILE_TIMEOUT` | No | `3m` (`compose.yaml` and code default; positive duration up to `1h`) | Per-file deadline. For the inbox category team it is the total team deadline, and the leader can end with a technical error if the deadline stops it from reporting |
| `WIKI_OPERATION_LEASE` | No | `90s` (minimum `6s`) | Go wiki worker PostgreSQL operation lease duration (`WIKI_LEASE_SECONDS=90` in PHP) |
| `WIKI_POLL_INTERVAL` | No | `1s` | Go wiki worker queue poll interval |
| `WIKI_DECISIONS_MAX_INPUT_BYTES` | No | `8388608` (8 MiB) | Maximum serialized input bytes per Decisions request |
| `WIKI_QUERY_THRESHOLD` | No | `0.5` | Relevance probability threshold (`[0, 1]`) for `wiki_query_category_index` |
| `WIKI_SOURCE_DISK` | No | `s3` | Laravel filesystem disk used for uploaded wiki originals |
| `WIKI_WAITING_CAPACITY` | No | `20` | Maximum queued waiting operations per workspace (`WIKI_INBOX_BATCH_SIZE=25` retained as `batch_sizes.inbox` compatibility metadata and ignored by singleton inbox grouping, `WIKI_OUTBOX_BATCH_SIZE=10` for outbox batching, `WIKI_TECHNICAL_ATTEMPTS=3` for technical operation claims) |
| `MISTRAL_API_KEY` | Yes | Empty | Mistral API key for PDF/DOCX OCR (`mistral-ocr-4-1`), paired with `WIKI_MISTRAL_ACCOUNT_ID` and `WIKI_MISTRAL_MAX_DOCUMENT_BYTES` (`50000000`); submission requires configured API key and account ID values, checks the document byte bound, and requires an HTTPS document URL, with no manual limit-verification flag |
| `ELEVENLABS_API_KEY` | Yes | Empty | ElevenLabs API key for MP3/MP4 transcription (`scribe_v2`), paired with `WIKI_ELEVENLABS_ACCOUNT_ID`, `WIKI_ELEVENLABS_WEBHOOK_ID`, `WIKI_ELEVENLABS_WEBHOOK_SECRET`, `WIKI_ELEVENLABS_MAX_AUDIO_BYTES` (`1000000000`), `WIKI_ELEVENLABS_MAX_AUDIO_SECONDS` (`36000`), and `WIKI_ELEVENLABS_ENABLE_LOGGING` (`true`); submission requires non-empty API key, account ID, webhook ID, and HMAC secret strings and positive audio byte and duration bounds, with no manual limit-verification flag |
| `WIKI_CALLBACK_MAX_BYTES` | No | `8388608` | Maximum byte size for provider conversion callbacks (`WIKI_FFS_DOCUMENT_MAX_BYTES=67108864`, `WIKI_FFMPEG_BINARY=ffmpeg`, `WIKI_FFPROBE_BINARY=ffprobe`, `WIKI_PDFINFO_BINARY=pdfinfo`, `WIKI_QPDF_BINARY=qpdf`) |

Inbox admission marker: the existing `wiki_operations.retry_state` carries a metadata-only `InboxAdmitted` (`inbox_admitted`) map of file IDs, with no new table, schema, API, grant or setting. It is recorded durably after a valid bound-source read and before the first managed team provider call, and it blocks a new model call and source reread on reclaim of the same operation and file unless an already-applied category or RAW outcome is confirmed. The marker blocks only automatic whole-team replay on reclaim. It does not change the proposer quorum or the model settings above, and adds no automatic paid-call replay.

Leader reported problem: no new setting is involved. The leader alone has `report_problem(message)`, available after the initial attempts. It chooses a free-text reason from its observations rather than a fixed offline cause, and zero or one valid proposal is not an immediate hard abort. It ends the file as `failed` without creating a category or a RAW promotion, leaves the source available to a new explicit operation, and never fakes success. The report text must be nonempty, at most 2000 Unicode characters, and free of NUL. That limit does not apply to the full source or the prepared summary. The typed error, logs, and usage carry only the machine code `managed_inbox_reported_problem`. The report text is stored only in the nullable `wiki_operation_files.error_message` column and is exposed only as an optional top-level `reported_problems: [{file_id, message}]` on the owner `GET /api/v1/workspaces/{workspace_id}/wiki/operations/{operation_id}` response. The field is omitted when there is none, and it is absent from `POST` and non-owner responses. The message is a human report of what the leader observed, not a verified provider diagnosis. Free text never enters shared `phase_results`, webhook, usage, spool, event, or completion payloads. The existing terminal webhook keeps its static failed code, so consumers follow up with the owner `GET`. Schema scope: the admission marker itself adds no new schema. The reported-problem feature does add one new incremental Laravel migration for the nullable `wiki_operation_files.error_message` column, with a 2000 character length check on PostgreSQL. It must be applied before the updated consumers run, in a future release. This documentation change does not run or deploy it. Retries increase leader and slot call consumption, and each is a distinct metered intent with an unknown price kept `pending`, never zero. See the [three-proposer implementation plan](../../substrate/traces/plans/2026-10-25-inbox-category-proposal-team.md) for scoped verification and integration limits.

### Local subagent lab spike (`LAB_*`)

The isolated `/lab/v1` spike (`apps/execution-plane/cmd/subagent-lab` and `cmd/subagent-lab-load`) reads `LAB_BIND_ADDR`, `LAB_DATABASE_PATH`, `LAB_TEMPERATURE`, `LAB_MAX_OUTPUT_TOKENS`, `LAB_MAX_PROVIDER_CONCURRENCY`, `LAB_MAX_BACKGROUND_TASKS`, `LAB_MAX_QUEUED_BACKGROUND_TASKS`, `LAB_MAX_PENDING_EVENTS_PER_SESSION`, `LAB_MAX_DELEGATIONS_PER_TURN`, `LAB_PARENT_TIMEOUT`, `LAB_CHILD_TIMEOUT`, `LAB_PROVIDER_TIMEOUT`, `LAB_LIVE_MAX_REQUESTS`, `LAB_LIVE_MAX_COST_USD`, `LAB_PROVIDER_ORDER`, and `LAB_PROVIDER_ALLOW_FALLBACKS`. These variables apply only to the local lab binary and never affect the production gateway. See [docs/envai-aaas-subagent-lab.md](../envai-aaas-subagent-lab.md) for details.

The compaction window is resolved per turn from the selected model in `models.context_length`. `CHAT_CONTEXT_WINDOW_TOKENS` is no longer read. If the catalog window is missing, invalid, or unavailable, an enabled-compaction turn fails explicitly with `model_context_window_unavailable` before calling the provider.
