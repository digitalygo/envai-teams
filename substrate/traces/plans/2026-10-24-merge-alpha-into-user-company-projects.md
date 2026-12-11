---
document_type: mycelium-plan
plan_id: 2026-10-24-merge-alpha-into-user-company-projects
status: completed
created_at: 2026-10-24
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-24
last_updated_at: 2026-10-25
---

# Merge alpha into the company-project feature branch

## Current execution snapshot

- Status: Completed; the verified local merge is on feature/user-company-projects.
- Baseline identity: 2026-10-24-merge-alpha-into-user-company-projects, version 1.
- Execution baseline: Feature bbfa0fe76513b4b350450cb557d58374ee840a6c, alpha 0627a43, common ancestor 2e388c28db9a2b5ffb87395459e6571cebac833b.
- Active phase: All phases complete.
- Last verified checkpoint: Merge 9f513542b04194a3f8f9a351325d0d1d3ed59bfa has the exact reviewed tree and parents; local work is preserved and temporary resources are removed.
- Last successful checks: PHP full suite 3657 passed and 13 existing conditional skips, focused final imports 14 passed, Pint 1022 files; Go full race/vet/build and real PostgreSQL wiki tests; 1123 console tests and 85 browser cases; 270 Python, Node and scenario checks. PHP executable delta 91.86%, Go changed-block statements 95.93%, new media helper 94.36%.
- Open blockers: None for the requested Git merge. New wiki/native subsystems remain undeployed and their migrations unapplied.
- Required approvals and gates: Local merge approved; quality and focused security PASS on the frozen tree. No push, schema apply or demo rebuild/restart performed.
- Next action: User handoff; leave the eight requested demo services running.

## Planner baseline

### Problem statement

The feature branch and alpha diverged by six and seventeen commits. Alpha imports native-file handling, wiki summaries/classification and runtime/CI security updates across 142 paths. The feature branch contains project tenancy, human-session console management, analytics and the team test chat. A plain textual merge cannot establish semantic compatibility.

### Research and evidence

The four required locator domains identified the infrastructure, tenancy, auth and streaming directives; company access and explicit-team/history expectations; prior feature and alpha operations; and source/test locations. The leader independently verified actual Git refs, source diffs and preservation boundaries because the read-only research tools do not expose Git objects.

Current governance requires project-owned resources and keys, explicit immutable team binding, content-free accounting, incremental Laravel-only schema changes and local-only known-credential seeders. Alpha introduces a DemoTeamSeeder that still writes user_id on project-owned tables; current DemoFixtureSeeder and tenancy schema use project_id and created_by_user_id. Incoming original-file and summary flows must retain the feature branch's scope and attribution.

The running demo uses frozen Go/UI images but bind-mounted Laravel source. No schema, seed, provider call or runtime restart is authorized. Final source checkout inevitably changes the bind-mounted PHP files, so compatibility must be assessed explicitly and no claim of an unchanged runtime may be made merely because containers were not rebuilt.

### Hypotheses, decisions, and rationale

- Prepare and verify the merge outside the active worktree to protect uncommitted fixes and avoid exposing unresolved conflict markers to PHP.
- Preserve both feature behavior and upstream functionality; reject legacy user-owned scope when it conflicts with the normative tenancy directive.
- Use a single mechanical Git writer for the no-commit merge, then bounded non-overlapping implementation tasks if conflict groups need parallel resolution. No race for migrations or schema.
- Keep the merge index separate from the five existing console working-tree fixes. Those fixes may be overlaid unstaged in the integration worktree for testing, but must not enter the merge commit.
- Test only isolated PostgreSQL testing databases and synthetic providers. Do not use the running demo database, platform credentials or live network workflows.
- Retain the pending working-tree changes after final integration. Create one local merge commit with the feature and alpha parents; do not push.
- Inspect any live-schema incompatibility before finalizing. A need for demo migration, freezing or restart is a separate approval point, not implicit in the Git request.

### Planned phases

#### Phase 1: prepare and resolve the isolated merge

- Objective: A complete staged merge tree with no unresolved text or semantic conflicts.
- Planner predictions: Temporary integration branch/worktree, imported alpha paths and bounded resolution changes. No active-checkout source change yet.
- Proposed steps:
  1. Record preservation state and create one dedicated worktree from the feature HEAD.
  2. Delegate a no-commit merge of the pinned alpha commit and inspect the conflict inventory.
  3. Read affected source and delegate scoped resolutions and regression tests, keeping project tenancy and imported features.
  4. Overlay the five current console fixes unstaged for combined testing without committing unrelated work.
- Predicted verification: All merge index stages resolved, correct contract copies, no conflict markers or accidental user-owned resource paths, exact main-worktree preservation.
- Completion criterion: Leader-inspected staged tree and explicit test/coverage mapping.

