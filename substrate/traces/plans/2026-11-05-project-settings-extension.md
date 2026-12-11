---
document_type: mycelium-plan
plan_id: 2026-11-05-project-settings-extension
status: completed
created_at: 2026-11-05
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-05
last_updated_at: 2026-11-06
---

# Project settings extension

## Current execution snapshot

- **Status:** Completed.
- **Baseline identity:** `2026-11-05-project-settings-extension`, version 1.
- **Execution baseline:** `f7a79066d4c2e87445fbb8d4aadc84f646bdfbfd` on the user-approved `feature/user-company-projects` branch; unrelated Dockerfile and startup trace preserved.
- **Active phase:** All three phases independently verified.
- **Last verified checkpoint:** Console-only refresh, source-package continuity, and resource cleanup on 2026-11-06.
- **Last successful checks:** Root lint, formatting, typecheck, 1894 unit tests, 178 browser tests, build, image, 627/650 executable delta lines covered (96.46 percent), quality judgment PASS, healthy local console, unchanged other nine services.
- **Open blockers:** None. Two non-blocking review advisories remain recorded below.
- **Required approvals and gates:** User scope and branch approval satisfied. Both deterministic and judgment passes passed. No backend, schema, API authorization, financial configuration or secret changes; no automatic security-specialist review for this frontend-only delta.
- **Next action:** User can use the refreshed local console; no commit, push, real project deletion, or billing activation performed.

## Planner baseline

### Problem statement

Project settings currently contains only a spending-limit editor. The user approved general metadata editing, project-user management before spending limits, explanatory billing errors, and confirmed project deletion at the bottom. The user explicitly rejected a project-information block and requested implicit company admins visible but not removable, plus compatible company members suggested while typing a name.

### Research and evidence

- `apps/console/src/components/settings/project-settings-view.tsx` mounts the current cap editor only.
- `apps/control-plane/app/Actions/v1/Project/UpdateProjectAction.php` updates name and nullable description for company admins and super admins; the existing request limits are 255 and 5000 characters.
- `apps/control-plane/app/Actions/v1/ProjectMember/` provides paginated explicit assignments, idempotent PUT assignment, and DELETE unassignment. The target must already belong to the company; project roles do not exist.
- `apps/control-plane/app/Services/Tenancy/TenancyAccess.php` grants company admins access without assignment rows. Project member lists therefore need a deduplicated union with company admins, not synthetic assignment writes.
- `apps/control-plane/app/Services/Cleanup/ContentCutService.php` cuts access transactionally and revokes project keys before queued content cleanup. `ChatCronGuardService` rejects protected cron deletion with 409 before the cut. HTTP 200 may describe pending cleanup and must not imply physical purge completion.
- `apps/console/src/lib/api/errors.ts` loses `error.code` and maps 402 to generic server errors. The project-limit GET uses `billing_disabled` when the feature is off; do not infer disabled billing from every 402.
- `apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md` and its auth expectation need a narrow approved console exception to the earlier project-assignment UI exclusion. Financial and tenancy rights remain unchanged.
- Existing company-member service, project creation validation, native dialog, tenancy query keys, and navigation guard are reusable. No autocomplete primitive or new dependency is required.

### Hypotheses, decisions, and rationale

- Keep this frontend-only: reuse existing endpoints, session/CSRF, current project ownership and permissions. Do not add roles, schema, dependencies, secrets, paid calls, or billing activation.
- Render general metadata first, project users second for managers, spending limits third, destructive project deletion last for managers. Assigned ordinary users see metadata and limits read-only and never query admin-only membership endpoints.
- Fetch all authorized company-member and assignment pages before producing name suggestions or a combined member table. Bound traversal with a truthful error rather than silently truncating. Include admins once, even when they also have an explicit assignment. Do not expose removal for admins or assign them redundant rows.
- Match compatible existing ordinary company members while typing; distinguish names with email. Provide keyboard selection, Escape, visible focus, loading, errors and no-results. Never submit arbitrary typed identities or grant company membership.
- Unassignment removes personal access only. Explicitly warn that company membership, user account, shared resources, and existing project API keys survive.
- Preserve API error codes compatibly, and specialize billing-disabled presentation without changing unknown 402 into a false disabled or unlimited state. Preserve drafts on failed updates and distinguish permission, validation, network and server failures.
- Deletion requires an exact-name confirmation and authoritative successful response. Explain cron conflicts; never stop work automatically. Distinguish completed from pending cleanup, reconcile selected scope and cache, and prevent duplicate mutation or stale-scope effects. An ambiguous network failure must not be reported as deletion success or blindly retried.
- Parallel implementation is safe only with explicit file ownership. Each writer returns evidence; the leader independently verifies the combined result.

