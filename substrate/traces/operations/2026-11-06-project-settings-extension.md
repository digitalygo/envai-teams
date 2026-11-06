---
status: completed
created_at: 2026-11-06
files_edited:
  - AGENTS.md
  - apps/console/src/components/settings/project-settings-view.tsx
  - apps/console/src/components/settings/project-settings/project-metadata-section.tsx
  - apps/console/src/components/settings/project-settings/project-delete-section.tsx
  - apps/console/src/components/settings/project-settings/deletion-feedback.tsx
  - apps/console/src/components/settings/project-members/project-members-section.tsx
  - apps/console/src/components/settings/project-members/project-members-table.tsx
  - apps/console/src/components/settings/project-members/assign-user-combobox.tsx
  - apps/console/src/components/settings/project-members/remove-member-dialog.tsx
  - apps/console/src/components/billing/spend-limit-editor.tsx
  - apps/console/src/components/billing/spend-limit-error-state.tsx
  - apps/console/src/components/shell/management-shell.tsx
  - apps/console/src/components/shell/shell-user-card.tsx
  - apps/console/src/lib/project-settings/service.ts
  - apps/console/src/lib/project-settings/schemas.ts
  - apps/console/src/lib/project-settings/deletion-feedback.ts
  - apps/console/src/lib/project-members/service.ts
  - apps/console/src/lib/project-members/schemas.ts
  - apps/console/src/lib/project-members/access.ts
  - apps/console/src/lib/api/errors.ts
  - apps/console/src/i18n/messages.ts
  - apps/console/messages/it/settings.json
  - apps/console/messages/it/project-members.json
  - apps/console/messages/it/billing.json
  - apps/console/tests/settings-project-view.test.tsx
  - apps/console/tests/api-errors.test.ts
  - apps/console/tests/spend-limit-errors.test.tsx
  - apps/console/tests/shell-user-card-logout.test.tsx
  - apps/console/tests/project-settings/fixtures.ts
  - apps/console/tests/project-settings/service.test.ts
  - apps/console/tests/project-settings/schemas.test.ts
  - apps/console/tests/project-settings/deletion-feedback.test.ts
  - apps/console/tests/project-settings/deletion-feedback-view.test.tsx
  - apps/console/tests/project-settings/project-metadata-section.test.tsx
  - apps/console/tests/project-settings/project-delete-section.test.tsx
  - apps/console/tests/project-members/fixtures.tsx
  - apps/console/tests/project-members/service.test.ts
  - apps/console/tests/project-members/access.test.ts
  - apps/console/tests/project-members/assign-user-combobox.test.tsx
  - apps/console/tests/project-members/project-members-view.test.tsx
  - apps/console/tests/project-members/project-members-actions.test.tsx
  - apps/console/e2e/project-settings-fixtures.ts
  - apps/console/e2e/project-settings.spec.ts
  - apps/console/e2e/billing.spec.ts
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
  - docs/contributing/console.md
  - docs/guides/billing.md
  - substrate/traces/plans/2026-11-05-project-settings-extension.md
rationale:
  - Implement the explicitly approved project settings extension using existing authorized endpoints.
  - Include implicit company admins without exposing misleading removal controls and suggest existing company members while typing.
  - Explain disabled billing and destructive-operation outcomes without activating billing or inventing data.
supporting_docs:
  - ../plans/2026-11-05-project-settings-extension.md
  - 2026-10-30-company-credit-billing.md
  - ../../../docs/contributing/console.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - ../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
---

# Project settings extension

## Summary of changes

Implemented the user-approved project settings page in this order: general name and description, project users, spending limit, and project deletion. Rebuilt and refreshed only the existing local console after verification and quality review, without activating billing, changing backend permissions, or modifying application data.

The execution evidence and correction history are in the [completed living plan](../plans/2026-11-05-project-settings-extension.md). A separate operation is appropriate because the predecessor billing operation covers accounting and cap placement, not the new metadata, users and destructive settings surface.

## Technical reasoning

### Existing contracts and rights

- General data uses the existing project GET and PUT, preserving required name, optional description and the existing Unicode limits. Managers edit; assigned ordinary users see read-only data. Successful saves update the project selector without replacing unrelated cached projects.
- Project users combine explicit assignments with company admins who have implicit access. Admins appear once and have no remove control, including when a redundant explicit assignment exists. There are no project roles or company-role mutations on this page.
- The assignment combobox matches existing company members by name or email across all fetched pages, supports keyboard selection and keeps the active option visible. Traversal is bounded at 25 pages of 100 rows and fails visibly instead of presenting a truncated list.
- Removing an assignment uses only the project-member DELETE. The confirmation explicitly preserves the company membership, account and project keys, and links to the existing scoped keys page for deliberate revocation.
- Ordinary assigned users never fetch the admin-only membership endpoints. Stale candidate, role-change, scope-change and unmounted-request outcomes are guarded.

