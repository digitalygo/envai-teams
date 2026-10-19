---
document_type: mycelium-plan
plan_id: 2026-10-19-inbox-direct-indexing-and-summaries
status: in-progress
created_at: 2026-10-19
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-19
last_updated_at: 2026-10-19
---

# Inbox direct indexing and dedicated summaries

## Current execution snapshot

- Status: In progress.
- Baseline identity: `2026-10-19-inbox-direct-indexing-and-summaries`, version 1.
- Execution baseline: `2e388c28db9a2b5ffb87395459e6571cebac833b`, synchronized with resolved default branch `alpha`; preserve the five pre-existing documentation/trace files recorded in the workspace snapshot.
- Active phase: Phase 1, implementation and isolated verification preparation.
- Last verified checkpoint: Baseline and model confirmation.
- Last successful checks: Chezmoi update, branch/default equality, origin synchronization, direct source inspection.
- Open blockers: None.
- Required approvals and gates: User approved no inbox batching, code-only existing-category indexing, managed team only for new categories, and `scaledown/summarize`; require independent delta tests with 80% or greater executable-line coverage, delegated quality judgment and focused security PASS. No commit, push, paid inference, deployment or production migration is authorized.
- Next action: Delegate the single-writer application slice and an independently owned local verification harness.

## Planner baseline

### Problem statement

The inbox currently classifies every pending source, executes managed teams even for already selected categories, and repeatedly reclassifies the remaining sources after category creation. The replacement processes one source at its turn against the current catalog, generates a short catalog description through a dedicated model, and performs ordinary indexing in code. Generative category creation remains a supervisor/subagent task.

### Research and evidence

