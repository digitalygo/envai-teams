# Authentication

Envai Teams uses two distinct authentication principals across its HTTP and Server-Sent Events (SSE) surface:

1. **Human cookie session (`UserPrincipal`)**: email and password authentication over first-party Laravel session cookies with CSRF protection (`auth:web`). Used on the control plane to manage companies, memberships, invitations, projects, project API keys, and authorized project resources and usage reports.
2. **Project API key (`ProjectKeyPrincipal`)**: long-lived, Ed25519-signed bearer tokens (`Authorization: Bearer envai_sk_<ulid><jwt>`). Used across both the Laravel control plane and the Go execution plane to manage resources within a single project and to start paid work (ATP v3 chat turns, image uploads and generations, PDF conversions, chat attachment conversions, and wiki runs).

For the full ownership hierarchy, role permission matrix (`user`, `admin`, and global `super admin`), attribution rules, and content cleanup behavior, see [Companies, projects, and principals](../concepts/tenancy.md).

## 1. Principal separation and bearer priority

- **No fallback from bearer to session**: whenever a request includes an `Authorization` header, the control plane validates it exclusively as a project API key (`AuthenticatePrincipal`) or rejects it with `401 unauthenticated` on human-only routes (`RejectBearerOnHumanRoutes`). A failed or invalid `Authorization` header never falls back to a browser session cookie present on the same request, preventing a project key request from inheriting a human `admin` or `super admin` session.
- **Human-only routes reject bearer tokens**: `/api/v1/auth/*`, `/api/v1/companies*`, `/api/v1/projects/{project}`, `/api/v1/projects/{project}/members*`, `/api/v1/invitations/resolve`, `/api/v1/invitations/accept`, `/api/v1/users*`, and `/api/v1/api-keys*` reject any `Authorization` header with `401 unauthenticated` (`Bearer credentials are not accepted on human authentication routes.`). Session-protected human routes require a human cookie session, whereas public authentication routes, guest signed email verification, and non-consuming pending invitation resolution run on the `web` middleware group without accepting bearer tokens.
- **Paid work requires a project API key**: execution-plane routes (`/api/v1/atp/v3/*`) and paid control-plane endpoints (`POST /api/v1/images/uploads`, `POST /api/v1/images/generations`, `POST /api/v1/workspaces/{workspace}/files/convert-to-pdf`, `POST /api/v1/workspaces/{workspace}/chats/{chat}/attachments`, `POST .../attachments/{attachment_id}/retry`, `POST /api/v1/workspaces/{workspace}/files/sources`, `POST .../wiki/outbox/files`, and `POST .../wiki/{inbox/runs,outbox/runs,syncs}`) require a valid project API key. Calling a paid endpoint with a human session returns `403 access_denied`.
- **Admin panel boundary (`/admin`)**: the Filament panel at `/admin` is restricted to global super admins (`users.is_super_admin = true`). The legacy `/admin/api-keys` UI is retired; API keys are managed through `/api/v1/api-keys` using a verified human session.

## 2. Human sessions, registration, invitations, and CSRF

### Obtain a session cookie and CSRF token (`GET /api/v1/auth/csrf`)

Before sending state-changing session requests (`POST`, `PUT`, `DELETE`), fetch a session cookie and CSRF token from `GET /api/v1/auth/csrf` using a cookie jar (`-c` and `-b` in `curl`):

```bash
CSRF_TOKEN="$(
  curl --fail-with-body --silent --show-error \
    -c cookies.txt -b cookies.txt \
    -H "Accept: application/json" \
    "$BASE_URL/api/v1/auth/csrf" \
  | jq -er '.data.csrf_token'
)"
```

Include `-b cookies.txt -c cookies.txt` and `-H "X-CSRF-TOKEN: $CSRF_TOKEN"` on subsequent human session mutations. Missing or mismatched CSRF tokens return `419 csrf_token_mismatch`.

### Public registration (`POST /api/v1/auth/register`)

Public self-registration creates a user account (with a normalized lowercase trimmed email), creates one initial company (`company_name`), and makes the user an `admin` of that company in a single transaction (`201 Created`, returning `UserResource`). It creates no default project, agent, team, workspace, tool, or API key, does not authenticate the user into a session, and dispatches a verification email. Signing in remains a separate explicit `POST /api/v1/auth/login` request (in the web console, `/console/register/` leaves the user signed out, navigates to `/console/login/?registered=1`, and displays an Italian check-mail notice directing the user to check their inbox for the verification link and then sign in):

