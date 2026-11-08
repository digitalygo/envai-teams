---
document_type: mycelium-plan
plan_id: 2026-10-25-merge-alpha-into-chat-cron
status: completed
created_at: 2026-10-25
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-25
last_updated_at: 2026-10-25
---

# Merge alpha into chat cron scheduling

## Current execution snapshot

- Status: Completed; Alpha is merged locally into the requested cron branch, before the separate company-project merge.
- Baseline identity: 2026-10-25-merge-alpha-into-chat-cron, version 1.
- Execution baseline: Cron a2076c991f6acd0c4e86455da048db5b330eafb7; Alpha 0627a43ce4502b23ce4b00afb12ef8f6ec742a2c; common ancestor b590e6b8758b53346d4e0356c384585373b1b8ea.
- Active phase: All four first-slice phases complete.
- Last verified checkpoint: Merge 62a959fc065676082ad5900b1f1e1158ea414bf6 has the intended cron/Alpha parents and exact reviewed tree; all disposable tests are removed and the original demo remains healthy.
- Last successful checks: Full Go race/vet/build and 160 real-PG tests PASS; incoming Go coverage 91.27%. PHP mapped delta and final 99 contract/cron cases PASS, Pint 846 PASS, primary coverage 91.96% and 42 endpoints at least 91.67%. Full PHP retained one unrelated unchanged timing failure, isolated media suite 13 PASS. Debug UI 170, scenario 23, Python 270, real gateway/Node three-scenario contract and 99 edge assertions PASS; JS incoming coverage 96.45%, media-provisioning helper 94.36%. All static contract/Markdown checks PASS.
- Open blockers: None for this Alpha-only slice. Company-project integration and any deployment remain separate.
- Required approvals and gates: Source commit/push and Alpha-first merge approved and executed. Quality and focused security PASS on the exact code tree; executable delta and endpoint thresholds met. No cron push, deployment, live migration, scheduler activation or paid test performed.
- Next action: Handoff on the retained cron checkout for the later feature/user-company-projects integration; no first-slice implementation remains.

## Planner baseline

### Problem statement

The user requests a staged integration: publish the current feature branch, work on feature/chat-cron-scheduling, merge Alpha first and resolve/fix its integration, then later merge feature/user-company-projects. This plan covers the first Alpha slice only, preserving a clear handoff before the company-project port.

Cron has two unique commits and Alpha has 45 since their common ancestor. Alpha adds 511 changed paths, including ATP v3, nullable/observed cost semantics, durable turn and usage recovery, Redis spooling, managed wiki, original/native attachments, scenario testing and runtime/CI hardening. Cron adds bounded synthetic input, durable schedules and occurrences, service signatures and wakeup presentation. Both parents are still user-owned; company tenancy is not already in Alpha.

### Research and evidence

Four locator domains inspected the cron checkout's directives, expectations, traces and source. Two independent analysts compared the cron runtime and governance with the pinned Alpha archive. The leader read the actual cron delivery implementation, Alpha start/admission and recovery implementation, cron chat-execution directive and Alpha infrastructure directive.

Important seams are the cron inbox and Alpha's accepted context snapshot, wakeup event ordering, native-file and tool-call deep copies, compaction tails, journal recovery and immutable terminals. Alpha requires PostgreSQL to authorize functional terminals, a shared nonpersistent Redis spool, no ambiguous provider replay, and canonical ATP v3 mutation paths. Cron requires finite schedules, distinct occurrences, one active turn, public-message 409, explicit inherited teams, bounded retry, private internal HTTP and metadata-only trace with a narrow content exception for schedule snapshots.

The Git-only dry merge reports 21 conflicting paths. These include three PHP integration files, eight Go source/test files, Compose, edge, protocol/contracts and documentation. Auto-merging is not semantic acceptance. The immutable historical events-v2.json supplied by Alpha must remain byte-identical to that parent; new wakeups are added to v3.

The primary checkout is bound into the live demo at apps/control-plane. Switching it would expose legacy or conflicted source, so the user-named cron branch is checked out at /home/lorenzo/Documents/github-digitalygo/1-1-5-envai-aaas-chat-cron-scheduling. The primary feature branch and unrelated native-chat-files worktree remain unchanged. This is the requested ongoing cron working checkout, not a race or temporary test worktree.

### Hypotheses, decisions, and rationale

