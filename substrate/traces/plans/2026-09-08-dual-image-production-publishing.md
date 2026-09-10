---
document_type: mycelium-plan
plan_id: 2026-09-08-dual-image-production-publishing
status: in-progress
created_at: 2026-09-08
planner: planner
baseline_version: 2
execution_owner: orchestrator
execution_started_at: 2026-09-09T12:16:05Z
last_updated_at: 2026-09-10
---

# Repository rename and dual-image production publishing

## Current execution snapshot

- **Status:** In progress after an approved post-closure ownership correction.
- **Baseline identity:** `2026-09-08-dual-image-production-publishing`, baseline version 2, planner handoff on 2026-09-08.
- **Execution baseline:** Commit `8360b2b7e4178fc6b538aab5b248ed3082c169d3` on `alpha`; post-closure extension starts from `be89332964978db8c738e84ba585df6fc93872d9`.
- **Active phase:** Post-closure correction: publish the first-party edge as the third coordinated image.
- **Last verified checkpoint:** Release `v1.0.0-alpha.4` published all three scanned images, then exact Swarm-envelope smoke testing identified and locally corrected missing Caddy XDG runtime paths on 2026-09-10 at 18:55:41Z.
- **Last successful checks:** Release and three-component Docker publish completed after one transient Docker Hub retry; all remote vulnerability and secret scans, complete-set promotion, notification, dispatch, and tag verification passed. The XDG correction passed edge integration, quality, and focused security gates.
- **Open blockers:** The XDG image-contract fix requires a new immutable alpha release before the Swarm template can advance from alpha.4.
- **Required approvals and gates:** The ownership correction is approved. The XDG follow-up must pass pull-request CI and publish a clean three-image release; Swarm must reference that verified release and remove its duplicate Caddyfile before merge.
- **Next action:** Publish the XDG correction, verify the next three-image alpha release, then finalize Swarm PR #69.

## Planner baseline

### Baseline revision history

- **Baseline version 1:** Proposed dual-image publication for the repository under its current `envai-api` identity, with production Dockerfiles colocated with their applications and a possible later Swarm integration.
- **Baseline version 2:** Incorporates the commissioning clarification that Envai API is a new platform layer, not a replacement for the existing Envai backend. Repository rename now precedes implementation, both production Dockerfiles live at repository root, package names derive from the final repository name, and any future deployment is isolated from the existing Envai product stacks.

### Problem statement

The repository implements a new API and agent-runtime layer that can serve the Envai end-user product and unrelated external products. It does not replace `1-1-1-envai-be`, and it must not inherit or overwrite that product's deployment topology merely because both names contain Envai.

The new layer has two independently deployable application planes, while the current Docker release workflow expects one nonexistent root Dockerfile and one GHCR package. Production needs two images built from the same release commit and carrying the same semantic version: a Laravel control-plane image and a Go execution-plane image. The workflow must build and scan both before adding any release tag to either package.

The repository must be renamed before image implementation and publication. This prevents the old repository identity from leaking into the Go module path, OCI metadata, GHCR packages, dispatch payloads, documentation, and future deployment names.

Publishing images is not deployment. The current `digitalygo/swarm` stacks `envai-alpha`, `envai-beta`, and `envai-main` belong to the existing Envai product and must remain untouched unless a later explicit integration decision says otherwise. This platform layer requires a distinct stack and service namespace.

### Research and evidence

