---
document_type: mycelium-operation
operation_id: 2026-10-24-console-team-test-chat
status: completed
created_at: 2026-10-24
last_updated_at: 2026-11-13
updated_at: 2026-11-13
files_edited:
  - apps/control-plane/tests/Feature/Services/Billing/BillingMistralOcrCreditDenialTest.php
  - apps/control-plane/docker/production/apache-laravel.conf
  - apps/control-plane/tests/Unit/Docker/ApacheAuthorizationHeaderTest.php
  - /home/lorenzo/.cache/envai-auth-repair-20261111/phase3/phase3_hotfix_operator.py
  - /home/lorenzo/.cache/envai-auth-repair-20261111/phase3/phase3_runtime.py
  - /home/lorenzo/.cache/envai-current-release-20261111-9117967/runtime/release_candidate.py
  - /home/lorenzo/.cache/envai-current-release-20261111-9117967/runtime/test_release_candidate.py
  - /home/lorenzo/.cache/envai-current-release-20261111-9117967/runtime/private.mk
  - /home/lorenzo/.cache/envai-current-release-20261111-9117967/runtime/release.overlay.yaml
  - /home/lorenzo/.cache/envai-current-release-20261111-9117967/runtime/release.settings.yaml
  - /home/lorenzo/.cache/envai-current-release-20261111-9117967/runtime/uid-compat.Dockerfile
  - .env.example
  - .github/scripts/tests/test_wiki_runtime_configuration.py
  - apps/control-plane/app/Services/Wiki/Conversion/ElevenLabsProvider.php
  - apps/control-plane/tests/Unit/Wiki/Conversion/ProviderAdaptersTest.php
  - apps/control-plane/tests/Unit/Wiki/Conversion/MediaValidationTest.php
  - apps/control-plane/tests/Unit/Wiki/Conversion/RecoveryEdgesTest.php
  - apps/control-plane/tests/Unit/Wiki/Conversion/ConversionLifecycleTest.php
  - apps/control-plane/tests/Unit/Wiki/Conversion/ClaimSafetyTest.php
  - docs/reference/configuration.md
  - docs/self-hosting/upgrades.md
  - substrate/traces/plans/2026-11-06-wiki-classification-images-completion.md
  - apps/control-plane/app/Actions/v1/Image/Generate.php
  - apps/control-plane/app/Actions/v1/Model/IndexModelAction.php
  - apps/control-plane/app/Jobs/AI/SubmitSynchronousImageGeneration.php
  - apps/control-plane/app/Models/LlmModel.php
  - apps/control-plane/app/Services/AI/ProviderReadinessService.php
  - apps/control-plane/app/Services/AI/Lifecycle/ResultFinalizer.php
  - apps/control-plane/app/Services/Media/MediaBillingAggregateService.php
  - apps/control-plane/app/Services/ModelCatalog/ModelCatalogSnapshotFactory.php
  - apps/control-plane/app/Services/ModelCatalog/OpenRouterModelCatalogClient.php
  - apps/control-plane/database/seeders/BillingCrossPlaneEnv101Seeder.php
  - apps/execution-plane/internal/decisions/openrouter.go
  - apps/execution-plane/internal/gateway/wiki.go
  - apps/execution-plane/internal/usage/billing_operation.go
  - apps/execution-plane/internal/billing/env101_cross_plane_integration_test.go
  - scripts/billing-integration/run.sh
  - docs/wiki.md
  - docs/wiki-conversion.md
  - docs/reference/models.md
  - apps/control-plane/app/Models/BillingReservation.php
  - apps/control-plane/app/Services/Billing/BillingLedger.php
  - apps/control-plane/app/Services/Billing/BillingReservationService.php
  - apps/control-plane/app/Services/Billing/Integration/BillingIntegrationService.php
  - apps/control-plane/app/Services/Billing/SourceBindingValidator.php
  - apps/control-plane/app/Services/Billing/SpendLimitService.php
  - apps/control-plane/app/Services/Wiki/Conversion/ConversionClaims.php
  - apps/control-plane/database/migrations/2026_11_05_000001_add_admission_mode_to_billing_reservations.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingConversionIntegrationTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingMistralOcrNoHoldTest.php
  - apps/control-plane/tests/Feature/Services/Billing/BillingReservationAdmissionModeMigrationTest.php
  - docs/guides/billing.md
  - /home/lorenzo/.cache/envai-mistral-postpaid-20261105/Makefile
  - /home/lorenzo/.cache/envai-mistral-postpaid-20261105/sync-source.py
  - /home/lorenzo/.cache/envai-mistral-postpaid-20261105/manifest.py
  - /home/lorenzo/.cache/envai-mistral-postpaid-20261105/verify-live-baseline.py
  - /home/lorenzo/.cache/envai-mistral-postpaid-20261105/test_private_helpers.py
  - /home/lorenzo/.cache/envai-mistral-postpaid-20261105/php/compose.yaml
  - /home/lorenzo/.cache/envai-mistral-postpaid-20261105/php/preflight.sh
  - /home/lorenzo/.cache/envai-mistral-postpaid-20261105/php/phpunit.coverage.xml
  - /home/lorenzo/.cache/envai-provider-credentials-20261104/compose
  - /home/lorenzo/.cache/envai-provider-credentials-20261104/provider-credentials.overlay.yaml
  - /home/lorenzo/.cache/envai-provider-credentials-20261104/provider_credentials.py
  - /home/lorenzo/.cache/envai-provider-credentials-20261104/gated_rollout.py
  - /home/lorenzo/.cache/envai-provider-credentials-20261104/test_provider_credentials.py
  - /home/lorenzo/.cache/envai-provider-credentials-20261104/private.mk
  - substrate/traces/research/2026-11-04-provider-credentials-and-remaining-work.md
  - apps/control-plane/config/billing.php
  - apps/control-plane/config/billing_tool_tariffs.php
  - apps/control-plane/config/wiki_conversion.php
  - apps/control-plane/app/Services/Billing/Internal/BillingInternalService.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/InvocationQuote.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/InvocationQuoteService.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/ConversionQuoteService.php
  - apps/control-plane/app/Services/Billing/Internal/Quote/ToolQuoteService.php
  - apps/control-plane/app/Services/Billing/Internal/SpriteSettlementTariff.php
  - apps/control-plane/app/Services/Wiki/Conversion/ConversionAttempts.php
  - apps/control-plane/app/Services/Wiki/Conversion/ConversionCostEvidence.php
  - apps/control-plane/app/Services/Wiki/Conversion/MistralOcrProvider.php
  - apps/control-plane/app/Services/Wiki/Conversion/MistralOcrRenderer.php
  - apps/execution-plane/internal/completions/pricing.go
  - apps/execution-plane/internal/orchestrator/billing.go
  - apps/execution-plane/internal/orchestrator/tools.go
  - apps/execution-plane/internal/sprites/client.go
  - apps/execution-plane/internal/sprites/session.go
  - apps/execution-plane/internal/orchestrator/billing_readiness_test.go
  - apps/execution-plane/internal/sprites/readiness_test.go
  - apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md
  - apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md
  - substrate/traces/plans/2026-11-02-provider-billing-activation.md
  - apps/execution-plane/internal/orchestrator/openrouter.go
  - apps/execution-plane/internal/orchestrator/provider_usage.go
  - apps/execution-plane/internal/orchestrator/provider_billing_test.go
  - apps/control-plane/tests/Feature/Http/Actions/v1/Billing/ReserveBillingActionTest.php
  - packages/contracts/fixtures/billing-operation-cases.json
  - substrate/traces/plans/2026-11-02-chat-billing-fix.md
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
  - Verify Luca's PR 58 requirement through the real OCR runner, including exhausted-credit errors and no provider submission in no-hold mode.
  - Record the verified VPN stream failure separately from the prior synthetic and frontend verification.
  - Complete the user-approved initial execution-plane promotion while preserving demo data and credentials.
  - Connect the supplied Sprite and Mistral credentials while preserving billing and deferring ElevenLabs webhook and conversion activation.
  - Implement the explicitly approved Mistral-only no-hold accounting exception without adding a DOCX renderer, changing other providers or deploying unverified source.
  - Complete the ENVAS-101 source fixes and financial cross-plane verification while keeping missing operational prerequisites and paid smoke separate.
  - Remove manual production attestation envs completely for open-source configuration without changing real provider, financial or transport checks.
  - Replace the stale frontend and frozen application binaries with one verified current-source release, preserving existing data, credentials and incomplete-feature boundaries.
