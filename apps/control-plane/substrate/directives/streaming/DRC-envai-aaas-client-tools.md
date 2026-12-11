---
type: api
priority: high
area: streaming
---

# Client tools with EdDSA/JWKS signature

## Purpose and context

Client tools are tool calls the orchestrator (or a subagent) delegates to the caller's environment instead of executing server-side. The caller receives `agent.tool.request`, executes the function locally, and posts the result back to `POST /api/v1/chats/{chat_id}/tool-output`. This directive defines: the registration model (project-scoped, shared across all workspaces of the project), the permission model (`agent_definition.external_tools_enabled` as the sole authorization mechanism), the signature scheme that lets the client verify the tool request originated from the execution plane, the timeout model, idempotency guarantees, and the SDK contract.

Ownership authority: [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) prevails. Client tools belong to a project, never to the user who registered them, and every earlier statement of user-scoped registration or user-owned visibility is superseded by project scope.

The signature reuses the existing JWKS infrastructure: the execution plane signs every `agent.tool.request` payload with the same Ed25519 key that signs API key JWTs, the client verifies with the public key from `/.well-known/jwks.json`, and `kid` enables key rotation without breaking running clients.

## Actors and roles

- **Execution plane gateway**: signs every `agent.tool.request` before emitting it on the stream. Validates `tool-output` calls for idempotency and timeout.
- **Client**: a project API key holder (or the integration acting through it) that receives `agent.tool.request`, verifies the EdDSA signature with the public JWKS key, executes the function, and posts the result.
- **Client SDK** (TypeScript/Python/Go): encapsulates signature verification, canonical request serialization, and timeout handling so integrators never implement verification by hand.
- **Orchestrator/subagent**: emits `agent.tool.request` through the standard LLM tool-calling loop; unaware of signatures.

## Implementation requirements

### Signature scheme

The execution plane signs a canonical representation of the tool request:

```text
canonical = tool_call_id || "\n" || tool_name || "\n" || canonical_json(arguments)
```

Where `canonical_json` is the JSON serialization of `arguments` with sorted keys, no whitespace outside strings, and `/` unescaped, matching RFC 8785 (JSON Canonicalization Scheme). The signature covers the Ed25519 signature of `canonical` encoded as unpadded base64url.

`agent.tool.request` carries the signature inline:

```json
{
  "call_id": "tc_01j5...",
  "tool_name": "send_email",
  "kind": "client",
  "args": { "to": "user@example.com", "body": "..." },
  "signature": {
    "alg": "EdDSA",
    "kid": "sig_01j5...",
    "sig": "base64url_no_padding..."
  }
}
```

- `call_id`: unique tool call id `tc_<ulid>`, 29 characters (`tc_` plus a 26-character ULID).
- `tool_name`: the function name registered for the project, shared across all workspaces of the project.
- `kind`: always `client` for these requests.
- `args`: JSON object with the tool arguments.
- `signature.alg`: always `EdDSA`.
- `signature.kid`: key id matching a key in `/.well-known/jwks.json`. The client fetches JWKS once and caches it, re-fetching only on an unknown `kid`.
- `signature.sig`: unpadded base64url Ed25519 signature over the canonical payload.

No shared secret exists between server and client: the client needs only the public JWKS endpoint, which is unauthenticated.

### Verification (client side)

1. Receive `agent.tool.request`.
2. Fetch `/.well-known/jwks.json` (cached; re-fetch only on cache miss for `kid`).
3. Extract the public key for `signature.kid`.
4. Build the canonical payload: `call_id + "\n" + tool_name + "\n" + canonical_json(args)`.
5. Verify `signature.sig` against the canonical payload with the public key.
6. Reject the request (do not execute) if verification fails.

The SDK performs all six steps transparently and throws a typed `SignatureVerificationError` on failure.

### Tool timeout

