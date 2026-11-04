---
document_type: mycelium-plan
plan_id: 2026-11-04-registration-email-confirmation
status: completed
created_at: 2026-11-04
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-04
last_updated_at: 2026-11-04
---

# Registration and email confirmation

## Current execution snapshot

- **Status:** Completed, including the user-authorized local runtime refresh.
- **Baseline identity:** `2026-11-04-registration-email-confirmation`, version 1.
- **Execution baseline:** `6f61fe0`, synchronized `feature/user-company-projects`; unrelated changes recorded in the workspace status.
- **Active phase:** Closed after the local runtime follow-up.
- **Last verified checkpoint:** Local refresh independently verified and quality PASS.
- **Last successful checks:** Auth and contract Pest, console lint/format/typecheck/coverage/build/browser suites, edge integration, Markdown/link/shell checks, quality PASS, security PASS, and visual artifact inspection.
- **Open blockers:** None.
- **Required approvals and gates:** Branch, implementation and local refresh approved. Prior code gates remain valid on the unchanged package; independent runtime checks and focused quality judgment passed. Production deployment remains out of scope.
- **Next action:** Report that the local console is updated and the future local-refresh preference is recorded.

## Planner baseline

### Problem statement

Public signup currently authenticates immediately, and its signed email link requires a matching authenticated session and displays JSON. The user requests signup to lead to login with a check-mail notice, guest verification, an English Envai Teams email without the Laravel template, and a graphical confirmation with a login link and automatic navigation after ten seconds.

### Research and evidence

- `apps/control-plane/app/Actions/v1/Auth/RegisterAuthAction.php` creates the user, company, and membership before logging in and sending the notification.
- `apps/control-plane/app/Actions/v1/Auth/VerifyEmailAuthAction.php` depends on the session user and returns identifying account details.
- `apps/control-plane/app/Providers/AppServiceProvider.php` already configures Laravel's signed verification URL callback.
- `apps/console/src/components/auth/invitation-accept-view.tsx` establishes a fragment capture and address-bar scrub pattern.
- `apps/console/src/components/login/login-view.tsx` and `register/register-view.tsx` establish the zinc/orange auth layout; console copy is Italian.
- The tenancy directive and expectation preserve atomic company bootstrap, session/key separation, no automatic paid turns, and existing invitation behavior.
- Four domain locator delegations and codebase analyzer and pattern-finder research identify tests, contracts, and stale standalone-verification exclusions.

### Hypotheses, decisions, and rationale

- Medium-plus scope: authentication, API contract, mail, and UI change together.
- Reuse Laravel signed URLs and the existing endpoint; no migrations, new APIs, cryptography, dependencies, or generated images are needed.
- Remove authentication from public signup only. Invitation registration and explicit login retain their current semantics.
- Keep signup's existing creation response but do not open an authenticated session or seed authenticated client state.
- Make signed verification guest-accessible and return only `data.email_verified: true`; keep expiry, changed-email rejection, bearer rejection, audit, and idempotency. Verification never authenticates the recipient or replaces an existing session.
- Email links use `/console/verify-email/#verification_url=<encoded absolute signed API URL>`. The page captures and scrubs the fragment, validates the URL as the same-origin canonical verification endpoint, and calls it without logging or persisting the capability. Preserve the signed URL byte-for-byte rather than reconstructing query order.
- Show success only after a successful validated API response. Missing, malformed, expired, and network-failure states never show success or start the redirect timer.
- Use the existing Laravel notification hook with explicit custom HTML and text Blade views. Email copy remains English; console copy remains Italian.
- Signup navigates to `/console/login/?registered=1`, a non-secret notice marker. Successful verification offers login and redirects after ten seconds, with timer cleanup on unmount.
- Keep resend authenticated and unverified management restrictions unchanged. No public resend API is added.
- The explicit new user authorization supersedes the old documentation exclusion of verification landing pages; synchronize current docs and governance without rewriting historical traces or claiming production delivery.
- Two bounded implementation agents are sufficient after architecture selection. Do not race frontend work or the now-specified mechanical backend change.