- Preserve both parents' behavior rather than take one whole side. Reuse existing admission, inbox, attachment and recovery helpers instead of adding parallel lifecycle paths.
- Use Alpha's canonical v3 routing, explicit negotiation and nullable-cost semantics while retaining cron wakeup source/event semantics and private HMAC delivery.
- Unify ordinary, prepared and cron-started turn admission so cron does not bypass durable journal intent, terminal preparation, recovery, attachment validation or one-turn locking.
- Deep-copy native files and tool calls together. Preserve pending synthetic inputs during compaction and persist complete native-file references through hydration/fork/restore.
- Keep the current user ownership model unchanged for this intermediate Alpha slice. Do not invent a project payer policy or partially import company tenancy before the separately ordered feature merge. This intermediate is not a deployable company-project release.
- Keep imported Alpha migrations byte-equivalent unless a real schema integration issue requires a separate approved single-writer migration task in the main worktree. No manual schema edit is planned here and no migration is applied to the demo.
- Use disjoint backend, protocol/infrastructure, frontend and documentation ownership where feasible. Only backend-b is available under the session's provider/model exclusions; use a single implementation member rather than evade routing with a general agent. No schema race or same-file parallel writers.
- Verification uses only private snapshots, isolated testing databases and fake providers. Reuse known compatible toolchain images and root Make entrypoints without forwarding the real root environment.
- Do not fix the unrelated existing Console-formatting failure on the source branch as part of this Alpha merge. The source publication changes documentation only; its pre-existing CI signal remains explicit.

### Planned phases

#### Phase 1: publish the current source and prepare the named target

- Objective: Publish only the completed assessment and select the requested cron branch without disturbing the demo.
- Planner predictions: One documentation commit on feature/user-company-projects; preserve two unrelated local artifacts; a dedicated clean cron worktree.
- Proposed steps:
  1. Update dotfiles, fetch refs, verify branch choices and snapshot untracked scope.
  2. Verify and commit only the existing PR assessment, then push the source topic branch.
  3. Create the named cron checkout and clean fast-forward sync it; verify main's demo mount remains on the source branch.
- Predicted verification: Source remote equality, documentation lint, no source/index changes, no excluded artifacts staged, no new demo lifecycle action.
- Completion criterion: Independently verified source publication and clean cron baseline.

#### Phase 2: resolve Alpha and integrate runtime semantics

- Objective: An unstaged-resolution-free merge tree preserving Alpha and cron behavior.
- Planner predictions: Existing 21 conflict paths plus bounded integration corrections/tests in chat, orchestrator, gateway, protocol, PHP wiring, debug UI and docs. No new schema or endpoint scaffolding.
- Proposed steps:
  1. Perform a pinned no-commit/no-autostash merge in the cron checkout and inspect the actual conflict list.
  2. Delegate bounded resolution groups, with one owner for each file and no trace edits by members.
  3. Inspect actual changes for journal bypass, lost file/tool context, event ordering, unknown cost coercion, public internal routes, new SQL grants and weakened tests.
  4. Preserve immutable v2 schema and synchronize canonical/documentation OpenAPI copies; document the cron feature as a v3 extension.
- Predicted verification: No unresolved index stages or conflict markers; imported migrations and frozen v2 blob equal Alpha; public and internal routes remain distinct; new native/cron interaction regressions cover every executable resolution.
- Completion criterion: Leader-inspected source and explicit delta test/coverage map ready for deterministic verification.

#### Phase 3: independently verify and review the combined tree

- Objective: Prove the Alpha-plus-cron slice before creating its merge commit.
- Planner predictions: New private harness and disposable resources only; broad imported tests plus focused cross-parent regression coverage.
- Proposed steps:
  1. Run root Make Go race, vet and build; PHP full suite with safe testing preflight, coverage and Pint; Node/debug, scenario consumer, Python CI helpers, edge/contracts and relevant runtime checks.
  2. Run real PostgreSQL suites where the imported worker/journal behavior requires them, serialized after PHP tests, using Laravel-only schema initialization in the disposable testing database.
  3. Compute executable coverage against the starting cron HEAD, with imported and manual production behavior included, plus endpoint thresholds. Report skipped existing opt-in cases honestly.
  4. Delegate strict read-only quality judgment and focused security on a frozen non-trace manifest. Delegate bounded corrections and repeat affected checks and both review passes as needed.
- Predicted verification: All mapped delta tests pass without deleted/skipped/weakened cases; coverage at least 80%, endpoints at least 90%; no providers or production services contacted.
- Completion criterion: Independent deterministic results and exact quality/security PASS on the stable combined tree.