Every client tool definition carries an optional `timeout_seconds` (default 120). The execution plane starts a timer when `agent.tool.request` is emitted. If `tool-output` does not arrive within `timeout_seconds`, the gateway emits `agent.tool.result` with `is_error: true` and code `tool_timeout`, and the branch resumes with the error.

`timeout_seconds` is configured by the client when registering tool definitions on the control plane, not by the execution plane. The value travels through the team and agent resolution chain and reaches the gateway as part of the tool metadata.

### Idempotency

`POST /api/v1/chats/{chat_id}/tool-output` is idempotent by `call_id`:

- First call with a given `call_id`: the branch resumes, `agent.tool.result` is emitted and the endpoint answers `204 No Content`.
- Subsequent calls with the same `call_id` while the tool is still pending: `409 Conflict` with code `tool_already_resolved`.
- Calls after the tool has timed out: `409 Conflict` with code `tool_timed_out`.
- Unknown `call_id` (or a `call_id` belonging to a different chat): `404 Not Found`, without leaking existence across chats.

The client may safely retry `tool-output` on network errors; the gateway deduplicates via a tombstone kept for the whole chat lifetime in memory.

### Endpoint shape

```http
POST /api/v1/chats/{chat_id}/tool-output
Authorization: Bearer <api_key_jwt>
Content-Type: application/json

{
  "call_id": "tc_01j5...",
  "output": "{\"sent\": true, \"message_id\": \"msg_123\"}",
  "is_error": false
}
```

Success answers `204 No Content`. Errors: `400 invalid_request` (malformed body), `401` (missing or invalid bearer token), `404 not_found` (unknown or cross-chat `call_id`, no leak), `409 conflict` (`tool_already_resolved` or `tool_timed_out`), `422 validation_error` (`call_id` or `output` missing).

`output` is a JSON string (double-encoded, matching the OpenAI/ATP convention). When the client cannot execute the tool, `is_error` is true and `output` carries an error object:

```json
{
  "call_id": "tc_01j5...",
  "output": "{\"code\": \"network_timeout\", \"message\": \"Failed to connect to SMTP after 30s\"}",
  "is_error": true
}
```

### Tool registration (control plane, project-scoped)

Client tools are **project-scoped resources**, registered on the control plane by an authorized project member (explicit `X-Envai-Project-Id` project context on a session) or by a key of the project, and shared across all workspaces of the project. A tool is never tied to its creator, which is nullable audit only. The CRUD surface lives under the project scope:

```text
POST   /api/v1/tools        register a client tool
GET    /api/v1/tools        list the project's client tools
GET    /api/v1/tools/{name} get a single tool
PUT    /api/v1/tools/{name} update (description, parameters, timeout_seconds only)
DELETE /api/v1/tools/{name} remove
```

A tool is registered once per project, then **visible to agents** through `agent_definition.external_tools_enabled` (see "Permission model" below): a tool of the project is visible to agents in any chat of that project, across all its workspaces, and never to another project. The registration shape:

```json
{
  "name": "send_email",
  "kind": "client",
  "description": "Send an email through the client's SMTP server",
  "parameters": {
    "type": "object",
    "properties": {
      "to": { "type": "string", "description": "Recipient email" },
      "subject": { "type": "string" },
      "body": { "type": "string" }
    },
    "required": ["to", "subject", "body"]
  },
  "timeout_seconds": 120
}
```

- `name`: unique per project (unique `(project_id, name)` in the project tool registry), matching `^[a-z][a-z0-9_]{0,254}$`. The same name may be registered by different projects. Used to match `agent_definition.external_tools_enabled` entries. Reserved platform tool names are rejected: `read`, `list`, `stat`, `write`, `execute`, `wiki_read`, `wiki_ls`, `wiki_write`, `skill_read`, `skill_list`, `skill_write`, `exa_search`, `exa_contents`, `calculator`, `convert_units`, `delegate_task`, `cron`.
- A legacy client tool registration whose name collides with a reserved native tool is filtered at exposure and dispatch: the native tool wins and the colliding registration never reaches the model as a client tool.
- `kind`: always `client`.
- `description`: shown to the LLM as the tool description.
- `parameters`: JSON Schema for the tool arguments, shown to the LLM.
- `timeout_seconds`: optional, defaults to 120. Max 600.

