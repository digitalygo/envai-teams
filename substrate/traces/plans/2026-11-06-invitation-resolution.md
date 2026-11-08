---
document_type: mycelium-plan
plan_id: 2026-11-06-invitation-resolution
status: completed
created_at: 2026-11-06
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-06
last_updated_at: 2026-11-06
---

# Invitation resolution and explicit login

## Current execution snapshot

- Status: Implementation completed; authorized Git publication is a separate follow-up.
- Baseline identity: `2026-11-06-invitation-resolution`, version 1.
- Execution baseline: `2fafb5a693baaafd1f56579898299ad20e66378b`, approved branch `feature/user-company-projects`.
- Active phase: None; both implementation phases are independently verified.
- Last verified checkpoint: Runtime verification and cleanup below.
- Last successful checks: All six console targets, 255 Pest tests, explicit eight-file Pint, contract and Markdown checks, quality PASS and security PASS.
- Open blockers: None. The externally updated repository rules no longer require YouTrack.
- Required approvals and gates: Endpoint, behavior, readonly email and branch approvals are resolved. Deterministic checks, quality judgment, focused security and local console refresh passed. The user separately authorized commit and push on this topic branch.
- Next action: Enter the commit workflow and publish the verified change, excluding the unrelated pre-existing Dockerfile and local startup record.

## Planner baseline

### Problem statement

The invitation page currently exposes registration and login simultaneously. Invitation registration verifies the invited email, joins the existing company, consumes the token and signs in automatically. The user requests one form chosen from the invited account's existence, an invited email prefilled and non-editable in both forms, and successful registration followed by explicit login without another verification email.

### Research and evidence

- The current invitation view captures the URL fragment into refs and scrubs the address bar. Existing login and registration forms both own editable email state.
- `RegisterFromInvitationAuthAction` already verifies the email and atomically creates only a user and company membership, but explicitly calls the web guard login afterward.
- `InvitationLock::lockPending` already validates the hash, current token, pending state, expiry, company availability and inviter powers without writing. Reuse it inside a short transaction for resolution instead of duplicating these security checks.
- `LoginView` currently treats `registered=1` as public signup and displays a check-mail notice. Invitation completion needs a separate non-secret marker and notice.
- Root Make targets and the dedicated `testing` database are available. The active application uses Docker and a private runtime profile; it must not be migrated to Podman.
- Governing authorities are `.github/CONTRIBUTING.md`, `AGENTS.md`, the company and project tenancy directive and the company access expectation. Four domain locator delegations, a codebase analyzer and a pattern finder were run. Their claims were checked against source and current Git diffs.

### Hypotheses, decisions, and rationale

- Medium-plus scope because authentication, a new guest-capable endpoint and shared API contracts change. One backend writer is sufficient: reuse of the existing lock and already established action-first patterns bounds architectural variance; no race or schema migration is needed.
- Add `POST /api/v1/invitations/resolve`, body containing only `token`. Return exactly `data.email` and `data.account_exists` for valid pending invitations, never the token, account identifier, company or privileged user metadata.
- The resolver is non-consuming, rejects bearer credentials, retains real session and CSRF middleware, applies IP-based rate limiting independent of token, sends no-store responses and rejects query-string secret input. Invalid, expired, revoked, accepted, replaced or unauthorized-inviter tokens fail generically.
- Use the resolved invited email to choose exactly one anonymous form. Both forms show it as readonly; readonly UI is not authorization and final registration and acceptance retain server-side matching and atomic revalidation.
- A matching signed-in identity still explicitly accepts; another signed-in identity sees an error and is not silently switched or logged out. Unexpected identity changes invalidate invitation secrets.
- Keep resolver tokens out of query keys, mutation variables and caches, browser storage, logs and the DOM. Ignore stale or aborted results and preserve StrictMode correctness.
- Registration success retains verified email, membership creation and single token consumption, but does not authenticate or replace another existing session. Redirect to `/console/login/?invitation_registered=1` with a dedicated notice and no secret or email in the URL.
- An account created after resolution causes the existing registration conflict to switch safely to the single login form without public-signup fallback.
- Preserve public signup, normal editable login, existing-member acceptance redirect, company and project access rights, expiration, revocation and token rotation.

### Planned phases

#### Phase 1: implement bounded backend and console changes

- Objective: Deliver the approved flow and synchronize current authorities and API contracts.
- Planner predictions: Changes under control-plane invitation/auth actions, requests, resources and tests; console invitation/login components, auth service/schema and tests; OpenAPI mirrors and narrowly relevant documentation. No dependencies, migrations, seeders or unrelated runtime changes.
- Proposed steps:
  1. Scaffold the resolver Action, Request and Pest test through the root Make Artisan generator.
  2. Implement the resolver and signup session change with security and real-cookie tests.
  3. Implement private resolution lifecycle, the exclusive form choice, locked email and login notice with unit and browser coverage.
  4. Update the two OpenAPI mirrors and narrowly document the authorized extension, preserving pre-existing governance edits.
