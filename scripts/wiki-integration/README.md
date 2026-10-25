# Cross-runtime wiki integration

**Scope:** Opt-in local cross-runtime integration harness for contributors verifying managed Wiki V1 behavior across Laravel, the Go execution gateway, and `fake-filesystem-for-agents` (FFS). For public documentation and contributor guides, see the [documentation index](../../docs/index.md), [workspace knowledge](../../docs/guides/workspace-knowledge.md), [testing](../../docs/contributing/testing.md), [Wiki V1 integration](../../docs/wiki.md), [wiki verification](../../docs/wiki-verification.md), and the [execution-plane README](../../apps/execution-plane/README.md).

This opt-in test exercises the actual FFS managed HTTP server, Laravel internal HTTP dispatch, native source conversion, PostgreSQL scheduling and the Go managed team runtime. Paid provider responses are served by a local scripted HTTP server. It does not contact real AI providers, deliver third-party webhooks or provision credentials.

## Prerequisites

- The reviewed FFS checkout implementing managed V1.
- Go, PHP and installed control-plane Composer dependencies.
- Two disposable PostgreSQL databases: one owned by Laravel migrations and one owned by FFS migrations.
- Available loopback ports 26080 and 26081.
- Standard PostgreSQL environment variables for the disposable Envai database, including the Laravel `DB_*` variables.

From the Envai Teams repository root:

```sh
export FFS_REPO=/absolute/path/to/fake-filesystem-for-agents
export DATABASE_URL='postgres://test-user@127.0.0.1:5432/wiki_test?sslmode=disable'
export FFS_DATABASE_URL='postgres://test-user@127.0.0.1:5432/wiki_ffs_test?sslmode=disable'
export DB_CONNECTION=pgsql DB_HOST=127.0.0.1 DB_PORT=5432
export DB_DATABASE=wiki_test DB_USERNAME=test-user DB_PASSWORD=
export WIKI_SMOKE_DISPOSABLE_DATABASES=1
bash scripts/wiki-integration/run.sh
```

The script migrates these databases, builds FFS test binaries in a temporary directory, starts both HTTP servers and runs `TestCrossRuntimeWikiLifecycle` with the race detector. It uses synthetic test-only tokens and local original-file storage under Laravel's testing environment. The FFS S3 endpoint is an unused loopback endpoint: managed Markdown resides in its real PostgreSQL database. This is not an S3 provider integration test. The servers stop on exit; logs remain in the printed temporary directory. Use disposable databases only; the script deliberately requires an explicit opt-in.

The PHP fixture uploads two originals through the actual acquisition service, verifies that upload is accepted before conversion, then runs their native conversion jobs against real FFS. The Go test checks:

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

A passing run on 2026-10-13 used Go 1.26.9, PHP 8.4.24 and two PostgreSQL 18.3 databases: 24 scripted provider requests and five durable events, 14.52 seconds in the latest run, race detector enabled. Local PHP original storage and simulated provider results are explicit test substitutions. Authenticated provider smoke tests, real S3 service verification and production deployment remain separate gates.