```bash
jq -n '{
  name: "Ada Lovelace",
  email: "ada@example.com",
  password: "example-password-123",
  password_confirmation: "example-password-123",
  company_name: "Analytical Engines"
}' \
| curl --fail-with-body --silent --show-error \
  -c cookies.txt -b cookies.txt \
  -X POST "$BASE_URL/api/v1/auth/register" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  -H "X-CSRF-TOKEN: $CSRF_TOKEN" \
  --data-binary @- \
| jq .
```

### Registration and acceptance from a company invitation

When a company `admin` or `super admin` invites an email address (`POST /api/v1/companies/{company}/invitations`), the recipient joins that existing company without creating an extra personal company:

- **Non-consuming pending token resolution (`POST /api/v1/invitations/resolve`)**: guest-capable lookup over the first-party cookie session and CSRF token (`web` middleware group). Accepts only `{ "token": "<invitation-token>" }` in the JSON body (`token` in the query string or any other field is rejected with `422`), rate limits by IP at `30` requests per `60` seconds (`429`), and returns `200 OK` with `{ "data": { "email": "<normalized invited email>", "account_exists": true|false } }` and `Cache-Control: private, no-store` only when the token matches a pending, unexpired current invitation whose company is live and whose inviter still holds invitation authority. Unknown, expired, revoked, already-accepted, or resend-rotated tokens, or invitations whose company is deleted or whose inviter lost invitation authority all return a generic `422`. It never consumes or mutates the invitation, never opens an authenticated session or opens or replaces an authenticated identity (the CSRF bootstrap may still create an anonymous cookie session), and never returns the token, token hash, user ID, invitation ID, company ID or name, proposed role, inviter metadata, or user name, narrowly disclosing whether an account exists for the invited email only to the holder of a valid pending invitation token and never exposing arbitrary email lookup or search.
- **New user without an account (`POST /api/v1/auth/register-from-invitation`)**: pass `token`, `name`, `email` (matching the invited address), `password`, and `password_confirmation`. Revalidates the pending token and state atomically, creates the user (with `email_verified_at` set immediately) and the invited company membership in one transaction, consumes the single-use token, creates no extra company, sends no verification email notification, and does not authenticate the user or open or replace an authenticated session (`201 Created`, returning `UserResource`; signing in remains a separate explicit `POST /api/v1/auth/login` request, and the web console redirects to `/console/login/?invitation_registered=1`). If an account with that email already exists, the endpoint returns `409 Conflict` and never overwrites or links the existing account's password; an email mismatch or an invalid, expired, revoked, or replayed token returns `422`.
- **Existing user with an account (`POST /api/v1/invitations/accept`)**: sign in via `POST /api/v1/auth/login` with the matching email address (when not already signed in as that email), then post `{ "token": "<invitation-token>" }` to `POST /api/v1/invitations/accept` (`200 OK`; the web console sends it only on an explicit `Accetta l'invito` click, never on render or automatically after login, and goes to `/console/account/` on success while a `409` stays a visible error), which revalidates the token and state atomically, verifies the authenticated session email matches the invited address (`422` on mismatch), and creates the membership in the invited company (`409 Conflict` if already a member). Invitations carry no project grants; a company admin or the global super admin assigns the new member to projects after acceptance.

### Login, current user, and logout

- **`POST /api/v1/auth/login`**: accepts `email` and `password`, authenticates the user, regenerates the session ID and CSRF token, and returns `UserResource` (`id`, `name`, `email`, `email_verified`, `email_verified_at`, `is_super_admin`). Failed login attempts return a generic `422 validation_error` without revealing whether the email exists.
- **`GET /api/v1/auth/me`**: returns the authenticated session's `UserResource`.
- **`DELETE /api/v1/auth/session`**: logs out the user, invalidates the session, regenerates the CSRF token, and returns `204 No Content`.

### Email verification and password recovery

