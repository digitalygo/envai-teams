---
document_type: mycelium-plan
plan_id: 2026-10-19-single-document-decisions-classification
status: completed
created_at: 2026-10-19
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-19
last_updated_at: 2026-10-19
---

# Single-document Decisions classification

## Current execution snapshot

- **Status:** Completed as a verified local patch; deterministic checks, judgment gates, final trace validation, and cleanup passed.
- **Baseline identity:** `2026-10-19-single-document-decisions-classification`, version 1.
- **Execution baseline:** Default branch `alpha`, synchronized at `109df0fd34590a0ebfa012045b6da2979d8b60de`; pre-existing changes are recorded in the ignored workspace-state snapshot.
- **Active phase:** None; all three phases are complete.
- **Last verified checkpoint:** Frozen package `bd91f120b1275c9b15193dc8cf00d920d91858511023441e833ae53402506b44` passed quality judgment; unchanged code manifest passed focused security. Owned resources and initially inactive Podman API units are cleaned up.
- **Last successful checks:** Full hermetic Go race suite, worker PostgreSQL race suite, full wiki PostgreSQL coverage suite, vet, formatting check, four-document static checks, and executable-delta coverage 22/23 changed instrumented lines (95.65%).
- **Open blockers:** None.
- **Required approvals and gates:** User-authorized local implementation is complete and required code gates passed. Publication, production operation, sibling changes, and paid requests remain unauthorized and unexecuted.
- **Next action:** Report the verified patch. Publication, production deployment and any corpus retry require separate user authorization.

## Planner baseline

### Problem statement

Enforce the user requirement that every Decisions classification or reclassification HTTP request contains exactly one complete source document and one question. Legacy operations may retain an inbox scheduling batch size of 25; that stored value must not re-enable shared multi-document provider context. Do not solve this by changing only environment defaults.

### Research and evidence

- The prior 60-PDF run accepted and converted every source, then retained six processed RAWs and deferred 54 after a classification error. A separately authorized diagnostic reconstruction reproduced HTTP 400 with `Decision input exceeds the token limit.` Safe evidence is `tmp/wiki-load-60-20261019/decisions-root-cause.json`; customer content, credentials, state files, and receiver capabilities are outside this implementation scope.
- `internal/wiki/worker.go` groups pending sources using the stored inbox batch size before one `Classify` call. `classifier.go` then places all full document contents and per-source questions in a shared request. Its byte bound is not a token bound.
- `queue.go` already exposes submission marking and successful classification checkpoint transactions. The new granularity must use those existing operations once per document, preserving lease fencing and no replay of ambiguous paid outcomes.
- Empty catalogs currently produce deterministic new-category classifications without provider calls. Category relevance queries are a separate metadata-only batching path and are not this request.
- Locator research found no classification-specific DRC or EXP. Infrastructure durability, workspace isolation, repository testing and no-comments rules remain binding.
- The synchronized baseline adds a deterministic scenario test feature. Its managed-wiki exclusion is unrelated to this delta; do not broaden the patch into that feature.

### Hypotheses, decisions, and rationale

This is medium complexity because it changes sensitive provider input and paid-call/checkpoint granularity. The required invariant and root cause are established, so a single backend writer is appropriate rather than a high-variance implementation race.

Enforce single-document cardinality at both the classifier boundary and the worker orchestration. A singular internal API or a fail-closed rejection of multi-document classification input is acceptable; successful provider calls may never serialize another source's text. Mark and checkpoint each document independently before advancing. Preserve the existing global phase-failure and recovery policy rather than introducing an unrelated recovery redesign.

Keep persisted batch-size metadata, schema, public routes, provider model/routing assignments, and category-query batching unchanged. Clarify that operation scheduling chunks do not determine provider request cardinality. This avoids a sibling Swarm edit and makes legacy operations safe without migration. Preserve zero-provider deterministic shortcuts and the full-content byte guard; a single unusually large document can still require explicit failure rather than silent truncation.

Use mocked providers and disposable local PostgreSQL with schema provisioned by Laravel. All container, build and test commands go through root Make. Prefer compatible rootless Podman. Never load production credentials or the root `.env`, run paid/live suites, issue remote-management commands, or mutate shared local databases. Remove only test resources created for this task after verification.

### Planned phases

#### Phase 1: enforce single-source provider requests