#### Phase 4: finalize the Alpha slice and hand off the later feature merge

- Objective: Record a correct two-parent Alpha merge on the requested cron branch, separately from the company-project integration.
- Planner predictions: Local merge commit with cron and Alpha parents, linked trace updates, clean requested checkout except intentional records, source/demo worktree untouched.
- Proposed steps:
  1. Recheck refs and manifest, stage only reviewed resolutions and create the requested merge commit.
  2. Verify Alpha ancestry, exact parentage, source branch/index preservation and absence of collateral artifacts.
  3. Update the existing cron operation record with this first-slice evidence and its explicit undeployed/intermediate limits.
  4. Remove disposable tests and inspection archive, retain the user-requested cron checkout for the later company-project merge, and report the verified handoff.
- Predicted verification: No push of cron implied by the source-branch publication approval; no live migration, restart, scheduler or paid message; original source checkout and running demo preserved.
- Completion criterion: Verified local Alpha slice and explicit pending second merge, with required tests/reviews and cleanup recorded.

## Execution ledger

### Ledger rules

The planner baseline is immutable. Only the orchestrator records accepted/rejected findings, independently verified outcomes, gates and phase closure. Members return evidence and never edit this plan or operation records.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-25: source publication and target isolation verified

- Event: Phase 1 complete.
- Planner prediction: A separate target checkout prevents the demo from reading legacy or conflict-marked PHP source.
- Subagent claims: None used as execution evidence.
- Orchestrator finding: The user explicitly named both topic branches and the merge order. A primary-checkout switch would affect a real bind-mounted demo, so the named cron branch is selected in a dedicated worktree.
- Independently verified facts: Chezmoi succeeds, default resolves to alpha, source and remote were equal before the documentation commit. Only the assessment was staged and pushed as 2bc9ae66ae77860d8cb9dec4c7fb1cd8c139602b. The cron local/remote baseline is a2076c991f6acd0c4e86455da048db5b330eafb7, clean after fast-forward pull. Main remains feature/user-company-projects with only the same two unrelated artifacts untracked. Alpha is pinned at 0627a43ce4502b23ce4b00afb12ef8f6ec742a2c. Git-only merge simulation found 21 conflicts.
- Decision and impact: Begin only the Alpha integration slice. The source documentation publication's current CI has the known Console formatting failure; execution CI passed and other runs remain monitored. No code change or new green Console claim is inferred from that publication.
- Next action: No-commit merge and delegated conflict resolution.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-25: both-parent code and protocol resolution accepted for testing

- Event: Phase 2 source resolution complete, not a completion or deployment claim.
- Planner prediction: Keep the cron inbox and finite scheduling behavior while adopting Alpha's durable journal, native attachments, ATP v3 and cost semantics.
- Subagent claims: Go owner resolved its eight conflicted files and bounded richer-history/lifecycle corrections; PHP/infra/contract owner resolved eight owned machine files; documentation owner reconciled five conflicting Markdown files plus the cron guide; frontend owner found the production HTML auto-merge semantically complete and added a combined cron/native/null-cost regression.
- Orchestrator finding: The naive merge had duplicate start methods and lost prepared input/occurrence IDs. The accepted design uses one turn-start options path with journal admission, terminal preparation and recovery, both file/tool deep copies, turn-bound context synchronization and pending-input preservation. Source-dependent changes remain in legacy user scope for this first slice; company/key decisions are still deferred.
- Independently verified facts: All markers and unresolved stages are gone, OpenAPI copies match, frozen events-v2 matches Alpha, and all 47 migration files exactly match one of the two parents. No manual schema edit occurred. Code snapshots source, source-v2, source-v3 and source-v4 preserve the successive verification inputs. Main remains on the published source branch with only the two unrelated artifacts untracked.
- Decision and impact: Accept for deterministic testing. The documentation writer observed earlier Markdown replacement of unknown origin; the final combined docs, not an assumption about writer attribution, are the review target.
- Next action: Independent full verification and bounded corrections.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-25: early harness faults corrected before application tests

