# Local-first server operations and delegation receipts

This guide covers the local-first execution extensions under Agent Team Protocol v3 (`X-Envai-Contract-Version: 3` with `X-Envai-Extensions: native-tasks-v1`).

> [!note]
> `POST /api/v1/atp/v3/chats/{chat_id}/local-operations`, `GET /api/v1/atp/v3/chats/{chat_id}/local-delegations` (bound WebSocket), `X-Envai-Turn-Proof` binding on `POST /api/v1/atp/v3/chats/{chat_id}/tool-output`, and the `local_first_operations` and `local_first_delegations` capability flags are implemented in the Go execution plane (`apps/execution-plane/internal/gateway/local_operations.go`, `internal/gateway/local_delegations.go`, `internal/gateway/handlers.go`, `internal/chat/local_operation.go`, `internal/chat/local_delegation.go`, `internal/orchestrator/local_operation.go`, `internal/orchestrator/local_delegation.go`). Nothing in this guide claims staging rollout, production activation, eligibility, or real OAuth credentials.

## How local-first operations differ from the simulator

- **Original simulator remains disabled**: `GET /api/v1/atp/v3/chats/{chat_id}/client-inference` is a separate local-only WebSocket simulator gated by `SMIDJA_PLAN_SIMULATION_*` and disabled by default (`404 not_found`). Enabling or calling `local_first_operations` or `local_first_delegations` does not enable or require the `client-inference` WebSocket simulator. See [Smidja client inference simulator](smidja-simulator.md).
- **Local PC produces provider requests, not tokens**: a local-first client runs inference on the user's machine and produces its own provider requests. Envai Teams never receives, stores, or brokers OpenAI or ChatGPT Plan OAuth tokens or subscription credentials.
- **Private local-first by default**: local-first operations and receipt-only delegations do not send streamed tokens, local execution results, or private local context to Teams. A delegation that explicitly shares its final reply sends only that reply; do not include private material in shared replies.
- **Receipts and events, not a command queue**: ATP v3 SSE events (`GET /api/v1/atp/v3/chats/{chat_id}/events`) and the `GET /api/v1/atp/v3/chats/{chat_id}/local-delegations` WebSocket expose projected observability, content-free receipts and explicitly shared final replies, never a server-to-client command queue or remote execution bus.

## Capability negotiation

Send both headers on capability checks and local-first requests:

- `X-Envai-Contract-Version: 3`
- `X-Envai-Extensions: native-tasks-v1`

When both headers are present on `GET /api/v1/atp/v3/capabilities`, the `features` array includes both `local_first_operations` and `local_first_delegations`. Requests to `/local-operations` or `/local-delegations` without `native-tasks-v1` fail with `422 native_tasks_required`.

## Calling `POST /api/v1/atp/v3/chats/{chat_id}/local-operations`

A local client that already holds the conversation invokes one whitelisted operation per request.

### Request shape

Send a strict JSON object (no unknown top-level fields, no duplicate keys, bounded by the 80 KiB request body limit and 64 KiB `arguments` limit) with a single required `X-Envai-Turn-Proof` header (`32` to `128` characters from `[A-Za-z0-9_-]`):

- `X-Envai-Turn-Proof` (required header): single per-turn secret verified before body decoding or team precheck. Missing, duplicate, or malformed headers fail closed with `401 invalid_turn_proof`. On accepted turns (`202 Accepted`), the gateway hashes the proof with SHA-256 without logging or returning it and binds the digest (`turnProofHash`, `turnProofBound = true`) to the active turn so any resulting `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` call must present the matching header (`409 local_delegation_unavailable` on mismatch). The bundled edge proxy likewise deletes `X-Envai-Turn-Proof` from its access logs, on success and failure alike, without stripping it from the proxied request, so the gateway still receives it unchanged; any externally configured proxy in front of the edge MUST redact the same header from its own access logs and MUST NOT log the proof value.
- `tool` and `arguments` (required): one whitelisted tool name and its strict JSON arguments object.
- `expected_source` (`"client"` or `"project"`) and `expected_model` (required on `delegate_task`, rejected on direct native tools): the server verifies that the bound team member's per-agent catalog entry matches both values and fails closed on mismatch with `409 local_operation_conflict`.
- `member` (optional): team member name on direct native tools so permission checks gate against that member's derived permissions (`(*turnState).derivePermissions` delegating to `subagent.DeriveSubagentPermission`) rather than only the root orchestrator's permissions. When supplied on `delegate_task`, `member` must match `arguments.subagent_type` (`422 invalid_local_operation` otherwise).

### Allowed operations and security fence

Only read-only knowledge/utility tools and foreground delegation are allowed:

- **Wiki and knowledge reads**: `wiki_ls`, `wiki_read` (`page`), `wiki_list_categories`, `wiki_get_category_index` (`category_id`, optional `type`, `from`, `to`, `all`, `catalog_revision`), `wiki_search_artifacts` (`query`, `cursor`), `wiki_read_artifact` (`artifact_id`), and `list` restricted to `/wiki` or a directory under `/wiki`.
- **Utility and search tools**: `calculator` (`expression`) and `exa_search` (restricted to a single `query` argument; billable).
- **Foreground delegation**: `delegate_task` with `prompt`, `subagent_type`, optional `description`, and `background` false/omitted, `task_id` empty/omitted, and `scheduling` empty/omitted.

Raw shell or code execution (`execute`), raw file reads and writes, URL fetching (`exa_contents`), background or scheduled delegation, task updates, and writes of any kind are rejected with `422 invalid_local_operation` before any turn is created. Unknown member names fail with `422 unknown_agent`, and source or model expectation mismatches fail with `409 local_operation_conflict`.

### Responses by per-agent catalog entry

Each team member is configured per agent (`config.smidja_plan_model` for client-executed subagents versus `model` for project-executed subagents):

- **Direct native tool or project subagent (`202 Accepted`)**: returns `{"status": "accepted", "turn_id": "cmpl_..."}` and runs a deterministic, rootless turn (`executeLocalOperationTurn`) with no root model resolution, root provider call, root credit hold, chat title call, or compaction call. Observe `agent.tool.start`, `agent.tool.complete`, `agent.text.done`, and terminal events on `GET /api/v1/atp/v3/chats/{chat_id}/events`. Project subagents run fresh with the exact `prompt` and configured `model` through normal project billing.
- **Client subagent (`200 OK`)**: when `delegate_task` targets a member with `config.smidja_plan_model`, the server never runs inference, creates no turn or transcript, and returns a content-free descriptor:

```json
{
  "status": "client_assignment",
  "agent": "localist",
  "model": "gpt-local"
}
```

A malformed `config.smidja_plan_model` fails closed with `422 client_inference_unavailable`. Retries on `POST .../local-operations` are not idempotent (`Idempotency-Key` is not supported on this endpoint).

## `GET /api/v1/atp/v3/chats/{chat_id}/local-delegations`

When a project-hosted parent agent delegates in the foreground to a client-executed child (`config.smidja_plan_model`), the local client opens a bound inbound WebSocket (`101 Switching Protocols`) with `Authorization: Bearer <project-api-key>`, `X-Envai-Contract-Version: 3`, and `X-Envai-Extensions: native-tasks-v1`. Browser `Origin` headers are rejected (`403`) and URL query credentials are rejected (`401`).

### WebSocket frame flow and bounds

1. **Client `begin` frame** (within 30 seconds, max frame 1 MiB, strict JSON with no unknown or case-folded duplicate keys):

   ```json
   {
     "type": "begin",
     "message": "...",
     "model": "<optional exact root model>",
     "turn_proof": "<optional 32..128 char secret from [A-Za-z0-9_-]>",
     "share_final_result": false,
     "members": [
       {"agent": "<exact subagent member name>", "model": "<exact config.smidja_plan_model>"}
     ]
   }
   ```

   `message` is bounded to 128 KiB, and `members` accepts 1 to 16 unique subagents of the bound team whose configured `config.smidja_plan_model` matches `members[].model` exactly. Unknown members, project-hosted members, duplicates, or malformed configurations fail with an `error` frame (`invalid_request`).
2. **Server `accepted` and `assign` frames**: after billing and turn admission succeed, the server sends `{"type": "accepted", "turn_id": "cmpl_..."}`. When the project parent delegates in the foreground to a declared client member, the server reauthorizes the key and chat target and sends `{"type": "assign", "id": "ld_<opaque>", "agent": "...", "model": "...", "task": "<delegate prompt>"}` (max 16 concurrent pending assignments, task bounded to 60000 bytes, 5-minute assignment timeout).
3. **Client `done` receipt or final result**: the connector always sends `{"type": "done", "id": "...", "status": "completed"}` or `"failed"`. By default this is a content-free receipt. If the initiating connector set `share_final_result: true` together with a valid `turn_proof`, a successful receipt must include non-blank `result` text (up to 60,000 UTF-8 bytes). The requesting project orchestrator receives this as an ordinary tool result, which may be part of subsequent provider context and chat history. Failed results and receipt-only turns must omit `result`. Streamed tokens, reasoning, tool calls, and usage are not shared by this protocol; duplicate, mismatched, or revoked acknowledgements fail with an `error` frame (`invalid_assignment`).
4. **WebSocket error codes**: server-to-client `error` frames report `invalid_request`, `invalid_assignment`, `model_unavailable`, `turn_in_progress`, `billing_denied`, `billing_unavailable`, `unauthorized`, `session_unavailable`, or `cancelled`.
5. **Foreground-only bound turns**: both `local-delegations` and `local-operations` turns forbid all background and detached delegation (`foregroundOnlyBoundTurn` rejects `run_in_background`, `startDetachedDelegate`, and `task_id` wake). Active `local-delegations` turns also reject `SteerTurn`, remote `Deliver`, and `DeliverSynthetic` with `ErrLocalDelegationUnavailable`. Ordinary turns are unaffected.

