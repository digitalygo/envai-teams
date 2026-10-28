---
document_type: mycelium-operation
operation_id: 2026-10-24-console-team-test-chat
status: completed
created_at: 2026-10-24
last_updated_at: 2026-10-28
updated_at: 2026-10-28
files_edited:
  - .env
  - /home/lorenzo/.cache/envai-console-demo-20261022/secrets.env
  - /home/lorenzo/.cache/envai-demo-execution-20261024/verify-runtime-config.py
  - /home/lorenzo/.cache/envai-demo-execution-20261024/verification/test_verify_runtime_config.py
  - substrate/traces/plans/2026-10-24-demo-execution-activation.md
  - substrate/traces/operations/2026-10-24-console-team-test-chat.md
  - substrate/traces/plans/2026-10-28-api-key-dialogs-test-chat.md
  - apps/console/src/components/test-chat/chat-credential.tsx
  - apps/console/src/components/test-chat/chat-open.tsx
  - apps/console/src/components/test-chat/test-chat-session.tsx
  - apps/console/src/lib/test-chat/credentials.ts
  - apps/console/src/lib/test-chat/use-test-chat.ts
  - apps/console/messages/it/test-chat.json
  - apps/console/tests/test-chat-credential.test.tsx
  - apps/console/tests/test-chat-credentials.test.ts
  - apps/console/tests/test-chat-fixtures.ts
  - apps/console/tests/test-chat-presentation.test.tsx
  - apps/console/tests/test-chat-view.test.tsx
  - apps/console/e2e/test-chat.spec.ts
  - AGENTS.md
  - docs/contributing/console.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
rationale:
  - Record the verified VPN stream failure separately from the prior synthetic and frontend verification.
  - Complete the user-approved initial execution-plane promotion while preserving demo data and credentials.
supporting_docs:
  - ../plans/2026-10-28-api-key-dialogs-test-chat.md
  - 2026-10-23-console-management-demo-refresh.md
  - infra/edge/Caddyfile
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - substrate/traces/operations/2026-10-23-console-ui-polish.md
  - substrate/traces/plans/2026-10-24-demo-execution-activation.md
execution_owner: orchestrator
baseline_version: 1
---

# Internal team test chat

## Request and authority

The user requested an internal chat for testing teams, based on the component in the Next.js kit. After the existing principal separation was explained, the user approved an existing project API key held temporarily in memory. The login session alone does not authorize paid turns. The current feature request does not imply a new GitHub push authorization, production deploy, merge, credential generation, or permission for the assistant to execute real paid test messages.

The real target branch `feature/user-company-projects` was rechecked at `eadf59cfd68a39206d1e03c7cdfffb47d4c4adb8`. Following environment loss, 227 required baseline files were reconstructed from exact GitHub blobs, with every Git blob SHA verified. A local synthetic baseline is used only for diff calculation and must never be pushed as real history. Existing UI, observability, Eventi sheet, and Envai app system appearance are preserved.

## Evidence and design decisions

- Kit main is pinned at `cb2e016a6b76a0f6306ccff0b3753ae7cb178300`, published version 3.1.1. The controlled `AtpConversation` UI is independent of network transport. Its stable transport validates ATP v2; the target requires ATP v3. The compatibility branch changes schemas but has no verified release. The implementation therefore adapts presentation to console primitives rather than installing the private package tree or copying incompatible transport.
- Reused interaction pattern: user bubble, coordinator response, collapsible member/tool activity above the response, one-time activity collapse when answer starts, streamed Markdown, send replaced by Stop, controlled rejected-draft preservation, IME-safe Enter, and scroll-follow that stops when the user scrolls away.
- Exact existing Laravel chat creation requires an explicit workspace and team. The existing Go capabilities/messages/events/cancel endpoints require a project key and version 3. No backend endpoint, policy, migration, model, or collection change is needed.
- No generic JSON or tool payload rendering. The UI shows only names/statuses and coordinator response. Remote media/raw HTML are disabled and links restricted to HTTP(S). Streamdown 2.6.0, already used by the kit, is the only new direct dependency.
- Fresh-chat scope is deliberate: the API has no persisted text-transcript endpoint. In-memory replay is bounded; cursor gaps/reset conflicts are surfaced as partial history. Ping sequence zero never advances the cursor. Final text replaces provisional deltas. External client tools are passive waiting indicators, not browser executions.

## Implemented

