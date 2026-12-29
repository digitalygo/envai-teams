# Client tools

Client tools let an orchestrator or subagent delegate a function call to your own application instead of running it on the Envai server. When an agent invokes a client tool, the execution plane signs the request with Ed25519 (`EdDSA`), emits `agent.tool.request` on the chat event stream, and pauses only that agent branch until your client verifies the signature, executes the function locally, and submits the result to `POST /api/v1/atp/v3/chats/{chat_id}/tool-output`.

This guide works identically whether you use an Envai-hosted deployment ([Hosted quickstart](../getting-started/hosted.md)) or operate your own stack ([Self-hosted overview](../getting-started/self-hosted.md)). Before running the examples below, export `BASE_URL` (your service origin without `/api/v1`) and `ENVAI_API_KEY` (`envai_sk_<ulid><jwt>`), and complete [First agent team](../getting-started/first-agent-team.md) so you are familiar with creating agents, teams, workspaces, and chats.

```bash
set -o pipefail
```

## How client tools work

Client tool integration has four stages:

1. Register a tool definition once on your project with `POST /api/v1/tools` (human session requests include `X-Envai-Project-Id: prj_<ulid>`; project API keys derive the project from the token). The registry is project-scoped (`project_tools`) and shared across every workspace in that project.
2. Authorize the tool on each agent definition that should see it by adding `{ "name": "<tool_name>" }` to `external_tools_enabled` via `POST /api/v1/agents` or `PUT /api/v1/agents/{agent_id}`.
3. Watch `GET /api/v1/atp/v3/chats/{chat_id}/events` for `agent.tool.request` events (`kind: "client"`), fetch the public signing keys from `GET /.well-known/jwks.json`, and verify the `EdDSA` signature over the RFC 8785 canonical payload before executing any local code.
4. Send the serialized output to `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` before `timeout_seconds` elapses. The gateway responds with `204 No Content`, emits `agent.tool.result` on the stream, and resumes the waiting agent branch.

Client tools never emit `agent.tool.start`, `agent.tool.delta`, or `agent.tool.complete`. Because execution happens outside the platform, `agent.tool.request` and `agent.tool.result` form the entire event lifecycle.

## 1. Register a project-scoped client tool

Register `lookup_order` on the control plane with `POST /api/v1/tools`:

```bash
jq -n '{
  name: "lookup_order",
  kind: "client",
  description: "Look up an order total and status by order ID.",
  parameters: {
    type: "object",
    properties: {
      order_id: {
        type: "string",
        description: "Order identifier, for example ord_1042."
      }
    },
    required: ["order_id"]
  },
  timeout_seconds: 120
}' \
| curl --fail-with-body --silent --show-error \
  -X POST "$BASE_URL/api/v1/tools" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  --data-binary @- \
| jq .
```

A successful registration returns `201 Created`. All identifiers in the examples on this page are synthetic:

```json
{
  "data": {
    "id": "twl_01j5abcdefghjkmnpqrstvwxyz",
    "name": "lookup_order",
    "kind": "client",
    "description": "Look up an order total and status by order ID.",
    "parameters": {
      "type": "object",
      "properties": {
        "order_id": {
          "type": "string",
          "description": "Order identifier, for example ord_1042."
        }
      },
      "required": ["order_id"]
    },
    "timeout_seconds": 120,
    "created_at": "2026-10-15T12:00:00.000000Z",
    "updated_at": "2026-10-15T12:00:00.000000Z"
  }
}
```

### Registration validation rules

The control plane enforces these rules on `POST /api/v1/tools`:

- `name` is required, must match `^[a-z][a-z0-9_]{0,254}$` (1 to 255 characters), and must be unique among the tools registered in the project. Different projects can register the same tool name independently.
- Reserved platform tool names are rejected with `422 validation_error`: `read`, `list`, `stat`, `write`, `execute`, `wiki_read`, `wiki_ls`, `wiki_write`, `skill_read`, `skill_list`, `skill_write`, `exa_search`, `exa_contents`, `calculator`, `convert_units`, `set_chat_title`, and `delegate_task`. In particular, `set_chat_title` is a reserved built-in server tool offered only to the orchestrator when its `permissions.set_chat_title` is omitted or `true`, and is never treated as a client tool.
- `kind` is optional and must be `"client"` when supplied.
- `description` is optional (`nullable` string, up to 65,535 characters) and is passed to the model as the tool description.
- `parameters` is required and must be a JSON Schema object whose top-level `type` is `"object"`.
- `timeout_seconds` is optional, must be an integer between `1` and `600`, and defaults to `120`.
- `project_id`, `created_by_user_id`, `workspace_id`, and `user_id` are prohibited in the request body (`422 validation_error`).