- Event: Initial private verification stopped before application suites.
- Planner prediction: Immutable private snapshots and isolated test services must be sufficient for root Make verification.
- Subagent claims: The first broad harness task refused due to worker/leader role misclassification and made no changes; a smaller clarified worker task prepared the skeleton. Its initial static claims were not accepted as execution proof.
- Orchestrator finding: Actual Make execution exposed an unescaped shell parameter containing a hash in a Make variable and Composer's Filament asset script trying to write a read-only source snapshot. Private corrections moved the Go path guard to Bash and used dependency-only Composer install plus explicit package discovery. No public source or assertion was relaxed.
- Independently verified facts: The corrected source guard passes on a valid source snapshot and rejects outside/symlink paths. Dependency bootstrap and actual testing preflight passed. Only three new isolated PHP/PostgreSQL/Redis services were started; the demo remained untouched. No application pass was claimed from the failed bootstrap.
- Decision and impact: Retain failed logs and repeat real suites; no guard bypass or source-writable workaround.
- Next action: Full Go and PHP verification.

#### Checkpoint 2026-10-25: real integration failures corrected and broad checks repeated

- Event: Core Go integration verified after bounded fixes; PHP delta verified with an explicit baseline signal.
- Planner prediction: Cross-parent regressions, not conflict-marker removal, establish runtime compatibility.
- Subagent claims: Go corrections repaired child native-cron denial dispatch, canonical v3 test requests, a new replay fixture's emitted broker call ID, and complete working-context expectations during compaction. One PHP import-order correction fixed Pint only.
- Orchestrator finding: Existing exact pending-input, duplicate, persistence, terminal, marker and final-history assertions were retained. The first compacted context now explicitly includes the real intermediate assistant message required by complete working-context persistence. Stale context callbacks are bound to their originating turn so they cannot rewrite a later turn. The user-facing v3 contract and permission-denied behavior were not weakened to satisfy tests.
- Independently verified facts: Source-v3 full Go race, coverage, vet and build PASS. Source-v2 full PHP executed 3242 cases plus 13 existing conditional skips: 3241 passed and one failed in MediaObjectReclaimerTest's one-second grace boundary. Both that test and its production reclaimer have identical Git blobs in both parents and the merge; isolated rerun passed all 13 tests and 47 assertions. No media fix or test change was made. Source-v4 differs in PHP only by import ordering; 99 contract/cron endpoint tests and 762 assertions plus Pint 846 files PASS. Incoming PHP coverage is 4129/4490 executable lines, 91.96%, including migration code; all 42 affected endpoint files exceed 90%.
- Independently verified facts: Leader root Make debug UI suite passed 170 cases, scenario and all Python CI helper checks passed, OpenAPI mirror remains equal and actual edge integration passed with the cron internal routes blocked and v3 routes preserved. Edge uses its repository-declared Docker-specific script and disposable names; no demo ports, containers or image tags were changed.
- Decision and impact: All mapped PHP cases passed; keep the unchanged media timing failure as an out-of-scope signal under AGENTS, not a false full-suite green. Proceed to real-PG coverage and final review.
- Next action: Fix the private PostgreSQL preflight parser without relaxing its safety checks, then run the existing real-PG tests serially.

#### Checkpoint 2026-10-25: real database and real proxy integration accepted

- Event: Remaining deterministic integration checks complete.
- Planner prediction: Imported PostgreSQL-only paths and JavaScript verification behavior must be exercised rather than excluded to reach coverage.
- Subagent claims: Private parser recognizes the real 47-row Laravel display; imported Go PG test fixtures were missing mandatory timestamps and valid snapshot-ready metadata; a private combined Go/Node adapter can run the existing HTTP fixture.
- Orchestrator finding: Real Laravel output uses zero, two or more padding dots depending on name length. The final parser was tested against the actual captured output with pending/missing/duplicate/name/status mutations; no migration guard was bypassed. The first genuine completions PG run failed before its assertions because imported raw SQL fixtures omitted required fields. Corrected only two Go test fixtures; no production or schema behavior was loosened.
- Independently verified facts: Final source-v5 all-package Go race, vet and build PASS. Serialized real PostgreSQL suites passed wiki 92, usage 19, completions 25, orchestrator 17 and chat 7, total 160, no skips or failures. Main independently merged unit and PG profiles by maximum count per canonical block: 4278/4687 incoming Go statements, 91.27%. All 172 Go production files remain byte-identical across the prior and final test-fixture snapshots.
- Independently verified facts: Leader independently reran the existing Go-overlay fixture with actual Node proxy and gateway in a network-none container, using cached Go 1.26.10, Node 24.22.1 and CGO compiler. Unknown, known-zero and cancellation scenarios passed with synthetic providers only. Combined V8 data converted through the existing cached AST/Istanbul toolchain gives 407/422 incoming JS executable lines, 96.45%, including the unexecuted 10-line launcher in the denominator. Inline HTML JS is 116/116, the example client 118/118. Root Make debug UI 170 and scenario 23 tests passed again. Python CI 270 passed, new helper 251/266 lines, 94.36%. Canonical edge integration passed 99 assertions and removed its temporary resources.
- Decision and impact: Accept deterministic delta evidence, preserving the explicitly non-green unrelated full-PHP timing signal. All actual application tests required for the resolved slice pass; no paid work or demo change.
- Next action: Frozen-package judgment and security.

