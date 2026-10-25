---
document_type: mycelium-plan
plan_id: 2026-10-15-hosted-and-self-hosted-documentation
status: completed
created_at: 2026-10-15
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-15
last_updated_at: 2026-10-15
---

# Hosted and self-hosted documentation

## Current execution snapshot

- Status: Completed for public documentation and approved governance promotions A/B/C.
- Baseline identity: `2026-10-15-hosted-and-self-hosted-documentation`, version 1, established 2026-10-15.
- Execution baseline: Clean `alpha` at `6cd7921302bf9fc43957df3ec426a578950e0a00`, synchronized with `origin/alpha` by `git pull --ff-only`; the governance extension separately recorded and preserved the existing 41-path documentation delta.
- Active phase: Closed after independent governance and preservation verification.
- Last verified checkpoint: A/B/C implemented, policy strength preserved, and source-backed infrastructure constraints consolidated.
- Last successful checks: Markdown lint on 31 new/rewritten documents and traces; 517 local links at the governance checkpoint; 118 shell snippets and two PHP examples parsed without execution; the original AGENTS quality baseline preserved verbatim; 36 other public documents retained their recorded digest; two runbook bodies unchanged; directive metadata/sections/criteria validated; 32 contract/configuration/release-classification tests passed; Make dry runs and `git diff --check` passed. Earlier event-schema and API-table checks remain valid because those pages are preserved.
- Open blockers: None for the approved documentation scope. The existing production demo-data migration and other deployment prerequisites remain code/operations follow-up work, not fixes performed here.
- Required approvals and gates: Cases A, B, and C were explicitly approved and are complete. Expectations, application behavior, runtime prompts, schemas, tests, workflows, and deployment configuration remain unchanged. Executable delta coverage and automatic quality/security gates are N/A for this documentation-only delta.
- Next action: Report completion and the known out-of-scope implementation and historical-directive gaps. Changes remain local; no commit or push is included in this approved promotion task.

## Planner baseline

### Problem statement

The existing getting-started path assumes the reader installs the server. The user requested separate entry paths for Envai-hosted users and self-hosting operators, expansion of the previously proposed concepts, guides, reference, self-hosting, and contributing sections, and approval before promoting technical material into repository governance.

### Research and evidence

- The public entrypoints are currently `README.md`, `docs/index.md`, and two getting-started guides. Their baseline is recorded in the [previous operation](../operations/2026-10-15-open-source-getting-started-documentation.md).
- `AdminPanelProvider.php` configures `/admin/login`; `ManageApiKeys.php` provides owner-scoped API-key creation with one-time token display. Registration is not enabled. No hosted origin, commercial terms, or SLA is verified.
- Filament's installed `MakeUserCommand.php` implements interactive `make:filament-user`. `dev:api-key` is restricted to local/testing. The former provides account provisioning, not a hosted signup API.
- Server-side OpenRouter credentials and catalog synchronization belong to the operator path. API consumers need only the service origin, their Envai API key, and client tools such as curl and jq.
- Current API routes and schemas live in `packages/contracts/openapi.yaml`, `events.json`, `wiki.json`, and the ATP specification. ATP3 requires explicit contract negotiation; replay is bounded, and completion metadata is not a full transcript.
- Four `docs/envai-aaas-*.md` paths and several numbered sections are referenced by existing directives and `AGENTS.md`. The protocol and both OpenAPI paths also have binding references. Preserve them.
- The [recovery runbook](../../../docs/execution-usage-recovery.md) requires shared nonpersistent Redis, an explicit deployment prefix, and Laravel-owned journal migrations before gateway startup.
- The existing PostgreSQL/Redis runbook identifies `2026_08_23_000001_seed_default_team.php` as unsuitable for definitive production migration because it creates known demo credentials outside testing. The code confirms that condition. No application fix is authorized by this documentation task.

### Hypotheses, decisions, and rationale

- Use separate hosted and self-hosted entry pages feeding one shared first-team API tutorial, avoiding two drifting copies of the same requests.
- Preserve English ordinary Markdown, relative links, meaningful headings, and website independence. No site tooling is introduced.
- Keep architecture explanation, how-to instructions, API reference, operations, and contribution guidance distinct. Public contribution guides describe and link existing governance; they do not create or promote new rules.
- Preserve path-bound technical documents and their existing bodies and numbered sections. Add navigation/status notes where useful. This is an explicit exception to rewriting every technical document: changing normative or historical content without approval risks changing its authority.
- Update root and component reader entrypoints and package Markdown where current contract examples drift, but do not change schemas, runtime prompts, source code, tests, workflows, deployment configuration, or legal/security policies.
- Propose governance promotions in chat with source, destination, rationale, and overlap. Do not apply them or erase their technical sources while awaiting approval.
- Do not start shared runtimes, mutate databases, read local secret files, or make paid provider calls for documentation validation.

