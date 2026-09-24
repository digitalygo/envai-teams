---
status: completed
created_at: 2026-09-24
updated_at: 2026-09-24
files_edited:
  - apps/control-plane/app/Actions/v1/Model/IndexModelAction.php
  - apps/control-plane/app/Console/Commands/SyncOpenRouterModels.php
  - apps/control-plane/app/Models/LlmModel.php
  - apps/control-plane/app/Services/ModelCatalog/Data/ModelCatalogEntry.php
  - apps/control-plane/app/Services/ModelCatalog/Data/ModelCatalogSnapshot.php
  - apps/control-plane/app/Services/ModelCatalog/Data/ModelCatalogSyncResult.php
  - apps/control-plane/app/Services/ModelCatalog/Data/OpenRouterModelCatalogFetch.php
  - apps/control-plane/app/Services/ModelCatalog/Exceptions/ModelCatalogSyncException.php
  - apps/control-plane/app/Services/ModelCatalog/ModelCatalogReconciler.php
  - apps/control-plane/app/Services/ModelCatalog/ModelCatalogSnapshotFactory.php
  - apps/control-plane/app/Services/ModelCatalog/OpenRouterModelCatalogClient.php
  - apps/control-plane/config/envai.php
  - apps/control-plane/config/services.php
  - apps/control-plane/database/factories/LlmModelFactory.php
  - apps/control-plane/database/migrations/2026_09_24_000001_add_openrouter_catalog_metadata_to_models_table.php
  - apps/control-plane/routes/console.php
  - apps/control-plane/tests/Feature/Console/Commands/SyncOpenRouterModelsScheduleTest.php
  - apps/control-plane/tests/Feature/Console/Commands/SyncOpenRouterModelsTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Agent/StoreAgentActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Model/IndexModelActionTest.php
  - apps/control-plane/tests/Unit/Config/ModelCatalogConfigTest.php
  - apps/control-plane/tests/Unit/Contracts/OpenApiContractTest.php
  - apps/control-plane/tests/Unit/Migrations/AddOpenRouterCatalogMetadataToModelsSchemaTest.php
  - apps/control-plane/tests/Unit/Models/LlmModelTest.php
  - apps/control-plane/tests/Unit/Services/ModelCatalog/ModelCatalogReconcilerTest.php
  - apps/control-plane/tests/Unit/Services/ModelCatalog/ModelCatalogSnapshotFactoryTest.php
  - apps/control-plane/tests/Unit/Services/ModelCatalog/OpenRouterModelCatalogClientTest.php
  - apps/control-plane/tests/Unit/Services/ModelResolverTest.php
  - apps/execution-plane/internal/orchestrator/models_test.go
  - apps/execution-plane/internal/orchestrator/store.go
  - packages/contracts/openapi.yaml
rationale: Replace manual LLM catalog inserts and data migrations with a safe scheduled synchronization from the OpenRouter account catalog into the existing models table.
supporting_docs:
  - https://openrouter.ai/docs/api/api-reference/models/list-models-filtered-by-user-provider-preferences-privacy-settings-and-guardrails
  - https://openrouter.ai/docs/api/api-reference/models/list-all-models-and-their-properties
  - https://openrouter.ai/openapi.json
  - apps/control-plane/substrate/traces/operations/2026-08-13-agent-team-definitions-model-catalog.md
---

# OpenRouter model catalog synchronization

## Summary of changes

The Laravel control plane now synchronizes the account-scoped OpenRouter text model catalog directly into the existing `models` table. The hourly synchronization inserts new models, refreshes mapped metadata including descriptions and exact pricing JSON, and marks missing models unavailable without deleting catalog history.

## Technical reasoning

Manual model inserts and data migrations did not scale with the upstream catalog. The implementation keeps the existing database-backed LLM catalog as the shared source read by Laravel and Go, avoiding a second mirror table or a publication workflow.

The authenticated OpenRouter `/models/user` endpoint is the synchronization source because it reflects the platform account's provider preferences, privacy settings, guardrails, and regional access. The client uses bounded pagination, timeouts, retries, redirect refusal, and sanitized errors. Responses are fully validated before writes, and an unexpected catalog shrink above the configured threshold requires an identical confirmation snapshot.

One incremental Laravel migration adds upstream identity, description, context, capability, lifecycle, pricing, and synchronization fields. Pricing values remain JSON strings and are informational only. Completion billing continues to use OpenRouter `usage.cost`.

