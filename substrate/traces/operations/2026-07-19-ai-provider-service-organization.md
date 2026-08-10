---
status: completed
created_at: 2026-07-19
files_edited:
  - app/Services/AI/Providers/BlackForestLabs/BlackForestLabsProviderDriver.php
  - app/Services/AI/Providers/BlackForestLabs/Images/AbstractBflImageModelDriver.php
  - app/Services/AI/Providers/BlackForestLabs/Images/Flux2Flex.php
  - app/Services/AI/Providers/BlackForestLabs/Images/Flux2Klein4b.php
  - app/Services/AI/Providers/BlackForestLabs/Images/Flux2Klein9b.php
  - app/Services/AI/Providers/BlackForestLabs/Images/Flux2Max.php
  - app/Services/AI/Providers/BlackForestLabs/Images/Flux2Pro.php
  - app/Services/AI/Providers/BlackForestLabs/Images/FluxEraseV1.php
  - app/Services/AI/Providers/BlackForestLabs/Images/FluxOutpaintingV1.php
  - app/Services/AI/Providers/BlackForestLabs/Images/FluxPro10Fill.php
  - app/Services/AI/Providers/BlackForestLabs/Images/FluxVtoV1.php
  - app/Services/AI/Providers/BytePlus/BytePlusProviderDriver.php
  - app/Services/AI/Providers/BytePlus/Images/AbstractBytePlusImageModelDriver.php
  - app/Services/AI/Providers/BytePlus/Images/Seedream40.php
  - app/Services/AI/Providers/BytePlus/Images/Seedream45.php
  - app/Services/AI/Providers/BytePlus/Images/Seedream50Lite.php
  - app/Services/AI/Providers/Fal/FalProviderDriver.php
  - app/Services/AI/Providers/Fal/Images/AbstractFalImageModelDriver.php
  - app/Services/AI/Providers/Fal/Images/Flux2Pro.php
  - app/Services/AI/Providers/Fal/Images/FluxSchnell.php
  - app/Services/AI/Providers/Fal/Images/NanoBanana2.php
  - app/Services/AI/Providers/Fal/Images/NanoBanana2Edit.php
  - app/Services/AI/Providers/Fal/Images/NanoBananaPro.php
  - app/Services/AI/Providers/OpenAI/OpenAIProviderDriver.php
  - app/Services/AI/Providers/OpenAI/Images/AbstractOpenAIImageModelDriver.php
  - app/Services/AI/Providers/OpenAI/Images/GptImage15.php
  - app/Services/AI/Providers/OpenAI/Images/GptImage2.php
  - app/Services/AI/Providers/Recraft/RecraftProviderDriver.php
  - app/Services/AI/Providers/Recraft/Images/AbstractRecraftImageModelDriver.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV2.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV2Vector.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV3.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV3Vector.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV4.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV4Pro.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV4ProVector.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV4Vector.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV41.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV41Pro.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV41ProVector.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV41Utility.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV41UtilityPro.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV41UtilityProVector.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV41UtilityVector.php
  - app/Services/AI/Providers/Recraft/Images/RecraftV41Vector.php
  - app/Services/AI/Providers/Replicate/ReplicateProviderDriver.php
  - app/Services/AI/Providers/Replicate/Images/AbstractReplicateImageModelDriver.php
  - app/Services/AI/Providers/Replicate/Images/Flux2Max.php
  - app/Services/AI/Providers/Replicate/Images/FluxKontextMax.php
  - app/Services/AI/Providers/Replicate/Images/GptImage15.php
  - app/Services/AI/Providers/Replicate/Images/GptImage2.php
  - app/Services/AI/Providers/Replicate/Images/NanoBanana2.php
  - app/Services/AI/Providers/Replicate/Images/NanoBananaPro.php
  - app/Services/AI/Providers/Replicate/Images/PImage.php
  - app/Services/AI/Providers/Replicate/Images/PImageEdit.php
  - app/Services/AI/Providers/Replicate/Images/QwenImage.php
  - app/Services/AI/Providers/Replicate/Images/RecraftV4Pro.php
  - app/Services/AI/Providers/Replicate/Images/Seedream5Lite.php
  - app/Services/AI/Providers/Vertex/VertexProviderDriver.php
  - app/Services/AI/Providers/Vertex/Images/AbstractVertexImageModelDriver.php
  - app/Services/AI/Providers/Vertex/Images/NanoBanana2.php
  - app/Services/AI/Providers/Vertex/Images/NanoBananaPro.php
  - app/Providers/AiServiceProvider.php
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-ai-provider-php-skeleton.md
  - substrate/directives/providers/DRC-replicate-phase-1-image-model-mapping.md
  - database/migrations/2026_07_19_144110_update_image_generation_fqcn_namespaces.php
  - tests/Unit/Migrations/UpdateImageGenerationFqcnNamespacesMigrationTest.php
  - tests/Feature/Console/Commands/DispatchImageGenerationPollingTest.php
  - tests/Feature/Console/Commands/RefreshImageRoutingSnapshotsTest.php
  - tests/Feature/Http/Actions/v1/Image/GetActionTest.php
  - tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php
  - tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php
  - tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php
  - tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php
  - tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php
  - tests/Unit/Services/AI/BytePlus/BytePlusProviderDriverTest.php
  - tests/Unit/Services/AI/Fal/FalModelDriversTest.php
  - tests/Unit/Services/AI/Fal/FalProviderDriverTest.php
  - tests/Unit/Services/AI/OpenAI/OpenAIPayloadMappingTest.php
  - tests/Unit/Services/AI/Recraft/RecraftProviderDriverTest.php
  - tests/Unit/Services/AI/Replicate/ReplicateDownloadOutputTest.php
  - tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php
  - tests/Unit/Services/AI/Replicate/ReplicateWebhookVerificationTest.php
  - tests/Unit/Services/AI/Vertex/VertexFinalizationTest.php
  - tests/Unit/Services/AI/Vertex/VertexModelRegistrationTest.php
  - tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php
  - substrate/traces/reviews/2026-07-19-ai-provider-namespace-migration-security.md