supporting_docs:
  - https://github.com/digitalygo/envai-teams/pull/58#issuecomment-6849553994
  - ../plans/2026-10-28-api-key-dialogs-test-chat.md
  - 2026-10-23-console-management-demo-refresh.md
  - infra/edge/Caddyfile
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - substrate/traces/operations/2026-10-23-console-ui-polish.md
  - substrate/traces/plans/2026-10-24-demo-execution-activation.md
  - 2026-11-02-message-preparation-runtime.md
  - 2026-11-02-resendbox-email.md
  - ../plans/2026-11-02-chat-billing-fix.md
  - ../plans/2026-11-02-provider-billing-activation.md
  - ../research/2026-11-06-billing-readiness-audit.md
  - ../plans/2026-11-06-wiki-classification-images-completion.md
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

## Update 2026-11-02: read-only diagnosis of failed messages

The user reported that chat did not work and asked for reproduction and an explanation. This update records a diagnosis, not a fix or a successful new paid turn. The branch remains the previously approved `feature/user-company-projects`, HEAD `527fbfd763f8a22bc9c3f0492f123eeaab2f19d7`, above the preserved onboarding and mail changes.

### Confirmed primary blocker

Read-only runtime metadata shows two failed turns at 2026-11-02 11:23 and 11:24 UTC, each with title and orchestrator invocations. All four invocations failed with `billing_source_mismatch` and null provider request identifiers; the turn reports the less specific `provider_error`.

The [OpenRouter client](../../../apps/execution-plane/internal/orchestrator/openrouter.go) sends billing operation `chat` for non-streaming calls and `chat_stream` for streaming calls. The [billing ledger client](../../../apps/execution-plane/internal/billing/ledger.go) forwards that operation separately from the invocation purpose. The [Laravel binding validator](../../../apps/control-plane/app/Services/Billing/Internal/BillingInvocationBinder.php) requires operation to equal the stored `phase ?? purpose`. These actual rows have null phase and purposes `title` and `orchestrator`, so the control plane rejects the reservation before the provider HTTP call.

The parent reproduced this without a new reservation: the historical invocation data and matching owner proof were read only inside the process, with live-lease and active-key checks disabled solely for inspection of already terminal rows. Passing `chat` or `chat_stream` to the existing binding method returned `billing_source_mismatch`; passing the row's own purpose passed binding. No token or owner proof was printed, no guard was changed, and no reserve, provider, new turn or write method was called. Independent codebase analysis confirmed the same cross-language mismatch. Existing isolated fake control-plane tests do not prove agreement with Laravel's operation rule.

### Separate deployment regression

