---
status: completed
created_at: 2026-09-03
updated_at: 2026-12-08
files_edited:
  - .github/scripts/provision-media-tools.py
  - .github/scripts/tests/test_media_tool_provisioning.py
  - .github/scripts/tests/test_pii_runtime_configuration.py
  - apps/control-plane/tests/Support/TenancyPiiMigration.php
  - apps/execution-plane/internal/attachments/client.go
  - apps/execution-plane/internal/chat/privacy.go
  - apps/execution-plane/internal/chat/protected_text_test.go
  - apps/execution-plane/internal/pii/file_client_test.go
  - apps/execution-plane/internal/protectedocrformal/invariants.go
  - apps/console/.dockerignore
  - apps/console/caddy/go.mod
  - apps/console/caddy/go.sum
  - apps/console/caddy/main.go
  - infra/resendbox/resendbox.test.mjs
  - apps/console/bun.lock
  - apps/control-plane/bun.lock
  - .github/ci-spec.md
  - Dockerfile.console
  - docs/contributing/console.md
  - docs/self-hosting/upgrades.md
  - .github/CODEOWNERS
  - .github/renovate.json
  - .github/scripts/docker-publish.py
  - .github/scripts/publish-release.py
  - .github/scripts/tests/support.py
  - .github/scripts/tests/test_clients.py
  - .github/scripts/tests/test_collision_handling.py
  - .github/scripts/tests/test_commit_classification.py
  - .github/scripts/tests/test_docker_publish.py
  - .github/scripts/tests/test_docker_publish_workflow.py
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
  - .github/workflows/self-hosted-runner-smoke.yml
  - .github/workflows/trigger-build.yml
  - .github/workflows/.gitkeep
  - .gitignore
  - Dockerfile.control-plane
  - Dockerfile.execution-plane
  - Dockerfile.scenario-gateway
  - apps/control-plane/.dockerignore
  - apps/control-plane/composer.lock
  - apps/control-plane/docker/production/apache-global.conf
  - apps/control-plane/docker/production/apache-laravel.conf
  - apps/control-plane/docker/production/docker-entrypoint.sh
  - apps/control-plane/docker/production/healthcheck.sh
  - apps/control-plane/docker/production/php-production.ini
  - apps/execution-plane/.dockerignore
  - apps/execution-plane/go.mod
  - apps/execution-plane/go.sum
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
  - compose.yaml
  - substrate/traces/plans/2026-09-08-dual-image-production-publishing.md
  - .github/CONTRIBUTING.md
  - .github/scripts/tests/test_docker_publish_edge.py
  - AGENTS.md
  - Dockerfile.edge
  - README.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/execution-plane/cmd/gateway/main.go
  - apps/execution-plane/cmd/gateway/main_test.go
  - apps/execution-plane/cmd/subagent-lab-load/aggregation.go
  - apps/execution-plane/cmd/subagent-lab-load/main_test.go
  - apps/execution-plane/cmd/subagent-lab-load/output.go
  - apps/execution-plane/cmd/subagent-lab/main.go
  - apps/execution-plane/internal/atp/lifecycle_test.go
  - apps/execution-plane/internal/atp/scenario_test.go
  - apps/execution-plane/internal/chat/chat.go
  - apps/execution-plane/internal/chat/chat_test.go
  - apps/execution-plane/internal/chat/client_tools_test.go
  - apps/execution-plane/internal/chat/compact_test.go
  - apps/execution-plane/internal/chat/drain_test.go
  - apps/execution-plane/internal/chat/evict_test.go
  - apps/execution-plane/internal/chat/fork_test.go
  - apps/execution-plane/internal/chat/manager.go
  - apps/execution-plane/internal/chat/manager_provision_test.go
  - apps/execution-plane/internal/chat/manager_test.go
  - apps/execution-plane/internal/chat/persist.go
  - apps/execution-plane/internal/chat/persist_test.go
  - apps/execution-plane/internal/chat/restore.go
  - apps/execution-plane/internal/chat/restore_test.go
  - apps/execution-plane/internal/chat/stream.go
  - apps/execution-plane/internal/chat/workspace_fs_test.go
  - apps/execution-plane/internal/chatcontext/store.go
  - apps/execution-plane/internal/completions/doc.go
  - apps/execution-plane/internal/fakesystem/doc.go
  - apps/execution-plane/internal/gateway/capabilities.go
  - apps/execution-plane/internal/gateway/doc.go
  - apps/execution-plane/internal/gateway/handlers.go
  - apps/execution-plane/internal/gateway/handlers_test.go
  - apps/execution-plane/internal/gateway/restore_test.go
  - apps/execution-plane/internal/gateway/router.go
  - apps/execution-plane/internal/lab/background.go
  - apps/execution-plane/internal/lab/budget.go
  - apps/execution-plane/internal/lab/child.go
  - apps/execution-plane/internal/lab/config/config.go
  - apps/execution-plane/internal/lab/context_update_test.go
  - apps/execution-plane/internal/lab/handler.go
  - apps/execution-plane/internal/lab/harness_live_test.go
  - apps/execution-plane/internal/lab/lab.go
  - apps/execution-plane/internal/lab/lab_test.go
  - apps/execution-plane/internal/lab/live_scenario_01_file_tools_test.go
  - apps/execution-plane/internal/lab/live_scenario_05_status_update_test.go
  - apps/execution-plane/internal/lab/live_scenario_06_cancellation_test.go
  - apps/execution-plane/internal/lab/live_scenario_07_backpressure_test.go
  - apps/execution-plane/internal/lab/parent.go
  - apps/execution-plane/internal/lab/parent_tool_order_test.go
  - apps/execution-plane/internal/lab/price.go
  - apps/execution-plane/internal/lab/provider/policy_http_test.go
  - apps/execution-plane/internal/lab/provider/provider_test.go
  - apps/execution-plane/internal/lab/provider_audit_test.go
  - apps/execution-plane/internal/lab/provider_policy_retry_test.go
  - apps/execution-plane/internal/lab/resources.go
  - apps/execution-plane/internal/lab/runtime.go
  - apps/execution-plane/internal/lab/slice2_test.go
  - apps/execution-plane/internal/lab/store/types.go
  - apps/execution-plane/internal/lab/synthetic_directive_test.go
  - apps/execution-plane/internal/lab/task_runtime.go
  - apps/execution-plane/internal/lab/tools.go
  - apps/execution-plane/internal/orchestrator/child.go
  - apps/execution-plane/internal/orchestrator/clienttools_test.go
  - apps/execution-plane/internal/orchestrator/completions_record.go
  - apps/execution-plane/internal/orchestrator/completions_test.go
  - apps/execution-plane/internal/orchestrator/delegate.go
  - apps/execution-plane/internal/orchestrator/exa_test.go
  - apps/execution-plane/internal/orchestrator/filesystem_override_test.go
  - apps/execution-plane/internal/orchestrator/helpers_test.go
  - apps/execution-plane/internal/orchestrator/lifecycle.go
  - apps/execution-plane/internal/orchestrator/lifecycle_gate_test.go
  - apps/execution-plane/internal/orchestrator/loop.go
  - apps/execution-plane/internal/orchestrator/loopdetect_e2e_test.go
  - apps/execution-plane/internal/orchestrator/openrouter_policy_test.go
  - apps/execution-plane/internal/orchestrator/permissions_test.go
  - apps/execution-plane/internal/orchestrator/pgbouncer_integration_test.go
  - apps/execution-plane/internal/orchestrator/prompts.go
  - apps/execution-plane/internal/orchestrator/prompts_test.go
  - apps/execution-plane/internal/orchestrator/runtime_test.go
  - apps/execution-plane/internal/orchestrator/session_test.go
  - apps/execution-plane/internal/sprites/doc.go
  - apps/execution-plane/internal/subagent/doc.go
  - apps/execution-plane/internal/trace/writer.go
  - infra/edge/edge-integration-test.sh
  - infra/edge/go.mod
  - infra/edge/go.sum
  - .github/scripts/tests/test_edge_integration_versions.py
  - .github/scripts/tests/test_workflow_hardening.py
  - apps/execution-plane/README.md
  - apps/control-plane/public/css/filament/filament/app.css
  - apps/control-plane/public/js/filament/filament/app.js
  - apps/control-plane/public/js/filament/forms/components/color-picker.js
  - apps/control-plane/public/js/filament/forms/components/file-upload.js
  - apps/control-plane/public/js/filament/forms/components/markdown-editor.js
  - apps/control-plane/public/js/filament/forms/components/rich-editor.js
  - apps/control-plane/public/js/filament/forms/components/select.js
  - apps/control-plane/public/js/filament/forms/components/textarea.js
  - apps/control-plane/public/js/filament/notifications/notifications.js
  - apps/control-plane/public/js/filament/support/support.js
  - apps/control-plane/public/js/filament/tables/components/columns/select.js
  - apps/control-plane/public/js/filament/tables/tables.js
