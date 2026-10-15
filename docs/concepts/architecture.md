# Architecture

Envai Teams separates configuration management from streaming turn execution across two application planes behind a single HTTP origin.

If you use an Envai-hosted service, you only interact with the external HTTP and Server-Sent Events (SSE) surface under `/api/v1` and `/api/v1/atp/v3`. The database, cache, and connection-pooling sections later on this page apply to engineers who self-host or contribute to the platform.

## What API consumers interact with

From an API client's perspective, a deployment exposes one `BASE_URL` and one authentication mechanism (`Authorization: Bearer envai_sk_<ulid><jwt>`):

```mermaid
flowchart LR
  Client[API client] -->|HTTPS /api/v1/*| Edge[Edge path router]
  Edge -->|CRUD, models, keys, JWKS| CP[Control plane - Laravel]
  Edge -->|/api/v1/atp/v3/* SSE and turn control| EP[Execution plane - Go gateway]
```

- Control-plane endpoints (`/api/v1/agents*`, `/api/v1/teams*`, `/api/v1/workspaces*`, `/api/v1/tools*`, `/api/v1/models*`, `/api/v1/api-keys*`, `/api/v1/images*`, `/.well-known/jwks.json`, and `/.well-known/wiki-webhook-jwks.json`) handle resource configuration, completion metadata reads, and key management. Workspace files and wiki operations live under `/api/v1/workspaces/{workspace_id}/files` and `/api/v1/workspaces/{workspace_id}/wiki`; there are no standalone `/api/v1/memory`, `/api/v1/wiki`, or `/api/v1/skills` CRUD endpoints.
- Execution-plane endpoints (`/api/v1/atp/v3/chats/{chat_id}/*` and `/api/v1/atp/v3/capabilities`) accept user messages, run the orchestrator and subagent loops, and stream ATP v3 events over SSE.
- Streaming bytes never pass through PHP. The edge proxy disables response buffering on execution routes so SSE frames flush immediately to the client.
- The canonical API prefix is `/api/v1`; the only public exceptions are the two JWKS documents served from the root origin under `/.well-known/`. Unprefixed `/v1` paths are rejected (`404 Not Found`) without redirects.

See [HTTP API reference](../reference/api.md) for the complete endpoint list and [Authentication reference](../reference/authentication.md) for token verification rules.

## Operator internals for self-hosted deployments

The sections below describe how the two planes share state inside a self-hosted cluster. For operational setup, read [Deployment](../self-hosting/deployment.md), [Configuration reference](../reference/configuration.md), and [Troubleshooting](../self-hosting/troubleshooting.md).

### Single PostgreSQL system and schema ownership

Both planes share a single PostgreSQL database system:

- The Laravel control plane (`apps/control-plane/`) connects directly to PostgreSQL (`pgsql:5432` in local Compose) and is the exclusive owner of database schema migrations (`apps/control-plane/database/migrations`).
- The Go execution gateway (`apps/execution-plane/`) connects through PgBouncer (`pgbouncer:6432` in transaction-pooling mode) using a restricted database role.
- Go never executes DDL or migrations. It performs scoped `SELECT`, `INSERT`, and `UPDATE` queries on execution, context, trace, and usage tables, plus a column-level `UPDATE (title, updated_at)` on `chats` when persisting a generated chat title.

### Stateless JWT validation and Redis revocation

API keys (`envai_sk_<ulid><jwt>`) are long-lived Ed25519-signed JWTs carrying a key ID (`kid`) and token ID (`jti`):

1. Laravel signs new API keys with the active Ed25519 private key and publishes the public verification keys at `GET /.well-known/jwks.json`.
2. When a request reaches the Go gateway, Go verifies the JWT signature against its cached JWKS copy without calling PHP on every request.
3. To enforce immediate revocation, Go checks a shared Redis denylist for the token's `jti` (falling back to the `api_keys` table when needed). When a user revokes a key in the control plane, Laravel records `revoked_at` in PostgreSQL and writes the `jti` to Redis.

### Shared non-persistent Redis

A single shared Redis instance runs without disk persistence (`--save "" --appendonly no`, `maxmemory-policy noeviction`) and serves three runtime roles:

- `jti` revocation denylist for API keys
- Ephemeral media-unwrapping keys with fixed TTLs for image generation workflows
- Execution-usage and terminal recovery spool keys under `EXECUTION_USAGE_REDIS_PREFIX` before PostgreSQL reconciliation (documented in [Execution usage and turn recovery](../execution-usage-recovery.md))

PostgreSQL (along with S3 for object storage) remains the only durable store in the cluster.

### Workspace filesystem and ephemeral code sandboxes

Runtime agents never issue direct SQL queries against database tables:

- Knowledge tools (`read`, `write`, `list`, and `stat` on `/wiki`, `/skills`, and `/MEMORY.md`) go through an internal HTTP filesystem client (`internal/fakesystem`). In local development without an external filesystem service (`FAKESYSTEM_API_URL` empty), the gateway falls back to an isolated in-memory filesystem per chat.
- Code execution (`execute`) runs inside on-demand Fly.io Sprites (`internal/sprites`). A delegated child agent opens one Sprite session when session support is available. Every `execute` call of that child reuses the same sandbox, and the session closes when the child finishes. If a session cannot be started, or the executor has no session support, each `execute` call falls back to a one-shot sandbox. Each call returns `stdout`, `stderr`, and `exit_code`. Sprites are ephemeral and start empty, so never treat them as durable storage.

## Next steps

- Learn how orchestrators, subagents, model cascades, and tool permissions work in [Agents and teams](agents-and-teams.md).
- Understand chat team binding, turn lifecycles, bounded replay, and usage accounting in [Chats and turns](chats-and-turns.md).
- Review operator topology requirements in [Deployment](../self-hosting/deployment.md).
