---
document_type: mycelium-plan
plan_id: 2026-11-03-wiki-actor-ci-repair
status: completed
created_at: 2026-11-03
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-03
last_updated_at: 2026-11-03
---

# Repair wiki actor integration in PR CI

## Current execution snapshot

- **Status:** Completed; published source integration and all four CI workflows pass.
- **Baseline identity:** `2026-11-03-wiki-actor-ci-repair`, version 1.
- **Execution baseline:** Published topic `12324e1`; alpha `f1a34ae`; clean predicted merge tree `042b0c264de8670321d7160bd29b55ae82a41547`.
- **Active phase:** Closed.
- **Last verified checkpoint:** Published `7c82d0bed8b3fb1cd05b4af0b9964367c3adc899`, alpha is an ancestor, PR 53 mergeable and all four current-source CI workflows completed successfully.
- **Last successful checks:** Independent local race/vet/lint and focused suites; remote execution-plane, control-plane, console and release-automation CI all PASS.
- **Open blockers:** None.
- **Required approvals and gates:** User authorized CI correction, topic publication and rechecks. Root Make local tests, coverage, independent quality, proportionate integration security, remote CI. No deployment or data changes.
- **Next action:** Publish this documentation-only closure, then verify its checks before the final user report. No code or deployment work remains.

## Planner baseline

### Problem statement