- Predicted verification: Inspect exact changes and run scoped Pest, contract tests and all six declared console checks. Enforce unchanged coverage thresholds and measure executable delta coverage.
- Completion criterion: Only intended files change and every mapped delta test passes independently.

#### Phase 2: review and refresh the running local application

- Objective: Close quality and security before refreshing only affected local services.
- Planner predictions: Read-only quality and security judgment; preserve rollback for the console image and leave unrelated services and data untouched. PHP source is bind-mounted; verify route/config cache state rather than restarting unrelated services.
- Proposed steps:
  1. Freeze the implementation file manifest and verification evidence, excluding trace documents.
  2. Obtain quality judgment and focused security verdict; delegate any corrections and repeat affected checks and gates.
  3. Rebuild and apply only the console through the existing root Make workflow and private runtime profile.
  4. Verify health and served new assets, inspect desktop and mobile invitation forms using synthetic local API fixtures, and clean temporary verification resources.
  5. Extend the existing onboarding operation record and close this ledger with actual results and limitations.
- Predicted verification: Manifest hashes, test and coverage evidence, verdicts, runtime identities, static asset comparison and Browser Use inspection without real account creation or email delivery.
- Completion criterion: Gates pass, the local application serves the change, pre-existing edits are preserved and no ephemeral resources remain running.

## Execution ledger

### Ledger rules

Preserve the planner baseline. Append material checkpoints with claims, independently verified findings and deviations. Only the orchestrator updates this document.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-06T15:13:49Z: resumption and baseline validation

- Event: Resumed after the user reported removal of the YouTrack requirement.
- Planner prediction: Repository alignment and approvals must precede implementation.
- Subagent claims: Locator and analyzer findings identify existing token validation and the missing resolver; no implementation artifacts yet.
- Orchestrator finding: Directly inspected the updated contribution guide, AGENTS and tenancy directive. The issue requirement has been removed by external edits. The scoped user request and branch approval remain valid.
- Independently verified facts: `chezmoi update --force` and `git pull --ff-only` succeed; HEAD and upstream match. Root Make `db:show` resolves PostgreSQL `testing`; DB URL is unset and no cached configuration exists. Ten pre-existing local services remain running.
- Decision and impact: Proceed without YouTrack under the updated repository contract. Preserve all seven pre-existing tracked or untracked paths; the private baseline diff is `/tmp/envai-invitation-resolution-20261106/preexisting.diff` and initial status is beside it.
- Next action: Begin disjoint implementation delegations. No application changes or destructive fixture runs have occurred at this checkpoint.

#### Checkpoint 2026-11-06: implementation verification and review

- Event: Phase 1 independently verified; quality and security pass for the frozen implementation slice.
- Planner prediction: Reuse existing invitation locking and session boundaries, enforce the minimal token-authorized resolver and verify all declared console checks plus scoped upstream backend tests.
- Subagent claims: Backend and console implementations and corresponding tests were delivered. Initial documentation incorrectly claimed automatic acceptance and sign-out; that delivery was rejected and corrected by the documentation fallback. Backend validation was tightened to match the strict JSON-only contract.
- Orchestrator finding: Read the new Action, Request, Resource and changed registration/session and UI paths; acceptance is explicit, both form emails are readonly and submitted from resolved props, registration stays guest with verified email, and unrelated pre-existing changes remain preserved.
- Independently verified facts: Leader ran root Make console lint, format, typecheck, 2008 unit tests in 114 files, static build and 202 Playwright cases, all passing. Root Make Pest on an isolated PostgreSQL `testing` instance passes 255 tests with 2855 assertions, including real cookies/CSRF and concurrent invitation tests. Explicit Pint passes eight owned PHP files. Contract mirrors, five Python contract tests, Markdown lint and `git diff --check` pass.
- Coverage evidence: Executable changed frontend lines are 86 of 88 covered; all 92 executable statements in the new PHP resolver, request and resource are covered. Invitation registration action is 101 of 102 statements covered. The frontend-wide line result is 97.05%. Evidence was derived by the leader from the HTML coverage line map, changed line ranges and Clover, not copied from a subagent claim.
- Verification variation: External activity stopped nine originally running local services while this task was active. Preserve that newer state instead of restarting them for testing. The isolated, internal-network PHP harness uses no shared database or credentials. A derived throwaway image removes only the PHP executable's unnecessary bind-port file capability, preserving nonroot execution, all-capability drop, no-new-privileges and readonly source. Initial helper launch mistakes were corrected through bounded delegations. A final root test invocation redirects the Pest cache to writable temporary storage and produces no warnings.
- Review package: 33-file manifest `/tmp/envai-invitation-resolution-20261106/review-manifest.json`, SHA-256 `4b4f011f21a8de79f9117b4121ee7efa39691e854a0294cced05467dba1c9265`. Trace updates are excluded. Quality judgment `quality-gate-a`: PASS. Focused, read-only security `security-review-specialist-a`: PASS, no blocking findings. Security notes the pre-existing trust-proxy deployment assumption, without finding a delta regression.
- Decision and impact: Advance the quality cursor to this package. No application behavior changes after the reviews. The user additionally authorized committing and pushing after implementation; publication must stay on the approved topic branch and preserve unrelated local edits.
- Next action: Refresh and verify only the running local console, then clean test resources and publish after final integrity checks.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-06: runtime verification and cleanup

