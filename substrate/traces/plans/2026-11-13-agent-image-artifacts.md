# Agent image generation and artifact tools

## Immutable baseline

User request: port the useful features from PR #24 to a new branch based on alpha, follow digitalygo/dotfiles standards and open a pull request. Alpha baseline: de4439a783c17cafebdd44f310df606f906fda6e. PR #60 is complementary managed Wiki reading, not a dependency. No merge or deployment authorized.

The old image implementation cannot be cherry-picked: its permanent binary copies and legacy download routes violate the current generation-scoped retention contract. Keep control-plane generation, project authorization, billing and encrypted private media authoritative. No model seed or pricing migration is part of this change.

## Plan

1. Add a permission-gated image-generation bridge using the current canonical API, bounded asynchronous waiting and a stable project-scoped idempotency key. Do not persist credentials or generated binary content in the workspace.
2. Add registration of existing generic workspace outputs under `/artifact`, independently of managed `/wiki/artifacts` and without duplicating generated media.
3. Connect parent and child runtime dispatch, expose artifact location metadata in ATP v3, and document configuration and lifecycle limitations.
4. Run delta tests, measure changed executable coverage, perform independent review, and publish a draft PR against alpha. Record passed, failed and unrun checks separately.

## Verification ledger

- 2026-11-13: Reviewed repository AGENTS, CONTRIBUTING and dotfiles standards. Discovered immutable two-hour media retention and current billing/idempotency constraints.
- 2026-11-13: Materialized the authenticated alpha source through GitHub connector. Direct Git transport lacked authentication. Installed the repository-required official Go 1.26.10 toolchain in a temporary workspace. Docker, Podman and PHP are unavailable; Go checks use the root Makefile with a temporary local runner. No live provider calls are planned.
- 2026-11-13: Created `feat/alpha-agent-image-artifacts` from verified alpha SHA. Implementation and verification remain in progress.
- 2026-11-13: Implemented selective port. Images use canonical authenticated API + stable idempotency + authoritative polling; callback is a stateless receipt, not a registry. Generic workspace artifact registration is independent of image retention and PR #60. Generated media are never copied into FFS.
- 2026-11-13: Independent review found that polling errors after acceptance could lose the generation reference. Added `AcceptedError` and safe pending/failed/expired results to preserve the reference and prevent blind resubmission. Cancellation stops waiting, not an accepted provider operation.
- 2026-11-13: Initial full Go run found the expected scaffold assertion still omitted `/artifact`; updated it to assert the additional directory. Two unrelated scenario tests lacked materialized repository fixtures; fetched their unchanged alpha files and reran. No tests were skipped or weakened to obtain a pass.
- 2026-11-13: Final `make go COMPOSE=/tmp/envai-go-compose ARGS='test -race -count=1 -coverprofile=/tmp/envai-final.cover ./...'` PASS for the entire execution-plane Go suite. Changed-statement coverage: 312/316 = 98.73%, counting Go coverage blocks intersecting inserted/modified executable lines. New image client 97.9%; artifact registration 100%. Configuration/contracts/docs coverage N/A; JSON/YAML parsing, identical OpenAPI mirrors and diff whitespace checks pass.
- 2026-11-13: PHP/Pest, Docker/Podman stack, real PostgreSQL/Redis integrations guarded by opt-in test settings, and live external providers were not run. No PHP runtime code changed. Existing guarded tests retain their opt-in behavior; a green local Go suite is not a live deployment or cross-plane integration claim.
- 2026-11-13: User merged PR #60 into alpha at `8f776ba07a17c2b9c9c2a12cc6bcc20214c96445`. Integrated it with a two-parent merge of PR #61. Only overlapping files were the two OpenAPI mirrors; three-way merge was clean and retained both contracts. Managed `/wiki/artifacts` remains distinct from generic `/artifact`.
- 2026-11-13: Remote CI on the original PR head passed Go race tests, debug UI contracts, control-plane CI and release automation. golangci-lint detected unchecked return values in the new image client/tests. Fixed them without weakening tests. Local golangci-lint v2.13.2 now reports zero issues through a temporary root Makefile adapter; full Go `-race ./...` after integrating alpha passes, and image client race tests pass after the final lint fixes. New-head remote CI remains to be checked.
