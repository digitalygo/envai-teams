---
document_type: mycelium-plan
plan_id: 2026-11-02-message-preparation-runtime
status: completed
created_at: 2026-11-02
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-02
last_updated_at: 2026-11-02
---

# Message preparation runtime configuration

## Current execution snapshot

- Status: Completed. Gateway and control plane recreated with the approved configuration; internal authentication verified without inference.
- Baseline identity: `2026-11-02-message-preparation-runtime`, version 1.
- Execution baseline: User-authorized current branch `feature/user-company-projects`, default `alpha`, HEAD `527fbfd763f8a22bc9c3f0492f123eeaab2f19d7`. Existing onboarding and governance edits preserved.
- Active phase: All three phases completed.
- Last verified checkpoint: Leader repeated runtime inspection and internal invalid-body probes; final operational quality PASS.
- Last successful checks: Hermetic Go gateway/attachment tests, root Make config/syntax/dry-run, only two intended recreations, all ten services healthy, unchanged image IDs, matching effective token, and internal probe statuses 403/403/422.
- Open blockers: None for configuration and restart. No real paid turn was run; end-to-end provider behavior remains outside this verification.
- Required approvals and gates: User approved setting both variables and restarting affected services on the current branch. Quality and focused secret/config security review before application; postflight verification afterward. No paid inference authorized.
- Next action: Handoff the private runtime profile. Use it for future gateway/control-plane recreation so the new settings are retained; do not automatically replay the failed message.

## Planner baseline

### Problem statement

The playground's prior message failed with HTTP 503. The existing gateway lacks its message preparation URL and shared service token. Native code supports them, and root Compose already declares them, but the running private demo profile does not. Configure the existing service path and restart only affected consumers without modifying application behavior, data, provider credentials or other services.

### Research and evidence

- Root `AGENTS.md`, `.github/CONTRIBUTING.md` and `Makefile`: lifecycle and tests use root Make, explicit service environments, no service-level env_file, no secret output, no database reset.
- Applicable DRC authorities: control/execution plane infrastructure, company/project tenancy, chat execution model, company credit/spend limits. Applicable EXP authorities: company/project accountability, one chat/one history/many turns, explicit chat/team binding.
- `apps/execution-plane/internal/gateway/router.go` creates the message-input resolver only when both settings are present. `handlers.go` rejects idempotent text-only messages without it.
- `apps/execution-plane/internal/attachments/client.go` appends `/api/v1/internal/chat-attachments/resolve` to the base URL.
- Laravel config and `ResolveChatAttachmentRequest` use the same private bearer secret and reject public project keys. An invalid empty request body fails validation before the action, so service authentication can be tested without preparing a message.
- Current Docker project: `envai-console-demo-20261022`. Gateway and control plane share the `control-plane` DNS alias on their existing network; internal URL `http://control-plane:80` is valid.
- The authoritative per-target profile is the billing wrapper at `/home/lorenzo/.cache/envai-demo-billing-20261030/compose`, which loads four ordered Compose files and two private environment files. Preserve it and layer only the new settings.
- The gateway has a build definition. Root `make gateway` would request a build, so use a bounded additional private Make target loaded alongside root Makefile, with explicit `--no-deps --no-build --pull never`.
- Laravel config cache is absent. Both target token values and all existing token consumers are absent in the preflight; attachments remain disabled. Do not enable uploads.

### Hypotheses, decisions, and rationale

Reuse native configuration, not source changes or a new endpoint. Use Docker because this is an existing Docker-managed deployment; no migration or privilege change to prefer Podman. Keep current image IDs, networks, volumes, mounts, provider/billing settings and unrelated containers.

Store a newly generated independent secret in a private environment file outside Git. The non-secret URL belongs in explicit Compose environment configuration. A private wrapper layers the new file and overlay on the existing billing wrapper and removes inherited overrides for the two names. No secret appears in shell arguments, source, reports or logs. Root Make remains the command entry point. This is a bounded configuration operation, not a high-variance implementation race.

Do not test by replaying the failed message or sending a new model request. Verify settings and shared-token equality in memory, missing/wrong token rejection, and correct-token invalid-payload validation before any action or database write. Existing hermetic Go tests cover the native preparation/idempotency behavior. Pest uses RefreshDatabase and is unnecessary against the shared demo; do not run it there.