#### Phase 2: independently validate and review

- Objective: Verify the combined tree and the integration-specific resolutions.
- Planner predictions: Private isolated harness and disposable resources; no existing stack changes.
- Proposed steps:
  1. Run canonical root Make workflows for affected Go, PHP, contracts, CI helpers and upstream consumer suites, with safe testing DB preflight.
  2. Run impacted console checks with preserved local fixes, and verify coverage for changed executable behavior.
  3. Delegate read-only quality judgment and focused security on the import/resolution delta; correct only material findings and rerun affected checks.
  4. Verify base-route compatibility with the old demo schema or report an approval blocker if the merge cannot be applied safely to its bind-mounted source.
- Predicted verification: Delta tests pass without weakened/deleted/skipped cases; executable delta coverage meets 80–100%, and affected PHP endpoints at least 90%. Imported non-executable config/docs have justified N/A line coverage and static checks.
- Completion criterion: Independent deterministic results, quality PASS and security PASS, with any out-of-scope baseline signals explicit.

#### Phase 3: finalize the local merge and preserve the demo

- Objective: Put the verified merge commit on the requested feature branch, without unrelated commits or a push.
- Planner predictions: One merge commit with the two pinned parents; existing main-worktree changes and unrelated worktrees retained.
- Proposed steps:
  1. Recheck refs and preservation state; create the merge commit from the reviewed merge index only.
  2. Fast-forward the feature branch to that commit without stashing or overwriting its disjoint local changes.
  3. Verify parentage, alpha ancestry, retained local/untracked changes and unchanged index state.
  4. Check demo basic health/read-only routes without rebuild, schema changes, authentication-key creation or paid work.
  5. Remove only task-created worktree and disposable test resources after preserving evidence.
- Predicted verification: Alpha is an ancestor, feature branch remains current, one local merge commit, no push, and live data preserved.
- Completion criterion: Independently verified local merge plus exact test/runtime limitations reported.

## Execution ledger

### Ledger rules

The planner baseline is immutable. Only the orchestrator records verified checkpoints and closure; subagents return evidence, not trace edits.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-24: baseline and scope verified

- Event: User explicitly authorized alpha into the current feature branch.
- Planner prediction: Isolated preparation can avoid exposing conflicts to the live PHP source mount.
- Subagent claims: Governance and source locations identified; research tools could not inspect remote Git objects.
- Orchestrator finding: Medium-plus integration due to core, schema and shared-contract coupling; no dirty-path overlap does not eliminate semantic conflicts.
- Independently verified facts: Alpha is 0627a43, feature bbfa0fe and common ancestor 2e388c28; divergence 6/17; current feature upstream divergence 0/0. Eight dirty paths and unrelated untracked work are preserved. Alpha's new seeder writes legacy ownership fields, requiring integration against project tenancy.
- Decision and impact: Stage the merge in a new worktree; no push or automatic migration/deployment.
- Next action: Mechanical no-commit merge inventory.

#### Checkpoint 2026-10-25: isolated resolution accepted for testing

- Event: Phase 1 complete in the dedicated integration worktree; main remains untouched.
- Planner prediction: Textual merge must preserve feature tenancy and upstream native-file/wiki behavior.
- Subagent claims: Initial no-commit merge had 22 conflicts: 13 PHP, five Go and four docs; scoped writers resolved them and semantic ownership differences without staging or editing leader traces.
- Orchestrator finding: Resolutions combine project/key attribution, current-key native content authorization, original-key provenance, immutable snapshots, tool-call and file-reference context/deep cloning, and inert/local-only seeding. Parent cleanup now physically removes private accepted objects. A first resolution accidentally retained conversion for new unsupported chat uploads; the leader rejected it and delegated restoration of Alpha's no-hidden-OCR rejection policy. A dropped explicit HTTP 422 was also restored. Docs were re-audited after their writer admitted incomplete standards reading.
- Independently verified facts: No markers remain, index conflicts resolved, contract mirrors byte-equal, staged merge excludes all console paths. The five console fixes are unstaged exact copies of the primary checkout; its eight-file diff remains fa3eaba135eb856690dc2c54373a4f84751dceceb527e04a42f4ff21e601ab86. Isolated source snapshots preserve both initial and corrected evidence.
- Decision and impact: Accept source for deterministic testing, not yet for merge commit. No live migration, provider call, rebuild or restart.
- Next action: Full isolated verification and coverage.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-25: deterministic verification passed after bounded corrections

