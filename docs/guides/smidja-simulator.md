# Device-originated client inference simulator

This guide covers the local-only device-originated client inference simulator in Envai Teams.

> [!warning]
> This feature is a **local-only simulator** that produces synthetic responses with no real OpenAI or ChatGPT Plan tokens. Microservices, cross-repo integration (pending user review), staging, and production rollout or enabling are not verified, and this guide makes no claim of OpenAI account credentials, real device authentication, or product completion.
>
> This simulator is separate from the local-first APIs (`POST /api/v1/atp/v3/chats/{chat_id}/local-operations` and `GET /api/v1/atp/v3/chats/{chat_id}/local-delegations`), which do not require or enable `client-inference`. See [Local-first server operations](local-first-operations.md).

## How it works

Envai Teams keeps one orchestrator (`apps/execution-plane/internal/orchestrator`) and one chat turn lifecycle:

- **Dedicated exact-model turn route**: `POST /api/v1/atp/v3/chats/{chat_id}/messages-with-model` requires an explicit `model` field (`422 invalid_model` when omitted) under the `turn_model_override` capability. The plain legacy route `POST /api/v1/atp/v3/chats/{chat_id}/messages` remains intact with `model` optional.
- **Optional simulation WebSocket**: `GET /api/v1/atp/v3/chats/{chat_id}/client-inference` is disabled by default and returns `404 not_found` unless all three gateway fence variables (`SMIDJA_PLAN_SIMULATION_ENABLED=true`, `SMIDJA_PLAN_SIMULATION_PROJECT_ID`, and `SMIDJA_PLAN_SIMULATION_DEVICE_SHA256`) are configured. When configured, ATP v3 `GET /api/v1/atp/v3/capabilities` advertises `smidja_client_inference_simulation` only to the matching `SMIDJA_PLAN_SIMULATION_PROJECT_ID`.
- **Distinct live socket**: the `client-inference` WebSocket is separate from the ordinary `GET /api/v1/atp/v3/chats/{chat_id}/events` SSE stream. Turn lifecycle and output events still flow to observers over SSE, while inference requests and simulated responses flow over the bound WebSocket.
- **Explicit send**: a turn starts only when the client connects to `client-inference` and sends a JSON `begin` frame.

## Security fence, credential isolation, and ledger behavior

- **Project-scoped capability, not real auth**: `smidja_client_inference_simulation` is advertised only to `SMIDJA_PLAN_SIMULATION_PROJECT_ID` (an exact disposable canonical `prj_<26-char ULID>` project). Requests from any other project to `client-inference` are rejected with `403 forbidden` (`simulator project mismatch`).
- **Single separate device header**: `client-inference` requires `Authorization: Bearer envai_sk_...`, `X-Envai-Contract-Version: 3`, and a single separate `X-Envai-Simulator-Device` header whose value is an unpadded base64url-encoded 32-byte random secret (43 ASCII characters). The gateway hashes the ASCII base64url header value with SHA-256 and compares it in constant time against the comma-separated lowercase 64-character hex digests in `SMIDJA_PLAN_SIMULATION_DEVICE_SHA256`. Missing, duplicate, comma-joined, malformed, or mismatched `X-Envai-Simulator-Device` headers return `401 unauthenticated`.
- **TLS or loopback client testing only**: test only over TLS or local loopback using a non-browser client. `client-inference` rejects URL query credentials (`token`, `access_token`, `api_key`, `bearer`) with `401 unauthenticated` and rejects any browser `Origin` header with `403 forbidden`.
- **Secret handling**: never log the device secret, never expose it to a browser, and never pass a literal secret in inline command arguments. Keep it in a protected environment variable (such as `$ENVAI_SIMULATOR_DEVICE`) or an unlogged local file. The gateway hashes the header value before comparing it and never logs it, and the bundled edge proxy deletes `X-Envai-Simulator-Device` from its access logs without stripping it from the proxied request; any externally configured proxy in front of the edge MUST redact the same header from its own access logs. Neither a shared nor a personal project API key authorizes any OpenAI account.
- **Ledger behavior**:
  - Device inference frames over the bound WebSocket incur no provider credit holds and are not charged as provider inference in the billing ledger (`root_source: "chatgpt_plan"` requires `root_model` and skips `Billing.AdmissionCheck` and provider charges).
  - Other normal platform and project costs still apply as usual when enabled: `root_source: "project"` uses normal project billing (`Billing.AdmissionCheck` and standard provider accounting), foreground subagents without `config.smidja_plan_model` use the ordinary server-side provider and project billing, and normal tool or sandbox execution (such as Sprites) remains metered under normal project rules.
  - Foreground subagents configured with `config.smidja_plan_model` route their inference over the bound WebSocket with no charged device inference in the ledger.