- **Email verification (`verified.human`)**: tenancy management (`/api/v1/companies*`, `/api/v1/projects*`, `/api/v1/users*`), key management (`/api/v1/api-keys*`), and session-authenticated project resource routes require `email_verified_at` to be non-null. An unverified human session receives `403 email_not_verified` (`Your email address is not verified.`).
  - `POST /api/v1/auth/email/verification-notification`: requires an authenticated human session and CSRF token (`auth:web`, `auth.session`; no public resend endpoint exists) and resends the signed verification email (`202 Accepted`, rate-limited).
  - Verification email format and link: rendered with custom English HTML (`emails.auth.verify-email`) and plain-text (`emails.auth.verify-email-text`) Envai Teams views rather than the default Laravel mail template, with subject `Verify your email for Envai Teams`. The verification link points to `/console/verify-email/#verification_url=<url-encoded signed API URL>`, wrapping the native 60-minute signed `/api/v1/auth/email/verify/{id}/{hash}?expires=...&signature=...` URL in the URL fragment. Custom mail template rendering does not claim external email delivery or production mail transport.
  - `GET /api/v1/auth/email/verify/{id}/{hash}`: guest-accessible signed verification endpoint (`signed` middleware, 60-minute expiry). Verifies the target user (`{id}` and SHA-1 `{hash}` of the user's current verification email) without requiring an authenticated session, without logging the recipient in, and without altering or replacing any existing authenticated session or identity (even when another user is signed in). Rejects any `Authorization: Bearer ...` header with `401 unauthenticated`; returns `403 access_denied` when the signature is missing, tampered, or expired (`signed` middleware), or when `{hash}` does not match the user's current email (including after an email change) or `{id}` does not exist (`VerifyEmailAuthAction`, which uses the same error message for unknown target and hash mismatch without revealing whether `{id}` exists). On success (including idempotent replay for an already verified user), returns the exact minimal `200 OK` payload `{"data":{"email_verified":true}}` with no user PII.
  - Console verification page (`/console/verify-email/`): captures `#verification_url=...` into private component memory, immediately scrubs the fragment from the address bar (`history.replaceState`), validates that the decoded target is a same-origin `/api/v1/auth/email/verify/usr_<ulid>/<sha1>?expires=<int>&signature=<hex>` URL before calling it, and renders Italian status states from the actual API response: a truthful error state for invalid or expired links or network and server failures, or a confirmation graphic on `200 OK` with a direct link to `/console/login/` and a 10-second automatic redirect to login.
- **Password recovery**:
  - `POST /api/v1/auth/password/forgot`: accepts `{ "email": "ada@example.com" }` and returns `202 Accepted` with a uniform message whether or not the email exists.
  - `POST /api/v1/auth/password/reset`: accepts `token`, `email`, `password`, and `password_confirmation`. Resets the password, invalidates other active browser sessions (`human.session.integrity`), and leaves project API keys untouched.

> [!note]
> For local development (`APP_ENV=local` or `APP_ENV=testing`), `make COMPOSE="podman compose" DC="podman compose exec" artisan ARGS="dev:api-key"` provisions a local user, company (`Dev workspace`), project (`Dev project`), and 30-day project API key in one step. See [Local installation](../getting-started/installation.md).

## 3. Project context (`X-Envai-Project-Id`)

Every project resource belongs to a `project_id` (`prj_<ulid>`):

- **Human session on root collections**: requests to `/api/v1/agents`, `/api/v1/teams`, `/api/v1/workspaces`, `/api/v1/tools`, and `/api/v1/api-keys` must include `X-Envai-Project-Id: prj_<ulid>`. Omitting the header returns `422 validation_error` (`The X-Envai-Project-Id header is required.`). Referencing a project outside the user's company/project visibility returns `404 not_found`. On `GET /api/v1/models`, `X-Envai-Project-Id` is optional (when included, `.data` appends `"type": "team"` entries for that project).
- **Human session on nested or item routes**: routes that already include `{project}`, `{workspace}`, `{agent}`, `{team}`, `{tool}`, or `{apiKey}` resolve the project from the route parameter and verify that all parameters agree on the same project. If `X-Envai-Project-Id` is also supplied, it must match that project (`404 not_found` on mismatch).
- **Project API key (`Authorization: Bearer envai_sk_...`)**: derives the project from the JWT `sub` claim (`prj_<ulid>`). You do not need to send `X-Envai-Project-Id` with a bearer token; if you do send `X-Envai-Project-Id` and it differs from the key's project, the control plane rejects the request with `403 access_denied` (`The project header does not match the API key project.`).

## 4. Token structure and JWT claims

Every project API key token has the form:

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
  "token_use": "project_api_key",
  "iss": "envai-teams",
  "aud": "envai-project-api",
  "sub": "prj_01j5abcdefghjkmnpqrstvwxyz",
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
- `token_use`: always `"project_api_key"`.
- `iss`: always `"envai-teams"`.
- `aud`: always `"envai-project-api"`.
- `sub`: owning project ID (`prj_<ulid>`). Legacy `usr_`-subject tokens and tokens carrying extra or missing claims are rejected with `401 unauthenticated`.
- `jti`: API key ID (`key_<ulid>`), matching the `<26-char-ulid>` prefix in the outer token string.
- `scopes`: capability scopes array (`["completions:write"]`).
- `iat`: issuance timestamp in Unix seconds.
- `exp`: expiration timestamp in Unix seconds (omitted when created with `expires_at: "never"`).

### Project credential independence

- A project API key is a credential of the project (`prj_<ulid>`), never a `User`.
- The token carries no `user_id`, `company_id`, `workspace_id`, `chat_id`, or human role claim.
- Key validity never depends on the person who created it (`created_by_user_id`). If the creator is removed from the project, removed from the company, demoted, or deleted, the key remains valid until an authorized user explicitly revokes it (`DELETE /api/v1/api-keys/{apiKey}`) or deletes the project or company.

## 5. Sending the bearer token

Pass the full `envai_sk_<ulid><jwt>` string in the `Authorization` header on project API requests:

```bash
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  "$BASE_URL/api/v1/workspaces"
```

- Always use `https://` for any non-localhost `$BASE_URL`.
- Never strip the `envai_sk_<ulid>` prefix before sending the header; both planes expect the full `envai_sk_<ulid><jwt>` string and split the prefix internally.

## 6. Managing project API keys over HTTP

Creating, listing, and revoking API keys requires a **verified human session** with access to the target project (a company `user` assigned to the project, a company `admin` of the project's company, or a global `super admin`). Any authorized user on the project can list and revoke all keys of that project, not only the ones they created. Project API keys cannot call `/api/v1/api-keys*` (`401 unauthenticated`).

### Create an API key (`POST /api/v1/api-keys`)

Pass the target project ID in `X-Envai-Project-Id` along with your session cookie and CSRF token:

```bash
jq -n '{
  name: "ci-integration-key",
  expires_at: "90d",
  scopes: ["completions:write"]
}' \
| curl --fail-with-body --silent --show-error \
  -c cookies.txt -b cookies.txt \
  -X POST "$BASE_URL/api/v1/api-keys" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  -H "X-CSRF-TOKEN: $CSRF_TOKEN" \
  -H "X-Envai-Project-Id: $PROJECT_ID" \
  --data-binary @- \
| jq .
```

Request fields:

- `name` (required string, max 255 characters).
- `expires_at` (optional string enum: `"1h"`, `"1d"`, `"7d"`, `"30d"`, `"90d"`, `"180d"`, `"1y"`, or `"never"`; defaults to `"30d"` when omitted). The console requires choosing a preset explicitly. `"1h"` yields a server-computed 3600 second lifetime for both the stored `expires_at` and the JWT `exp`. The console test chat uses it after an explicit user click; creating a key through a session never authorizes paid work.
- `scopes` (optional non-empty array; every item must be `"completions:write"`, which is also the default when omitted).
- `project_id`, `created_by_user_id`, and `user_id` are prohibited in the request body (`422 validation_error`).

Response (`201 Created`). The `token` value below is a placeholder showing the format, not a real credential:

```json
{
  "data": {
    "id": "key_01j5abcdefghjkmnpqrstvwxyz",
    "project_id": "prj_01j5abcdefghjkmnpqrstvwxyz",
    "created_by_user_id": "usr_01j5abcdefghjkmnpqrstvwxyz",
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

Lists metadata (`id`, `project_id`, `created_by_user_id`, `name`, `scopes`, `expires_at`, `revoked_at`, `created_at`) for all keys belonging to the project named in `X-Envai-Project-Id`, ordered by `created_at` and `id`:

```bash
curl --fail-with-body --silent --show-error \
  -b cookies.txt \
  -H "Accept: application/json" \
  -H "X-Envai-Project-Id: $PROJECT_ID" \
  "$BASE_URL/api/v1/api-keys" \
| jq .
```

### Revoke an API key (`DELETE /api/v1/api-keys/{key_id}`)

Pass the key metadata ID (`data.id`, formatted as `key_<ulid>`, **not** the `envai_sk_...` secret string) to `DELETE /api/v1/api-keys/{key_id}`:

```bash
curl --fail-with-body --silent --show-error \
  -c cookies.txt -b cookies.txt \
  -X DELETE "$BASE_URL/api/v1/api-keys/$API_KEY_ID" \
  -H "Accept: application/json" \
  -H "X-CSRF-TOKEN: $CSRF_TOKEN" \
  -H "X-Envai-Project-Id: $PROJECT_ID"
```

Revocation sets `revoked_at` in PostgreSQL, adds the `jti` (`key_<ulid>`) to the Redis denylist set (`envai-auth:denied-jti`), and returns `204 No Content`. Revoking an already-revoked key in an accessible project is idempotent and returns `204 No Content`. An unknown `key_id` or a key belonging to a project outside the caller's visibility returns `404 not_found`.

## 7. How validation, revocation, and JWKS work

### Control-plane vs execution-plane validation

- **Control plane**: extracts the outer `<26-char-ulid>` and compact JWS after `envai_sk_`, looks up the `SigningKey` by `header.kid`, verifies the Ed25519 signature, validates `token_use == "project_api_key"`, `iss == "envai-teams"`, `aud == "envai-project-api"`, `sub` (`prj_<ulid>`), `jti == "key_" + <outer-ulid>`, `exp`, and `completions:write` scope, checks the Redis denylist, and loads the `api_keys` row where `id = jti` and `project_id = sub`. It confirms constant-time SHA-256 `token_hash` agreement, `revoked_at IS NULL`, `expires_at` not past, and that both the owning `project` and `company` have `deleted_at IS NULL`. Any failure returns `401 unauthenticated`.
- **Execution plane**: validates the token at the HTTP request or SSE handshake without calling PHP:
  1. Verifies the `Bearer envai_sk_<26-char-ulid><jwt>` format, `alg == "EdDSA"`, `token_use == "project_api_key"`, `iss == "envai-teams"`, `aud == "envai-project-api"`, `sub` (`prj_<ulid>`), `jti` (`key_<ulid>` matching the outer ULID), `exp`, and the `completions:write` scope (rejecting any unknown JWT claim).
  2. Verifies the Ed25519 signature against `GET /.well-known/jwks.json` (cached in memory for 5 minutes, with a cooldown-bounded refresh retry when an unknown `kid` is encountered).
  3. Checks the Redis `jti` denylist (`envai-auth:denied-jti`). Positive revocation verdicts are cached locally for 10 seconds; negative verdicts are never cached. If Redis is unreachable, the gateway falls back to checking `api_keys` in PostgreSQL so a revoked key never revives during a Redis outage.
  4. Queries PostgreSQL through PgBouncer (`AuthorizeKey`) to confirm the key row exists, `project_id == sub`, `token_hash` matches in constant time, `revoked_at IS NULL`, `expires_at` is not past, and both `projects.deleted_at` and `companies.deleted_at` are `NULL`. For chat routes, `ResolveChatTarget` joins `chats`, `workspaces`, `projects`, `companies`, and `teams` to confirm all belong to `sub` and none are soft-deleted (`404 not_found` otherwise).

### Immediate revocation, open SSE streams, and admission boundaries

When a key is revoked (or its project or company is deleted):

- **New requests**: rejected immediately with `401 unauthenticated`, with no grace window.
- **Open SSE subscriptions**: the gateway revalidates active stream subscriptions at most every 5 seconds. Only SSE connections authenticated with the revoked key are closed; subscribers on the same chat using other valid keys of the project remain open.
- **In-flight turns**: no new provider work starts after the next admission boundary (turn admission, subagent spawn, tool dispatch, or retry). Provider observations for work already started before revocation are still reconciled into usage and cost metadata without repeating the provider call.

### Public JWKS endpoints and key rotation

The control plane publishes two unauthenticated JWKS endpoints at the root origin:

1. `GET $BASE_URL/.well-known/jwks.json`: publishes all active and retired platform Ed25519 signing keys (`kty: "OKP"`, `crv: "Ed25519"`, `alg: "EdDSA"`, `use: "sig"`, `kid: "sig_<ulid>"`). When the platform rotates signing keys, the previous key is marked retired (`is_active = false`) but remains in `/.well-known/jwks.json` so existing unrevoked API keys continue to verify until they expire. Clients also use `/.well-known/jwks.json` to verify `agent.tool.request` signatures (see [Client tools](../guides/client-tools.md)).
2. `GET $BASE_URL/.well-known/wiki-webhook-jwks.json`: publishes the public Ed25519 keys used to verify outgoing Wiki V1 webhook headers (`Envai-Webhook-Signature` over the `envai-webhook-v1` signing input; see [Workspace knowledge](../guides/workspace-knowledge.md)).

## Related documentation

- [Companies, projects, and principals](../concepts/tenancy.md) for the role matrix, invitations, usage attribution, and deletion cleanup.
- [HTTP API reference](api.md) for all endpoint paths and contract version headers.
- [Errors reference](errors.md) for `401`, `403`, `404`, `409`, `419`, `422`, and `503` responses.
- [Client tools](../guides/client-tools.md) for verifying `agent.tool.request` signatures with `/.well-known/jwks.json`.