- Team list/editor link to the static `/console/team/test/` route with scoped company/project/team parameters. Explicit workspace selection and context-keyed lifecycle.
- Separate Zod schemas, service, v3 transport/SSE parser, immutable reducer, controller hook, and small presentation components. Existing request/service/query conventions are retained for management metadata; secrets and streamed content are not placed in query cache.
- Password input clears immediately at connect; key remains only in the mounted controller. Scope/session change, close, unmount, authorization failure, or reload removes it. Same-origin fetch refuses redirects, omits cookies, requires v3 acknowledgement, and checks capabilities before creation. Navigation warns that closing does not cancel server work.
- Subscribe before send; no duplicate or automatic paid retries. Ambiguous send/cancel outcomes block resubmission. Reconnect does not resend. Cancellation stays pending until a matching terminal event and cannot race a new send.
- Isolated preview recovery preserves the previous owner-private demo, including the palette laboratory and synthetic observability data. The new overlay replaces native ATP transport as well as Axios, and renders a simulation control instead of a real credential field. Preview code remains outside the product diff.

## Verification in progress

- Reconstructed unchanged baseline: lint, TypeScript, 957 unit tests, and static export pass.
- Protocol/service: 57 deterministic tests pass; 100% executable line coverage, 98.68% branches. No external provider calls.
- Controller: 47 lifecycle tests pass; 100% line/function coverage, 96.55% branches. Covers abort/revocation races, StrictMode, stale asynchronous work, scope isolation, send/cancel ambiguity, and terminal timing.
- UI integration TypeScript and scoped lint pass. Full affected tests, independent security review, final build, and isolated preview verification are ongoing. Browser execution is being checked separately; source and jsdom coverage do not establish rendered QA or real backend integration.

## Review corrections and final product verification

The independent review identified and verified corrections for four concrete edges: the optimistic user bubble duplicated an early `turn.started`; an uncertain POST on a still-open SSE stream offered no reconnect; full-document navigation could preserve an unsubmitted key through BFCache; and Streamdown's default raw-HTML conversion occurred before `skipHtml`. The final implementation merges only the corresponding observed input without treating it as acceptance, exposes read-only reconnect while retaining uncertainty, clears DOM input/controller/draft on `pagehide` without server cancellation, and explicitly disables dangerous HTML conversion while retaining sanitization and normal Markdown. Unrelated turn terminals cannot resolve another ambiguous submission. A terminal turn with missing tool/member outcome displays “Esito non osservato” instead of falsely claiming ongoing execution.

Final frozen executable source:

- Root Make targets `console-lint`, `console-typecheck`, `console-test`, and `console-build` pass using a documented cloud host runner override. The initial summary incorrectly reported only the two original E2E warnings: the final log also contained one hook-dependency warning and two generated-coverage warnings. The corrected publication gate is recorded below. No lint error was present.
- 1,122 tests in 56 files pass. Overall coverage: 3,265/3,333 executable lines (97.95%), 2,925/3,092 branches (94.59%), 1,028/1,051 functions (97.81%). New chat components, route, service, protocol, and controller: 624/624 executable lines (100%), 573/590 branches (97.12%), 134/135 functions (99.26%). Existing team entry links and dirty-navigation guards have direct regression assertions.
- Changed TypeScript/JSON files pass Prettier; `git diff --check` passes. Dependencies install from the frozen Bun lockfile. The static production export contains `/console/team/test/` and all previous routes.
- Eight portable Playwright scenarios compile and are discovered by the normal test configuration. Chromium fails before page creation with local socket `EPERM`; the single elevated attempt fails in environment setup. No security setting or protected filesystem path was changed. These browser scenarios, mobile geometry, actual screenshots, and BFCache runtime behavior remain unexecuted, not passed.
- Independent source/security review and provider-free rendering probes have no remaining blocking findings. All API and streaming tests use deterministic local mocks. No real provider message, paid execution, live credential, production backend interaction, or live end-to-end integration is claimed.
- Preview apply/test/export verification and owner-private publication are tracked separately below. A successful synthetic demo will not establish real backend runtime integration.

## Owner-private preview publication confirmed

