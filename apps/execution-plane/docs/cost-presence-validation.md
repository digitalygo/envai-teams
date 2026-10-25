# Own-agent cost presence validation

Verified on 2026-10-13 with Go 1.26.9, PostgreSQL 18.3 and synthetic providers.

## Corrected behavior

- Root and child `agent.done` preserve missing provider amounts as unknown. Explicitly reported zero remains zero. Provider failures retain any observed tokens and amount.
- Root own-agent usage excludes child calls. The authoritative whole-turn snapshot is obtained before the final root event, without substituting turn totals for the root's own amount.
- Decisions-backed category QUERY contributes to its calling child and tool. Its invocation retains the child agent identity within the same authenticated turn scope. Deterministic catalog tools and empty queries that invoke no provider retain genuine zero provider cost.
- A running title or compaction request leaves own-agent cost unknown at functional completion. Late evidence reconciles the ledger without changing the persisted terminal body/identity or emitting another terminal.

The defect affected transient aggregates and emission ordering. The per-invocation durable ledger already retained provider observations; this patch does not replace it or change ledger persistence. Provider observations remain independent of billing, which stays inactive.

This isolated patch changes no public schema, envelope version or negotiation rule. The separate negotiated-version migration remains necessary for the nullable public representation.

## Gates

After applying the Laravel migrations to an isolated PostgreSQL database:

```sh
cd apps/control-plane
APP_ENV=testing php artisan migrate --force --no-interaction
cd ../execution-plane
go test -race -p 1 -count=1 -coverprofile=coverage.out ./...
go vet ./...
golangci-lint run --timeout=5m
```

All 29 Go packages pass the PostgreSQL race gate. `go vet` passes and golangci-lint 2.13.2 reports zero issues. The database packages run serially because recovery tests intentionally expire rows and invoke global recovery using independent local spools. Concurrent goroutine, connection and process tests remain active. See `docs/execution-usage-recovery.md` for terminal authority semantics.

The ordinary parallel-package, no-database race gate is `env -u TEST_DATABASE_URL go test -race -count=1 ./...`.

Coverage intersects added/modified lines in the ten production paths with Go coverage blocks, comparing with the published pre-follow-on feature contents and the original baseline for unchanged files. New files are included in full; test files are excluded. The result is **169/169 changed-block statements (100%)** and **132/132 instrumented changed lines (100%)**.

Permanent regressions include `cost_state_test.go`, `cost_query_test.go`, `cost_projection_integration_test.go`, `cost_observer_test.go`, `classifier_scope_test.go`, and the late-title/compaction lifecycle tests. Real HTTP/SSE and PostgreSQL tests validate missing cost, reported zero, partial failure, immutable durable terminals and late reconciliation. Existing known-zero provider fixtures explicitly set price presence rather than relying on a Go zero value.