After the [message preparation runtime setup](2026-11-02-message-preparation-runtime.md), gateway still has the preparation URL and shared service token. The control plane was subsequently recreated by the [mail deployment](2026-11-02-resendbox-email.md) from the older four-file profile, without the preparation overlay. Actual container labels and Laravel effective config confirm the token is missing in PHP. A deliberately empty internal resolve request using the gateway's configured service token returns 403, rather than reaching required-field validation with 422.

This is a real regression but not the primary cause of the two ordinary console sends: their failures predate the mail recreation, and the current console sends neither attachment IDs nor an Idempotency-Key header. Go enters preparation only when attachments or that header are present. The missing configuration independently blocks those prepared/idempotent request paths. Comparing two renders of the older profile did not prove preservation of a configuration applied by another wrapper; preflight must derive the ordered files and effective environment from the actual target containers.

### Outcome and limits

The primary operation-contract mismatch and the separate configuration regression remain unresolved by this diagnostic task. The safe follow-up is to align the cross-language operation contract without weakening source attribution or disabling billing, and durably layer both preparation and mail settings before recreating only the affected service. No original message should be retried automatically, no history or credit reset, and no free credit should be introduced.

Evidence is metadata-only under `/home/lorenzo/.cache/envai-chat-diagnosis-20261102/evidence/`: recent runtime metadata, read-only binding comparison, and negative preparation probe. No prompt, message content, actual token, provider request, paid work, new chat, API-key issuance, schema change, application edit, restart, seed, credit mutation, commit or push was performed. One anonymous Browser Use tab was opened and closed; it did not authenticate or issue a message. Executable delta tests, coverage, quality and security gates are N/A for this read-only investigation and Markdown-only record; source inspection, live safe probes, independent analysis and static document checks are the verification evidence.

## Update 2026-11-02: approved repair deployed

After the user approved the repair, the LLM caller was corrected to derive billing operation from the persisted invocation phase, or purpose when phase is empty, instead of the HTTP transport name. Laravel binding checks and financial behavior are unchanged. Shared regression cases cover both Go transports and signed PHP reservation/settlement endpoints, including title, orchestrator, compaction, subagent, wiki phase precedence and rejection of mismatched source proof.

The private canonical deployment wrapper now retains both preparation and mail configuration plus the patched gateway build and image. Only gateway and control plane were recreated. Parent independently confirmed twelve healthy services, ten unchanged service IDs and images, all mounts/ports/networks preserved, matching preparation tokens, effective SMTP and billing, 403/403/422 authentication probes with empty JSON, and unchanged counts across eleven business/accounting tables. The gateway image is `sha256:e06f94937bee3141f60c47cabadaaf3680137c8c640861b49845af538427bc6a`, built from the deployed snapshot with exactly the two approved production file changes, not an unrelated source upgrade.

Verification: six Go packages with race detector and vet pass; the same race suites pass on the exact patched deployment source; 41 PHP tests and 397 assertions pass, as does Pint. Changed production lines have 100% coverage. Thirty-five runtime comparator tests, configuration preflight and live postflight pass. Quality and focused security returned PASS on the frozen package, with final operational quality PASS. Disposable test resources were removed. No real provider request, message replay, free credit, database reset, seed, migration, key issuance, commit or push occurred. Live paid inference is not claimed as tested. The [completed repair plan](../plans/2026-11-02-chat-billing-fix.md) records rejected intermediate outputs, evidence and gate continuity.

## Update 2026-11-02: local completion cap for the free router

The user's next real attempt reached a different blocker, `billing_quote_unavailable`: the available `openrouter/free` catalog row had `max_completion_tokens = NULL`. The previous deployment fixed operation binding, not this catalog condition, and had not established a successful live conversation.

The user explicitly requested a value. A guarded Laravel transaction through root Make changed only this existing row's `max_completion_tokens` to `4096` and its normal `updated_at` on the local `console_demo` database. This is an operator-selected output cap, not a claim about OpenRouter's upstream maximum. No fixture was created, migration or seeder run, provider called, model changed in a team, service restarted, financial policy altered or repository code edited.

The parent independently read the live row and exercised `InvocationQuoteService::quoteReplay` using an existing invocation and a dummy zero amount, strictly to validate the catalog quote without admission, reservation, settlement, median-cache access or provider execution. It returns `max_tokens=4096`; availability and zero catalog prices remain unchanged. Before/after metadata confirms the other 469 model rows and business/accounting counts are unchanged. All 2514 pre-existing source/artifact hashes matched before this documentation update. Quality-gate-b returned PASS; executable tests and coverage are N/A for this data-only operation. No new sensitive-data, authorization or API surface was introduced, so a separate security review was not required.

This is a local catalog override: the existing hourly `models:sync-openrouter` reconciliation can replace it with upstream data, including NULL. Sync policy and persistent override mechanisms are outside this request and remain unchanged. Verification establishes the configured limit and technical quote only, not a successful full chat. Private before/after evidence is in `/home/lorenzo/.cache/envai-model-cap-20261102/`.

## Update 2026-11-03: provider billing implementation and partial activation

The user approved removing OpenRouter's catalog-price prerequisite and temporarily accepting approximate Fly.io accounting until provider replacement. The [provider activation plan](../plans/2026-11-02-provider-billing-activation.md) records the full 33-file application manifest, governance amendments, rejected intermediate outputs, tests, rollback and successful deployment.