### Planned phases

#### Phase 1: private configuration and pre-apply checks

- Objective: A persistent, minimal runtime profile with no collateral drift.
- Planner predictions: Private overlay, dedicated secret file, tiny Compose wrapper and bounded private Make include outside Git; no tracked application/config changes.
- Proposed steps: Generate one secret only if no configured consumer exists; map it to gateway and control plane; add only the gateway control URL. Render configuration without printing values and compare against live runtime.
- Predicted verification: File/directory modes, no token literals in overlay/wrapper, shared planned values equal, only three intended environment assignments added, all other service settings unchanged, shell/Make syntax and dry runs. Run existing hermetic gateway/attachment tests through root Make.
- Completion criterion: Independent config checks plus quality and focused secret/config security PASS before recreation.

#### Phase 2: scoped service recreation

- Objective: Activate configuration without image changes or interrupting active work.
- Planner predictions: Only gateway and control-plane container IDs change; all other IDs, networks, data and public bindings remain.
- Proposed steps: Recheck idle metadata and current image identities; recreate the two services through root Make and the private profile with no dependencies, build or pull. Preserve config cache state; clear only if a real cache makes new settings unavailable and document it.
- Predicted verification: Health, exact image IDs, complete environment equality except target additions, same token in effective Laravel configuration and gateway, unchanged mounts/hardening/billing/provider settings, unchanged other service identities.
- Completion criterion: Both services healthy with the intended settings; no token disclosure or unrelated recreation.

#### Phase 3: non-inference verification and handoff

- Objective: Verify internal authentication and routing without paid work.
- Planner predictions: Internal invalid-body probes reject before the action; no new completions, prepared inputs, usage or provider calls.
- Proposed steps: Check health and direct internal service endpoint with missing/wrong bearer and correct bearer plus empty JSON. Keep credentials only in process memory. Do not open, send, reset or retry playground chats. Preserve requested running services and remove any temporary test resources.
- Predicted verification: Expected authentication rejection and 422 validation response, token equality, before/after activity metadata, branch/worktree preservation, final quality judgment and configuration hash continuity.
- Completion criterion: Configuration and restart accepted, with no claim of an actual model/tool run.

## Execution ledger

### Ledger rules

The planner baseline is frozen. The orchestrator alone appends material findings and updates the snapshot. Private values never enter this document.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-02: baseline and target profile verified

- Planner prediction: Only two missing settings require a private profile correction.
- Subagent claims: Initial preflight reported image/environment/mount drift while rendering a union of seven files from different services.
- Orchestrator finding: Rejected that render: target gateway/control-plane labels specify the same ordered four files. Old base files for other containers must not be appended to the target profile. A corrected preflight found no actionable drift.
- Independently verified facts: Root instructions and relevant governance read; branch synchronized; user explicitly authorized the current branch. Independently rendered the authoritative billing wrapper and compared complete target environments and image references in memory: exact matches. No live config cache; idle work counts zero per preflight. Both missing settings confirmed without printing values.
- Decision and impact: No user clarification or unrelated upgrade needed. Layer a minimal new private profile and retain existing images and all unrelated configuration.
- Next action: Prepare only, then independently verify and review before applying.

#### Checkpoint 2026-11-02: prepared configuration and pre-apply gates passed

- Subagent claims: Prepared one private secret file, a three-entry Compose environment overlay, a tiny wrapper and a bounded Make include under `/home/lorenzo/.cache/envai-message-preparation-20261102`, without applying or changing source.
- Orchestrator finding: Read all non-secret artifacts and independently rendered old/new profiles in memory. Removing the three intended assignments makes the entire effective Compose configurations identical. Verified token equality between target services, private modes, no token literal in non-secret artifacts and resistance to inherited variable shadowing.
- Independently verified facts: Root Make configuration check, syntax and dry-run passed. Existing hermetic Go tests in `internal/gateway` and `internal/attachments` passed via root Make in a dedicated test project with no provider credentials. The first cached toolchain was older than the module requirement; Go automatic selection used the already-required Go 1.26.10 without a source/dependency change. Only owned test containers, network and cache volumes were removed, and absence was checked.
- Decision and impact: Configuration-only source coverage is N/A under repository policy. The actual mapped checks and both pre-apply gates passed. Non-secret artifact package SHA-256 is `fb59a5b11b9541edd1525bce10408042a369b92092e99c8568fc2d01507a1d65`; the token and any token hash are excluded.
- Next action: Apply only the reviewed target after a fresh idle check, then validate runtime service authentication without inference.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-02: scoped recreation accepted