### Permission model

The `agent_definition.external_tools_enabled` field is the sole authorization mechanism for client tools. It is a flat name list (the field `agent_definition.tools` does not exist):

```json
{
  "name": "coder",
  "role": "member",
  "external_tools_enabled": ["send_email", "lookup_order"],
  "tools_enabled": ["execute", "read", "write"],
  "system_prompt": "...",
  "config": { "temperature": 0.3, "timeout_seconds": 300 }
}
```

Rules:

- An agent sees a client tool only when the tool name is **both** in `agent_definition.external_tools_enabled` **and** registered in the same project. All workspaces of the project share the registry: a tool registered once is visible to agents in any chat of that project. A name in `external_tools_enabled` without a matching project registration drops silently at runtime (log warning, agent does not see it).
- A client tool registered in the project but absent from `external_tools_enabled` is invisible to that agent.
- **No further derived restrictions apply to client tools.** The `external_tools_enabled` list on the definition is the complete authorization. If `coder` has `send_email`, a subagent delegated from `coder` also sees `send_email`. If you do not want a subagent to call a client tool, do not put it in its definition.
- Permissions derive and restrict only for **built-in capabilities** (`read`, `write`, `execute`, `wiki_write`, `skill_write`). Client tools are not in the derived permission set: they are either present in the agent's definition or not.

### Runtime resolution

When the gateway initializes an agent for a turn, it builds the final tool list:

1. Load built-in tools always present (`read`, `stat`, `list`, `skill_list`, `skill_read`, `wiki_ls`, `wiki_read`), gated on derived permissions for write variants.
2. Load server tools declared in `agent_definition.tools_enabled` (`websearch`, `calculator`, `convert_units`, `cron`), gated on derived server-tool permissions for the orchestrator and subagents alike.
3. Load client tools: for every `t` in `agent_definition.external_tools_enabled` that matches a name in the project's tool registry (`project_tools`), inject the tool with its description, JSON Schema parameters, and `kind: "client"`. If no project match exists, log `tool_not_registered` and skip.
4. The LLM sees a standard function-call shape (name, description, parameters). When it emits a tool call, the gateway intercepts by `kind`, signs the client ones, and emits `agent.tool.request`.

The execution plane reads the project tool registry directly from Postgres, filtered by the project of the chat and cached per project with a TTL of 60 seconds to avoid re-reading on every agent initialization; no control-plane HTTP round trip is involved. There is no cross-plane invalidation signal, so delete and update operations take up to 60 seconds to affect running turns.

### SDK contract

The SDK exposes one function per platform:

```typescript
verifyToolRequest(event: AgentToolRequest, jwksUrl: string): VerifiedToolRequest
resolveToolOutput(chatId: string, callId: string, output: object, isError: boolean): Promise<void>
```

`verifyToolRequest` fetches JWKS on first call (cached in memory), verifies the signature, and returns the verified request or throws `SignatureVerificationError`. `resolveToolOutput` POSTs to the gateway and handles 409 idempotency responses transparently.

SDKs are published as:

- `@digitalygo/envai-client` (TypeScript/npm)
- `digitalygo/envai-client` (Python/pip)
- `github.com/digitalygo/envai-client` (Go)

### Events on the stream

- `agent.tool.request`: emitted when a client tool is called. Carries `call_id`, `tool_name`, `kind: "client"`, `args`, and `signature`. The issuing agent suspends.
- `agent.tool.result`: emitted when `tool-output` resolves. Carries `call_id`, `output`, and `is_error`. The issuing agent resumes.

No `agent.tool.start`/`delta`/`complete` for client tools: they use the `request`/`result` pair because execution happens outside the platform.

## Inputs and outputs

