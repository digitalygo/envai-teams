---
status: completed
created_at: 2026-09-03
updated_at: 2026-09-07
files_edited:
  - .github/CODEOWNERS
  - .github/renovate.json
  - .github/scripts/docker-publish.py
  - .github/scripts/publish-release.py
  - .github/scripts/tests/support.py
  - .github/scripts/tests/test_clients.py
  - .github/scripts/tests/test_collision_handling.py
  - .github/scripts/tests/test_commit_classification.py
  - .github/scripts/tests/test_docker_publish.py
  - .github/scripts/tests/test_entrypoint.py
  - .github/scripts/tests/test_error_classification.py
  - .github/scripts/tests/test_release_planning.py
  - .github/scripts/tests/test_replay_recovery.py
  - .github/scripts/tests/test_versioning.py
  - .github/workflows/control-plane-ci.yml
  - .github/workflows/docker-publish.yml
  - .github/workflows/execution-plane-ci.yml
  - .github/workflows/release-automation-ci.yml
  - .github/workflows/release.yml
  - .github/workflows/trigger-build.yml
  - .github/workflows/.gitkeep
  - .gitignore
  - apps/execution-plane/internal/orchestrator/background_update_test.go
  - apps/execution-plane/cmd/subagent-lab-load/main.go
  - apps/execution-plane/cmd/subagent-lab-load/session_driver.go
  - apps/execution-plane/internal/auth/jwks.go
  - apps/execution-plane/internal/auth/jwt_test.go
  - apps/execution-plane/internal/auth/middleware_test.go
  - apps/execution-plane/internal/chat/helpers_test.go
  - apps/execution-plane/internal/clienttools/registry_test.go
  - apps/execution-plane/internal/fakesystem/remote.go
  - apps/execution-plane/internal/lab/background_quality_test.go
  - apps/execution-plane/internal/lab/config/config_test.go
  - apps/execution-plane/internal/lab/context_update_persistence_test.go
  - apps/execution-plane/internal/lab/errors.go
  - apps/execution-plane/internal/lab/lab_hardening_test.go
  - apps/execution-plane/internal/lab/persistence_failure_test.go
  - apps/execution-plane/internal/lab/price_cache_test.go
  - apps/execution-plane/internal/lab/provider/openrouter.go
  - apps/execution-plane/internal/lab/runtime_protocol_test.go
  - apps/execution-plane/internal/lab/session.go
  - apps/execution-plane/internal/lab/session_lifecycle_test.go
  - apps/execution-plane/internal/lab/store/events.go
  - apps/execution-plane/internal/lab/store/files.go
  - apps/execution-plane/internal/lab/store/messages.go
  - apps/execution-plane/internal/lab/store/provider_calls.go
  - apps/execution-plane/internal/lab/store/resources.go
  - apps/execution-plane/internal/lab/store/schema_index_test.go
  - apps/execution-plane/internal/lab/store/sessions.go
  - apps/execution-plane/internal/lab/store/store_test.go
  - apps/execution-plane/internal/lab/store/tasks.go
  - apps/execution-plane/internal/orchestrator/compact_test.go
  - apps/execution-plane/internal/orchestrator/context_hygiene_test.go
  - apps/execution-plane/internal/orchestrator/exa.go
  - apps/execution-plane/internal/orchestrator/openrouter.go
  - apps/execution-plane/internal/orchestrator/resolver_assert_test.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/store.go
  - apps/execution-plane/internal/orchestrator/tools.go
  - apps/execution-plane/internal/orchestrator/tools_test.go
  - apps/execution-plane/internal/orchestrator/unit_converter.go
  - apps/execution-plane/internal/subagent/depth.go
rationale: Implement the canonical Digitalygo CI bundle adapted to the existing alpha/beta/main branches, with separated plane CI pipelines, a collision-safe standalone release engine and its behavior-split tests, a fail-closed docker publish guard, manual trigger, Renovate and CODEOWNERS, validated locally without live automation; follow-up work on 2026-09-03 resolved every uncapped execution-plane golangci-lint finding in code and removed the lint base mechanism so the pinned CI job blocks on full-tree linting; follow-up work on 2026-09-07 implemented the docker publish scan gate with a digest-only build, two blocking Trivy scans on the remote digest and crane promotion of the scanned digest, keeping the fail-closed root Dockerfile prerequisite, the no-dev adaptation, Renovate and the manual trigger unchanged
supporting_docs:
  - /var/home/luca/.hermes/skills/software-development/digitalygo-ci-templates/SKILL.md
  - .github/CONTRIBUTING.md
  - AGENTS.md
  - docs/envai-aaas-direttive.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-client-tools.md
  - apps/control-plane/substrate/expectations/orchestration/EXP-one-chat-one-history-many-turns.md
---

# Canonical CI bundle for the monorepo