- Event: Deterministic pass complete; judgment and security remain pending.
- Planner prediction: Combined tree must pass affected hermetic suites and meet actual repository delta thresholds.
- Subagent claims: Test harness and targeted corrections prepared; all claims were repeated by the leader before acceptance.
- Orchestrator finding: Early failures were isolated harness issues: missing root-relative mounts, CGO/race support, empty dotenv mount, executable test temporary directory and uncached console dependencies. No tests were skipped or rewritten to hide those failures. Two real PHP integration regressions were corrected: disabled-attachment validation again precedes idempotency replay, and a new cleanup test now executes the queued cleanup worker instead of falsely expecting a faked queue to complete. One final test-only import normalization fixed Pint without changing assertions.
- Independently verified facts: Full PHP on source-v2: 3657 passed, 13 existing conditional skips, 18472 assertions, total coverage 88.9%; final equivalent-import source-v3 focused file: 14 passed, 133 assertions, and Pint 1022 files PASS. PHP primary delta is 801/872 executable lines, 91.86%, with all five affected Action/Request files at 100%. Full Go race, vet and build PASS. Existing wiki PostgreSQL suite ran serially against the isolated Laravel-migrated testing DB: 85 top-level and 119 nested passes, two existing optional skips, no failures. The leader independently merged profile counts by maximum per canonical block and reproduced Go delta 566/590 statements, 95.93%, including workers and summaries.
- Independently verified facts: All six console targets PASS with the exact unstaged overlay: 1123 unit tests and 85 browser scenarios. CI helper unit tests 270 PASS; the leader measured new provision-media-tools.py coverage 251/266 executable lines, 94.36%, using mocked provisioning only. Debug UI, scenario consumer and 37 Make assertions PASS. No live provider keys or real paid calls were used. Final source/index manifest has 133 non-trace changed files, raw SHA-256 8bd1f9ab58f215ab5e839284febecff8d3a0ac17742bfb0c4d15166d765ff681, tree 360394a93ddfd3fb84462d3bb67ec23c9c712390.
- Decision and impact: Accept deterministic results. The earlier full run's warnings were caused by a missing private empty .env; the corrected full run is green. Coverage is gated against the feature execution baseline, not unrelated pre-existing feature-only differences against Alpha.
- Next action: Read-only quality and security on the exact frozen tree.

#### Checkpoint 2026-10-25: quality and security cleared the frozen merge

- Event: Phase 2 complete; local Git finalization authorized.
- Planner prediction: Only a deterministically verified and reviewed tree may reach the active checkout.
- Subagent claims: Quality-gate-b PASS and security-review-specialist-b PASS in strict read-only, response-only mode. Primary providers are session-known unavailable. The security report used a thematic branch label in its prose, but its actual verified parents, tree and full 133-file manifest match this plan exactly.
- Orchestrator finding: No blocking findings. The report confirms current-key authorization, immutable origin provenance, physical private-snapshot deletion, native no-OCR policy, context integrity and local-only seeding. Imported features remain gated until a separately authorized deployment.
- Independently verified facts: Tree remains 360394a93ddfd3fb84462d3bb67ec23c9c712390 and all manifest hashes remain stable at 8bd1f9ab58f215ab5e839284febecff8d3a0ac17742bfb0c4d15166d765ff681. No active custom hooks or forced signing were found. The five console fixes remain outside the merge index. The main branch and its original diff fingerprint are unchanged, index empty.
- Decision and impact: Create exactly the requested local merge commit and apply it by fast-forward, without push, stash, overwrite or runtime/schema operation.
- Next action: Commit, fast-forward, collateral and basic runtime checks.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-25: local merge finalized and cleanup verified

- Event: Phase 3 complete on the requested feature branch.
- Planner prediction: The reviewed two-parent merge reaches the main checkout without stashing or committing its existing local edits.
- Subagent claims: None used as completion evidence.
- Orchestrator finding: Created merge commit 9f513542b04194a3f8f9a351325d0d1d3ed59bfa from the reviewed integration index, then fast-forwarded feature/user-company-projects. No remote publication occurred.
- Independently verified facts: First parent bbfa0fe76513b4b350450cb557d58374ee840a6c, second parent 0627a43ce4502b23ce4b00afb12ef8f6ec742a2c, tree 360394a93ddfd3fb84462d3bb67ec23c9c712390. Alpha is an ancestor. The index is empty and the original eight-file working-tree diff fingerprint remains exactly fa3eaba135eb856690dc2c54373a4f84751dceceb527e04a42f4ff21e601ab86; the five console edits were not committed. Main's unrelated untracked files and the existing native-chat-files worktree are retained.
- Independently verified facts: Console login, public health and JWKS return 200 after the bind-mounted PHP checkout update; unauthenticated execution capabilities return 401. All eight original demo container identities remain healthy. Read-only Laravel/database probing confirms zero imported migrations applied, wiki and attachments disabled and 469 available models. No provider or paid call, schema action, seed, rebuild or restart occurred on the demo.
- Independently verified facts: Private test containers, networks and database volume were removed. The temporary integration worktree contained only five redundant console copies matching main byte-for-byte, so it and its merged temporary branch were removed safely. Other worktrees are unchanged. Evidence and public snapshots remain in the private task cache.
- Decision and impact: Complete the requested local merge, retain the user demo and document the need for a later coordinated feature deployment rather than enabling it implicitly.
- Next action: Static trace validation and concise user handoff; no push.