- The commissioner explicitly confirmed that Envai API is a new provider layer for Envai and external projects, not a replacement for the existing Envai backend.
- `docs/envai-aaas-infra.md` defines Laravel and Go as separate deploys behind a separate edge while sharing Postgres and Redis.
- `apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md` keeps development Compose on the Sail image and requires Laravel to own migrations while Go connects through PgBouncer and never performs DDL.
- `apps/control-plane/docker/8.5/Dockerfile` is development-only: it does not copy application code, depends on bind mounts, contains development tooling, and runs `artisan serve`.
- `apps/execution-plane/Dockerfile` has a production final stage with a statically linked binary, a non-root user, port 8081, and no Go toolchain. Its production logic can move to a root production Dockerfile while its build context remains `apps/execution-plane`.
- Repository identity is hardcoded across the Go module and internal imports. A read-only search found 92 files containing `digitalygo/envai-api`, `github.com/digitalygo/envai-api`, or the current GHCR identity. Renaming is therefore a real codebase-wide identity migration, not only a GitHub setting change.
- `.github/workflows/docker-publish.yml` currently targets one root `./Dockerfile`. The live release `v1.0.0-alpha.1` reached this workflow and failed before build because that file does not exist.
- The current publish helper verifies and promotes one arbitrary image reference, but it does not implement pair-wide evidence validation or pair-wide preflight.
- Official `docker/build-push-action` inputs do not include top-level `push-by-digest`. Digest-only publishing must use the image exporter through `outputs`, as specified by the [Docker image and registry exporter documentation](https://docs.docker.com/build/exporters/image-registry/).
- GitHub job dependency semantics skip a dependent job if any required matrix leg fails, as specified by the [GitHub Actions workflow syntax documentation](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax).
- `composer validate --check-lock --strict` exits 2 because `apps/control-plane/composer.lock` is not synchronized with `composer.json`.
- `digitalygo/laravel-action-request` currently makes `laravel/boost` a production dependency. Its treatment is awaiting colleague clarification.
- No client expectation under `apps/control-plane/substrate/expectations/` defines deployment or container requirements.

### Hypotheses, decisions, and rationale

- **Planner prediction:** Rename the repository before Docker work. GitHub's redirect is useful for transition, but the local remote, Go module path, imports, docs, OCI metadata, workflow references, and future deployment identifiers should use the final canonical identity.
- **Planner prediction:** The final name must describe a reusable platform or agent API rather than an Envai frontend backend replacement. The exact name remains a human decision.
- **Planner prediction:** Derive flat package names from the final repository name: `ghcr.io/digitalygo/<final-repository-name>-control-plane` and `ghcr.io/digitalygo/<final-repository-name>-execution-plane`.
- **Planner prediction:** Two images are the correct unit because the planes have different runtimes, scaling models, permissions, ports, and failure domains. A combined image would weaken those boundaries.
- **Planner prediction:** Both packages receive exactly the same release version and source revision labels but different digests. The immutable deployment references are the component digest or `<version>-<12hex>` tag.
- **Planner prediction:** Put both production Dockerfiles at repository root as `Dockerfile.control-plane` and `Dockerfile.execution-plane`.
- **Planner prediction:** Move the production and development stages from `apps/execution-plane/Dockerfile` into root `Dockerfile.execution-plane`, then update development Compose to reference it while preserving build context `apps/execution-plane` and target `dev`. Do not duplicate the Go build logic in two Dockerfiles.
- **Planner prediction:** Keep `apps/control-plane/docker/8.5/Dockerfile` unchanged as the development Sail image. `Dockerfile.control-plane` is the separate production image.
- **Planner prediction:** Keep one `.dockerignore` in each application build context even though the Dockerfiles are at root. Never send `.env`, `.git`, local dependencies, tests, caches, or generated artifacts to BuildKit.
- **Planner prediction:** Caddy remains a separate stock image and is not published by this repository.
- **Planner prediction:** Build and scan the two components in parallel, then promote both serially in one job. Serial promotion reduces mutation races and permits a complete two-package preflight. GHCR has no cross-package transaction, so a registry error during promotion can still leave a partial but fully scanned tag set.
- **Planner prediction:** Never roll back tags automatically after partial promotion. Record component state and retry promotion against the same verified digest artifacts.
- **Planner prediction:** The Laravel image uses a reviewed digest-pinned official PHP 8.5 Apache base, serves only `public/` on port 80, runs as `www-data`, includes only required PHP extensions, enables OPcache, and uses `tini` for signal handling. This preserves the documented `control-plane:80` contract.
- **Planner prediction:** Composer dependencies and Vite assets are built in separate stages with lockfile-frozen installs. No build credential, `.env`, application key, or provider token is persisted in any layer.
- **Planner prediction:** One control-plane image supports `app`, `queue-worker`, `scheduler`, and one-shot `migrate` services through explicit deployment commands. It never migrates or seeds automatically during normal startup.
- **Planner prediction:** Do not copy sibling-only Passport, Horizon, Reverb, Nightwatch, Deno, LibreOffice, FFmpeg, Java, MySQL, editor, Xdebug, PCOV, or permissive `--ignore-platform-reqs` behavior.
- **Planner prediction:** A release-eligible `build:` commit after `v1.0.0-alpha.1` should produce `v1.0.0-alpha.2` under the current in-flight prerelease algorithm. The old release remains untouched because its source commit cannot contain the new Dockerfiles.
- **Planner prediction:** Any future Swarm work creates a distinct stack for this platform layer. It does not replace or rename `envai-alpha`, `envai-beta`, `envai-main`, or their `1-1-1-envai-be` services.

### Planned phases

#### Phase 1: rename the repository and stabilize its identity

- **Objective:** Establish the final canonical identity before Docker packages, source labels, and deployment references exist.
- **Planner predictions:** GitHub repository rename preserves repository history, branches, releases, and redirects, but the codebase must intentionally update the Go module and hardcoded references. The existing release `v1.0.0-alpha.1` remains part of release history under the renamed repository.
- **Proposed steps:**
  1. Select and approve the final repository name and corresponding package base names.
  2. Inventory GitHub Actions secrets, environments, branch protections, package permissions, webhooks, app installations, fine-grained token access, and external links before rename.
  3. Rename the GitHub repository, update the local `origin` to the canonical URL, and verify fetch and push without relying on redirects.
  4. Change `apps/execution-plane/go.mod` and every internal Go import from the old module path to the final path in one mechanical identity change.
  5. Update authoritative repository documentation, badges, source links, CI references, dispatch payload expectations, and repository catalog entries. Preserve historical trace text where rewriting it would falsify past evidence.
  6. Search for the old identity again and classify every remaining occurrence as historical evidence, intentional compatibility reference, or defect.
  7. Run all Go, Laravel, Python release, and workflow validation before beginning Docker implementation.
- **Predicted verification:** GitHub repository metadata inspection, canonical remote check, old-name search, `go list ./...`, `go test -race ./...`, golangci-lint, Laravel tests, Pint, Python release tests, Actionlint, and a no-release verification for the identity-only commit when its Conventional Commit type is non-releasing.
- **Completion criterion:** The final repository name is canonical across GitHub, local Git, Go module imports, active docs, workflows, and integration payloads; CI passes; remaining old-name references are only explicit historical evidence.

#### Phase 2: reconcile production dependencies and image contracts

- **Objective:** Remove known dependency ambiguity before baking production artifacts.
- **Planner predictions:** `composer.lock` requires a metadata update caused by the `ext-gd` change. The resulting lock diff should be narrow. The transitive `laravel/boost` production dependency requires explicit acceptance or a separately approved upstream correction.
- **Proposed steps:**
  1. Reconcile `composer.lock` using Composer without broad dependency upgrades and inspect the full lock diff.
  2. Run strict Composer validation and a production `composer install --no-dev` dry build on the target PHP platform without `--ignore-platform-reqs`.
  3. Incorporate the colleague's decision about Laravel Boost and verify that the resulting production dependency graph is intentional.
  4. Resolve and record digest pins for PHP, Composer, Bun, Go, Alpine, and any new actions used by the workflow.
  5. Freeze final component names, contexts, root Dockerfile paths, ports, runtime users, OCI labels, and supported architecture as `linux/amd64`.
- **Predicted verification:** `composer validate --check-lock --strict`, `composer install --no-dev --dry-run`, lock diff inspection, production package audit, and registry manifest inspection for each proposed base digest.
- **Completion criterion:** Composer validation passes, no unexplained dependency drift exists, Boost production treatment is resolved, and all image contracts and supply-chain pins are recorded.

#### Phase 3: build production images from root Dockerfiles

- **Objective:** Produce two immutable, secret-free images from clearly named root Dockerfiles without changing the development architecture.
- **Planner predictions:** New root files are `Dockerfile.control-plane` and `Dockerfile.execution-plane`. New context filters are `apps/control-plane/.dockerignore` and `apps/execution-plane/.dockerignore`. Production support files may live under `apps/control-plane/docker/production/`. `apps/execution-plane/Dockerfile` is removed after its stages move to the root file, and `compose.yaml` is updated to reference `../../Dockerfile.execution-plane` while retaining `apps/execution-plane` as build context.
- **Proposed steps:**
  1. Move the existing Go builder, development, and runtime stages into root `Dockerfile.execution-plane` without changing their observable behavior.
  2. Update both `gateway` and `gateway-dev` Compose definitions to use the root execution-plane Dockerfile while preserving contexts, targets, commands, and caches.
  3. Implement root `Dockerfile.control-plane` with separate vendor, asset, extension, and runtime stages.
  4. Install the minimum extensions required by Composer and exercised behavior, including PostgreSQL PDO, GD with required formats, Redis, mbstring, intl, zip, pcntl, and OPcache.
  5. Configure Apache to serve only `public/`, preserve authorization headers, emit logs to stdout and stderr, and run under the non-root runtime user on port 80.
  6. Create writable runtime directories with least privilege while keeping application and vendor code root-owned and read-only.
  7. Define explicit app, worker, scheduler, and migration commands without automatic migrations or seeding.
  8. Add OCI source, revision, version, title, and description labels to both images.
  9. Add context-specific ignore files and prove `.env`, auth files, caches, local dependencies, and repository metadata are excluded.
- **Predicted verification:** `docker compose config`; development gateway and gateway-dev builds; production builds with `docker buildx build --file Dockerfile.control-plane apps/control-plane` and `docker buildx build --file Dockerfile.execution-plane apps/execution-plane`; image history, label, user, entrypoint, file, and installed-tool inspection.
- **Completion criterion:** Both root Dockerfiles build from their app-local contexts, existing development workflows remain valid, final images run as non-root, and no secret or development artifact is embedded.

#### Phase 4: implement pair-gated publication

- **Objective:** Publish untagged digests in parallel and add tags only after both image scans pass.
- **Planner predictions:** `.github/workflows/docker-publish.yml`, `.github/scripts/docker-publish.py`, and `.github/scripts/tests/test_docker_publish.py` change. Existing release, trigger-build, Renovate, and per-plane CI workflows remain unchanged except where script compilation wiring is strictly necessary.
- **Proposed steps:**
  1. Replace the single root Dockerfile gate with validation of `Dockerfile.control-plane`, `Dockerfile.execution-plane`, and the fixed package mapping derived from the final repository name.
  2. Add a `build-scan` matrix with `fail-fast: false` for control plane and execution plane. Each leg checks out the exact release SHA, uses its app-local context, root Dockerfile, component-specific cache scope, and `outputs: type=image,name=<package>,push-by-digest=true,name-canonical=true,push=true`.
  3. Verify each remote digest as a single `linux/amd64` image, run independent blocking Trivy vulnerability and secret scans, and upload a short-lived evidence artifact containing component, package, release, full SHA, and digest.
  4. Make one serial `promote` job depend on the complete matrix. Reject missing, duplicate, malformed, or cross-release evidence before any tag mutation.
  5. Compute release alias eligibility once inside a repository-wide promotion concurrency boundary.
  6. Preflight immutable pins on both packages. Promote version and immutable tags for both packages, followed by eligible rolling aliases, verifying every remote tag against its scanned digest.
  7. Dispatch to Swarm once only after both promotions complete, including both package and digest references. Keep KChat notification on `always()` with component-specific outcome data.
  8. Preserve idempotent retry against the same digests and make partial promotion visible without destructive rollback.
- **Predicted verification:** Actionlint, YAML parsing, Python compilation, and tests covering both evidence records, either-leg failure, missing artifact, mismatched SHA or release, authorization or network lookup failure, immutable-pin conflict, partial promotion, idempotent retry, and alias eligibility. Executable Python delta coverage remains between 80% and 100%.
- **Completion criterion:** Tests prove that neither package is tagged if either build or scan fails, both packages receive identical tag sets after success, dispatch happens once after complete promotion, and failure notification identifies the affected component.

#### Phase 5: run local production smokes

- **Objective:** Prove the final images perform their production roles without development mounts or toolchains.
- **Planner predictions:** Ephemeral Postgres, PgBouncer, and Redis resources are required for meaningful smokes and must be removed when testing completes.
- **Proposed steps:**
  1. Start disposable dependencies with isolated names and ports.
  2. Run the control-plane migration as a one-shot command, then start the app with runtime-only secrets and verify `/up` plus representative authenticated and image-format paths.
  3. Start queue-worker and scheduler commands separately, verify readiness and SIGTERM behavior, and enforce worker timeout below queue `retry_after` with sufficient shutdown grace.
  4. Start the execution plane as its non-root user with PgBouncer, Redis, and JWKS connectivity; verify `/health`, database role restrictions, cancellation, and SIGTERM shutdown.
  5. Verify there are no automatic migrations or seeds on app or gateway startup.
  6. Stop and remove all disposable resources.
- **Predicted verification:** HTTP probes, process and user inspection, migration exit status, queue test job, scheduler process check, gateway health and integration tests, log inspection, and cleanup verification.
- **Completion criterion:** Both images run their intended roles from immutable content, pass health and shutdown checks, respect migration ownership, and leave no test resource running.

#### Phase 6: publish and verify the alpha image pair

- **Objective:** Exercise the complete remote build, scan, promotion, notification, and dispatch chain under the final repository identity.
- **Planner predictions:** A release-eligible `build:` commit on `alpha` creates `v1.0.0-alpha.2`. Both final-name packages receive matching version and pin tags only after both remote scans pass.
- **Proposed steps:**
  1. Run repository tests, Actionlint, Dockerfile linting, both local image builds, differential coverage, the hybrid quality gate, and a focused security review.
  2. Commit with a release-eligible Conventional Commit, push through the approved branch process, and monitor every Release and Docker publish job to completion.
  3. Verify both GHCR package associations, visibility, digest ownership, OCI labels, tag sets, and equality with the digests scanned in the run.
  4. Verify a single successful Swarm dispatch and KChat outcome without claiming that deployment occurred.
  5. Record live evidence and limitations in the execution ledger and final operation record.
- **Predicted verification:** Green GitHub Actions runs, two remote digest inspections through Crane, Trivy step results, exact tag-to-digest checks, notification result, dispatch result, and clean local worktree.
- **Completion criterion:** `v1.0.0-alpha.2` publishes a fully verified control-plane and execution-plane image pair with no pre-scan tags and no unresolved blocking quality or security finding.

#### Phase 7: prepare a distinct production deployment

- **Objective:** Convert the published pair into a safe rollout for the new platform layer without altering the existing Envai backend product.
- **Planner predictions:** This phase changes `digitalygo/swarm`, not this repository, and cannot start without explicit cross-repository approval. It creates a new stack and service namespace derived from the final repository or platform name. Existing Envai product stacks and `1-1-1-envai-be` services remain intact.
- **Proposed steps:**
  1. Design a separate stack for control plane, queue worker, scheduler, migration job, execution gateway, edge routing, PgBouncer, Redis, and Postgres roles.
  2. Consume immutable component digests or version-SHA tags as one release pair.
  3. Run migration once before application rollout, then deploy Laravel and Go independently behind the edge.
  4. Configure secrets, healthchecks, resource limits, logging rotation, capability drops, read-only filesystems where compatible, update order, rollback, and gateway drain behavior.
  5. Expose the platform to Envai and external consumers through an explicit integration boundary rather than treating it as the existing Envai backend.
  6. Validate edge routes so streaming never traverses PHP.
- **Predicted verification:** Swarm config validation, Renovate ownership, isolated staging deployment, migration and rollback rehearsal, edge route probes, SSE tests, auth and JWKS tests, healthchecks, and observed service stability before production promotion.
- **Completion criterion:** A separately approved, distinctly named deployment consumes both verified image digests as one coordinated platform release and passes production readiness checks without changing the existing Envai application stack.

## Execution ledger

### Ledger rules

The orchestrator appends only independently verified material checkpoints. Planner predictions remain frozen at baseline version 2. Any scope, behavior, or file-set deviation is recorded in the plan-variation ledger and follows the applicable approval gate.

### Phase 1 execution checkpoints

#### Checkpoint 2026-09-09T12:16:05Z: execution baseline blocked on repository name

- **Event:** Execution started for phase 1 but cannot perform the repository rename until the final name is provided.
- **Planner prediction:** Repository rename precedes Docker and GHCR work, and package names derive from the final canonical repository name.
- **Subagent claims:** None.
- **Orchestrator finding:** The user approved execution and explicitly accepted Laravel Boost for production but did not provide the final repository name.
- **Independently verified facts:** `chezmoi update --force` exited 0; local and remote default branch are both `alpha`; `HEAD` is `8360b2b7e4178fc6b538aab5b248ed3082c169d3`; the only untracked task artifact is this living plan; a workspace status record was written under the gitignored status directory.
- **Decision and impact:** Accept Laravel Boost as an intentional production dependency. Preserve the phase order and block before any repository, code, workflow, or remote change because package and module identities depend on the missing name.
- **Next action:** Human provides the final repository name.

#### Checkpoint 2026-09-09T13:25:08Z: canonical identity migration completed

- **Event:** Phase 1 completed after the remote rename and active-code identity migration.
- **Planner prediction:** The canonical remote, Go module path, active imports, documentation, and future package identity use the final repository name before Docker work starts.
- **Subagent claims:** The remote was updated and synchronized; 91 tracked files changed only for module, import, package-documentation, and directive identity references; all Go checks passed.
- **Orchestrator finding:** Local `origin` now targets `https://github.com/digitalygo/1-1-5-envai-aaas.git`; active Go code and the infrastructure directive use the new canonical identity; historical traces remain unchanged; the local repository catalog now distinguishes EnvAI AaaS from the existing EnvAI product.
- **Independently verified facts:** Local `alpha` matched `origin/alpha` at baseline `8360b2b7e4178fc6b538aab5b248ed3082c169d3`; `go list ./...`, `gofmt -l`, `go vet ./...`, and `go test -race ./...` passed; no old identity remains outside historical traces and ignored scratch files; `git diff --check` passed; quality-gate verdict PASS.
- **Decision and impact:** Accept canonical repository name `1-1-5-envai-aaas` and package bases `1-1-5-envai-aaas-control-plane` and `1-1-5-envai-aaas-execution-plane`. Advance to dependency and image-contract reconciliation without pushing an intermediate release-triggering commit.
- **Next action:** Reconcile `composer.lock`, retain the accepted Laravel Boost dependency, and resolve production build pins.

### Phase 2 execution checkpoints

#### Checkpoint 2026-09-09T13:31:08Z: dependency decisions reconciled

- **Event:** Composer lock metadata was synchronized and Laravel Boost was accepted; supply-chain pin selection remains open.
- **Planner prediction:** The stale lock resulted from the existing `ext-gd` platform requirement and should require no package-version drift.
- **Subagent claims:** `composer update --lock --no-install --no-scripts` changed only the content hash and added `ext-gd` to the lock platform section; Laravel Boost remains v2.4.5.
- **Orchestrator finding:** Exact diff inspection confirmed no dependency version or package metadata change.
- **Independently verified facts:** `composer validate --check-lock --strict` passed; `composer install --no-dev --dry-run --no-scripts` passed; `git diff --check` passed; quality-gate verdict PASS with no blocking finding.
- **Decision and impact:** Accept Laravel Boost as requested and retain it in the production dependency graph. Carry base-image and action digest resolution into the production-image implementation before phase 2 closure.
- **Next action:** Create the implementation branch and build both root production Dockerfiles with reviewed immutable base pins.

#### Checkpoint 2026-09-09T19:43:41Z: image contracts and immutable pins completed

- **Event:** Phase 2 completed when the production Dockerfiles resolved all base images and fetched extension sources to immutable digests or hashes.
- **Planner prediction:** Production builds use reviewed, readable tag-plus-digest bases and frozen application dependency locks.
- **Subagent claims:** PHP 8.5 CLI and Apache, Composer 2.10.3, Bun 1.4.2 Alpine, Go 1.26.6 Alpine, Alpine 3.24, and Redis 6.3.0 source were pinned; both image builds succeeded.
- **Orchestrator finding:** Both Dockerfiles contain immutable base digests, the Redis source archive is hash-verified, Composer and Bun use frozen lockfiles, and no permissive platform bypass exists.
- **Independently verified facts:** Both final production images and the Go development target built successfully for `linux/amd64`; image labels expose the expected source, revision, version, title, and description.
- **Decision and impact:** Close phase 2 and retain these pins as the build baseline for remote Trivy evaluation. Base updates remain Renovate-managed follow-up work.
- **Next action:** Complete phase 3 runtime verification and gates.

### Phase 3 execution checkpoints

#### Checkpoint 2026-09-09T19:43:41Z: production image pair completed

- **Event:** Phase 3 completed through a three-member backend race, independent verification, quality gate, and focused security review.
- **Planner prediction:** Root `Dockerfile.control-plane` and `Dockerfile.execution-plane` build from app-local contexts, keep Sail unchanged, preserve the Go dev target, and produce non-root production runtimes.
- **Subagent claims:** Candidate B produced two working images with role-aware control-plane startup and health, immutable supply-chain pins, and context hygiene; candidate A changed the Go context and control port; candidate C produced no implementation.
- **Orchestrator finding:** Candidate A was eliminated for violating the app-local Go context and port 80 contract; candidate C failed cleanly; solution-architect selected B after queue, migration, Composer-script, OCI-label, and execution-health corrections. The winner was merged as `2ca0ee3`, and all race worktrees, branches, containers, networks, and volumes were removed.
- **Independently verified facts:** `docker compose config`, shell syntax, three Buildx builds, Compose gateway builds, Go tests in the dev image, image metadata and content inspection, migration, `/up`, `/health`, worker, scheduler, healthcheck, extension, GD format, and secret/toolchain absence checks passed. Control image runs as `www-data` on port 80 and is 234,091,570 bytes; execution image runs as `gateway` on port 8081 and is 18,216,982 bytes. Quality-gate verdict PASS and focused security verdict PASS.
- **Decision and impact:** Adopt candidate B. Queue defaults guarantee retry-after 240 exceeds worker timeout 180; migration is explicit and non-interactive; no normal role migrates or seeds. Image publication can now target the two root Dockerfiles.
- **Next action:** Implement pair-gated publication without changing the verified image contracts.

### Phase 4 execution checkpoints

#### Checkpoint 2026-09-09T20:25:29Z: pair-gated publication completed

- **Event:** Phase 4 completed through a three-member backend race, correction cycle, independent verification, quality gate, and focused security review.
- **Planner prediction:** Two build and scan legs run in parallel, while one serial promotion validates both evidence artifacts and creates no tags unless both scans pass.
- **Subagent claims:** Candidate A and candidate C implemented the workflow and helper; candidate B failed without changes. Both completed candidates reported passing tests and near-complete helper coverage.
- **Orchestrator finding:** Candidate A was eliminated because checkout followed artifact download and could delete promotion evidence, and because it retained a dead single-image CLI. Solution-architect selected candidate C after requiring stricter registry error parsing, complete coordinate validation before registry access, stateful registry tests, truthful dispatch failure, component status evidence, canonical artifact pins, and workflow regression tests. All corrections were applied before merge as `5c2b333`.
- **Independently verified facts:** Actionlint and YAML parsing passed; Python compilation passed; 181 tests passed; focused Docker-publish tests passed; helper coverage reached 97% over 346 statements; `git diff --check` passed. Tests prove pair validation, explicit registry absence versus auth and network failure, no mutation on second-component pin collision, deterministic promotion order, idempotent retry, partial failure reporting, workflow checkout and artifact order, matrix gating, correct digest exporter, component status reporting, dispatch gating, and always-run notification. Quality-gate verdict PASS and focused security verdict PASS.
- **Decision and impact:** Adopt the corrected candidate C. GHCR cannot provide cross-package transactional tagging, but both images are built and scanned before any tag, immutable pins are preflighted across the pair, successful build evidence is retained for failed-job retry, and no deployment dispatch occurs from partial promotion.
- **Next action:** Run cumulative repository and production-image verification before publishing the alpha pair.

### Phase 5 execution checkpoints

#### Checkpoint 2026-09-09T20:37:52Z: cumulative local verification completed

- **Event:** Phase 5 completed with the repository's declared test commands and production runtime smokes.
- **Planner prediction:** Both immutable images and all application planes remain healthy after the packaging and publication changes, and temporary resources are removed.
- **Subagent claims:** The selected image candidate passed app, worker, scheduler, migrate, and gateway behavior before merge.
- **Orchestrator finding:** The cumulative delta contains only the canonical identity migration, lock metadata alignment, root production images, pair-gated workflow and helper, tests, directive identity, Compose Dockerfile references, and living plan.
- **Independently verified facts:** `make up`, `make test`, and `make pint` completed successfully; Go tests passed; Laravel reported 1,968 passing tests and 6,106 assertions with one non-blocking risky signal; Pint passed. The full production Buildx and disposable Postgres, Redis, migration, HTTP, worker, scheduler, extension, image-content, and non-root checks passed earlier on the same image implementation. `make down` stopped all services, and no test container or network remains running.
- **Decision and impact:** Local verification is sufficient to advance to remote CI and GHCR validation. Existing named development volumes were preserved because their pre-task ownership could not be proven ephemeral.
- **Next action:** Publish the topic branch and use the pull-request path required by repository policy.

### Phase 6 execution checkpoints

#### Checkpoint 2026-09-09T20:42:49Z: pull request green and awaiting review

- **Event:** Topic branch publication and pull-request CI completed, but protected-branch review blocks merge.
- **Planner prediction:** The topic branch follows the pull-request process and must pass all repository CI before release creation.
- **Subagent claims:** All five checks passed; merge state is blocked only by required review.
- **Orchestrator finding:** Pull request #30 targets `alpha`, requests review from `LorenzoCamporesi`, and has no review yet. The merge state is `BLOCKED` with `REVIEW_REQUIRED`.
- **Independently verified facts:** Control plane Pint and PHPUnit, execution plane golangci-lint and Go test, and release automation Python checks are all `SUCCESS` and terminal. The PR URL is `https://github.com/digitalygo/1-1-5-envai-aaas/pull/30`.
- **Decision and impact:** Do not bypass branch protection. Pause before merge and release until the required human review is recorded.
- **Next action:** A reviewer approves pull request #30; orchestrator then merges and watches Release plus Docker publish to completion.

#### Checkpoint 2026-09-09T20:54:37Z: CI-only test race corrected

- **Event:** A documentation-only follow-up reran CI and exposed the same pre-existing scheduler test race twice; a narrow test synchronization correction was completed.
- **Planner prediction:** The full Go race suite must remain green before release.
- **Subagent claims:** `TestBackgroundAdmissionBlocksPromotionUntilDurable` observed the intentional gap between removal from the running map and the later `bgActive` decrement. Waiting for both conditions removes the race without changing production code.
- **Orchestrator finding:** `bgScheduler.execute` deletes the running entry, unlocks, enqueues the terminal background outcome, and only then decrements `bgActive`; the prior test predicate could therefore finish too early under CI load.
- **Independently verified facts:** The first PR revision passed all checks; the subsequent revision and one failed-job rerun both failed only at `background_quality_test.go:206` with `bgActive=1`. After the correction, the target test passed 200 race-enabled repetitions, the full `go test -race ./...` suite passed, `gofmt` and `git diff --check` passed, and quality-gate verdict was PASS.
- **Decision and impact:** Accept the stricter test wait because it preserves and strengthens the accounting assertion without changing runtime behavior. Push the correction, rerun PR checks, and retain the separate human-review gate.
- **Next action:** Commit and push the test correction, then wait for all five PR checks and required review.

#### Checkpoint 2026-09-09T22:39:00Z: live scan gate blocked vulnerable images safely

- **Event:** Pull request #30 merged, Release run `34405022734` succeeded and created `v1.0.0-alpha.2`, then Docker publish run `34405278874` blocked both images during vulnerability scanning.
- **Planner prediction:** Both untagged digests are scanned before pair promotion, and any component failure prevents all image tags and deployment dispatch.
- **Subagent claims:** Control plane contained fixable Guzzle and CommonMark advisories; execution plane contained fixable OpenSSL, pgx, x/crypto, and x/text advisories. Promote and dispatch were skipped.
- **Orchestrator finding:** The gate behaved as designed. No release tag was attached to either package, no partial pair was promoted, and no Swarm dispatch occurred. KChat notification completed.
- **Independently verified facts:** Release run `34405022734` passed all jobs and published `v1.0.0-alpha.2`. Docker publish run `34405278874` validated and built both components, failed both vulnerability scans, skipped secret scans, evidence promotion, and dispatch, and finished with failure notification.
- **Decision and impact:** Keep the blocking security policy and update vulnerable runtime dependencies rather than weakening Trivy. A new release is required because the immutable source commit for `v1.0.0-alpha.2` must remain unchanged.
- **Next action:** Apply targeted dependency and runtime-package fixes, verify clean images locally, and publish through a follow-up pull request.

#### Checkpoint 2026-09-09T22:39:00Z: vulnerability remediation verified locally

- **Event:** All fixable HIGH and CRITICAL findings reported by the live run were remediated without broad application changes.
- **Planner prediction:** A blocked alpha is corrected through a release-eligible follow-up commit and a new immutable prerelease.
- **Subagent claims:** Composer updated four related packages; Go updated pgx and required transitive modules while eliminating x/crypto from the binary; Alpine upgraded OpenSSL to 3.5.8-r0.
- **Orchestrator finding:** The Composer lock changes are limited to Guzzle, Promises, PSR-7, and CommonMark. Go module changes are limited to pgx and the required `golang.org/x` graph. The execution Dockerfile adds only fail-closed Alpine package upgrade behavior.
- **Independently verified facts:** Composer validation, production audit, and install dry-run passed; Go module verification, vet, formatting, and full race tests passed; production images rebuilt; binary build information contains pgx 5.9.0 and no x/crypto; Alpine contains libcrypto3 and libssl3 3.5.8-r0; local Trivy 0.69.3 reports zero findings for both OS and language targets; `make test` passed Go and 1,968 Laravel tests with 6,106 assertions and one non-blocking risky signal; Pint passed; quality-gate verdict PASS; focused security verdict PASS; all ephemeral verification resources were removed.
- **Decision and impact:** Proceed with a new `v1.0.0-alpha.3` candidate. Do not reuse or mutate the failed alpha.2 release.
- **Next action:** Commit the security remediation and ledger, open the follow-up pull request, and monitor CI before merge.

#### Checkpoint 2026-09-10T08:22:22Z: alpha image pair published and verified

- **Event:** Phase 6 completed after pull request #31, release creation, dual-image remote scans, serial promotion, notification, dispatch, and tag verification all succeeded.
- **Planner prediction:** The remediated follow-up produces `v1.0.0-alpha.3` and promotes matching tag sets only after both image scan pairs pass.
- **Subagent claims:** Release and Docker publish workflows completed successfully with both matrix components, promotion, dispatch, and notification green.
- **Orchestrator finding:** The release pair is complete and remotely addressable by exact version, immutable version-SHA pin, channel alias, and digest. The dispatch triggered a successful Renovate run in `digitalygo/swarm` but did not deploy or alter an existing stack.
- **Independently verified facts:** Release run `34417961516` passed all six jobs and created `v1.0.0-alpha.3` at commit `7e33c86f7dd2e58b54e779322c1c62f47336f013`. Docker publish run `34418141096` passed validation, both parallel build-and-scan legs, serial promotion, dispatch, and KChat notification. Control-plane vulnerability and secret scans passed for `sha256:02c07aa595fdd2020e0d0c4110791b004b2a3330194d3a47ee91e5ddcd125960`; execution-plane scans passed for `sha256:fb93f20a1758e5c2d025766cb76c70e13644ee0a461769c6c27e6eb6d8622658`. GHCR API inspection verified each digest owns tags `1.0.0-alpha.3`, `1.0.0-alpha.3-7e33c86f7dd2`, and `alpha`. Swarm dispatch logged success and downstream run `34418644751` completed successfully.
- **Decision and impact:** Close image-publication execution as successful. Retain alpha.2 as an intentionally failed security-gate release and consume alpha.3 or its immutable digests for deployment.
- **Next action:** Close the living plan and update the canonical CI operation record.

### Phase 7 execution checkpoints

#### Checkpoint 2026-09-10T08:22:22Z: deployment phase deferred by scope boundary

- **Event:** Phase 7 was not started because it requires separate cross-repository approval.
- **Planner prediction:** Envai AaaS receives a distinct deployment stack and never replaces the existing Envai backend or its `envai-alpha`, `envai-beta`, and `envai-main` stacks.
- **Subagent claims:** None.
- **Orchestrator finding:** Image publication dispatched Renovate successfully, but the current Swarm repository contains no Envai AaaS service definitions and no deployment change was authorized in this task.
- **Independently verified facts:** No file in `digitalygo/swarm` was modified by this execution. The downstream repository-dispatch run completed successfully without constituting deployment evidence.
- **Decision and impact:** Defer production deployment to a new explicitly approved task and treat phase 7 as out of scope for this completed publication plan.
- **Next action:** None within this plan.

### Post-closure edge ownership checkpoints

#### Checkpoint 2026-09-10T16:41:11Z: first-party edge ownership correction approved

- **Event:** The completed two-image plan was reopened for a related ownership correction before the Swarm stack was merged.
- **Planner prediction:** The original baseline treated Caddy as a stock deployment image and kept its configuration outside the application images.
- **Subagent claims:** None.
- **Orchestrator finding:** `infra/edge/Caddyfile` is already the directive-owned routing source of truth. Copying it into Swarm would create a second first-party routing implementation with independent release history.
- **Independently verified facts:** The Envai AaaS directive names `infra/edge/Caddyfile` as the source of truth; the unmerged Swarm PR contains a duplicate Caddyfile with different listener and upstream literals; the existing release helper and workflow are fixed to exactly two components.
- **Decision and impact:** Publish a third `1-1-5-envai-aaas-edge` image under the same version and complete-set gate. Parameterize the canonical Caddyfile for local and Swarm runtime values. Swarm retains only the compose image reference and environment-specific values.
- **Next action:** Implement and verify the edge image, three-component publication, and Swarm ownership correction in that order.

#### Checkpoint 2026-09-10T17:58:27Z: first-party edge and three-image gate completed locally

- **Event:** Edge ownership implementation completed after a backend race, architecture adjudication, security correction, deterministic verification, quality gate, and focused security review.
- **Planner prediction:** The canonical Caddyfile becomes a parameterized first-party image and the fixed release component set expands to three without weakening scan or promotion guarantees.
- **Subagent claims:** Candidate A completed packaging, integration tests, and three-component workflow behavior. Candidate B remained incomplete and candidate C retained integration failures. The initial official Caddy binary carried 17 fixable HIGH or CRITICAL findings.
- **Orchestrator finding:** Candidate A was selected and corrected to redact signed URL query credentials from JSON logs and test the exact hardened default and Swarm runtime envelopes. Local Trivy evidence then required replacing the upstream Caddy binary with a source build using Go 1.26.6 and patched module floors.
- **Independently verified facts:** `make test-edge` passed default and Swarm listeners, route ownership, early SSE flushing, upstream outage health, GET and POST legacy rejection, non-root read-only capability constraints, query redaction with unchanged upstream forwarding, listener closure, JSON logs, health and SIGTERM. Edge Go module verification, vet, test, build and formatting passed. Actionlint, YAML, Python compilation and Compose config passed. All 195 Python tests passed and `docker-publish.py` coverage reached 97%. The patched edge scan reported zero blocking vulnerability and secret findings. Quality-gate verdict PASS and focused security verdict PASS.
- **Decision and impact:** Use the custom Caddy build and preserve fail-closed scans. The release unit is now control-plane, execution-plane and edge, with complete-set evidence validation and immutable-pin preflight before serial promotion.
- **Next action:** Push the implementation PR, pass reusable edge CI, merge through review, and verify the next alpha release remotely before changing Swarm image references.

#### Checkpoint 2026-09-10T18:55:41Z: alpha.4 published and XDG runtime follow-up verified

- **Event:** The first three-image release completed, and downstream Swarm-envelope testing found a non-fatal image runtime-path omission that requires a follow-up release.
- **Planner prediction:** The next alpha release publishes all three images under one verified component set before Swarm references the edge image.
- **Subagent claims:** Release `v1.0.0-alpha.4` succeeded after rerunning a transient Docker Hub failure. Exact edge runtime testing then observed Caddy attempting `/.config/caddy` and `/.local/share/caddy` on a read-only root.
- **Orchestrator finding:** Docker publish attempt 1 failed only while Docker Hub returned HTTP 500 for control-plane base authentication; attempt 2 succeeded without code changes. The custom Alpine edge runtime did not inherit the official image's XDG environment, so writable `/config` and `/data` mounts were unused.
- **Independently verified facts:** Release run `34504155721` passed and created alpha.4. Docker publish run `34504468512` attempt 2 passed all three build and scan legs, promotion, dispatch, and notification. GHCR tags were verified for control digest `sha256:adcd4cc1053b8ffa90faa1929fc4f6a195ac51122b3d508a3c5534e82f0276f1`, execution digest `sha256:1bdfe49544e5d846f7b60beee73a555eb1ea5c8c1ed36d0f24fa0ee58588e9bd`, and edge digest `sha256:be8476b194bb25b579386aa983aebc021db500ffa2ae23ae5ec870b8e8fbec81`. The image fix sets `HOME=/tmp`, `XDG_CONFIG_HOME=/config`, and `XDG_DATA_HOME=/data`; default and Swarm hardened integration tests report no fallback or read-only warnings. Quality-gate verdict PASS and focused security verdict PASS.
- **Decision and impact:** Do not patch deployment environment to compensate for an image contract defect. Publish a new release with self-contained Caddy runtime defaults, then point Swarm at that release.
- **Next action:** Open and merge the XDG follow-up PR, monitor the three-image publication, and update Swarm only after remote verification.

## Plan-variation ledger

### Variation V-001: preserve app-local contexts with root Dockerfiles

- **Baseline reference:** Phase 3 predicted root Dockerfiles with application-local build contexts.
- **Discovered evidence:** One race candidate changed the Go context to repository root; the selected candidate proved Compose and Buildx support the root file through `../../Dockerfile.execution-plane` while retaining `apps/execution-plane` as context.
- **Decision:** Reject the root-context variant and preserve the baseline contract.
- **Scope and downstream impact:** `compose.yaml` changes only Dockerfile paths; application contexts and ignore boundaries remain local.
- **Approval:** Covered by the user's explicit root-Dockerfile requirement and existing infrastructure directive.
- **Resolution:** Phase 3 checkpoint at 2026-09-09T19:43:41Z.

### Variation V-002: security gate required a follow-up alpha

- **Baseline reference:** Phase 6 predicted the first complete pair at `v1.0.0-alpha.2`.
- **Discovered evidence:** Remote Trivy scans found fixable HIGH and CRITICAL vulnerabilities in both images after digest publication and before tagging.
- **Decision:** Preserve fail-closed scanning, leave alpha.2 unpromoted, remediate dependencies, and publish alpha.3.
- **Scope and downstream impact:** Targeted Composer and Go locks plus Alpine runtime package refresh; no API, schema, or deployment change.
- **Approval:** Existing security policy required remediation and did not change agreed behavior.
- **Resolution:** Phase 6 checkpoints at 2026-09-09T22:39:00Z and 2026-09-10T08:22:22Z.

### Variation V-003: edge becomes a first-party release artifact

- **Baseline reference:** The baseline predicted that Caddy would remain a separate stock image and would not be published by this repository.
- **Discovered evidence:** The Swarm implementation required duplicating the directive-owned routing Caddyfile to configure a stock image, creating two sources of truth for first-party API behavior.
- **Decision:** Supersede the stock-image prediction. Build the canonical Caddyfile into a third first-party edge image and gate all three images under one release.
- **Scope and downstream impact:** Adds edge packaging and tests, generalizes image evidence and promotion from two to three fixed components, adds edge status to dispatch and notification, and removes Caddy configuration ownership from Swarm.
- **Approval:** Explicitly approved by the user on 2026-09-10.
- **Resolution:** In progress under the post-closure edge ownership checkpoints.

## Closure evidence

### Final outcome

Repository `digitalygo/1-1-5-envai-aaas` now publishes separate Laravel control-plane and Go execution-plane production images from root Dockerfiles. Release `v1.0.0-alpha.3` is the first fully scanned and promoted image pair. Existing Envai application stacks and backend remain independent and unchanged.

### Quality and security evidence

- Phase 1 quality gate: PASS after canonical Go module and import migration.
- Phase 2 quality gate: PASS after Composer lock reconciliation and explicit Laravel Boost acceptance.
- Phase 3 quality and focused security gates: PASS after production builds, role smokes, non-root and secret-content inspection.
- Phase 4 quality and focused security gates: PASS with 181 Python tests and 97% helper coverage.
- Flaky-test correction quality gate: PASS after 200 race-enabled repetitions and full Go race suite.
- Vulnerability-remediation quality and focused security gates: PASS; Composer audit and local Trivy returned zero findings under the release policy.
- Pull-request CI: all control-plane, execution-plane, and release-automation checks passed for both implementation and remediation merges.
- Live security gate: vulnerability and secret scans passed remotely for both alpha.3 digests before any tag was attached.

### Operation record

The canonical CI history and this completion are recorded in `substrate/traces/operations/2026-09-03-canonical-ci-bundle.md`.