### Planned phases

#### Phase 1: implementation and governance alignment

- **Objective:** Deliver the agreed page and narrow governance exception without backend or runtime configuration changes.
- **Planner predictions:** Main settings metadata/delete components and services, isolated project-members components/services and typeahead, API error code preservation and spending copy, Italian messages, focused unit tests, governance documentation. No changes to the pre-existing local-startup files.
- **Proposed steps:** Delegate independent slices with shared integration contracts; inspect actual files and combined diff; resolve integration defects through bounded delegated corrections.
- **Predicted verification:** Root console lint, format, typecheck, full Vitest coverage and targeted behavior assertions. All ordinary-user, implicit-admin, pagination, stale-scope, disabled-billing, cron-conflict and pending-cleanup paths must be covered.
- **Completion criterion:** Combined implementation matches scope, deterministic checks pass, and executable delta coverage is at least 80 percent.

#### Phase 2: browser validation and quality gate

- **Objective:** Verify rendered interactions and prevent regressions before completion.
- **Planner predictions:** New project-settings Playwright fixture/spec, focused existing billing and tenancy browser regressions, static export and console image builds. Use the established Docker runtime profile because Podman was previously incompatible with these mounts.
- **Proposed steps:** Independently run root verification targets; inspect desktop/mobile screenshots and keyboard typeahead; run quality-gate judgment after deterministic checks; delegate only verified fixes and repeat checks.
- **Predicted verification:** `make ... console-lint`, `console-formatcheck`, `console-typecheck`, `console-test`, `console-build`, `console-e2e`, `console-image`, `git diff --check`. Use hermetic browser mocks for destructive scenarios, never delete existing user projects.
- **Completion criterion:** All mapped delta checks and quality judgment pass, with limitations and any unrelated failures recorded.

#### Phase 3: local delivery and closure

- **Objective:** Deliver the verified console to the existing local stack if compatible with the approved implementation workflow, preserving runtime configuration and application data.
- **Planner predictions:** Read the relevant local runtime refresh skill before any refresh. Recreate only console through the private root Make profile; preserve rollback image and other containers. Browser smoke may be unauthenticated if no safe session exists.
- **Proposed steps:** Verify image and local route, stop disposable test resources, update this ledger and a feature-specific operation record.
- **Predicted verification:** Console image/runtime inspection, HTTP/browser smoke, unchanged pre-existing files, final `git diff --check`, ephemeral-resource cleanup.
- **Completion criterion:** Record verified delivery state without claiming real authenticated backend mutations, paid calls, physical purge, or production deployment.

## Execution ledger

### Ledger rules

Append material findings only. Preserve the planner baseline. Subagents return claims, not plan changes. Completion requires independent checks and the applicable gates.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-05: baseline validation

- **Event:** Execution baseline accepted; phase 1 active.
- **Planner prediction:** Existing endpoints suffice without schema or role changes.
- **Subagent claims:** Locators identified the prior console exclusion, current backend paths, reusable paginated member clients and missing autocomplete primitive.
- **Orchestrator finding:** Source inspection confirms name/description update, company-admin assignment management, project DELETE access cut and deferred cleanup. Prior explicit project-assignment UI exclusion is superseded only for this user-approved page extension.
- **Independently verified facts:** `chezmoi update --force` exited zero. `git fetch origin` succeeded; local and upstream HEAD both equal the execution baseline. Status baseline written under the already ignored status folder. Existing Dockerfile delta is only the unrelated MongoDB pin.
- **Decision and impact:** Preserve existing edits and runtime profile. Reuse backend unchanged; implement independent frontend slices and narrowly align governance docs.
- **Next action:** Delegate phase 1.