- Four-domain locator research found no wiki-specific DRC or EXP. Applicable constraints are workspace isolation, PHP-owned incremental migrations, HTTP fake-filesystem access, metadata-only usage/spool records, and no replay of uncertain paid calls in the control-plane auth and infrastructure directives.
- Independently read `worker.go`, `queue.go`, `classifier.go`, `domain.go`, `tools.go`, `managed_run.go`, OpenRouter provider code, PHP dispatch, actor, catalog and lifecycle services.
- `Classification` selects a category but supplies no catalog-entry description. Catalog writes require a nonempty description.
- Existing `upsert_raw_reference` and `confirm_inbox_file` provide the deterministic path, including idempotent RAW confirmation and committed webhook transitions.
- The shared Chat provider already supports non-streaming messages without tools, exact-cost metering and durable invocation intent. A summary adapter belongs outside `wiki` to avoid an import cycle.
- The [Summarize model page](https://openrouter.ai/scaledown/summarize) documents `scaledown/summarize`, plain-text output, system-prompt instructions, no tools or `response_format`, a 1,000,000-token context and up to 4,000 output tokens. No live inference is part of this task.
- The user corrected the initially supplied Extract model to Summarize. The ordinary 36-provider routing policy currently excludes ScaleDown; authorize the selected provider only for the dedicated summary path, without widening ordinary chat or Decisions routing.
- A locator/pattern report incorrectly claimed `wiki_operation_files.metadata` exists. Independent model and migration inspection, followed by analyst verification, rejected that claim. Existing fields cannot safely represent a separate durable summary state.
- Reuse the isolated Podman harness design under ignored `tmp/single-document-decisions-verification/`, but create task-owned resources and add PHP tests/coverage. Never mount the root `.env`, customer corpus, credentials or earlier run state.

### Hypotheses, decisions, and rationale

- Preserve complete original source content in Decisions requests. The summary is a catalog description, not a replacement classifier input, RAW rewrite, or truncation workaround.
- Remove the initial whole-pending classification pass and residual sweeps. Each source is classified and processed before the next source is evaluated; empty catalogs retain the deterministic no-Decisions shortcut.
- Persist a separate bounded summary state on the per-operation file through an additive Laravel migration, preferably one nullable structured column with explicit application validation. PHP owns summary state transitions under existing actor/lease/workspace/source guards.
- Begin summary inference durably and grant invocation permission to exactly one owner. Repeated begin, lost acknowledgement, expired claims and uncertain results never authorize an automatic repeat. Ready descriptions survive process recovery.
- Bind summary state to operation/file identity, model, prompt version and immutable source checksum. Keep summary text out of invocation metadata, trace and Redis accounting spool.
- Use the stored ready description as the authoritative RAW-entry description. A model/tool argument must not replace it. Keep new-category creation and first RAW association atomic; verify actual confirmation rather than the subagent's success text.
- Existing-category files must not invoke the managed runner. New-category files retain serialized foreground delegation and existing managed retry controls.
- Inbox execution no longer uses batch sizing. Preserve old persisted fields and wire compatibility where removing them would require a destructive or unrelated contract change; new inbox metadata may represent singleton work. Outbox scheduling and category-query metadata batching are not this task.
- Use one backend application writer because the coherent slice includes an incremental schema change and coupled durable-state/API changes. Do not race schema or run competing writers. A separate specialist may prepare only the ignored verification harness concurrently.

### Planned phases

#### Phase 1: implement the pipeline and summary boundary

- Objective: A durable per-source workflow with dedicated summaries and no unnecessary managed teams or classification sweeps.
- Planner predictions: Changes to Go wiki worker/queue/service types, an orchestrator summary adapter and managed prompt/assignment, scoped OpenRouter routing, gateway configuration; PHP operation-file state/model, summary service, internal dispatch validation, catalog integration and cleanup; additive migration and focused Go/Pest tests. No new public endpoint or sibling repository change.
- Proposed steps:
  1. Implement durable summary begin/complete/failure transitions and native input validation.
  2. Add the metered no-tools Summarize adapter and scoped provider routing/configuration.
  3. Interleave full-source classification, summary preparation and direct indexing or managed category creation, preserving recovery and withdrawal precedence.
  4. Add regression and failure-path tests, keeping unrelated behavior intact.
- Predicted verification: Go mocked/race and PostgreSQL worker tests; Pest summary/dispatch/lifecycle/operation tests; configuration and provider-policy tests. Verify ordering and call counts with at least 25 sources, no runner calls for assigned categories, and no duplicate paid invocation on recovery.
- Completion criterion: Actual source inspection plus independent passing deterministic tests and sufficient changed-line coverage; no collateral edits.

#### Phase 2: independent verification and gates

- Objective: Validate behavior, isolation, state recovery and coverage in disposable local resources.
- Planner predictions: New ignored harness under `tmp/inbox-summary-verification/` using root Makefile extension targets, internal-only network, synthetic credentials, fresh PostgreSQL testing database, PHP-owned migrations, no shared database or provider credentials.
- Proposed steps:
  1. Independently build and run the prepared harness; verify source fingerprints.
  2. Execute relevant Go and PHP tests, formatting/static checks, and changed-line coverage.
  3. Freeze an explicit code/config/test manifest excluding pre-existing changes and traces; delegate quality judgment and focused response-only security review.
  4. Delegate any bounded correction, then repeat affected checks and both gates.
- Predicted verification: Root Makefile-based Go race/vet, real PostgreSQL wiki tests, focused Pest tests with coverage, schema checks and `git diff --check`. Do not count skipped opt-in tests as successful database coverage.
- Completion criterion: Deterministic checks pass, executable delta coverage is at least 80%, quality PASS, security PASS, and owned ephemeral resources are stopped/removed.

#### Phase 3: documentation and closure

- Objective: Describe the actual per-file workflow, summary model/configuration, compatibility boundaries and deployment prerequisites.
- Planner predictions: Focused updates to wiki documentation and extension of the existing single-document Decisions operation record; preserve earlier guide additions and unrelated traces.
- Proposed steps:
  1. Delegate documentation against accepted implementation, not predicted interfaces.
  2. Independently inspect documentation, links and Markdown structure.
  3. Record verified outcomes, gate package hashes, limitations and cleanup in this ledger, then extend the existing operation record.
- Predicted verification: Static Markdown/link checks, preserved baseline-file inspection and `git diff --check`; documentation-only deltas do not rerun code gates unless they expose a code defect.
- Completion criterion: Accurate documentation and operation trace linked to this closed plan; report local verification separately from unperformed paid acceptance or deployment.

## Execution ledger

### Ledger rules

The orchestrator alone updates this ledger. Preserve the planner baseline. Append only material decisions, independently verified checkpoints, gate outcomes and deviations; subagent claims are not completion evidence.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-19: baseline and model confirmation

- Event: User resolved the last scope blocker and approved `scaledown/summarize`.
- Planner prediction: The dedicated model supplies descriptions without a managed team for ordinary existing-category insertion.
- Subagent claims: Four-domain research and two codebase analyses located reusable provider, lifecycle and checkpoint surfaces; one metadata-column claim was rejected.
- Orchestrator finding: A separate durable summary state is needed; complete original text must remain the classifier input. Existing generic Chat routing cannot reach ScaleDown without a scoped policy change.
- Independently verified facts: Source inspection, successful Chezmoi update, synchronized `HEAD`/`origin/alpha`, preserved dirty baseline, and official model documentation. No inference, application edit or deployment has occurred yet.
- Decision and impact: Begin the approved single-writer implementation with an additive checkpoint migration and focused tests; prepare the isolated verification harness independently.
- Next action: Delegate implementation and harness preparation.

### Phase 2 execution checkpoints

No execution evidence yet.

### Phase 3 execution checkpoints

No execution evidence yet.

## Plan-variation ledger

No variations recorded.

## Closure evidence

### Final outcome

Not completed.

### Quality and security evidence

No gate has run yet.

### Operation record

Extend `substrate/traces/operations/2026-10-19-single-document-decisions-classification.md` after verified completion.