### Manage existing client tools

Use the `/api/v1/tools` endpoints to inspect, update, or remove your project's registered tools:

- `GET /api/v1/tools` lists all client tools registered in the project, ordered by `name`.
- `GET /api/v1/tools/{name}` fetches a single tool by its `name` (`404 not_found` if it does not exist or belongs to another project).
- `PUT /api/v1/tools/{name}` updates `description`, `parameters`, or `timeout_seconds`. Sending `name`, `kind`, `project_id`, `created_by_user_id`, `workspace_id`, or `user_id` in the `PUT` body is prohibited (`422 validation_error`).
- `DELETE /api/v1/tools/{name}` deletes the registration and returns `204 No Content`.

> [!note]
> At runtime, the Go execution plane reads active `project_tools` rows (`deleted_at IS NULL`) from PostgreSQL and caches them per project for 60 seconds. Creating, updating, or deleting a tool via `/api/v1/tools` can take up to 60 seconds to affect newly started turns.

## 2. Authorize the tool on an agent definition

Registering a tool on your project does not automatically expose it to every agent. An agent sees a client tool during a turn only when:

1. The agent definition's `external_tools_enabled` array includes `{ "name": "<tool_name>" }`.
2. The owning project has registered `<tool_name>` in `/api/v1/tools`.

Both `tools_enabled` (built-in server tools) and `external_tools_enabled` (client tools) are arrays of objects where each item carries a required `name` string (`[{ "name": "lookup_order" }]`), not flat arrays of strings.

To enable `lookup_order` on an existing agent definition (`$ORCHESTRATOR_ID` or `$SUBAGENT_ID`), update `external_tools_enabled` with `PUT /api/v1/agents/{agent_id}`:

```bash
jq -n '{
  external_tools_enabled: [
    { name: "lookup_order" }
  ]
}' \
| curl --fail-with-body --silent --show-error \
  -X PUT "$BASE_URL/api/v1/agents/$SUBAGENT_ID" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  --data-binary @- \
| jq '.data.external_tools_enabled'
```

### Permission model for orchestrators and subagents

- `external_tools_enabled` is the sole authorization mechanism for client tools. Derived permission restrictions apply only to built-in capabilities (`read`, `write`, `execute`, `wiki_write`, `skill_write`), never to client tools.
- If a `subagent` definition lists `{ "name": "lookup_order" }` in `external_tools_enabled`, that subagent can call `lookup_order` when delegated a task, even if the parent orchestrator does not list `lookup_order` in its own `external_tools_enabled`.
- Conversely, if you do not want a subagent to call a client tool, omit that tool from the subagent's `external_tools_enabled`.
- If `external_tools_enabled` contains a tool name that is not registered in `/api/v1/tools` for the project, the gateway logs a warning and omits the tool from the model prompt without failing the turn.

## 3. Verify `agent.tool.request` signatures

When an agent calls `lookup_order` during an ATP v3 turn, the SSE stream (`GET /api/v1/atp/v3/chats/{chat_id}/events` with `X-Envai-Contract-Version: 3`) emits an `agent.tool.request` event:

```json
{
  "v": 3,
  "id": "evt_01j5abcdefghjkmnpqrstvwxyq",
  "seq": 23,
  "ts": "2026-10-15T12:05:00Z",
  "chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyc",
  "agent": {
    "instance_id": "ag_01j5abcdefghjkmnpqrstvwxye",
    "name": "starter-writer",
    "role": "writer",
    "parent_id": "ag_01j5abcdefghjkmnpqrstvwxyd"
  },
  "type": "agent.tool.request",
  "data": {
    "call_id": "tc_01j5abcdefghjkmnpqrstvwxyz",
    "tool_name": "lookup_order",
    "kind": "client",
    "args": {
      "order_id": "ord_1042"
    },
    "signature": {
      "alg": "EdDSA",
      "kid": "sig_01j5abcdefghjkmnpqrstvwxyz",
      "sig": "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8gISIjJCUmJygpKissLS4vMDEyMzQ1Njc4OTo7PD0-Pw"
    }
  }
}
```

The `sig` value above is an inert synthetic string with a valid 64-byte unpadded base64url length. It is not a cryptographic test vector and does not verify against any live JWKS key.

### Canonical signing input and JWKS verification

