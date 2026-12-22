---
type: security
priority: high
area: auth
---

# Auth and workspace isolation with long lived api keys

## Purpose and context

Envai AaaS is a multi tenant agents as a service platform where every execution is scoped to a workspace and a chat, every stream can run in parallel for a different chat id on the same workspace, and every completion must be billable per token, Sprite time and tool cost without persisting message content. Clients include external programs that call the server with long lived keys, so short lived session tickets are not acceptable. This directive defines the mandatory auth model with jwt long lived api keys, the jwks validation performed directly by the Go gateway, the workspace and chat isolation contract, and the completions metadata only rule. It builds on `docs/envai-aaas-infra.md` authority model. Model identity, catalog and resolution are owned by the [team orchestration directive](../orchestration/DRC-envai-aaas-team-orchestration.md#model-identity-and-client-catalog-formats).

## Current precedence

Ownership authority: [Company and project tenancy directive](DRC-envai-company-project-tenancy.md) is the explicit authority for company, project, role, principal, and attribution rules. Every statement below that names a user as owner of a key, workspace, chat, cron, or completion (`user_id`, `sub` as a user) is superseded: those resources belong to a project, `sub` is the project, and keys are never user principals.

The current protocol and routing follow the [control and execution plane directive](../infrastructure/DRC-envai-aaas-control-execution-plane.md). The [Agent Team Protocol](../../../../../docs/agent-team-protocol.md), [event contract](../../../../../packages/contracts/events.json), [OpenAPI contract](../../../../../packages/contracts/openapi.yaml) and [edge routing](../../../../../infra/edge/Caddyfile) describe that interface. The explicit rules in this section supersede only the older route, team and persistence wording below; other requirements remain in force.

Execution endpoints are canonical under `/api/v1/atp/v3` with header `X-Envai-Contract-Version: 3`. Legacy `/v1` paths are rejected with `404` and non canonical execution mutations fail with `426`. Endpoint tables and example paths below that show `/v1`, unversioned `/api/v1/chats/*` or `/api/v1/runs*` are historical and are not supported aliases.

A chat requires an explicit `team_id` fixed at creation. There is no default team, no fallback and no per turn override, which supersedes any nullable or default team statement below. Pricing aggregation is reported in the `turn.completed` terminal event.

`completions`, the event trace and the Redis spool stay metadata only. Conversation history is persisted in the separate `chat_contexts` store. Cron prompt configuration and occurrence snapshots remain the narrow, bounded content exception defined in [the chat execution model directive](../streaming/DRC-envai-aaas-chat-execution-model.md). All cron requirements below stay in force: opt in schedules, finite horizon, four delivery attempts, one fresh `new_chat` team inherited from the origin chat, active wakeups, no new SQL grants and no internal route through the edge.

## Actors and roles

- **Control plane**: Laravel in `apps/control-plane` that creates api keys through `POST /api/v1/api-keys`, stores `jti`, `kid`, expiry and revocation state, signs jwt with EdDSA, exposes `GET /.well-known/jwks.json` for key rotation, and issues `DELETE /api/v1/api-keys/{key_id}` for revocation. It also creates `workspaces` that own the workspace wiki, workspace skills and memory state, `project_skills` that own shared project-level fixed skills (`/api/v1/projects/{project_id}/skills*`), and `chats` with id `cht_<ulid>`, `workspace_id` (the project is derived through the workspace) and a mandatory non-null `team_id` selected at chat creation. Key creation, listing and revocation require an authenticated human session with access to the project, never another api key.
- **Execution plane**: Go gateway in `apps/execution-plane/internal/gateway` that receives `Authorization: Bearer <jwt>` directly from the client on the Agent Team Protocol v3 endpoints under `/api/v1/atp/v3/*`. It validates the jwt locally without calling Laravel at handshake time.
- **Api client**: external program that stores one or more long lived project api keys created by authorized project members through the session-authenticated api with configurable `expires_at` per key, including one hour, 30 days, 90 days, one year or never, and different scopes per key.
- **Billing layer**: aggregates `usage` and `cost_usd` per completion without ever persisting message content.

## Implementation requirements

### Long lived api key model

- `POST /api/v1/api-keys` on the control plane must accept `name`, capability `scopes` and `expires_at` configurable as one hour (`1h`, a 3600 second lifetime computed from the server clock and mirrored in the JWT `exp`), 30 days (the default), 90 days, one year or never. The console test chat may request `1h` only after an explicit user click; the preset adds no scope, claim, route, or schema change and does not let a session authorize paid work. The `envai_sk_<ulid><jwt>` token is returned only in the creation response: the manual key dialog displays it once, while the managed internal chat consumes it without rendering it. The control plane must store `jti` (id `key_<ulid>`), the sha256 hash of the token, `kid` (`sig_<ulid>`), `expires_at` nullable, `revoked_at` nullable, owning `project_id`, nullable creator audit (never an owner), `name` and capability `scopes`; the plaintext token is issued once as `envai_sk_<ulid><jwt>` and never persisted.
- Every jwt must carry header `{alg: EdDSA, kid: sig_<ulid>}` and payload `{sub: <project_id>, jti: key_<ulid>, token_use: project_api_key, iss: envai-teams, aud: envai-project-api, scopes: [completions:write], iat, exp}` where `token_use`, `iss` and `aud` are validated identically by both runtimes, the payload carries no human or role claim, and `exp` is omitted when the key has no expiry and validity lasts until revocation. The jwt must **not** contain `workspace_id`, a list of workspaces, `chat_id` or a workspace-access claim: the same key can create workspaces and later use any workspace of its project. Rotation must be handled through `kid` in both the jwt header and the jwks document.
- The control plane must publish `GET /.well-known/jwks.json` with public keys and `kid` rotation. Authorized callers must be able to create several keys with different capability scopes and expiries for the same project.
- Platform signing keys must live in a `signing_keys` table holding the Ed25519 key material: public key PEM and private key PEM encrypted at rest. One key is active at a time and its `kid` has the prefix `sig_<ulid>`. `GET /.well-known/jwks.json` must publish every key, active and retired, with its `kid` so outstanding tokens keep verifying. Rotation creates a new active key and retires the previous one; tokens signed with retired keys remain valid until expiry.

### Go validation without per chunk calls

- Every streaming request to Go must carry `Authorization: Bearer <jwt>` and `workspace_id` plus `chat_id` in the body or path. Go must validate the token cryptographically without an http call to Laravel for every chunk: verify signature through a cached jwks with refresh every 5 minutes and one refresh retry when the `kid` is unknown, verify `exp` when present, verify revocation through the Redis denylist set of `jti` values written by Laravel on revocation, and verify the requested capability scope.
- Go must cache locally only positive revocation verdicts for around 10 seconds: revocation is permanent, so a positive cache is safe, while negative results are never cached and always re-check Redis.
- On a Redis miss or Redis error, Go must fall back to the api key row in Postgres where `revoked_at IS NULL` is required and a missing row is rejected.
- A scheduled Laravel command `api-keys:sync-deny-list` must reconcile the Redis denylist set from Postgres every minute.
- After cryptographic validation, Go must authorize the requested resource against Postgres with its limited database role: load the api key by `jti` and ensure it is active, belongs to the project in `sub` and that the project and its company are not deleted, without consulting the key creator; load `workspace_id` and ensure it belongs to that same project; load `chat_id` and ensure it belongs to the requested workspace. This database authorization is required because the jwt intentionally carries no workspace or chat access claims and a key can create new workspaces after it has been issued.
- A revoked key must stop working immediately even when the jwt has a far future expiry. A key with `exp` omitted must remain valid until explicit revocation. No ticket endpoint is needed. The same api key must be valid for calling both Laravel and Go directly.

### Internal service channel

- The chat cron path adds a private service channel between control plane and execution plane in both directions. It must not reuse project api keys or browser sessions: each caller authenticates with a dedicated scoped service credential, and every request is bound to a fixed versioned target, method, path and body, carries a validity window with replay checks, and re-authorizes the tenant scope and originating work proof (`project_id`, `api_key_id`, `claim_token`, `fence` on tool calls; `execution_api_key_id` and `lease_token` on occurrence admission; workspace, chat, cron, occurrence) instead of trusting identifiers or the HMAC signature alone.
- Internal endpoints stay outside the public edge path sets and are not reachable through the edge fallback. Direct access still requires the service credential, and the Go plane gains no new SQL privileges through this channel.

### Workspace and chat isolation

- `workspace_id` must be the isolation key for workspace wiki, workspace skills and `MEMORY.md`. Two workspaces must never share fake-filesystem data. Shared project skills (`project_skills`, governed by [Shared fixed project skills directive](../orchestration/DRC-envai-project-shared-skills.md)) are a separate project-owned configuration table loaded read-only per turn by the Go gateway (`SELECT` only) and mounted as a virtual read-only overlay at `/skills/<name>` ahead of workspace skills without merging or mutating workspace fake-filesystem partitions. `chat_id` must distinguish conversations inside a workspace. Every completion and event must belong to a single `workspace_id` plus `chat_id` pair.
- The workspace owns workspace wiki, workspace skills and memory state, not a team. The team for an execution is resolved by Go from the mandatory `chat.team_id`; there is no platform default team fallback and an unresolvable team fails closed. Completion requests must not accept a per completion team override.
- Streams must be parallel for `chat_id` values on the same `workspace_id`. The event stream is one server sent events connection per run. Go isolation must cover streaming state, the handshake authorization for the pair, the history isolation per `chat_id`, and the `chat_id -> []child_completion_id` registry used for cancellation propagation.
- Workspace and chat ownership must never be copied into jwt claims. A long lived key can be issued before any workspace exists and can later create or access additional workspaces of its project. Go must query Postgres at stream open to reject a `workspace_id` that does not belong to the project in `sub` and a `chat_id` that does not belong to that workspace with a stable permission error.

### Completions without content persistence

- The Go gateway must write `completions` as metadata only with fields `id`, `workspace_id`, `chat_id`, `team_id`, `project_id`, `api_key_id`, nullable human `actor_user_id` kept separate from the key, `model_orchestrator`, `models_subagents`, `started_at`, `finished_at`, `duration_ms`, `usage` as `{prompt_tokens, completion_tokens, sprite_cpu_ms, sprite_ram_gb_ms}`, `cost_usd` as the OpenRouter usage.cost plus Sprite duration times published rates plus tool cost, `status`, `finish_reason` and optional `content_hash`. No field may store `messages`, `delta` or tool output. The history endpoints `GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions` and `GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions/{completion_id}` must return only metadata.

### Pricing and model defaults

- Pricing must be per completion as the sum of the OpenRouter `usage.cost` reported by each large language model call (orchestrator plus subagents), Sprite time as the temporary approximation defined in the company credit directive, and external tool cost, all aggregated in `run.turn.completed` as `usage` and `cost_usd`. Fly.io does not expose a per run cost through an official billing api, so until the provider is replaced the Sprite cost is a versioned approximation of wall time at 1 CPU and 0.5 GB RAM, at the official Fly.io rates of 0.0385 USD per cpu hour and 0.021875 USD per gb hour, with storage omitted, recorded as an approximation and never as an actual provider report. This is a temporary exception defined in [Company credit and spend limits directive](../billing/DRC-company-credit-and-spend-limits.md), not a general permission to approximate costs. The earlier rates of 0.07 and 0.04375 are superseded.
- Model resolution, availability, the global provider-backed model catalog with its `selectable` guidance flag and the per turn `model` override are owned by the [team orchestration directive](../orchestration/DRC-envai-aaas-team-orchestration.md#model-resolution), with the wire contract in the [streaming interface directive](../streaming/DRC-envai-aaas-streaming-interface.md#per-turn-model-override). This directive keeps no duplicate policy and removes the older universal silent fallback and one year after release availability rule.
- Status: the per turn override is implemented in source for ENVAS-104 and verified only with hermetic tests and fake providers, with no production or live provider claim. It adds no key scope, no JWT claim, no provider account or authorization scope, and no new SQL grant: authorization of project, workspace and chat is unchanged and runs before any model validation. A pre-admission model selection or validation failure never admits a turn, so it never reserves credit or invokes a provider. Post-admission provider failures follow the existing terminal outcome and partial-cost handling.

### Single Postgres rule

- Laravel remains the only owner of migrations. Go connects through the transaction pooler required by the [control and execution plane directive](../infrastructure/DRC-envai-aaas-control-execution-plane.md#postgresql-ownership-least-privilege-roles-and-team-binding) with a limited role that may `SELECT` `workspaces`, `chats`, `teams`, `team_agents`, `agent_definitions`, `project_skills` and the project and key rows needed to authorize them (never passwords, sessions or invitations) and may `SELECT` plus `INSERT` plus `UPDATE` on `completions` metadata and access workspace wiki, workspace skills and memory through the fake filesystem api. No direct agent sql may be allowed. The chat cron path adds no grant: schedule configuration, the occurrence ledger and the prompt and settings snapshots are written by Laravel only, and Go reaches them through the internal service channel.

## Inputs and outputs

### Input to the auth layer

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| `POST /api/v1/api-keys` with `name`, capability `scopes`, `expires_at` and header `X-Envai-Project-Id` | object | Yes | Session-authenticated creation payload with configurable expiry including never; it does not include workspace or chat grants and cannot be sent with an api key |
| jwt bearer on streaming request | string | Yes | Long lived jwt for Go cryptographic validation on every stream open |
| `workspace_id` | string | Yes | Isolation key for wiki, skills and memory; Go authorizes project membership from Postgres |
| `chat_id` | string | Yes | Conversation key (`cht_<ulid>`) inside the workspace; Go authorizes its workspace relationship from Postgres |
| internal service credential | string | Yes | Dedicated scoped credential for the chat cron channel between control plane and execution plane; project api keys are never reused for it |

### Output from the auth layer

| Output | Type | Nullable | Description |
| --- | --- | --- | --- |
| project key token | string | No | `envai_sk_<ulid><jwt>` shown once at creation |
| jwks document | object | No | `GET /.well-known/jwks.json` with all signing keys, active and retired |
| authorization verdict for `workspace_id` plus `chat_id` | boolean | No | Local Go decision without Laravel round trip |
| completions metadata | record | No | Duration, usage and cost_usd aggregated per completion without content |

## Edge and failure cases

- **Expired jwt**: reject with a stable unauthenticated error before any Postgres read.
- **Revoked jwt with a far future expiry**: reject through the Redis `jti` denylist even when `exp` is not yet reached.
- **Key with no expiry**: stays valid until revocation. Go must not infer a default expiry.
- **Workspace of another project**: reject with a stable permission error after Go verifies from Postgres that `workspace_id` does not belong to the project in jwt `sub`.
- **Chat not in requested workspace**: reject with a stable permission error after Go verifies from Postgres that `chat_id.workspace_id != workspace_id`.
- **Parallel streams on different chat ids with the same workspace**: allowed. One of them being revoked must not affect the other.
- **Content request on completions history**: must never return message content. Only metadata is persisted.
- **jwks cache stale during key rotation**: refresh the cache and retry the signature check once before rejecting.

## Acceptance criteria

- [ ] Project keys are long lived jwt values created by authorized sessions through `POST /api/v1/api-keys` with configurable expiry including never and distinct scopes per key.
- [ ] The control plane and the Go gateway expose api key and streaming endpoints
      only under the canonical `/api/v1` prefix. Legacy `/v1` paths are rejected
      without redirect, in particular for `POST` and streaming requests.
- [ ] The control plane stores `jti` (`key_<ulid>`), the sha256 hash of the token, `kid` (`sig_<ulid>`), nullable `expires_at` and `revoked_at`, owning `project_id`, nullable creator audit, `name` and capability `scopes`; the plaintext `envai_sk_<ulid><jwt>` is shown once and never persisted. `GET /.well-known/jwks.json` exposes every signing key, active and retired, and rotation retires the previous key while tokens signed with it stay valid until expiry.
- [ ] The Go gateway validates `Authorization: Bearer <jwt>` at the handshake through cached jwks and the Redis `jti` denylist set without calling Laravel for every chunk, caches only positive revocation verdicts locally for around 10 seconds, falls back to the Postgres api key row on Redis miss or error, and the `api-keys:sync-deny-list` command reconciles the denylist from Postgres every minute; api key, workspace and chat ownership are authorized through Postgres.
- [ ] The jwt contains no workspace or chat access claim, so a key issued before workspace creation can create and access later workspaces of the project in its `sub`.
- [ ] `workspace_id` isolates workspace wiki, workspace skills and memory (while `project_skills` provides read-only project-scoped skills across the project's workspaces without merging fake-filesystem partitions) and `chat_id` isolates conversations, history and the event stream per run contract.
- [ ] Parallel streams for several `chat_id` values on the same `workspace_id` are allowed and a revoked key stops working immediately (new requests are rejected at once, open SSE authorization is revalidated at most every 5 seconds, and the defaults in [Company and project tenancy directive](DRC-envai-company-project-tenancy.md) apply).
- [ ] The team for an execution is resolved from the mandatory `chat.team_id` with no platform default team fallback and no per completion team override.
- [ ] A key is never resolved to a user, never checks its creator's membership, stays valid after the creator is removed or deleted, and cannot manage keys.
- [ ] `completions` is persisted as metadata only with `usage`, `cost_usd` and optional `content_hash` and pricing is the sum of the OpenRouter usage.cost, Sprite and tool cost per completion.
- [ ] Model resolution and the per turn `model` override are specified only in the linked orchestration and streaming directives, no one year deprecation or universal silent fallback rule remains here, and the override adds no scope, claim or SQL grant, with authentication and project, workspace and chat authorization evaluated before model validation.
- [ ] The internal cron service channel uses dedicated scoped service credentials with fixed targets, replay protection and tenant re-authorization; internal endpoints are not exposed by the edge and Go gains no new SQL grants.

## Constraints and non goals

- This directive does not define the Agent Team Protocol streaming envelope. That is defined in `docs/agent-team-protocol.md` and the streaming interface directive.
- This directive does not define team orchestration internals beyond isolation and auth.
- This directive does not define billing invoices. It defines the per completion cost aggregation that billing consumes. Company credit, top-ups, and spend caps are defined in the [company credit and spend limits directive](../billing/DRC-company-credit-and-spend-limits.md).
- Fine grained api key capability scopes beyond the fixed `completions:write` scope remain a future auth task. This directive fixes jwt creation, rotation, revocation and the database authorization of workspace and chat ownership, not the scope matrix.

## Open questions

- Should `scopes` support fine grained permissions such as read only on wiki versus read write on memory per workspace?
- Should completions metadata with no content be enough for debugging or does an opt in temporary retention of content per workspace need to be added behind explicit consent?
