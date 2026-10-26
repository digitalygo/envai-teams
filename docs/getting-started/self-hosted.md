# Self-hosted overview

Use this guide when you are operating the Envai Teams stack yourself, either on a local workstation for development and API evaluation or on infrastructure you manage.

If Envai or another team already runs the service for you and gave you a service URL and API key, skip server setup and start at [Hosted quickstart](hosted.md).

## Choose between local evaluation and non-local deployment

Envai Teams separates local developer setup from shared or production-oriented deployment:

- Local workstation evaluation (`APP_ENV=local`): follow [Local installation](installation.md) to run PostgreSQL, Redis, PgBouncer, the Laravel control plane, the Go execution gateway, and the Caddy edge proxy in containers on a trusted Linux or macOS machine.
- Shared or non-local deployment: read [Deployment](../self-hosting/deployment.md), [Upgrades](../self-hosting/upgrades.md), and [Troubleshooting](../self-hosting/troubleshooting.md) before running the platform outside localhost. The root `compose.yaml` publishes database, cache, and application ports with development defaults and is not a production stack. The repository does not ship a turnkey production deployment manifest, and non-local rollouts require explicit database role grants, non-persistent Redis spool configuration, and handling of the demo-data migration constraints documented in [Deployment](../self-hosting/deployment.md).

## Operator versus API consumer responsibilities

When you self-host Envai Teams, you handle both operator setup and API client configuration:

| Area | Self-hosting operator | API consumer (after setup) |
| --- | --- | --- |
| Infrastructure | Runs PostgreSQL, non-persistent Redis, PgBouncer, control-plane workers, Go gateway, and edge proxy | Connects only to the single HTTP origin (`BASE_URL`) |
| Schema and configuration | Manages root `.env` secrets (`APP_KEY`, the signing-key encryption key, provider tokens), versioned non-secret deployment settings such as `EXECUTION_USAGE_REDIS_PREFIX`, and runs Laravel migrations | Uses standard `/api/v1/*` and `/api/v1/atp/v3/*` HTTP endpoints |
| Upstream AI providers | Configures `OPENROUTER_API_KEY` (and optional media or sandbox tokens) and runs `models:sync-openrouter` | Queries `GET /api/v1/models` and chooses a model ID |
| Accounts and keys | Bootstraps the first global super admin (`envai:grant-super-admin`) or provisions initial companies, projects, and project API keys | Sends `Authorization: Bearer $ENVAI_API_KEY` on project and execution requests |

## Prepare for the first-agent-team tutorial

Complete these three steps before starting [First agent team](first-agent-team.md).

### 1. Start your server stack and issue a project API key

- For a local workstation stack, complete [Local installation](installation.md), start the Caddy edge proxy on port `8111` (`up-edge`), run `models:sync-openrouter`, and issue your local project API key (`dev:api-key`) as shown in that guide.
- For a custom deployment, verify that your reverse proxy routes both control-plane and `/api/v1/atp/v3/*` execution paths as described in [Deployment](../self-hosting/deployment.md), confirm that `models:sync-openrouter` has populated `GET /api/v1/models`, and issue an `envai_sk_` project API key through a verified human session on `POST /api/v1/api-keys` with `X-Envai-Project-Id` (see [Authentication reference](../reference/authentication.md)).

### 2. Export your shell variables

In the Bash shell where you will run the tutorial, export `BASE_URL` and read `ENVAI_API_KEY` silently. For the default local edge proxy on `http://localhost:8111`:

```bash
set -o pipefail
export BASE_URL="http://localhost:8111"
read -r -s -p "Paste envai_sk_ token: " ENVAI_API_KEY && echo
export ENVAI_API_KEY
```

If you changed `EDGE_PORT` locally or are targeting your own deployment domain, set `BASE_URL` to that origin without `/api/v1` and without a trailing slash (`BASE_URL="${BASE_URL%/}"`). You do not need to export `API_KEY_ID` for the tutorial.

### 3. Verify catalog access through the edge origin

Confirm that your key can read the synced model catalog:

```bash
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/models" \
  | jq -e '.object == "list"'
```

The command must print `true`.

## Next step

Continue in the same Bash session to [First agent team](first-agent-team.md) to select a tool-capable model, create an orchestrator and subagent team, and stream your first turn over ATP v3.
