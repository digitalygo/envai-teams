---
document_type: mycelium-plan
plan_id: 2026-09-11-stateless-s3-artifact-storage
status: in-progress
created_at: 2026-09-11
planner: solution-architect
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-09-11T16:18:13Z
last_updated_at: 2026-09-13
---

# Stateless artifact storage on private S3

## Current execution snapshot

- **Status:** In progress.
- **Baseline identity:** `2026-09-11-stateless-s3-artifact-storage`, baseline version 1, planner handoff on 2026-09-11.
- **Execution baseline:** AaaS repository `5fa8838e5e292fcd746add70f566af626883ae5f` on `alpha`; Swarm repository `eef4c6a8c9b10f710f6a643fbe77b50a2d5ddc94` on `main`, with unrelated pre-existing work protected by an ignored status record.
- **Active phase:** Phase 3: publish the cryptographic-retention release.
- **Last verified checkpoint:** Application PR #35 and final quality/security gates passed at `2026-09-13T12:29:53Z`.
- **Last successful checks:** Local deterministic checks passed; architecture returned READY; security and quality returned PASS; all six PR checks passed at commit `433099998459260dce9dee498b111d44fc47f4ba`.
- **Open blockers:** PR #35 requires the requested human review and merge before release automation can publish the scanned image set.
- **Required approvals and gates:** Product and cross-repository approvals are complete. Application quality, security and CI gates passed. Human review, release scans/promotion, Swarm stateless-template verification and Swarm quality review remain required. No deployment or secret creation is authorized.
- **Next action:** Obtain the required PR #35 review and merge, then verify the release before changing Swarm.

## Planner baseline

### Problem statement

The Envai AaaS control plane currently persists every upload and generated artifact byte on container-local or node-local storage. The `local` disk roots at `storage/app/private`, the `public` disk roots at `storage/app/public`, and a `public/storage` symlink is expected by `storage:link`. The alpha Swarm template backs that state with two node-local persistent volumes and pins the control plane and queue worker to a node that carries the `envai_aaas_storage` label.

That design is stateful and fragile. Any node replacement, rescheduling, or scale-out loses the bytes while the Postgres metadata that references them survives. The database then points at files that no longer exist, the signed artifact download route returns 404, and the prune command retries deletions that can never succeed.

The application has a placeholder `s3` disk in `config/filesystems.php`, but no S3 adapter package is installed, and both the artifact and upload code paths hardcode the `local` and `public` disks. Removing the two persistent volumes and their five mounts before the application writes to S3 would therefore cause immediate data loss. This plan makes the application store bytes in a private S3 bucket, keeps Postgres as the source of truth for metadata and state, and only then makes the Swarm template stateless.

The scope is cross-repository and user-approved, in this order: the `1-1-5-envai-aaas` application first, then its release, then the `digitalygo/swarm` stack template. The fake filesystem remains an external API, Fly.io Sprites remain remote and ephemeral, and the Go execution plane performs no local production writes.

### Research and evidence