- OpenRouter retains exact median or one-euro holds and provider-reported final-cost settlement. Missing/negative catalog rates omit optional `max_price` instead of blocking admission or becoming zero. Null completion limits use the explicit 4096 cap clipped to context; availability, context, non-null invalid limits, provenance and financial controls remain enforced.
- Exa has versioned conservative reservation bounds covering supported options, while settlement still uses `costDollars`. Its existing private credential is now explicitly mapped to the demo gateway.
- Sprites has the approved temporary wall-time/one-CPU/0.5-GB approximation, versioned and recorded as such with storage omitted and bounded lifetime/cleanup. A missing credential now fails before invocation, reservation or provider HTTP. No claim is made that this estimate is Fly's actual bill.
- OCR request, invocation and renderer metadata are pinned consistently to Mistral OCR 4.1 at the published per-page rate. Scribe v2 uses exact hour-to-duration division without a rounded per-second rate or invented whole-second customer surcharge. Account/model/unit binding and unknown-cost protections remain.

The first deployment failed because `.env` and `vendor` targets were absent under the read-only PHP snapshot. Parent authorized a scoped rollback and independently verified all twelve original service images healthy with unchanged wallet/key/data state. The corrected freeze creates only validated empty placeholders, never copies secrets/dependencies, and passed an actual isolated Docker mount and Laravel bootstrap smoke before a new gated apply.

Version 3 successfully recreated only gateway, control plane, queue and scheduler. Parent independently confirmed twelve healthy services, eight unrelated IDs/images unchanged, all ports/networks preserved, only the intended PHP source binds changed, and SMTP, preparation authentication and billing intact. Application source was promoted only after successful runtime postflight, with all 33 hashes matching. The gateway image is `sha256:667e1448a7fa008f47f0b52740aba3c7ecfca2b9386a11ecbec882027ccb869d`; PHP now runs from the reviewed immutable tree under `/home/lorenzo/.cache/envai-provider-billing-20261102/runtime/frozen-php/apps/control-plane`, not directly from mutable repository PHP. The canonical wrapper preserves this source and image for future recreations.

Parent verification: PHP 165 tests / 1148 assertions with zero failures/errors/skips, Pint 20 files, Go nine-package race/vet and exact deployment-source regression checks, 100% modified production line coverage, 58 runtime tests and live technical quote probes. Quality and focused security PASS apply to the frozen v3 package. All disposable test containers, network/database volume and task compiler-cache volumes were removed. Broader unrelated tests exposed missing Stripe SDK and root-compose harness fixtures; they were not hidden or repaired in this task.

Activation is explicitly partial: Sprites and ElevenLabs credential paths are still missing and were requested from the user. Mistral tariff code is ready, but full conversion/wiki prerequisites were not enabled merely because a local key file exists. Exa's runtime credential presence and tariff readiness are verified, not a real paid search. No paid provider smoke, customer-message replay, schema/seed/reset, new project key, credit mutation, commit or push occurred. The plan remains blocked on the outstanding integration prerequisites rather than claiming that every provider works.

## Update 2026-11-04: supplied Sprite and Mistral credentials connected

The user populated `SPRITES_TOKEN` and `MISTRAL_API_KEY` in the ignored root `.env` and explicitly deferred the ElevenLabs webhook. Read-only inspection found both supplied values, but no `ELEVENLABS_API_KEY`. The resumed [provider plan](../plans/2026-11-02-provider-billing-activation.md) limits this slice to credential wiring, not a conversion rollout or paid smoke.

A private two-key environment file and four-service overlay were staged under `/home/lorenzo/.cache/envai-provider-credentials-20261104`. The new canonical wrapper extends an immutable copy of the previously working canonical configuration; the two historical standalone entrypoints now delegate to the same reviewed candidate, avoiding future configuration rollback. The preparation wrapper already delegates to the canonical path. The existing Exa-only credential file remains unchanged. No application source, image or repository Compose/Makefile was edited.

Parent independently ran 41 synthetic tests and full read-only preflight. Actual executable-line coverage is 82.7% for the gated rollout helper and 86.9% for the preparation validator. An earlier apparent 100% trace summary was rejected because it omitted unexecuted lines from its denominator. Corrections also preserved already enabled billing and made postflight strictly require the new keys at their intended destinations. Quality-gate-b and focused security-review-specialist-a PASS apply to fourteen-artifact package SHA `52a4671c72ecfaf1037c052063ef4ef5ec9ac0a7d0f10c9e314a286f9a32056e`; real secret files and values are not included in the hash package or logs.

After explicit parent authorization, root Make apply and post gates passed. Parent separately rechecked the reviewed hashes, actual container environments in memory and Laravel effective configuration. All twelve services are healthy. Only gateway, control plane, queue and scheduler were recreated; the other eight service IDs are unchanged. All images, mounts and networks remain unchanged, including the existing gateway image and frozen PHP source. SMTP, preparation token equality, enabled billing, wallet/key metadata and root dotenv bytes are preserved.

`SPRITES_TOKEN` is installed only in the gateway; `MISTRAL_API_KEY` only in the three PHP consumers. Mistral account and verified-limit settings remain unset; wiki and attachments remain disabled. ElevenLabs key/webhook are absent and its activation remains deferred. No external provider HTTP request, sandbox execution, conversion, upload, message replay, migration, seed, data reset, credit mutation or Git publication occurred. This proves credential installation, not valid provider authentication or successful paid execution.

The [remaining-work document](../research/2026-11-04-provider-credentials-and-remaining-work.md) reflects the new state. Private apply/post and independent parent proofs remain under the new runtime directory. Tests started no service and removed their temporary directories; only persistent demo services and required private runtime inputs remain.

## Update 2026-11-05: Mistral OCR without monetary reservations

### Summary of changes