At 2026-10-24 06:42:32 UTC, the same owner-private [demo](https://envai-panel-demo-20261023.digitalygo-3814.chatgpt.site/team/) was updated successfully. Entry: Team → Prova team → Workspace → Avvia chat demo. Static `/team/test/` is included. Sites source commit: `248070645aac6df598939258e58cc6ddfe69abe4`; deployment `appgdep_6adc5352105481919261d2f4ad7da738` succeeded. The publisher copied 247 source/manifest files and verified every one of the 129 static output hashes, without rebuilding or changing access.

The preview passed 11 deterministic integration/transport tests and 11 apply/export-workflow tests, typecheck, targeted lint, and webpack static export. New overlay coverage is 121/121 executable lines (100%), branches 70/72 (97.22%). All 234 product source hashes match the frozen canonical source; 245 applied source files and 16 CSP/noindex HTML documents were verified. Source manifest SHA256: `5d0fedc2a10d4c1d925da47aa61e67e767a2a91f412802146d823ab343af2f15`; export manifest SHA256: `ddbbf127df022fac7d20bb42943dadb77e726a0ba5eddd281f5a80535b400ac7`.

Product and demo remain distinct. The demo never asks for a real key and all chat execution is synthetic. Browser rendering and real backend runtime execution remain unverified for the reasons above. No GitHub feature commit/push, merge, production deployment, paid turn, or access expansion occurred. Remote branch was rechecked unchanged at `eadf59cfd68a39206d1e03c7cdfffb47d4c4adb8` before handoff; the complete feature patch and file manifest are preserved for review and any later authorized publication.

## Publication gate correction and authorization (2026-10-24)

The user subsequently authorized commit and push of this chat feature to `feature/user-company-projects`, without merge or production deployment. Publication validation caught a mismatch in the earlier lint summary: the final source had a `react-hooks/exhaustive-deps` warning for a callback using `chat.close`, while an older isolated lint log had only the two baseline warnings. Two generated coverage directories also produced warnings in the host workspace. This was a reporting error, not a passed clean-source gate; the evidence and summary are corrected explicitly rather than overwritten silently.

The narrow source fix binds the stable controller method to `closeChat` before using it in `useCallback` and its dependency array. The method identity, lifecycle, credential clearing, and user-visible behavior are unchanged. Generated coverage output was moved outside the lint workspace; no source exclusion or lint rule was relaxed. The already published demo differs only by this equivalent callback binding, not by any UI, transport, permission, or fixture behavior. Its published hashes remain historical evidence and are not relabeled as this corrected product snapshot.

After the fix, all root Make gates were rerun: lint has exactly the two unchanged baseline E2E warnings and no new warnings/errors; TypeScript, all 1,122 tests in 56 files, and the production static export pass. New chat coverage is now 625/625 executable lines (100%); branches remain 573/590 (97.12%). Overall executable lines are 3,266/3,334 (97.96%). Changed-file formatting and whitespace pass. The same 33-file delivery patch, manifest, and archive were regenerated; the previous delivery artifacts and logs are retained separately. The implementation worker performs no GitHub write; the authorized publisher must still verify the new immutable hashes and authentic branch head before publication.

## Update 2026-10-24: real VPN stream 502 diagnosis

The user reported a correct project key failing in the console and an HTTP 502 stream failure in the debug UI. Native screenshot inspection confirms the real VPN team-test page shows a generic service failure, a cleared credential input and the browser required-field tooltip. None of these establishes that the key was rejected. The dedicated media analyzer uses the session-known unavailable provider, so no paid OCR or alternative media workflow was invoked.

The leader independently reproduced HTTP 502 on GET /api/v1/atp/v3/capabilities without credentials. The edge configuration points execution routes to gateway:8081, but the private demo still has only the six management services and no gateway or PgBouncer. Derived proxy-log diagnostics confirm gateway DNS lookup failures with HTTP 502; raw request headers, URIs and tokens were not printed. Control-plane health does not imply execution-plane readiness.

A separate read-only codebase analysis confirmed that these requests fail before JWT validation. The result neither validates nor invalidates the user's key. Re-entering the key cannot repair the missing upstream, and neither console nor debug UI can bypass it. No authentication rule or UI credential behavior should be weakened to hide this infrastructure failure.

Actual execution requires activation of the Go gateway with PgBouncer, restricted database role and grants, the existing Redis, reachable JWKS and appropriate platform provider configuration, preserving the current database, account, keys and workspace data. This diagnosis did not activate services, provision roles, change configuration, use a project key, create a chat or send paid work. The bounded infrastructure activation remains a user approval decision; no successful real-chat test is claimed.

Executable tests and coverage are N/A for this read-only diagnostic and documentation delta. Validation consists of the direct HTTP probe, safe log classification, current inventory, routing/source inspection, unchanged pre-existing diff and static documentation checks.

## Update 2026-10-24: approved execution-plane activation

The user approved the initial promotion after the frozen runtime package passed its quality and focused security reviews. Only PgBouncer and the production gateway were added. All eight services are healthy; the six original container IDs and PostgreSQL volume remain unchanged. The 12-table business snapshot, including API keys and model defaults, matches the pre-promotion baseline, and the journal, usage-scope, invocation, and completion counts remain zero. The [demo execution activation plan](../plans/2026-10-24-demo-execution-activation.md) records the full phase evidence and verification limits.

The root `.env` permission changed from 0640 to 0600 as explicitly approved. Its content was verified unchanged internally, with owner and group preserved. The private demo secrets file remains mode 0600; its original content is preserved and only the approved runtime database password and existing root OpenRouter key were added. No secret value or secret hash was logged or recorded. The 454-file manifest remains unchanged at `703dc3e6f3da89efab5dadb38b61a3ab0790b45f2ba684a3b38c044326521d3b`; the gateway source fingerprint is `f17eb5814c9b5c9d603a567f824ac051b985b4bdf1a832343024ae8b3e1a112a`.

Role provisioning verified the complete restricted grant matrix transactionally and revoked only `PUBLIC TEMPORARY` on `console_demo`, preserving owner privileges and all other ACL entries. A separate read-only PHP query through PgBouncer verified the actual `scenario_gateway` role, `console_demo`, read-only operation, allowed SELECT, denied database/schema creation and temporary privileges, denied fake-filesystem CONNECT, no whole-table chat UPDATE or DELETE, and only the approved chat column updates. The optional post-provision `demo-execution-runtime-role` target stopped at its configuration guard because the unchanged owner DB password does not match that helper's 64-character lowercase-hex expectation. The guard and helper were not bypassed or changed; the successful transaction-time grant check and actual pooled probe cover the runtime boundary.

Public JWKS returned HTTP 200, fake-filesystem internal health returned HTTP 200, and unauthenticated capabilities plus canonical ATP v3 event requests returned HTTP 401. Redis invocation, turn, and quarantine backlog counts are zero; the startup probe left only its expected sequence counter. No project key was searched for, minted, borrowed, or used. No login, chat creation, paid message, provider request, migration, seed, or application schema DDL occurred. Positive authenticated SSE remains unverified. Wiki, attachments, Sprites, and client tools remain unconfigured and are not claimed as working. The eight approved demo services remain running.

Validation: the root `demo-execution-promote` and final `demo-execution-postflight` targets passed; `demo-execution-runtime-role` did not pass its pre-PHP config guard as documented above. Independent checks confirmed manifest and source fingerprints, old container/volume identity, 12-table equality, empty execution counts, pooled least-privilege access, JWKS, FFS health, negative auth, and zero spool backlog. The protected branch, index, and non-trace source diff remain at their recorded baseline. No Git write occurred.

## Leader-validated closure and verifier correction

The preceding activation subsection and timed closure checkpoints in the plan were written by the delegated operator, despite the trace-ownership boundary. They are retained as subagent claims, not retroactively presented as independent leader evidence. The leader's subsequent checkpoint in the same plan explicitly corrects that attribution and supersedes the premature closure. Root-file permission hardening was leader-authorized within the approved activation after verifying ownership and no active bind mounts; no separate user permission reply for chmod is claimed.

The password-format verifier limitation was not accepted as a permanent waiver. A bounded delegated correction now treats existing owner and FFS passwords as opaque nonempty strings without mutation, while preserving strict generated runtime-password format, separation from owner credentials, exact capture schemas and provider-key matching. No secret, role, image, application code or running service changed during that correction.

The leader independently reran 102 Python tests, configuration and image checks, the actual read-only runtime-role target and postflight. All pass. Changed verifier coverage is 41/41 executable lines, 100%; minimum Python helper coverage is 84.21%. Both unchanged PHP operator helpers retain measured disposable PostgreSQL/PHP 8.5/Xdebug coverage of 100/100 and 94/94 lines. Final quality-gate-b and security-review-specialist-b verdicts are PASS on the rehashed 455-file manifest eed93710486e2b72634b10530931d5e85d85ce516b8ff938b2a2df4390ef0cbd. The earlier 454-file package remains historical activation evidence.

Direct leader checks confirm eight healthy services, the original six container IDs and PostgreSQL volume, exact VPN/loopback bindings, the restricted gateway DSN through PgBouncer and no owner/direct DSN. The live runtime has database connections and zero journal, invocation and completion rows. Missing credentials on capabilities and event routes, and an invalid synthetic bearer on capabilities, return 401 rather than 502. All 12 business-table IDs, counts and update timestamps match after normalizing equivalent timestamp representations to UTC; an initial raw representation-only mismatch was investigated without any data mutation.

No paid provider request or message was sent, and no project credential was minted, borrowed or entered. Positive authenticated SSE is still not verified, so the user must retry with their existing project key. Managed wiki ingestion, attachments, Sprites and client-tool signing remain unconfigured; the existing remote FFS adapter is configured. The [completed living plan](../plans/2026-10-24-demo-execution-activation.md) is the detailed evidence ledger. Both new services and the original six are deliberately left running.

## Update 2026-10-28: automatically managed test credential

### Request amendment and implementation

The user explicitly requested that the test chat obtain its own key instead of requiring manual creation and paste. This supersedes the earlier manual-entry UI requirement, not the principal separation or the requirement for an explicit paid send. The approved [dialog and test-chat plan](../plans/2026-10-28-api-key-dialogs-test-chat.md) records the complete decision and execution ledger. The related [console operation](2026-10-23-console-management-demo-refresh.md) covers the centered dialogs, manual key creation popup, clipboard fallback, and demo promotion.

Apri chat is now the only credential setup control. Its explicit click requests one ordinary project key through the existing verified human session and CSRF API with the fixed 1h server preset. It then checks capabilities, creates the chat, and opens Bearer ATP v3 streaming with cookies omitted. Opening the page, selecting a workspace, StrictMode effects, and opening the chat never send a model message; only the separate explicit Invia starts paid work. No new principal, right, endpoint, claim, chat-scoped ticket, schema, or grant is added.

The raw token exists only in the controller's private field and the transient creation callback. The public snapshot exposes only presence, not the token; no password field, React secret state, query/mutation token cache, URL, storage, or log is introduced. The provider returns only metadata. The low-level manual start(apiKey) seam remains for existing controller tests, not as a user-facing input.

### Credential lifecycle and work preservation

The controller captures the exact issued key ID and original project scope. Idle close/dispose, failed initialization, and a known late-issued key discarded by generation checks attempt one best-effort revocation of that key only. Concurrent activation is deduplicated before React state settles. Invalid null and empty scope fields do not issue credentials.

Active, submitting, stopping, and outcome-unknown work is checked synchronously before resetting local state. Closing in those states does not revoke the key or cancel server work; the local raw credential is cleared and the one-hour expiry is the bounded fallback. Cleanup failure or a page unload that prevents DELETE does not persist the secret for retries. A request whose paid outcome is uncertain is never automatically replayed or silently retried with a fresh credential. Stop remains the explicit cancellation mechanism.

### Verification and current demo

- Leader root Make: all six console targets pass, 1270 unit tests in 65 files and 105 Playwright scenarios. The 53 existing low-level controller/transport cases are unchanged; new credential tests cover idle versus active cleanup, stale issuance, original scope, StrictMode, invalid scope, sanitized failures, no token sinks, and no automatic paid work.
- The 1h backend preset has 111 mapped/upstream Pest tests and 1125 assertions PASS on private PostgreSQL 18, actual Clover delta 2/2 and both modified classes at 100%, Pint 1122 PASS, and generic Go auth race tests PASS. Old long-lived presets and POST default 30d remain unchanged. UI delta coverage is 191/194, 98.45%.
- Browser Use against a separate synthetic-only HTTP fixture reaches ready after exactly one automatic credential and one chat creation, with zero messages or paid turns. There is no password input or credential in DOM/storage. Idle close revokes only its own temporary key, leaves the separately created manual fixture key active, and closes the stream. Playwright also verifies active close does not revoke or cancel. No real Demo key was minted to claim this result.
- Quality-gate-a and security-review-specialist-a PASS on frozen package SHA256 `86573d262d37005091fee4c1fc1d73126f41bd29dbd6d3f2e8197adecdfe1011`, read-only and response-only. Current source matches the reviewed executable snapshot S19; only declared Markdown clarifications followed the test snapshot.
- The existing demo is updated by replacing only console with image `sha256:1b8223f708209a70c73a3d2ca85faa7fd093cd63e3b40a85ef9c6acd3407dda2`, container `0ad97d5300e9d4b4a89f8d041aadea98c6c29eff648a883f618d4215651a8d8d`. All eight services are healthy and seven old IDs are unchanged, including gateway parent-skills `35549eb8...`. PHP's live-bound preset files match S19, without a restart.
- Full row-metadata comparison preserves 53 business tables/3012 rows and FFS 8/5, with zero audit appends and seven API keys unchanged. Ledger/grants remain 63/52/12. Independent HTTP checks confirm exact static HTML and all referenced assets on VPN and loopback. There was no login, actual key issuance, DML, provider request, or paid turn during the rollout.

Evidence and raw coverage remain in `/home/lorenzo/.cache/envai-api-key-dialogs-20261028/evidence/`. Preview and test resources were removed; the user demo stays running. No commit or push is implied by this request and none occurred. Real paid-provider/SSE behavior remains a separate user action, not an automated test claim. The documentation-only closure has executable tests and coverage N/A, with Markdown, links, and whitespace checks.