#### Checkpoint 2026-11-06: implementation and robustness verified

- **Event:** Phase 1 completed after independent inspection and bounded corrections.
- **Planner prediction:** Existing APIs suffice; general metadata, admin-union member table, name typeahead, spending error state, and confirmed deletion require frontend-only changes.
- **Subagent claims:** Independent writers delivered metadata/deletion, project members, typed billing error parsing, and narrow governance alignment. Initial host-based checks were not accepted as authoritative container verification.
- **Orchestrator finding:** Inspected source and tests, corrected duplicate sibling keys, late-response liveness, deletion pending guards, unknown-outcome reconfirmation, actor-scoped feedback, permission revalidation, stale candidates, and removal of members promoted to admin. The metadata test return-type and deferred-CSRF fixture failures were repaired by a sequential fallback writer without weakening assertions.
- **Independently verified facts:** Root Make lint, formatcheck and typecheck passed. Final root coverage run passed 109 files and 1894 tests. LCOV executable added/modified-line coverage is 627/650, 96.46 percent; all changed executable files exceed 80 percent. Private calculator self-tests cover path normalization, new files, changed ranges, missing data and threshold failures.
- **Decision and impact:** Accept the combined implementation and governance exception. No backend or billing configuration changes were needed. Preserve existing application data and user changes.
- **Next action:** Complete the judgment pass and browser verification.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-06: first judgment failed and corrections verified

- **Event:** Initial quality judgment FAIL blocked delivery; corrections retained the agreed scope.
- **Planner prediction:** Existing UI primitives and keyboard/mobile checks should produce a usable project-user management surface.
- **Subagent claims:** First review identified three mandatory defects: `remove-member-dialog.tsx` used a raw `/api-keys` anchor that bypassed the `/console` base path; `project-members-table.tsx` fixed columns plus `overflow-hidden` clipped remove buttons and badges at 375 px; `assign-user-combobox.tsx` changed the active keyboard option without scrolling it into view.
- **Orchestrator finding:** Verified those defects and delegated bounded fixes. The link now uses Next Link, the table has an internally scrollable minimum-width layout, and the highlighted option scrolls with nearest alignment. Also cleared deletion feedback on successful manual logout and documented the directory traversal bound of 25 pages of 100 rows.
- **Independently verified facts:** The original package SHA-256 was `f276d411c66f6dccfe7ecc935cf903a58cdff7e051db498649f9430c3c2072f1`. Root browser regression initially exposed an obsolete billing fixture: absent member-read mocks caused an actual 404 revalidation and a second wallet read. Updated fixtures preserve the original exact-one-wallet-read assertion and separately test the expected 404 refetch. Final root Playwright run passed all 178 tests. Desktop, 375 px mobile and long-list keyboard screenshots were inspected directly. Root build and console image passed.
- **Decision and impact:** The quality cursor did not advance on FAIL. All mandatory findings were corrected and reverified, with no new API, role or schema.
- **Next action:** Re-run judgment on the unchanged delta plus corrections.

#### Checkpoint 2026-11-06: final quality pass

- **Event:** Phase 2 completed; hybrid quality gate PASS.
- **Planner prediction:** Completion requires independent deterministic checks plus read-only compliance judgment.
- **Subagent claims:** `quality-gate-a` returned PASS on the final 48-file package, SHA-256 `d21cb6078267b227ba4148b81f550c3a95fd15b961a87c87d6c7bbe87a104df2`.
- **Orchestrator finding:** Mandatory layout, base-path and keyboard findings are closed. Non-blocking advisories remain: null name/email gives an empty removal-dialog identity fallback, and the browser keys-link test asserts the effective URL and cancellation but not a dirty-draft guarded click; unit navigation-guard tests and source inspection cover that integration.
- **Independently verified facts:** Root static checks, full unit coverage, full browser suite, build, image and `git diff --check` passed. The final package's 48 file hashes were rechecked after refresh with zero mismatches. Trace files and the unrelated Dockerfile delta are excluded from the package.
- **Decision and impact:** Accept the frontend-only implementation for local refresh. A specialist security gate is not automatic for frontend-only work; existing backend permissions, CSRF, tenancy, deletion and financial rules remain unchanged.
- **Next action:** Refresh only the local console and verify runtime continuity.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-06T11:10:46+01:00: local delivery and cleanup

