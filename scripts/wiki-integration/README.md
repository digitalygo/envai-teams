# Cross-runtime wiki integration

**Scope:** Opt-in local cross-runtime integration harness for contributors verifying managed Wiki V1 behavior across Laravel, the Go execution gateway, and `fake-filesystem-for-agents` (FFS). For public documentation and contributor guides, see the [documentation index](../../docs/index.md), [workspace knowledge](../../docs/guides/workspace-knowledge.md), [testing](../../docs/contributing/testing.md), [Wiki V1 integration](../../docs/wiki.md), [wiki verification](../../docs/wiki-verification.md), and the [execution-plane README](../../apps/execution-plane/README.md).

This opt-in test exercises the actual FFS managed HTTP server, Laravel internal HTTP dispatch, native source conversion, PostgreSQL scheduling and the Go managed team runtime. Paid provider responses are served by a local scripted HTTP server. It does not contact real AI providers, deliver third-party webhooks or provision credentials.

## Prerequisites

- A private harness directory exported as `H`. It owns `php-tests.lock`, the database administrator password file and the evidence logs. The harness never reads the repository root `.env`.
- A reviewed FFS checkout exported as `FFS_REPO`. The checkout is mounted read only and built with the repository Go toolchain container. No host Go toolchain is required, and its `.git` directory is never modified.
- The compose stack already running, including `pgsql`, `control-plane` and the `gateway-dev` toolchain service. The harness never starts, stops or recreates shared services.
- Control-plane Composer dependencies installed.
- An explicit database administrator role in `WIKI_SMOKE_DB_ADMIN_USER` and a private password file in `WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE`. The file must be a regular non-symlink file without group or world permissions, and the password must be URL safe.
- Explicit opt in through `WIKI_SMOKE_DISPOSABLE_DATABASES=1`.

## Running the wiki smoke

The canonical entry point is the root Makefile target. Each run creates two uniquely named disposable PostgreSQL databases, runs the Laravel seeder and the Go test inside the control-plane container, and drops every object it created:

```sh
export H=/absolute/private/harness
export FFS_REPO=/absolute/path/to/fake-filesystem-for-agents
export WIKI_SMOKE_DISPOSABLE_DATABASES=1
export WIKI_SMOKE_DB_ADMIN_USER=sail
export WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE="$H/secrets/postgres_password"
make H="$H" COMPOSE="$H/compose.sh" wiki-smoke
```

The script validates the internal `pgsql` service connection, creates `wiki_smoke_envai_<run>` and `wiki_smoke_ffs_<run>`, migrates them with Laravel and the FFS migrator, builds the FFS binaries from the read-only checkout in the toolchain container, and starts the FFS and Laravel servers on unique loopback ports. Synthetic per-run service tokens are generated with the system cryptographic random source and forwarded by environment name only. No password, data source name or token is placed in a command argument.

Databases, servers, process identifiers and temporary artifacts are owned by the run. Cleanup kills only processes whose command line matches the run directory, removes only that directory, and drops only the two generated database names. Each drop is verified with a catalog query; a failed or unverifiable drop is reported as still present and makes the run fail. Evidence logs are written to a private directory under `H/logs`.

The fixture uses a Laravel seeder (`Database\Seeders\WikiSmokeSeeder`) with explicit disposable-database and private state-path guards. It creates a company, project, project API key, workspace, team and chat, then calls `SourceUploadService::accept` and `OperationService::accept` with a `ProjectContext` carrying the project key provenance. The Go test checks:

- Exact RAW bytes and conversion/inbox separation
- Managed foreground delegation and reclassification after creating a category
- Retrieval bound to a live, persisted ordinary-turn claim and usage scope
- Artifact create/update CAS and asynchronous catalog reference application
- Immediate RAW withdrawal and current-state read rejection
- Sync with empty inbox followed by outbox
- Nonempty mono-source artifact deletion and catalog removal
- Multi-source artifact rewriting with the remaining source preserved
- Confirmed original/FFS deletion and five durable transition/terminal events
- Every scripted HTTP provider invocation matched by exactly one durable ledger invocation

## Real-PostgreSQL Go suite

The real-PostgreSQL suite is a separate explicit opt-in target. It runs only against an already migrated dedicated `testing` database on the internal compose network:

```sh
export H=/absolute/private/harness
export TEST_DATABASE_URL="postgres://sail:...@pgsql:5432/testing?sslmode=disable"
make H="$H" COMPOSE="$H/compose.sh" test-go-pg
```

The target requires `-race`. If the toolchain service has no C compiler, the script stops with an explicit message instead of silently disabling the race detector. The run holds `H/php-tests.lock` across runtime role provisioning and the tests, passes environment names only, validates that Laravel resolves the `testing` database with no cached configuration and no `DB_URL` override, and writes its log and coverage output under the private harness directory. Set `GO_PG_PACKAGES` to a space-separated package list for a scoped diagnostic run; the default list covers the PostgreSQL integration packages.

## Known limits

- The wiki smoke Go binary is a static `CGO_ENABLED=0` build because it runs inside the control-plane container. The race detector is covered by the separate real-PostgreSQL target and by the regular Go test suite.
- The harness never reads the repository root `.env` and never forwards provider credentials. The scripted provider is local to the test process.
- The compose stack and all unrelated services must be started and stopped outside the harness.

## Evidence

A passing canonical run used the private compose harness with Podman, the prelocated read-only FFS checkout, real PHP and PostgreSQL, and the local scripted provider. The run reported the generated database names as verified absent after cleanup and wrote its logs under the private harness `logs` directory.