| Input | Required | Description |
| --- | --- | --- |
| `call_id` on `tool-output` | Yes | Tool call being resolved |
| `output` on `tool-output` | Yes | Result as JSON string |
| `is_error` on `tool-output` | No | Whether the client failed to execute, optional (default false) |
| `signature` on `agent.tool.request` | Yes | EdDSA signature for client verification |

| Output | Nullable | Description |
| --- | --- | --- |
| `agent.tool.request` on stream | No | Client tool call with signature |
| `agent.tool.result` on stream | No | Resolution echoed from `tool-output` |
| `agent.tool.result` (timeout) | No | Auto-emitted on timeout with `is_error: true` |

## Edge and failure cases

- **Signature mismatch**: the client must reject the request and not execute. No server-side action: the client simply never calls `tool-output`.
- **Unknown `kid`**: the client re-fetches JWKS. If the key is not found, the request is rejected.
- **Tool timeout**: the gateway emits `agent.tool.result` with `is_error: true` and code `tool_timeout`. The branch resumes with the error.
- **Duplicate `call_id`**: `409 Conflict` with code `tool_already_resolved` if the tool is still pending, `tool_timed_out` if it already expired.
- **`tool-output` for an unknown `call_id`**: `404 Not Found`.
- **`tool-output` for a `call_id` belonging to a different chat**: `404 Not Found` (existence not leaked).

## Constraints and non-goals

- **Tool registration is project-scoped.** A client tool is registered once per project and matched to agents by name through `agent_definition.external_tools_enabled`. No separate per-agent registration; one registry is shared across all workspaces of the project. User-scoped registries are no longer normative.
- **Workspace and chat isolation is unaffected.** The project-level tool registry does not change which workspace a chat belongs to or who may access it; it only changes where client tool definitions live and how they are matched.
- **`agent_definition.external_tools_enabled` is the sole authorization.** If a tool name is in the list, the agent can call it (subject to registration in that same project). No further derived restrictions: client tools are either present or not. Derived permissions restrict only built-in capabilities.
- The signature covers `call_id`, `tool_name`, and `args` only. The client is identified by the project key JWT on the `tool-output` call, not in the signature. A key of the same project other than the turn key may resolve a tool output, and the action key is recorded separately without rewriting the turn attribution.
- The native `cron` tool is not a client tool: it is never registered through `POST /api/v1/tools`, its name is reserved, and exposure and dispatch are gated by `tools_enabled` plus derived native permissions. It grants no direct SQL access.
- The execution plane signs with its own Ed25519 key, the same key that signs API key JWTs. No separate signing keypair for tool requests.
- No shared secret or HMAC: the client verifies with public JWKS only.

## Acceptance criteria

- [ ] `agent.tool.request` carries a valid EdDSA `signature` block with `alg`, `kid`, and unpadded base64url `sig`.
- [ ] The canonical payload is `call_id + "\n" + tool_name + "\n" + canonical_json(args)` with RFC 8785 canonicalization.
- [ ] A client SDK can verify the signature with the public key from `/.well-known/jwks.json`.
- [ ] `POST /api/v1/chats/{chat_id}/tool-output` is idempotent by `call_id`: success answers `204`, duplicate calls return `409`.
- [ ] A tool call that exceeds `timeout_seconds` auto-resolves with `is_error: true` and code `tool_timeout`.
- [ ] `timeout_seconds` defaults to 120 and is configurable per tool registration (max 600).
- [ ] `POST /api/v1/tools` creates a project-scoped client tool definition, unique per `(project_id, name)` and shared across all workspaces of the project, with the registry cached per project.
- [ ] A client tool is visible to an agent only when both in `agent_definition.external_tools_enabled` and registered in the same project.
- [ ] An agent without a client tool in `external_tools_enabled` never sees it; no derived restrictions strip client tools from subagents.
- [ ] `cron` is rejected as a client tool name, a legacy colliding registration is filtered at exposure and dispatch, and the native tool is gated by `tools_enabled` plus derived native permissions.