## Summary of changes

Added the full canonical Digitalygo CI bundle: separate control-plane (PHPUnit and Pint) and execution-plane (`go test -race` and golangci-lint) pipelines, a dedicated release engine test workflow, the push-triggered release workflow driven by the standalone Python publisher `.github/scripts/publish-release.py`, the Docker publish guard workflow, the manual empty-commit trigger, `.github/renovate.json` and `.github/CODEOWNERS`, and removal of the placeholder `.github/workflows/.gitkeep`. The publisher's test suite is split by behavior into nine final modules under `.github/scripts/tests/` (`support.py` plus eight `test_*.py` files), `.gitignore` gained a `__pycache__/` rule, and the flaky wait in `TestBackgroundContextUpdate` was made deterministic in the test only.

## Technical reasoning

The user-provided Digitalygo CI behavioral specification (`/var/home/luca/.hermes/skills/software-development/digitalygo-ci-templates/SKILL.md`) defines observable behavior, not file layout, so the bundle was translated to this monorepo's reality. The specification lists releasing branches dev, alpha, beta and main; this repository has no `dev`, so the release model was adapted to the existing `alpha`, `beta` and `main` branches, and release automation runs on all of them regardless of branch protection state.

Pipeline separation follows the repo's two-plane structure: Laravel PHPUnit and Pint run as separate jobs in `control-plane-ci.yml`, Go race tests and golangci-lint run as separate jobs in `execution-plane-ci.yml`, and `release-automation-ci.yml` compiles and tests the Python release engine on its own. `release.yml` calls the CI gates before any publication, and `trigger-build.yml` only pushes one empty chore commit to the branch an operator picks, letting the release chain do the rest. Renovate is limited to the managers this repository actually has manifests for, uses a weekly Europe/Rome window, takes reviewers from CODEOWNERS, and emits Conventional Commits so its pull requests flow through the release model. CODEOWNERS maps default and path-specific ownership for the canonical setup.

The standalone Python release engine implements the approved semantics: Conventional Commit bumps (feat minor, fix patch, breaking feat or fix major, chore, refactor and build patch; ci, docs, test, style and perf never release), `v` prefixed Git tags as required by `docs/envai-aaas-direttive.md`, alpha and beta prerelease channels with per-channel ordinals, collision-safe atomic tag claim so concurrent runs cannot overwrite each other, same-SHA idempotency for replayed runs, tag-only recovery that repairs a tag missing its GitHub release, and GitHub release creation. Tests are split by behavior so each module owns one semantic area (commit classification, release planning, collisions, replay and recovery, error classification, clients, entrypoint, versioning).

Docker publishing triggers on published releases and deliberately fails with the exact root prerequisite, erroring with `Required production Dockerfile not found at repository root: ./Dockerfile`. It must never substitute the nested Dockerfiles: the control-plane Sail image and the execution-plane runtime image are plane artifacts, not the canonical repository image. The guarded future path, active once a reviewed root `./Dockerfile` exists, implements unprefixed GHCR tags with version, channel and immutable short-SHA variants, a best-effort KChat notification that skips silently when `KCHAT_WEBHOOK_URL` is missing, and a conditional best-effort swarm `renovate-run` dispatch that requires `SWARM_REPOSITORY_DISPATCH_TOKEN`.

Golangci-lint over the full tree currently reports 47 pre-existing findings: 25 errcheck, 2 ineffassign, 14 staticcheck and 6 unused. Per the updated `AGENTS.md` policy these were neither fixed nor excluded; they are recorded here as known debt, and the CI lint gate does not claim a clean full tree. CI instead uses a blocking changed-lines ratchet with an explicit validated base SHA, so new findings fail the build while the historical debt stays visible.

`CGO_ENABLED=1 go test -race ./...` exposed a pre-existing scheduling flaw in `TestBackgroundContextUpdate`: the release channel could be closed before or after the update turn depending on goroutine scheduling, so the child call count legitimately varied. Synchronization was made deterministic in the test only, by closing the release channel exactly after the update turn completes; no production runtime code changed. The updated no-comments policy was applied to all newly added code and configuration and to the modified Go test.

## Impact assessment

- Future pull requests and pushes now pass through CI gates, and pushes to `alpha`, `beta` and `main` publish releases only after all CI checks pass on the same commit.
- Every published release triggers `docker-publish`, which intentionally fails closed until a production root `./Dockerfile` exists; nobody should silence that job or point it at a nested Dockerfile.
- The release engine is the only component writing Git tags and GitHub releases; it requires `RELEASE_TOKEN` and never falls back to the default token, because releases created with it do not trigger downstream workflows.
- Renovate opens grouped weekly dependency pull requests once the Renovate app has repository access, and CODEOWNERS populates its reviewers; CODEOWNERS only enforces once branch protection is enabled.
- The ratchet keeps the 47-finding lint debt from growing silently while leaving it unexcluded for future cleanup; the deterministic Go test removes a flake source that would otherwise destabilize every future `go test -race` run.
- Related workspace state for this task is recorded in `substrate/traces/status/2026-09-02-ci-bundle-workspace-state.md` and `substrate/traces/status/2026-09-03-ci-bundle-policy-update-workspace-state.md`; user-owned `AGENTS.md`, the prior calculator test change and the prior ENVAS-14 operation record are excluded from this task's edits.