### Planned phases

#### Phase 1: source and boundary validation

- Objective: Establish current behavior, reader paths, technical constraints, and approval boundaries.
- Planner predictions: Read-only discovery across directives, expectations, traces, code, contracts, and deployment sources will identify enough evidence for public guidance without a hosted domain.
- Proposed steps: Resolve and synchronize the default branch; locate four source domains; analyze account/key acquisition, production limitations, and legacy path bindings; directly verify consequential findings.
- Predicted verification: Clean Git baseline, source inspection, and explicit unresolved assumptions.
- Completion criterion: Documented verified baseline and safe implementation scope.

#### Phase 2: public documentation implementation

- Objective: Provide usable hosted and self-hosted paths and the shared documentation sections.
- Planner predictions: Update `README.md`, `docs/index.md`, getting-started pages, and component/package Markdown; add `docs/concepts/`, `docs/guides/`, `docs/reference/`, `docs/self-hosting/`, and `docs/contributing/` pages.
- Proposed steps: Delegate non-overlapping navigation/tutorial/concept, integration/reference, operator/contributor, and legacy-navigation groups. Keep all approval-gated and executable paths outside ownership.
- Predicted verification: Independently read every changed page, inspect source claims, check cross-links and route/payload examples, and confirm no collateral changes.
- Completion criterion: Reader paths work without requiring hosted users to perform server setup, and public examples match the current contracts.

#### Phase 3: integration and approval proposals

- Objective: Connect existing technical documents without losing authority, evidence, or protected references.
- Planner predictions: Small navigation additions to legacy technical documents preserve their bodies; package examples and READMEs align with ATP3; promotion candidates remain proposals only.
- Proposed steps: Verify disjoint group integration, distinguish current runbooks from historical design, preserve pinned paths and section headings, and draft a short case-by-case promotion explanation.
- Predicted verification: Baseline-body comparison for preserved pages, source-backed proposal review, and byte-identical protected-path checks.
- Completion criterion: Existing technical material remains available, current public paths are unambiguous, and no promotion has been performed.

#### Phase 4: validation and closure

- Objective: Verify Markdown quality and source consistency and record the actual outcome.
- Planner predictions: Markdown lint, link and anchor checks, Bash syntax parsing, isolated JSON construction checks, Make dry runs, and contract-adjacent read-only tests will cover the documentation delta without a live deployment.
- Proposed steps: Run checks independently, delegate bounded corrections if necessary, repeat affected checks, update this ledger, and append the existing documentation operation record.
- Predicted verification: No new Markdown diagnostics, valid local destinations and public route references, no executable or governance delta, and explicit runtime-validation limitations.
- Completion criterion: All applicable static documentation checks pass, remaining pre-existing constraints and approval items are disclosed, and operation evidence is recorded.

## Execution ledger

### Ledger rules

The orchestrator owns this append-only ledger. Subagent output remains a claim until independently inspected. No checkpoint may turn a pending governance promotion into an approved change.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-15: source discovery and boundaries validated

- Event: Phase 1 complete; phase 2 ready.
- Planner prediction: Read-only discovery can separate consumer setup from operator setup while retaining protected technical documents.
- Subagent claims: Four locator reports and three codebase analyses identified path constraints, no public signup/domain, operator-only provider setup, and production-readiness gaps.
- Orchestrator finding: One analysis incorrectly claimed there was no production account provisioning path. Installed Filament code confirms interactive account creation; use that verified path without promising self-service signup. Legacy bodies must not be silently moved into governance.
- Independently verified facts: `git pull --ff-only` reported up to date at `6cd7921302bf9fc43957df3ec426a578950e0a00`; worktree clean. Read panel provider, key-management action, installed Filament command, user panel-access rule, recovery runbook, runtime-prompt source document, and migration guard.
- Decision and impact: Hosted origin and access are supplied by the operator. Self-hosting docs distinguish runnable local evaluation from production engineering constraints. Governance promotions are excluded pending explicit approval.
- Next action: Implement the disjoint Markdown groups.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-15: public documentation implemented and corrected