- **Planner prediction:** `apps/control-plane/config/filesystems.php` defines `default` from `FILESYSTEM_DISK` with a `local` fallback. Both `local` and `public` set `throw => false` and `report => false`. The `public` disk carries `visibility => public` and a URL built from `APP_URL`. The `s3` disk is a stub that reads `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_DEFAULT_REGION`, `AWS_BUCKET`, `AWS_URL`, `AWS_ENDPOINT`, and `AWS_USE_PATH_STYLE_ENDPOINT`, and it also sets `throw => false` and `report => false`. The `links` map ties `public/storage` to `storage/app/public`.
- **Planner prediction:** `apps/control-plane/composer.json` requires `php ^8.4` and `laravel/framework ^13.0` and declares no `league/flysystem-*` or AWS SDK dependency. Laravel 13 ships the flysystem core, but the S3 driver is a separate package.
- **Planner prediction:** `league/flysystem-aws-s3-v3` latest verified stable is `3.35.3`. This version is the frozen target for Phase 1 and must be re-verified against the registry at execution time before the lock is committed.
- **Planner prediction:** `apps/control-plane/app/Services/AI/Lifecycle/ArtifactStorageService.php` selects `local` for SVG and `public` for every other format, writes to `generated/{recordKey}/{recordKey}_{index}.{format}`, and derives URLs with `Storage::disk($disk)->url()` for binary images or `URL::temporarySignedRoute('artifacts.download', now()->addDay(), ...)` for SVG. It returns a `StoredArtifactData` carrying `disk`, `path`, `mimeType`, `size`, `publicUrl`, and `downloadUrl`.
- **Planner prediction:** `apps/control-plane/app/Actions/v1/Artifact/Download.php` reads strictly from `Storage::disk('local')->get($path)`, rejects paths that do not start with `generated/` or that contain `..`, and responds with `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'`. It resolves the disk by the literal name `local` and ignores the stored disk.
- **Planner prediction:** `apps/control-plane/routes/api.php` registers `GET /artifacts/download` as `artifacts.download` behind the `signed:relative` middleware.
- **Planner prediction:** `apps/control-plane/app/Actions/v1/Image/Upload.php` stores uploads on the `local` disk under `uploads/{hashName}`, holds `Cache::lock("image-upload-quota:{$userId}", 10)` while summing active usage, and deletes the partially written file when the store path throws. It writes `disk`, `file_path`, `mime_type`, `size`, `original_filename`, and `expires_at` to `ImageUploadRecord`.
- **Planner prediction:** `apps/control-plane/app/Console/Commands/PruneExpiredArtifacts.php` deletes generated files per `result_files` entry and expired uploads by their stored `disk`, keeps metadata when a delete fails, logs a warning, and treats an entry whose disk name is `remote` as non-deletable. It never deletes a file it cannot address.
- **Planner prediction:** `apps/control-plane/app/Services/AI/Lifecycle/ResultFinalizer.php` calls `ArtifactStorageService` to persist files before it dispatches `ImageGenerationFinalized`. Storage failure therefore already prevents a success event and the outbound client webhook, which matches the async lifecycle directive.
- **Planner prediction:** `apps/control-plane/substrate/directives/images/DRC-canonical-image-generation-contract.md` fixes 24 hour upload retention and requires persisted output artifacts to match the canonical format. `apps/control-plane/substrate/directives/images/DRC-async-image-generation-lifecycle.md` requires durable stored references and blocks success finalization when generated file storage fails. `apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md` keeps Laravel as the only migration owner and forbids Go DDL.
- **Planner prediction:** `docs/envai-aaas-infra.md` and `docs/envai-aaas-progetto.md` state that the fake filesystem is an external API, that Sprite sandboxes are session-scoped code execution and not workspace storage, and that workspace state is isolated per `workspace_id`. Production bytes must not live on the Go side or on a Swarm node.
- **Planner prediction:** `digitalygo/swarm` at `main` carries `stacks/envai-aaas-alpha/docker-compose.yml`, which pins `1.0.0-alpha.5` for the control plane, execution plane, and edge. It defines exactly two persistent volumes, `envai_aaas_storage_private` and `envai_aaas_storage_public`, both `driver: local` without tmpfs options. It mounts them in five places: `control-plane` mounts private, public, and `public/storage` over `storage/app/public`; `queue-worker` mounts private and public. The `x-control-placement` anchor requires `node.labels.envai_aaas_storage == true`. Every other volume is tmpfs, every service sets `read_only: true`, and the control plane runs as user `33:33`.
- **Planner prediction:** The Swarm operation trace `substrate/traces/operations/2026-09-10-envai-aaas-alpha-stack.md` records that the stack template is new and was finalized on 2026-09-10. No production deployment of this stack and no production artifact data exists, so no schema migration or object backfill is required for this change.
- **Planner prediction:** The existing signed download route, the SVG attachment and CSP behavior, and the 24 hour fetchability window are contract behavior that must survive the storage move unchanged.

### Hypotheses, decisions, and rationale

- **Planner prediction:** Add `league/flysystem-aws-s3-v3` at the verified stable `3.35.3` to `apps/control-plane/composer.json`. Do not add any other storage driver and do not switch existing local and test defaults. The S3 driver is the only new production dependency.
- **Planner prediction:** Keep local and test defaults for developer and test ergonomics, and require a strict S3 selection in production. Production configuration must fail fast, not silently fall back to a local disk, when the S3 disk is missing or incomplete. This is what prevents a stateless container from writing to a lost path.
- **Planner prediction:** The bucket is private. The application must not set a public ACL, must not emit a public object URL that bypasses signing, and must treat every stored object as private. Downloads keep flowing through the application signed route so the existing attachment and CSP headers remain authoritative.
- **Planner prediction:** Extend the signed download path to the persisted disk. `ArtifactStorageService` already records `disk` in `StoredArtifactData` and `ImageUploadRecord` already has a `disk` column. `Download` must resolve the disk from that persisted value and read there, with an allowlist of supported disk names, instead of resolving the literal `local`.
- **Planner prediction:** Preserve legacy references. Records with no stored disk, or with `local` or `public`, must still resolve and download when the bytes exist. Because no deployment or data exists, this is defensive compatibility for local and test state, not a live migration concern.
- **Planner prediction:** No schema change and no backfill. The relevant columns already exist and already carry disk, path, mime type, and size. Writing to S3 changes configuration and object location, not the database shape.
- **Planner prediction:** Enable strict failure on the production storage disks, through `throw => true` or equivalent explicit exception handling, and clean up partial writes. A failed S3 put must raise, must not leave a half written object reference in metadata, and must not let finalization or the outbound webhook proceed.
- **Planner prediction:** Keep the existing ordering that persists storage before `ImageGenerationFinalized`. The S3 move does not change when the finalizer writes bytes relative to the event.
- **Planner prediction:** Prune must keep metadata when an S3 delete fails and retry on the next run, exactly as the local path does today. The `remote` special case stays.
- **Planner prediction:** A direct-to-S3 `url()` is not sufficient for private objects and is not the download path. The 24 hour signed `artifacts.download` route is extended to the persisted disk and preserves SVG attachment, CSP, and fetchability.
- **Planner prediction:** The known risk of app-proxied S3 bandwidth is accepted for this change. Every retained download passes through Laravel, so bandwidth and latency scale with the control plane. A later direct presigned URL optimization is out of scope and must not silently change the download contract.
- **Planner prediction:** The known risk that the 10 second upload quota lock can be shorter than S3 latency is accepted and must be measured. The lock must still prevent oversubscription, and a slow S3 put must fail cleanly with the partial object removed rather than corrupt the quota accounting.
- **Planner prediction:** Cross-system atomicity between Postgres metadata and S3 objects cannot be transactional. The ordering and cleanup rules keep metadata conservative: record references only after a confirmed object write, and delete orphan bytes on failure.
- **Planner prediction:** The bucket, its region, and the credentials are deployment prerequisites owned by the deployer. This plan creates the configuration seams and the non-secret disk selection, but it does not create the bucket, does not create credentials, and does not deploy.
- **Planner prediction:** The Swarm change is applied only after the application is released and its image is published. The stack template then removes the two persistent volume definitions and the five mounts, removes the `public/storage` mount, and removes the `envai_aaas_storage` placement label so ordinary workers can run the control plane and queue worker. All remaining volumes stay tmpfs.
- **Planner prediction:** The Swarm stack selects the S3 disk through non-secret environment values while credentials stay in the existing deployment secret files. The stack must not embed access keys, secret keys, or any bucket secret in the compose template or in the repository.
- **Planner prediction:** The phase order is mandatory and cannot be inverted. Application persistence must be live before any volume is removed, and the Swarm template must consume a released immutable image. Reversing the order would destroy bytes and strand metadata.