- Event: Phase 2 completed independently; implementation ready for the separately authorized publication.
- Planner prediction: Refresh the affected running service only, preserve rollback and verify actual assets with synthetic browser fixtures.
- Subagent claims: The runtime operator rebuilt and applied only the console, preserved a rollback tag, and copied its actual static contents into the private runtime export. The fixture writer prepared a loopback-only server with no outbound API code path.
- Orchestrator finding: Read both verification helpers and runtime proofs; directly checked the running console's unprivileged identity, successful HTTP response and chunk hash. JavaScript assets match the tested export; differing CSS was evaluated in actual rendered screens rather than asserted identical.
- Independently verified facts: Browser Use at 1440px and 320px shows exactly one form, the correct readonly email in both invitation branches, no horizontal overflow and the dedicated successful-registration login notice. Desktop and mobile screenshots were inspected. Fixture counters show zero real application or external requests. The task tab and fixture server were closed; root Make cleanup removed the isolated PostgreSQL container, volume, network, generated credentials and derived PHP verification image. Source manifest hashes still match the reviewed package; the two unrelated pre-existing file hashes remain unchanged.
- Runtime evidence: Console image `sha256:4bb2376fc1c325a3a17ffa96e03ec3a1f3eabefdb0e51e559844a2a9a9c5d5a1`, healthy container `6f74e9335d893ffdfe4f69814172a826b43c308b36a9fb7331d864ef25ae25f7`; rollback `envai-console:pre-invitation-resolution-20261106`. Details, asset comparisons, screenshots and counters remain under the private evidence directory. Other Envai containers preserve their externally stopped state.
- Decision and impact: Close the implementation plan. This proves local console rendering and isolated backend behavior, not a running complete stack, external mail delivery or production deployment. Commit and push were requested during execution and are the next, separately authorized workflow.
- Next action: Stage only relevant reviewed changes and their documentation, verify the resulting commits and push the approved topic branch without force.

## Plan-variation ledger

### Variation V-001: isolated backend verification

- Baseline reference: Phase 1 verification against dedicated PostgreSQL `testing`.
- Discovered evidence: Existing application services were stopped by external activity; initial helper runs also exposed an executable file-capability conflict and argument assembly errors, and the first successful test run exposed readonly Pest cache paths.
- Decision: Use a private internal-network PostgreSQL instance and readonly PHP source, remove only an unnecessary file capability in a disposable derived image, and direct Pest caches to writable temporary storage. No privilege expansion, dependency update or shared application database is involved.
- Scope and downstream impact: Private verification artifacts only. The final root Make test invocation passes 255 tests without warnings; application behavior and planned test coverage are unchanged.
- Approval: Within existing testing and cleanup authorization; no user-facing scope change.
- Resolution: Implementation verification checkpoint and cleanup checkpoint above.

### Variation V-002: preserve the externally stopped runtime

- Baseline reference: Phase 2 local runtime refresh and health checks.
- Discovered evidence: Only the console remained running when refresh began; the other local services were stopped by external activity.
- Decision: Refresh only the console and verify its actual static assets with synthetic local APIs. Do not restart unrelated or externally stopped services to manufacture a full-stack success claim.
- Scope and downstream impact: Full-stack live login is not claimed. Isolated real PostgreSQL tests and the full console browser suite still verify the implementation.
- Approval: Preserves the observed runtime state and the existing affected-service-only boundary.
- Resolution: Runtime verification and cleanup checkpoint above.

## Closure evidence

### Final outcome

The requested invitation resolver, exclusive form selection, readonly invited emails and explicit-login registration flow are implemented and independently verified. No migrations, new dependencies, extra companies, default project resources or paid operations were added. Implementation is complete; the user's subsequent commit and push request is authorized and will be carried out as the next workflow.

### Quality and security evidence

Quality PASS and focused security PASS on the unchanged package recorded above. All six console checks, 255 scoped and upstream Pest tests, eight-file Pint and contract and documentation checks pass. Runtime rendering and cleanup are verified. Deterministic logs, line-level coverage evidence, runtime asset comparisons, screenshots and review manifest remain under `/tmp/envai-invitation-resolution-20261106/`. No remote CI run, production release or live email delivery is claimed.

### Operation record

The completed update is appended to [the onboarding operation record](../operations/2026-11-02-console-onboarding-and-company-settings.md), under the dated single-form and explicit-login section.
