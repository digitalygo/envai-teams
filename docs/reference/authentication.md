# Authentication

Envai uses long-lived, Ed25519-signed API key tokens (`envai_sk_<ulid><jwt>`) to authenticate requests across both the Laravel control plane and the Go execution plane. The control plane also accepts a Laravel web session cookie when accessed through the browser administration panel.

## 1. Obtaining an account and initial API key

Self-service account registration is not enabled. Your account is provisioned by Envai (on a hosted deployment) or by your server administrator (on a self-hosted deployment):

- **Issued out of band**: your operator may provide a ready-to-use `envai_sk_...` bearer token with your service origin (`$BASE_URL`).
- **Administration panel (`/admin/login`)**: if your operator provides web login credentials on a deployment that exposes the administration panel, sign in at `$BASE_URL/admin/login`, navigate to `$BASE_URL/admin/api-keys`, select **Create api key**, enter a **Name**, choose an **Expiration** (`30 days`, `90 days`, `1 year`, or `never expires`), and copy the displayed `envai_sk_<ulid><jwt>` token immediately.
- **API key endpoint (`POST /api/v1/api-keys`)**: once you hold a valid API key or active web session, you can create additional keys for the same account over HTTP.

> [!note]
> If you are running a local development stack or operating a self-hosted server and need to provision the first user account or developer token from the command line, see [Local installation](../getting-started/installation.md) and [Deployment](../self-hosting/deployment.md).

## 2. Token structure and JWT claims

Every API key token has the form:

```text
envai_sk_<26-char-ulid><compact-jws>
```

- `envai_sk_` is the fixed 9-character prefix.
- `<26-char-ulid>` is the 26-character Crockford base32 ULID suffix of the key record ID (`key_<26-char-ulid>`).
- `<compact-jws>` is a three-segment Ed25519-signed JWT (`header.payload.signature`).

The decoded JWT header and payload contain:

```json
{
  "alg": "EdDSA",
  "kid": "sig_01j5abcdefghjkmnpqrstvwxyz"
}
```

```json
{
  "sub": "usr_01j5abcdefghjkmnpqrstvwxyz",
  "jti": "key_01j5abcdefghjkmnpqrstvwxyz",
  "scopes": [
    "completions:write"
  ],
  "iat": 1792065600,
  "exp": 1794657600
}
```

- `alg`: always `"EdDSA"` (Ed25519).
- `kid`: ID of the platform signing key (`sig_<ulid>`) in `/.well-known/jwks.json`.
- `sub`: owner user ID (`usr_<ulid>`).
- `jti`: API key ID (`key_<ulid>`), matching the `<26-char-ulid>` prefix in the outer token string.
- `scopes`: capability scopes array. Currently only `["completions:write"]` is supported.
- `iat`: issuance timestamp in Unix seconds.
- `exp`: expiration timestamp in Unix seconds. When a key is created with `expires_at: "never"`, the `exp` claim is omitted and the token remains valid until revoked.

### Owner-scoped access without workspace claims

The JWT intentionally contains **no** `workspace_id`, `chat_id`, or workspace list claim:

- A single API key works across both the control plane and the execution plane.
- A key issued before any workspace exists can create new workspaces, agents, teams, chats, client tools, and image generations, and can access every resource owned by `sub` (`usr_<ulid>`).
- Resources created under one user account are isolated from tokens belonging to any other user account.

## 3. Sending the bearer token

Pass the full `envai_sk_<ulid><jwt>` string in the `Authorization` header on every API request:

```bash
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/workspaces"
```

- Always use `https://` for any non-localhost `$BASE_URL`.
- Never strip the `envai_sk_<ulid>` prefix before sending the header; both planes expect the full `envai_sk_<ulid><jwt>` string and split the prefix internally.
- Control-plane routes (`auth:web,api-key`) accept either `Authorization: Bearer <token>` or an authenticated web session cookie. Execution-plane routes (`/api/v1/atp/v3/*` and `/api/v1/chats/*`) accept only `Authorization: Bearer <token>`.

## 4. Managing API keys over HTTP

### Create an API key (`POST /api/v1/api-keys`)

```bash
jq -n '{
  name: "ci-integration-key",
  expires_at: "90d",
  scopes: ["completions:write"]
}' \
| curl --fail-with-body --silent --show-error \
  -X POST "$BASE_URL/api/v1/api-keys" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  --data-binary @- \
| jq .
```

Request fields:

- `name` (required string, max 255 characters).
- `expires_at` (optional string enum: `"30d"`, `"90d"`, `"1y"`, or `"never"`; defaults to `"30d"` when omitted).
- `scopes` (optional non-empty array; every item must be `"completions:write"`, which is also the default when omitted).
- `user_id` is prohibited in the request body (`422 validation_error`).