### `turn_proof` and `X-Envai-Turn-Proof` binding for `tool-output`

- On `POST /api/v1/atp/v3/chats/{chat_id}/local-operations`, a single `X-Envai-Turn-Proof` header (`32` to `128` characters from `[A-Za-z0-9_-]`) is required on the initial request (`401 invalid_turn_proof` otherwise).
- On `GET /api/v1/atp/v3/chats/{chat_id}/local-delegations`, `turn_proof` on the `begin` frame is optional (`32` to `128` characters from `[A-Za-z0-9_-]`).
- When present, the server hashes the proof with SHA-256 (`sha256.Sum256`) without logging or returning it, and binds the digest (`turnProofHash`, `turnProofBound`) to the active turn.
- During any active bound turn (`turnLocalDelegation` or `turnLocalOperation`), `POST /api/v1/atp/v3/chats/{chat_id}/tool-output` requires a single `X-Envai-Turn-Proof` header matching the bound secret (verified in constant time by `turnProofAuthorized` against `turnProofHash`).
- If `turn_proof` was omitted on `begin`, or if `X-Envai-Turn-Proof` is missing, oversized (>128 bytes), mismatched, or revoked (because the initiating WebSocket closed or the turn ended), `tool-output` fails closed with `409 Conflict` (`local_delegation_unavailable`). Ordinary turns do not require `X-Envai-Turn-Proof`.

## Bounded state model for proof, disconnect, and task lifetime

The Go execution plane enforces a bounded, per-turn state model verified by `local_delegation_test.go`, `local_operation_test.go`, and `test_contract_negotiation.py`:

| State / Transition | Code symbols | Runtime behavior |
| --- | --- | --- |
| Bound turn admission | `localOperationsChat`, `StartLocalOperationTurn`, `StartTurnWithLocalDelegation` | Sets `turnLocalOperation` or `turnLocalDelegation`, `turnProofHash`, and `turnProofBound` for the active `currentTurnID`; cleared when the turn finishes (`terminalDone`). |
| Proof authorization | `clientToolCallAuthorizedLocked`, `turnProofAuthorized` | Active broker (`c.broker`) requires `turnProofBound` and constant-time SHA-256 match when `turnLocalDelegation \|\| turnLocalOperation`; detached `taskRecord` checks `task.turnProofRequired`, `task.turnProofBound`, `task.turnProofHash`; ordinary turns (`required == false`) stay unaffected. |
| WebSocket disconnect / revocation | `RevokeLocalDelegationTurnProof`, `clearTaskProofsLocked`, `localDelegationBroker` | Closing the `local-delegations` WebSocket revokes `turnProofBound` / `turnProofHash` for `currentTurnID` and its `taskRecord` entries, wakes pending `Assign` calls with `errLocalDelegationUnavailable`, and rejects late `done` frames (`routeDone`) without cancelling the SSE turn stream. |
| Background and detached fence | `foregroundOnlyBoundTurn`, `foregroundOnlyDelegationResult` | When `LocalDelegation != nil \|\| LocalOperation != nil`, all `run_in_background`, `startDetachedDelegate`, and `task_id` wake attempts fail with `client_inference_unavailable`; ordinary turns keep full background and detached support. |

### Reproduction commands

```bash
cd apps/execution-plane && go test -race -count=1 ./internal/gateway ./internal/chat ./internal/orchestrator
python3 -m unittest discover -s .github/scripts/tests -p test_contract_negotiation.py -v
```

Targeted conformance tests covering this model include `TestLocalOperationsRequireTurnProofHeader`, `TestLocalDelegationBrokerDeterministicModel`, `TestLocalDelegationGatewayToolOutputRequiresBoundTurnProof`, `TestLocalDelegationGatewayDisconnectClearsTurnProofWithoutLosingSSE` (`internal/gateway`), `TestClientToolCallAuthorizedLockedOwners`, `TestRevokeLocalDelegationTurnProofClearsAuthorizationUntilTurnEnd`, `TestTurnProofAuthorizedExhaustive` (`internal/chat`), and `TestLocalDelegationBackgroundDenied`, `TestBoundTurnTaskIDWakeDenied` (`internal/orchestrator`).

## Client-owned shell and signed reviewer reads

Client-owned shell access is never granted to the server. When a server-side reviewer or project subagent needs to inspect an approved local file or git diff, it invokes an explicit `kind: "client"` tool signed by the gateway (`EdDSA`, verifiable against `/.well-known/jwks.json`). The local client enforces its own allowlist and user approval, runs the local read or diff, and submits only the approved output (with `X-Envai-Turn-Proof` when bound to a `local-delegations` turn) to `POST /api/v1/atp/v3/chats/{chat_id}/tool-output`. See [Client tools](client-tools.md).
