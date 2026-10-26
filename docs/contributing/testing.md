# Testing guide

This guide explains how to run the Envai Teams test suites, protect your local development database when running Laravel tests, scope delta test runs, and use the opt-in live-provider and cross-runtime harnesses.

For the repository's delta test and coverage rules, see [AGENTS.md](../../AGENTS.md) and [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md).

## Default hermetic suites versus opt-in live suites

By default, both the Go execution-plane tests and the Laravel control-plane Pest tests run hermetically without external network access or paid AI provider credentials:

- **Go unit and race tests (`make ... test-go`)**: Use in-memory fakes, `pgxmock`, and `miniredis`. They do not require a running PostgreSQL container or `OPENROUTER_API_KEY`.
- **Laravel Pest tests (`make ... test-laravel`)**: Bind `FakeDnsResolver` and `HttpIsolation` in `apps/control-plane/tests/TestCase.php`, which fail fast if any unmocked outbound HTTP request or live DNS lookup escapes a test. They require the local `pgsql` container and a dedicated `testing` database, not paid provider keys.
- **Scenario consumer tests (`make test-scenario-example`)**: Run a dependency-free Node HTTP fixture for the external application client. The real scenario stack is a separate opt-in integration run described below.
- **Opt-in database and live-provider suites**: Real-PostgreSQL Go recovery tests (`TestPG*`), the cross-runtime wiki harness (`scripts/wiki-integration/run.sh`), and live OpenRouter or Fly.io Sprites suites (`test-go-live`, `test-go-live-m7`) run only when explicitly invoked with their opt-in flags or environment variables.

## Protecting your local database during Laravel tests

`apps/control-plane/tests/TestCase.php` uses `Illuminate\Foundation\Testing\RefreshDatabase`, which migrates and resets the configured database during test runs.

Understand how `compose.yaml` and `phpunit.xml` interact before running `test-laravel`:

1. When the `sail-pgsql` volume is created for the very first time, `apps/control-plane/docker/pgsql/create-testing-database.sql` runs `CREATE DATABASE testing`. If your PostgreSQL volume was initialized without that script, create the `testing` database before running Pest.
2. In `apps/control-plane/phpunit.xml`, `<env name="DB_DATABASE" value="testing"/>` is declared without `force="true"`. Because `compose.yaml` bind-mounts root `.env` (`DB_DATABASE=laravel`) into `/var/www/html/.env`, an inherited `DB_DATABASE=laravel` environment variable can cause Pest to run `RefreshDatabase` against your local `laravel` development database and wipe your local API keys, agents, teams, workspaces, and chats.

These are operational recipes, not new repository rules. They exist because `RefreshDatabase` is destructive, so a dedicated `testing` database keeps your `laravel` development data safe. The credentials below (`sail` and the local database) are the known local fixture defaults, never shared or production DSNs.

1. Inspect whether the `testing` database exists inside `pgsql`:

   ```bash
   podman compose exec pgsql psql -U sail -d laravel -tAc "SELECT 1 FROM pg_database WHERE datname = 'testing'"
   ```

   Docker users replace `podman` with `docker`. If the command succeeds and prints `1`, the database exists. Only if the command succeeds and prints nothing, create it with a separate command. A connection failure is not evidence that the database is missing:

   ```bash
   podman compose exec pgsql psql -U sail -d laravel -c "CREATE DATABASE testing;"
   ```

2. Pass `-e DB_DATABASE=testing` inside `DC` whenever you run `test-laravel` or `test-php`:

   ```bash
   make COMPOSE="podman compose" DC="podman compose exec -e DB_DATABASE=testing" test-laravel
   ```

3. Before any destructive fixture run, confirm the resolved connection target. The `DB_DATABASE` override makes Pest prefer `testing`, but it does not protect against an inherited `DB_URL` or cached configuration pointing elsewhere:

   ```bash
   make COMPOSE="podman compose" DC="podman compose exec -e DB_DATABASE=testing" artisan ARGS="db:show --database=pgsql"
   podman compose exec control-plane sh -c 'test -z "$DB_URL" && echo "DB_URL is unset"; test ! -f bootstrap/cache/config.php && echo "no cached config"'
   ```

   Proceed only when `db:show` reports the `testing` database and both messages print.

