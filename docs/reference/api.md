# HTTP API reference

Envai Teams exposes a combined HTTP and Server-Sent Events (SSE) surface across two runtime planes:

- The **control plane** (Laravel 13) serves CRUD operations for API keys, models, agent definitions, teams, client tools, workspaces, workspace files, managed Wiki V1 resources, chats, completion metadata, image generations, and public JWKS documents.
- The **execution plane** (Go gateway) serves the Agent Team Protocol (ATP) chat execution and streaming endpoints. Streaming bytes never pass through the PHP control plane.

The authoritative machine-readable specification for both planes is [`packages/contracts/openapi.yaml`](../../packages/contracts/openapi.yaml) (`docs/openapi.yaml` is maintained as a byte-identical compatibility mirror).

## Base URL and path prefix

In all examples across this documentation, `$BASE_URL` represents the root service origin (scheme, host, and optional port, such as `https://your-envai-origin.example` or `http://localhost:8111`) **without** a trailing `/api/v1`.

- **Canonical `/api/v1` prefix**: every public API endpoint on both planes lives under `$BASE_URL/api/v1/...`.
- **Root-origin JWKS exceptions**: the two public JSON Web Key Set endpoints are served at the root origin outside `/api/v1`:
  - `GET $BASE_URL/.well-known/jwks.json`
  - `GET $BASE_URL/.well-known/wiki-webhook-jwks.json`
  In `packages/contracts/openapi.yaml`, top-level `servers` entries include the `/api/v1` base path (`http://localhost:8111/api/v1` and `http://localhost:8081/api/v1`), whereas those two `.well-known` paths override `servers` at the operation level (`http://localhost:8111`) so code generators resolve them against the root origin.
- **No legacy `/v1` alias**: requests to `/v1` or `/v1/*` are rejected with `404 Not Found` and are never redirected.
- **Internal health probes**: `GET /api/v1/up` (`healthCheck`) is the public OpenAPI health endpoint. Unprefixed `GET /up` (Laravel), `GET /health` (Go gateway), and `GET /healthz` (Caddy edge) are internal container probes.

## Contract version negotiation

Canonical ATP v3 execution routes, authenticated Wiki V1 and source routes, and completion metadata reads negotiate the contract version through the `X-Envai-Contract-Version` request and response header:

```text
X-Envai-Contract-Version: 3
```

1. Send `X-Envai-Contract-Version: 3` on every request to `/api/v1/atp/v3/*`, `/api/v1/workspaces/{workspace_id}/files/sources*`, `/api/v1/workspaces/{workspace_id}/wiki/*`, and `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions*`.
2. Require `X-Envai-Contract-Version: 3` in the response headers before parsing JSON bodies or consuming an SSE stream. Negotiated responses also include `Vary: X-Envai-Contract-Version`.
3. Omitting the header defaults to legacy version `2`, which is rejected with `426 Upgrade Required` (`error.code: "contract_upgrade_required"`, header `X-Envai-Required-Contract-Version: 3`) on all `/api/v1/atp/v3/*` routes, all legacy `/api/v1/chats/{chat_id}/*` mutations, all authenticated Wiki V1 routes, and any completion page or legacy event tail containing nullable or non-USD costs.
4. Sending a malformed, duplicate, or unsupported header value (anything other than a single `2` or `3`) returns `400 Bad Request` (`error.code: "unsupported_contract_version"`).

Unrelated control-plane CRUD endpoints (`/api/v1/workspaces`, `/api/v1/agents`, `/api/v1/teams`, `/api/v1/tools`, `/api/v1/models`, `/api/v1/api-keys`, `/api/v1/images/*`) and the public `/.well-known/*` endpoints do not require `X-Envai-Contract-Version`.

## Combined OpenAPI operations by resource group

The tables below list every operation defined in [`packages/contracts/openapi.yaml`](../../packages/contracts/openapi.yaml), showing the full request path relative to `$BASE_URL`.

