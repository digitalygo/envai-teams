---
status: completed
created_at: 2026-07-19
updated_at: 2026-07-19
reviewer: security-review-specialist
target: AI provider namespace move and persisted FQCN migration
scope: Working-tree changes relative to 929cb28a4aff6c36d95c39d1ca192faf8bf45e51, limited to provider registration, 62 moved provider files, persisted FQCN migration, scoped tests, and aligned provider directives
supporting_docs:
  - git status --short, git diff --stat, git diff --name-status, and git diff --check run locally
  - deterministic old-to-new namespace comparison for all 62 moved provider files and all modified PHP tests
  - requester-provided Sail test, boot, formatting, and Composer audit results
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
  - substrate/traces/reviews/2026-06-01-fal-provider-security.md
  - substrate/traces/reviews/2026-06-03-provider-history-fallback-security.md
git_commit: 929cb28a4aff6c36d95c39d1ca192faf8bf45e51
branch: feature/images
topic: final security review for AI provider namespace refactor
---

# AI provider namespace migration security review

## Summary

One medium and one low diff-created availability risk found. Mixed-version deployment can leave Fal polling resolving unavailable class names, and the migration performs four full-table offset-paginated scans with row-by-row updates. No diff-created auth, authorization, webhook verification, SSRF, secret-handling, routing, serialized-job, cache, injection, or dependency regression found. Three pre-existing medium Composer advisories and previously documented provider risks remain unchanged.

## Scope and methodology

Reviewed final working-tree status, cumulative diff, untracked migration and migration test, provider registration, persisted class-string producers and consumers, queue payloads, routing cache, relevant directives, and prior review threads. Compared every moved provider file against its base version after only the expected namespace substitution; all 62 matched. Applied the same comparison to every modified PHP test and registration file; all matched. Inspected migration round-trip tests and verified old executable namespace references are absent.

Source and diff review only. Relied on requester-provided Sail, Pest, Pint, application boot, and Composer audit evidence. No Docker, scanner, network, active endpoint, provider, queue-worker, migration-load, or pentest run in this review. Gitleaks, Trivy, and Semgrep were unavailable per supplied evidence.

## Findings by severity

### Medium

#### 🟡 risk: mixed-version deployment can strand Fal polling on unavailable class names

- **Location**: `app/Providers/AiServiceProvider.php:22-28`; `database/migrations/2026_07_19_144110_update_image_generation_fqcn_namespaces.php:41-44`; `database/migrations/2026_07_19_144110_update_image_generation_fqcn_namespaces.php:50-81`; `app/Services/AI/Providers/Fal/FalProviderDriver.php:219-231`; `app/Services/AI/Lifecycle/StateTransitionService.php:53-65`; `app/Services/AI/Lifecycle/ResultFinalizer.php:131-143`
- **Evidence**: New release removes old provider classes and registers only `App\Services\AI\Providers\...`. Migration rewrites stored class strings in place. Fal polling still passes `image_generation_requests.model_driver` directly to `app()`. Old and new class names are never available together. During rolling deployment, old workers can read migrated new names, new workers can read not-yet-migrated old names, and old in-flight attempts can project old names back onto a migrated request after its scan completed. `app()` then throws before Fal polling returns a lifecycle envelope. Down migration has symmetric rollback exposure.
- **Impact**: In-flight Fal requests can lose polling progress, repeatedly fail queue work, or remain nonterminal when webhooks are absent. Concurrent writes can leave stale FQCNs after migration completes, making failure persist beyond rollout until data is repaired. This is deployment-triggered availability loss, not attacker-controlled class injection.
- **False-positive notes**: Other reviewed webhook and polling paths resolve drivers from registered concrete model codes. Queue jobs serialize request and attempt IDs, not provider objects or provider FQCNs. Migration covers both class columns in both known tables and round-trip tests cover all seven prefixes. Risk is limited to mixed-version or concurrent-write windows and direct Fal use of persisted `model_driver`.
- **Remediation**: Use expand-contract deployment. Keep old namespace compatibility aliases for one release while new writers emit new names, drain and restart old HTTP and queue workers, backfill after old writers stop, then remove aliases in a later release. Apply same order for rollback. Alternative: stop resolving Fal polling from persisted FQCNs and resolve from trusted concrete model registration. Add staging tests with old and new workers active, concurrent record projection during migration, and both upgrade and rollback orderings.