### Planned phases

#### Phase 1: add the S3 adapter and make artifact storage configurable

- **Objective:** Install the S3 driver and make artifact disk selection explicit, validated, and strict in production while preserving local and test defaults.
- **Planner predictions:** The predicted changed files are `apps/control-plane/composer.json`, `apps/control-plane/composer.lock`, `apps/control-plane/config/filesystems.php`, and a new focused configuration test. No behavior file changes in this phase. The exact `league/flysystem-aws-s3-v3` constraint resolves to `3.35.3` after registry re-verification.
- **Proposed steps:**
  1. Re-verify `league/flysystem-aws-s3-v3` `3.35.3` against the registry and confirm platform compatibility with `php ^8.4` and `laravel/framework ^13.0`.
  2. Add the package to `apps/control-plane/composer.json` and update `composer.lock` without broad unrelated upgrades, then inspect the full lock diff.
  3. Extend the `s3` disk definition with the fields the adapter needs, including `throw => true`, `report`, region, bucket, endpoint, path style, and the visibility policy that keeps objects private.
  4. Introduce a single configurable artifact disk selection, defaulting to the current local and test behavior, so `ArtifactStorageService`, `Upload`, `PruneExpiredArtifacts`, and `Download` read one configuration source instead of hardcoded names.
  5. Add strict production validation that rejects a missing or incomplete S3 disk instead of falling back to `local`. The validation must run through config and cache handling, not only at runtime.
  6. Document the non-secret environment keys the deployment must supply and the secret keys the deployment must inject, without adding any secret value.
- **Predicted verification:** `composer validate --check-lock --strict`, a targeted `composer install --dry-run`, the new configuration test asserting local and test defaults plus strict production failure, and `php artisan config:cache` followed by `config:clear` to prove the validation survives the cached configuration path.
- **Completion criterion:** The S3 adapter is locked at a verified version, disk selection has a single configurable source, production with a missing or incomplete S3 disk fails fast, local and test defaults are unchanged, and no secret value is committed.

#### Phase 2: adapt storage, download, upload, and prune behavior

