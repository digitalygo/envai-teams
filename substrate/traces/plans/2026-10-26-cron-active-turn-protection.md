---
document_type: mycelium-plan
plan_id: 2026-10-26-cron-active-turn-protection
status: completed
created_at: 2026-10-26
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-26
last_updated_at: 2026-10-26
---

# Preserve cron context until durable turn completion

## Current execution snapshot

- Status: Completed; local fix a77687ac331a64eb53457d63056768d8129b2f72 resolves the approved quality finding.
- Baseline identity: 2026-10-26-cron-active-turn-protection, version 1.
- Execution baseline: feature/user-company-projects at 46bb6929fcfc1d8e617e779e9f1e766831630246. The reverse merge is already applied; the quality cursor remains blocked on its finding.
- Active phase: All four phases complete; trace-only closure and handoff.
- Last verified checkpoint: Source-v5 passes 122 mapped cases, full PHP 3975 cases and 97.58% correction coverage. Quality and focused security both PASS; the exact code is committed and the private containers, network and database volume are removed.
- Last successful checks: PostgreSQL 18/testing preflight, complete migration ledger, Composer refresh, Pint 1100 files, mapped/upstream PHP tests, coverage, helper tests, frozen-package hashes, both reviews and resource disposal. One unchanged Docker-CLI-dependent test skip remains explicit.
- Open blockers: None for the local correction. No push, demo database migration or service restart was performed.
- Required approvals and gates: User explicitly approved keeping scheduled context protected until the real turn ends. No live migration/reset/restart, provider call, scheduler activation or push. At least 80% executable-delta coverage, applicable endpoint 90% minimum, deterministic verification, delegated quality and focused security PASS required.
- Next action: Statically validate and commit this trace closure, then report the local fix and its deployment limits.

## Planner baseline

### Problem statement

The authorized fast-forward moved feature/user-company-projects to the already merged cron tip. Its subsequent quality review found that a cron occurrence becomes delivery-terminal on acknowledgement, or on admission_unconfirmed after the grace period, and can release the new-chat destination guard while the associated Go turn still runs. Deletion and pruning can then discard a scheduled conversation before its work is resolved. The user approved correcting this behavior rather than waiving the quality finding.

### Research and evidence

The governing expectation is EXP-one-chat-one-history-many-turns: scheduled work preserves conversation history while active or pending, and work ends with the orchestrator's final result. Company/project tenancy and chat/team binding remain authoritative. Four locator domains identified the directive, expectation, operation, source and regression-test locations.

The leader read ChatCronGuardService, ChatCronOccurrenceTerminator, ChatCronScanner, ChatCronLocking, PruneChatContexts, occurrence status/model and the complete Go journal implementation. Delivery status and execution terminal status are different lifecycles. The canonical journal uses running, completed, failed and cancelled. An expired owner lease is still running until recovery commits failed. Terminal journal status is monotonic; late usage accounting can remain open after the journal is terminal.

Current release checks use active schedules and nonterminal delivery occurrences only. The scanner also prunes old terminal occurrences without considering active execution and has no post-turn guard reaper. Deletion's domain checks and context pruning need the same execution protection, including when a guard row is missing. Existing parent/chat/cron lock order must remain intact.

Read-only analysis supports an exact scoped journal predicate and bounded periodic release. One analyst incorrectly generalized admission ordering: new-turn PHP admission precedes Go journal creation, as already proved in the previous integration; that claim is not accepted. The existing admission grace and missing-evidence behavior must remain explicit, without inventing provider replay or permanent orphan holds.

### Hypotheses, decisions, and rationale