rationale: Implement the canonical Digitalygo CI bundle adapted to the existing alpha/beta/main branches, with separated plane CI pipelines, a collision-safe standalone release engine and its behavior-split tests, a fail-closed docker publish guard, manual trigger, Renovate and CODEOWNERS, validated locally without live automation; follow-up work on 2026-09-03 resolved every uncapped execution-plane golangci-lint finding in code and removed the lint base mechanism so the pinned CI job blocks on full-tree linting; follow-up work on 2026-09-07 implemented the docker publish scan gate with a digest-only build, two blocking Trivy scans on the remote digest and crane promotion of the scanned digest, keeping the fail-closed root Dockerfile prerequisite, the no-dev adaptation, Renovate and the manual trigger unchanged; follow-up work on 2026-09-10 delivered dual-image production publication after the repository rename to digitalygo/1-1-5-envai-aaas, with root Dockerfile.control-plane and Dockerfile.execution-plane built from app-local contexts, parallel digest-only build and scan legs, pair-wide pin preflight and serial promotion, exact version, pin and channel tags, one swarm dispatch and KChat notification, recording v1.0.0-alpha.3 as the first fully scanned and promoted pair while alpha.2 stayed blocked by vulnerability scans before any tag or dispatch; follow-up work on 2026-10-06 aligns module, import, OCI and active documentation identities with digitalygo/envai-teams and records the explicitly authorized verified repo-admin publication path without changing application behavior; subsequent CI maintenance on 2026-10-06 resolves the CommonMark image-scan blocker and remaining dependency advisories, adopts vetted compatible Renovate updates, derives edge provenance expectations from module manifests, and waits for the final compaction snapshot in tests; follow-up work on 2026-11-09 adds and verifies a least-privilege manual probe of the dedicated non-root self-hosted runner without moving existing hosted CI jobs
supporting_docs:
  - .github/ci-spec.md
  - docs/contributing/console.md
  - /var/home/luca/.hermes/skills/software-development/digitalygo-ci-templates/SKILL.md
  - .github/CONTRIBUTING.md
  - AGENTS.md
  - docs/envai-aaas-direttive.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-client-tools.md
  - apps/control-plane/substrate/expectations/orchestration/EXP-one-chat-one-history-many-turns.md
  - substrate/traces/plans/2026-09-08-dual-image-production-publishing.md
  - https://github.com/digitalygo/envai-teams
  - https://docs.podman.io/en/v5.4.2/markdown/podman-create.1.html
  - infra/edge/edge-integration-test.sh
  - infra/edge/go.mod
  - https://github.com/digitalygo/envai-teams/pull/26
  - https://github.com/digitalygo/envai-teams/pull/27
  - https://github.com/digitalygo/envai-teams/pull/28
  - https://github.com/digitalygo/envai-teams/pull/29
  - https://github.com/digitalygo/envai-teams/pull/36
  - https://github.com/advisories/GHSA-3q6v-r5mr-hxv8
  - https://github.com/advisories/GHSA-jh5r-qr3c-85q8
  - https://github.com/advisories/GHSA-cxf4-7mrp-vvpr
  - https://pkg.go.dev/vuln/GO-2026-6278
  - https://pkg.go.dev/vuln/GO-2026-5004
  - https://github.com/aquasecurity/trivy-action/releases/tag/v0.36.0
  - https://github.com/digitalygo/envai-teams/actions/runs/37502996154
  - https://github.com/digitalygo/envai-teams/actions/runs/37503405530
  - https://github.com/go-jose/go-jose/security/advisories/GHSA-mgcc-cww5-fp2q
  - https://github.com/go-jose/go-jose/releases/tag/v4.1.6
  - https://github.com/digitalygo/envai-teams/actions/runs/41089138334
  - https://pkg.go.dev/vuln/GO-2026-6809
  - https://go.dev/doc/devel/release
  - https://github.com/digitalygo/envai-teams/actions/runs/39635193380
  - https://github.com/digitalygo/envai-teams/actions/runs/39778031760
  - https://github.com/digitalygo/envai-teams/actions/runs/39778524217
  - https://github.com/digitalygo/envai-teams/releases/tag/v2.0.0-alpha.11
  - .github/workflows/self-hosted-runner-smoke.yml
  - https://github.com/digitalygo/envai-teams/actions/runs/42603520926
  - https://github.com/digitalygo/envai-teams/commit/181b255dd234f4b1b364e0a0285f21ebcd02b4cd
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

## Update 2026-09-10: dual-image production publication

### Summary of changes

The repository was renamed to `digitalygo/1-1-5-envai-aaas`, keeping Envai AaaS as a separate provider layer beside the existing Envai backend and stacks rather than a replacement, and the docker publish path above moved from its fail-closed root `./Dockerfile` prerequisite to working dual-image production publication. Root `Dockerfile.control-plane` and `Dockerfile.execution-plane` build from app-local contexts through `.dockerignore` hygiene into non-root runtimes, supported by the control-plane production files under `apps/control-plane/docker/production/` (entrypoint, healthcheck, Apache configs, PHP ini) and mirrored by `compose.yaml` wiring. `.github/workflows/docker-publish.yml` now builds both images in parallel by digest only, verifies and scans each remote digest, writes per-component evidence, and promotes the pair serially after a pair-wide pin preflight; `.github/scripts/tests/test_docker_publish_workflow.py` regression-tests the workflow; `apps/control-plane/composer.lock`, `apps/execution-plane/go.mod` and `apps/execution-plane/go.sum` carry dependency remediation. Release `v1.0.0-alpha.2` was built but blocked by remote vulnerability scans before any tag or dispatch; targeted Composer, Go and Alpine remediation produced `v1.0.0-alpha.3`, the first fully scanned, promoted and dispatched pair. The full execution history lives in `substrate/traces/plans/2026-09-08-dual-image-production-publishing.md`.