#### Checkpoint 2026-10-25: exact-tree quality and focused security passed

- Event: Phase 3 complete.
- Planner prediction: The combined source is accepted only after both read-only review verdicts bind to a stable manifest.
- Subagent claims: Quality-gate-b PASS with explicit recognition of the unchanged media timing advisory and first-slice scope; security-review-specialist-b PASS with no blockers on the manual seams and imported boundaries. Both reviews were strict read-only, response-only.
- Orchestrator finding: An initial security prose hash had one transcribed digit wrong. It was not accepted as exact-tree evidence until bounded re-verification corrected the report and confirmed the actual reviewed object/leaf set and all file hashes. No source changed during that correction. The 30-line normative-reference clarification was also corrected minimally to name chat_contexts accurately, preserve the orchestrator final-outcome semantics and bind precedence to the existing infrastructure directive rather than a generic code-over-governance rule.
- Independently verified facts: Reviewed tree remains 654672f16cc1be82f6312d9e921b9b5c341e3bb8. Manifest raw SHA-256 is 78316d225f0b236937df266934f7422fe30245b04396d9f04d561cf6116948d5; all 514 non-trace staged files match actual bytes and non-Markdown files match the tested source-v5. All nine resolved Markdown/authority files pass lint and relative links, immutable v2 matches Alpha, OpenAPI mirrors match and diff checks are clean. Main source checkout remains published 2bc9ae6 with only the original telemetry and load binary untracked.
- Decision and impact: Authorize local merge finalization only, not publication, future company/payer policy or deployment. Keep advisory edge token endpoints and per-process nonce limitations scoped to the inherited Alpha topology.
- Next action: Create the merge commit and close the first-slice records.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-25: local Alpha merge and resource cleanup verified

- Event: Phase 4 complete.
- Planner prediction: Finalize only the reviewed Alpha slice on the named cron branch and retain a safe checkout for the second integration.
- Subagent claims: None used as completion evidence.
- Orchestrator finding: Created the local two-parent merge 62a959fc065676082ad5900b1f1e1158ea414bf6, without pushing cron or incorporating the company-project feature early. Updated the original cron operation rather than creating a disconnected record.
- Independently verified facts: First parent a2076c991f6acd0c4e86455da048db5b330eafb7, second parent 0627a43ce4502b23ce4b00afb12ef8f6ec742a2c, exact tree 654672f16cc1be82f6312d9e921b9b5c341e3bb8; Alpha is an ancestor. The source branch remains published 2bc9ae66ae77860d8cb9dec4c7fb1cd8c139602b with only the original unrelated telemetry/load binary local. The separate native-chat-files worktree is untouched.
- Independently verified facts: Canonical root Make removed the private PHP/PostgreSQL/Redis test containers, network and database volume. No one-shot Go/Node, Podman or edge test containers remain. The inspection-only Alpha archive was removed after validating its exact task-created path. All eight user demo services remain healthy with unchanged identities; no demo schema, credentials or runtime configuration changed.
- Decision and impact: Close the Alpha-first plan, retain its public snapshots and private evidence, and keep the user-requested cron checkout as the next working location. The company-project port and any publication or deployment of cron remain separate.
- Next action: Static trace validation, documentation-only record commit and user handoff.

## Plan-variation ledger

### Variation V-001: keep an unchanged media timing failure outside the merge delta

- Baseline reference: All mapped delta tests pass; unrelated baseline failures are reported without unrelated fixes.
- Discovered evidence: Full Xdebug PHP run crossed the MediaObjectReclaimerTest fixture's one-second grace margin. Both source and test have exactly the same blobs in cron, Alpha and the merged index; isolated rerun passes 13/13 with 47 assertions.
- Decision: Do not modify or weaken the unrelated test or media retention logic. Accept mapped PHP delta evidence and disclose the non-green full-run signal.
- Scope and downstream impact: No source delta; the full-run clover remains evidence for 91.96% executable incoming coverage. Final quality judgment must explicitly consider this signal.
- Approval: Existing repository delta policy, not a user waiver or invented success.
- Resolution: Isolated rerun and final contract/cron/Pint checks independently verified; final quality review pending.