- Keep the delivery ledger and prompt purge unchanged. Delivered or admission_unconfirmed can remain terminal for delivery while the related conversation stays protected by execution evidence.
- Match the immutable admitted turn, project, execution API key, workspace, target chat and team. The execution key can be B even when origin key A differs or is later revoked. Do not infer active work from an unrelated later turn or from key-creator membership.
- A matching running journal remains protective even with an expired lease. Only a matching durable completed, failed or cancelled journal establishes execution completion; late open accounting does not override that terminal proof.
- Treat contradictory or unavailable execution evidence conservatively. A scoped open usage record can protect when journal evidence is absent; preserve the existing bounded admission-grace handling when neither exists. Do not create a new indefinite orphan-retention policy or repeat paid work.
- Reuse one cohesive query/policy where necessary for guard release, deletion/pruning fallbacks, periodic reaping and terminal occurrence retention. Avoid a generic lifecycle framework, duplicated subtly different predicates, new migration, endpoint, grant or Go runtime change.
- Keep the existing tenant and chat lock order. Prefer monotonic read checks over new reverse journal locks. Reaping must be bounded and must not starve completed work behind an indefinitely running first batch.
- Protect both the source context and a new_chat destination where the scheduled occurrence is the reason protection exists. Keep nonterminal occurrences and active source schedules protected as before.
- Execute all application verification against private snapshots, fresh testing PostgreSQL/Redis and synthetic fixtures. The live primary checkout may receive the approved code change but must never become the test mount or database target.
- Use one backend writer: the root cause and policy are explicit, no schema work is needed, and a race would add cost without useful design variance. A separate backend worker may prepare only the non-overlapping private verification tooling.
- Update the Cron guide and relevant guard wording to distinguish delivery completion from durable execution completion. Existing business expectations need no weakening or replacement.

### Planned phases

#### Phase 1: validate protection semantics

- Objective: Establish a precise, scoped policy and regression map.
- Planner predictions: Read-only source/governance research, preserved workspace status and this plan.
- Proposed steps:
  1. Verify the approved branch, original user changes and missing test resources.
  2. Inspect canonical journal and usage states, admission ordering, guard release, deletion, pruning and occurrence retention.
  3. Stress namespace matching, source versus execution key, expired leases, late accounting, missing evidence and scan progress.
- Predicted verification: Exact source-backed state authority and explicit bounded compatibility decisions.
- Completion criterion: No unresolved user decision; implementation can remain PHP-only without schema changes.

#### Phase 2: implement protection and regressions

- Objective: Make guard lifetime follow the admitted execution while preserving delivery accounting.
- Planner predictions: Cron protection service/policy, guard service, scanner, context pruning and focused Pest tests; small documentation clarification.
- Proposed steps:
  1. Delegate cohesive PHP implementation with exact scoped execution evidence.
  2. Add bounded periodic release and prevent terminal occurrence GC from erasing active execution references.
  3. Preserve deletion/pruning protection even with a missing physical guard row.
  4. Cover normal acknowledgement, lost acknowledgement, expired leases, active B versus origin A, terminal resolution, missing evidence, pruning and ancestor deletion.
  5. Align documentation without changing delivery status, provider-retry or payer rules.
- Predicted verification: Leader-inspected diff, no unrelated files or schema edits, all old positive and negative tests preserved.
- Completion criterion: Candidate and explicit behavior-to-test map ready for isolated execution.

#### Phase 3: verify and close both gates

- Objective: Prove the corrected behavior and resolve the previous quality FAIL.
- Planner predictions: A new private PHP-only harness using cached toolchains, no public ports or credentials from the demo.
- Proposed steps:
  1. Freeze a complete private source snapshot, initialize private PostgreSQL through existing Laravel migrations and preflight the testing database.
  2. Run focused Cron, deletion, retention and cleanup tests, plus Pint; fix all delta failures without weakened or skipped assertions.
  3. Run upstream full PHP coverage and measure both the correction baseline and the reverse-merge quality cursor as applicable. Reuse only exact-byte unchanged Go/frontend evidence.
  4. Freeze the review package and obtain independent quality and focused security verdicts; retain the original findings and any corrected assumptions.