## Plan-variation ledger

### Variation V-001: use the execution baseline for coverage gating

- Baseline reference: Phase 2 two-parent comparison evidence and repository executable delta thresholds.
- Discovered evidence: The first private calculator unioned both parent diffs, incorrectly treating unchanged feature-only code such as Image Generate and WikiSmokeSeeder as new merge behavior. It also invented a non-endpoint per-file minimum absent from the repository's aggregate rule.
- Decision: Gate actual incoming and resolution behavior against starting feature HEAD bbfa0fe; keep Alpha-parent comparisons as context. Retain all migration executable lines in the denominator and the required 90% endpoint threshold. No tests or source were removed to improve rates.
- Scope and downstream impact: Private coverage accounting only. Corrected PHP primary delta is 91.86%; Go primary delta includes the imported worker branches and required the existing real-PG suite to exceed 80%.
- Approval: Aligns measurement with existing governance, not a requirement waiver.
- Resolution: Independently recomputed and accepted in the deterministic checkpoint.

### Variation V-002: correct private test execution rather than weaken tests

- Baseline reference: Isolated root Make verification with no test weakening and no live changes.
- Discovered evidence: Snapshot layouts initially omitted root scripts, Node Git checks needed the worktree, CGO required its compiler, and generated executable stubs needed a narrowly scoped executable test tmpfs. Container tooling needed a private empty dotenv mountpoint. Podman Bun installation stalled; a Docker/cache-compatible frozen install succeeded.
- Decision: Fix only private harness paths, tool prerequisites and generated fixtures, retaining noexec on ordinary PHP /tmp and isolating executable test space. Retain prior logs and immutable public snapshots. No user container privileges or runtime changed.
- Scope and downstream impact: Private verification artifacts only; final project tests were repeated by the leader.
- Approval: Compatible verification adaptation under the existing testing contract.
- Resolution: Green final deterministic checks; pending disposable-resource cleanup at closure.

### Variation V-003: live source bind compatibility is conditional, not a deployment

- Baseline reference: No automatic demo deployment or schema apply.
- Discovered evidence: The actual merged basic management routes do not query new columns; wiki and attachment APIs are disabled in the running demo, Go internal message preparation is unconfigured and plain test-chat sends have no idempotency header. The new cleanup scheduler command would query new columns unconditionally, but this demo has no scheduler service.
- Decision: Keep all new migrations unapplied and do not start the scheduler or enable new subsystems. Final Git checkout will update bind-mounted PHP source, while Go/UI images and runtime configuration remain frozen. Basic read-only smoke is required afterward.
- Scope and downstream impact: No runtime/schema action inferred from the merge. New native-file/wiki features require a later coordinated deployment.
- Approval: User authorized Git merge only; no additional deployment scope accepted.
- Resolution: Source analysis complete; final live smoke awaits the approved checkout.

## Closure evidence

### Final outcome

Local merge complete: 9f513542b04194a3f8f9a351325d0d1d3ed59bfa on feature/user-company-projects, with the intended feature and alpha parents and exact reviewed tree. Existing local and untracked work preserved. No push or demo schema/deployment action. Temporary test resources and integration worktree removed; original eight demo services healthy.

### Quality and security evidence

Quality-gate-b PASS and security-review-specialist-b PASS, strict read-only and response-only, on manifest 8bd1f9ab58f215ab5e839284febecff8d3a0ac17742bfb0c4d15166d765ff681 and tree 360394a93ddfd3fb84462d3bb67ec23c9c712390. Deterministic results: PHP 3657 passed/13 existing conditional skips, 18472 assertions, primary executable delta 91.86% and five affected endpoint files 100%; final test-import focused rerun 14 passed and Pint 1022 files PASS. Go full race/vet/build plus isolated PostgreSQL wiki suite passed, primary changed-block statements 95.93%. Console 1123 unit/85 browser, Python 270 with new helper 94.36% coverage, debug/scenario and Make checks passed. Exact limitations and failed-check corrections remain in the checkpoints above.

### Operation record

[Merge operation and final evidence](../operations/2026-10-25-merge-alpha-into-user-company-projects.md).