- **Event:** Phase 3 completed and task closed.
- **Planner prediction:** Only the affected local console should be refreshed, preserving rollback, application data and all unrelated services.
- **Subagent claims:** Console-only `console-apply` succeeded using the private root Make profile; all 16 settings-page asset hashes match the built image; no auth writes or paid calls occurred.
- **Orchestrator finding:** The built and active image is `sha256:17af7072556285d92598a2b22932bce17eb131f1af24b034e755edb5dc761427`. The review-package digest above is a source manifest, not this image identity. Rollback image `envai-console:pre-project-settings-20261105` remains `sha256:fe7abf9ad45dcb87224b408610169e579c4a306ae4f831c5bfbbe8f203d5d960`.
- **Independently verified facts:** Active console is running and healthy with read-only filesystem and user `65534:65534`. All other nine service identities match the before snapshot. Billing and payments remain false. Browser Use navigation to the local project-settings URL redirects an unauthenticated disposable browser to the expected login page; no real login or project mutation was attempted. No console test/preview containers remain and Podman has no running resources. User Dockerfile delta and startup trace are unchanged.
- **Decision and impact:** Deliver the refreshed local console without claiming authenticated live-backend mutation verification, real content purge, Stripe activation or production deployment. Preserve the user-requested local stack and rollback tag; no ephemeral test service is left running.
- **Next action:** Hand off the implemented page and verification summary to the user.

## Plan-variation ledger

### Variation V-001: private coverage and browser-artifact verification

- **Baseline reference:** Phase 2 verification and artifact inspection.
- **Discovered evidence:** LCOV emits console-relative `src/` paths; the first private calculator lacked that mapping. Playwright removes its output directory, so mounting that exact directory prevented cleanup, while replacing `/tmp` conflicted with the runner's existing tmpfs.
- **Decision:** Sequential fallback repaired only the private coverage parser and added a private root-Make verification target that mounts an artifact parent at `/verification-artifacts` and writes to its `results` child.
- **Scope and downstream impact:** Verification artifacts only, no repository workflow or feature changes. Existing runner user, network, capabilities, read-only root and `/tmp` tmpfs are preserved. The leader independently reran the complete checks using the established Docker profile, without privilege or label overrides.
- **Approval:** Within the existing verification scope; no behavioral or operational-rights expansion.
- **Resolution:** Final gate and local-delivery checkpoints above.

## Closure evidence

### Final outcome

Implemented all four agreed sections and refreshed the existing local console. No project-information panel, company-role editor, new financial behavior, automatic cron stop, automatic destructive retry or restore feature was added. Source remains uncommitted on the approved branch.

### Quality and security evidence

- Deterministic: lint, formatcheck, typecheck, 1894 unit tests, 178 browser tests, static export, console image, delta coverage 96.46 percent and whitespace checks passed.
- Judgment: initial FAIL package `f276d411c66f6dccfe7ecc935cf903a58cdff7e051db498649f9430c3c2072f1`; mandatory findings corrected; final PASS package `d21cb6078267b227ba4148b81f550c3a95fd15b961a87c87d6c7bbe87a104df2`.
- Security: frontend-only changes with unchanged backend authorization, schema, secrets and money configuration; no automatic specialist review. No backend write or real destructive/provider call used for validation.
- Limitations: browser feature tests use hermetic API fixtures; real local browser smoke verified unauthenticated routing only. Two non-blocking review advisories are retained in the final-pass checkpoint.
- Private evidence: `/tmp/envai-project-settings-verification/` contains deterministic logs, LCOV parser/self-tests, source manifests, screenshots and before/after runtime snapshots, without secret values.

### Operation record

See [Project settings extension operation](../operations/2026-11-06-project-settings-extension.md).