Every `agent.tool.request` is signed by the execution plane using the active platform Ed25519 signing key (`kid` `sig_<ulid>`), from the same key family published at `GET /.well-known/jwks.json`. No shared secret or private key is ever distributed to clients.

Before executing the requested tool locally, your client must perform these verification steps:

1. Fetch `GET $BASE_URL/.well-known/jwks.json` (served at the root origin outside `/api/v1`, without authentication) and cache the key set. If `data.signature.kid` is not in your cached key set, refresh the JWKS document once to pick up a newly rotated key.
2. Select the JWK whose `kid` matches `data.signature.kid` and confirm `kty == "OKP"`, `crv == "Ed25519"`, and `alg == "EdDSA"`.
3. Canonicalize `data.args` with a tested RFC 8785 (JSON Canonicalization Scheme) library for your client language rather than hand-written rules.
4. Construct the exact UTF-8 signing payload by joining `data.call_id`, `data.tool_name`, and `canonical_json(data.args)` with a single newline (`\n`, `0x0A`) between each component and no trailing newline:

   ```text
   <call_id>\n<tool_name>\n<rfc8785_canonical_json_of_args>
   ```

   For the event above, the exact UTF-8 byte sequence is:

   ```text
   tc_01j5abcdefghjkmnpqrstvwxyz
   lookup_order
   {"order_id":"ord_1042"}
   ```

5. Decode `data.signature.sig` from unpadded base64url (64 bytes) and verify the Ed25519 signature over the UTF-8 signing payload using the public key `x` from the matched JWK.
6. If `data.signature.alg` is not `"EdDSA"`, `kid` is absent from `/.well-known/jwks.json`, or Ed25519 verification fails, reject the request immediately and do not execute the local function.

> [!warning]
> Never use plain `JSON.stringify(args)` or an uncanonicalized JSON encoder to build the signing input when `args` can contain multiple keys, nested objects, or floating-point numbers. Key-order or number-formatting differences alter the signed byte sequence and cause valid signatures to fail verification. Use a tested RFC 8785 (JCS) library in your client language.

### Scoped signature verification (`signature.scoped`)

When `GET /api/v1/atp/v3/capabilities` advertises `client_tool_scope_signature_v1` in `features`, new signing-enabled foreground ATP v3 `agent.tool.request` events (including privacy-protected `anonymize: true` turns) preserve the legacy `signature` (`{ alg, kid, sig }`) and add an optional nested `signature.scoped` object:

```json
"signature": {
  "alg": "EdDSA",
  "kid": "sig_01j5abcdefghjkmnpqrstvwxyz",
  "sig": "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8gISIjJCUmJygpKissLS4vMDEyMzQ1Njc4OTo7PD0-Pw",
  "scoped": {
    "version": 1,
    "kid": "sig_01j5abcdefghjkmnpqrstvwxyz",
    "sig": "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8gISIjJCUmJygpKissLS4vMDEyMzQ1Njc4OTo7PD0-Pw"
  }
}
```

The scoped preimage binds the call to the authoritative envelope `chat_id` and `turn_id` with no trailing newline:

```text
envai-teams:client-tool:scope:v1\n<chat_id>\n<turn_id>\n<call_id>\n<tool_name>\n<rfc8785_canonical_json_of_args>
```

Strict recipients requiring scoped proof must:

1. Require `signature.scoped` to be present and validate `signature.scoped.version === 1`.
2. Verify `signature.scoped.sig` over the scoped preimage using the Ed25519 public key for `signature.scoped.kid` from `/.well-known/jwks.json`.
3. Match both the authoritative envelope `chat_id` and `turn_id` against the expected local chat and turn context before resolving or executing the tool.
4. Reject the request immediately without executing or falling back to the legacy `signature` if `signature.scoped` is missing, malformed, or fails verification.

Verification errors and logs must never expose raw `args` or signing keys. Detached task wrappers (`task.event` wrapping `agent.tool.request`, where envelope `turn_id` is `null`), historical events, and frozen ATP v2 events do not carry `signature.scoped` and continue to use legacy signature behavior. Consumers that only read additive fields continue to verify `signature` unchanged; this guide describes the additive ATP v3 design and does not claim that SDK verifiers are released across all repositories.

### Run local code safely

A valid legacy signature proves the request came from the execution plane, while `signature.scoped` additionally binds the request to `chat_id` and `turn_id`. Neither signature covers `seq` or replay state, so before running local side effects, your client should:

- Keep an exact local allowlist of tool names and validate `args` against your own schema for each tool.
- Associate the event with the authenticated chat and a pending call you expect.
- Deduplicate `call_id` across SSE replays and reconnects before any side effect.
- Persist your own receipt or output for each executed `call_id`, and reuse it instead of rerunning a non-idempotent action after a reconnect, even though the signature is still valid.

### Protected contract pagination

For the registered read-only `list_contracts` and `list_company_documents` client tools, Teams supports protected pagination when both `limit` and `offset` explicitly declare the recognized integer/lexical AMOUNT-placeholder schema. In an anonymized turn, Teams still analyzes each numeric operand and permits a rewritten operand only when it is a single exact AMOUNT placeholder whose scoped dictionary value matches the canonical integer. The bounds remain 1–50 for limit and 0–999999 for offset. Both the signed request and protected model history retain the placeholder, not the rewritten raw number. The recipient must verify the request, resolve the placeholder in the authenticated chat and turn scope, and validate the integer and bounds before reading. Other arguments and results remain subject to normal privacy protection; older or unmatched schemas retain the existing fail-closed numeric behavior.

The same exact-schema rule applies to financial statement year and pagination, chart version and decimal values, and the expanded registered read-only company counterparty, counterparty history and movement pagination schemas. Their recognized lexical alternatives permit only the validated category and canonical value within each field's bounds. Expanded pagination permits AMOUNT or AGE, but only where the actual registered schema declares both categories; fiscal-year categories remain unchanged. A chart protocol version may be AMOUNT or AGE only if the exact scoped dictionary value is `1`, and the offered schema declares that category. Integer-only legacy registrations do not gain this live lexical projection; their rewritten operands still fail closed. Current calls and historical calls have separate scope-bound provenance, and only current signed requests can execute.

In later anonymized turns, a completed and correlated historical client call may need to protect a previously unchanged numeric value if the chat dictionary has since learned that value. For the audited read-only BudgetMind list, counterparty and document-context schemas, financial statement selectors and paging, and chart presentation schemas, Teams checks the current project registry's exact declared field/union shape and the narrower semantic bounds. Only the matching numerical fields can become one exact verified placeholder of the field's declared category; chart values remain fully analyzed. Text, identifiers, paths, unknown fields, unknown schemas, missing registry proof and mutation tools retain normal privacy protection. This projection affects model history only and never executes the historical call again or authorizes a live tool invocation; the current signed tool request must still satisfy its registered schema and normal privacy rules. A later dictionary may classify the same previously accepted canonical number under another PII category. For a server-owned, fully correlated closed historical pair, Teams retains that exact authoritative token only if its scoped original matches the bounded canonical numeric field; no raw value is sent. A current call becomes closed evidence after a real accepted signed foreground broker response (including a client error), not a timeout, local rejection, or pending request. Live category and schema checks are unchanged.

## 4. Submit the tool output

After verifying the signature and running your local function, send the result to `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` with `X-Envai-Contract-Version: 3`.

The `output` field must be a non-empty string (at most 131,072 bytes / 128 KiB), typically a JSON-encoded string representing the return value:

```bash
CALL_ID="tc_01j5abcdefghjkmnpqrstvwxyz"
TOOL_OUTPUT_JSON="$(jq -cn '{ order_id: "ord_1042", status: "shipped", total_cents: 4900 }')"

jq -n \
  --arg call_id "$CALL_ID" \
  --arg output "$TOOL_OUTPUT_JSON" \
  '{
    call_id: $call_id,
    output: $output,
    is_error: false
  }' \
| curl --fail-with-body --silent --show-error -i \
  -X POST "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/tool-output" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  --data-binary @-
```

When the local tool fails (for example, an upstream database or API inside your environment returns an error), still resolve the tool call so the agent does not wait for the timeout. Set `is_error` to `true` and pass a serialized error object in `output`:

```bash
CALL_ID="tc_01j5abcdefghjkmnpqrstvwxyz"
TOOL_ERROR_JSON="$(jq -cn '{ code: "order_not_found", message: "Order ord_1042 was not found." }')"

jq -n \
  --arg call_id "$CALL_ID" \
  --arg output "$TOOL_ERROR_JSON" \
  '{
    call_id: $call_id,
    output: $output,
    is_error: true
  }' \
| curl --fail-with-body --silent --show-error -i \
  -X POST "$BASE_URL/api/v1/atp/v3/chats/$CHAT_ID/tool-output" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
  -H "Content-Type: application/json" \
  -H "X-Envai-Contract-Version: 3" \
  --data-binary @-
```