- Planner prediction: Only gateway and control-plane IDs change; all other service and data boundaries remain.
- Subagent claims: Rechecked idle metadata and applied the reviewed root Make target; only the two intended containers were recreated, without build or pull. Both became healthy.
- Orchestrator finding: Independently inspected all ten containers against pre-apply IDs and image IDs. Exactly gateway and control plane have new IDs; all eight unrelated IDs and all image IDs are unchanged. Planned secret matches both target environments and the internal URL is correct; attachments remain disabled.
- Independently verified facts: Effective provider/billing settings, networks, ports, mounts and hardening remain preserved in the sanitized postflight evidence. Root Make application exited zero. No database migration, seed, reset, secret rotation of an existing consumer or playground modification occurred.
- Decision and impact: Configuration is active. Original profile files remain untouched; future target recreation must include the new private overlay and secret file.
- Next action: Verify authorization and validation without admitting a message.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-02: non-inference checks and final gates passed

- Planner prediction: Internal authorization can be verified with an invalid body before the action runs.
- Subagent claims: Missing/wrong bearer produced 403, correct configured bearer with an empty body produced 422; pre/post work and content-metadata counts were unchanged.
- Orchestrator finding: Independently repeated the probes through the root Make Artisan entry point, keeping tokens in memory. Verified Laravel configuration contains the new token and equals the process environment. Missing/wrong token rejection and required-field validation succeeded without reaching the action.
- Independently verified facts: Probe results are 403/403/422, not 500/503. All ten services remain healthy. The reviewed non-secret package hash remains `fb59a5b11b9541edd1525bce10408042a369b92092e99c8568fc2d01507a1d65`. Final operational quality judgment returned PASS; the pre-apply focused security PASS remains valid on unchanged artifacts. Owned test resources were removed; no real message, chat reset, provider invocation or replay occurred.
- Decision and impact: Complete the authorized configuration/restart task. This validates internal service authentication and readiness, not a paid AI turn. Preserve the unrelated onboarding and newly observed email-plan work.
- Next action: User may perform an explicitly chosen real interaction; no automated retry is scheduled.

## Plan-variation ledger

No approved scope changes. The erroneous aggregate-profile preflight was corrected before configuration changes.

## Closure evidence

### Final outcome

The approved internal URL and shared bearer are active on the existing gateway/control-plane deployment. Exactly those two services were recreated with their original image IDs. All other services, datastores, bindings, private existing credentials and repository product files remain unchanged by this operation. The current branch remains `feature/user-company-projects`. The new persistent private runtime profile is `/home/lorenzo/.cache/envai-message-preparation-20261102/compose`.

### Quality and security evidence

- Non-secret package: `fb59a5b11b9541edd1525bce10408042a369b92092e99c8568fc2d01507a1d65`, covering wrapper, Make include and overlay; no token or token fingerprint included.
- Deterministic: root Make configuration checks and dry-run, wrapper syntax, in-memory exact configuration diff, private modes, inherited override rejection; existing Go gateway and attachment package tests passed in an isolated project using the module-required Go toolchain.
- Runtime: all ten services healthy; eight unrelated container IDs and all image IDs preserved; exact URL and shared-token equality verified; effective Laravel config and internal invalid-body probe 403/403/422 verified independently.
- Quality: pre-apply PASS and final operational PASS from `quality-gate-b` (primary DeepSeek provider unavailable).
- Security: focused pre-apply strict read-only PASS from `security-review-specialist-a`; artifacts unchanged afterward.
- Configuration-only executable source coverage is N/A under repository policy. No shared-database Pest suite was run because it uses RefreshDatabase. No inference, valid message preparation, provider-tool trial or original-message replay was performed.
- Sanitized evidence: `prepared-evidence.json`, `applied-evidence.json` in the private profile directory, and corrected target-profile preflight under `/home/lorenzo/.cache/envai-chat-attachments-preflight-20261102-0847/`.

### Operation record

See [message preparation runtime configuration](../operations/2026-11-02-message-preparation-runtime.md).