- **Objective:** Initial classification and reclassification issue one document and one question per provider request, regardless of stored scheduling batch size.
- **Planner predictions:** Changes remain in Go wiki classifier/worker and cohesive tests/callers. No schema, contract, PHP, model, or sibling-repository behavior change is needed.
- **Proposed steps:** Enforce classifier cardinality, replace grouped worker submission with per-document marking/classification/checkpointing, retain ownership/cost/fence contexts and existing failure semantics, and add focused request-isolation and recovery regressions.
- **Predicted verification:** Hermetic classifier wire tests; persisted-batch-size-25 worker tests; initial and repeated classification paths; full content and oversized single-source rejection; empty-catalog no-call shortcut; per-invocation accounting; checkpoint preservation and no unknown-outcome replay; unchanged category relevance query batches.
- **Completion criterion:** The orchestrator inspects the exact delta and all mapped mocked and PostgreSQL-backed tests pass with required changed-line coverage.

#### Phase 2: align integration documentation

- **Objective:** Explain the one-source provider boundary without changing public operation metadata or erasing prior documentation work.
- **Planner predictions:** Minimal related Markdown changes in wiki integration references and the workspace guide may be needed. Existing unrelated documentation and traces remain intact.
- **Proposed steps:** Document one complete source per classification evaluation, clarify legacy scheduling metadata, preserve independent OCR and managed-agent calls, and explain that oversized single documents are not truncated.
- **Predicted verification:** Read actual changed Markdown, preserve existing guide additions, run Markdown lint, relative-link checks and `git diff --check`.
- **Completion criterion:** Documentation agrees with verified implementation and static checks pass.

#### Phase 3: verify, review, and close

- **Objective:** A verified local patch with auditable gates and no production effects.
- **Planner predictions:** Root-Make race/unit/real-PostgreSQL tests, vet, changed-line coverage, delegated quality judgment and focused security review establish acceptance.
- **Proposed steps:** Independently run deterministic checks, freeze the reviewed delta, delegate quality and security judgment, delegate bounded corrections if necessary, remove owned disposable resources, and write a compact operation record.
- **Predicted verification:** All delta tests pass; executable delta coverage is 80% to 100%; quality returns PASS and focused security returns PASS. No provider calls, production action, commit or push occurs.
- **Completion criterion:** Required gates pass, evidence and limitations are recorded, unrelated work is preserved, and all temporary local resources are stopped and removed.

## Execution ledger

### Ledger rules

The orchestrator owns updates. Preserve the planner baseline. Subagent claims are not completion evidence until inspected and verified independently.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-19: baseline and implementation boundary verified

- **Event:** Execution starts on the synchronized default branch.
- **Planner prediction:** One-document classification can be enforced without schema or sibling changes.
- **Subagent claims:** Locators identified the batching loop, classifier construction, checkpoint primitives, legacy-size integration test, and no relevant EXP. Primary code/test analysis encountered connection errors; sequential fallback analysis confirmed the narrow approach.
- **Orchestrator finding:** Environment-only changes are insufficient. Existing mark/save operations can preserve per-source granularity while legacy scheduling metadata remains unchanged.
- **Independently verified facts:** Read the complete worker and classifier, core tests, Makefile, test guide, root governance, relevant durability/isolation directives, and safe failure artifact. Fast-forward sync reached `109df0f`; all five pre-existing file hashes remained unchanged. Podman is available, no rootless containers exist, and local Laravel vendor dependencies and root `.env` are absent.
- **Decision and impact:** Use one backend writer for known, bounded behavior. Prepare isolated verification rather than starting a shared stack. Do not modify production or replay the corpus.
- **Next action:** Delegate implementation and disposable verification setup with disjoint file ownership.

#### Checkpoint 2026-10-19T10:48:48Z: implementation independently verified

- **Event:** Phase 1 completed with independent deterministic results.
- **Planner prediction:** Enforce request cardinality at classifier and worker boundaries without changing stored scheduling metadata.
- **Subagent claims:** The backend writer changed classifier and worker, aligned the legacy 26-file expectation, and added singleton, accounting, checkpoint, and recovery tests. Its initial host-Go checks were not accepted as the required verification.
- **Orchestrator finding:** Actual source rejects multi-document classification before a provider call; the worker marks and saves one source at a time. Full content, empty-catalog zero-call behavior, and category-query batching remain unchanged.
- **Independently verified facts:** Root-Make full mock/race tests, PostgreSQL worker tests and full wiki PostgreSQL tests passed; vet and read-only formatting checks passed. All four test-snapshot code SHA-256 values matched host files. Coverage profiles union to 22/23 changed instrumented lines and 23/25 intersecting statements. No executable application file outside the intended Go wiki scope changed.
- **Decision and impact:** Accept the bounded implementation. Preserve existing global failure policy and conservative oversized-source labeling; do not widen the task into retry or tokenization redesign.
- **Next action:** Verify documentation and close the frozen review package.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-19T10:48:48Z: documentation aligned without losing pre-existing work

