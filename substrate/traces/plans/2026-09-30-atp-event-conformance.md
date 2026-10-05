---
document_type: mycelium-plan
plan_id: 2026-09-30-atp-event-conformance
status: blocked
created_at: 2026-09-30
planner: solution-architect
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-09-30
last_updated_at: 2026-10-05
---

# ATP event conformance

## Current execution snapshot

- **Status:** Corrective implementation committed, pushed and verified in CI; merge blocked only on CODEOWNER approval.
- **Baseline identity:** `2026-09-30-atp-event-conformance`, version 1, architect proposal accepted on 2026-09-30.
- **Execution baseline:** Original implementation on `alpha` at `d952587a497542920ae39e8fa3fc0af60b183a19`; corrective slice on `fix/atp-event-conformance` at `fa805a033a505cadd81176e997569c6d64bbab06`. Pre-existing `.ai-telemetry/` remains excluded.
- **Active phase:** Post-closure correction of three test-only lint findings in PR #38, then merge into `alpha` without bypassing protections.
- **Last verified checkpoint:** Corrective commit `877327c` is synchronized with its upstream and all six PR checks passed. PR #38 remains `BLOCKED` with `REVIEW_REQUIRED` and no reviews.
- **Last successful checks:** `make test-go` passed all 25 packages; pinned lint reported zero issues; formatting and diff checks passed; delegated quality judgment PASS. Remote Go race tests, lint, Laravel, Pint, release automation and edge integration all passed on `877327c`.
- **Open blockers:** `alpha` requires one approving CODEOWNER review; PR #38 requests `lucanori`. Automatic merging is disabled. The remote `alpha` tip remains `d952587`.
- **Required approvals and gates:** User authorized correction, push and merge, and confirmed the current topic branch. Local deterministic and judgment gates passed. No application security review is triggered by the test-only slice; protected-branch approval remains mandatory.
- **Next action:** Obtain the requested CODEOWNER approval and merge PR #38 into `alpha` through the protected workflow. This follow-up handoff changes documentation only.

## Planner baseline

### Problem statement

The user approved existing-event conformance: real serialized event schema tests, truthful capabilities, coherent agent lifecycle and accurate debug UI states. The current schema declares 28 types and the gateway emits 17, but terminal/tool usage, compaction payloads and lifecycle are inconsistent. The debug UI hides failure states and double counts usage.

### Research and evidence