- **Objective:** Route all artifact and upload bytes through the configured disk, keep the signed download contract intact, preserve metadata on failures, and prove each behavior with mapped Pest tests and no live upstream calls.
- **Planner predictions:** The predicted changed files are `apps/control-plane/app/Services/AI/Lifecycle/ArtifactStorageService.php`, `apps/control-plane/app/Actions/v1/Artifact/Download.php`, `apps/control-plane/app/Actions/v1/Image/Upload.php`, and `apps/control-plane/app/Console/Commands/PruneExpiredArtifacts.php`. Predicted test files are `apps/control-plane/tests/Feature/Console/Commands/PruneExpiredArtifactsTest.php`, `apps/control-plane/tests/Feature/Http/Actions/v1/Artifact/DownloadActionTest.php`, `apps/control-plane/tests/Feature/Http/Actions/v1/Image/UploadActionTest.php`, `apps/control-plane/tests/Unit/Services/AI/Lifecycle/ResultFinalizerTest.php`, and the image generate suites that exercise storage. Tests use `Storage::fake`, mocks, and no real S3 endpoint by default.
- **Proposed steps:**
  1. Update `ArtifactStorageService` to select the configured disk, keep the private-object policy, persist the disk name in `StoredArtifactData`, and apply the same private treatment to SVG and binary output.
  2. Update `Download` to resolve the disk from the persisted record with an allowlist, read the object from that disk, and keep the `generated/` prefix check, the `..` rejection, the attachment disposition, the nosniff header, and the CSP unchanged.
  3. Update `Upload` to store on the configured disk, keep the quota lock, and delete the partial object on any store failure before rethrowing.
  4. Update `PruneExpiredArtifacts` to delete through the persisted disk, keep metadata and log a warning when a delete fails, and preserve the `remote` special case.
  5. Confirm `ResultFinalizer` still persists before `ImageGenerationFinalized` and that a storage exception blocks the success event and the webhook.
  6. Add or extend tests mapped to each changed behavior: private artifact persistence, configured disk resolution, signed SVG download with attachment and CSP, legacy local and public and diskless references, upload rollback on failure, quota lock behavior, prune metadata retention on failure, and finalizer failure before event emission.
  7. Attempt an adapter-level smoke with a local S3-compatible endpoint if one exists without creating live credentials. If no such endpoint is available, record the limitation instead of weakening the test.
- **Predicted verification:** The mapped Pest suites for storage, upload, download, prune, and result finalization; a real-adapter smoke if feasible; delta coverage between 80 percent and 100 percent with at least 90 percent on changed actions; `make test-php`; and Pint. No live upstream call is required.
- **Completion criterion:** Every changed behavior has a passing mapped test, the signed download contract and 24 hour fetchability are unchanged, partial writes and failed deletes keep metadata consistent, and coverage targets are met or the shortfall is recorded with a justification.

#### Phase 3: run application gates and publish the release

- **Objective:** Prove the application change with the repository gates and publish an immutable image that the Swarm template can pin.
- **Planner predictions:** This phase changes no application source. It produces gate evidence and a release candidate. The release must pass the quality gate and the security gate, and the release scan must block on any vulnerable image.
- **Proposed steps:**
  1. Run the application quality gate over the Phase 1 and Phase 2 change set and resolve findings before release.
  2. Run the security gate proportionate to the change, covering credential handling, private bucket policy, signed download behavior, and partial-write cleanup.
  3. Run `composer audit` and resolve or explicitly accept every reported advisory.
  4. Run the release workflow and verify the release scan, then confirm the published image tag and digest as the only pin for the Swarm phase.
  5. Record the quality and security package identifiers, hashes, verdicts, verification commands, and limitations in the execution ledger.
- **Predicted verification:** Quality gate verdict, security gate verdict, `composer audit` result, release workflow outcome, remote scan evidence, and the published image tag and digest.
- **Completion criterion:** The quality and security gates pass or have recorded accepted findings, `composer audit` is clean or explicitly accepted, the release scan passes, and the release pins a verified control-plane image for the Swarm phase.

#### Phase 4: make the Swarm stack stateless and record its gates

- **Objective:** After the released image supports S3, remove persistent storage from the stack template, keep every remaining volume ephemeral, and validate the template statically and at runtime.
- **Planner predictions:** The predicted changed file is `digitalygo/swarm` `stacks/envai-aaas-alpha/docker-compose.yml`, with a possible supporting operation trace in that repository. The change removes exactly two persistent volume definitions, `envai_aaas_storage_private` and `envai_aaas_storage_public`, and exactly five mounts: the private, public, and `public/storage` mounts on `control-plane`, and the private and public mounts on `queue-worker`. It also removes the `envai_aaas_storage` placement label so the control plane and queue worker use ordinary worker placement. Every remaining volume stays tmpfs. Non-secret S3 disk selection is added through environment values while `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` stay in the existing deployment secret files.
- **Proposed steps:**
  1. Confirm the released control-plane image tag and digest from Phase 3 is the one the template will pin.
  2. Remove the two persistent volume definitions and the five mounts, including the `public/storage` mount.
  3. Remove the `envai_aaas_storage` placement label and let the control plane, queue worker, and scheduler use ordinary worker placement.
  4. Verify that every remaining volume uses tmpfs and that no service declares a node-local persistent path.
  5. Add the non-secret S3 disk selection values, such as the disk name, region, bucket, endpoint, and path style, without adding any secret.
  6. Keep credentials in the deployment secret files and document the bucket and credential prerequisites without creating them.
  7. Run the static compose validation and a runtime validation on a real node if one is available, and record the limitation if it is not.
- **Predicted verification:** `docker compose config` on the stack template, a static check that no persistent volume or mount remains, a runtime smoke on a real node if reachable, and confirmation that no secret value is present in the template.
- **Completion criterion:** The stack template has no persistent volumes and no persistent mounts, all remaining volumes are tmpfs, ordinary worker placement works, S3 selection is non-secret, and static and runtime validation pass or the runtime limitation is recorded.