### System and public JWKS

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/api/v1/up` | `healthCheck` | Control | None | Public health check (`{"data":{"status":"up"}}`). |
| `GET` | `/.well-known/jwks.json` | `getJwks` | Control | None | Public Ed25519 signing keys (`kid: sig_<ulid>`) for API key JWTs and client tool signatures. |
| `GET` | `/.well-known/wiki-webhook-jwks.json` | `getWikiWebhookJwks` | Control | None | Public Ed25519 signing keys for outgoing Wiki V1 webhook verification. |

### API keys

See [Authentication reference](authentication.md) for token format, scopes, and revocation details.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/api-keys` | `createApiKey` | Control | Bearer or session | Create an API key (`30d`, `90d`, `1y`, or `never`); returns one-time `data.token`. |
| `GET` | `/api/v1/api-keys` | `listApiKeys` | Control | Bearer or session | List API key metadata owned by the caller (never returns `token`). |
| `DELETE` | `/api/v1/api-keys/{key_id}` | `deleteApiKey` | Control | Bearer or session | Revoke an API key (`204 No Content`). |

### Models

See [Models reference](models.md) for catalog filtering, role defaults, and fallback rules.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/api/v1/models` | `listModels` | Control | Bearer or session | List available LLM catalog entries (`type: "llm"`), caller teams (`type: "team"`), and platform role defaults. |

### Agents

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/agents` | `createAgent` | Control | Bearer or session | Create an agent definition (`agt_<ulid>`, `mode: "primary" \| "subagent"`). |
| `GET` | `/api/v1/agents` | `listAgents` | Control | Bearer or session | List agent definitions owned by the caller. |
| `GET` | `/api/v1/agents/{agent_id}` | `getAgent` | Control | Bearer or session | Get an agent definition. |
| `PUT` | `/api/v1/agents/{agent_id}` | `updateAgent` | Control | Bearer or session | Update an agent definition (`config.max_tokens` is prohibited). |
| `DELETE` | `/api/v1/agents/{agent_id}` | `deleteAgent` | Control | Bearer or session | Delete an agent definition (`204 No Content`). |

### Teams

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/teams` | `createTeam` | Control | Bearer or session | Create a team (`team_<ulid>`) with `orchestrator_id` and `members`. |
| `GET` | `/api/v1/teams` | `listTeams` | Control | Bearer or session | List teams owned by the caller. |
| `GET` | `/api/v1/teams/{team_id}` | `getTeam` | Control | Bearer or session | Get a team and its ordered members. |
| `PUT` | `/api/v1/teams/{team_id}` | `updateTeam` | Control | Bearer or session | Update a team's metadata, orchestrator, or members. |
| `DELETE` | `/api/v1/teams/{team_id}` | `deleteTeam` | Control | Bearer or session | Delete a team (`204 No Content`; returns `422` if chats still reference the team). |

### Client tools

See [Client tools](../guides/client-tools.md) for registration, agent authorization, and signature verification.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/tools` | `createUserTool` | Control | Bearer or session | Register a user-scoped client tool (`twl_<ulid>`). |
| `GET` | `/api/v1/tools` | `listUserTools` | Control | Bearer or session | List the caller's registered client tools. |
| `GET` | `/api/v1/tools/{name}` | `getUserTool` | Control | Bearer or session | Get a single client tool by `name`. |
| `PUT` | `/api/v1/tools/{name}` | `updateUserTool` | Control | Bearer or session | Update `description`, `parameters`, or `timeout_seconds` of a client tool. |
| `DELETE` | `/api/v1/tools/{name}` | `deleteUserTool` | Control | Bearer or session | Delete a client tool (`204 No Content`). |

### Workspaces and workspace files