- Predicted verification: At least 80% changed executable-line coverage, all mapped tests and required gates PASS, no fabricated runtime or provider result.
- Completion criterion: The failure is demonstrably fixed on the exact reviewed candidate.

#### Phase 4: finish and remove test resources

- Objective: Leave the approved branch and an accurate audit trail, with no ephemeral services.
- Planner predictions: Updated existing Cron operation, completed plan, a conventional local fix commit if appropriate; no push or live database operation.
- Proposed steps:
  1. Confirm the accepted package still matches the source and preserve unrelated artifacts and worktrees.
  2. Update the existing operation with the approved correction, evidence and limitations.
  3. Stop and remove only this task's private containers, networks and database volumes.
- Predicted verification: No code drift, correct Git state, original demo and data preserved, no paid call or automatic activation.
- Completion criterion: Exact remaining deployment boundaries and verification results reported without a clean claim while either gate blocks.

## Execution ledger

### Ledger rules

The planner baseline is immutable. Only the orchestrator records independently checked findings, phase completion, corrections, approvals, gate identities and closure. Members return evidence and never edit this plan.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-26: correction approved and baseline revalidated

- Event: Phase 1 complete; implementation approved.
- Planner prediction: Resolve the guard-lifetime policy before changing observable behavior.
- Subagent claims: The known failure comes from delivery-terminal status being mistaken for execution completion. Existing scoped journal/usage patterns and bounded cleanup queries are reusable.
- Orchestrator finding: User approval authorizes the stronger scheduled-work protection required by the expectation. The implementation must preserve the delivery ledger's existing grace/terminal semantics while retaining context until the exact turn resolves. No new migration, Go DML or grant is needed.
- Independently verified facts: Current target is the explicitly selected feature/user-company-projects at 46bb692, with no tracked/index changes and only the original telemetry directory and load-test binary untracked. Prior private test services are absent. The complete Go journal uses durable completed/failed/cancelled terminal status and can keep accounting open afterwards.
- Decision and impact: Proceed with one PHP writer and a separate private test-tooling writer. Do not repeat default-stack testing or mutate frozen evidence from the previous integration.
- Next action: Inspect implementation and documentation, then create a new private snapshot for the mapped tests.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-26: execution policy implemented and statically corrected

- Event: Phase 2 complete after source/diff inspection.
- Planner prediction: Keep delivery semantics while extending source/destination guard lifetime to the admitted execution.
- Subagent claims: The PHP policy, guard checks, bounded scanner release, context pruning and retention are implemented with regression coverage. Documentation distinguishes the two lifecycles.
- Orchestrator finding: The first policy used the current mutable cron mode and selected protected terminal rows before the GC batch limit. Independent inspection rejected both: old occurrences must use their immutable target_mode snapshot, and active rows must not starve eligible rows behind the limit. The bounded follow-up corrects both object and query policy and adds both mode-patch directions and a realistic batch-progress regression.
- Independently verified facts: Only the intended PHP services/job/tests, the Cron guide and chat directive changed; there is no migration, Go, endpoint, contract, grant or dependency change. Existing positive/negative cases remain. The original guide's delivery statuses, prompt purge, grace and no-provider-replay behavior remain unchanged. Deletion/pruning checks also consult exact execution proof when a physical guard is missing.
- Decision and impact: Accept the cohesive PHP candidate for isolated verification. The source is the explicitly approved primary checkout; tests must use only frozen private copies, never the bind-mounted demo tree.
- Next action: Execute mapped and upstream suites and measure changed executable lines.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-26: deterministic verification passes on source-v3

