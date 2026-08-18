# Contracts: shared OpenAPI + event types for Envai AaaS

- `openapi.yaml`: source is `docs/openapi.yaml`. It currently documents the
  control plane HTTP surface under `/api/v1`: the health probe (`GET /up`),
  the seven workspace and chat operations (`POST`/`GET /workspaces`,
  `GET`/`PUT /workspaces/{workspace_id}`,
  `POST`/`GET /workspaces/{workspace_id}/chats`,
  `GET /workspaces/{workspace_id}/chats/{chat_id}`) and the seven image and
  support operations (`POST /tests/images/generate`,
  `POST /images/generations`, `GET /images/generations/{record}`,
  `POST /images/uploads`, `GET /images/models`, `GET /artifacts/download`,
  `POST /webhooks/providers/{provider}`), plus the api key surface
  (`POST`/`GET /api-keys`, `DELETE /api-keys/{key_id}`) and the public JWKS
  endpoint (`GET /.well-known/jwks.json`) publishing every Ed25519 signing
  key, active and retired. The api key creation response shows the plaintext
  token `envai_sk_<ulid><jwt>` exactly once; api key metadata never contains
  the token after creation. A workspace owns the wiki, skills
  and `MEMORY.md` state and does not own a team; a chat has id `cht_<ulid>`,
  `workspace_id`, `user_id` (the owner) and a nullable `team_id` selected at
  chat creation. `chats.team_id` is a soft reference without a foreign key
  until the team task introduces `teams` and M2 performs no team existence
  validation. Responses follow Laravel JsonResource with a `{data: ...}`
  wrapper for single resources and collections, except the provider webhook
  endpoint which answers a bare `{status: ok}`. Access rules per surface:
  `/images/generations*`, `/images/uploads` and `/images/models` are hidden
  (404) outside the `local` and `testing` environments;
  `/tests/images/generate` is authorized only in `local`/`testing` and
  throttled to 10 requests per minute; `/artifacts/download` requires a valid
  signed URL; `/webhooks/providers/{provider}` is provider-verified through
  the optional signature headers. Generation request ids are `igr_<ulid>`
  and upload ids are `upl_<ulid>`. The Go gateway registers the Agent Team
  Protocol run endpoints under `/api/v1/runs*`: `POST /v1/runs`,
  `GET /v1/runs`, `GET /v1/runs/{run_id}`, `GET /v1/runs/{run_id}/events`,
  plus the `/input`, `/cancel`, `/close`, `/tool-output`, `/approval`,
  `/steer`, `/restore` and `/fork` control endpoints and
  `GET /v1/capabilities`. A run is a conversation, not a completion. The
  handlers are still stubs, so the streaming contract is not yet part of the
  spec.
- `events.json`: JSON Schema for the Agent Team Protocol event envelope
  (§4 in docs/agent-team-protocol.md): the envelope
  `{v, id, seq, ts, run_id, agent, type, data}` and the event families
  `run.*` (`run.started`, `run.closed`, `run.expired`, `run.failed`,
  `run.steered`, `run.turn.started`, `run.turn.completed`,
  `run.turn.cancelled`), `agent.*` (`agent.started`, `agent.plan`,
  `agent.text.delta`, `agent.text.done`, `agent.reasoning.delta`,
  `agent.reasoning.done`, `agent.delegated`, `agent.tool.start`,
  `agent.tool.delta`, `agent.tool.complete`, `agent.tool.request`,
  `agent.tool.result`, `agent.escalate`, `agent.escalation.result`,
  `agent.artifact`, `agent.context.compacting`, `agent.context.compacted`,
  `agent.done`, `agent.failed`), `approval.*` (`approval.request`,
  `approval.response`, `approval.expire`) and `ping`. The usage object
  carries `cost_cents` on the terminal events.

Generate clients with `openapi-generator` or `oapi-codegen` in both apps.