### Planned phases

#### Phase 1: implementation

- **Objective:** Implement backend verification and email and frontend signup, notice, and confirmation as a coherent flow.
- **Planner predictions:** Backend owns auth actions/routes/provider, custom mail views and related Pest tests. Frontend owns console page, helper, messages, registration/login changes and component/browser tests. No overlap or schema changes.
- **Proposed steps:** Delegate both slices using the frozen fragment and minimal-response contract; inspect their resulting changes; delegate any corrections.
- **Predicted verification:** Auth and notification Pest tests after testing-database safety preflight, action coverage at least 90 percent and executable delta at least 80 percent; console lint, format, typecheck, coverage tests, build, browser tests; visual checks of login notice, confirmation and mail.
- **Completion criterion:** Independent commands and source inspection establish signup stays guest, signed links work without login, branded mail renders, success/error states are truthful, and redirect occurs after ten seconds.

#### Phase 2: contracts, documentation, and gates

- **Objective:** Synchronize current behavior descriptions and independently close quality and security.
- **Planner predictions:** Update both OpenAPI mirrors, authentication/API/configuration/console documentation and narrowly relevant governance. Preserve historical plans; extend the existing onboarding operation record at closure.
- **Proposed steps:** Delegate documentation and contracts after code is stable; run contract/static checks and complete deterministic and judgment/security gates on the full delta.
- **Predicted verification:** OpenAPI contract tests and byte-identical mirror comparison, Markdown and diff checks, full console checks, focused auth regression and mail coverage. Security reviewer verifies guest capability scope, no login/session replacement, no PII or capability leaks, no unsafe redirects or unrelated privilege changes.
- **Completion criterion:** Required checks and reviews pass; pre-existing work is preserved; temporary test resources are removed and operation evidence is recorded.

## Execution ledger

### Ledger rules

Only the orchestrator appends material events. Subagent claims are not completion evidence; inspection and independent commands are required. Planner baseline stays immutable. Traces are excluded from code-review packages.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-04: baseline validation

- **Event:** Implementation baseline established.
- **Planner prediction:** Existing auth APIs and static console can support the flow without new dependencies or schema.
- **Subagent claims:** Locator and analyzer reports identify the current login call, authenticated verification action, notification callbacks, fragment pattern, and affected tests.
- **Orchestrator finding:** Direct source inspection confirms those seams, the existing zinc/orange UI tokens, and the required guest-flow changes.
- **Independently verified facts:** `chezmoi update --force` succeeded; `git remote show origin` resolves default `alpha`; the user approved working on `feature/user-company-projects`; upstream divergence is `0 0`. The pre-existing Dockerfile and local-stack operation record are preserved.
- **Decision and impact:** Proceed with the fragment-based page and minimal verification response. The new page is explicitly authorized, not an accidental scope expansion. English applies to mail only.
- **Next action:** Delegate implementation with separate ownership.

#### Checkpoint 2026-11-04: implementation verified

- **Event:** Phase 1 complete after independent correction and verification.
- **Planner prediction:** Separate backend and frontend ownership implements the frozen signed URL and minimal-response contract.
- **Subagent claims:** Backend and frontend implementations delivered; frontend initially reported green stub-based tests.
- **Orchestrator finding:** Independent source inspection found the initial frontend signature guard incorrectly expected 40 hexadecimal characters rather than Laravel HMAC-SHA256's 64. The sequential frontend fallback corrected the guard and added a shared native-crypto fixture and explicit SHA-1 rejection regression. Backend contract follow-up also corrected the pre-existing numeric verification ID schema to `usr_<ulid>` and made the result schema exact.
- **Independently verified facts:** Auth tests passed: 115 tests, 844 assertions. Full console verification passed twice after correction: 89 files, 1637 tests, static build, and 160 Playwright tests, plus lint, format and typecheck. Explicit Pint passed all nine changed PHP files; the generic dirty target saw zero files inside the container and was not accepted as sufficient.
- **Decision and impact:** Keep native Laravel signing and the same-origin fragment flow. Invitation and explicit unverified-login semantics are unchanged. No new endpoint, migration, dependency, or role was introduced.
- **Next action:** Close contracts, documentation, visual inspection, and review gates.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-04: final gates and resource cleanup