The user requested eliminating Mistral OCR credit holds and billing page pre-counting for speed, and explicitly confirmed possible negative balances and project/key cap overshoot from already-started OCR. The source now implements that exception for Mistral only. ElevenLabs, OpenRouter, Exa, Sprites, media and existing nonzero reservations keep their existing behavior. The [provider plan](../plans/2026-11-02-provider-billing-activation.md) records Variation V-003 and the detailed execution/gate evidence.

### Technical reasoning

The existing attributed billing record now supports an explicit Mistral no-hold mode with exactly zero held funds, reusing accounting periods, idempotency, actual-cost settlement and unknown-outcome tracking. Ordinary reservations still reject zero. Admission and pre-submit checks require positive available credit and applicable cap remainders, valid persisted source/key/claim proof, and a frozen matched tariff, without needing a page maximum or an added DOCX renderer. Actual processed pages determine the final full debit. Existing PDF integrity, password and completeness checks remain.

Prepared OCR work whose owner lease expired can refresh only ownership/lease/fence after proving the active persisted claim, matching original admission and absence of all submission, spool and usage evidence. It cannot replay submitted or uncertain provider work. The incremental `2026_11_05_000001_add_admission_mode_to_billing_reservations` migration preserves legacy positive records and refuses rollback that would erase or reinterpret zero-hold records.

### Impact assessment

This source slice is complete but not deployed. A future operator must apply the incremental migration before the new source; the earlier storage/runtime activation blockers remain separate. No provider call, production/demo migration, account balance mutation, new renderer, credential/configuration edit, service restart, commit or push occurred. All 22 baseline running container IDs/images/mounts are preserved, and task-only test containers, network and database volume were removed.

### Validation steps

Parent root Make verification on an isolated current-source PHP 8.5/PostgreSQL 18 snapshot passed 473 mapped tests with 2,989 assertions and no failures, errors or skips; Pint passed on 863 files. Parent independently computed 510/534 covered changed executable lines (95.51%), including 100% of the new migration. Fourteen helper tests passed with executable coverage of 88.15%, 90.08% and 96.72%. Source hashes, no-egress isolation, empty dotenv/no DB_URL/no cached config and final cleanup were independently checked.

Quality-gate-a and focused response-only security-review-specialist-a returned PASS on the 24-artifact review manifest SHA `6f837d3ade590c9d1e1ed5ccc228328dd0122193bbad8716942abbd9b39c889b`. Only documentation status and trace updates followed those gates. Parent separately reproduced eleven unrelated Stripe webhook test errors from missing `Stripe\\WebhookSignature`; no test was skipped or weakened and that dependency issue was not repaired inside this change. Logs, coverage and sanitized manifests remain under `/home/lorenzo/.cache/envai-mistral-postpaid-20261105/php/evidence/`.

## Update 2026-11-06: follow-up task and commit preparation

The user authorized local commits and one follow-up task, not a push or deployment. YouTrack `ENVAS-101`, Completare wiki, classificazione e immagini, now records the remaining wiki/Mistral activation prerequisites, the Decisions binding/catalog/optional-price issues, and image credential checks before monetary holds. Parent searched for duplicates and verified the created description and unchanged assignment/state. ElevenLabs remains deferred; paid tests and runtime activation still require separate authorization. The [readiness audit](../research/2026-11-06-billing-readiness-audit.md) is the task's evidence reference.

Before committing, remote commit `dd6d138` added independent console project-settings work and one paragraph to `docs/guides/billing.md`. A verified out-of-tree three-way Markdown merge preserved the local guide and the exact upstream addition. Parent performed a pinned fast-forward without stash, reset or history rewrite and confirmed all twenty other session-file hashes unchanged. No application behavior was changed by this integration; existing executable verification remains applicable. Static Markdown/link/whitespace checks cover the documentation-only merge. Telemetry and the unrelated load-test binary remain outside the intended commits.

## Update 2026-11-07: ENVAS-101 source fixes verified, activation blocked

### Source changes for ENVAS-101

The user approved implementation on `feature/user-company-projects`, the merge needed to preserve both local Mistral work and incoming remote changes, and activation on the intended new installation. The merge completed without conflicts at `812e811`; the implementation remains uncommitted and unpushed. The [ENVAS-101 living plan](../plans/2026-11-06-wiki-classification-images-completion.md) preserves its baseline and records the execution, review corrections, and remaining blockers.

Decisions now binds billing operation to persisted phase or purpose, supports optional empty routing prices without changing median/fallback holds, uses exact string prices and the documented provider-options cap shape, and preserves actual-cost settlement and unknown outcomes. Authenticated catalog discovery explicitly requests all output modalities; Decisions rows remain internal and quotable without becoming ordinary Chat models. Existing text-default and legacy-architecture behavior is preserved.

Image readiness now checks the entire authorized chain before a new reservation and rechecks jobs, dispatcher, fallback and all seven registered transport drivers. A proven initial no-call failure cancels, releases funds, clears its provisional contribution and creates the delivery obligation atomically. Post-commit notification failure cannot strand a hold; stale workers cannot overwrite claimed attempts, and previous submitted or unknown costs are never refunded as a whole-generation no-call. Media retention, source binding and tenancy remain intact.

### Technical reasoning for ENVAS-101

The financial integration needed an actual Go-to-Laravel HTTP test rather than mutually compatible mocks. The new guarded fixture seeder writes only to the exact disposable `testing` database, rejects unsafe configuration/path overrides, creates no known user credentials, and produces private metadata-only state. The runner invokes the real enabled HMAC ledger with a local scripted inference server. It is not a full S3/FFS wiki workflow or proof of provider account readiness.

The official OpenRouter schema and public metadata were independently inspected without authentication or paid inference. Provider-side enforcement of the documented options remains unproven until an authorized real smoke test. Current wiki documentation now distinguishes financial enforcement from the public `billing.status=inactive` telemetry field, and conversion completion from subsequent explicit indexing.

