---
document_type: mycelium-operation
operation_id: 2026-10-24-console-team-test-chat
status: completed
created_at: 2026-10-24
last_updated_at: 2026-10-24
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