#### Pre-existing medium dependency advisories remain

- **Location**: `composer.lock:727-744`; `composer.lock:937-954`
- **Evidence**: Lock file contains `guzzlehttp/guzzle` 7.10.5 and `guzzlehttp/psr7` 2.10.4. Requester-provided `composer audit --locked` reports CVE-2026-55767 and CVE-2026-55568 for Guzzle versions below 7.12.1, plus CVE-2026-55766 for PSR-7 versions below 2.12.1.
- **Impact**: Repository retains three known medium dependency risks. Exact exploitability was not tested in this review.
- **False-positive notes**: Dependency manifests and lock file are unchanged from comparison base. Advisories are pre-existing and not caused by namespace refactor.
- **Remediation**: Schedule separate approved dependency update to fixed Guzzle and PSR-7 versions. Rerun Composer audit and full HTTP/provider regression suite.

### Low

#### 🟡 risk: bounded chunks still scan all lifecycle rows and update matches one row at a time

- **Location**: `database/migrations/2026_07_19_144110_update_image_generation_fqcn_namespaces.php:10`; `database/migrations/2026_07_19_144110_update_image_generation_fqcn_namespaces.php:22-30`; `database/migrations/2026_07_19_144110_update_image_generation_fqcn_namespaces.php:50-81`
- **Evidence**: Migration loops over two tables and two columns, runs an unfiltered ordered `chunk()` query for each combination, and issues one `UPDATE` per matching cell. Chunk size bounds PHP memory only. It does not bound total scans, offset-pagination cost, update count, lock duration, or transaction growth.
- **Impact**: Large lifecycle tables can make deployment migration slow, increase database load and row-lock pressure, exceed deploy timeouts, or delay production traffic. Risk scales with all historical rows, including rows that do not contain moved prefixes.
- **False-positive notes**: Primary-key ordering makes results deterministic, and updates do not alter row membership. Small current tables may complete quickly. No production cardinality or timing data was available, and no load test ran.
- **Remediation**: Restrict each query to old-prefix matches, use keyset pagination or set-based prefix replacement, and avoid one update statement per cell. Measure counts and migration time on production-scale data. For large tables, use resumable batches with explicit deployment locking and progress checks rather than one synchronous migration pass.

## Unchanged prior findings

- Provider 403 fallback can still permit cross-provider denial bypass: `substrate/traces/reviews/2026-06-03-provider-history-fallback-security.md:68-74`.
- Recraft public SVG handling and inline output caps remain documented: `substrate/traces/reviews/2026-06-04-recraft-provider-security.md:33-49`.
- Canonical resolution adaptation, extreme derived dimensions, and routing-detail exposure remain documented: `substrate/traces/reviews/2026-06-07-canonical-resolution-adaptation-security.md:29-53`.
- Namespace-only source comparison found no change to those runtime paths beyond class identity. This review does not close or supersede those threads.

## Remediation timeline

1. Fix or operationally prevent mixed-version class resolution before rolling deployment.
2. Benchmark and bound migration database work before production execution.
3. Update pre-existing vulnerable Guzzle packages in separate approved dependency work.

## Validation notes

Run upgrade and rollback in staging with old and new HTTP and queue workers overlapping. Create an in-flight Fal attempt before migration, project it during backfill, then require successful polling after worker replacement with no stale old FQCN remaining. Repeat in reverse for rollback. Benchmark migration against production-scale row counts and inspect query count, duration, lock waits, and residual old/new prefix counts. Rerun `composer audit --locked` after dependency remediation.

