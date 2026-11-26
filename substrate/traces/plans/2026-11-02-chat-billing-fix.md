---
document_type: mycelium-plan
plan_id: 2026-11-02-chat-billing-fix
status: completed
created_at: 2026-11-02
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-02
last_updated_at: 2026-11-02
---

# Restore chat billing and message preparation

## Current execution snapshot

- **Status:** Completed.
- **Baseline identity:** `2026-11-02-chat-billing-fix`, version 1.
- **Execution baseline:** Approved feature branch at `527fbfd`; 2512 preserved file hashes in private baseline.
- **Active phase:** None.
- **Last verified checkpoint:** Live postflight and cleanup independently verified; unchanged frozen package.
- **Last successful checks:** Six Go packages with race detector and vet; exact deployed snapshot race suites; 41 PHP tests, 397 assertions; Pint; 35 runtime comparator tests; strict live preflight.
- **Open blockers:** None.
- **Required approvals and gates:** User approved fixing both diagnosed problems. Independent delta tests, quality and focused security precede deployment. No paid test or Git publication.
- **Next action:** User may retry explicitly; no original message was replayed.

## Planner baseline

### Problem statement

The LLM client sends transport labels as billing operation, but Laravel requires persisted phase or purpose. Separately, a mail deployment recreated PHP without the existing message preparation token.

### Research and evidence

The [chat diagnosis](../operations/2026-10-24-console-team-test-chat.md) reproduced billing mismatch without provider calls. The [preparation operation](../operations/2026-11-02-message-preparation-runtime.md) and [email operation](../operations/2026-11-02-resendbox-email.md) establish the independent configuration regression. Applicable authorities are the [billing directive](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md), [tenancy directive](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md), [infrastructure directive](../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md) and corresponding billing and access expectations.

### Hypotheses, decisions, and rationale

Align only the Go LLM reservation caller with persisted `phase` when nonempty, otherwise `purpose`; Go storage normalizes empty phase to SQL NULL. Preserve Laravel guards, tool operations, purpose, attribution and money semantics. Do not accept arbitrary transport labels in PHP or bypass billing. This is medium complexity because it crosses a financial boundary and requires preserving a live local deployment, but the verified narrow fix does not warrant competing implementations.

Consolidate mail and preparation configuration at the existing canonical private entry point, retaining compatibility with the preparation wrapper. Compare each service with actual live environment and structure. Do not infer preservation from two renders of an obsolete profile. Build from verified source, but inspect image/source provenance before promoting to avoid unrelated upgrades.

### Planned phases

#### Phase 1: code correction and runtime preparation

- **Objective:** Correct LLM reservation metadata and prepare a safe deployment without applying it.
- **Planner predictions:** `openrouter.go`, `provider_usage.go`, Go regression tests and PHP billing contract tests; private runtime wrapper and overlay adjustments. No production PHP change, schema change, public API change or secret rotation.
- **Proposed steps:** Delegate Go and boundary regressions; independently prepare runtime candidate, private backups and safe test harnesses.
- **Predicted verification:** Root Make Go race tests and vet; isolated Laravel billing tests; changed-line coverage at least 80%; wrapper syntax/config tests and per-service live comparison.
- **Completion criterion:** Verified source delta, cross-language semantic coverage and passing quality/security reviews.

#### Phase 2: scoped deployment and postflight

- **Objective:** Make the fix available on the existing local demo while retaining email configuration and all user data.
- **Planner predictions:** Recreate gateway with corrected image and control plane with restored token only; ten unrelated services unchanged. No migrations, seeds or real provider calls.
- **Proposed steps:** Verify no active work; deploy through root Make only; compare actual container environment, mounts, ports and images; probe internal authentication with invalid empty payload; verify gateway health and unchanged mail settings.
- **Predicted verification:** Correct service token reaches 422 validation; missing/wrong token remains 403; all twelve services healthy; baseline source and unrelated runtime identities preserved.
- **Completion criterion:** Independent postflight and gate continuity; temporary test resources removed.

## Execution ledger

### Ledger rules

Only the orchestrator records verified material events; subagents return evidence. The baseline above stays immutable. Trace changes are excluded from executable review scope.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-02: baseline validation

- **Planner prediction:** Two separate defects require a narrow caller fix and configuration repair.
- **Subagent claims:** Independent analysis confirms phase/purpose derivation, tool distinction and absent cross-language semantic regression coverage.
- **Orchestrator finding:** Reviewed source confirms both defects and safe Go-side correction. Existing fake tests assert the incorrect transport label; replace that expectation with the correct contract and add negative boundary cases, not weaker assertions.
- **Independently verified facts:** Branch and HEAD unchanged; `git pull --ff-only` succeeds; dirty baseline captured; authorities and relevant source read. Podman is available, but the current Docker deployment must not be migrated.
- **Decision and impact:** Single writer for narrow Go fix; separate writer for private runtime preparation. No demo mutation until candidate review.
- **Next action:** Delegate bounded implementation and preparation.