Response (`201 Created`). The `token` value below is a placeholder that shows the format, not a real credential:

```json
{
  "data": {
    "id": "key_01j5abcdefghjkmnpqrstvwxyz",
    "name": "ci-integration-key",
    "scopes": [
      "completions:write"
    ],
    "expires_at": "2027-01-13T12:00:00.000000Z",
    "revoked_at": null,
    "created_at": "2026-10-15T12:00:00.000000Z",
    "token": "envai_sk_<26-char-ulid><compact-jws>"
  }
}
```

> [!warning]
> `data.token` is returned only once in the `201 Created` response. The server stores only the SHA-256 hash of the JWT segment and never returns the plaintext token again.

### List API keys (`GET /api/v1/api-keys`)

Lists metadata (`id`, `name`, `scopes`, `expires_at`, `revoked_at`, `created_at`) for all keys owned by the authenticated user, ordered by `created_at` and `id`:

```bash
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/api-keys" \
| jq .
```

### Revoke an API key (`DELETE /api/v1/api-keys/{key_id}`)

Pass the key metadata ID (`data.id`, formatted as `key_<ulid>`, **not** the `envai_sk_...` secret string) to `DELETE /api/v1/api-keys/{key_id}`:

```bash
curl --fail-with-body --silent --show-error \
  -X DELETE "$BASE_URL/api/v1/api-keys/$API_KEY_ID" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json"
```

Revocation sets `revoked_at` in PostgreSQL, adds the `jti` (`key_<ulid>`) to the Redis denylist set, and returns `204 No Content`. Revoking an already-revoked key owned by your user is idempotent and returns `204 No Content`. Attempting to revoke another user's key returns `403 access_denied`; an unknown `key_id` returns `404 not_found`.

## 5. How validation, revocation, and JWKS work

### Control-plane vs execution-plane validation

- **Control plane**: extracts the JWT after `envai_sk_<26-char-ulid>`, looks up the `SigningKey` by `header.kid`, verifies the Ed25519 signature, checks `exp`, and loads the `api_keys` row where `id = jti` and `user_id = sub`, confirming `revoked_at IS NULL` and `expires_at` is not past. Any failure returns `401 unauthenticated` (`{"error":{"type":"unauthenticated","message":"You must be authenticated to access this resource."}}`).
- **Execution plane**: validates the token at the HTTP request or SSE handshake without calling the PHP control plane:
  1. Verifies the `Bearer envai_sk_<26-char-ulid><jwt>` format, `alg == "EdDSA"`, `exp` (if present), and the `completions:write` scope.
  2. Verifies the Ed25519 signature against `GET /.well-known/jwks.json` (cached in memory for 5 minutes, with a cooldown-bounded refresh retry when an unknown `kid` is encountered).
  3. Checks the Redis `jti` denylist (`envai-auth:denied-jti`). Positive revocation verdicts are cached locally for 10 seconds; negative verdicts are never cached. If Redis is unreachable, the gateway falls back to checking `api_keys` in PostgreSQL.
  4. Queries PostgreSQL through PgBouncer to confirm the key row is active and owned by `sub`, and for chat routes confirms `chat_id` belongs to `sub`.

### Public JWKS endpoints and key rotation

The control plane publishes two unauthenticated JWKS endpoints at the root origin:

1. `GET $BASE_URL/.well-known/jwks.json`: publishes all active and retired platform Ed25519 signing keys (`kty: "OKP"`, `crv: "Ed25519"`, `alg: "EdDSA"`, `use: "sig"`, `kid: "sig_<ulid>"`). When the platform rotates signing keys, the previous key is marked retired (`is_active = false`) but remains in `/.well-known/jwks.json` so existing unrevoked API keys continue to verify until they expire. Clients also use `/.well-known/jwks.json` to verify `agent.tool.request` signatures (see [Client tools](../guides/client-tools.md)).
2. `GET $BASE_URL/.well-known/wiki-webhook-jwks.json`: publishes the public Ed25519 keys used to verify outgoing Wiki V1 webhook headers (`Envai-Webhook-Signature` over the `envai-webhook-v1` signing input; see [Workspace knowledge](../guides/workspace-knowledge.md)).

## Related documentation

- [HTTP API reference](api.md) for all endpoint paths and contract version headers.
- [Errors reference](errors.md) for `401`, `403`, `404`, and `503` authentication and authorization responses.
- [Client tools](../guides/client-tools.md) for verifying `agent.tool.request` signatures with `/.well-known/jwks.json`.