### Impact of ENVAS-101

This closes the source correction slice, not ENVAS-101 as a whole. Presence-only checks still find missing S3 originals storage configuration, Mistral account/verified limits, scoped wiki/FFS tokens, role models and image credentials. The user's new-installation statement does not provide those inputs or authorize a reset of the existing frozen demo. No live migration, reseed, credit mutation, provider call, service recreation or deployment occurred. ElevenLabs webhook/retry and new OpenRouter/Runware image drivers remain outside this slice.

### Verification of ENVAS-101

Parent root Make verification on an isolated read-only source/vendor snapshot passed 2,142 PHP tests with 10,830 assertions and zero errors, failures or skips. Additional focused instrumentation and post-review reruns passed 41 tests / 871 assertions and 63 tests / 332 assertions. The full Go race suite and vet pass. The required real HMAC Go-to-Laravel test passes classification, reclassification, category query, invalid source proofs, stale lease, duplicate reserve/settlement, cost above hold, unknown-cost retention, idempotent no-call release and signed replay rejection. Pint passes all 49 changed PHP files; Markdown, links, shell syntax and byte-identical OpenAPI copies pass.

Independently measured executable delta coverage is PHP 491/511 (96.09%), Go 55/59 (93.22%), and the new Bash runner 197/234 AST command-start lines (84.2%). Raw shell traces contain source positions only, never commands or secrets. Both changed Action deltas are fully covered and their whole-file statement coverage exceeds 90%.

The first quality review rejected a new PHPDoc and an ineffective global import. A delegated two-site removal preserved executable logic and tests; the parent reran verification and both final reviews. `quality-gate-a` and focused read-only `security-review-specialist-a` return PASS on frozen source manifest `cd90781e489c36fad6f8207fa549e19aa0f51090e1ac0ed91bc3edb6c3e4ce72`, 70-file hash-list identity `bacda714d9c3cf6fc822f41838d0fbda0333a25e93fecb0b022262a85ad8bc9b`, and diff `0f2902e394573fba8408f0720aff45e80b40562812d46437b2c722f1303d8d28`. Only trace updates followed those gates.

Parent cleanup removed all four task test containers, their internal network and PostgreSQL volume. All 22 pre-existing container IDs, images and mounts remain preserved. Private reproducibility artifacts are retained; no ephemeral server remains running. Activation requires the missing inputs and a revalidated operational package; the complete wiki workflow and paid smoke remain explicitly unexecuted.

## Update 2026-11-08: removed manual provider attestation flags

The user rejected unnecessary production attestation envs, including any retained default, ahead of an open-source release. The [living plan](../plans/2026-11-06-wiki-classification-images-completion.md) records approved variation V-003. Inventory and independent analysis found exactly two runtime flags of this class: `WIKI_MISTRAL_LIMITS_VERIFIED` and `WIKI_ELEVENLABS_LIMITS_VERIFIED`. Both declarations, config keys, consumer checks, inert fixture setup and current guide instructions are removed completely, without renaming, defaulting to true or adding replacements.

Required API/account values, ElevenLabs webhook ID/HMAC secret, frozen tariff/account attribution, no-hold accounting, transport HTTPS, technical payload bounds and no blind paid retry remain enforced. Real feature toggles and destructive-test opt-ins remain intact. The old false-attestation assertion is rewritten only for the newly approved behavior, retaining the unknown-outcome single-call checks and adding six missing-credential cases plus positive calls without attestation config. These are local HTTP fakes, not provider verification.

Parent verification: 203 PHP tests / 1,076 assertions with no errors, failures or skips; 276 Python upstream tests PASS; 13 Python coverage tests PASS; Pint on all ten changed PHP files, four-guide Markdown/link checks and whitespace PASS. Changed executable lines are PHP 1/1 and Python 10/10 (100% each). Mistral whole-class coverage is 23/23; ElevenLabs removes code only, with no added-line denominator and remaining class 44/50 (88%). Config/template/docs add no executable lines and have explicit contract-absence tests.

Quality-gate-a and focused read-only security-review-specialist-a return PASS on the 16-file follow-up, measured against the preserved current-source baseline rather than the larger pending Git diff. Frozen source manifest `2380a6220e790cd01a3549e320d0c76d5f0eef910035b8e9f82b94e38bca8cdf`; delta hash-list identity `cddef332ced958407c5a009c2c739811ad24919880685861a4c3426ae8af6f06`; diff `857fdac7a81356046d64983fbe8162b9204803c9cf5c28595ed9a7c392b73865`. Parent rejected unsupported new documentation claims about configurable provider base URLs and delegated a narrow correction before freezing and testing.

All other previous source changes are preserved. The parent removed the four task test containers, internal network and disposable PostgreSQL volume, verified all 22 pre-existing container identities/images/mounts preserved, and rechecked all 16 reviewed hashes after cleanup. No credential edit, live provider call, deployment, schema change, commit or push occurred. Earlier trace statements treating these booleans as prerequisites are historical and superseded by this update; genuine storage/account/provider inputs and the complete wiki workflow remain separate work.

## Update 2026-11-11: current-source release deployed, including the frontend

### Summary and technical reasoning

The user reported the stale frontend after an env-only restart and authorized continuation after supplying S3 and the canonical ElevenLabs key. On the already approved `feature/user-company-projects` branch, fetch and fast-forward pull left revision `9117967221e433eea4ebabba23b7a2278ad6abc1` unchanged. The [living plan](../plans/2026-11-06-wiki-classification-images-completion.md) records variation V-004 and the full execution ledger. This update supersedes the earlier no-deployment statements for this target, not the remaining wiki/audio readiness limitations.