- [ATP contract](../../../docs/agent-team-protocol.md) and [event schema](../../../packages/contracts/events.json) define wire version 2, strict known payloads, unknown-type forward compatibility and three terminal turn events.
- [SDK foundation](../../../docs/envai-api-sdk-foundation.md) records usage, capabilities and replay limitations.
- Relevant directives are under `apps/control-plane/substrate/directives/streaming/` and `orchestration/`; expectations are under `apps/control-plane/substrate/expectations/orchestration/`. Older run naming is superseded by the current chat model and root `AGENTS.md`.
- [Workspace baseline](../status/2026-09-30-atp-event-conformance-workspace-state.md) separates pre-existing telemetry from this task. `debug-ui/` is tracked.
- Architect analysis identified bounded finalization and graceful shutdown as necessary to prevent started agents and late callbacks from violating the lifecycle.
- The canonical Go development container does not currently mount contracts. Tests need a read-only mount rather than schema copies or skipped validation.
- [Validator package](https://pkg.go.dev/github.com/santhosh-tekuri/jsonschema/v6) independently reports `v6.0.3` as latest stable, published 2026-06-28. Use it only from tests with format assertions and compile `events.json#/$defs/Event`, not the unconstrained schema root.

### Hypotheses, decisions, and rationale

- Keep all 28 declared types. Advertise the 17 types emitted by the gateway; do not implement plan, reasoning, tool delta, artifacts, escalation, approval or `agent.failed` producers.
- Every accepted turn has one start and one terminal. Every emitted agent start has exactly one `agent.done`; successful agents emit final text first. Child terminals precede root done and the turn terminal is last.
- Root identity is fresh per turn. Original turn identity fences callbacks, aggregation and context mutations after finalization.
- A shared five-second cancellation grace bounds logical finalization even for uncooperative dependencies. Freeze only observed usage, then reject late mutation; do not claim eventual charges or arbitrary goroutine termination are known.
- Root `agent.done` reports direct root consumption; child done reports child consumption; turn usage aggregates once. Chat duration sums terminal turn wall times, excluding idle time. Preserve session-powered Sprite billing and existing tariffs.
- Extend strict compaction schemas with explicit optional typed telemetry fields, preserving useful current payloads. Do not make known payloads permissive.
- Remove semantic `steer` feature advertising while retaining recording-only endpoint/event and validating target identifier syntax. No LLM delivery is added.
- UI displays agent outcome and client-tool errors, closes stranded pending states, separates turn from reported chat totals, recognizes compaction attempts/checkpoints and makes terminal SSE authoritative over delayed HTTP acknowledgement.
- One backend member is sufficient: identified root causes and a validated approach make a race unnecessary. UI works independently with no new framework or npm dependencies.

### Planned phases

#### Phase 1: backend conformance and lifecycle

- **Objective:** All emitted wire events conform and each turn/agent closes coherently under success, error, cancellation and shutdown.
- **Planner predictions:** Changes in Go orchestrator/chat/gateway and gateway main, new focused tests/helpers, Go manifests, event/OpenAPI contracts and a read-only contracts mount. No database or authorization changes.
- **Proposed steps:**
  1. Add real chat replay/SSE schema tests, strict negative specimens and lifecycle assertions.
  2. Repair usage, lifecycle bookkeeping, immutable ownership and bounded finalization, preserving billing and delegation semantics.
  3. Align advertised capabilities and target syntax validation with emitted behavior.
- **Predicted verification:** `make test-go ARGS="-race -count=1"`; Go build, vet and formatting checks; changed-executable-line coverage at least 80%; focused concurrency/schema/capability tests; delegated quality and security review.
- **Completion criterion:** Actual wire scenario union covers advertised types; every start closes once; no stale callback can mutate a finished/new turn; strict schema and negative cases pass; deterministic, quality and security gates pass.

#### Phase 2: debug UI state correctness

- **Objective:** Display real statuses, correct totals and semantic compaction without implying unimplemented steering.
- **Planner predictions:** Focused changes in `debug-ui/index.html`, dependency-free Node tests/harness and minimal server support only if justified. No CSS redesign or framework migration.
- **Proposed steps:**
  1. Test actual inline event logic with Node built-ins and a minimal DOM adapter.
  2. Correct statuses, usage, pending cleanup, identity reset and terminal/acknowledgement ordering.
  3. Verify browser behavior with deterministic local fake events.
- **Predicted verification:** Node tests and V8 changed-line coverage at least 80%; script syntax checks; Browser Use smoke; quality judgment.
- **Completion criterion:** All mapped UI behavior tests and browser assertions pass; no double counting or falsely successful failed/cancelled states remain.

#### Phase 3: documentation and closure

- **Objective:** Directly affected docs match verified behavior and retained limitations.
- **Planner predictions:** Focused updates to ATP/SDK foundation/contracts examples and debug UI README; extend the existing chat execution operation record.
- **Proposed steps:**
  1. Delegate doc updates after code behavior is inspected.
  2. Independently rerun checks on the full final executable delta and close review findings without weakening tests.
  3. Record coverage, gate outcomes and limitations; remove only ephemeral resources created by this task.
- **Predicted verification:** Diff scope and Markdown checks; final deterministic/quality/security evidence. Documentation coverage is N/A.
- **Completion criterion:** No open blocking findings; plan and operation summarize verified outcomes without claiming live production/provider validation.

## Execution ledger

### Ledger rules

Only the orchestrator updates this ledger. Preserve the planner baseline. Distinguish predictions, claims, findings and independently verified facts. Record material decisions, verification, gates and blockers rather than raw tool activity.

### Phase 1 execution checkpoints

#### Checkpoint 2026-09-30: baseline validation

- **Event:** Task scope and baseline validated before implementation.
- **Planner prediction:** Existing-event conformance with bounded lifecycle and UI corrections, no new ATP feature implementations.
- **Subagent claims:** Locators/analyzers confirmed defects; solution architect proposed explicit lifecycle/usage semantics and test-only validator.
- **Orchestrator finding:** Root causes verified directly in schema, emitters, chat enrichment, capabilities, UI and shutdown entrypoint. Root/default branch is `alpha`; synchronization succeeded.
- **Independently verified facts:** `chezmoi update --force` and `git pull --ff-only` succeeded; baseline Go suite passed all packages; pkg.go.dev confirms validator `v6.0.3` latest stable. Status snapshot records pre-existing telemetry.
- **Decision and impact:** Adopt architect approach. Shutdown and recording-only capability distinction were surfaced to the user as part of approved priority 1. No cross-repository changes.
- **Next action:** Backend and UI implementation with disjoint file ownership.

#### Checkpoint 2026-09-30: backend correction and independent verification

- **Event:** Phase 1 completed after implementation, challenge review, correction and independent gates.
- **Planner prediction:** A bounded coordinator, immutable turn identity, complete usage, truthful capabilities and actual wire conformance.
- **Subagent claims:** Backend implementation plus deterministic barrier tests for admission, broker publication, resolver snapshots, cancellation intent, sealing, start-once fallback and frozen metadata persistence.
- **Orchestrator finding:** The initial coordinator was rejected after architect challenge identified seven interleaving defects. Follow-up fixes were inspected directly. A further scheduler-publication race and loss of observed provider usage inside cancellation grace were corrected before the frozen review.
- **Independently verified facts:** `make test` passed Go, Laravel and UI suites; native `go test -race -count=1 ./...`, vet, build and formatting passed. Actual replay/SSE specimens validate against the shared schema in the canonical container. Final Go changed-block coverage is 708/743, 95.29%, including new production files. Production dependency inspection excludes the schema validator.
- **Decision and impact:** Preserve the approved semantics, including observed usage before closure and a sealed result afterward. No new event types, database changes, permissions or provider integrations were introduced.
- **Next action:** Close UI and documentation phases with their independent evidence.

### Phase 2 execution checkpoints

#### Checkpoint 2026-09-30: UI state and coverage verified

- **Event:** Phase 2 completed.
- **Planner prediction:** Accurate agent/tool outcomes, authoritative stream terminals, no usage double counting, semantic compaction and recording-only steer copy.
- **Subagent claims:** Actual-inline-script Node harness, 80 behavior tests, coverage helper and CLI validation tests.
- **Orchestrator finding:** Removed a speculative HTTP acknowledgement-output branch because only the SSE tool result is authoritative. Corrected the coverage reporter so unmapped executable lines count as uncovered and fail the check.
- **Independently verified facts:** `make test-debug-ui` and raw V8 coverage passed 80/80 tests, no skips. Changed inline coverage 399/399; new harness 171/171; coverage reporter 240/240, all 100%. Browser Use verified failed child and error tool styling, plaintext hostile payloads, compaction, root completion, deduplication and separate turn/chat totals.
- **Decision and impact:** Keep the existing page and native DOM rendering, with no framework or npm dependencies. Replay deduplication remains narrow and does not claim recovery guarantees.
- **Next action:** Documentation alignment and resource cleanup.

### Phase 3 execution checkpoints

#### Checkpoint 2026-09-30T15:20:34+02:00: documentation and cleanup verified

- **Event:** Phase 3 completed and task closed.
- **Planner prediction:** Focused contract/SDK/debug UI docs and an update to the existing chat operation record.
- **Subagent claims:** Documentation matches current lifecycle, usage and capabilities while preserving deferred limitations; corrected illustrative identifiers and browser smoke payloads.
- **Orchestrator finding:** Direct document inspection found pre-existing invalid identifiers in every full SSE example; the documentation writer corrected them without changing executable files. The frozen review package differs afterward only in `packages/contracts/EXAMPLES.md` and `debug-ui/README.md`.
- **Independently verified facts:** All 25 SSE examples pass system Python Draft 2020-12 validation with format assertions. The writer also validated the envelope example and 14-event README smoke. Basic Markdown and diff checks passed. The local smoke server, disposable browser tabs, generated in-repository coverage artifacts and the two task-created gateway development cache volumes were removed; existing user services were not stopped.
- **Decision and impact:** Documentation-only corrections require no new executable gate. Preserve the passing frozen code review and retain raw coverage/review evidence under `/tmp` for inspection. No commit, push or deployment was performed.
- **Next action:** User review.

### Post-closure CI checkpoints

#### Checkpoint 2026-10-05: authorized corrective baseline

- **Event:** Resume the completed local implementation for CI correction and publication.
- **Planner prediction:** Phase 3 requires no open blocking findings and independent checks without weakening tests.
- **Subagent claims:** Locators identified the three test-only findings and existing deferred cleanup patterns.
- **Orchestrator finding:** The original implementation and research reports were committed and pushed in `2a11d67`, `3045f70` and `fa805a0`; PR #38 targets `alpha`. Only local telemetry is untracked at the corrective baseline.
- **Independently verified facts:** `git pull --ff-only` reports up to date. CI annotations identify QF1001 at `internal/atp/lifecycle_test.go:199` and unchecked `Close` calls at `schema_test.go:50` and `scenario_test.go:425`. All other PR checks completed successfully. The user confirmed working on the topic branch before merging into the default branch.
- **Decision and impact:** Classify the correction as low-complexity, test-only and semantic-preserving. Delegate one backend member; preserve every assertion and fixture, do not introduce lint suppressions, and exclude telemetry. Application security review is not triggered by this slice.
- **Next action:** Correct and independently verify the three findings, then obtain the quality judgment and retry CI.

#### Checkpoint 2026-10-05: corrections verified and merge prerequisite identified

- **Event:** Corrective implementation and local gates completed; protected-branch integration remains blocked.
- **Planner prediction:** Preserve assertions and contracts while resolving every blocking verification finding.
- **Subagent claims:** The backend member changed exactly three test lines: an equivalent integer comparison and explicit discarded errors in two deferred cleanup functions.
- **Orchestrator finding:** Direct file and diff inspection confirms no assertion, fixture, skip, production code, comment or lint configuration changed. Test cleanup semantics remain unchanged.
- **Independently verified facts:** `make test-go` passed all 25 packages. Pinned `golangci-lint v2.13.2` in a read-only rootless Podman container reported `0 issues`; `gofmt -l` and `git diff --check` were clean. Delegated `quality-gate-a` returned PASS. No temporary Go containers, development cache volumes or task-only lint image remain.
- **Decision and impact:** Production delta coverage is N/A because only test sources changed; the mapped ordering, schema and SSE tests executed successfully. No application security surface changed, so no new security review is required. Branch rules require one CODEOWNER approval, PR review decision is `REVIEW_REQUIRED`, and automatic merge is disabled. Do not bypass these rules.
- **Next action:** Push the corrective commit, observe all CI results, then merge only after the required review.

#### Checkpoint 2026-10-05: corrective publication verified, review handoff

- **Event:** Corrective commit `877327c` published; remote CI passed; merge remains blocked on review.
- **Planner prediction:** No blocking verification finding may be ignored or hidden during publication.
- **Subagent claims:** None; the original corrective diff remains unchanged after its passing judgment.
- **Orchestrator finding:** All three lint findings are resolved. GitHub's review requirement is independent of the passing tests and cannot be satisfied by local user consent or by bypassing protections.
- **Independently verified facts:** All six checks passed on `877327c` across execution-plane run `37312641684`, control-plane run `37312641715` and release-automation run `37312641690`. `HEAD...@{upstream}` is `0 0`; only telemetry is untracked. PR #38 is open, `BLOCKED`, `REVIEW_REQUIRED`, with no reviews and `lucanori` requested. Remote `alpha` remains at `d952587`.
- **Decision and impact:** Handoff to the required CODEOWNER reviewer. Preserve the verified executable slice and all branch protections. This ledger update is documentation-only and does not require a new executable gate.
- **Next action:** Merge only after the required approval; otherwise report the exact review blocker.

## Plan-variation ledger

### Variation V-001: correct illustrative contract specimens

- **Baseline reference:** Phase 3 predicted prose and examples alignment.
- **Discovered evidence:** Independent JSON Schema validation rejected all 25 existing SSE examples because of malformed identifiers; README smoke also omitted required start fields and included forbidden tool-complete fields.
- **Decision:** Correct examples and smoke payloads in the two documentation files, and explicitly label incomplete sequences as excerpts.
- **Scope and downstream impact:** Documentation only; executable files, schema and verification scripts remain byte-identical to the passing review package.
- **Approval:** Within the approved conformance/documentation objective; no intended behavior or requirement change.
- **Resolution:** Phase 3 closure checkpoint.

## Closure evidence

### Final outcome

Priority 1 completed with local, uncommitted changes. All 28 declared types remain; capabilities advertises the 17 emitted types. Deferred features, durable replay, hydration guarantees and actual steer delivery remain unimplemented.

Follow-up on 2026-10-05: the original delta and research reports were committed and published in PR #38. The three CI lint corrections passed independent local tests, pinned lint and quality judgment without changing production behavior. The original closure above remains historical evidence; remote CI subsequently passed on corrective commit `877327c`, while protected-branch integration remains blocked solely on an approving CODEOWNER review.

### Quality and security evidence

- Frozen package: `/tmp/atp-priority1-review-r1`, 54 files, manifest SHA-256 `7f0cbfa0ddd8324ac9fc2b91ba357973f25dac3b0efc5092e2f1cced606337bf`.
- Hybrid deterministic pass: full `make test` succeeded; Go 25 packages, Laravel 2476 passed with 8388 assertions and 13 pre-existing conditional skips, UI 80 passed with no skips. Native Go race/vet/build/format checks passed. The development container uses Go 1.26.6; native race verification uses Go 1.27.1 because the development image lacks a C compiler.
- Coverage: Go 95.29% on conservative statement blocks intersecting changed production lines; UI and new verification helpers 100%. Test-only sources are not the executable coverage denominator. Documentation, schema and the read-only development mount are non-executable coverage N/A, with syntax/contract/runtime integration checks instead.
- Delegated `quality-gate`: PASS after package and worktree integrity verification. Advisory: heartbeat is added by construction in the union-set test rather than observed there. The pre-existing chat heartbeat test covers wire emission, and a schema fixture covers its shape; the observed-union assertion is exhaustive for the other 16 types.
- Delegated `security-review-specialist`: PASS, focused read-only implementation-delta review. No blocking finding. Existing ULID entropy-failure fallback and cancellation-ignoring dependencies remain limitations, not guarantees solved by this work.
- Raw independent artifacts: `/tmp/atp-priority1-orchestrator-go-final.cover`, `/tmp/atp-priority1-go-delta-coverage.json`, `/tmp/atp-priority1-ui-final-coverage/` and `/tmp/atp-priority1-ui-final-coverage.md`.
- Post-gate delta: two documentation-only specimen corrections and one blank-line Markdown adjustment in the ATP document, independently confirmed with no executable drift. No new quality/security gate is applicable.

### Operation record

Outcome appended to [chat execution model operation](../operations/2026-08-24-chat-execution-model.md), preserving its original history and linking to this plan.
