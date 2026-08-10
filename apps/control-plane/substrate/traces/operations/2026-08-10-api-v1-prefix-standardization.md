---
status: completed
created_at: 2026-08-10
files_edited:
  - .gitignore
  - AGENTS.md
  - README.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-streaming-interface.md
  - apps/execution-plane/internal/gateway/router.go
  - apps/execution-plane/internal/gateway/router_test.go
  - docs/envai-aaas-direttive.md
  - docs/envai-aaas-infra.md
  - docs/envai-aaas-progetto.md
  - infra/edge/Caddyfile
  - packages/contracts/README.md
rationale: Standardize every public Envai API path under /api/v1 while rejecting unsupported legacy /v1 paths at the edge without redirects or PHP fallback.
supporting_docs:
  - ../../directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - ../../directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - ../../directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - ../../directives/streaming/DRC-envai-aaas-streaming-interface.md
  - ../../../../../AGENTS.md
  - ../../../../../docs/envai-aaas-infra.md
  - ../../../../../docs/envai-aaas-progetto.md
  - ../../../../../infra/edge/Caddyfile
---

# API v1 prefix standardization

## Summary of changes

Standardized Envai public API documentation, Go gateway routes, and Caddy edge
routing on `/api/v1`. Legacy `/v1` requests now receive a direct HTTP 404 from
Caddy without redirect or upstream proxying.

## Technical reasoning

Laravel already exposes its public routes below `/api/v1`, while the Go gateway
and several architecture documents still described `/v1`. Keeping both forms
would create two public contracts and increase the risk of routing drift.
Redirects were also rejected because they are unreliable for POST, server sent
events, and WebSocket handshakes.

The Go router now registers only these execution-plane paths:

- `POST /api/v1/chat/completions`
- `POST /api/v1/completions/native`
- `GET /api/v1/completions/native/ws`

Caddy routes those paths to the Go gateway and the control-plane paths to
Laravel. An explicit matcher for `/v1` and `/v1/*` returns HTTP 404 before the
Laravel catch-all. The first quality review identified that returning 404 from
Laravel was insufficient because legacy stream requests still crossed the PHP
trust boundary. The edge rejection corrected that issue without changing the
agreed external status code.

`/.well-known/jwks.json` remains the public unversioned exception. Go `/health`
remains an internal probe, and Laravel `/api/v1/up` remains the public health
surface. The execution handlers remain intentional HTTP 501 stubs, so this work
does not claim that authentication, SSE, or WebSocket execution is implemented.

## Impact assessment

- Clients must configure the Envai base URL with `/api/v1`.
- Legacy `/v1` requests receive HTTP 404 without redirect and without reaching
  Laravel or Go.
- Canonical execution requests continue to reach Go and return the current HTTP
  501 stub response.
- Wrong methods on POST-only canonical routes return HTTP 405.
- No database schema, migration, dependency, secret, or authentication logic
  changed.
- The status trace directory is now ignored at its actual nested repository
  path while the prior legacy ignore rule remains intact.
- Existing Composer lock drift and dependency advisories remain outside this
  routing change.

## Validation steps

The implementation was validated with the repository configuration, exact Go
1.23 builder image, host race detector, Laravel runtime, and live Caddy edge:

```bash
docker build --target builder -t envai-gateway-test:local apps/execution-plane
docker run --rm envai-gateway-test:local go test -count=1 -cover ./internal/gateway
docker run --rm envai-gateway-test:local go test -count=1 ./...
docker run --rm envai-gateway-test:local go vet ./...
(cd apps/execution-plane && go test -count=1 -race ./...)
make gateway
docker compose --profile edge config --quiet
docker run --rm \
  -v "$PWD/infra/edge/Caddyfile:/etc/caddy/Caddyfile:ro" \
  caddy:2-alpine caddy validate \
  --config /etc/caddy/Caddyfile \
  --adapter caddyfile
make test-laravel ARGS="tests/Feature/Http/Actions/v1/System/UpSystemActionTest.php"
git diff --check
git status --short --branch
```

Observed results:

- Go 1.23 tests and vet passed, with 100 percent statement coverage for
  `internal/gateway`.
- Host `go test -race ./...` passed.
- The targeted Laravel health suite passed 4 tests with 22 assertions.
- Caddy and Docker Compose configuration validation passed.
- Canonical Go routes returned HTTP 501 through Caddy, and wrong methods
  returned HTTP 405.
- Legacy chat, native SSE, and native WebSocket paths returned HTTP 404 with
  `Server: Caddy` and no `Via` header, proving that no upstream was reached.
- Laravel `/api/v1/up` returned HTTP 200 through Caddy.
- Markdown validation introduced no new findings relative to the baseline.
- Incremental quality review passed for frozen delta SHA-256
  `914f062c8d6dc617ed75f3edca19fd0fb717e21561bd78823009dd31453170c1`.
- Cumulative security review passed for the matching frozen delta.

The unchanged `make test-go` target still fails because it runs `go test` in
the production gateway image, which intentionally contains only the compiled
binary. The equivalent tests passed in the Dockerfile builder stage on Go
1.23.12, so this pre-existing target defect did not block the routing change.