Reconciliation runs atomically under a shared lock. It upserts present models, preserves local `deprecated_at` and `sunset_at`, never changes `models_defaults`, tombstones absent models through `upstream_available`, and restores availability when a model reappears. Laravel and Go now share the predicate `upstream_available = true` plus the existing sunset boundary.

## Impact assessment

`GET /api/v1/models` remains authenticated and keeps its existing envelope, team entries, defaults, and ordering. LLM entries now include the synchronized descriptive and operational metadata documented in `packages/contracts/openapi.yaml`. Internal hash and last-seen fields are not exposed.

The scheduler invokes `models:sync-openrouter` hourly with single-server and overlap protection. Existing deployments require the schema migration before application and gateway code that reads `upstream_available`. The command fails closed when OpenRouter credentials are absent or upstream data is invalid.

Existing role defaults retain their prior behavior by explicit scope decision. Models removed upstream remain stored, so foreign keys and historical completion metadata are preserved.

## Validation steps

The orchestrator inspected the complete production implementation, migration, contract, and focused tests, then verified the working-tree scope and whitespace.

- `make test-laravel`: 2,471 passed, 13 skipped, 8,379 assertions.
- Go tests with an isolated writable cache: all packages passed.
- `make pint ARGS="--test"`: passed.
- `go vet ./internal/orchestrator/`: passed with an isolated cache.
- `gofmt -l` on changed Go files: no output.
- `git diff --check`: passed.
- Focused Pest coverage: 433 of 433 changed application statements covered, 100 percent.
- Hybrid quality judgment: PASS.
- Focused security review: PASS with no blocking findings.

The canonical `make test-go` command encountered a pre-existing permissions error in the shared `/gocache` volume before tests started. Re-running the same suite in a disposable container with `GOCACHE=/tmp/gocache` passed all packages and left no test container running.

No live OpenRouter request was made because the local key is unset. All HTTP behavior is covered with fakes, including authentication, pagination, retries, redirect refusal, malformed responses, and sanitized failures.

## Update 2026-09-24: live synchronization and VPN validation

### Summary of new work

The control plane was migrated, bound only to the host VPN address `100.115.67.57:8085`, synchronized against the authenticated OpenRouter account catalog, and validated through the public API with a temporary 30-day development key. The scheduler was started so the hourly synchronization remains active while the user tests the endpoint from Postman.

### Technical reasoning for the update

The first live synchronization exposed a valid upstream shape not represented by the fixtures: three models returned an empty `supported_parameters` collection. Laravel decodes both upstream `[]` and `{}` empty collections as `[]`. The snapshot factory now accepts that one empty form while continuing to reject non-empty associative maps, mixed or non-string values, blank parameter names, and scalar values.

The API was exposed directly from the Laravel control plane rather than through the edge because `/api/v1/models` is a control-plane route and the gateway is unnecessary for this test. Binding port 8085 to the VPN address instead of a wildcard keeps the Laravel API off the host's public interface. Debug output was disabled for the remote session.

### Impact assessment for the update

The live sync created 449 models, updated four existing models, and marked one existing model upstream unavailable without deleting it. The resulting catalog contains 454 rows, of which 453 are upstream available and have descriptions, pricing, context length, and synchronization timestamps.

A development bearer token is stored outside the repository at `~/.local/state/envai-aaas/postman-vpn-token` with directory mode 0700 and file mode 0600. The token and OpenRouter key do not appear in repository files, diffs, application logs, or command reports. The service and scheduler remain running by explicit user request.

### Validation steps for the update

- Migration status reports `2026_09_24_000001_add_openrouter_catalog_metadata_to_models_table` as applied with no pending migrations.
- Live `models:sync-openrouter` completed successfully with sanitized aggregate output.
- Full Laravel suite after the parser correction: 2,476 passed, 13 skipped, 8,387 assertions.
- Focused correction suite: 57 passed, 205 assertions.
- Full Pint check: 575 files passed.
- Focused delta coverage after correction: 437 of 437 statements, 100 percent.
- The control-plane port listens only on `100.115.67.57:8085`.
- Unauthenticated JSON request returned 401; authenticated request returned 200 with 453 LLM entries carrying complete synchronized metadata.
- Corrected quality judgment: PASS.
- Final focused security review covering parser and VPN exposure: PASS with no blocking findings.