[Execution-plane CI](https://github.com/digitalygo/envai-teams/actions/runs/41650967246) fails both tests and lint because new alpha tests reference `wiki.Actor.UserID`. The topic replaced that identity with project and API-key provenance. Five alpha commits are missing from the topic; adding divergent copies of new tests without recording their ancestry would create add/add conflicts.

### Research and evidence

`internal/wiki/domain.go` defines and propagates project/key scope. [Tenancy directive](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md) rejects legacy user-owner fallbacks; [accountability expectation](../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md) requires project isolation and key attribution. The [prior alpha integration operation](../operations/2026-10-25-merge-alpha-into-user-company-projects.md) is the appropriate history to extend.

### Hypotheses, decisions, and rationale

Use a normal merge, not a rebase or force push. Preserve all five upstream commits and the existing feature implementation. A single writer updates four actor constructors with project and key IDs in two tests; no race is justified for this mechanical repair. The integration has a wider inherited delta, so verify full Go race tests and lint, including imported wiki/decision projection paths. Do not restore `UserID`, delete tests, suppress lint or weaken assertions. Do not deploy, enable conversions, touch credentials or run paid providers. Local artifacts remain excluded.

### Planned phases

#### Phase 1: integrate and verify

- **Objective:** Restore compilation with the current ownership model.
- **Planner predictions:** Clean alpha merge introduces 29 inherited paths; only manual source edits are four fixtures in `summary_projection_test.go` and `wiki_model_context_test.go`.
- **Proposed steps:** Preserve baseline, merge without final commit, apply delegated fixture edits, inspect against the predicted merge tree, run root Make hermetic Go tests and lint, verify imported dependency/CI checks.
- **Predicted verification:** Full `go test -race ./...`, vet, golangci-lint, focused projection tests and production-delta coverage; no provider credentials forwarded. All original assertions remain.
- **Completion criterion:** Independent checks pass and review accepts the exact integrated source. Test-only constructor correction has no new production lines; imported production coverage is reported separately.

#### Phase 2: publish and close

- **Objective:** Update the existing PR and wait for every remote check.
- **Planner predictions:** One integration commit on the already approved topic; no default-branch publication.
- **Proposed steps:** Extend prior operation, commit only reviewed merge plus fixture correction/traces, refetch, push normally, inspect CI; correct only authorized failures with new checks and gates if needed.
- **Predicted verification:** Remote SHA equals local HEAD, alpha is an ancestor, all current-commit workflows finish successfully, unrelated artifacts remain intact and temporary resources are removed.
- **Completion criterion:** All required CI passes, or an explicit blocker is reported without claiming success.

## Execution ledger

### Ledger rules

Only the orchestrator updates this ledger. Traces stay outside executable review packages. Preserve failed evidence and append corrections; never rewrite this baseline.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-03: baseline verified

- **Orchestrator finding:** Confirmed the mismatch in CI logs and read both upstream tests and current actor definition. Git predicts a conflict-free merge. No tracked or staged changes exist; only previously excluded telemetry and a generated binary remain.
- **Decision:** Integrate the PR target and repair fixtures without changing production tenancy. Current topic confirmation and commit/push authorization continue from the user's explicit CI-fix approval.
- **Next action:** Perform the clean merge and delegate the correction.

#### Checkpoint 2026-11-03: integration verified

- **Subagent claim:** The four fixture updates restore compilation. Full lint exposes one additional tracked test style issue and four findings in an ignored local reproducer.
- **Orchestrator finding:** Compared the clean merge index with the predicted tree, then verified the manual diff contains only four project/key actor constructors and one behavior-equivalent tagged switch. All upstream assertions and all production bytes from the automatic merge remain unchanged. Ignored reproducer files are preserved, not edited or lint-suppressed.
- **Independently verified facts:** Parent ran root Make over an exact 511-file Git-tracked snapshot with current working bytes and byte-identical repository module inputs. Full Go race/coverage, vet and golangci-lint 2.13.2 pass, with zero lint findings. Focused projection tests pass; inherited helper checks report 275 Python, 170 debug UI and 23 scenario tests. Shell syntax and both staged/unstaged diff checks pass.
- **Coverage:** Four fixture edits and the equivalent test switch add no production executable lines. Imported production changed-block statements are covered 285/303 (94.06%) against `12324e1`, independently computed from the Go coverprofile. This is an intersecting-block statement measure, not literal test-line or whole-project coverage.
- **Gates:** Quality-gate-b PASS and security-review-specialist-a focused integration PASS. Frozen 25-path package `/home/lorenzo/.cache/envai-wiki-actor-ci-20261103/review-package.json`, SHA `eaa50fecbf40c3ca173534ae46bbd4811cca8ed1bc8ec097f2c3b2fb9c8afb27`.
- **Impact:** No PHP, schema, credentials, provider calls or live demo lifecycle changes. One-off test containers are already removed; passive private evidence remains.
- **Next action:** Publish the integration and inspect remote CI.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-03: source published and CI green

- **Independently verified facts:** Merge commit `7c82d0bed8b3fb1cd05b4af0b9964367c3adc899` has parents `12324e1` and `f1a34ae`. Normal push updated only `feature/user-company-projects`; PR 53 remains open and draft, is mergeable, and reports that exact head.
- **Remote verification:** [Execution plane CI](https://github.com/digitalygo/envai-teams/actions/runs/41679863971), [control plane CI](https://github.com/digitalygo/envai-teams/actions/runs/41679864277), [console CI](https://github.com/digitalygo/envai-teams/actions/runs/41679864220) and [release automation CI](https://github.com/digitalygo/envai-teams/actions/runs/41679864098) all completed successfully. Go test and golangci-lint pass; console includes browser tests and production image build.
- **Cleanup:** All one-off containers are removed. Task-owned compiler/dependency/lint/Python caches were removed; passive source/hash/evidence records and public reusable tooling images remain. No global prune or unrelated resource deletion.
- **Impact:** No demo deployment or data change. Existing telemetry, generated binary and ignored local reproducers are preserved. Only this closure documentation remains to publish.
- **Decision:** The requested source repair and CI loop are complete; documentation-only publication cannot change reviewed source behavior and will still be checked remotely.

## Plan-variation ledger

### Variation V-001: subsequent lint failure and tracked-source verification

- **Baseline reference:** Two manually edited test files predicted in phase 1.
- **Evidence:** After restoring compilation, golangci-lint reported QF1002 in `provider_billing_test.go:490`, previously masked by the compiler error. It also inspected four issues in an ignored local reproducer that is absent from GitHub checkouts.
- **Decision:** Convert only the flagged test dispatch to an equivalent tagged switch. Verify an exact Git-tracked snapshot instead of including private ignored reproducers. Preserve all assertions, source behavior and ignored files.
- **Approval:** Within the user's approved CI fix and recheck loop; no product behavior or requirements changed.
- **Resolution:** Parent full race/vet/lint and focused checks pass; quality/security accept the combined delta.

## Closure evidence

### Final outcome

The PR's merged tree compiles with project/key wiki actors and passes every remote workflow. Four constructors and one equivalent test dispatch were corrected without weakening assertions or restoring legacy user ownership. The five upstream alpha commits are integrated without rewriting history. No provider activation or demo rollout was performed.

### Quality and security evidence

Local quality and focused security PASS on frozen package `eaa50fecbf40c3ca173534ae46bbd4811cca8ed1bc8ec097f2c3b2fb9c8afb27`. Independent root Make results and imported-production coverage 94.06% are recorded in phase 1; all four source-commit remote CI workflows pass. This closure is Markdown-only, with executable tests and coverage N/A; static structure, links and whitespace checks apply.

### Operation record

Updated [the existing alpha integration operation](../operations/2026-10-25-merge-alpha-into-user-company-projects.md) with the correction, verification, publication and cleanup outcomes.