- **Event:** Phase 2 and task complete.
- **Planner prediction:** Contracts, current governance and documentation reflect the user-approved guest flow, with deterministic, judgment and security closure.
- **Subagent claims:** Documentation and contract writers report synchronization; quality reviewer returns PASS with three non-blocking advisories; focused security reviewer returns PASS.
- **Orchestrator finding:** Direct diff review confirmed mirrored OpenAPI, safe minimal guest response, preserved identity boundaries, truthful error states, and documented external-delivery limits. Documentation overclaiming a prohibition on unverified login was corrected without changing runtime login semantics. Quality advisories are non-blocking: a redundant login ref, a client ULID regex broader than the contract on impossible signed targets, and wording recommending verification before access.
- **Independently verified facts:** Contract suite passed 18 tests and 1115 assertions. `make test-edge` passed isolated runtime, routing, no-store, log-redaction, streaming and hardening checks and cleaned its temporary containers, images and network. Docker was used because the script detected missing Podman `aardvark-dns`. Markdown lint, relative links, EOF checks, 42 fenced shell blocks and `git diff --check` pass. Both OpenAPI files have SHA-256 `05b41f99d2a16ab28661b2f087364fafd812bbe8e76ebb5d1108539a36745260`.
- **Decision and impact:** Quality cursor advances to package `registration-email-confirmation-1`, SHA-256 `b81f06d1d1285db5a63827fae336c36b2cec5c06025f3a98100a693d328706a9`, containing 44 source/test/contract/documentation files and excluding traces and the pre-existing Dockerfile. Security PASS covers the unchanged executable auth/email/UI delta; subsequent corrections were documentation and contract assertions only.
- **Next action:** Extend the existing onboarding operation and report completion. Existing stack containers remain running and unchanged; all preview servers and the temporary dev container are stopped, and the Browser Use tab is closed.

### Local runtime follow-up checkpoints

#### Checkpoint 2026-11-04: resumption and runtime baseline

- **Event:** Reopened for explicit user-authorized local runtime promotion.
- **Planner prediction:** Original baseline ended at verified code and did not claim a running-console promotion.
- **Subagent claims:** Bounded locator research identifies the current private runtime profile and existing private apply-target pattern.
- **Orchestrator finding:** The local console still runs its older image. The private SMTP overlay must remain loaded; root lifecycle targets would restart too many services, so a console-only private target is appropriate.
- **Independently verified facts:** `chezmoi update --force` succeeds; upstream remains `0 0`; the approved branch is unchanged. The 44-file implementation package still exactly matches SHA-256 `b81f06d1d1285db5a63827fae336c36b2cec5c06025f3a98100a693d328706a9`. Private-profile `config-check` passes. Ten services run; current console image is `sha256:417148f9dc9d415a8148a4f588f51906eaae1b75525a8316b9826b91ccb8c71e`.
- **Decision and impact:** Add a bounded console-only apply target to the existing private runtime Makefile, preserve its permissions and SMTP composition, rebuild through the root console image target, and recreate only console without dependencies, builds or pulls during application. Preserve rollback image and compare all service identifiers and runtime settings.
- **Next action:** Delegate operational execution; then independently prove the new assets are served through the existing edge.

#### Checkpoint 2026-11-04: rollback equivalence resolved