## Validation steps

- actionlint 1.7.12 passes all six workflows.
- Python release engine: `py_compile` passes and 112 unittest cases pass; publisher executable-line coverage is 93% (460 statements, 34 missed); the engine is 641 lines and the largest split test module is 277 lines.
- The official latest Renovate config validator passes `.github/renovate.json` with no warnings.
- `CGO_ENABLED=1 go test -race ./...` passes; the focused background update test passes 100 repetitions, then 20 more after comment cleanup.
- Full normal `make test` passes: all Go packages and the Laravel suite with 1,968 tests, 6,106 assertions and the 1 existing risky test. Pint passes 475 files and Go vet passes.
- The full-tree lint debt above remains; local delta lint from baseline `b3e9ae9` reports 0 issues, and a disposable negative probe introducing an unchecked call was rejected by errcheck and unused, proving the ratchet blocks new findings.
- `make up` builds and starts the stack successfully; `make down` ran afterwards and no containers remain.
- `git diff --check`, the focused security gate and the final quality gate pass.

## Limitations and operational prerequisites

- No live workflow, release, image publish, KChat notification or swarm dispatch was triggered; all evidence is local and deterministic.
- At inspection the repository had no Actions secrets and `alpha`, `beta` and `main` lacked branch protection. `RELEASE_TOKEN` is mandatory before the first non-skipped release push, `KCHAT_WEBHOOK_URL` and `SWARM_REPOSITORY_DISPATCH_TOKEN` are optional, and CODEOWNERS requires branch protection for enforcement.
- The root `./Dockerfile` still does not exist, so Docker publish intentionally fails closed on every release until a reviewed production root Dockerfile is added.
- The eventual bootstrap commit that introduces the CI bundle must contain `[skip ci]`; after it lands, verify that no release was created.

## Update 2026-09-03: full-tree Go lint enforced

### Summary of changes

Resolved every execution-plane golangci-lint finding in code and replaced the changed-lines ratchet described above with full-tree linting in CI. The initial default report showed 47 findings due to golangci duplicate caps; uncapped discovery found 73 total, and all 73 are now resolved in code, so both the default and the uncapped golangci-lint v2.13.2 runs return 0 issues. The pinned blocking lint job in `.github/workflows/execution-plane-ci.yml` now runs full-tree `./...`, and CI no longer accepts a lint base: `lint_base_sha`, its resolver, the release workflow caller input and the `--new-from-rev` flag were removed.

### Technical reasoning

The ratchet was anchored to an undercount: the default configuration's duplicate caps truncated the report to 47 findings while uncapped discovery found 73, so a base-relative gate would have permanently tolerated 26 real findings. Fixing all 73 in code made the base mechanism unnecessary, so it was deleted instead of kept as dead flexibility. No golangci config, exclusion, `nolint` directive, disabled linter, `continue-on-error`, test skip, or new code comment was added; every finding was resolved by editing the code it pointed at. Behavior was preserved finding by finding:

- Temporary-only network errors remain retryable through a local non-deprecated interface.
- Lifecycle cancellation keeps the writer-lock reader-drain barrier through a named helper.
- Nil-context guard coverage remains through a typed nil context.
- The exact directive-pinned depth-limit message from `apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md` remains byte-identical through an unexported error type.
- Cleanup errors are checked or explicitly discarded according to semantics.
- Only unused helpers were deleted.

No migrations, schemas, prompts, API contracts, DRC, or EXP files changed; the control/execution, orchestration and client-tools directives and the chat expectation listed in `supporting_docs` are referenced, not edited, and user-owned `AGENTS.md` remains excluded from this task's edits.

### Impact assessment

- The lint gate is now absolute: any new golangci finding anywhere in the tree fails CI on the offending commit, with no base SHA to negotiate or validate.
- The 47-finding ratchet account in this record's original sections is historical; it was an undercount of the true 73, and both totals are fully resolved.
- Release workflow callers no longer pass or depend on `lint_base_sha`, so the release chain inherits the stricter full-tree gate without input changes.
- The changes are confined to Go lint fixes plus the execution-plane CI and release workflows; the plane split, orchestration behavior, client tools and chat execution model stay aligned with their governing directives and expectation.

### Validation steps

