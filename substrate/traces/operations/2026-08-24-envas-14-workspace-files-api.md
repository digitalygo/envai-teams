---
status: completed
created_at: 2026-08-24
updated_at: 2026-09-02
files_edited:
  - apps/control-plane/app/Actions/v1/Workspace/StoreWorkspaceAction.php
  - apps/control-plane/app/Actions/v1/WorkspaceFile/IndexWorkspaceFileAction.php
  - apps/control-plane/app/Actions/v1/WorkspaceFile/CreateWorkspaceFileAction.php
  - apps/control-plane/app/Actions/v1/WorkspaceFile/UpdateWorkspaceFileAction.php
  - apps/control-plane/app/Actions/v1/WorkspaceFile/DeleteWorkspaceFileAction.php
  - apps/control-plane/app/Actions/v1/WorkspaceFile/DownloadWorkspaceFileAction.php
  - apps/control-plane/app/Actions/v1/WorkspaceFile/ConvertToPdfWorkspaceFileAction.php
  - apps/control-plane/app/Http/Requests/v1/WorkspaceFile/
  - apps/control-plane/app/Http/Resources/v1/WorkspaceFile/WorkspaceFileResource.php
  - apps/control-plane/app/Rules/WorkspaceFilePath.php
  - apps/control-plane/app/Rules/WorkspaceFileContent.php
  - apps/control-plane/app/Services/FakeFilesystem/FakeFilesystemClient.php
  - apps/control-plane/app/Services/FakeFilesystem/WorkspaceFileService.php
  - apps/control-plane/app/Services/Pdf/PandocPdfConverter.php
  - apps/control-plane/resources/pandoc/reject-active-content.lua
  - apps/control-plane/bootstrap/app.php
  - apps/control-plane/config/envai.php
  - apps/control-plane/routes/api.php
  - apps/control-plane/docker/8.5/Dockerfile
  - apps/execution-plane/internal/orchestrator/calculator_test.go
  - packages/contracts/openapi.yaml
  - packages/contracts/README.md
  - docs/envai-aaas-progetto.md
rationale: Implement ENVAS-14, a six-action workspace file api over the external fake filesystem with sandboxed pandoc pdf conversion, validated by solution architect, quality gate and security review
supporting_docs:
  - https://github.com/digitalygo/envai-api/pull/22
---

# Workspace files api over the fake filesystem

## Summary of changes

Added six authenticated Laravel endpoints under `/api/v1/workspaces/{workspace}/files` (index, create, update, delete, download, convert-to-pdf) that proxy the external vfs command api, plus the supporting transport (extended `FakeFilesystemClient` with typed failures), validation rules, service layer, sandboxed pandoc+WeasyPrint pdf conversion in the control-plane image, OpenAPI contract updates to 1.2.0 and product doc alignment.

## Technical reasoning

The issue owner required one implementation covering all ffs collections with api-key auth and JSON responses. The solution architect evaluated per-collection routes versus a generic path-based surface and recommended the latter: it covers wiki, skills, `MEMORY.md` and any future path with exactly six actions, matching the repo's one-action-per-endpoint rule without collection adapters. The fake filesystem stays an external api: no models or migrations were added, per the repo directive that agents never see ffs state as database rows. Paths are validated twice (request-level `WorkspaceFilePath` rule and client-level mapper) and always mapped under `/workspaces/{id}` for isolation. Pdf conversion uses pandoc 3.1.3 + WeasyPrint installed in the Sail image, invoked via Symfony Process argument arrays in `--sandbox` mode with risky reader extensions disabled (`raw_html`, `raw_attribute`, `attributes`, `bracketed_spans`, `fenced_divs`, `yaml_metadata_block`) and a lua filter that clears every AST attribute, strips links to text, removes images/raw/cite/include nodes, empties metadata, and scrubs literal `url()`/`@import` from text nodes so WeasyPrint never receives a fetchable reference. Inputs are limited to `.md`, `.markdown`, `.txt`; the route is throttled at 10 requests per minute per user mirroring image-route conventions.

## Security findings fixed during review