## Update: 2026-07-19 by security-review-specialist

### Prior finding status

- Mixed-version deployment can strand Fal polling on unavailable class names (medium): partially resolved and reduced to an operational deployment constraint. New Fal code no longer reads persisted `model_driver`; it resolves only classes returned by its trusted `models()` map. Stale old FQCNs therefore cannot drive new-worker class resolution. Old deployed workers still cannot load new FQCNs written by new code or backfill. Queue workers must be drained, updated, and restarted before new writers or migration run, or deployment must use a full maintenance window. Evidence: `app/Services/AI/Providers/Fal/FalProviderDriver.php:219-242`; `tests/Unit/Services/AI/Fal/FalProviderDriverTest.php:351-397`.
- Bounded chunks scan all lifecycle rows and update matches one row at a time (low): resolved. Migration now executes four set-based statements per direction, one for each fixed table and column combination. Source and target bases, delimiter, and seven provider names are bound parameters. Only fixed table and column identifiers are interpolated. Exact source-base matching and first-namespace-segment allowlisting prevent already-new and unrelated values from changing. Evidence: `database/migrations/2026_07_19_144110_update_image_generation_fqcn_namespaces.php:10-28`; `database/migrations/2026_07_19_144110_update_image_generation_fqcn_namespaces.php:30-55`; `database/migrations/2026_07_19_144110_update_image_generation_fqcn_namespaces.php:58-71`; `tests/Unit/Migrations/UpdateImageGenerationFqcnNamespacesMigrationTest.php:110-166`; `tests/Unit/Migrations/UpdateImageGenerationFqcnNamespacesMigrationTest.php:200-262`; `tests/Unit/Migrations/UpdateImageGenerationFqcnNamespacesMigrationTest.php:264-374`.
- Pre-existing Guzzle and PSR-7 advisories (medium): unresolved and unchanged. Dependency files did not change.
- Prior provider findings listed above: unchanged. Namespace-only comparison still matched the other 61 moved provider files.

### New findings

#### Medium

##### 🟡 risk: Fal polling uses a canonical request model against a concrete-model map

- **Location**: `app/Actions/v1/Image/Generate.php:56-84`; `app/Services/AI/Providers/Fal/FalProviderDriver.php:40-48`; `app/Services/AI/Providers/Fal/FalProviderDriver.php:219-242`; `app/Jobs/AI/PollImageGenerationRequest.php:64-67`; `app/Jobs/AI/PollImageGenerationRequest.php:94-126`; `app/Services/AI/Providers/Fal/Images/AbstractFalImageModelDriver.php:501-510`; `tests/Unit/Services/AI/Fal/FalProviderDriverTest.php:351-397`
- **Evidence**: Generation persists canonical client alias in `image_generation_requests.model`, such as `google/nano-banana-2`, while attempt `model` stores concrete code `fal/google/nano-banana-2`. Fal `models()` is keyed only by concrete codes. New `poll()` reads request-level canonical `model`, misses the map, and returns `Concrete model not registered with this provider.` without transport. New passing tests construct request records with concrete model codes, unlike production `Generate`, so they do not cover actual persisted shape. Poll job records this envelope, maps missing status to `submitted`, and schedules another poll after 60 seconds.
- **Impact**: Normal Fal requests cannot use polling fallback. Missed or delayed webhooks leave attempts nonterminal and cause repeated polling-event writes without contacting Fal. This can create indefinite jobs and database growth, weakening required webhook-plus-polling recovery.
- **False-positive notes**: Fal webhooks can still finalize healthy requests. Polling works for manually created records whose request-level `model` is concrete, which explains focused test success. Real `Generate` and fallback flows retain canonical request model and concrete attempt model, so production-shaped records hit the failure branch.
- **Remediation**: Resolve Fal polling from current attempt's concrete `model`, not parent request's canonical `model` or persisted class string. Pass concrete model or already-resolved model driver into provider polling, or load trusted current attempt and use its concrete code against `models()`. Keep unknown-code fail-closed behavior. Add an end-to-end test that creates a Fal request through `Generate`, runs `PollImageGenerationRequest`, asserts Fal status transport occurs, and confirms stale old FQCN columns do not affect resolution.

