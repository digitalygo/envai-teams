<p align="center">
  <img src="docs/assets/envai-teams.svg" alt="Envai Teams" width="300" />
</p>

# Envai Teams

[![Build & Publish](https://github.com/digitalygo/envai-teams/actions/workflows/docker-publish-staged.yml/badge.svg)](https://github.com/digitalygo/envai-teams/actions/workflows/docker-publish-staged.yml)
[![Control Plane CI](https://github.com/digitalygo/envai-teams/actions/workflows/control-plane-ci.yml/badge.svg?branch=alpha)](https://github.com/digitalygo/envai-teams/actions/workflows/control-plane-ci.yml?branch=alpha)
[![Execution Plane CI](https://github.com/digitalygo/envai-teams/actions/workflows/execution-plane-ci.yml/badge.svg?branch=alpha)](https://github.com/digitalygo/envai-teams/actions/workflows/execution-plane-ci.yml?branch=alpha)
[![Console CI](https://github.com/digitalygo/envai-teams/actions/workflows/console-ci.yml/badge.svg?branch=alpha)](https://github.com/digitalygo/envai-teams/actions/workflows/console-ci.yml?branch=alpha)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Envai Teams is an HTTP and Server-Sent Events (SSE) API platform for configuring and running coordinated teams of large language model agents. The monorepo pairs a Laravel 13 control plane (`apps/control-plane/`, PHP 8.5) with a Go 1.26 execution gateway (`apps/execution-plane/`) backed by PostgreSQL and Redis. Configuration and CRUD requests go to the control plane, while Agent Team Protocol v3 (ATP v3) turn execution and event streams are served directly by the Go gateway without passing through PHP.

> [!WARNING]
> The [PII anonymization service](docs/guides/pii-anonymization.md) is a work in progress and is not yet reliable enough for production use. We recommend using it only in test environments with synthetic data. Do not rely on it to protect real personal data.

## Choose your starting path

Pick the entry guide that matches how you are accessing Envai Teams. Both paths set the same shell variables (`BASE_URL` and `ENVAI_API_KEY`) and feed a single shared API tutorial:

- Use an Envai-hosted service without installing or operating the server stack: start with [Hosted quickstart](docs/getting-started/hosted.md), then run [First agent team](docs/getting-started/first-agent-team.md).
- Operate your own server for local evaluation or self-managed deployment: start with [Self-hosted overview](docs/getting-started/self-hosted.md), follow [Local installation](docs/getting-started/installation.md) for a workstation stack or review [Deployment](docs/self-hosting/deployment.md) for non-local environments, and then run [First agent team](docs/getting-started/first-agent-team.md).

## Documentation

Start at the [documentation index](docs/index.md) or jump directly to a topic:

- Getting started: [Hosted quickstart](docs/getting-started/hosted.md), [Self-hosted overview](docs/getting-started/self-hosted.md), [Local installation](docs/getting-started/installation.md), and [First agent team](docs/getting-started/first-agent-team.md)
- Concepts: [Architecture](docs/concepts/architecture.md), [Agents and teams](docs/concepts/agents-and-teams.md), and [Chats and turns](docs/concepts/chats-and-turns.md)
- Integration guides: [Client tools](docs/guides/client-tools.md), [Workspace knowledge](docs/guides/workspace-knowledge.md), and [Image generation](docs/guides/image-generation.md)
- Reference: [HTTP API reference](docs/reference/api.md), [Authentication](docs/reference/authentication.md), [Models](docs/reference/models.md), [Configuration](docs/reference/configuration.md), [Environment variables](docs/reference/environment-variables.md), and [Errors](docs/reference/errors.md)
- Canonical specifications and schemas: [Agent Team Protocol specification](docs/agent-team-protocol.md), [contracts package overview](packages/contracts/README.md), [combined OpenAPI 3.1 contract](packages/contracts/openapi.yaml), and [ATP v3 event JSON Schema](packages/contracts/events.json)
- [Related repositories](docs/index.md#related-repositories): SDKs, companion services, and integrations
- Self-hosting operations: [Deployment](docs/self-hosting/deployment.md), [Upgrades](docs/self-hosting/upgrades.md), and [Troubleshooting](docs/self-hosting/troubleshooting.md)
- Contributing: [Development workflow](docs/contributing/development.md), [Testing](docs/contributing/testing.md), [contributing guidelines](.github/CONTRIBUTING.md), and [agent instructions](AGENTS.md)

The `docs/` directory also retains repository engineering runbooks and historical Italian design notes, including [product architecture notes](docs/envai-aaas-progetto.md), [infrastructure notes](docs/envai-aaas-infra.md), [orchestration notes](docs/envai-aaas-orchestrazione.md), [runtime prompt directives](docs/envai-aaas-direttive.md), and [SDK foundation notes](docs/envai-api-sdk-foundation.md). When older design notes differ from the wire contract, [Agent Team Protocol specification](docs/agent-team-protocol.md) and `packages/contracts/` are authoritative.

## Repository layout

```text
envai-teams/
├── apps/control-plane/
│   ├── app/Actions/
│   ├── app/Http/Requests/
│   ├── app/Http/Resources/
│   ├── database/migrations/
│   ├── docker/8.5/
│   ├── routes/api.php
│   └── tests/Feature/Http/Actions/
├── apps/execution-plane/
│   ├── cmd/gateway/
│   └── internal/
├── packages/contracts/
├── infra/edge/Caddyfile
├── compose.yaml
├── Makefile
└── docs/
```

## Local operator and contributor commands

The root `Makefile` is the single entrypoint for local commands; do not use `vendor/bin/sail`. Run `make help` for the full list. See [Local installation](docs/getting-started/installation.md) for host prerequisites, Podman and Docker Compose usage, and `.env` setup, and [Development workflow](docs/contributing/development.md) for code conventions.

`make test` runs the Go, Laravel, and debug UI suites. It needs Node.js on the host and a safe testing database, so read [Testing](docs/contributing/testing.md) before running it.

## Services and default local ports

| Service | Default host port | Variable |
| --- | --- | --- |
| `control-plane` (Laravel 13, PHP 8.5) | `80` | `APP_PORT` |
| `gateway` (Go 1.26 execution plane) | `8081` | `GATEWAY_PORT` |
| `edge` (Caddy path router, `edge` profile) | `8111` | `EDGE_PORT` |
| `pgsql` (PostgreSQL 18) | `5432` | `FORWARD_DB_PORT` |
| `pgbouncer` (transaction pooler for Go) | `6432` | `FORWARD_PGBOUNCER_PORT` |
| `redis` (Redis) | `6379` | `FORWARD_REDIS_PORT` |
| `mailpit` | `1025` and `8025` | `FORWARD_MAILPIT_PORT` and `FORWARD_MAILPIT_DASHBOARD_PORT` |

## Contributing

Read [Development workflow](docs/contributing/development.md), [Testing](docs/contributing/testing.md), [.github/CONTRIBUTING.md](.github/CONTRIBUTING.md), and [AGENTS.md](AGENTS.md) before opening a pull request.

### Disposable email abuse protection

New accounts and invitations reject disposable email domains on the backend, including subdomains. Existing accounts can still sign in. The bundled offline list comes from [disposable-email-domains](https://github.com/disposable/disposable-email-domains/tree/4d8352792693506f962e6274e41f9efa7bd8f8c1) (MIT; license alongside the bundled data). The Laravel scheduler refreshes a validated last-known-good copy daily via `security:refresh-disposable-email-domains`; a failed, truncated, or invalid download leaves the prior list intact. Email addresses are checked locally and never sent to the list provider. Operators can configure trusted domains in `config/disposable-email-domains.php` (control-plane for Teams).