## Local fixture setup and steps

Run the fixture setup yourself against a disposable test project using simulated providers only (do not run billable real-provider calls for simulation checks):

1. Generate a 32-byte unpadded base64url device secret into a shell variable without printing it to logs, and compute the lowercase hex SHA-256 digest of that ASCII base64url string:

   ```bash
   ENVAI_SIMULATOR_DEVICE="$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=')"
   export ENVAI_SIMULATOR_DEVICE
   SMIDJA_PLAN_SIMULATION_DEVICE_SHA256="$(printf '%s' "$ENVAI_SIMULATOR_DEVICE" | sha256sum | awk '{print $1}')"
   export SMIDJA_PLAN_SIMULATION_DEVICE_SHA256
   ```

2. Set `SMIDJA_PLAN_SIMULATION_ENABLED=true` and `SMIDJA_PLAN_SIMULATION_PROJECT_ID` to your exact disposable project ID (for example `prj_01ARZ3NDEKTSV4RRFFQ69G5FAV` as a placeholder; replace with your disposable project ID):

   ```bash
   export SMIDJA_PLAN_SIMULATION_ENABLED=true
   export SMIDJA_PLAN_SIMULATION_PROJECT_ID="<disposable-project-id>"
   ```

   > [!note]
   > `compose.yaml` does not declare `SMIDJA_PLAN_SIMULATION_ENABLED`, `SMIDJA_PLAN_SIMULATION_PROJECT_ID`, or `SMIDJA_PLAN_SIMULATION_DEVICE_SHA256` on `gateway` or `gateway-dev`. Exporting these variables in your host shell alone does **not** pass them into the container unless they are explicitly declared or injected (for example via `docker compose exec -e ...`, `podman compose exec -e ...`, or running the gateway process directly with those environment variables).

3. Confirm the gateway advertises `smidja_client_inference_simulation` on ATP v3 capabilities for the configured disposable project (and omits it for other projects):

   ```bash
   printf 'Authorization: Bearer %s\nX-Envai-Contract-Version: 3\n' "$ENVAI_API_KEY" |
     curl -fsS --header @- "$BASE_URL/api/v1/atp/v3/capabilities" |
     jq '.features'
   ```

4. For a simulated project-provider check without billable external inference, use a local simulated provider fixture with `POST /api/v1/atp/v3/chats/{chat_id}/messages-with-model` and an exact `model` from `GET /api/v1/models`.
5. For a simulated bound WebSocket turn, open the SSE stream `GET /api/v1/atp/v3/chats/{chat_id}/events` to observe ATP events, then connect a non-browser WebSocket client over TLS or loopback to `GET /api/v1/atp/v3/chats/{chat_id}/client-inference` with:
   - `Authorization: Bearer $ENVAI_API_KEY`
   - `X-Envai-Contract-Version: 3`
   - `X-Envai-Simulator-Device: $ENVAI_SIMULATOR_DEVICE` (single header, read from environment, never passed as a literal inline argument, and with no `Origin` header or URL query credentials)
6. Send the explicit `begin` frame to start the turn:

   ```json
   {
     "type": "begin",
     "mode": "simulation",
     "message": "Run a local simulation check.",
     "root_source": "chatgpt_plan",
     "root_model": "sim-local-model"
   }
   ```

7. Wait for `{"type":"accepted","turn_id":"cmpl_..."}`, then answer each `infer` frame with `delta` frames and a terminal `result` frame (`input_tokens`, `output_tokens`, `text` and/or validated `tool_calls`) or `error` frame. Keep the WebSocket open until the turn finishes; disconnecting cancels the active turn.

## Exclusions and warnings

Do not rely on the simulator for the following flows, which are intentionally excluded and fail closed with `client_inference_unavailable`:

- **External client tools**: client tools (`kind: "client"`) are omitted from tool offers and rejected during a bound live relay turn. Only safe native, knowledge, and code tools run.
- **Steer**: `POST /api/v1/atp/v3/chats/{chat_id}/steer` is rejected while a bound client-inference turn is active.
- **Queued and synthetic deliveries**: queued deliveries and synthetic wakeups are rejected while a bound client-inference turn is active.
- **Background and detached plan calls**: delegating a subagent with `config.smidja_plan_model` in background or detached mode is rejected because plan inference requires the bound live initiator.
- **Native file attachments**: native file attachments are not supported on the plan route.
- **Agents configured with `smidja_plan_model`**: starting an ordinary turn without a bound `client-inference` WebSocket fails when the orchestrator or a selected plan child requires `smidja_plan_model`.