Console, PHP, Go and edge were built from isolated exports of that exact revision. Old source/vendor mounts were removed from the candidate so they could not hide new image contents. A derived PHP image matches the existing storage UID/GID without host permission changes or application-byte differences. The private operator pins images and source, verifies fresh zero-work state and private backups, distinguishes safe pre-migration restoration from mandatory forward repair after the migration boundary, and checks all strict accounting evidence before the final admission cutover.

### Actual impact

The delegated apply and separate postflight succeeded. Only control plane, queue, scheduler, gateway, edge and console were recreated in `envai-console-demo-20261022`; six datastore/support service IDs and unrelated projects were preserved. Two pending incremental migrations brought the inventory to 67, with no reset, seed or credit creation. The only added gateway grant is column-scoped `SELECT (workspace_id, type, target_id)` on `wiki_category_entries`, without wallet, DDL or DELETE rights. Private application/FFS backups were verified before migration; Redis was not backed up or restored.

All twelve services are healthy and the six targets use the pinned current images. Root `.env`, application/signing keys, DB, SMTP and preparation settings were preserved. S3 and ElevenLabs credentials are forwarded, but their presence is not proof of remote access or successful workflows. Billing remains on; wiki and chat attachments remain off pending their own readiness and activation. Four reviewed private passthroughs persist the current image/configuration routing. Retain the release directory `~/.cache/envai-current-release-20261111-9117967/`; the old env-only restart operator is not the deployment procedure for this new release.

A normal Artisan invocation initially failed before Artisan because the reviewed helper had owner read/write mode 0600 rather than the passthrough-required 0700. Delegated restoration of owner execute alone preserved all bytes, images and running services; actual canonical routing, root Make and command listing then passed. Focused quality and security reviews both passed the correction. No provider request occurred in that failed attempt.

The documented unbilled account-scoped model-catalog sync subsequently completed once: 76 created, 395 updated, 75 upstream unavailable. The catalog now contains 546 rows, including 37 Decisions-only models; parent read-only SQL confirms the canonical Decisions model is available, has positive token bounds and is not Chat-capable. No prices or model rows were fabricated, and no project credential, inference or financial admission was used.

### Validation and remaining work

Parent reproduction passed console lint, formatting, typecheck and build, 2,272 unit tests and 226 browser tests, with reported line coverage 97.05%; full Go race/vet, edge contracts and relevant PHP suites passed, the latter with 1,045 tests and 7,048 assertions. The pre-existing global `Closure` import warning was retained, not hidden or fixed. The private helper passed 47 tests with 91% line and 89% combined branch coverage. UID/storage/Apache smoke proved normal health and rendered maintenance admission blocking. Quality and focused security returned PASS on the final reviewed package; the static package manifest identity is `3eb943108cb62ef33452d4b84ca48c9420899bca39a7defae77e406eac9a2062`.

After real apply, the parent independently reran postflight and verified all pinned images, six preserved IDs, four passthroughs, 67 migrations and absence of stale root-source/vendor mounts. All 180 frontend files fetched through the actual published edge match the pinned export byte-for-byte. A fresh browser renders the login; public login/register and health return 200, anonymous authenticated routes 401, and legacy/internal/dotenv probes 404. Strict full accounting comparison ran in memory under maintenance before admission resumed, with no amounts or credential fingerprints written. Evidence remains private in the release directory.

No paid AI/provider inference, real message, payment, new API key, S3 object write, external email test or Git publication occurred. Task-owned test/smoke containers were removed; the requested application remains running. Source deployment and frontend freshness are complete. Missing provider account/webhook identifiers, wiki scoped tokens and role models, storage/callback validation, the full wiki upload/conversion/index/retrieval workflow and explicitly budgeted real smoke tests remain separate prerequisites; ENVAS-101 as a whole is not marked complete.

## Update 2026-11-12: production Apache login regression repaired

### Cause and source correction

The user could not sign in after the current-source release. Parent reproduced public and direct-control-plane `GET /api/v1/auth/csrf` returning the strict human bearer guard 401 before checking credentials. The earlier anonymous `/auth/me` 401 and rendered login page were not a positive-authentication proof.

Production Apache `SetEnvIf Authorization "(.*)" HTTP_AUTHORIZATION=$1` manufactured an empty Authorization header even when the browser supplied none. Replaced that rule with native `CGIPassAuth On` inside the existing document-root directory. A nonempty regex was rejected because it would discard explicitly empty headers. The Laravel guard and CSRF/session logic remain unchanged: every supplied Authorization header, including empty, still rejects human-session routes. The new `ApacheAuthorizationHeaderTest.php` pins this behavior and configuration.

### Verification and rollout recovery

Parent independently reproduced the real Apache/Laravel isolated workflow with a local-only guarded seeder in a dedicated `testing` PostgreSQL database: public CSRF, explicit-empty/bearer/basic/malformed rejection, missing-CSRF rejection, valid synthetic login/me/logout and project-header access all pass. Native PHP curl keeps synthetic passwords and CSRF values out of process arguments. Targeted Pint and mapped auth/company/project suites pass. No real user password, production seeder or live destructive test was used.

A derived PHP image copies only the corrected configuration onto the approved base, preserving user `1001:989`, runtime metadata, application/vendor bytes and storage permissions. The first approved three-PHP swap stopped at strict precutover because four unrelated BudgetMind workers had independently restarted; old PHP images/aliases were restored but continuity was not completely verified, so maintenance remained active. Original failed-attempt evidence was retained, not rewritten as success. Further resume guards stopped before any lifecycle change on an approval-label typo and unrelated runtime health flapping.