### Technical reasoning

- Envai AaaS is a separate provider layer, not a replacement of the existing Envai backend and stacks; the rename to `digitalygo/1-1-5-envai-aaas` names the repository for the AaaS product, and because the workflow derives the image base from `GITHUB_REPOSITORY`, the packages are `ghcr.io/digitalygo/1-1-5-envai-aaas-control-plane` and `ghcr.io/digitalygo/1-1-5-envai-aaas-execution-plane`.
- Two root images instead of one because the planes have different runtimes: the control plane is Laravel under Apache as non-root `www-data` with tini and a healthcheck, role-aware through `CONTAINER_ROLE` (`app` default, `queue-worker`, `scheduler`, `migrate`), where migration runs only through the explicit `migrate` role and no role migrates or seeds automatically; the execution plane runs the Go gateway as the `gateway` user on port 8081. The Caddy edge remains a separate deployment concern and is not baked into either image.
- The parallel build-scan matrix preserves the 2026-09-07 attestation property per component: push by digest only, digest verification, then blocking remote Trivy vulnerability and secret scans with `exit-code: 1`, and per-component evidence artifacts. One serial promotion consumes both evidence artifacts, preflights the immutable pins across the pair, and writes exact tags only when both images are scanned: the version tag, the `<version>-<12hex>` pin and a channel alias only when the release is the newest in its channel.
- Exactly one swarm `renovate-run` dispatch follows both promotions, and the KChat notification runs on `always()` with component-specific outcomes. GHCR cannot provide cross-package transactional tagging, so the pair-wide preflight, the deterministic serial promotion order and idempotent retry with retained build evidence are the compensating controls.

### Impact assessment

- The fail-closed root `./Dockerfile` prerequisite described in the original sections is historical: publication now requires the two root production Dockerfiles and completes on releases, while the no-`dev` adaptation, Renovate and the manual trigger stand unchanged.
- Downstream consumers must target the renamed packages `ghcr.io/digitalygo/1-1-5-envai-aaas-control-plane` and `ghcr.io/digitalygo/1-1-5-envai-aaas-execution-plane`; `v1.0.0-alpha.2` stays an intentionally failed security-gate release with no tags and must never be promoted retroactively.
- Pair promotion is not transactional across the two GHCR packages; a mid-set failure would leave one package tagged, mitigated by the pair-wide pin preflight, serial promotion order and idempotent retry.
- One non-blocking risky Laravel signal remains the only suite warning. No deployment stack changed: the dispatch only triggers Renovate in `digitalygo/swarm`, and production deployment stays a separate cross-repository task requiring explicit approval.

### Validation steps

- Release run `34417961516` passed all six jobs and created `v1.0.0-alpha.3` at commit `7e33c86f7dd2e58b54e779322c1c62f47336f013`; docker publish run `34418141096` succeeded through validation, both parallel build-and-scan legs, serial promotion, dispatch and KChat notification.
- Control-plane vulnerability and secret scans passed for `sha256:02c07aa595fdd2020e0d0c4110791b004b2a3330194d3a47ee91e5ddcd125960` and execution-plane scans for `sha256:fb93f20a1758e5c2d025766cb76c70e13644ee0a461769c6c27e6eb6d8622658`; GHCR API verification matched each digest to tags `1.0.0-alpha.3`, `1.0.0-alpha.3-7e33c86f7dd2` and `alpha`.
- Downstream Swarm Renovate run `34418644751` completed successfully; no deployment stack changed.
- Deterministic local evidence: full `make test` passes with 1,968 Laravel tests, 6,106 assertions, the one non-blocking risky signal and all Go packages; Pint passes; 181 Python tests pass with 97% helper coverage; image builds and smokes pass; Composer audit and local Trivy report clean; all quality and security gates return PASS; remote vulnerability and secret scans passed before any tag was attached.
- alpha.2 evidence: release run `34405022734` published the release, and docker publish run `34405278874` failed both vulnerability scans before tags, secret scans, promotion and dispatch, confirming the gate blocks an unscanned pair.

## Update 2026-10-06: envai-teams canonical identity

### Summary of changes

Following the maintainer's external GitHub rename, the canonical repository is now `digitalygo/envai-teams`, with the same repository ID `1253842063`. Local `origin` points directly to its new HTTPS URL. Work resumed on the resolved default branch `alpha` after a clean `git pull --ff-only` to `c07398b46c44dea3f1b1354ac4c44c3cfc2993fb`, which contains the merged OpenRouter policy PR #39.

Both Go module declarations and all 208 internal import references use the new namespace. The three root Dockerfiles have the new OCI source URL; the edge integration assertion and two Python image fixtures match it. Active root diagrams and the infrastructure directive use `envai-teams`. Obsolete source comments identifying the previous repository were removed without changing code behavior.

The maintainer explicitly requested direct conventional commits and pushes on the resolved default branch. `AGENTS.md` and `CONTRIBUTING.md` now document that narrow exception: explicit user authorization, current repo-admin membership of the authenticated publishing account, and the applicable configured bypass must all be verified. All checks/gates, clean fast-forward synchronization and pre-publication refetch remain mandatory; force pushes and policy changes remain prohibited. Other contributors retain the topic-branch and PR workflow.

### Technical reasoning

Go package identity is the `go.mod` module prefix plus the package's local relative path. Updating both declarations and every import together preserves local resolution; no new dependency, remote code, module replacement or runtime behavior is introduced. An independent byte comparison of all 111 non-Markdown modified files matched only the approved identity substitutions, comment deletions and formatting. The application and test bodies, dependency versions, checksums, Compose configuration and Makefile remain unchanged.

GitHub's inherited active ruleset `13725978` applies to `main`, `beta` and `alpha` and grants an `always` bypass to Team `17562211`, `digitalygo/repo-admin`. Read-only API checks verified authenticated `lucanori` as an active maintainer in that team, an organization admin and a repository admin. The exception records an already configured publication path, not a ruleset or credential change.

Earlier identity statements and links in this operation and all other historical traces remain historical evidence. The 2026-09-08 plan baseline was not rewritten or executed. Product names, SDK names, external repository dependencies and document filenames such as `docs/envai-api-sdk-foundation.md` were not mechanically renamed.

### Impact assessment

The existing publishing workflow derives its GHCR base from `GITHUB_REPOSITORY`, so new publication uses `ghcr.io/digitalygo/envai-teams-control-plane`, `-execution-plane` and `-edge`. The workflow itself and its three-component scan/promotion gates are unchanged. Existing images and deployment consumers are not migrated automatically; deployment stacks and other repositories remain outside this task.

The canonical local checkout target is `/home/luca/Documents/github-digitalygo/envai-teams`. Its directory move is sequenced as the final delivery step after publication, preserving the active Pi session's current working directory until verification and Git operations finish. No existing volumes, services or shared databases are renamed, migrated or restarted. Since Compose derives its default project name from the directory basename, existing local project resources retain their prior identity unless a separate explicit migration is approved.

No API, auth, tool contract, schema, inference routing or accounting behavior changed. The 36-provider OpenRouter allowlist remains intact. No live paid inference, manual release, image promotion, deployment or cross-repository edit was performed.

### Validation steps

