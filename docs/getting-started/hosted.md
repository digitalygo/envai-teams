# Hosted quickstart

Use this guide when Envai or your organization operates the Envai Teams service for you and you want to call the HTTP and Server-Sent Events (SSE) API directly.

You do not need to clone the repository, install Docker or Podman, configure a `.env` file, supply an `OPENROUTER_API_KEY`, or synchronize the model catalog. The service operator manages upstream model provider credentials and keeps `GET /api/v1/models` synchronized.

If you want to run the server stack yourself instead, switch to [Self-hosted overview](self-hosted.md).

## Client prerequisites

You only need three command-line tools on your machine:

- Bash
- `curl` `7.76` or newer (the tutorials use `--fail-with-body`)
- `jq` for constructing JSON requests and reading responses
- Outbound HTTPS access to the service origin provided with your access details

Check your local versions in Bash:

```bash
curl --version
jq --version
```

## 1. Obtain your service origin and API key

Obtain your service origin URL (`BASE_URL`) and a project API key (`envai_sk_<ulid><jwt>`) from your organization administrator, or sign in through the session-authenticated HTTP API to create a key for a project you are authorized to access:

- If your access details already include a project bearer token starting with `envai_sk_`, keep it ready for the next step.
- If you are setting up a new organization or creating a key for an existing project over HTTP, fetch a CSRF token (`GET /api/v1/auth/csrf`), register (`POST /api/v1/auth/register`) and verify your email address if creating a new account, then sign in (`POST /api/v1/auth/login`) to open a verified human session, create or select a project (`prj_<ulid>`), and call `POST /api/v1/api-keys` with `X-Envai-Project-Id: prj_<ulid>` as documented in [Authentication reference](../reference/authentication.md) and [Companies, projects, and principals](../concepts/tenancy.md). (Project API keys cannot call `/api/v1/api-keys`, and the legacy `/admin/api-keys` panel UI has been retired.)

> [!warning]
> Each `envai_sk_` token is shown only once at creation time and grants access to all agents, teams, workspaces, chats, client tools, and media owned by that project (`prj_<ulid>`). Store it in a password manager or secret store and never paste it into commits, tickets, or shared logs.

## 2. Export your shell variables

Open the Bash shell you will use for [First agent team](first-agent-team.md). Enable `pipefail`, read your service origin into `BASE_URL` (the full scheme, host, and optional port without `/api/v1`), strip any trailing slash, and read `ENVAI_API_KEY` silently so the token is not saved in your shell history:

```bash
set -o pipefail
read -r -p "Service origin (without /api/v1): " BASE_URL
BASE_URL="${BASE_URL%/}"
export BASE_URL
read -r -s -p "Paste envai_sk_ token: " ENVAI_API_KEY && echo
export ENVAI_API_KEY
```

Paste only the `envai_sk_...` token value itself, without the word `Bearer` or surrounding quotes. You do not need to set `API_KEY_ID`.

## 3. Verify connectivity and authentication

Confirm that your service origin responds on the public health endpoint and that your API key can read the model catalog:

```bash
curl --fail-with-body --silent --show-error \
  "$BASE_URL/api/v1/up" \
  | jq -e '.data.status == "up"'

curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/models" \
  | jq -e '.object == "list"'
```

Both commands must print `true`.

- If the first command fails or returns `404`, check that `BASE_URL` is the root origin (for example `https://your-envai-origin.example`) and does not end with `/api/v1`.
- If the second command returns `401 Unauthorized`, re-enter `ENVAI_API_KEY` and verify that the token has not expired or been revoked. See [Authentication reference](../reference/authentication.md) and [Errors reference](../reference/errors.md) for troubleshooting.

## Next step

Keep this Bash session open and continue to [First agent team](first-agent-team.md) to select a tool-capable model, create an orchestrator and subagent team, and stream your first turn over ATP v3.