- **Event:** Initial operational preflight stopped before build because the live image ID is no longer present in the Docker image store. The running console remained healthy and unchanged.
- **Planner prediction:** Retain a rollback image before replacing only console.
- **Subagent claims:** The existing canonical `envai-console:local` image has a different ID but identical static payload, Caddy configuration, and effective runtime settings; it is retained as `envai-console:local-rollback-20261104T141148Z`.
- **Orchestrator finding:** This is a valid behavior-preserving rollback source, not an imported filesystem or an unverified replacement. The exact old image identity is unavailable and is not claimed.
- **Independently verified facts:** Direct `docker image inspect` confirms the old ID is absent. Leader `cmp` confirms byte-identical recursive `/srv` manifests and Caddyfile manifests between the running container and canonical candidate. Both contain 170 identical static files with matching permissions and ownership. Runtime metadata inspection confirms the same user, effective healthcheck, entrypoint, command, environment equality, read-only rootfs, dropped capabilities and no-new-privileges. The rollback tag resolves to `sha256:df387c6d7f09fa1464daa4fbf664a0329ca5b45635cc5ee0233241ce9ccac96c`.
- **Decision and impact:** Continue with the retained canonical equivalent rollback image. No import, export, commit, rootfs reconstruction, data reset or change to the other nine services is authorized.
- **Next action:** Delegate the now-unblocked console build and scoped application.

#### Checkpoint 2026-11-04: local refresh independently verified and quality PASS

- **Event:** Local runtime follow-up completed.
- **Planner prediction:** Apply only the verified console image through the preserved private runtime profile.
- **Subagent claims:** Root `console-image` and private `console-apply` succeeded; the second apply was idempotent. All other services are preserved, and served pages and assets match the new image.
- **Orchestrator finding:** Direct runtime and browser inspection confirms the new application is actually served, rather than merely built. The new console container is `be7b3719f943421ce10b2805cc04b5a1aa5d2331fd526f9c01c92879d6b09d1d`, using image `sha256:20003e8c016a1721de2e8c9662293d7c6c896f1dafc94d922ad4feb625831adb`.
- **Independently verified facts:** The leader probed the new verification page, login notice URL, registration and health routes, all HTTP 200. Four HTML pages and sixteen static assets fetched through the existing edge match the image hashes. All nine other container IDs and image IDs match their before-state and remain running. Direct inspection confirms healthy state, UID/GID 65534:65534, read-only root, all capabilities dropped and no-new-privileges. Browser Use shows the check-mail notice and truthful missing-link error on the new route without horizontal overflow; its tab was closed. The 44-file source package remains exactly `b81f06d1d1285db5a63827fae336c36b2cec5c06025f3a98100a693d328706a9`.
- **Decision and impact:** Focused delegated quality judgment is PASS for private Makefile SHA-256 `ad612ff31039208baeb2f4426897aeda9ee1fdcaa877b6327867cf67ea23621c` and the runtime promotion. No new application executable lines exist, so application tests and coverage for this follow-up are N/A; prior code gates remain valid. The private target is covered by dry-run, real scoped build/application, idempotency and runtime assertions. No new security review is required because no API, schema, auth code, secret handling or runtime privileges changed; the prior security PASS remains applicable.
- **Next action:** Record the operation update and report completion. Keep the requested console running and the rollback image retained; temporary probe containers and Browser Use tabs are removed.

## Plan-variation ledger

### Variation V-001: realistic signature fixtures

- **Baseline reference:** Phase 1 signed-URL integration and verification.
- **Discovered evidence:** The original frontend tests used a synthetic 40-character signature and missed a native Laravel interoperability failure. The orchestrator read the framework's HMAC-SHA256 implementation directly.
- **Decision:** Reject that portion of the primary frontend deliverable and route a bounded correction sequentially to the fallback. Preserve verified useful work and add native-crypto fixtures.
- **Scope and downstream impact:** Six console source/test/fixture files corrected, then full console verification repeated. Backend runtime unchanged.
- **Approval:** No scope or requirement change; this restores the agreed native signed-link behavior.
- **Resolution:** Phase 1 verification checkpoint and final quality PASS.