rationale:
  - Move all seven AI provider trees from app/Services/AI/<Provider> to app/Services/AI/Providers/<Provider> for cleaner namespace organization, with no public API or behavior change.
  - Backfill persisted provider_driver and model_driver FQCNs in both lifecycle tables to match the new namespace shape, using a single incremental migration with set-based parameter-bound updates.
  - Harden Fal polling to resolve models from the trusted concrete current-attempt model code instead of reading persisted provider_driver or model_driver FQCNs.
  - Update provider skeleton and architecture directives to reflect the new namespace, approved before execution because previous mandatory paths would conflict.
supporting_docs:
  - substrate/traces/reviews/2026-07-19-ai-provider-namespace-migration-security.md
  - AGENTS.md
  - .github/CONTRIBUTING.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-ai-provider-php-skeleton.md
  - substrate/directives/providers/DRC-replicate-phase-1-image-model-mapping.md
---

# AI provider namespace and service organization refactor

## Summary of changes

Moved all seven registered provider subtrees (62 files) from flat `app/Services/AI/<Provider>` entries into `app/Services/AI/Providers/<Provider>`. Updated every FQCN reference in service provider registration, test imports, and lifecycle persistence. Backfilled persisted `provider_driver` and `model_driver` class strings in the `image_generation_requests` and `image_generation_attempts` tables. Hardened Fal polling to resolve concrete model drivers from the trusted current attempt model code, not from persisted FQCN columns. Updated provider architecture and skeleton directives. Resolved three diff-created security findings and documented the remaining deployment compatibility constraint.

## Technical reasoning

The original `app/Services/AI/` namespace placed every provider directory directly alongside shared services like `Base/`, `Contracts/`, `Data/`, `Enums/`, `Exceptions/`, `Helpers/`, and `Lifecycle/`. This structure made provider boundaries ambiguous, forced the flat directory listing to interleave domain code with cross-cutting infrastructure, and obscured the separation between owned provider implementations and reusable framework services.