- Event: Deterministic pass complete; independent review pending.
- Planner prediction: Test every behavior change and all affected upstream paths without weakened constraints or skipped new cases.
- Subagent claims: Private harness setup and fixture corrections are ready; no application-test claim was accepted without leader execution.
- Orchestrator finding: The first private preflight caught an incorrect repository/app mount layout and a provisional capability expectation. Both were corrected to match actual isolated execution. Two delta runs then exposed only invalid fixtures: duplicated scheduled slots and multiple running journals on one same_chat. The fixtures now use unique slots and four distinct new_chat destinations; the real uniqueness and one-running-turn constraints remain intact.
- Independently verified facts: The leader executed canonical root-Make workflows on immutable source-v3, private PostgreSQL 18 testing and Redis DB 15. Runtime identity, complete migration status, Composer refresh and Pint pass. Mapped suites: 116 passed, 654 assertions. Full PHP: 3969 passed, 20341 assertions, one unchanged Compose test skipped because the cached PHP image has no Docker CLI. No new test was skipped or removed. Changed executable coverage: 283/290 lines, 97.59%, above the unchanged 80% threshold. No changed Action/Request/Resource file requires a new endpoint threshold. Earlier Go/frontend evidence covers only byte-identical unchanged surfaces.
- Decision and impact: Freeze the actual source and verification code for judgment. The expected private-runtime zero effective capability assumption was not a measured fact: the cached PHP binary carries only NET_BIND_SERVICE, producing exactly 0x400 permitted/effective/bounding with zero inheritable/ambient and NoNewPrivs=1. Documentation records the actual bounded profile; no host ports, host network, socket, real secrets or additional capability were introduced.
- Next action: Obtain quality and focused security verdicts on the exact frozen package, then close or delegate only a verified blocking correction.

#### Checkpoint 2026-10-26: open usage remains protective without canonical terminal proof

- Event: The first judgment pass remained FAIL; the bounded correction and final gates now pass.
- Planner prediction: Missing journal plus scoped open usage is conservative, while an exact terminal journal takes precedence over late accounting.
- Subagent claims: Initial security review considered close_requested_at sufficient evidence of late accounting, but quality identified the stricter documented missing-journal rule.
- Orchestrator finding: Without the canonical journal, a close request cannot replace durable terminal proof. Both object and SQL policies now retain protection for any matching open usage scope, regardless of close_requested_at. A matching completed/failed/cancelled journal still releases protection. This is a conservative correction inside the user-approved lifetime requirement, not a waiver or new payer policy.
- Independently verified facts: The new delivered/failed dataset cases cover missing journal, old open usage with a close request, deletion 409, missing-guard prune fallback, scanner reaping and metadata GC. A too-long fixture turn identifier was shortened without changing assertions or schema. On immutable source-v5, the leader reran all 122 mapped tests: PASS, 691 assertions. Full PHP: 3975 passed, 20378 assertions and the one unchanged Docker CLI Compose skip. Pint: 1100 files PASS. Coverage: 282/289 changed executable lines, 97.58%. All 69 private helper tests pass, with all five measured modules at least 88.9%.
- Independently verified facts: Quality-gate-b PASS and security-review-specialist-a PASS, read-only and response-only, on final package 605a34fcfce07c6683e7e0279ef60c0eb6ae9af0450259e4c1487b08b0a7ee5d. All 14 correction paths, 184 reverse-delta-plus-correction paths and 14 private helper code hashes match the frozen source and worktree. Earlier Go/frontend code remains byte-identical and is supported only by its original verified results.
- Decision and impact: Advance the previously blocked quality cursor only after both final PASS verdicts. Keep delivery-terminal prompt purge, retries, grace and no-provider-replay rules unchanged. Retain missing-journal open usage conservatively until canonical resolution.
- Next action: Commit the accepted correction, remove the exact test resources and close the operation.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-26: local fix and private-resource disposal verified