## Execution ledger

### Ledger rules

Append-only. The orchestrator records material events only, using the checkpoint template and evidence labels from the plan schema. The planner baseline is not rewritten after handoff. Phase completion requires the phase's independent checks to pass.

### Phase 1 execution checkpoints

#### Checkpoint 2026-09-11T16:18:13Z: baseline validated and execution started

- **Event:** The planner baseline was accepted and Phase 1 started.
- **Planner prediction:** Application storage must move to private S3 before persistent Swarm volumes are removed.
- **Subagent claims:** Locator and analyzer agents identified three hardcoded local disk selections, an uninstalled S3 adapter, two persistent Swarm volumes, and no production Go filesystem writes. The solution architect confirmed that both repositories must change in application-first order.
- **Orchestrator finding:** Direct inspection confirmed `Upload`, `ArtifactStorageService`, and `Artifact Download` hardcode local disks; `composer.lock` has no S3 adapter; the Swarm stack has two ordinary local volumes plus 18 tmpfs-backed volumes.
- **Independently verified facts:** AaaS is synchronized and clean at `5fa8838e5e292fcd746add70f566af626883ae5f` on default branch `alpha`. Swarm is synchronized at `eef4c6a8c9b10f710f6a643fbe77b50a2d5ddc94` on default branch `main`; five unrelated pre-existing files were fingerprinted in ignored status record `substrate/traces/status/2026-09-11-envai-aaas-stateless-storage-workspace-state.md`. Packagist reports `league/flysystem-aws-s3-v3` `3.35.3` as the latest stable version on 2026-09-11.
- **Decision and impact:** Proceed with the user-approved cross-repository scope. Application and release gates precede the Swarm edit. No schema migration or deployed-data backfill is needed because this stack has not been deployed.
- **Next action:** Delegate the application dependency, configuration, behavior, and mapped test implementation.

#### Checkpoint 2026-09-11T20:20:07Z: S3 adapter and production policy verified

- **Event:** Phase 1 completed.
- **Planner prediction:** Add the supported S3 adapter, preserve local development defaults, and fail production when storage is not private S3.
- **Subagent claims:** Three raced implementations completed; candidate A won on cleanup correctness, expiry alignment, legacy compatibility, and test structure. Follow-up corrections added strict production validation and ACL-free S3 requests.
- **Orchestrator finding:** The integrated code locks `league/flysystem-aws-s3-v3` `3.35.3`, registers the protected S3 driver before provider boot, rejects unsafe production disk configuration, and retains local/public defaults outside production.
- **Independently verified facts:** Composer validation and audit pass. AWS `MockHandler` tests prove `PutObject` and multipart initiation omit `x-amz-acl`; public ACL, grants, and `PutObjectAcl` fail before transport. Package discovery succeeds under the Docker build environment, while invalid production disk selection fails closed.
- **Decision and impact:** Phase 1 is complete. Bucket privacy remains a deployment policy enforced through Bucket Owner Enforced or equivalent ownership, Block Public Access, and least-privilege IAM; the application never emits ACL headers.
- **Next action:** Complete and gate the application behavior.

### Phase 2 execution checkpoints

#### Checkpoint 2026-09-11T20:20:07Z: artifact lifecycle and tmpfs runtime verified

- **Event:** Phase 2 completed.
- **Planner prediction:** Store uploads and generated artifacts on configured disks, preserve signed delivery and 24-hour expiry, compensate partial failures, and support an empty tmpfs runtime.
- **Subagent claims:** The winner routes uploads, raster output, and private SVG output through configured disks; signed URLs include disk and path; finalizer and prune failure paths preserve metadata consistency; the entrypoint recreates Laravel runtime directories.
- **Orchestrator finding:** Direct inspection confirmed storage-before-event ordering, deterministic keys, transaction-failure compensation, per-record pruning, legacy local/public download compatibility, signed disk allowlisting, and no public S3 URL or ACL.
- **Independently verified facts:** `make test-laravel` passed 2048 tests and 6372 assertions with one pre-existing risky test. Targeted coverage passed: Download 100%, Upload 95.65%, Prune 95.15%, provider 100%, DTO 100%, ACL middleware 94.12%, artifact storage 94.44%, resolver 100%, finalizer 94.47%, and changed actions 98.13%. The production image built, returned `/up` 200 under read-only root plus empty Swarm-equivalent tmpfs with valid S3 configuration, created all runtime directories, and returned 500 with an explicit fail-fast error for a local production disk. No live S3 request was made.
- **Decision and impact:** Phase 2 is complete. The app-proxied signed download path remains accepted; no persistent local artifact path is needed in production.
- **Next action:** Record application quality and security outcomes and publish a release.

#### Checkpoint 2026-09-12T09:31:15Z: two-hour generation privacy policy superseded prior retention

