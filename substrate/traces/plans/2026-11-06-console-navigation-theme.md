---
document_type: mycelium-plan
plan_id: 2026-11-06-console-navigation-theme
status: completed
created_at: 2026-11-06
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-06
last_updated_at: 2026-11-06
---

# Smooth console navigation and saved appearance

## Current execution snapshot

- **Status:** Completed.
- **Baseline identity:** `2026-11-06-console-navigation-theme`, version 1.
- **Execution baseline:** `dd6d138cf6260a37456e9539d6b636a988c72c8d`, approved branch `feature/user-company-projects`; pre-existing Dockerfile edit and runtime operation record preserved.
- **Active phase:** All phases verified and closed.
- **Last verified checkpoint:** Local console refresh and browser verification.
- **Last successful checks:** Root Make lint, formatcheck, 1971 unit tests, build, typecheck, 193 browser tests and runtime image build; quality-gate-a PASS; local image, health, served asset and nine-service preservation checks.
- **Open blockers:** None.
- **Required approvals and gates:** User approved all three fixes and the current branch. Independent lint, formatting, typecheck, coverage tests, static build, browser tests, runtime image and smoke verification, quality judgment. No backend authorization changes planned.
- **Next action:** User reloads the existing local console once to load the updated static assets. No commit or push requested.

## Planner baseline

### Problem statement

Disabled header controls reveal the native select over the custom text. Every authenticated pathname navigation remounts the shell and displays a white full-screen session status card. The manual appearance override is local React state and disappears when a page changes. The user requests fixing all three, saving manual appearance, and making navigation visually continuous.

### Research and evidence

- `apps/console/src/components/shell/context-selectors.tsx` overlays a native select with `opacity-0`; `components/ui/select.tsx` adds `disabled:opacity-60`, which takes precedence. Browser inspection confirmed computed opacity `0.6` and overlapping text.
- Every authenticated page mounts `ManagementShell` independently. The root layout preserves providers but not the shell.
- `apps/console/src/lib/auth/hooks.ts` intentionally requires a fresh response after a protected mount. This cold-entry protection must not be weakened simply to hide the loader.
- Theme override lives inside `ManagementShell`. `docs/contributing/console.md` explicitly documents no persistence; the user now supersedes that appearance decision.
- The tenancy DRC and EXP under `apps/control-plane/substrate/` require unchanged project authorization, explicit URL/request scoping, session/key separation, and credential cleanup. No directive prohibits saving a non-secret appearance preference.
- The existing theme decision belongs to `substrate/traces/operations/2026-10-23-console-ui-polish.md`; append a dated follow-up rather than rewriting historical evidence.

### Hypotheses, decisions, and rationale

- Use one authenticated App Router route group with a persistent shared layout. Public route paths and appearance remain separate. Route-group names do not change URLs. Avoid parallel scoped/unscoped layouts because moving between them would remount the shell.
- Derive project-scoping behavior explicitly for the five existing non-project-scoped routes; preserve all other route scope semantics.
- Preserve cold-entry freshness, window focus/reconnect validation and immediate 401 handling. If navigation triggers session revalidation, do it in the background without replacing the shell. Do not render an unvalidated cached identity on cold entry.
- Keep header/sidebar mounted across authenticated route changes and contain content suspension within the shell. Use a themed, unobtrusive initial pending surface, not the existing visible full-screen loading card.
- Save only the allow-listed appearance preference (`light`, `dark`, `system`) in local browser storage. It is browser-profile scoped, not an account setting. Invalid/unavailable storage falls back safely, explicit system mode follows live system changes, and saved manual mode survives navigation and reload. Credentials and tenancy scope are never persisted by this feature.
- Apply the effective appearance to initial pending/static-export surfaces before visible painting, with no white flash in dark mode. Keep the public login's established light design.
- Add an explicit disabled opacity override only to the transparent header select, preserving ordinary select styling.
- This is medium complexity because layout and session lifecycle are shared abstractions. Avoid a route-by-route cache shortcut that would weaken cold-entry authentication, and avoid animation that merely conceals the architectural remount.

### Planned phases

#### Phase 1: implementation

- **Objective:** Implement the three requested fixes with regression coverage and current documentation.
- **Planner predictions:** Authenticated route wrappers move under a route group; shell/user/theme composition, relevant tests and the contributor guide change. A separate small selector change does not touch ordinary form controls. No API, schema, role, credential, dependency, or infrastructure source change is required.
- **Proposed steps:**
  1. Delegate navigation/theme and its tests to one frontend writer.
  2. Delegate the selector-only source change and dedicated regression tests to another writer with disjoint ownership.
  3. Inspect all actual edits and update only related documentation.
- **Predicted verification:** Unit and browser assertions cover disabled computed opacity; mounted shell continuity across route changes; retained manual mode on reload; system reset and live media changes; cold-entry session freshness and expiry cleanup; non-project-scoped pages; protected page rendering and public login isolation.
- **Completion criterion:** Inspected implementation and independently passing declared checks, followed by quality judgment.