A successful resolution returns `HTTP/1.1 204 No Content` with `X-Envai-Contract-Version: 3` and emits `agent.tool.result` on the chat event stream:

```json
{
  "v": 3,
  "id": "evt_01j5abcdefghjkmnpqrstvwxyr",
  "seq": 24,
  "ts": "2026-10-15T12:05:05Z",
  "chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyc",
  "agent": {
    "instance_id": "ag_01j5abcdefghjkmnpqrstvwxye",
    "name": "starter-writer",
    "role": "writer",
    "parent_id": "ag_01j5abcdefghjkmnpqrstvwxyd"
  },
  "type": "agent.tool.result",
  "data": {
    "call_id": "tc_01j5abcdefghjkmnpqrstvwxyz",
    "output": "{\"order_id\":\"ord_1042\",\"status\":\"shipped\",\"total_cents\":4900}",
    "is_error": false
  }
}
```

## Timeouts and single-use resolution semantics

### Bounded per-tool pause

When the gateway prepares a client tool call, it starts a timer for the tool's configured `timeout_seconds` (default `120` seconds, maximum `600` seconds). Only the agent branch that called the tool pauses; sibling subagents running in parallel continue streaming.

If `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` does not arrive before the deadline, the gateway automatically resolves the call by emitting `agent.tool.result` with `is_error: true` and a serialized `tool_timeout` error in `output`:

```json
{
  "call_id": "tc_01j5abcdefghjkmnpqrstvwxyz",
  "output": "{\"code\":\"tool_timeout\",\"message\":\"Client tool output was not received before the deadline\"}",
  "is_error": true
}
```

### At-most-once resolution per `call_id`

`POST /api/v1/atp/v3/chats/{chat_id}/tool-output` resolves a `call_id` at most once and is **not** transparently retry-safe:

| Condition | HTTP status | Error response |
| --- | --- | --- |
| First valid submission while the tool call is pending | `204 No Content` | Empty body; `agent.tool.result` is emitted on the SSE stream. |
| Second submission for the same `call_id` while the turn is still active | `409 Conflict` | `{"error":{"type":"conflict","code":"tool_already_resolved","message":"tool call already resolved"}}` |
| Submission arriving after `timeout_seconds` elapsed, while the turn is still active | `409 Conflict` | `{"error":{"type":"conflict","code":"tool_timed_out","message":"tool call timed out"}}` |
| Submission after the turn has already reached `turn.completed`, `turn.cancelled`, or `turn.failed` | `404 Not Found` | `{"error":{"type":"not_found","message":"tool call not found"}}` |
| Unknown `call_id`, cross-chat `call_id`, or chat owned by another user | `404 Not Found` | `{"error":{"type":"not_found","message":"tool call not found"}}` or `{"error":{"type":"not_found","message":"chat not found"}}` |
| Empty `call_id`, `call_id` longer than 64 bytes, empty `output`, or `output` larger than 131,072 bytes | `422 Unprocessable Entity` | `{"error":{"type":"validation_error","message":"..."}}` |
| Missing `X-Envai-Contract-Version: 3` or calling legacy `/api/v1/chats/{chat_id}/tool-output` | `426 Upgrade Required` | `{"error":{"type":"compatibility_error","code":"contract_upgrade_required","message":"use contract version 3 and the /api/v1/atp/v3 route namespace"}}` |

Because the in-memory broker and its per-call tombstones live only for the active turn, a retry after an ambiguous network drop can receive `409 tool_already_resolved` (if the first request succeeded while the turn is still running) or `404 not_found` (if the turn already finished). Check the chat event stream for `agent.tool.result` with matching `call_id` to confirm whether the gateway recorded your output.

## Operator note for self-hosted deployments

If an agent invokes an authorized client tool on a self-hosted stack where the execution plane does not have a valid `EXECUTION_SIGNING_KEK` or wrapped signing key envelope (`php artisan envai:rewrap-signing-keys`), the gateway fails closed for that tool call rather than emitting an unsigned `agent.tool.request`. Self-hosting operators can configure signing key wrapping in [Deployment](../self-hosting/deployment.md) and [Configuration reference](../reference/configuration.md).

## Related documentation

- [Agents and teams](../concepts/agents-and-teams.md) for agent modes, `tools_enabled`, and `external_tools_enabled`.
- [Authentication reference](../reference/authentication.md) for `/.well-known/jwks.json` and key rotation.
- [Errors reference](../reference/errors.md) for HTTP and stream error handling.
- [Agent Team Protocol specification](../agent-team-protocol.md) for the formal client tool protocol definition.