Parent confirmed unchanged identities/images/configuration in the other project and exact preservation of our nine non-target services. The corrected operator observes unrelated StartedAt/running/state/health changes without operating on or claiming health for other actors; identity/configuration/presence changes still block. Own-service health, zero active work, financial/configuration and historical unknown-outcome continuity remain strict. A newly pinned forward resume, with fresh approval and unique evidence, completed once with exit 0; separate postflight exited 0. All strict checks and proofs precede final maintenance clear, with no rollback or service writes after admission might open. Quality `quality-gate-b` and focused `security-review-specialist-a` PASS the final package `732d6f845f69b32b3dceecf5aa4ed65330e932806442433ad6f34458be0c0bc5`, after correcting a genuine recovery-fence security finding.

### Actual result and limitations

Parent verified all twelve services healthy, three PHP services on `sha256:614954fb822b94fc0e2db9f70b62ab6604c5dc061efbce93bad7b9758ea35fa6`, nine own non-target identities/settings preserved, four correct canonical aliases and real root Make routing. Fresh public-browser JSON CSRF bootstrap now returns 200; the console's plain `X-CSRF-TOKEN` flow reaches the normal credential checker, and explicit empty Authorization still returns 401. The production negative probe used a nonexistent synthetic identity, not a customer password; successful real-user sign-in remains the user's confirmation.

Database counts remain 2 users, 2 companies, 6 projects, 5 teams, 4 workspaces, 15 chats, 15 keys, 44 reservations and 67 migrations. Full financial/protected/root-dotenv comparisons ran only in memory under maintenance. One pre-existing finished unknown invocation remains unresolved and unchanged, without replay, refund, settlement, mutation or no-cost claim. No reset, password change, new real credential, schema/grant/catalog update, paid call or Git publication occurred. Wiki and chat attachments were not activated.

Parent reran 76 operator tests: total line coverage 93%, combined branch 91%, final executable changed-line coverage 84.38%. Apache configuration adds no executable PHP production lines, so its code coverage is N/A with real-server behavior proof instead. No tests were deleted, skipped or weakened. Existing source warnings remain out-of-delta. The two application source files are uncommitted; the deployed hotfix is truthfully a configuration layer on revision `9117967`, not a newly committed release.

Private artifacts and original failure history remain in `~/.cache/envai-auth-repair-20261111/`, including `phase3/evidence/phase3-resume-proof.json` and `phase3/evidence/phase3-resume-post-report.json`. Owned test containers and networks are gone; anonymous dangling volumes without positive provenance were left untouched rather than risking other actors' data. No prune was run. The requested application remains running.

## Update 2026-11-13: exhausted-credit OCR runner verification

### Summary of changes

The user requested Luca's [PR 58 corrections](https://github.com/digitalygo/envai-teams/pull/58#issuecomment-6849553994). OCR already checks available credit during preparation and immediately before submission, including no-hold work. A new focused runner regression suite proves those checks prevent provider requests and expose the existing explicit credit error; no production OCR code was changed.

### Technical reasoning

Earlier exhausted-credit tests called preparation or submission-admission services directly. The new tests execute `ConvertWikiSource` and `ConversionRunner`, faking HTTP only at the provider boundary. They cover wiki and legacy attachment PDF/DOCX routing with zero, negative, fully reserved positive credit and expired prepared-attempt recovery. Assertions require no HTTP request, failed nonrecoverable conversion with `billing_wallet_insufficient`, no automatic retry or second attempt, and one private `billing.credit_exhausted` notice distinguishing `credit_exhausted` from `credit_reserved`. Public attachment HTTP status and the wiki resource retain the machine-readable error. This is not a new localized conversion UI message.

A funded control reaches one fake Mistral POST, records an exact zero hold and settles reported pages at the matched tariff. Existing full-cost overspend, frozen tariff, unknown-outcome, legacy positive-hold and billing-disabled tests remain intact.

### Impact assessment

Only `BillingMistralOcrCreditDenialTest.php` was added for OCR. No financial rule, error identifier, endpoint, schema, migration, provider, credential, UI, deployment or existing reservation changed. The new tests establish source behavior, not live OCR readiness or paid provider success. The separately recorded [65 percent compaction update](2026-08-24-chat-execution-model.md) implements the other requested correction.

### Validation steps

- Leader root Make verification on PHP 8.5.12, lock-exact read-only dependencies and isolated PostgreSQL 18.7 `testing`: 108 mapped tests, 688 assertions, zero failures or skips. This includes all nine new OCR cases, existing no-hold and conversion integration suites, the Compose regression and repaired model endpoint/model suites. Pint passes 1,339 files.
- Strict ordered preflight confirmed non-root execution, no application `.env`, URL or cached-configuration override, dedicated physical `testing` target, internal network and no published ports. Current source and frozen test hashes match; the new OCR test SHA-256 is `10b97becbf05e1e338d15839b2d871033ee12a2a1d949a08737d288576b5cbe0`.
- Coverage N/A for this test-only OCR delta; all new cases executed. No test was deleted, skipped or weakened. Earlier unrelated full-suite harness failures remain documented in the [PHP repair record](2026-10-30-company-credit-billing.md); no full PHP CI success is claimed.
- Independent quality fallback B and focused security primary A returned PASS after inspecting the actual delta and existing admission call path.
- Task containers, network, dependency volume and imported or derived image tags were removed. Evidence remains under `/tmp/envai-pr58-task-8eYkXI5E/`; no task server remains running. User services and pre-existing telemetry/load-test artifacts are preserved. No real provider request, payment, database reset, commit or push occurred.
