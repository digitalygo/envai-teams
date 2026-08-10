# contracts — shared OpenAPI + event types for Envai AaaS

- `openapi.yaml` — source is `docs/openapi.yaml` (Laravel). Go gateway validates against same spec for `/api/v1/chat/completions` and `/api/v1/completions/native*`.
- `events.json` — JSON Schema for native event envelope (§7.2.2 in docs/envai-aaas-progetto.md): `completion.started`, `orchestrator.plan`, `agent.delta`, `agent.tool_call`, `completion.done` with `usage`+`cost_cents`.

Generate clients with `openapi-generator` or `oapi-codegen` in both apps.