### Running scoped Laravel delta tests

Pass a specific test file, directory, or `--filter` expression through `ARGS` so you run the delta tests covering your changes:

```bash
make COMPOSE="podman compose" DC="podman compose exec -e DB_DATABASE=testing" test-laravel \
  ARGS="tests/Feature/Http/Actions/v1/Team/StoreTeamActionTest.php"
```

```bash
make COMPOSE="podman compose" DC="podman compose exec -e DB_DATABASE=testing" test-laravel \
  ARGS="--filter=StoreTeamActionTest"
```

## Go execution-plane tests

### Default Go test suite and race detector

Run the execution-plane test suite inside the `gateway-dev` container. The `test-go` target is fixed to `go test ./... $(ARGS)`, so `ARGS` can only add flags. It cannot narrow the scope by appending packages:

```bash
make COMPOSE="podman compose" test-go
```

Enable the Go race detector across all packages by passing only the flag:

```bash
make COMPOSE="podman compose" test-go ARGS="-race"
```

To run a scoped set of packages, use the generic `go` target with the full `go` argument list:

```bash
make COMPOSE="podman compose" go ARGS="test -race -count=1 ./internal/gateway ./internal/orchestrator ./internal/usage"
```

Run `go vet` inside the same toolchain container:

```bash
make COMPOSE="podman compose" go ARGS="vet ./..."
```

### Real-PostgreSQL and real-Redis Go integration tests (`test-go-pg`)

Several execution-plane packages (`internal/vfsguard`, `internal/wiki`, `internal/usage`, `internal/completions`, `internal/chat`, `internal/orchestrator`, `internal/chatcontext`, `internal/auth`) include PostgreSQL tests (`TestPG*` and restricted runtime-role checks) that exercise row locking (`FOR UPDATE SKIP LOCKED`), lease expiration, turn journal recovery, PgBouncer transaction pooling, and spool replay against a pre-migrated PostgreSQL 18 `testing` database.

First, migrate the dedicated `testing` database via the root `Makefile` (after completing the `testing` database preflight checks above):

```bash
make COMPOSE="podman compose" DC="podman compose exec -e DB_DATABASE=testing" artisan \
  ARGS="migrate --force --no-interaction"
```

Then run the guarded `test-go-pg` target (`scripts/verification/test-go-pg.sh`). It requires `H` pointing to a private harness directory (`chmod 700`) containing `php-tests.lock` and an exported `TEST_DATABASE_URL` targeting the internal `testing` database (`pgsql` or `postgres`), forwards DSNs into `gateway-dev` by variable name only (never inline in process arguments), verifies that no migrations are pending, and does **not** reset or re-migrate the database:

```bash
make COMPOSE="podman compose" H="$H" test-go-pg
```

Point `TEST_DATABASE_URL` only at a dedicated `testing` database on the internal Compose network (`scripts/verification/test-go-pg.sh` rejects `localhost`, `127.0.0.1`, public hosts, `root`, and non-`testing` database names). See [Tenancy cutover and migration runbook](../self-hosting/tenancy-cutover-runbook.md) for full `test-go-pg` and restricted runtime-role verification details.

## Consumer contracts, edge proxy, and combined `make test`

- **Debug UI tests (`make test-debug-ui`)**: Runs `node --test debug-ui/*.test.mjs` directly on the host machine. This target requires Node.js installed on your host.
- **Scenario consumer tests (`make test-scenario-example`)**: Runs the external application's signature, SSE, handler, replay and controller tests with Node.js 22 or later, including line coverage. No containers or model keys are required. Execution-plane CI also runs this target.
- **Edge proxy integration tests (`make test-edge`)**: Runs `./infra/edge/edge-integration-test.sh`, which builds `envai-edge` locally and verifies path routing, `/healthz`, and legacy `/v1/*` `404` rejection.
- **Combined suite (`make test` / `make test-all`)**: Runs `test-go`, `test-laravel`, `test-debug-ui` and `test-scenario-example` in sequence. Pass `DC="podman compose exec -e DB_DATABASE=testing"` (or `docker compose exec -e DB_DATABASE=testing`) to protect your `laravel` database, and ensure Node.js 22 or later is available on the host:

```bash
make COMPOSE="podman compose" DC="podman compose exec -e DB_DATABASE=testing" test
```

## Deterministic external application integration

The isolated scenario stack exercises the real control plane, gateway, orchestration, signed client tools and application handler against scripted JSON or YAML provider responses. It generates private local credentials, uses its own disposable database and needs no live model key. Builds can download dependencies; the running scenario network has no external egress.

```bash
make scenario-up
make scenario-export
make scenario-example
```

See [Scenario testing](../guides/scenario-testing.md) before running it for credential handling, reset instructions, custom consumers, cancellation and provider-error examples, and the distinction between local scenario controls and the public ATP contract. This stack is not started by `make test`.

## Opt-in live-provider and cross-runtime harnesses

Live-provider suites make billable external API requests, so run them only deliberately and with explicit budget caps.

### Live OpenRouter subagent lab suite

Compile-check the `live`-tagged suite without sending provider requests or needing provider credentials. If the Go module cache is cold, the toolchain container can still download dependencies over the network, so this is not an offline guarantee:

```bash
make COMPOSE="podman compose" test-go-live-compile
```

To run the live acceptance suite against OpenRouter (`-tags live -count=1 -v -timeout 20m ./internal/lab/`), export `OPENROUTER_API_KEY` and optional budget caps (`LAB_LIVE_MAX_REQUESTS` and `LAB_LIVE_MAX_COST_USD`) in your shell. The `Makefile` forwards those variables into `gateway-dev` by name (`-e OPENROUTER_API_KEY -e LAB_LIVE_MAX_REQUESTS -e LAB_LIVE_MAX_COST_USD`) so your secret key is never echoed in terminal output:

```bash
export LAB_LIVE_MAX_REQUESTS=40
export LAB_LIVE_MAX_COST_USD=0.05
make COMPOSE="podman compose" test-go-live
```

The interactive lab server (`make ... subagent-lab`) and concurrency load driver (`make ... subagent-lab-load`) use the same pass-by-name mechanism. See [docs/envai-aaas-subagent-lab.md](../envai-aaas-subagent-lab.md) for full details.

### Live fake-filesystem and Fly.io Sprites tests

`make ... test-go-live-m7` runs `./internal/fakesystem/` and `./internal/sprites/` with `ENVAI_VFS_TEST=1` and `ENVAI_SPRITES_TEST=1` when `FAKESYSTEM_API_URL` and `SPRITES_TOKEN` are configured.

### Cross-runtime wiki integration harness

`scripts/wiki-integration/run.sh` starts real `fake-filesystem-for-agents` and Laravel HTTP servers against two disposable PostgreSQL databases (`WIKI_SMOKE_DISPOSABLE_DATABASES=1`), then drives native document conversion, inbox/outbox runs, artifact CAS, and RAW withdrawal through the Go managed wiki runtime using local scripted HTTP provider fixtures (no paid AI calls). See [scripts/wiki-integration/README.md](../../scripts/wiki-integration/README.md) and [Wiki V1 verification and review guide](../wiki-verification.md) for prerequisites and commands.

## Coverage and documentation-only changes

As stated in [AGENTS.md](../../AGENTS.md) and [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md):

- Every executable behavior change maps to at least one test, all mapped delta tests must pass, and changed executable lines maintain 80% to 100% coverage (with [.github/CONTRIBUTING.md](../../.github/CONTRIBUTING.md) specifying at least 90% coverage per control-plane Action, targeting 100%).
- For non-executable changes such as Markdown documentation or configuration files, executable test runs and line coverage are N/A. Running `migrate:fresh` or Pest against a shared local database is unnecessary for documentation-only edits. A safer recipe is to validate Markdown structure (`markdownlint --disable MD013 -- ...`), relative link targets, shell block syntax (`bash -n`), and `git diff --check`.