- Root Makefile Go checks: full `-race -count=1` suites passed on both native Go 1.27.1 and pinned `GOTOOLCHAIN=go1.26.6`; `go list ./...`, build, vet and live-tag compile-only checks passed under the renamed namespace.
- Golangci-lint v2.13.2 reported zero issues; gofmt/goimports diff checks and `git diff --check` were clean.
- Python release/image automation: 196 unittest cases passed, with py_compile clean. Independent tracing measured both changed fixture assignment lines executed, 2/2, 100 percent.
- Real `make test-edge`: 86 assertions passed, including the new source label, actual routing/streaming, redaction, non-root ownership, capabilities, health probes and SIGTERM exit. The changed source-label assertion executed successfully, 1/1, 100 percent.
- Docker CLI was unavailable, so the unchanged edge suite ran through a transient external Podman adapter. Docker image format retained Healthcheck and StopSignal; only `/data` and `/config` tmpfs owner syntax was translated to Podman's `U=true` with effective UID/GID 65534, mode 0700, 8 MiB, noexec and nosuid. No security flags or assertions were relaxed. The adapter and logs stay outside Git in `/tmp/envai-teams-rename-verification/`.
- Executable verification delta coverage: 3/3 changed lines, 100 percent. Go module/import declarations, OCI labels, comments and Markdown are non-executable, so executable application coverage is N/A for this mechanical rename. Laravel tests are N/A locally because no PHP application behavior changed.
- One initial pinned-Go full-race run failed `TestChatCompactionEmitsEventsAndPersists` with persisted context length 2 instead of 3. The identical full rerun passed; a detached-baseline focused run passed 100 repetitions. The failure was not reproduced on the baseline, so it is recorded as an intermittent signal, not a proven reproduced baseline failure. Compaction and test executable logic were unchanged; no assertion was weakened or test skipped.
- Hybrid quality judgment: PASS. Focused security judgment: PASS from the read-only fallback reviewer. The primary review's untracked edge build binary was rejected as a read-only-workflow violation, removed surgically, and the unchanged tracked delta was independently re-reviewed.
- Disposable baseline worktrees, edge test containers, images and networks were removed. User-owned resources and generic image caches were preserved.

## Update 2026-10-06: CI repair and compatible dependency maintenance

### Summary of changes

This maintenance slice starts from clean synchronized `alpha` at `5c5eaa03d9c18927043a6c0c7975df6d33576209`. Docker publish run `37462654450`, release `v1.0.0-alpha.15`, built and verified its control-plane digest but failed the HIGH vulnerability scan on `league/commonmark` 2.10.1, advisory GHSA-3q6v-r5mr-hxv8. Promotion and Swarm dispatch correctly stayed blocked. The dependency is now 2.10.3, with no scanner suppression or severity reduction.

Targeted Composer resolution also removes the existing Laravel debug-page XSS and Flysystem malformed-UTF-8 path advisories: Laravel 13.12.0 to 13.35.0 and Flysystem 3.34.0 to 3.36.0 stay within the declared major constraints. Vetted PR #26 parts update the Filament 5.8.4 stack, Pail 1.2.7, Pint 1.29.3 and Mockery 1.6.15. Symfony 8.0, Pest 4.7.0, Collision 8.9.4 and the private Action Request dev-alpha reference remain unchanged. Twelve published Filament assets were canonically regenerated, hash-verified against the installed 5.8.4 vendor distributions and retained at mode 0644.

Go uses maintenance patch 1.26.8 in both modules and all three Go image stages. Execution-plane updates are chi 5.3.2, pgx 5.9.2, Sprites SDK 0.1.1, SQLite 1.39.1 with libc 1.66.10, and Gorilla WebSocket 1.5.3. The pgx SQL-placeholder and Gorilla masking-key advisories recorded in the OpenRouter policy operation are resolved. Edge Caddy is 2.11.7 with its required transitive graph; pgx 5.11 stays confined to that separate edge graph. Composer 2.10.3's refreshed image digest and Trivy 0.75.0 are adopted from PRs #36 and #29.

### Technical reasoning

The open dependency PRs were reviewed as inputs, not blindly merged. PR #26 does not update CommonMark and its Pest/Collision patches also force Symfony 8.1, so only the independently vetted subset was retained. PRs #27 and #28 fail existing edge checks because those checks hardcoded Go 1.26.6 and Caddy 2.11.4 while the PRs changed the built versions. The revised checks derive expectations from `infra/edge/go.mod`, demand exact image build-info agreement, fail closed on missing/empty/duplicate metadata, and retain all prior security floors. Sixteen new Python tests cover parser and positive/negative provenance behavior.

Execution-plane pgx stays on the 5.9 security-patch line because 5.11 changes `Rows` interfaces and date/URI behavior. Go 1.27, Symfony 8.1 and newer SDK/SQLite minor lines are not adopted. No general lock upgrade, replacement module, major-framework migration, new PHP/Go application feature, API contract, route, schema, seed migration, inference option or provider allowlist change was introduced.

The compaction failure was test observation timing, not a production persistence defect. Snapshots are serialized by the existing per-chat mutex and sequence guard. The old test could read a pre-compaction three-message row or a legal two-message compacted intermediate before the final write. Its wait now requires both the expected compaction marker and the exact final three-message state, retaining every original assertion. New table and forced-state tests reject both earlier states before accepting the final one. Deadlines and polling intervals are unchanged; no sleeps, retries-to-green or skipped assertions were added.

### Impact assessment

PRs #27, #28, #29 and #36 are covered by the compatible updates and provenance fix; #26 is only partially incorporated, leaving its unrelated test-tool/Symfony minor migration for separate assessment. Feature PR #24 is not accepted as maintenance: it has no current CI evidence, introduces API/auth/webhook/VFS behavior, includes data migrations contrary to the schema-only contract, and conflicts with the current signed artifact-download, model-catalog and module-identity implementations. None of its code is applied.

The existing digest-only, three-component remote vulnerability/secret gates, pin preflight and promotion ordering remain intact. Local archive scans validate the built working-tree artifacts; they are not a claim that the new committed remote digests have already passed GitHub's publication pipeline. Normal direct-push automation remains responsible for that evidence. No manual workflow trigger, release, image promotion, production deployment or cross-repository change was performed.

An external temporary symlink from the former local checkout path supports this still-running Pi session; the real checkout remains `envai-teams`. The bridge and all task-owned test servers, archives and scanner resources are cleanup items, not repository changes.

### Validation steps

The orchestrator independently executed the deterministic pass before the judgment reviews:

- Root Makefile Go suite with Go 1.26.8 and race detection: all packages passed; compaction/predicate/forced-state tests passed 200 repetitions each. Vet, golangci-lint v2.13.2 and gofmt/goimports checks passed with zero lint findings.
- Python verification: 212 tests and py_compile passed, including all 16 new provenance tests; debug UI: 80 tests passed. Actionlint passed all workflows.
- Real `make test-edge`: the updated Go/Caddy provenance, existing security/routing/redaction/capability/ownership/health/SIGTERM checks passed against the production image under the rootless Podman adapter. No test assertion or isolation control was disabled.
- Full root Makefile Pest suite: 2488 passed, 8413 assertions, one pre-existing optional integration skip; no new skips. Full Pint checked 575 files successfully. Composer strict lock validation and platform requirements passed; Composer Audit returned no advisories. Govulncheck returned no vulnerabilities.
- PHP verification used only disposable Postgres 18, Redis 8, a PHP 8.5.11 fixture with phpredis, and read-only contract/doc mounts. A test-only dotenv bind fixed fixture bootstrap warnings without suppressing them; real source dotenv files and provider credentials were not used. All migrations belonged to the isolated testing database, never a shared or production database.
- All three production images were built from the verified working tree. Actual Apache control-plane health/login/assets returned 200; the actual gateway returned health 200, canonical unauthenticated 401 and legacy POST 404, connecting only through the disposable PgBouncer. Both runtime probes were healthy. No provider inference call was made.
- Trivy 0.75.0 was downloaded from its official release and checksum-verified. All six archive scans returned exit 0: HIGH/CRITICAL vulnerabilities and full-severity secrets for control plane, execution plane and edge. The private database was updated on 2026-10-06; a stale global cache was not used for scans. These are archive-scan results, distinct from the unchanged remote-digest GitHub scan gate.
- New Python verification coverage: 148/150 executable statement lines, 98.67 percent. Bash delta coverage: 11/12 strict physical executable lines, 91.67 percent, and 11/11 logical statements; the multi-line awk assignment's closing-line attribution and unexercised diagnostic fallback sides are explicitly recorded. Embedded awk paths are exercised by parser success/missing/duplicate/empty cases. Go application delta coverage is N/A because only test harnesses changed and Go excludes `_test.go` from its application coverage profile. Dependencies, lock artifacts, generated vendor assets and documentation are non-executable/generated maintenance deltas.
- Hybrid quality judgment: PASS. Focused dependency/CI security judgment: PASS. Both reviews were read-only and response-only; no application behavior or safety gate was waived.

Local logs, scan reports, image hashes, asset provenance and instrumented coverage evidence are retained outside Git in `/tmp/envai-teams-ci-repair/`. Initial failures from missing fixture mounts or absent dotenv were resolved by correcting only the disposable environment; Composer home caches were removed before publication rather than accidentally committed.

## Update 2026-10-06: publication verified and CI warnings removed

### Summary of changes

The dependency/provenance/compaction slice was committed as `32697c8a9c463cc6f4da7239ba4d96672ab65852` and pushed directly to `alpha` through the already verified repo-admin bypass. Release run `37502996154` passed all seven jobs and published `v1.0.0-alpha.16`. Docker publish run `37503405530` passed validation, all three component build-and-scan jobs, promotion, normal Swarm Renovate dispatch and KChat notification. The former CommonMark scan blocker is therefore resolved on the actual remote digests, not merely on local archives. No deployment stack or other repository was edited.

A second, bounded configuration slice addresses warnings observed in that successful run: missing monorepo cache paths in both crane setup-go steps, deprecated Node 20 transitive cache actions, and the announced `ubuntu-latest` migration to Ubuntu 26. Both cache steps now use `apps/execution-plane/go.sum`; the Trivy composite uses the verified v0.36.0 full commit pin; all 13 jobs in the six workflows remain on their actual current platform, `ubuntu-24.04`.

### Technical reasoning

The Go setup warning looked for a root `go.mod` even though this repository's module lives under `apps/execution-plane`. Explicit cache input fixes the lookup without disabling the cache. Existing Go CI already uses the same tracked checksum file.

Official Trivy action v0.36.0 resolves the Node deprecation through pinned Node 24 cache/checkout dependencies. Its annotated tag object `a9c7b0f06e461e9d4b4d1711f154ee024b8d7ab8` was independently peeled to commit `ed142fd0673e97e23eac54620cfb913e5ce36c25` through git and GitHub metadata; the commit, not the tag object, is pinned in both scan steps. Its setup-trivy and cache trees were inspected, including environment isolation and token handling. Trivy CLI stays explicitly at 0.75.0.

Runner pinning holds the current Ubuntu 24.04 execution environment rather than silently adopting a future OS image. These changes do not alter app dependencies, modules, assets, API behavior, credentials, permissions, triggers, timeouts or concurrency. All vulnerability/secret severity, exit-code, remote digest, evidence and promotion gates remain unchanged.

### Impact assessment

The action update removes the deprecated transitive runtime; the explicit cache path avoids unnecessary download/cache warnings; the runner labels prevent an unrequested Ubuntu 26 migration. The regression inventory intentionally covers the current six workflows and must be updated alongside any legitimate future workflow addition.

No manual GitHub workflow, release or production deployment was triggered. The release and image publication above were the repository's normal push automation. PR #24 remains unmerged; dependency PR intake decisions from the preceding section remain unchanged.

### Validation steps

- The orchestrator independently ran py_compile and all 228 Python tests, including 16 new workflow-hardening cases. Real workflow inputs and negative temporary mutations prove rejection of `ubuntu-latest`, missing cache paths, deprecated Trivy action pins and downgraded scan exit codes.
- Actionlint passed all six workflows; `git diff --check` was clean.
- New verification coverage measured by the orchestrator: 197/211 executable statement lines, 93.36 percent. Workflow configuration coverage is N/A; application executable delta is zero in this slice.
- Hybrid quality judgment: PASS. Focused action/credential-bearing pipeline security judgment: PASS, read-only and response-only.
- Source review confirmed 13 pinned runner jobs, four valid setup-go cache inputs, two consistent full-SHA Trivy pins and unchanged explicit Trivy 0.75.0 enforcement inputs.

The following publication of this second slice must be verified on its own Release and Docker publish runs; the preceding alpha.16 result is evidence for the first slice only.

### Verified closure

