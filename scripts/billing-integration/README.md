# Billing cross-plane acceptance slice

This opt-in harness proves the billing path from the real Go Decisions client through `billing.NewLedger` HMAC requests to the actual Laravel internal reserve, settle, and release routes. Laravel owns every persisted fixture in the disposable `testing` PostgreSQL database, and a local synthetic Decisions HTTP server replaces the paid provider.

The harness reuses the private three-service stack defined by the caller. It never starts, stops, or reconfigures that stack, never publishes host ports, never contacts an AI provider, and never reads the repository root `.env`.

## Prerequisites

- The private harness directory advertised through `ENV101_BILLING_HARNESS_DIR`.
- The three services `pgsql`, `control-plane`, and `execution-plane` already running on the private internal network.
- The dedicated `testing` database migrated with the current Laravel migrations.
- The private source snapshot synced after the cross-plane test and seeder were added.
- An explicit opt in through `ENV101_BILLING_CROSSPLANE=1`.

## Parent command

Run from the repository root after syncing the private snapshot and migrating the isolated `testing` database:

```bash
H=/home/lorenzo/.cache/envai-env101-20261107
cd /home/lorenzo/Documents/github-digitalygo/1-1-5-envai-aaas
make -f Makefile -f "$H/Makefile" H="$H" env101-billing-crossplane
```

The private target passes the harness environment and the private Compose command to [run.sh](run.sh). The script requires `APP_ENV=testing`, the exact `testing` database, the exact internal `pgsql` host, active control-plane and Go services, no cached Laravel configuration, and no `DB_URL` or `DATABASE_URL` override.

## What the slice proves

The guarded Go test covers:

- Wiki inbox phase precedence for classification and reclassification.
- Turn `category_query` operation selection.
- A literal purpose sent as the operation and rejected with `409`.
- Wrong tenant, wrong owner, wrong fence, and a stale invocation lease without a hold and without a provider call.
- A missing catalog request price producing an empty PHP `max_price` with either the one-euro fallback hold or the seeded requested-model median.
- Go omitting `max_price` while preserving every `provider.options` token cap.
- Actual settlement above the hold, settled exactly once.
- Unknown cost retaining the hold.
- Idempotent no-call release twice.
- Duplicate reserve returning the same reservation id.
- Rejection of a replayed signed request through the Laravel nonce store.

The target also runs the Go URL and database guard tests, and the seeder guard behavior is covered by a Laravel test under the control-plane test suite.

The fake Decisions server is local to the Go test process. The script generates a per-run billing service secret and forwards secrets and database connection values by environment name only. No secret, data source name, or HMAC value is written to command arguments or evidence logs.

## Artifacts and cleanup

Each run writes a private directory under the harness evidence folder:

- `seeder.log`: Laravel fixture seeding output.
- `run.log`: guarded Go test output.
- `server.log`: internal Laravel HTTP kernel log.
- `app.coverprofile`: coverage profile for the executed slice.
- `state.json`: synthetic fixture identifiers. The state file is private to the run directory.

Cleanup stops only the PHP server process started by the run and removes its private `/tmp` directory. It never stops the shared harness, never drops the `testing` database, and never deletes unrelated evidence. The synthetic fixture rows remain in the dedicated disposable `testing` database until the caller removes the private harness volume.