### Residual operational constraint

Old release workers cannot understand FQCNs emitted by new release. With queue drain, worker restart, then writer enablement and backfill, this is expected deployment compatibility work rather than an independently exploitable runtime vulnerability. Operation record must define upgrade and rollback order. Violating order can still interrupt old Fal workers.

### New validation notes

Requester reports nine migration tests with 121 assertions, 23 Fal provider tests with 50 assertions, Pint pass, and application boot pass. Source review confirms migration query structure and stale-FQCN allowlisting, but focused Fal tests use non-production request model shape. Retest full generated Fal flow through queued polling after fixing concrete-model selection. No Docker, scanner, network, active endpoint, provider, queue-worker, migration-load, or pentest run in this re-review.

## Update: 2026-07-19 by security-review-specialist

### Prior finding status

- Fal polling uses a canonical request model against a concrete-model map (medium): resolved. Fal now loads `current_attempt_id`, requires an existing attempt owned by the request, rejects superseded attempts, reads concrete `attempt.model`, allowlists that code through provider-owned `models()`, and resolves only the mapped class. Persisted `provider_driver` and `model_driver` values are not read. Evidence: `app/Services/AI/Providers/Fal/FalProviderDriver.php:207-293`; `tests/Unit/Services/AI/Fal/FalProviderDriverTest.php:358-404`; `tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php:69-125`.
- Mixed-version class-name compatibility (medium): remains reduced to documented deployment sequencing. New workers tolerate stale old FQCN columns. Old workers must be drained and restarted before new FQCN writes or backfill.
- Set-based migration performance and broad-rewrite finding (low): remains resolved. Migration implementation and nine-test coverage are unchanged from prior update.
- Pre-existing Guzzle and PSR-7 advisories (medium): unresolved and unchanged. Dependency files did not change.
- Prior provider findings listed above: unresolved where previously noted and unchanged by final remediation.

### New findings

None in final remediation diff.

### Current-attempt trust-boundary review

- Ownership check at `app/Services/AI/Providers/Fal/FalProviderDriver.php:231-250` prevents a request from using another request's attempt.
- Supersession check at `app/Services/AI/Providers/Fal/FalProviderDriver.php:252-260` blocks known stale attempts before transport.
- Concrete model lookup at `app/Services/AI/Providers/Fal/FalProviderDriver.php:262-284` accepts only keys declared by `FalProviderDriver::models()`. Database class strings cannot select an arbitrary container class.
- Concurrent supersession after pre-transport checks can cause at most one redundant status GET. `PollImageGenerationRequest` reloads the original attempt after transport and exits when it became superseded at `app/Jobs/AI/PollImageGenerationRequest.php:103-107`, preventing lifecycle mutation or request finalization from that response.
- Attempt IDs, ownership, provider model mappings, and persisted FQCN columns are internal database state, not caller-controlled request fields. No new authorization or class-injection path found.

### Residual operational constraint

Rolling deployment still requires queue drain, worker update/restart, then new writer enablement and backfill, or a full maintenance window. This is an explicit deployment compatibility constraint. It is not a remaining diff-created runtime vulnerability when enforced. Rollback must use reverse order before down migration.

### New validation notes

Requester reports 26 focused tests with 55 assertions, nine migration tests with 121 assertions, Pint pass, and application boot pass. Production-shaped job coverage now proves canonical request alias, concrete current-attempt model, stale old FQCN columns, Fal HTTP transport, and processing transition. Unknown concrete model coverage proves no outbound request. No additional active pentest is indicated. Staging rollout rehearsal remains operational validation. Source and diff review only; no Docker, scanner, network, active endpoint, provider, queue-worker, migration-load, or pentest run in this final re-review.