- Event: Phase 2 complete after independent inspection and bounded correction.
- Planner prediction: Disjoint Markdown ownership can create a hosted path, self-hosted path, shared tutorial, and the remaining public sections without changing application behavior.
- Subagent claims: Four primary writers reported 39 public/component document changes. Three read-only analyzers then identified factual issues in drafts.
- Orchestrator finding: Accepted useful progress but rejected incorrect examples and claims, including Sprite lifetimes, child roles, inactive task resume, ownership errors, upload prefixes, relative artifact URLs, model fallback, queue durability, and configuration command names. Sequential fallback corrected the affected Markdown; no code fix or governance change was requested or applied.
- Independently verified facts: Read all new or rewritten pages, examined corrected source-sensitive sections, checked seven tutorial JSON constructors against full OpenAPI schemas, and confirmed the shared tutorial contains no operator commands. Both root entrypoints expose hosted and self-hosted paths.
- Decision and impact: API consumers need only their service origin and Envai API key. Operators own model provider configuration, catalog synchronization, and server setup. The public documentation is complete without inventing commercial or production-readiness claims.
- Next action: Complete technical-body preservation and approval-boundary checks.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-15: source preservation and approval boundary verified

- Event: Phase 3 complete.
- Planner prediction: Navigation notes preserve path-bound technical material while public guides become primary reader entrypoints.
- Subagent claims: Twelve root technical documents and the wiki integration README received only navigation/scope notes; component READMEs and contract-package Markdown were updated separately.
- Orchestrator finding: No technical source was silently promoted or removed. Existing numbered sections, protocol schemas, fixtures, and historical validation evidence remain available. New contributor pages describe operational recipes and link existing policy instead of changing governance.
- Independently verified facts: Removing the inserted two-line notes from all 13 preserved documents restores exact baseline bytes. All changed paths are Markdown; no DRC, EXP, `AGENTS.md`, or `.github/CONTRIBUTING.md` delta exists. OpenAPI mirrors remain byte-identical. A reviewer concern that PostgreSQL row locks required whole-table chat updates was rejected: PostgreSQL 18's SELECT documentation explicitly permits UPDATE privilege on at least one column, consistent with the existing title column grant.
- Decision and impact: Keep governance promotions as separately explained proposals. Preserve the technical documents until any move or authority change receives approval. Do not expand database privileges to satisfy an incorrect review assumption.
- Next action: Finish static validation and record closure.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-15: independent documentation validation passed

- Event: Phase 4 complete.
- Planner prediction: Static Markdown, schema, command, and binding checks can validate the documentation delta without running a deployment or paid requests.
- Subagent claims: Writers reported syntax, link, and schema checks; these claims were rerun independently.
- Orchestrator finding: The verified output meets the public documentation scope. Retained legacy technical bodies still have pre-existing formatting and example debt; navigation notes do not certify those historical examples as current.
- Independently verified facts: Cached markdownlint passed for all 26 new or rewritten pages with only MD013 disabled. Checked 434 local link targets; parsed 108 shell blocks and one JavaScript block without execution; parsed 52 JSON/SSE examples and validated all 31 ATP3 events against the full Draft 2020-12 schema. Seven isolated jq constructors with synthetic identifiers passed full OpenAPI request validation. The API table exactly matches all 65 operation IDs, methods, and paths. Five contract-negotiation and 11 wiki-runtime-configuration tests passed. Documented Make commands expanded correctly under `make -n`; `git diff --check` passed.
- Decision and impact: No live fresh-install, provider, database, or hosted service validation is claimed. No ephemeral runtime resources were started. Coverage and automatic quality/security gates are N/A for this documentation-only delta.
- Next action: Extend the existing documentation operation record and present pending promotion proposals to the user.

### Approved governance extension execution checkpoints

#### Checkpoint 2026-10-15: A/B/C approval and dirty-worktree baseline validated

- Event: Reopened the same plan for the explicitly approved governance extension; public documentation phases remain complete.
- Planner prediction: The original baseline excluded governance promotions until separate user approval.
- Subagent claims: Fresh locator and analyzer reports identified the three existing targets, overlapping rules, source-backed recovery invariants, and stale statements inside the infrastructure directive.
- Orchestrator finding: The user's approval resolves the gate for A, B, and C only. Preserve the 41 pre-existing Markdown changes and existing quality, coverage, test, Git-publication, and schema-ownership requirements. Correct contradictory legacy examples within the approved files without changing application behavior or unrelated directives.
- Independently verified facts: Default and checked-out branch are `alpha`; HEAD remains `6cd7921302bf9fc43957df3ec426a578950e0a00`; fetch comparison is zero ahead/behind and pull reports up to date. An ignored workspace-state record captures original target hashes and a preservation digest for 36 other public pages. The immutable planner baseline SHA-256 is `5d740003ecda1fb8e405a5314480e6390b327fbe85c0dda79656927d1c671943`.
- Decision and impact: Extend the existing plan and operation rather than create a second execution record. Delegate only A/B/C and narrow authority/navigation follow-ups. No new EXP, deployment action, migration implementation, runtime prompt, or application change is authorized.
- Next action: Implement and independently validate the approved Markdown promotions.

#### Checkpoint 2026-10-15: governance promotions verified and closed