- **Event:** The user replaced the 24-hour upload and artifact policy; Phase 2 and its gates are reopened.
- **Planner prediction:** Uploads remained reusable for 24 hours and generated artifacts expired 24 hours after completion, with three logical disk selectors.
- **Subagent claims:** Directive and codebase analysis found no generation-to-upload relation, no hard-delete path for request content, missing cascade constraints for provider and delivery events, indefinite orphan-webhook retention, and unpruned losing-attempt artifacts. The solution architect found that hard deletion alone cannot make backup, WAL, versioned-object, or failed-delete remnants cryptographically unrecoverable.
- **Orchestrator finding:** The clarified deletion unit is one media generation, not an individual upload or output. Its prompt, bound inputs, attempts, provider and delivery payloads, and generated outputs share one deadline. Chat history remains outside scope. Current PR behavior does not satisfy this policy.
- **Independently verified facts:** Current image uploads expire 24 hours after upload and may be reused across requests; generated artifacts expire 24 hours after completion; pruning clears artifact references but retains request, attempt, provider-event and delivery content; only attempts cascade from a request; the current product implements images only.
- **Decision and impact:** Do not merge or release PR #35 until the privacy guarantee and staging semantics are resolved, the conflicting image directives are amended, and the implementation is rebuilt and re-gated. One production disk selector will replace the three logical selectors, all targeting one Contabo bucket partitioned by managed prefixes.
- **Next action:** Obtain the first product decision on cryptographic inaccessibility versus live-store hard deletion.

#### Checkpoint 2026-09-12T12:20:46Z: volatile Redis selected for expiring keys

- **Event:** The cryptographic guarantee and key-loss trade-off were approved; one staging decision remains open.
- **Planner prediction:** The original baseline relied on physical S3 and database deletion without ephemeral cryptographic key custody.
- **Subagent claims:** Architecture and current best-practice research concluded that durable KMS, Vault or database-wrapped keys remain recoverable through backups, while a dedicated Redis instance with persistence and backups disabled can enforce an absolute two-hour key TTL.
- **Orchestrator finding:** Per-generation keys must not be stored in PostgreSQL, S3, SOPS or the shared queue/cache Redis. Persistent stores may hold only ciphertext, nonce, authenticated metadata and wrapped data keys. The key store becomes availability-critical by design.
- **Independently verified facts:** The current Swarm template has no Redis service and consumes an external shared Redis. The existing Redis carries queues, cache and denylist state, so it cannot satisfy the no-persistence key-custody contract without coupling unrelated availability and backup policies.
- **Decision and impact:** Add a dedicated volatile Redis key service with no RDB, AOF, volume, snapshot or backup. Redis key reads never extend TTL. Complete loss of the key service may make active generations unrecoverable early; the user accepted Redis as pure cache. Physical S3 and database deletion still run for reclamation, but key expiry is the recoverability boundary.
- **Next action:** Decide how long a staged upload may exist before it is bound to a generation and whether binding grants a fresh two-hour generation window.

#### Checkpoint 2026-09-12T12:36:00Z: shared Redis and staging semantics approved

- **Event:** The remaining product decisions were resolved and implementation is unblocked.
- **Planner prediction:** The prior checkpoint proposed a dedicated volatile Redis and left staged-upload lifetime open.
- **Subagent claims:** None.
- **Orchestrator finding:** The existing Redis is intentionally cache-only and has no persistence or backups, so it can own expiring generation keys without a second datastore. Staged uploads need a bounded pre-generation key and immutable single-generation binding to prevent indefinite storage or conflicting deadlines.
- **Independently verified facts:** The current application already uses the shared Redis for cache, locks, queues and denylist state; no generation content is stored there. Upload rows currently have no request relation or consumption state, so migration and atomic binding are required.
- **Decision and impact:** Reuse the shared volatile Redis with a separate key namespace and logical connection. Accept that Redis loss can make active generations unrecoverable before two hours. Unbound uploads expire two hours after upload; successful generation acceptance binds each upload once and gives all generation data a fresh two-hour deadline. Duplicate references inside the same generation share one binding; another generation must upload again.
- **Next action:** Align image directives and implement the schema and lifecycle changes.

#### Checkpoint 2026-09-13T12:05:49Z: generation-scoped cryptographic retention implemented

- **Event:** Reopened Phase 2 completed after repeated architecture challenge and correction loops.
- **Planner prediction:** The baseline expected a backend switch from local disks to S3 while preserving independent 24-hour upload and artifact windows.
- **Subagent claims:** The migration writer implemented a single request deadline, single-use upload binding, encrypted database and S3 content, shared Redis key custody, identifier lookup tokens, exact expiry guards, hard graph purge, fenced object reclamation and durable delivery recovery. Multiple architect reviews identified and closed deadline, journal, webhook, log, multipart and concurrency races.
- **Orchestrator finding:** The implemented policy is generation-scoped rather than file-scoped. PostgreSQL stores ciphertext and operational metadata; S3 stores ciphertext under one managed prefix; Redis alone holds expiring unwrapping keys. Expired requests cannot be served or mutated, and their content graph is deleted independently of physical object retries.
- **Independently verified facts:** `make test-laravel` passed 2342 tests and 7780 assertions. Twelve Redis tests passed separately against the no-RDB/no-AOF service and the host compose test passed. `make test-go`, full Pint, Composer validation/audit, OpenAPI contract tests and the production image build passed. Five PCOV groups covered all 67 changed application files: 92.11% on added or modified executable lines, 86.04% across whole changed files and 92.05% on changed Actions. A production runtime returned 200 with valid S3/media configuration and 500 for a local production disk; Apache omitted a distinctive query marker. No live S3 was used.
- **Decision and impact:** Phase 2 is complete. Architecture returned READY and focused security returned PASS. Bucket versioning/object-lock policy, Redis no-persistence operation, lookup secret, S3 credentials and scheduler availability remain deployment prerequisites rather than source-code claims.
- **Next action:** Obtain the final quality judgment, update PR #35, and publish a scanned release before changing Swarm.