See [Workspace knowledge](../guides/workspace-knowledge.md) for `/wiki`, `/skills`, and `/MEMORY.md` usage.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/workspaces` | `createWorkspace` | Control | Bearer or session | Create a workspace (`wsp_<ulid>`; `team_id` is prohibited). |
| `GET` | `/api/v1/workspaces` | `listWorkspaces` | Control | Bearer or session | List workspaces owned by the caller. |
| `GET` | `/api/v1/workspaces/{workspace_id}` | `getWorkspace` | Control | Bearer or session | Get a workspace. |
| `PUT` | `/api/v1/workspaces/{workspace_id}` | `updateWorkspace` | Control | Bearer or session | Update a workspace's `name` or `metadata`. |
| `GET` | `/api/v1/workspaces/{workspace_id}/files` | `indexWorkspaceFiles` | Control | Bearer or session | Read a file or list a directory (`?path=/...`). |
| `POST` | `/api/v1/workspaces/{workspace_id}/files` | `createWorkspaceFile` | Control | Bearer or session | Create a workspace file (`path`, `content`). |
| `PUT` | `/api/v1/workspaces/{workspace_id}/files` | `updateWorkspaceFile` | Control | Bearer or session | Overwrite an existing workspace file (`path`, `content`). |
| `DELETE` | `/api/v1/workspaces/{workspace_id}/files` | `deleteWorkspaceFile` | Control | Bearer or session | Delete a workspace file or directory (`?path=/...&recursive=false`). |
| `GET` | `/api/v1/workspaces/{workspace_id}/files/download` | `downloadWorkspaceFile` | Control | Bearer or session | Download raw bytes of a workspace file (`?path=/...`). |
| `POST` | `/api/v1/workspaces/{workspace_id}/files/convert-to-pdf` | `convertWorkspaceFileToPdf` | Control | Bearer or session | Convert a `.md`, `.markdown`, or `.txt` file to PDF (`path`). |

### Chat attachments

These control-plane routes require authentication, `X-Envai-Contract-Version: 3`, and an enabled `chat_attachments` capability. Upload and retry require separate `Idempotency-Key` values. See [chat attachments](../guides/chat-attachments.md).

| Method | Path from `$BASE_URL` | `operationId` | Summary |
| --- | --- | --- | --- |
| `POST` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments` | `uploadChatAttachment` | Upload one immutable original; return asynchronous conversion metadata. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments` | `listChatAttachments` | Recover attachment metadata for this chat. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments/{attachment_id}` | `getChatAttachment` | Read lifecycle, conversion diagnostics and attributed cost. |
| `DELETE` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments/{attachment_id}` | `deleteChatAttachment` | Withdraw immediately and clean private objects. |
| `POST` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments/{attachment_id}/retry` | `retryChatAttachment` | Explicitly retry an eligible failed conversion. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/attachments/{attachment_id}/download?kind=original` | `downloadChatAttachment` | Download the original; choose `kind=derived` for canonical Markdown. |

Send ready ordered `attachment_ids` with the message and a stable message `Idempotency-Key`. Pending or failed selected files block the turn. The acknowledgment confirms the same IDs and turn; `turn.started` adds an attachment manifest while its displayed input remains the user's text. There is no automatic Wiki indexing or multimodal model routing.

### Managed Wiki V1

All authenticated routes in this table require `X-Envai-Contract-Version: 3`. See [Workspace knowledge](../guides/workspace-knowledge.md) and [Wiki V1 integration](../wiki.md).

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/workspaces/{workspace_id}/files/sources` | `uploadWikiSource` | Control | Bearer or session | Upload a source document (`multipart/form-data`, `Idempotency-Key` required). |
| `GET` | `/api/v1/workspaces/{workspace_id}/files/sources/{file_id}` | `getWikiSource` | Control | Bearer or session | Get source conversion, lifecycle, indexing, and `usage_cost` metadata. |
| `GET` | `/api/v1/workspaces/{workspace_id}/files/sources/{file_id}/download` | `downloadWikiSource` | Control | Bearer or session | Download the original uploaded source while in RAW visibility. |
| `POST` | `/api/v1/workspaces/{workspace_id}/wiki/outbox/files` | `withdrawWikiSource` | Control | Bearer or session | Withdraw a source to the outbox (`file_id`). |
| `POST` | `/api/v1/workspaces/{workspace_id}/wiki/inbox/runs` | `createWikiInboxRun` | Control | Bearer or session | Queue an inbox operation (`webhook_url`, `Idempotency-Key` required). |
| `POST` | `/api/v1/workspaces/{workspace_id}/wiki/outbox/runs` | `createWikiOutboxRun` | Control | Bearer or session | Queue an outbox operation (`webhook_url`, `Idempotency-Key` required). |
| `POST` | `/api/v1/workspaces/{workspace_id}/wiki/syncs` | `createWikiSyncRun` | Control | Bearer or session | Queue a combined inbox-then-outbox sync operation (`webhook_url`, `Idempotency-Key` required). |
| `GET` | `/api/v1/workspaces/{workspace_id}/wiki/operations/{operation_id}` | `getWikiOperation` | Control | Bearer or session | Get operation status, phase outcomes, and `usage_cost`. |
| `GET` | `/api/v1/workspaces/{workspace_id}/wiki/categories` | `listWikiCategories` | Control | Bearer or session | List workspace wiki categories and `catalog_revision`. |
| `GET` | `/api/v1/workspaces/{workspace_id}/wiki/categories/{category_id}/index` | `getWikiCategoryIndex` | Control | Bearer or session | Read deterministic category index entries (`all=true` or `from`/`to`, optional `type` and `catalog_revision`). |