- Event: Approved cases A, B, and C complete; closes variation V-001.
- Planner prediction: The approved extension can consolidate contributor workflow, coding-agent navigation, and infrastructure invariants without changing product behavior or losing pre-existing documentation.
- Subagent claims: Three primary documentation writers updated the approved targets and three narrow consistency/authority links. An independent read-only analysis identified policy narrowing and factual issues in the initial drafts; sequential fallback corrected only the three governance targets.
- Orchestrator finding: Accepted the completed promotion after restoring the original all-code no-comments rule, specifying current `repo-admin` team membership for publication, replacing an invented Action example with current source, distinguishing lab budgets from M7 live integration costs, correcting the development toolchain lifecycle claim, and retaining the production migration blocker without blocking documented local evaluation.
- Independently verified facts: The entire original AGENTS quality baseline is byte-for-byte preserved. The 36-document task-start preservation digest remains `d607708f167d1d1537374dd5ebd7dfa46a1c899ab721c6ac97bf210ff1938da1`; two technical runbooks still match their original bodies after removing their navigation paragraphs. Only the six approved content paths and leader-owned traces differ from the task-start state. All 44 current changed paths are Markdown. Directive metadata and required sentence-case sections validate with 12 unticked acceptance criteria. Markdown lint passed on 31 eligible documents and traces; 517 local links resolve; 118 shell blocks and two PHP blocks pass syntax checks without execution. The contributor Action example exactly matches `UpdateWorkspaceAction.php`. Five contract, 11 runtime-configuration, and 16 release-classification tests passed. Make dry runs and `git diff --check` passed.
- Decision and impact: `.github/CONTRIBUTING.md` is the consolidated contributor workflow, `AGENTS.md` remains the coding-agent working map with unchanged quality obligations, and the existing infrastructure DRC owns Redis/recovery/migration-order invariants. Operational runbooks retain procedures and point to that authority. No EXP, other DRC, runtime code, schema, migration, deployment file, or service changed. Historical drift in other directives and the unsafe demo-seeding migration remain explicitly outside this task.
- Next action: Append the existing operation record and report completion without committing, pushing, or claiming production remediation.

## Plan-variation ledger

No scope or requirement variation was required during the original public documentation phases. Preserving path-bound technical bodies and excluding governance promotions were explicit baseline decisions. Correction of draft factual errors did not change product behavior or authorize implementation work.

### Variation V-001: user-approved governance promotions

- Baseline reference: Hypotheses and phase 3 explicitly deferred promotion into DRC, EXP, `AGENTS.md`, and `.github/CONTRIBUTING.md` until approval.
- Discovered evidence: The user approved all three explained cases, A, B, and C. Fresh source inspection confirms that contributor setup and agent navigation are duplicated and stale, while existing runbooks already define the Redis, recovery, and migration-order invariants to consolidate.
- Decision: Accept a documentation-only extension to the same plan, limited to the three approved governance targets and necessary authority links. Preserve prior checkpoints and the planner baseline.
- Scope and downstream impact: Update `.github/CONTRIBUTING.md`, `AGENTS.md`, and `apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md`. Permit only small consistency/link changes in `docs/contributing/development.md`, `docs/execution-usage-recovery.md`, and `docs/envai-aaas-postgres-redis-deployment.md`. No executable or expectation change.
- Approval: Explicit user approval, "approvo tutti e 3 i casi, procedi".
- Resolution: In progress under the approved governance extension checkpoint; closure requires Markdown/source checks, preserved policy strength, and no collateral delta.

## Closure evidence

### Final outcome

Public English Markdown now provides distinct hosted and self-hosted entrances feeding a shared first-team tutorial, with concepts, integration guides, API/authentication/model/configuration/error reference, deployment/upgrade/troubleshooting guidance, and contributor recipes. Root and component entrypoints are connected. Technical document bodies and governance remain intact.

### Quality and security evidence

Documentation-only delta: automatic quality judgment and security review are not eligible. Static documentation and contract-adjacent checks above passed. Application delta coverage is N/A. Existing production demo-data migration and deployment prerequisites are disclosed, not fixed. No hosted origin, signup workflow, SLA, SDK availability, or production certification was invented.

### Operation record

The [existing public documentation operation](../operations/2026-10-15-open-source-getting-started-documentation.md) records this follow-up and links back to this completed plan. Governance promotion approval remained a separate next action at the original public-documentation closure.

### Approved governance extension outcome on 2026-10-15

The user subsequently approved A, B, and C. Those promotions are now implemented and independently verified under the extension checkpoints above. The frozen planner baseline and earlier historical checkpoints remain intact. Coverage and automatic quality/security gates remain N/A because every changed file is Markdown and no executable behavior changed. The existing operation record contains a dated promotion update. No new expectations, live resource changes, commits, or pushes were made during this extension.