#### Checkpoint 2026-11-02T17:19:00+01:00: phase 1 verified

- **Subagent claims:** Go derives operation from the frozen intent; both transports and PHP signed endpoints share five semantic cases. Runtime package consolidates preparation and image overlays.
- **Orchestrator finding:** Production delta is exactly two Go files. PHP guards are unchanged. Initial preparation comparison skipped secret differences and proposed overly broad lifecycle commands; rejected and replaced. Initial PHP test collection used Laravel before bootstrap; corrected and all mapped suites rerun.
- **Independently verified facts:** Root Make race tests passed for orchestrator, billing, usage, chat, gateway and attachments, with vet passing. Changed production lines are all covered; orchestrator package statement coverage is 90.3%. Isolated PHP preflight passed, then 41 tests and 397 assertions passed, plus targeted Pint. Runtime comparator 35 tests and strict live preflight passed. Parent separately ran all six race suites against the exact patched deployed snapshot with new regression tests. Snapshot differs from old deployed source in exactly the two approved production files, matching repository bytes.
- **Decision and impact:** Frozen 19-file review manifest SHA-256 `46315da155a6b36f6746d7a9fc324b760f8781bbdd67012716178cbd852c3332`; quality-gate-b PASS, focused security-review-specialist-a PASS. Candidate image `sha256:e06f94937bee3141f60c47cabadaaf3680137c8c640861b49845af538427bc6a`. Only this verified image and restored preparation configuration will be activated. Parent captured twelve service identities and business/accounting counts; no active turns or wiki operations.
- **Next action:** Delegate scoped apply, independently verify postflight and remove disposable test resources.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-02T17:39:00+01:00: deployment and closure

- **Subagent claims:** Applied once through root Make `chatfix-apply`; raw environment comparison in memory found only the missing control-plane preparation token addition. No other environment changed.
- **Orchestrator finding:** The frozen correction is deployed. The canonical billing wrapper now loads mail, preparation and the patched gateway build/image overlay; the older preparation entry point is a compatibility passthrough. Future targeted recreation retains both settings.
- **Independently verified facts:** All 19 manifest hashes unchanged. Only control-plane and gateway IDs changed; the ten other IDs and images are identical. All twelve services are healthy. All mounts, port bindings and network memberships are unchanged. Control-plane image is unchanged; gateway image is the approved `e06f9493` image. Gateway and PHP preparation token equality passed in memory; empty internal requests return 403 without or with wrong token and 422 with the correct token. Root Make PHP confirms effective preparation, SMTP and billing config. Eleven business/accounting table counts equal the preflight. No paid provider request or original message replay was made.
- **Decision and impact:** Final operational quality-gate-b PASS on the unchanged reviewed package. Test containers, private database volume/network and both sets of Go cache volumes, including failed Podman setup leftovers, removed. Persistent demo services and patched build source remain intentionally available.
- **Correction:** A cleanup worker added a task-specific target to repository Makefile despite its private-only scope. Parent caught this by baseline hashing; bounded delegated removal restored Makefile exactly to its pre-task hash, preserving the existing mail changes. It is not part of the final delta.
- **Next action:** Close with verified repair and the explicit limitation that live paid inference was not exercised.

## Plan-variation ledger

### Variation V-001: retain deployed source outside the correction

- **Baseline reference:** Phase 2 image source continuity.
- **Discovered evidence:** Private deployed source differs from current repository in pre-existing billing rate and chat billing files unrelated to this fix.
- **Decision:** Build from exact deployed snapshot plus the two-file correction, rather than unintentionally upgrading other billing behavior. Keep patched build context persistent and pin it in the canonical wrapper for future builds.
- **Approval:** Within the approved narrow repair; no financial requirements change.
- **Resolution:** Parent verified exact file differences and independently ran the same six race suites on the patched deployment snapshot.

## Closure evidence

### Final outcome

Both diagnosed defects are repaired and activated on the existing local demo. No schema, seed, credential rotation, credit mutation, user-message replay, commit or push. Current source delivery is four modified files and one shared test fixture; pre-existing work is preserved. Live inference remains untested by design, not claimed as a passed check.

### Quality and security evidence

Pre-apply quality-gate-b PASS and security-review-specialist-a PASS; post-apply quality-gate-b PASS. Parent independently ran six package race suites and vet, the same race suites on exact deployed source, 41 PHP tests with 397 assertions, targeted Pint, 35 comparator tests, live preflight and postflight. Production delta coverage is 100%. Configuration coverage is N/A; operational helpers have unit, syntax, guarded build and actual apply verification. Evidence lives in `/home/lorenzo/.cache/envai-chat-fix-20261102` and `/home/lorenzo/.cache/envai-chat-billing-fix-20261102/H/code-tests/evidence/`.

### Operation record

Update the existing chat diagnosis operation and preparation/email records with verified repair evidence.