### Chats and completion metadata

Completion endpoints support contract negotiation (`X-Envai-Contract-Version: 3` exposes nullable `cost_usd`, `billing`, `usage_cost`, and `terminal_snapshot`).

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/workspaces/{workspace_id}/chats` | `createChat` | Control | Bearer or session | Create a chat (`cht_<ulid>`) bound to a mandatory `team_id`. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats` | `listChats` | Control | Bearer or session | List chats in a workspace. |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}` | `getChat` | Control | Bearer or session | Get a chat record (including server-managed nullable `title`). |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions` | `listCompletions` | Control | Bearer or session | List turn completion metadata records (no message content). |
| `GET` | `/api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions/{completion_id}` | `getCompletion` | Control | Bearer or session | Get a single completion metadata record and optional `terminal_snapshot`. |

### Chat execution and capabilities (ATP)

Execution-plane endpoints require `Authorization: Bearer envai_sk_...` (web session cookies are not accepted). Canonical `/api/v1/atp/v3/*` routes require `X-Envai-Contract-Version: 3`.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/messages` | `sendChatMessage` | Execution | Bearer | Send a user message and start a turn (`202 Accepted`). Optional `attachment_ids`, strict boolean `anonymize` (default `false`), and `dictionary` seed overlay; see [PII anonymization](../guides/pii-anonymization.md). |
| `GET` | `/api/v1/atp/v3/chats/{chat_id}/dictionary` | `recoverChatDictionary` | Execution | Bearer | Recover the chat's current encrypted-at-rest dictionary, or the delta of one turn with `?turn_id=<id>`. Always `Cache-Control: no-store`; `503` when PII is not configured. |
| `GET` | `/api/v1/atp/v3/chats/{chat_id}/events` | `streamChatEvents` | Execution | Bearer | Stream or replay (`?after=<seq>`) ATP events over SSE (`text/event-stream`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/cancel` | `cancelChatTurn` | Execution | Bearer | Cancel the active turn (`202 Accepted`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/steer` | `steerChatTurn` | Execution | Bearer | Record guidance (`turn.steered`) for the active turn; does not inject into the running LLM loop (`steer` is not in `capabilities.features`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/tool-output` | `resolveChatTool` | Execution | Bearer | Resolve a pending client tool call (`204 No Content`, single-use per `call_id`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/approval` | `resolveChatApproval` | Execution | Bearer | Reserved approval endpoint; currently returns `409 Conflict` (`approval` is not in `capabilities.features`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/fork` | `forkChat` | Execution | Bearer | Copy conversation context into a newly created destination chat (`destination_chat_id`). |
| `POST` | `/api/v1/atp/v3/chats/{chat_id}/restore` | `restoreChat` | Execution | Bearer | Rebuild in-memory orchestrator state from `orchestrator_context` (assistant entries may carry `tool_calls`; `[LABEL_N]` references require a live chat dictionary). |
| `GET` | `/api/v1/atp/v3/capabilities` | `getCapabilities` | Execution | Bearer | Advertised ATP v3 protocol version, families, 18 base emitted event types, tool kinds, and features. `turn.dictionary.delta` and the `pii_anonymization` feature appear only when the gateway has PII anonymization configured, and `chat_attachments` only when attachments are enabled. |
| `GET` | `/api/v1/chats/{chat_id}/events` | `streamChatEventsLegacy` | Execution | Bearer | Legacy finite historical SSE replay (rejects v3 or nullable-cost tails with `426`). |
| `GET` | `/api/v1/capabilities` | `getCapabilitiesLegacy` | Execution | Bearer | Legacy capabilities read endpoint. |

> [!note]
> The Go router also registers legacy `POST /api/v1/chats/{chat_id}/{messages,cancel,steer,tool-output,approval,fork,restore}` handlers only to reject them before side effects with `426 Upgrade Required` (`contract_upgrade_required`). Always call `/api/v1/atp/v3/...`.

### Images, artifacts, webhooks, and local test routes

See [Image generation](../guides/image-generation.md) for the client workflow.

| Method | Path from `$BASE_URL` | `operationId` | Plane | Auth | Summary |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/api/v1/images/models` | `listImageModels` | Control | Bearer or session | List the canonical image model catalog, providers, price classes, and `model_settings`. |
| `POST` | `/api/v1/images/uploads` | `uploadImage` | Control | Bearer or session | Upload a staged input image (`upl_<ulid>`, 2-hour staging window, single-generation binding). |
| `POST` | `/api/v1/images/generations` | `createImageGeneration` | Control | Bearer or session | Start an asynchronous image generation (`igr_<ulid>`, `202 Accepted`, 2-hour retention window). |
| `GET` | `/api/v1/images/generations/{record}` | `getImageGeneration` | Control | Bearer or session | Get image generation lifecycle status, normalized result, and signed artifact download URLs. |
| `GET` | `/api/v1/artifacts/download` | `downloadArtifact` | Control | Signed URL query | Download a generated artifact before `expires_at` (`generation`, `artifact`, `expires`, `signature`). |
| `POST` | `/api/v1/webhooks/providers/{provider}` | `handleProviderWebhook` | Control | Provider signature | Inbound callback endpoint for upstream image providers (`fal`, `replicate`, `bfl`, etc.). |
| `POST` | `/api/v1/tests/images/generate` | `testGenerateImage` | Control | Local/testing only | Bootstrap dry-run test route restricted to `local` and `testing` environments (`404` elsewhere). |

In addition to the OpenAPI operations above, `apps/control-plane/routes/api.php` registers two internal or provider-specific wiki routes that use independent authentication contracts rather than caller bearer tokens:

- `POST /api/v1/internal/wiki/dispatch` (internal service-to-service wiki dispatch between Go and Laravel)
- `POST /api/v1/wiki/providers/elevenlabs/callback` (inbound ElevenLabs HMAC callback for audio transcription; see [Wiki document conversion](../wiki-conversion.md))

## Authoritative schemas and fixtures

Instead of copying full JSON Schema definitions, use the canonical contract files in `packages/contracts/`:

- [`packages/contracts/openapi.yaml`](../../packages/contracts/openapi.yaml): OpenAPI 3.1.0 request, response, parameter, and error schemas.
- [`packages/contracts/events.json`](../../packages/contracts/events.json): ATP v3 event envelope and per-event payload definitions (`v: 3`).
- [`packages/contracts/events-v2.json`](../../packages/contracts/events-v2.json): Immutable historical ATP v2 event schema (`v: 2`).
- [`packages/contracts/wiki.json`](../../packages/contracts/wiki.json): Wiki V1 `WikiSource`, `WikiOperation`, `Categories`, `CategoryIndex`, `UsageCost`, and `WikiWebhookEvent` schemas.
- [`packages/contracts/terminal-snapshot.json`](../../packages/contracts/terminal-snapshot.json): `CompletionTerminalSnapshot` schema for `data.terminal_snapshot` on `GET .../completions/{completion_id}`.
- [`packages/contracts/EXAMPLES.md`](../../packages/contracts/EXAMPLES.md) and [`packages/contracts/fixtures/`](../../packages/contracts/fixtures/): Synthetic ATP v3, completion terminal, control-plane HTTP, and Wiki V1 payloads.
