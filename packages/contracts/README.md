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
  and upload ids are `upl_<ulid>`. The Go gateway registers the streaming
  paths `/api/v1/chat/completions` and `/api/v1/completions/native*` but the
  handlers are still stubs, so the streaming contract is not yet part of the
  spec.
- `events.json`: JSON Schema for native event envelope (§7.2.2 in
  docs/envai-aaas-progetto.md): `completion.started`, `orchestrator.plan`,
  `agent.delta`, `agent.tool_call`, `completion.done` with
  `usage`+`cost_cents`.

Generate clients with `openapi-generator` or `oapi-codegen` in both apps.