### Variation V-002: verify private guard behavior against real tool output

- Baseline reference: Private helpers fail closed on wrong paths or pending schema without weakening verification.
- Discovered evidence: An initial broad worker refusal and two bootstrap defects were corrected. The new real-PG runner's first migration parser expected an old ASCII table; a correction recognized Laravel's dot/Ran display but still rejected long migration rows rendered without dots. All 47 applied names were directly observed through root Make.
- Decision: Fix only the concrete parsing assumptions and test the actual captured positive output plus pending/missing/duplicate/wrong-name negatives. Do not remove the guard, create tables from Go or connect to the demo.
- Scope and downstream impact: Private verification artifacts only; all application test and migration files remain unchanged by this variation.
- Approval: Within the already approved safe verification contract.
- Resolution: First bootstrap corrections verified; second real-output edge case still pending.

### Variation V-003: complete real-PG fixtures and the actual gateway/Node contract

- Baseline reference: Phase 3 imported behavior requires actual database and consumer integration, not only hermetic tests.
- Discovered evidence: The real Laravel output needed zero/two/many-dot padding support. Real completions tests then exposed two imported raw SQL fixtures missing required timestamps and ready converted-snapshot fields. Initial JavaScript coverage also showed the imported gateway/proxy verification adapter unexecuted.
- Decision: Correct only the private parser and test fixtures, preserving schema, production behavior and all positive/negative assertions. Reuse cached Go 1.26.10 and PHP/Node 24.22.1 toolchains in a private network-none container to run the existing Go-overlay HTTP fixture through root Make.
- Scope and downstream impact: Two Go test files and private verification definitions. All 172 Go production files remain byte-identical across final fixture corrections. No dependency upgrade, provider call, new schema, user environment or live runtime change.
- Approval: Within the user's merge/necessary-correction and safe-verification scope; not an authorization for the future company payer policy or activation.
- Resolution: The actual captured migration status and tamper negatives pass; all 160 real-PG tests and the three-scenario real gateway/Node contract pass independently. Incoming coverage is Go 91.27%, PHP 91.96%, JavaScript 96.45% and Python helper 94.36%. This closes the pending parser entry above.

## Closure evidence

### Final outcome

Published the source assessment as 2bc9ae66ae77860d8cb9dec4c7fb1cd8c139602b, then locally merged Alpha into feature/chat-cron-scheduling as 62a959fc065676082ad5900b1f1e1158ea414bf6. The 21 conflicts and required integration corrections are verified. Alpha ancestry, exact parentage and frozen code tree match. The cron checkout remains available for the separately ordered company-project merge; it was not pushed. Original demo source branch, unrelated artifacts, other worktree and eight running services are preserved. Disposable resources are removed. No deploy, live migration, scheduler activation, credential use or paid message occurred.

### Quality and security evidence

Quality-gate-b PASS and security-review-specialist-b PASS, strict read-only and response-only, on 514-file manifest 78316d225f0b236937df266934f7422fe30245b04396d9f04d561cf6116948d5 and exact committed tree 654672f16cc1be82f6312d9e921b9b5c341e3bb8. The security prose transcription typo was corrected through bounded read-only object/index/manifest verification before acceptance. Deterministic evidence: full Go race/vet/build and 160 PG tests; primary Go 4278/4687 statements, 91.27%; primary PHP 4129/4490 executable lines, 91.96%, 42 endpoints all at least 91.67%; final 99 PHP contract/cron cases and Pint 846 files; debug UI 170, scenario 23, real gateway/proxy three-scenario contract, 99 edge assertions, Python CI 270 and new helper 94.36%; primary JS 407/422 executable lines, 96.45%. Full PHP's one unchanged timing failure and isolated 13-case successful rerun remain explicit, not relabeled as a green full suite. No local golangci-lint run is claimed because the binary is unavailable. Scope is Alpha-first only and not deployment readiness.

### Operation record

[Updated cron operation and Alpha-first verification](../operations/2026-10-14-chat-cron-wakeups.md#aggiornamento-2026-10-25-alpha-integrata-prima-del-porting-companyproject).