Second-slice commit `9f814394ad85dc42c32730ac30596026bbeec5ce` was pushed directly to synchronized `alpha`. Release run [37508069764](https://github.com/digitalygo/envai-teams/actions/runs/37508069764) completed successfully; Docker publish run [37508513577](https://github.com/digitalygo/envai-teams/actions/runs/37508513577) completed all seven jobs successfully, including three remote-digest vulnerability/secret scans and promotion. Its complete log contains no targeted cache-restore, Node 20 or Ubuntu migration warning. This verifies the second configuration slice, separately from alpha.16.

Renovate automatically closed PRs #27, #28, #29 and #36 as superseded; they were not blindly merged. PR #26 remains open for its unadopted test-tool/Symfony minor migration, with a review comment identifying the incorporated subset. PR #24 remains open and unmerged, with its contract, seed-migration and current-CI blockers recorded in a review comment.

Task-owned PHP/Postgres/Redis/PgBouncer/gateway/control-plane containers, network, production test images, vendor installation, test-only dotenv placeholder and large scanner/archive/cache artifacts were removed. Audit logs and small provenance/coverage reports remain outside Git. Pre-existing volumes, foreign images and generic dependency/build caches were preserved. The temporary old-path bridge is removed as the final session cleanup step after publication checks; the real checkout stays `/home/luca/Documents/github-digitalygo/envai-teams`.

## Update 2026-10-22: Go X.509 image remediation and verified republication

### Summary of changes

User-approved correction of the failed [alpha.9 Docker publication](https://github.com/digitalygo/envai-teams/actions/runs/39635193380) updates all four Go builder/dev references in `Dockerfile.execution-plane`, `Dockerfile.edge` and `Dockerfile.scenario-gateway` from Go 1.26.9 to digest-pinned Go 1.26.10 on Alpine 3.24. Both module Go directives, the edge verification floor and the active execution-plane README version match. Commit `432b32e324bb0e0506d8537d92e60256ac149983` is published on `alpha`; normal automation created [v2.0.0-alpha.11](https://github.com/digitalygo/envai-teams/releases/tag/v2.0.0-alpha.11), and all three images passed remote scans and promotion.

### Technical reasoning

Trivy reported HIGH `CVE-2026-111943` in Go 1.26.9's `crypto/x509` standard library in both the gateway and first-party Caddy binary. The [official Go advisory GO-2026-6809](https://pkg.go.dev/vuln/GO-2026-6809) and [Go release history](https://go.dev/doc/devel/release) identify 1.26.10 and 1.27.3 as corrected. Staying on the 1.26 maintenance line is the smallest compatible correction; no Caddy, application dependency, API, model, schema or provider policy changes are needed.

The official `golang:1.26.10-alpine3.24` OCI index digest `sha256:9ce231b28998b32e116927c61aa5c406183061d4f3f2d61b292c88e7f6bdf7ca` was independently verified with Skopeo metadata and a SHA-256 of raw manifest bytes. The edge check still requires exact build-info agreement with its module manifest, now rejects matching but vulnerable 1.26.8 and 1.26.9 builds, and accepts a matching future patched toolchain. Regression tests pin the same immutable version/digest across production, dev and scenario stages. Existing Caddy and module security floors remain enforced.

### Impact assessment

The application dependency graphs and both `go.sum` files are unchanged. Runtime users, image capabilities, read-only operation, routing, logging, health checks, CI scan severities, secret/config scanning, failure thresholds and promotion ordering are unchanged. No vulnerability exclusion, scan suppression or manual image promotion was added.

A concurrent upstream PHP/runtime/demo-seeder correction, `39f2b5ccba9a567d9ecb352b0966cb85e5e07dc1`, arrived after initial verification. It was incorporated by fast-forward without overwriting either task. All Go, edge, contract and patched build inputs remained byte-identical; Python and debug UI checks were rerun against the updated PHP/workflow fixtures. This Go operation does not claim authorship of that independent PHP correction.

### Validation steps

Parent independently ran root Makefile workflows through a private ignored verifier under `tmp/go-x509-verification-20261021/`:

- Full Go suite on Go 1.26.10 with race detection, serial package execution and read-only module resolution: 34 packages pass. Go vet and module verification pass independently.
- Python automation suite: 252 tests pass. Debug UI suite: 158 tests pass. Shell syntax and diff checks pass.
- Real `make test-edge`: all routing, streaming, redaction, module-derived Go/Caddy provenance, non-root ownership, capabilities, hardened tmpfs, health and shutdown assertions pass. The modified executable security-floor line executes, 1/1 covered.
- Tracked Python verification delta: 41/41 executable lines covered; combined with the shell floor, 42/42, 100 percent. Compiler/module/image-pin data has no application executable-line denominator. Private adapter/trace helpers pass 64 tests with 98 percent aggregate branch-aware coverage.
- Actual locally built gateway and edge binaries report Go 1.26.10. Four Trivy 0.75.0 scans against Docker archives pass with a fresh private database: HIGH/CRITICAL OS/library vulnerabilities and full-severity secrets including image configuration. Both images have zero gated OS and Go-binary vulnerabilities. These local artifacts are distinct from the subsequently scanned remote digests below.
- Independent quality PASS and focused security PASS bind the unchanged 20-file source/verification package `252525f882c32b76617b6dc6a3a47701a32a46e65f92007b9695fa94cf8a2ae1`. Current/curated/read-only container manifests agree; after the upstream fast-forward the selected manifest is `4efef8fdda3ed221fd99d15991ab75b847dcd83dd4062363f832ae7a0858263e`.

The optional extra `go mod tidy -diff` probe reports only reordering of three existing checksum rows. The removed and inserted rows are the identical multiset, source `go.sum` is byte-identical to the task baseline, and required tests, vet and verification pass. This non-delta formatting signal was recorded rather than changing dependency evidence to make an extra probe green.

Initial local failures were verifier-fixture issues, not unresolved application failures: omitted safe PHP fixtures, rootless namespace ownership, Compose provider selection, a private race-test compiler/cache requirement, Make PID escaping, Podman's tmpfs syntax, the edge file-capability bounding set, temporary Trivy database capacity and archive format. They were corrected only in the private verifier. Real positive and fail-closed negative probes verify the adapter preserves UID/GID, 0700 modes, 8 MiB limits, noexec/nosuid, read-only rootfs and capability boundaries. No actual dotenv, provider credential, customer corpus, production database or host container socket was exposed.

### Verified publication and cleanup

[Release run 39778031760](https://github.com/digitalygo/envai-teams/actions/runs/39778031760) passed every job, including the full remote PHP suite, Pint, Go/race, golangci-lint, edge integration and debug UI contracts. [Docker publish run 39778524217](https://github.com/digitalygo/envai-teams/actions/runs/39778524217) passed all seven jobs: validation, all three component build-and-scan legs, promotion, normal Swarm Renovate dispatch and notification.

Downloaded per-component scan evidence matches the release SHA. GitHub Packages metadata independently confirms each scanned digest has tags `2.0.0-alpha.11`, `2.0.0-alpha.11-432b32e324bb` and `alpha`:

- Control plane: `sha256:812b8c9247fe85d43e2ca13e2ad1fe117b5524a5adab7c5119c4c7bc8be63746`.
- Execution plane: `sha256:c9e891b73bd72be92ef7efa9c0e73aba7473814925570afc77509a98b144128d`.
- Edge: `sha256:6fd6c9d35d86c74d1b422e1264e923bb5a1a6471abb993285e4c4ce2866f0241`.

The Go blocker is resolved on the actual published artifacts, not just a local rebuild. Existing alpha.9 evidence remains historical and was not relabeled or promoted retroactively. No SSH, deployment or manual Swarm source change occurred; normal repository automation alone dispatched Renovate.

Task containers, networks, volumes, SDK/runtime images, labelled intermediates, archives and the large private Trivy database were removed. Pre-existing development/scanner images and unrelated resources were preserved. Small private logs, coverage and remote evidence remain. This audit-only update adds no executable behavior; its tests/coverage are N/A beyond Markdown/link/diff checks and normal publication CI.

## Update 2026-10-30: edge go-jose remediation, phase A checkpoint

### Summary of changes

In the isolated `alpha` clone at baseline `56f41fdbad7528906e4a343f24178686617c2ce4`, `infra/edge/go.mod` selects go-jose/v4 v4.1.6 instead of v4.1.5 and `infra/edge/go.sum` adds authentic module checksums. `infra/edge/edge-integration-test.sh` checks both the declared version and the installed Caddy dependency against v4.1.6. Four added cases in `.github/scripts/tests/test_edge_integration_versions.py` accept patched and future versions and reject vulnerable or missing dependencies.

### Technical reasoning

The [failed beta image scan](https://github.com/digitalygo/envai-teams/actions/runs/41089138334) reported fixable HIGH CVE-2026-116587 in the Caddy binary. The [maintainer advisory](https://github.com/go-jose/go-jose/security/advisories/GHSA-mgcc-cww5-fp2q) and [v4.1.6 release notes](https://github.com/go-jose/go-jose/releases/tag/v4.1.6) identify the minimal correction. The patch bounds RSA JWK parsing, with a documented default 4096-bit modulus limit. Caddy v2.11.7, Go 1.26.10, standard-module imports and every unrelated selected dependency remain unchanged. Non-selected old checksum rows remain; the optional tidy diff also proposes removing unrelated existing x/net rows, so it was not applied.

### Impact assessment

Only the edge dependency graph changes. No routing, application source, API, schema, runtime privilege, workflow, scan threshold or exclusion changes. The unchanged fixable HIGH/CRITICAL gate passes locally, but the image is not vulnerability-free: the complete scan retains seven findings in unchanged dependencies, including an unfixed HIGH in go-jose/v3 v3.0.5. Removing or upgrading those dependencies requires separate scope.

Phase A explicitly stops before commit, push, workflow execution or beta promotion. No publication or deployment is claimed. The checkpoint report and raw evidence are retained at `/home/luca/artifacts/envai-teams-beta-fix-447584/implementation-report.md` and its sibling `evidence/` directory.

### Validation steps

- Leader-owned Python release and edge contracts: 275 tests pass, including 27 focused edge-version tests. Compilation, shell syntax and diff checks pass.
- Real root `make test-edge`: 96 assertions pass, including routing, streaming, redaction, ownership, context hygiene, health, shutdown and actual binary provenance. A separate optional Bash xtrace run also passes.
- The module list contains 599 entries before and after, with only go-jose/v4 changing. Module verification passes both through tooling and in the genuine pinned image build.
- Actual binary: Go 1.26.10, Caddy v2.11.7, go-jose/v4 v4.1.6 and 135 standard Caddy modules. The tested Docker archive has SHA-256 `3fa2615b21062b4bc390102dc2cd471bf4e5cf363a4e6a03812302fa2fa9ae7c`; its config/image ID is `ebe675d21fbbf7eb393162470dfce498f7d05ce64e1471d0366768bed4b33225`.
- Official checksum-verified Trivy 0.75.0 scans that exact archive using a fresh database: fixable HIGH/CRITICAL OS/library gate exit 0, full-severity secret/config gate exit 0. The separate unrestricted JSON report preserves all seven residuals.
- Changed executable-line coverage: Python 21/21 and shell 3/3, both 100%. Module metadata and this audit-only Markdown update have no application executable-line denominator.
- Hybrid quality judgment PASS and focused read-only security judgment PASS. Remaining advisories are disclosed in the external report.
- The private Podman adapter stays outside Git. Docker metadata, non-root ownership, read-only operation, noexec/nosuid and capability semantics are retained; artificial tmpfs-size and PID caps are omitted locally as explicitly required. Only synthetic loopback fixtures ran.
- Task containers and networks are gone. Owned caches, duplicate archives and identified build intermediates were removed; the original tested archive, scanner binary, complete scan reports and small evidence remain for independent readback. Existing unrelated services were not touched.

## Update 2026-11-09: manual self-hosted runner smoke test

### Summary of changes

Published [commit 181b255](https://github.com/digitalygo/envai-teams/commit/181b255dd234f4b1b364e0a0285f21ebcd02b4cd) directly to the resolved default branch `alpha`, adding `.github/workflows/self-hosted-runner-smoke.yml` and extending `.github/scripts/tests/test_workflow_hardening.py`. The single authorized [manual smoke run](https://github.com/digitalygo/envai-teams/actions/runs/42603520926) completed successfully on runner `ci-contabo-01`, ID 138, in organization runner group `ci-contabo`, ID 3.

### Technical reasoning

No existing workflow was an innocuous runner probe: the manual build trigger creates a release-eligible commit, and the dispatchable CI workflows run complete suites. The new workflow accepts only `workflow_dispatch`, declares `permissions: {}`, and performs one bounded local Bash step with no checkout, actions, secrets, network probes, installation, application build, or deployment. Exact runtime checks prove runner name, Linux, x86_64, service username, and non-root execution before reporting Git and Python versions.

The new workflow has its own inventory and strict contract/execution tests. The six existing workflows, all fourteen current `ubuntu-24.04` pins, five setup-go entries, scan gates, and release semantics are unchanged. Earlier thirteen-job trace counts remain historical; the current source is authoritative. The actual script is exercised through temporary command fixtures for success and incorrect identity, root, unset identity, and missing or failing tools.

### Impact assessment

The user explicitly authorized preparation, a normal direct commit/push to `alpha`, and exactly one smoke dispatch. Immediately before publication, the operator verified active `lucanori` membership in `digitalygo/repo-admin`, team ID 17562211, and the applicable active ruleset 13725978 with its existing always-bypass. No force push or repository policy change occurred.

All eleven pre-existing dirty documentation and trace files remain byte-identical and unstaged, as recorded in the ignored `substrate/traces/status/2026-11-09-self-hosted-runner-smoke-test-preexisting-changes.md`. Only the two reviewed implementation files were committed. This audit extension remains local and unstaged rather than causing a second ordinary CI run solely to publish its results.

The push also invoked the unchanged [ordinary CI workflow](https://github.com/digitalygo/envai-teams/actions/runs/42603388098), as disclosed before authorization. All eight jobs passed on the same published SHA, including PHP tests, Pint, Go tests, golangci-lint, debug UI contracts, edge integration, Python automation, and the release check. The release engine reported `released=false` with `reason=no_eligible_commits`; the latest release remains `v2.0.1-alpha.2`, so no new image publication or deployment followed this commit. No existing application job was migrated to the new server, and the smoke probe does not establish container-build or application-dependency readiness. The group policy remains all existing and future private digitalygo repositories, excluding public repositories.

### Validation steps

- Parent-owned Python compilation and the complete release-automation unittest suite pass: 289 cases, including 31 workflow-hardening cases. No test was deleted or skipped.
- Changed executable Python statements are covered 152/154; the only uncovered new lines are defensive extraction fallbacks. Whole hardening-module coverage is 361/377 statements, displayed as 96 percent. Declarative workflow structure has executable coverage N/A; its actual inline Bash success and failure behavior is tested directly.
- Actionlint 1.7.12 passes all seven workflows with only the independently verified custom `ci-contabo` label recognized through its narrow unknown-label diagnostic filter. All workflow YAML and Renovate JSON parse; the extracted actual Bash passes shellcheck and `bash -n`; diff whitespace checks pass.
- Independent quality judgment is PASS, with non-blocking suggestions for future exact-label and failure-suppression mutation assertions. The current workflow has exactly the approved labels and no failure-suppressing configuration. Focused read-only security judgment is PASS with no blocking finding.
- GitHub job 129113506478 confirms runner ID 138, group ID 3, all four expected labels, successful setup, successful probe, and successful completion against the published SHA. Logs confirm `github-runner`, UID 999, Linux x86_64, Git 2.47.3, Python 3.13.5, and the final success marker.
- No provider calls, package installation, source checkout, build, deployment, host configuration change, or secret dump was performed by the smoke workflow. Temporary local command fixtures were cleaned up; small coverage evidence remains under `/tmp/envai-teams-runner-smoke-nlMDth9O/`.

## Update 2026-11-28: Console release image

### Summary of changes

The local `alpha` change adds `Dockerfile.console` target `console-runtime` to the release pipeline as `ghcr.io/digitalygo/envai-teams-console`. The [CI specification](../../../.github/ci-spec.md) records the user's approval to keep GitHub-hosted runners for the five jobs in `docker-publish.yml` only.

### Technical reasoning

The edge already expects the console as a separate static upstream. The release workflow now builds and pushes four images by digest, scans each remote digest for vulnerabilities and secrets, and requires all four evidence files before tagging. It checks that the release event commit and the fully qualified release tag match before any build. Each image retains the normalized version in its runtime environment; the console browser build does not receive it.

### Impact assessment

The changes are local and uncommitted. No release, push, or registry publish occurred. The Swarm repository, manifests, runtime, and existing dispatch payload were not changed. Image availability after a future release will not itself fix a deployment that lacks the console service.

### Validation steps

- Python compilation, all 306 release automation tests, `actionlint`, and `git diff --check` passed. All three changed executable Python lines were covered. The actual release-validation and KChat shell steps were tested locally with temporary fixtures.
- `make test-console-make`, isolated `make test-edge`, and `make console-image` passed. Inspecting the local console runtime confirmed the prerelease version in `DIGITALYGO_CONTAINER_VERSION` and UID/GID `65534:65534`. Docker was used for the isolated build and integration test after the Podman attempt was incompatible. Temporary containers and networks were removed.
- Independent quality and security reviews passed. Remote build, Trivy image scans, tag promotion, and delivery were not run. The local dependency scan remains a prerequisite before publishing.

## Update 2026-11-29: Release dependency preflight

### Summary of changes

The console lockfile resolves `follow-redirects` to `1.16.2` for CVE-2026-116689. The control-plane asset lockfile resolves patched Axios, Concurrently, Vite, and their dependencies within the existing manifest ranges. The application source, Dockerfiles, deployment manifests, and workflows are unchanged by the dependency fixes.

### Technical reasoning

The initial Trivy filesystem scan found a fixable high-severity finding in the console lockfile. Including development dependencies also revealed one critical and 17 high findings in the control-plane lockfile, which is installed in the production asset build stage. Updating the locked dependency graph keeps the existing scan enabled and the build reproducible.

### Impact assessment

The full filesystem scan reports no remaining fixable high or critical findings across the inventoried roots. Lower-severity findings still present in the console, PHP, and Go inventories are not remediated by this dependency update. No registry image scan or rollout is implied. The existing release workflow can dispatch Renovate to Swarm after a successful promotion, and this integration remains unchanged.

### Validation steps

- Trivy 0.75.0 with `--include-dev-deps --scanners vuln --ignore-unfixed` detected six dependency inventories and no findings in the updated control-plane JavaScript lockfile. The vulnerability database was updated at 2026-11-28 19:00 UTC. The report digest is `f18a08137bfef6bd7f2c30c77293738310e660ae46a5130538685f29a19ba644`.
- The isolated control-plane image assets stage passed the Bun 1.4.2 frozen install and Vite 8.4.0 build. The manifest points to both generated CSS and JavaScript assets. All 306 release automation tests passed. The console frozen install, typecheck, export, and 93 targeted API and authentication tests passed.
- Quality and security review passed for the lockfile changes. Changed executable line coverage does not apply to the lockfiles.

## Update 2026-11-29: Console runtime scan remediation

### Summary of changes

The [alpha release image workflow](https://github.com/digitalygo/envai-teams/actions/runs/46289477768) built the console, but Trivy rejected the Alpine packages and dependencies embedded in the upstream Caddy binary. Promotion and Swarm dispatch were skipped. The console now compiles upstream Caddy 2.11.9 from source with the pinned Go 1.26.10 toolchain and uses a digest-pinned Alpine runtime with package updates.

### Technical reasoning

Updating the official Caddy image and its Alpine packages still left CVE-2026-78661 in `golang.org/x/net` 0.60.0. The console's dedicated Go module resolves `x/net` to 0.62.0 and `go-jose/v4` to 4.1.6, following the edge's source-build approach without coupling their contexts. The Dockerfile verifies module checksums and builds without modifying the module graph. The resulting binary has no file capabilities.

### Impact assessment

The console still serves the static export as `65534:65534` on port `8080`. The prebuilt and ResendBox variants continue to use the same base stage. Routing, release gates, and Swarm integration are unchanged. No commit, push, release, or deployment was performed for this update.

### Validation steps

- The actual console release target built locally. Its binary reports Go 1.26.10, Caddy 2.11.9, `x/net` 0.62.0 and `go-jose/v4` 4.1.6. Trivy 0.75.0 found no fixable high or critical vulnerabilities and no secrets in the local image archive using the release scan policy. Remote digest scanning remains unverified for this update.
- All 308 release automation tests, seven ResendBox tests, `make test-console-make`, and the isolated `make test-edge` passed. The Caddy entry point ran in HTTP integration tests; statement coverage was not instrumented. Quality and security reviews passed.

### Follow-up: Workspace browser test synchronization

The [release run for the Caddy correction](https://github.com/digitalygo/envai-teams/actions/runs/46295160695) stopped before publication. One of 226 browser tests counted a legitimate asynchronous workspace skill read as an extra request during a later invalid navigation. The test now waits for the saved file content in the editor before capturing the request count. The strict no-request assertion remains unchanged. The four filesystem tests passed five consecutive repetitions locally with retries disabled. No application code or deployment configuration changed in this follow-up.

## Update 2026-12-08: Repair the three failing PR checks locally

The [Teams OCR PR](https://github.com/digitalygo/envai-teams/pull/50) had three failing jobs at `81bfcf4`. The local candidate reads anchored service blocks without changing the retention assertions, checks spreadsheet renderer prerequisites and provisions missing ReportLab into a job-local Python environment, and makes the tenancy test helper roll back its dependent migrations newest first. The five Go lint findings were fixed without suppressions. Production migrations, runner selection, workflow permissions, and release gates are unchanged.

Verification included 354 Python tests, full-tree golangci-lint with no findings, 129 focused PHP tests with 1,354 assertions, and offline OCR conformance with 92 assertions. The earlier complete PHP test run covered all 5,117 passing tests; the independent final full run did not finish. An ordinary full reverse migration on disposable PostgreSQL succeeded. The OCR model retained 13,996 states and 531,848 transitions with zero violations.

Publication was initially blocked because the [CI specification](../../../.github/ci-spec.md) did not cover the existing hosted PR jobs and the media fallback still used the host package manager. No check was bypassed.

### Follow-up: Authorize PR #50 and isolate media provisioning

The requester authorized the eight existing Ubuntu 24.04 hosted jobs for the `pull_request` event of PR #50 only. The CI specification records the temporary exception separately from the release-publish exception. Workflow files, permissions, runner routing, and release gates are unchanged.

The media helper now constructs its fallback in a disposable, digest-pinned Ubuntu container from a fixed signed Noble snapshot. Only six validated media wrappers are exported to the job; their library path is process-local. Python wheels are hash-checked and use a job-local environment. Tool, font, and renderer checks run before activation. The host package manager is no longer used.

The final candidate passed 387 Python tests, 5,117 PHPUnit tests with 13 skips, the scoped Pint check, and the 92-assertion offline OCR conformance case. The Noble bootstrap was verified without preinstalled media tools. The unchanged Go delta retained its pinned lint, test, and formal model evidence. Independent quality and defensive reviews passed. Fresh dependency and secret scans found no fixable high or critical findings and no secrets. No release or deployment was authorized.