- Event: Phase 4 complete.
- Planner prediction: Preserve the requested user-company-projects branch and leave no temporary test service.
- Subagent claims: None used as completion evidence.
- Orchestrator finding: The leader rehashed the accepted package and committed only its 14 reviewed paths as a77687ac331a64eb53457d63056768d8129b2f72, fix(cron): retain context guards until turn completion. The earlier reverse fast-forward from 2bc9ae6 to 46bb692 remains in its ancestry. Cron and native-chat-files worktrees were not changed.
- Independently verified facts: Canonical private php-down and DISPOSE=1 php-dispose removed this task's three containers, internal network and exact PostgreSQL test volume. The eight original demo services remain healthy without a restart. The demo received only the approved source changes; no application database migration, reset, seed, key operation, scheduler activation, paid call or push occurred. Original telemetry and load-test binary remain excluded from commits.
- Decision and impact: Close the implementation and preserve private frozen evidence under /home/lorenzo/.cache/envai-cron-active-turn-protection-20261026. The operation and plan closure are documentation-only; executable tests and coverage for that closure are N/A, with static validation required.
- Next action: Validate trace Markdown, links, whitespace and final Git state, then hand off.

## Plan-variation ledger

### Variation V-001: missing-journal open usage requires conservative retention

- Baseline reference: Exact execution evidence and conservative missing-journal policy in Phase 2.
- Discovered evidence: The first implementation excluded open scopes with close_requested_at; quality correctly identified that the documented open-scope fallback has no such condition when canonical journal evidence is missing.
- Decision: Remove that condition from the object and SQL predicates, while preserving terminal-journal precedence. Keep all six new regression dataset cases and the original missing-both grace behavior.
- Scope and downstream impact: One service and three existing test files; no schema, endpoint, new dependency, Go query or paid-work change.
- Approval: Within the explicit user-approved stronger guard lifetime; no new approval-dependent project requirement.
- Resolution: Final Source-v5 suites, 97.58% coverage and both focused verdicts PASS.

### Variation V-002: actual private runtime profile and fixture constraints

- Baseline reference: Phase 3 private canonical Make verification.
- Discovered evidence: Repository-relative tests require the application under /repo/apps/control-plane with the whole root at /repo. The cached PHP executable has cap_net_bind_service=ep and actually executes with only NET_BIND_SERVICE permitted/effective/bounding, zero inheritable/ambient and NoNewPrivs=1. Initial fixtures also collided on unique schedule slots, the single running turn per chat, and a 40-character origin identifier limit.
- Decision: Use the consistent read-only private mount layout and document the actual minimal file-capability profile, rather than claiming unmeasured zero effective capabilities. Correct test data with unique slots, distinct destination chats and valid identifiers; never weaken production constraints.
- Scope and downstream impact: Private harness and narrowly scoped fixtures only. No host ports, external network, Docker socket, real credentials, extra capabilities or live database are introduced.
- Approval: Existing isolated-verification scope; no demo deployment, restart or migration permission inferred.
- Resolution: Actual runtime/DB preflight, all mapped and full tests, helper tests, coverage and final security review pass.

## Closure evidence

### Final outcome

Completed on feature/user-company-projects as a77687a after the requested reverse merge. Delivery acknowledgement no longer releases source or destination context protection while the exact scheduled execution remains active. Bounded scanning releases it after canonical terminal resolution; stale open usage without journal remains conservative, and unrelated turns or later cron-mode patches do not change the association. All private test resources are removed. No push, demo migration or restart was performed.

### Quality and security evidence

Final deterministic PASS, quality-gate-b PASS and security-review-specialist-a PASS on manifest 605a34fcfce07c6683e7e0279ef60c0eb6ae9af0450259e4c1487b08b0a7ee5d. Leader-executed Source-v5: 122 mapped cases/691 assertions, full PHP 3975 cases/20378 assertions, one unchanged Compose CLI skip, Pint 1100 files, and 282/289 executable correction lines covered (97.58%). Private helpers: 69 tests, all five measured modules at least 88.9%. Prior failures remain in the ledger and are not relabeled as passing; the user approval did not waive either gate.

### Operation record

[Updated Cron operation and execution-lifetime correction](../operations/2026-10-14-chat-cron-wakeups.md#aggiornamento-2026-10-26-protezione-fino-al-terminale-del-turno).