### Phase 3 execution checkpoints

#### Checkpoint 2026-09-11T20:20:07Z: application quality and security gates passed

- **Event:** Phase 3 verification passed; release publication remains pending.
- **Planner prediction:** Quality, security, dependency, image, and release evidence must pass before the Swarm template removes storage.
- **Subagent claims:** Final quality judgment returned PASS. Focused security review returned PASS with bucket policy, public-access blocking, least-privilege IAM, and scheduler pruning as deployment prerequisites.
- **Orchestrator finding:** The reviewed delta satisfies the image lifecycle directives and the approved S3 plus DB persistence requirement. The only risky test is pre-existing and outside the delta.
- **Independently verified facts:** Final package `930d587766e22f33290a05b1658cfcfb0517c62f7a3d134344f14cf07f87b260` passed deterministic verification and both judgment gates. Full Pint passed, both OpenAPI copies parsed with all local references resolved, Go tests passed earlier with no Go delta, and all ephemeral runtime resources were removed.
- **Decision and impact:** Application code is eligible for review and release. Swarm changes remain blocked until the newly published control-plane image passes the complete-set scan and promotion gate.
- **Next action:** Commit, push, merge, and monitor the application release.

#### Checkpoint 2026-09-13T12:29:53Z: application PR gates passed

- **Event:** Phase 3 implementation and pre-merge verification completed; release publication waits on human review.
- **Planner prediction:** A complete scanned application release must precede the Swarm volume removal.
- **Subagent claims:** Final architecture returned READY, focused security returned PASS, final quality judgment returned PASS, and PR #35 completed all six checks successfully.
- **Orchestrator finding:** The clean application delta is committed through `433099998459260dce9dee498b111d44fc47f4ba`. The initial CI failure was limited to a Docker-only OpenAPI test path and was corrected with a portable monorepo/container resolver; the rerun passed.
- **Independently verified facts:** Local Laravel, Go, Pint, Composer, OpenAPI, coverage and production-image checks passed as recorded in the Phase 2 checkpoint. Remote PR checks passed for PHPUnit, Pint, Go test, golangci-lint, edge integration and release automation. The branch is mergeable but review remains required.
- **Decision and impact:** Application code is eligible for merge and release. No Swarm storage removal begins until the new three-image release passes build, vulnerability/secret scans, promotion and tag verification.
- **Next action:** Human review and merge of PR #35.

### Phase 4 execution checkpoints

## Plan-variation ledger

### Variation V-001: empty tmpfs hides build-time Laravel directories

- **Baseline reference:** Phase 4 predicted retaining the existing Laravel storage tmpfs mounts unchanged.
- **Discovered evidence:** The first production runtime smoke returned 500 because mounting empty tmpfs at `storage` hid build-created `storage/framework/views` and related paths.
- **Decision:** The production entrypoint now recreates the exact writable Laravel directory tree before every role command and fails if creation is impossible.
- **Scope and downstream impact:** `docker-entrypoint.sh` and its isolated Pest test joined the application delta. The Swarm tmpfs design remains unchanged and becomes bootable without persistent mounts.
- **Approval:** This is a correctness correction within the approved stateless-runtime requirement; no new approval was required.
- **Resolution:** Verified in the Phase 2 checkpoint with a read-only production-image smoke.

### Variation V-002: private canned ACLs are incompatible with ACL-disabled S3

- **Baseline reference:** Phase 1 predicted private S3 visibility without prescribing request-level ACL behavior.
- **Discovered evidence:** Flysystem emits `x-amz-acl: private` by default, while Bucket Owner Enforced AWS buckets and compatible ACL-disabled providers reject ACL headers. An empty ACL value still serializes an empty header.
- **Decision:** A named AWS initialization middleware removes generated private ACLs before signing and transport, rejects public ACLs, grants, and ACL-management calls, and leaves bucket policy and IAM as the privacy boundary.
- **Scope and downstream impact:** The S3 driver registration, resolver checks, middleware, adapter tests, and Docker build environment joined the application delta. Deployment must use ACL-disabled private bucket policy rather than per-object ACLs.
- **Approval:** This is a compatibility and security correction within the approved private-S3 requirement; no new approval was required.
- **Resolution:** Verified in the Phase 1 checkpoint through real SDK command capture with no network.