- gofmt is clean, `go vet ./...` passes, and the full `CGO_ENABLED=1 go test -race ./...` suite passes.
- Full normal `make test` passes: all Go packages plus the Laravel suite with 1,968 tests, 6,106 assertions and the 1 existing risky test; Pint passes 475 files.
- Modified production executable-statement coverage is 90.7% (39/43), within the required 80-100% range.
- actionlint passes all workflows, `git diff --check` passes, the quality gate returns PASS and the focused security review returns PASS.
- `make up` built and started the stack successfully; `make down` ran afterwards and no containers remain.

## Update 2026-09-07: docker publish scan gate

### Summary of changes

Implemented the docker publish scan gate specified by `digitalygo-ci-templates` v2.0.0 (`/var/home/luca/.hermes/skills/software-development/digitalygo-ci-templates/SKILL.md`): the `publish` job builds the exact release commit image and pushes it by digest only, verifies the pushed digest against the registry, runs two blocking Trivy scans (vulnerabilities and secrets) against the remote digest reference, then promotes the scanned digest to its version, immutable pin and channel tags with `crane tag`, and dispatches the swarm `renovate-run` event only after promotion succeeded. Digest verification, alias eligibility and promotion live in the new standalone helper `.github/scripts/docker-publish.py` with its behavior-split test module `.github/scripts/tests/test_docker_publish.py`, wired into `release-automation-ci.yml` by adding the helper to the compile list. The deliberate variations stand: no root `./Dockerfile` was invented, the no-`dev` adaptation is untouched, and `.github/renovate.json`, `trigger-build.yml` and `release.yml` are unchanged.

### Technical reasoning

- The scan must attest the exact artifact this run produced, so the build pushes no tag and the image stays addressable only as `ghcr.io/<owner>/<repository>@sha256:<digest>`; the two Trivy invocations read that digest reference from the registry with `TRIVY_IMAGE_SRC=remote`, never a local rebuild and never a tag, and both run with `exit-code: 1` so an unfinished scan fails the run instead of passing it.
- Promotion uses `crane tag` on the already pushed digest instead of a second build-push with tags because tagging never rebuilds or repushes; every tag can only ever point at the digest that passed both scans, and a scan failure stops the run before any tag exists to pull.
- The immutable pin is only `<version>-<12hex>` because it means exactly this build: the helper rejects re-tagging a pin that already resolves elsewhere while rolling aliases may move, and re-resolves every tag after tagging, failing if it points anywhere but the scanned digest.
- Verification and promotion are stateful logic (canonical digest regex, manifest media type and shape checks, JSON parsing, tag deduplication, idempotent re-promotion, `promoted=` output), so they live in a tested Python helper instead of inline shell; this follows the release engine pattern of one behavior-split test module per semantic area and gives CI coverage of the helper through the existing unittest job.
- `crane` is installed before the build so a broken or unpinned toolchain fails fast before the expensive build step runs, and it is immediately available for digest verification after the push; the install is pinned to a full commit SHA of `go-containerregistry`.
- The swarm dispatch skips silently when `SWARM_REPOSITORY_DISPATCH_TOKEN` is missing or the capability probe does not return HTTP 422: organization membership is optional by specification, a missing dispatch capability is a normal configuration state rather than a failure, and the empty `event_type` probe validates the token without creating a real event.

### Impact assessment

- Every release without a root `./Dockerfile` still fails closed in `validate` with the exact prerequisite error, so the positive build, scan and promote path remains unverifiable live; all evidence for it is local and deterministic, consistent with this record's original limitations.
- Promotion is not atomic across the tag set because each `crane tag` is a separate registry call, but every tag points only at the scanned digest and a mid-set failure leaves a partially promoted, fully scanned image; the version and pin tags are written before channel aliases, and idempotent re-runs skip tags already pointing at the digest.
- No other workflow changed behavior: besides `docker-publish.yml` itself, only `release-automation-ci.yml` was touched, and only to add the new helper to its `py_compile` list; `release.yml`, `trigger-build.yml` and `.github/renovate.json` are untouched, so the release chain, trigger and dependency-update behavior stay exactly as documented above.

### Validation steps

- actionlint passes all workflows and YAML parsing of every workflow file succeeds; `py_compile` passes on the new helper.
- The full publisher test suite passes 140 unittest cases, 28 of them new in `test_docker_publish.py`; the 112 pre-existing cases are unchanged.
- Helper coverage is 99% (166 statements, 1 missed, the `__main__` guard), within the required 80-100% delta range.
- `git diff --check` is clean, and the quality gate returns PASS with one advisory on the shell-implemented alias-eligibility step.
- Re-verified on 2026-09-07 while writing this update: no root `./Dockerfile` exists, the suite still reports 140 passing cases with 28 new ones, coverage reports 166 statements with 1 miss, and `git status` shows only `docker-publish.yml`, `release-automation-ci.yml` and the two new files.