The dedicated security review blocked once with two findings, both fixed:

1. High CWE-918 SSRF: the initial lua filter removed link/image/raw nodes but left CSS-bearing attribute remnants and literal text; WeasyPrint would have fetched internal URLs from engine-facing HTML. Fixed by disabling the reader extensions listed above, full-AST attribute clearing, and the `Str` handler scrubbing residual `url(...)`/`@import` text discovered by the new regression test that asserts zero fetchable references in the HTML WeasyPrint receives.
2. Medium CWE-400: unbounded conversion concurrency on an expensive process-spawning endpoint. Fixed with `throttle:10,1` on the convert-to-pdf route only.

Cross-workspace ownership denial returns 403 `access_denied`, following the sibling chats/completions convention in the same route group instead of the initially proposed 404; documented as such in the OpenAPI contract.

## Validation

- Full laravel suite: 1855 passed, 5719 assertions, 1 pre-existing risky test (`Image/ProvidersAndFallbackTest`, confirmed present at baseline).
- Per-endpoint feature suites under `tests/Feature/Http/Actions/v1/WorkspaceFile/`: 95 tests total across six files, including api-key auth, cross-workspace denial with zero vfs calls, vfs error mapping and rate limiting.
- Unit suites for transport (44 cases), service orchestration, validation rules and converter (including real-pandoc smoke executing inside the rebuilt Docker container).
- Quality gate converged to PASS after packaging corrections (manifest statuses, changed-line counts, comment removal in the lua filter, config limits wired into `WorkspaceFileContent`). Cumulative security review PASS on the final staged tree.
- `openapi.yaml` parses with 122/122 refs resolving; redocly lint delta-neutral against baseline.

## Limitations

- No numeric coverage metric available (no pcov/xdebug); branch-level evidence documented instead.
- Update existence check is not atomic against concurrent deletes (the vfs exposes no atomic update-only command); accepted TOCTOU for v1.
- Truncated reads fail closed with 422 `file_too_large` rather than serving partial content.
- The YouTrack ENVAS project has no State custom field configured, so the issue could not be moved to a verification state; a completion comment was posted instead and field creation awaits an owner decision.

## Delivery

Branch `feature/envas-14-fakefilesystem-api`, two commits (`feat(control-plane): add workspace files api with pdf conversion`, `docs(contracts): document workspace file api`), pushed and opened as PR #22 toward `alpha`. YouTrack ENVAS-14 updated with a completion comment referencing the PR.

## Update 2026-08-25: conversion delegated to the fake filesystem service

Team review flagged that pdf conversion already existed in `digitalygo/fake-filesystem-for-agents` (`POST /v1/filesystem/commands/convert_file`, shipped since v1.0.0). Solution architect validated the claim against the upstream repo and designed the delegation; commit 0c9fef2 on the same branch implements it:

- Local pandoc+WeasyPrint stack removed entirely (services, lua filter, Dockerfile packages, config keys); the control-plane image no longer ships pandoc.
- `convert-to-pdf` remains a Laravel authenticated facade: metadata guard -> vfs `convert_file` with workspace-confined crypto-random temp destination (`overwrite:false`, single conflict retry) -> binary fetch via `GET /v1/filesystem/binary` -> `%PDF` + size validation -> cleanup in `finally` (failure logged, never breaks flow).
- Downloads switched from `read_file` to the binary endpoint (correct transport for blob content), streamed with early Content-Length rejection and mid-stream cap enforcement.
- Security review PASS with one documented residual accepted risk: the ffs-side pandoc sidecar runs unsandboxed per that repo's own security review; full closure requires upstream hardening (sandboxed converter without network egress, authenticated tenant-scoped vfs APIs, process limits) in fake-filesystem-for-agents.
- Suite at 1866 passed (+1 pre-existing risky); slimmed image builds clean; PR #22 updated with follow-up commit and comment.

## Update 2026-09-02: alpha fast-forwarded into the feature branch

### Summary of new work