### Variation V-003: generation-scoped two-hour privacy boundary

- **Baseline reference:** The baseline preserved 24-hour upload reuse and 24-hour artifact fetchability, treated upload and output expiry independently, and retained content-bearing generation rows after file pruning.
- **Discovered evidence:** The user requires one timer starting at generation acceptance for prompt, bound uploads, provider lifecycle content and generated output, followed by removal from S3 and the database with no recovery path. Inputs belong to one generation and must be supplied again after expiry. The user also confirmed one Contabo S3-compatible bucket partitioned by path rather than multiple storage destinations.
- **Decision:** Accept the product requirement and invalidate the prior retention implementation and gate package. Scope remains media generation only; chat persistence and future audio/video codecs are excluded. Exact erasure semantics remain blocked on the documented guarantee decision.
- **Scope and downstream impact:** Incremental schema changes, upload admission and binding, all lifecycle guards, hard deletion, late webhook handling, downloads, OpenAPI, directives, tests, release sequencing and the Swarm template must change. No backfill is needed because the stack has not been deployed.
- **Approval:** The product change and cross-repository scope are user-approved. Cryptographic-erasure, staging and key-loss trade-offs still require explicit approval.
- **Resolution:** Open; see the `2026-09-12T09:31:15Z` checkpoint and current snapshot.

### Variation V-004: ephemeral Redis owns cryptographic recoverability

- **Baseline reference:** The baseline stored plaintext application payloads and relied on database and S3 deletion at the retention boundary.
- **Discovered evidence:** PostgreSQL WAL/backups and S3 remnants can outlive a normal delete. A permanent wrapping key in the database, SOPS, Vault or standard KMS would preserve decryption capability beyond two hours.
- **Decision:** Encrypt durable generation content before storage and keep the only generation-level unwrapping key in dedicated volatile Redis with an absolute TTL, no persistence and no backups. Redis loss fails closed and may shorten active availability.
- **Scope and downstream impact:** Encryption envelopes, key-store configuration, generation guards, staged-upload rewrapping, runtime topology, failure tests and operational monitoring join the scope. Redis credentials remain deployment secrets, while generation keys never enter durable storage or logs.
- **Approval:** The user selected cryptographic inaccessibility and approved Redis as pure cache without persistence or backups.
- **Resolution:** Approved; staged-upload deadline semantics remain open.

### Variation V-005: reuse shared volatile Redis and approve staged-upload lifecycle

- **Baseline reference:** Variation V-004 proposed a dedicated volatile Redis and left staged uploads unresolved.
- **Discovered evidence:** The user confirmed the existing Redis is deliberately pure cache with no persistence or backups and accepted early active-data loss if keys disappear. The user approved a two-hour staging window followed by one-time binding and a fresh two-hour generation deadline.
- **Decision:** Reuse the shared Redis through an isolated key namespace or logical connection; do not add another Redis service. Store no media plaintext or durable key material there, and never refresh key TTL on read. Bind each staged upload to one generation only.
- **Scope and downstream impact:** Swarm needs Redis keyring configuration and an operational no-persistence prerequisite, not a new service. Application schema, admission, encryption and purge work remain unchanged in principle.
- **Approval:** Explicitly approved by the user on 2026-09-12.
- **Resolution:** Approved; implementation is unblocked.

### Variation V-006: one encrypted generation graph replaces file-level retention

- **Baseline reference:** The baseline used three image disk selectors, retained plaintext generation metadata, allowed upload reuse, signed storage disk/path parameters and pruned only file references.
- **Discovered evidence:** Those mechanics could not enforce the approved two-hour breach boundary across PostgreSQL backups, S3 remnants, losing attempts, provider events, delivery payloads or concurrent writers.
- **Decision:** Use one default private S3 disk and managed prefix; one immutable database deadline; staged upload keys rewrapped once under a generation key; encrypted content casts and object envelopes; HMAC lookup projections; opaque signed generation/artifact downloads; cascade hard deletion; and a content-free fenced object journal. Redis key expiry is the cryptographic boundary and physical deletion is reclamation.
- **Scope and downstream impact:** The final application delta adds one incremental migration, media crypto/key/journal services, lifecycle guards, recovery commands, log redaction, OpenAPI updates and extensive concurrency/security tests. No Go runtime behavior or future audio/video codec support changed. Swarm must later supply one S3 disk, the media prefix, lookup secret and shared volatile Redis while removing persistent artifact volumes.
- **Approval:** The user explicitly approved the two-hour generation policy, cryptographic inaccessibility, same shared volatile Redis, early key-loss risk, single-use staging and one Contabo bucket.
- **Resolution:** Implemented and independently verified in the 2026-09-13 Phase 2 checkpoint; final publication and Swarm adaptation remain open.

## Closure evidence

### Final outcome

### Quality and security evidence

### Operation record