- **Event:** Phase 2 completed.
- **Planner prediction:** Clarify singleton classification and legacy scheduling metadata while preserving prior lifecycle and cost documentation.
- **Subagent claims:** The documentation writer updated the four integration references and preserved historical validation baselines.
- **Orchestrator finding:** Actual diffs distinguish one-source provider evaluations from snapshot batch metadata, independent OCR/managed-agent calls, and 200-entry metadata queries. Historical test claims were not rewritten.
- **Independently verified facts:** Markdown lint, 31 relative links, 18 shell syntax checks, and whitespace checks passed. Replacing only the authorized guide block with its original text reconstructs pre-task SHA-256 `c8b481ecd20ae9d1a4c4bce055cf96e157b81ed1a25f1f36585d323a914b9a60`; all other pre-existing guide changes are intact. Four unrelated pre-existing file hashes remain unchanged.
- **Decision and impact:** Accept documentation as part of the coherent code slice. No sibling source or public contract/default modification is required.
- **Next action:** Close gates, cleanup, and final trace checks.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-19T10:48:48Z: review gates passed and verification resources removed

- **Event:** Code gate and cleanup completed; final trace checks pending.
- **Planner prediction:** Deterministic checks precede delegated judgment; sensitive provider-input changes receive focused security review.
- **Subagent claims:** Quality judgment returned PASS for the frozen eight-file package. Focused security returned PASS for the exact unchanged four-code-file manifest, with existing oversized-source labeling noted as non-blocking.
- **Orchestrator finding:** Reviews apply to the independently tested code. Temporary fixture corrections addressed rootless API availability, supported mount options, and SELinux source access without weakening source isolation or changing product behavior.
- **Independently verified facts:** PostgreSQL schema was provisioned by 43 Laravel migrations in a new database. Test runtime had no external egress or actual provider credentials. Enforcing SELinux was retained, and curated source snapshots were mounted read-only and fingerprinted. The task's containers, network, five volumes, both image tags and superseded untagged test image were removed. Podman socket and service were restored to their initial inactive state. Coverage profiles remain locally for audit.
- **Decision and impact:** Advance quality cursor to frozen package `bd91f120b1275c9b15193dc8cf00d920d91858511023441e833ae53402506b44`. No publication, deployment or paid replay occurred. The 54 prior converted sources remain untouched.
- **Next action:** Validate final trace Markdown and verify no source drift before closure.

#### Checkpoint 2026-10-19: closure verified

- **Event:** Phase 3 and the local implementation task completed.
- **Planner prediction:** Final evidence and cleanup precede completion.
- **Subagent claims:** Quality and focused security verdicts are PASS; no additional implementation changes followed the reviewed package.
- **Orchestrator finding:** The local patch satisfies the singleton request invariant and preserves the intended compatibility and recovery boundaries.
- **Independently verified facts:** Final Markdown lint and trace link targets passed. The frozen eight-file package hash remains `bd91f120b1275c9b15193dc8cf00d920d91858511023441e833ae53402506b44`. All unrelated baseline file hashes remain intact, owned resource inventory is empty, and `git diff --check` passes.
- **Decision and impact:** Close the task without publication or production effects. The known single-source size and conservative failure-labeling limitations remain explicit.
- **Next action:** None within this task; provide the user the verified local result.

## Plan-variation ledger

## Closure evidence

### Final outcome

Completed as a verified local patch enforcing one document and one question per actual classification or reclassification provider evaluation. All required code and documentation checks and cleanup passed. No commit, push, release, deployment or paid corpus run occurred.

### Quality and security evidence

- Session baseline: `109df0fd34590a0ebfa012045b6da2979d8b60de`.
- Frozen code/documentation package: `bd91f120b1275c9b15193dc8cf00d920d91858511023441e833ae53402506b44`.
- Quality judgment: PASS, read-only response-only.
- Focused security judgment: PASS on the unchanged code manifest.
- Deterministic root-Make targets: `harness-test-all`, `harness-vet`, `harness-coverage`; additional full wiki PostgreSQL/race coverage and `gofmt -l` ran through `harness-exec`.
- Local profiles: `mocked.cover`, `pg.cover`, and `wiki-complete.cover` under ignored `tmp/single-document-decisions-verification/reports/`.
- Delta coverage: 22/23 changed instrumented lines (95.65%), 23/25 intersecting block statements (92%). Full wiki PostgreSQL package coverage is 85.0%.
- No relevant EXP or classification-specific DRC exists; applicable infrastructure, isolation and repository standards were checked.
- No actual provider or production verification was authorized or run.

### Operation record

[Single-document Decisions classification operation](../operations/2026-10-19-single-document-decisions-classification.md). Prior filesystem-unavailability and documentation records remain unchanged.
