# Envai Teams documentation

Envai Teams is an HTTP and Server-Sent Events (SSE) API for configuring and running coordinated teams of large language model agents. The repository splits the platform into two services backed by a single PostgreSQL database and Redis instance:

- The control plane (`apps/control-plane/`, Laravel 13 on PHP 8.5) owns all database migrations, Ed25519 API key issuance and JWKS publication (`/.well-known/jwks.json`), the model catalog (`GET /api/v1/models`), and CRUD endpoints for agent definitions, teams, workspaces, and chats.
- The execution plane (`apps/execution-plane/`, Go 1.26 gateway) validates Bearer JWTs, loads team definitions through PgBouncer, coordinates the orchestrator and subagent loops, and serves the Agent Team Protocol (ATP) event stream. Streaming bytes never pass through PHP.

In local development, an optional Caddy edge proxy (`infra/edge/Caddyfile`, port `8111` by default) provides a single `/api/v1` entrypoint and routes control-plane CRUD and `/api/v1/atp/v3/*` execution paths to their respective services.

## Getting started

Follow these two guides in order to bring up the local development stack and run your first multi-agent turn:

1. [Local installation](getting-started/installation.md) covers host prerequisites, Podman and Docker Compose usage through the root `Makefile`, `.env` configuration with an OpenRouter API key, database migrations, and service health checks.
2. [First agent team](getting-started/first-agent-team.md) walks through generating a local developer API key, syncing the OpenRouter model catalog, creating a primary orchestrator and a subagent, assembling a team, opening a workspace and chat, and streaming a delegated turn over ATP v3.

## Core domain concepts

Every API workflow revolves around five concepts:

- An `agent_definition` (`agt_<ulid>`) stores a system prompt, an optional catalog model identifier, a mode (`primary` for orchestrators or `subagent` for delegated specialists), and tool permissions.
- A `team` (`team_<ulid>`) pairs one `primary` orchestrator with zero or more member agent definitions. During a turn, the orchestrator can invoke any member whose mode is `subagent` by calling the built-in `delegate_task` tool.
- A `workspace` (`wsp_<ulid>`) isolates chats and workspace files (`/wiki`, `/skills`, and `MEMORY.md`) per owner. Workspaces do not select a team.
- A `chat` (`cht_<ulid>`) belongs to a workspace and holds a single continuous conversation history. Creating a chat requires an explicit `team_id`; the platform has no implicit default team.
- A `turn` (`cmpl_<ulid>`) starts when `POST /api/v1/atp/v3/chats/{chat_id}/messages` accepts a user message and ends only when the root orchestrator emits `turn.completed`, `turn.cancelled`, or `turn.failed`. Each chat allows at most one active turn at a time.

## Protocol and contract references

Use these canonical specifications when building or validating an integration:

- [Agent Team Protocol specification](agent-team-protocol.md) defines wire envelope version `v: 3`, event ordering, replay cursors, delegation events, and turn lifecycle rules.
- [Shared contracts overview](../packages/contracts/README.md) explains `X-Envai-Contract-Version: 3` header negotiation, client tool signing, and metadata-only completion records.
- [Combined OpenAPI 3.1 specification](../packages/contracts/openapi.yaml) documents request and response schemas for both the Laravel control plane and the Go execution gateway.
- [ATP v3 event JSON Schema](../packages/contracts/events.json) defines the machine-readable schema for all event families (`turn.*`, `agent.*`, `chat.*`, `approval.*`, and `ping`).

The `docs/` directory also contains Italian architecture and design background, such as [product architecture notes (Italian)](envai-aaas-progetto.md), [infrastructure notes (Italian)](envai-aaas-infra.md), and [orchestration notes (Italian)](envai-aaas-orchestrazione.md). Some examples in those notes are historical, including pre-ATP3 routes and default-team assumptions. The protocol specification and the `packages/contracts/` files above define current API routes and payloads, and the getting-started guides are walkthroughs that do not override them.