### Billing errors and deletion

- API errors preserve a validated optional code without changing existing error-kind compatibility. Only HTTP 402 with `billing_error` and `billing_disabled` produces the explanatory disabled-capability state; arbitrary errors never become a false unlimited value or disabled state.
- Project deletion uses the existing manager-only DELETE with no body and a client-side exact-name confirmation. It respects dirty drafts, blocks navigation while pending, explains cron conflicts, and never stops or retries work automatically.
- Unknown deletion outcomes require state verification and renewed confirmation. A 404 is not reported as successful deletion because lost permissions can also hide a project.
- Successful deletion reconciles the selected scope and shows actor/company-scoped ephemeral feedback based on the returned cleanup states. Pending cleanup is not described as physical purge completion. Logout clears feedback.
- The narrow project-settings UI exception is recorded in governance documents. No new API, role, schema, provider credential, billing setting, project-information panel or restore flow was added.

## Impact assessment

The change is frontend-only. Existing Laravel authorization, session/CSRF handling, company ownership, API key independence, cron protection, immediate deletion access cut, accounting retention and asynchronous cleanup remain authoritative and unchanged.

The user approved work on `feature/user-company-projects`, not default `alpha`. The starting HEAD was `f7a79066d4c2e87445fbb8d4aadc84f646bdfbfd`, matching fetched upstream. The unrelated local Dockerfile MongoDB pin and startup operation were preserved unchanged. No commit or push was performed.

Only the local console container was replaced. Its active image is `sha256:17af7072556285d92598a2b22932bce17eb131f1af24b034e755edb5dc761427`; rollback tag `envai-console:pre-project-settings-20261105` retains the prior image. The other nine service identities, networking, ports, read-only filesystem, non-root user and capability restrictions are preserved. Billing and payment flags remain false.

## Validation steps

### Independent deterministic checks

Executed through the root Makefile and the established private Docker runtime profile:

- `console-lint`, `console-formatcheck`, `console-typecheck`: passed.
- Full console unit suite: 109 files, 1894 tests passed with the existing coverage gates unchanged.
- Added and modified executable-line coverage from LCOV and the baseline diff: 627 of 650 lines, 96.46 percent. Every changed executable file exceeds 80 percent.
- `console-build` and `console-image`: passed.
- Full Playwright browser suite: 178 tests passed, including metadata edits, admin union, keyboard typeahead, mobile table reachability, scoped keys link, billing-disabled state, pending deletion and ordinary-user restrictions.
- `git diff --check`: passed. Markdown lint and relative-link targets verified for the changed documentation.

A private verification target retains browser screenshots by mounting an artifact parent, preserving the existing runner `/tmp` tmpfs, user, network, read-only root and capabilities. The private coverage calculator was repaired to recognize console-relative LCOV paths and passed synthetic parser and threshold checks. No repository workflow or coverage threshold was changed.

### Quality and runtime evidence

The first judgment failed on a base-path-breaking keys link, clipped mobile table controls, and off-screen keyboard-highlighted suggestions. All mandatory findings were corrected, independently rechecked, and the final judgment returned PASS on source-package SHA-256 `d21cb6078267b227ba4148b81f550c3a95fd15b961a87c87d6c7bbe87a104df2`. Package continuity was checked after local refresh with zero file-hash mismatches. Two non-blocking copy/test-scope advisories remain recorded in the living plan.

Local delivery used only `console-apply` through the private root Make profile. The console is healthy, serves the rebuilt assets, and the other nine services retain their original container IDs. A disposable Browser Use session correctly redirected unauthenticated project-settings navigation to the login page. No real authenticated project update, assignment, removal or deletion was used for verification; no paid provider call or production deployment is claimed.

No automatic specialist security review was required for this frontend-only delta with unchanged backend authorization, schema, financial configuration and secrets. The quality review covered the new client-side permission and scope guards.

Private logs, source manifests, screenshots and before/after runtime evidence remain under `/tmp/envai-project-settings-verification/`. Test and preview containers have been removed; the user-requested local stack and rollback image remain available.