#### Phase 2: verification and local delivery

- **Objective:** Independently verify behavior and refresh only the already-running local console after required gates pass.
- **Planner predictions:** Use root Make targets for lint, formatcheck, typecheck, test with coverage, build, browser tests and runtime image. Use Podman if compatible; the established Docker profile is the fallback for verified local Podman incompatibility. No existing data or unrelated service is restarted.
- **Proposed steps:**
  1. Run deterministic checks and map behavior tests and delta coverage.
  2. Delegate read-only quality judgment, correct failures through writers and rerun both passes.
  3. Build and apply the verified console through the active private local runtime profile, preserving rollback, then smoke-test the served assets and browser behavior.
  4. Remove ephemeral verification resources and append operation and closure evidence.
- **Predicted verification:** Console suite meets repository coverage thresholds and executable delta coverage is at least 80%; browser tests verify no intermediate full-screen loader or theme reset; static export URLs remain unchanged; local console is healthy and serves the new assets; unrelated runtime services and baseline edits remain intact.
- **Completion criterion:** All required gates pass, local runtime refresh is independently confirmed or an explicit blocker is reported, and the operation record links to this plan.

## Execution ledger

### Ledger rules

The planner baseline is immutable. The orchestrator appends material evidence and variations, preserving the distinction between predictions, claims, findings and independent checks. Subagents do not edit this plan.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-06: baseline validation

- **Event:** Implementation baseline established after explicit branch approval.
- **Planner prediction:** All three fixes can be delivered without backend changes or weakened session checks.
- **Subagent claims:** Locators and analyzer identify independent per-page shell instances, the native-select opacity conflict, and ephemeral theme state; an authenticated route group is the preferred architecture.
- **Orchestrator finding:** Source reads corroborate the causes, authentication invariants and five non-project-scoped routes. A shared layout is preferable to weakening `sessionViewFor`.
- **Independently verified facts:** `chezmoi update --force` succeeded; `git fetch origin` and `git pull --ff-only` succeeded; upstream difference is `0 0`; dirty state is recorded separately. Previous browser reproduction used synthetic API responses and proved visible select overlap, a white intermediate session card and manual-mode reset.
- **Decision and impact:** Proceed with disjoint frontend writers and preserve both unrelated pre-existing changes.
- **Next action:** Delegate implementation and prepare independent verification.

#### Checkpoint 2026-11-06: implementation inspected

- **Event:** Both implementation slices and their regressions inspected; phase 1 completed after final verification.
- **Planner prediction:** Persistent authenticated layout, saved appearance and transparent disabled header selects, with unchanged backend rights.
- **Subagent claims:** Frontend writers implemented the route group, appearance store and selector override, with unit and browser regressions. Documentation writer updated the contributor guide.
- **Orchestrator finding:** Source reads confirm the five non-project-scoped routes, unchanged cold-session gate, background pathname refetch, native selector semantics and non-secret appearance allowlist. No backend or dependency source changes were introduced. An unrelated ESLint cache-ignore addition was removed by a bounded correction.
- **Independently verified facts:** Final root Make verification passed all 1971 unit and 193 browser tests, static export and image build. Added and modified executable lines have 99/105 coverage, 94.29%.
- **Decision and impact:** Accept the implementation after the hydration correction documented below; keep historical no-storage evidence and append the superseding decision.
- **Next action:** Close phase 2 using reviewed-package and local-runtime evidence.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-06: failed checks and hydration finding

- **Event:** Initial verification and first quality review blocked promotion.
- **Planner prediction:** No full-screen interruption or incorrect appearance during navigation and cold rendering.
- **Subagent claims:** Initial implementation complete; first browser run exposed three new test failures.
- **Orchestrator finding:** Three browser failures were invalid test assumptions, corrected without dropping scenarios. A later independent quality FAIL identified a real light-dark-light hydration flash caused by server snapshots overwriting boot-resolved appearance. A proposed readiness effect then failed ESLint and was replaced, not suppressed.
- **Independently verified facts:** Initial root Make browser run passed 185/188; corrected run passed 190/190. Quality review independently observed the cold-load flash. Final correction uses actual client snapshots during layout-effect commit and adds server-render/hydrate and pre-navigation browser tracking.
- **Decision and impact:** Do not promote either failed package. Preserve useful work, delegate only bounded corrections, then rerun both deterministic and judgment passes on the complete delta.
- **Next action:** Verify final corrected package and apply only the console service after PASS.

#### Checkpoint 2026-11-06: local console refresh and browser verification