The fix introduces a single grouping layer: `app/Services/AI/Providers/<Provider>/`. Shared infrastructure classes remain at `app/Services/AI/` without change. Every provider driver and model driver file was relocated, its namespace declaration prefixed with `Providers\`, and every downstream `use` import, FQCN reference, and service-provider registration was updated to match.

The migration `2026_07_19_144110_update_image_generation_fqcn_namespaces.php` rewrites persisted FQCNs in both lifecycle tables using four set-based `UPDATE` statements per direction. Each statement targets one fixed table and column combination with bound source and target base namespaces, a backslash (`\`) namespace delimiter, and an explicit allowlist of the seven provider short names. The migration is idempotent: up accepts only old-prefix rows, down accepts only new-prefix rows, and unrelated class strings are never touched.

Fal polling was hardened in the same session because the initial namespace move exposed an availability risk: persisted `model_driver` strings would become unavailable during a mixed-version deployment. The new `poll()` implementation loads the current attempt by `current_attempt_id`, verifies ownership and rejects superseded attempts, reads the concrete `attempt.model`, allowlists that code through `FalProviderDriver::models()`, and resolves only the mapped class. Persisted `provider_driver` and `model_driver` columns are no longer read during polling transport. Test coverage was expanded to exercise canonical request aliases, concrete current-attempt models, and stale old-FQCN column toleration.

Directive updates were approved explicitly before execution because the previous mandatory paths in the provider skeleton directive (`app/Services/AI/<Provider>/...`) would have conflicted with the new namespace. The skeleton, architecture, and Replicate mapping directives now reference `app/Services/AI/Providers/<Provider>/`.

No dependency manifests, configuration, routes, environment files, or public API contracts were changed.

## Impact assessment

### Structural

Provider source trees are now one directory level deeper under `app/Services/AI/Providers/`. Shared infrastructure remains at `app/Services/AI/` with no file movement. The registration in `AiServiceProvider` uses the new FQCNs. No new code paths or routing behavior were introduced.

### Deployment

The migration rewrites persisted FQCN columns in place. It is a structural data reshape, not a schema change, so it does not alter column types, indices, or constraints. The composed allowlist and exact source-prefix matching prevent accidental rewrites of unrelated values. Round-trip up/down tests confirm idempotent behavior with all seven provider prefixes.

Deployment must follow a strict ordered sequence because old-release workers cannot resolve new FQCNs and new-release workers tolerate stale old FQCN columns. Subsequent releases that remove the stale-column toleration must follow the same ordered sequence.

### Security

The final scoped security review found no remaining diff-created findings after remediation. Three previously reported diff-created findings are resolved or reduced to an operational constraint:

- **Mixed-version class resolution**: Resolved by Fal polling remediation. New workers tolerate stale old FQCN columns but do not read them. Remaining risk is deployment sequencing, not an exploitable runtime vulnerability.
- **Migration query performance**: Resolved by replacing chunked row-by-row updates with four set-based parameter-bound statements per direction.
- **Fal polling concrete-model selection**: Resolved by loading the current attempt, verifying ownership, and allowlisting the concrete model through `FalProviderDriver::models()`.

Three pre-existing medium Composer advisories (CVE-2026-55767, CVE-2026-55568, CVE-2026-55766) in unchanged Guzzle and PSR-7 packages remain. Previously documented provider findings from older security reviews remain unchanged. This refactor does not claim whole-repository safety.

## Deployment constraints and safe order

### Upgrade

1. Stop new writes to the application (maintenance window).
2. Drain and stop all queue workers.
3. Deploy new code including moved provider files, updated service provider, and migration.
4. Run `vendor/bin/sail composer dump-autoload` and `vendor/bin/sail artisan optimize:clear`.
5. Run the migration: `vendor/bin/sail artisan migrate --no-interaction`.
6. Restart queue workers and the scheduler with the new release.
7. Re-enable traffic.

Do not run old and new workers against mixed FQCN writes. Do not run the migration while old workers are actively writing old FQCNs or projecting attempt records.

### Rollback

1. Stop writes.
2. Drain and stop new queue workers.
3. Run the down migration while the new code is still deployed.
4. Deploy old code.
5. Run `vendor/bin/sail composer dump-autoload` and `vendor/bin/sail artisan optimize:clear`.
6. Restart old queue workers and the scheduler.
7. Restore traffic.

## Validation

### Autoload and application boot

`vendor/bin/sail composer dump-autoload` succeeded with 7991 discovered classes. Two pre-existing PSR-4 warnings (FakeProviderDriver and FakeModelDriver in `ProviderRegistryTest`) were reported and are unchanged from the comparison base.

`vendor/bin/sail bin pint --dirty --format agent` passed with no formatting failures.

`vendor/bin/sail artisan about` passed: Laravel 13.12.0, PHP 8.5.6, PostgreSQL.

### Migration tests

Nine migration tests with 121 assertions cover round-trip up and down migrations, all seven provider prefixes, allowlist enforcement, non-matching FQCN preservation, and parameter-binding correctness. All passed.

### Focused suite

A focused test run covering the migration, Fal polling, queued jobs, and provider registration yielded 59 passed and 234 assertions with no failures.

### Full suite

The full suite run yielded 1167 passed, 10 failed, 1 risky, and 3523 assertions. A detached baseline run at base commit `929cb28a4aff6c36d95c39d1ca192faf8bf45e51` reproduced the same 10 failures, confirming all failures are pre-existing and not caused by this refactor.

### Repository integrity

`git diff --check` passed with no trailing whitespace or conflict markers. No staged changes remain. No old provider directories remain under `app/Services/AI/<Provider>/`. No stale old executable namespace references exist outside the intentional migration allowlist and backward-compatibility test fixtures.

### Markdown structure

Markdown lint was unavailable in this Sail environment because the tool is not installed. A manual structural review confirmed valid heading progression, consistent list markers, valid inline code formatting, and a single trailing newline. No fenced code blocks are present in the body.

### Scanners

Gitleaks, Trivy, and Semgrep were unavailable in this environment and were not run.