### Variation V-002: update the running local console

- **Baseline reference:** Original closure limited completion to code/build verification, leaving the prior local console image running.
- **Discovered evidence:** The user explicitly requested this refresh and made it a durable preference for future local implementation tasks.
- **Decision:** Accept the authorized local runtime scope, preserving the application source and previous code-review package.
- **Scope and downstream impact:** Private runtime Makefile and the console container only; no database, SMTP overlay, backend container, edge, production or publication changes. Independently verify service health, assets and unchanged unrelated containers.
- **Approval:** Explicit user approval in the follow-up "fallo sempre"; this is local-only, not authority for production deployment.
- **Resolution:** Local refresh verification checkpoint above; quality PASS and no remaining blocker.

## Closure evidence

### Final outcome

Public signup leaves the account unauthenticated and leads to login with a check-mail notice. Custom English HTML and text emails link to the new Italian confirmation page. Guest verification returns no identity information and never authenticates or switches the browser's user. Success offers login and redirects after ten seconds; invalid and failed requests never display a false success.

The running local console image was not replaced. Local testing and custom view rendering do not establish real external mail delivery or a production deployment. No real application users, companies, invitations, or API keys were created for visual verification.

### Local runtime follow-up outcome

The user subsequently authorized refreshing the running local application. This supersedes the earlier closure limitation that the local console image had not been replaced. The new image is now healthy and serving the verified code through `http://localhost:8111/console/`; no backend, edge, datastore or mail container was recreated. The private profile now exposes a bounded `console-apply` target. The user's expectation to refresh affected local services after future verified implementation work is recorded in the shared local `local-runtime-refresh` skill, with production and remote publication explicitly excluded.

Runtime evidence is under `/var/home/cristian/.cache/envai-teams-local/console-apply-20261104T141653Z/`; `final-report.json` and `content-match.json` are the authoritative structured artifacts. Rollback equivalence evidence is under `rollback-equivalence-20261104T141148Z/` in the same private parent directory. An initial failed-attempt report is retained as superseded evidence, not completion proof. No real registration, invitation, account mutation or SMTP transmission was needed for this follow-up.

### Quality and security evidence

- Quality: response-only delegated PASS on the 44-file package and hash recorded above. Three non-blocking advisories retained without unnecessary scope expansion.
- Security: response-only focused implementation-delta PASS; no blocking findings.
- PHP Clover executable-file line coverage: `RegisterAuthAction` 54/56 (96.43%), `VerifyEmailAuthAction` 24/24 (100%), `AppServiceProvider` 42/43 (97.67%). Native URL and custom-view callbacks are exercised.
- Console coverage: 96.67% lines and 92.7% branches overall; new confirmation view 96%, URL validator 97.72%, modified service/schema/login 100%, registration form 96.77%. Repository thresholds remain unchanged.
- Visual evidence: leader inspected desktop, 320px mobile, explicitly forced dark-token, and login-notice screenshots. Browser Use inspected the actual static login notice, missing-link error, and rendered custom HTML mail with a harmless synthetic URL; no horizontal overflow. Dark-token capture does not claim automatic dark mode on guest pages.
- Logs and artifacts: `/tmp/envai-email-auth-tests.log`, `/tmp/envai-email-final-console-checks.log`, `/tmp/envai-email-edge-checks.log`, `/tmp/envai-registration-email-coverage.xml`, console coverage artifacts, and `/tmp/envai-email-confirmation-*.png`. These are local artifacts, not versioned release evidence.
- Documentation and configuration-only fields have no executable coverage requirement; static checks pass.

### Operation record

See the dated update in [the existing onboarding operation](../operations/2026-11-02-console-onboarding-and-company-settings.md).