- **Event:** Phase 2 completed and task closed.
- **Planner prediction:** Verified console-only local delivery with rollback and no unrelated service changes.
- **Subagent claims:** Backend operator applied the prebuilt image through the existing private root Make target and preserved all other services.
- **Orchestrator finding:** Runtime and reviewed source manifest match the accepted package. Browser verification through the local edge shows corrected placeholders, stable dark navigation and saved appearance after reload. The workspace static export and clean image build have different asset fingerprints, so their byte identity is not claimed.
- **Independently verified facts:** `make console-lint console-formatcheck console-test console-build console-typecheck console-e2e console-image` passed; `quality-gate-a` PASS on package `32f15fa1a94a00c2f3d1a3b4dd3b838e6dd0be42e8e2151e367e78af5e5283e4`. Running image is `sha256:ae8527166332829c5d7f3bdd94966d920c555e8e10b084f715900b9b5eec9e27`; console is healthy and the other nine container IDs, images and start times are unchanged. Edge-served and active-image CSS hashes agree. A synthetic browser session confirms native disabled opacity zero, unchanged sidebar DOM during a delayed session refetch, no intermediate full-screen loading text, dark body background and retained `dark` preference at reload.
- **Decision and impact:** Accept local delivery only, with rollback tag `envai-console:pre-navigation-theme-20261106`. Preserve pre-existing edits and all data. No production deployment, account mutation, paid call, commit or push.
- **Next action:** Report completion and request one browser reload to replace previously loaded static assets.

## Plan-variation ledger

### Variation V-001: root appearance boundary with explicit public-light routing

- **Baseline reference:** Appearance ownership above pending/static surfaces while public routes remain separate and light.
- **Discovered evidence:** Subagent implementation uses a root document appearance attribute plus explicit public-path resolution instead of only an authenticated wrapper. Source and browser checks confirm public login remains light, while cold authenticated surfaces and the body use the saved appearance before the shell exists.
- **Decision:** Accept this implementation detail because it also prevents a light body from showing through during cold loading and overscroll. Keep separate authenticated route-group composition.
- **Scope and downstream impact:** Root layout, providers, shared CSS and appearance tests. No API or account setting.
- **Approval:** Within the user-approved appearance and navigation behavior; no new product scope or rights.
- **Resolution:** Final deterministic and quality PASS, including pre-hydration regressions.

### Variation V-002: preserve the initial session status while removing navigation interruptions

- **Baseline reference:** The initial pending-surface presentation prediction and unchanged cold-entry authentication requirement.
- **Discovered evidence:** Keeping the existing cold-entry status card, now themed before paint, preserves session-check behavior and its safety regressions. Normal authenticated page changes do not return to that card because the shell remains mounted.
- **Decision:** Retain the pre-existing initial-entry status presentation rather than changing the authentication entry flow; remove only the repeated page-transition interruption requested by the user.
- **Scope and downstream impact:** Explicit distinction in tests and contributor documentation between cold entry and in-app navigation. No weakened freshness check.
- **Approval:** The user's reported and requested transition behavior is satisfied; cold-entry behavior is retained, not newly introduced.
- **Resolution:** Browser tests and live synthetic browser verification confirm no full-screen interruption between authenticated routes.

## Closure evidence

### Final outcome

All three requested fixes are implemented and locally active. Header select text no longer overlaps, authenticated route navigation preserves the shell without full-screen loading, and manual appearance persists in the browser across navigation and reload. Public auth/onboarding pages remain light. The user-approved branch and unrelated pre-existing changes are preserved.

### Quality and security evidence

- Final root Make deterministic pass: lint, formatcheck, 1971 unit tests in 114 files, static build, typecheck, 193 Playwright scenarios and console image build, all PASS.
- Markdown checks pass for the contributor guide, plan and status record. The reused historical operation has exactly 13 pre-existing duplicate-heading findings, independently compared against HEAD; no new Markdown finding was introduced. This is an out-of-scope historical documentation signal, not an executable delta failure. `git diff --check` passes.
- Coverage: 97.05% overall executable lines; 99/105 changed/new executable lines, 94.29%. Generated inline-script behavior and CSS have separate behavior tests, not a claim of string-body or CSS instrumentation.
- First quality verdict FAIL on hydration flash; final `quality-gate-a` verdict PASS after correction, reviewed manifest `32f15fa1a94a00c2f3d1a3b4dd3b838e6dd0be42e8e2151e367e78af5e5283e4`. Source hashes rechecked unchanged before and after local refresh. Traces and unrelated baseline changes excluded.
- No automatic security review for the frontend-only delta. Existing authentication and authorization policies, session/key separation, scope boundaries and credential handling remain unchanged and regression-tested.
- Evidence directory: `/tmp/envai-console-navigation-theme/`, including final-hydration-checks.log, review-manifest.json, delta-coverage.json and content-free runtime-before/after snapshots.
- Podman was attempted and failed with local bind-mount `EACCES`; Docker fallback preserved isolation. All ephemeral test containers and browser tabs are closed; existing user stack and rollback image remain available.
- Local browser verification used synthetic intercepted API responses, not real account credentials. No new Laravel, provider or real-email verification is claimed.

### Operation record

The dated follow-up in [the existing console UI operation](../operations/2026-10-23-console-ui-polish.md#update-2026-11-06-navigazione-fluida-e-preferenza-tema-salvata) records the superseding appearance decision, verification, local promotion and limits without rewriting historical evidence.