The branch was fast-forwarded from baseline `6ae14b6e476008b39004141568ae376b61bed816` to `b3e9ae9b74ad436ea0beb0433e1cfda996037d59` (tip of `origin/alpha`) using a targeted fetch of `origin/alpha` followed by `git merge --ff-only`. The merge completed without conflicts and the topic branch is now identical to `origin/alpha` (divergence `0 0`). No rebase, force operation, conflict resolution, push, migration, or hand-authored source change occurred. The 19 incoming alpha commits bring user-scoped client-tool registration and runtime, Ed25519 signing-key envelope work, api/contract/edge updates, debug UI, and SDK foundation documentation; this update records their themes only and makes no claim that they alter ENVAS-14 behavior.

### Technical reasoning

The topic branch needed the current alpha tip as its base before further ENVAS-14 work. `--ff-only` was chosen because the baseline was a direct ancestor of `origin/alpha`: a fast-forward reproduces the upstream history exactly, adds no merge commit, and rewrites nothing, unlike a rebase or a merge commit. The branch's previously configured remote tracking branch had been deleted; the deleted topic upstream was not used; a targeted fetch of `alpha` was used, and the obsolete topic upstream configuration was left untouched. The branch was not pushed, its remote tracking branch was not recreated, and no remote configuration was changed as part of this update.

### Impact assessment

- Future commits on `feature/envas-14-fakefilesystem-api` build from the alpha tip `b3e9ae9b74ad436ea0beb0433e1cfda996037d59`.
- The incoming commits were validated at the integration level only; their interaction with the workspace files api was not separately audited, so no behavior-specific claim about ENVAS-14 is recorded here.
- No database migration ran and no product source or configuration file was hand-edited; only this operation record was updated after the fast-forward.

### Validation steps

- `docker compose config -q` passed and `make up` brought the stack up cleanly.
- Pint check passed across 475 files; `go vet ./...` passed.
- Laravel tests passed with 1,968 tests, 6,106 assertions and 1 existing risky test.
- `git diff --check` passed; divergence against `origin/alpha` verified as `0 0`.
- Focused security review passed; quality judgment passed.
- Full `make test` is not reported as a pass: it remains blocked only by the pre-existing `TestCalculatorEvaluate/tan(pi/4)` expected-value mismatch, which reproduces identically at baseline `6ae14b6e476008b39004141568ae376b61bed816`, and the `calculator` source, test, `go.mod` and `go.sum` were not part of this merge delta.

## Update 2026-09-02: calculator expectation corrected

### Summary of new work

The calculator test limitation recorded above was resolved by correcting the golden expectation for `tan(pi/4)` in `apps/execution-plane/internal/orchestrator/calculator_test.go` from the unreachable raw V8-ULP string `0.9999999999999998` to the tool's actual formatted output `1`. Only that single test-case line changed; the misleading inline comment about a 1-ULP libm difference was removed with it, and no production calculator code changed.

### Technical reasoning

The expectation had been transcribed from raw double output of a reference implementation instead of from the tool's own `formatResult`, so the test asserted a string the formatter can never emit. In this runtime `tan(pi/4)` evaluates to `1` and formats as `1`, which is correct observable behavior. Aligning the golden value with the tool's actual formatted output fixes the test without touching production code, and deleting the stale comment removes the false implication of a live libm discrepancy that no longer existed in the delta under test.

### Impact assessment

- `TestCalculatorEvaluate` now passes, so full `make test` is unblocked as a routine gate on `feature/envas-14-fakefilesystem-api`; no other test, package, or runtime behavior is affected.
- The blocked-status statement in the fast-forward update above remains unchanged as time-specific evidence of the state before this fix.
- The diff is confined to one test expectation: no schema, contract, route, orchestration, or calculator production surface changed.

### Validation steps

- `git diff` on `apps/execution-plane/internal/orchestrator/calculator_test.go` reviewed: exactly one line changed, replacing the `tan(pi/4)` expectation `0.9999999999999998` and its inline comment with `1`.
- Pint check passed across 475 files; `go vet ./...` passed.
- Full `make test` passed: all Go packages and the Laravel suite with 1,968 tests, 6,106 assertions and the 1 existing risky test.
- Quality judgment passed.
