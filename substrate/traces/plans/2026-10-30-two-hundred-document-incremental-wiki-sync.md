---
document_type: mycelium-plan
plan_id: 2026-10-30-two-hundred-document-incremental-wiki-sync
status: in-progress
created_at: 2026-10-30
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-30T20:03:27Z
last_updated_at: 2026-11-01
---

# Caricamento incrementale e sync di 200 nuovi documenti

## Current execution snapshot

- **Status:** The separately authorized 71-source sync is running. Native evidence confirms AutoCad_Simple.pdf's reported problem is now persisted without aborting the batch, while 35 other sources have succeeded.
- **Baseline identity:** `2026-10-30-two-hundred-document-incremental-wiki-sync`, version 1.
- **Execution baseline:** `alpha`, default resolved from origin, synchronized to `62f78b1247dd9978fdf5b3364710b318848098d7`; prior operation and sixty-document plan remain uncommitted and preserved.
- **Active phase:** Phase 4 post-grant business verification: observe `wop_01M6A7CYA5T7HD8K9T2C1CR7ZA` to terminal and reconcile each of the 71 outcomes.
- **Last verified checkpoint:** Recovery terminal/native/owner evidence agrees on 42 succeeded, 71 deferred, 22 new categories, 20 reuse assignments, 186 total RAWs and 119 categories. The first internal error is recovery ordinal 43, AutoCad_Simple.pdf. All 201 model invocations completed and are priced. All original locations and old paid artifacts remain preserved.
- **Last successful checks:** New adapter passes parent root-Make 121 core, 73 unchanged prior-helper and 25 recovery tests, with 644/696 executable statements covered and 90% branch-aware coverage; independent quality PASS and focused security PASS. Fresh exact-scope preflight and single-post acceptance pass. Original failed-run artifacts remain unchanged.
- **Open blockers:** No remaining permission blocker. AutoCad_Simple.pdf has a typed managed_inbox_reported_problem, whose owner-visible reason must be reported rather than forced into success. Other sources continue. Two unknown OCRs and the rejected original remain excluded; no further retry or product change is authorized.
- **Required approvals and gates:** User explicitly authorizes 200 uploads/OCR, successful-original moves and subsequent sync on the same workspace. No infrastructure, model, schema or application changes. Executable tooling needs independent deterministic tests, 80% minimum executable delta coverage, quality PASS and focused security PASS before live use.
- **Next action:** Continue GET-only observation of the same 71-source operation. At terminal verify new RAW references and original hashes, preserve 186 earlier RAWs, collect the typed owner problem and separate new/cumulative cost and timing.

## Planner baseline

### Problem statement

The successful Terra mix must process 200 additional originals from the non-verified folder on the existing wiki. After upload and terminal OCR, move only successful originals to the verified folder. Leave failures in their source folder and identify them precisely. Only then submit one native sync, retaining the existing catalog and all old documents. Measure the new batch separately from historical expenditure and distinguish OCR failures, upload rejections and sync failures.

### Research and evidence

- Existing target from the completed prior run: workspace `wsp_01M66XSNXWMV1562F4REW7AXN4`, last observed 60 RAW documents and 48 categories. This is historical evidence, not a current runtime inventory.
- The user explicitly answered `stesso workspace`; creating a fresh workspace is not authorized by this task.
- Local `/var/home/luca/Documents/test-documenti-envai/non-verificati` currently contains 1032 PDFs and three non-PDF files. `/var/home/luca/Documents/test-documenti-envai/verificati-pdf` contains 60 PDFs; `verificati-md` contains 60 Markdown files. No current task source has been moved or submitted.
- `SyncWikiRequest`, `SyncWikiAction` and `OperationService` expose native `/api/v1/workspaces/{workspace}/wiki/syncs` with callback and idempotency, not a file-ID filter.
- `Queue.Snapshot` is owner/workspace/lifecycle scoped. Inbox accepts only completed conversions; existing lifecycle RAW documents are not fresh inbox candidates. `Worker.Process` runs inbox then outbox for kind sync. Outbox handles lifecycle outbox cleanup, not a synonym for additional corpus upload.
- Public file browsing explicitly rejects managed inbox/raw/outbox namespaces. It must not be used as a bypass to enumerate managed source bodies.
- `WikiSourceResource` distinguishes completed/failed/recoverable OCR and returns metadata plus upload usage. `ConversionCompletion` marks completed only after confirmed FFS publication. Downloading an original allows hash verification before its local move.
- Reusable reviewed primitives are in `tmp/wiki-load-60-20261019/wiki_load_runner.py` and the prior identity launcher. They pin native HTTPS, reject redirects/challenges, journal mutation intent and preserve unknown cost. Their fresh-workspace/exact-directory/inbox-only assumptions cannot be reused unchanged for an incremental sync with local moves.
- Relevant governance: root `AGENTS.md`, `.github/CONTRIBUTING.md`, auth/workspace-isolation and control/execution-plane DRCs under `apps/control-plane/substrate/directives/`. Locators found no wiki-specific DRC or EXP for category quality or this local workflow. The closest automatic-format image expectation is not a mandate to modify wiki format behavior.

### Hypotheses, decisions, and rationale

- Treat this as medium+ because paid calls and original relocation require durable, resumable accounting. Use a single implementation writer, not competing operational writers: transport integration is bounded and original ownership must remain singular.
- Deterministically choose 200 distinct regular PDFs by sorted name from the non-verified directory, excluding collisions or already verified identical originals. Do not filter out a selected document just because it might fail OCR, and do not replace failed documents with extra candidates.
- Freeze names, sizes and hashes before any paid action. Never modify historical manifests, states or code. Preparation may inspect local metadata and hash selected originals, but cannot perform API calls or move documents.
- Keep all new code and private metadata in ignored `tmp/wiki-batch-200-20261030/`. No application, schema, deployment or model changes are intended.
- Reuse the pinned native client and redaction controls. Use one serial source POST per selected original, fresh per-file idempotency and one fresh native sync key. Never repeat an accepted or ambiguous mutation; re-observation is read-only.
- Validate current workspace/catalog/source baseline before uploading and recheck eligibility before sync. Do not silently adopt unrelated pending inbox/outbox work into the batch. Any native metadata needed for exhaustive scope verification must remain owner/workspace scoped, read-only and content-free.
- Move successful PDFs only after terminal OCR, source identity validation and original-download hash verification. Preflight destination collisions; use no-clobber publication with a durable move journal and hash/identity checks. Preserve original bytes and metadata, never overwrite an existing verified file. Interrupted moves must reconcile locally without paid replay.
- OCR failure, validation rejection and uncertain upload are different outcomes. Terminal OCR failures remain in non-verified. Recoverable work remains observed, not prematurely labeled failed or moved. An uncertain outcome blocks further mutation until independently reconciled.
- Successful OCR originals remain verified even if later sync fails: the folder records OCR success, not category-classification quality.
- Native sync begins only after all successful moves are independently confirmed. Preserve existing category IDs and old RAWs; report new category creation separately from reuse of pre-existing and within-batch categories.
- No standalone OCR, extra AI judge, repair run or fabricated monetary cap. The user authorized the finite 200-document workflow, not arbitrary retries. Unknown OCR amounts remain null and cost scopes are deduplicated.

### Planned phases

#### Phase 1: freeze inputs and prepare bounded tooling

- **Objective:** A frozen 200-file cohort and independently reviewed incremental harness.
- **Planner predictions:** New private Python modules/tests/Make extension/config/manifest only under the new run directory. Existing corpus and old paid artifacts unchanged.
- **Proposed steps:** Delegate preparation, inspect complete changed source, run offline tests/coverage through root Make, obtain quality and focused sensitive-input/output security reviews, freeze reviewed hashes.
- **Predicted verification:** At least 80% executable delta coverage; tests for count/digest/namespace, existing workspace only, serial intent/no replay, OCR status distinctions, move collisions/tampering/crash recovery, move-before-sync, kind sync validation, incremental catalog accounting, exact Decimal sums and secret-safe output. No credential/network access in offline tests.
- **Completion criterion:** Parent-run deterministic PASS and independent quality/security PASS on unchanged bytes, with 200 selected originals and zero original moves/API mutations.

#### Phase 2: upload and terminal OCR

- **Objective:** One submitted batch on the confirmed existing workspace, with terminal OCR outcomes or explicit blocked/uncertain evidence.
- **Planner predictions:** New private state and metadata only; no new workspace or model changes.
- **Proposed steps:** Verify target/current baseline, run serial first submissions, poll native source metadata, reconcile without paid repeats. Separate validation rejection and OCR failure.
- **Predicted verification:** Each selected original has one durable outcome, unique native ID for every accepted upload, matching size/identity, all OCR successes and terminal failures accounted for. Cost/elapsed evidence retained.
- **Completion criterion:** Every accepted source is conversion-terminal, no ambiguous upload or recoverable conversion is mislabeled settled, and no sync has started.

#### Phase 3: move successful originals

- **Objective:** Only technically successful original PDFs enter `verificati-pdf`.
- **Planner predictions:** Up to 200 original moves; failed/rejected/uncertain originals remain under `non-verificati`. Existing verified PDFs and Markdown stay unchanged.
- **Proposed steps:** Re-observe source success, download/check original hashes, preflight all destinations, journal and perform no-clobber moves, independently reconcile every selected source/destination path.
- **Predicted verification:** Success count equals confirmed moves; all destination hashes equal frozen originals; all failure hashes remain at source; no unrelated original changed or overwritten.
- **Completion criterion:** All eligible moves confirmed before the first sync submission, with named failures reported in a private batch CSV.

#### Phase 4: native sync and final reconciliation

- **Objective:** One native sync processes the new eligible batch using the existing catalog.
- **Planner predictions:** Existing 60 RAWs retained; additional successful sources and category memberships appear, or precise per-file failures/deferred statuses are reported without reruns.
- **Proposed steps:** Recheck scope/eligibility/move receipts, submit one kind-sync operation, observe read-only to terminal, verify new references/originals plus old-source preservation, collect cost/time/category/reuse metrics and failure lists.
- **Predicted verification:** Terminal phase outcomes match the batch; exhaustive catalog at one revision; old RAW IDs retained; no unexplained foreign source in the snapshot. Exact current-batch costs separate from prior costs, with unknown OCR not zero and no duplicate provider/public/native totals.
- **Completion criterion:** Independently verified batch accounting and final report; plan/operation updated; no temporary local process or test resource left running.

## Execution ledger

### Ledger rules

The orchestrator alone appends material evidence, approvals, corrections and gate outcomes. Planner predictions above remain immutable. No subagent may edit this ledger, execute production changes during preparation, or claim source/operation completion without parent verification.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-30T20:03:27Z: baseline and scope validation

- **Event:** Preparation started; clarification resolved before source mutation.
- **Planner prediction:** Same-workspace, 200-document finite workflow.
- **Subagent claims:** Locators found no wiki-specific DRC/EXP; code analyst confirms workspace-scoped sync without a file-ID filter. A trace locator incorrectly treated the old run's fresh-workspace restriction as universal; that is rejected for this task.
- **Orchestrator finding:** Directly read the source/resource/queue/worker and relevant governance. Folder inventory is verified. The user's subsequent `stesso workspace` controls this run.
- **Independently verified facts:** Chezmoi exit 0; origin default/current alpha; fast-forward to `62f78b1` preserves all prior dirty Markdown; source counts 1032 non-verified PDFs and 60 verified PDFs/Markdown. No remote action, source freeze or original move has occurred yet.
- **Decision and impact:** Proceed with a new private incremental runner, not the old fresh-workspace launcher. Preserve all historical state and runtime mix. No additional workspace question remains.
- **Next action:** Delegate preparation only, then independently inspect/test/gate before uploads.

#### Checkpoint 2026-10-30T20:44:52Z: initial preparation rejected before live use

- **Event:** First preparation received; executable phase remains incomplete.
- **Planner prediction:** Safe incremental integration and entire-phase recovery before paid work.
- **Subagent claims:** One ignored runner, tests, Make extension, README and frozen manifest; 121 core and 50 new tests pass, approximately 86% branch-aware coverage; no live call, credential/callback read or original move.
- **Orchestrator finding:** Read all 1571 runner lines, 1133 test lines, Make extension and README. No tracked source changes. Manifest file SHA is `b10df45dfa58569cbd81d67e693261dab01b0f8de51e5f89433616eb7d4e0abb`, with 200 originals, 90.566.269 bytes, 1902 known metadata pages and one PDF whose page metadata is unavailable. Cohort digest is `f188bd119a3c11afe9e5f6738401d85e59b218f1f48efa59a8bdc15646a7c2b6`; the agent mislabeled the separate manifest seal as cohort digest.
- **Independently verified facts:** Parent root-Make passes 171 tests; line coverage is 1227/1377 (89,11%), branch-aware 85,61%. Parent local preflight rehashed all 200 selected files; state does not exist. Synthetic native-contract reproductions show terminal OCR failure with lifecycle uploaded rejected by scope validation, actual skipped_empty outbox rejected as nonterminal, generic workspace listing incorrectly requiring the wiki contract acknowledgement, and whole move-phase resumption failing when an already moved source is absent.
- **Decision and impact:** Do not advance the quality cursor or run paid work. These are corrections to the requested behavior, not authority to change server behavior or weaken tests. Preserve frozen inputs and every historical artifact; collect remaining frozen-package review findings before a bounded correction.
- **Next action:** Independent review and correction, then complete deterministic and judgment/security passes on unchanged corrected code.

#### Checkpoint 2026-10-30: preparation gates passed after bounded correction

- **Event:** Phase 1 completed after independent correction and review; quality cursor advances to the accepted toolkit.
- **Planner prediction:** Preserve originals and paid checkpoints while proving native failure handling, complete phase resumption and cost integrity before live use.
- **Subagent claims:** Initial five quality failures corrected; source state/namespace binding, post-sync metadata refresh, failure-aware business verification and unresolved monetary scopes strengthened. A later focused security review blocked a missing fresh destination-inode proof before unlink; the writer added the proof after the final journal write and a regression covering removal/replacement/symlink during that window.
- **Orchestrator finding:** Direct source inspection confirms native uploaded/failed states, generic contract acknowledgement only where applicable, skipped_empty phases, empty sync semantics, entire move-phase recovery and immediate pre-unlink source/destination identity and destination-hash checks. A stale README test/coverage paragraph was minimally corrected without changing executable bytes. No server workaround, failed-input replacement, test skip, weaker assertion or original move occurred.
- **Independently verified facts:** Repeated parent root-Make passes 121 core and 63 toolkit tests, 1441/1631 executable statements (88,35%), branch-aware 85,00%. Parent local preflight confirms all 200 frozen hashes. Final quality PASS and focused security PASS cover runner SHA `24e4840c2579b417124d1e6f0cd55f849620fc738c3ccf95b400ae79fc7bea67`, test SHA `a8621b9ff079bc8fbe2f71e682026801e8bb8530568c4774bc5fb14a078bf215`, Make SHA `8d028d61df4d188883d5b54506fff03758541c7659f3325c13ecbbdef95da8a3`; README-only correction SHA `3dac3e60fb32fbae9445e210f7fa19c94d39a6064f3734dd2a025ac30d180ef6`. Manifest file SHA remains `b10df45dfa58569cbd81d67e693261dab01b0f8de51e5f89433616eb7d4e0abb`; no state exists yet. Current runtime read-only inspection confirms the approved four models and a healthy execution container, zero restarts and no OOM.
- **Decision and impact:** Permit the user-authorized one finite incremental workflow with unchanged reviewed executable bytes. POSIX path-based micro-race, private operator-owned CSV formula prefixes and inherited credential mode checking are recorded non-blocking limitations, not an approval to broaden scope. Existing test/output data remain preserved.
- **Next action:** Fresh native read-only scope inventory and controlled first submissions; observe only on ambiguity, never replay.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-30T22:25:30Z: upload completed; two OCR outcomes blocked

- **Event:** All 200 selected files received one source POST; phase 2 remains blocked before original moves.
- **Planner prediction:** Every accepted source reaches confirmed terminal OCR; failures remain unverified and sync follows confirmed moves only.
- **Subagent claims:** An execution handoff first compared the extension hash against the root Makefile and stopped before any API request. A corrected execution handoff then declined nested orchestration, again before any request or state. Neither handoff executed the benchmark. No further writer or generic reroute was used.
- **Orchestrator finding:** Independently disambiguated unchanged root Make SHA `11774f39c3b48ecb81876d99225e46fc46100099e05ea5b0978f4b362f330207` from reviewed extension SHA `8d028d61df4d188883d5b54506fff03758541c7659f3325c13ecbbdef95da8a3`, confirmed state absent and refreshed native scope. Then ran the accepted root-Make live integration verification directly, without implementing or editing source/state. Native preflight confirmed the same named workspace, catalog revision 120, 60 RAWs and 48 categories.
- **Independently verified facts:** Upload ran once from `2026-10-30T22:01:47.291136Z` through `22:09:42.072800Z`, 200 serial posts, 199 accepted, one `422/source_mime_mismatch` for `6HTC5FVAQW3DVHYRD7PVJGBBQS7GRZTL.pdf`, zero automatic resubmissions. Reviewed conversion observation completed its host-only 900-second bound with 197 completed and two publicly running sources, no reported recoverable retry. Read-only native job observation at `22:25:30Z` establishes both actual job states as outcome_unknown, with null next_retry_at and lease. The 512-page `2544CYX3TC3T5QB2NTVXD3IUFM654GXK.pdf` (`wsrc_01M67DBY0JM2EV49EFN7786XK0`) has `provider_response_resource_limit`, job last updated 22:03:18Z. The two-page `74F5ZIL7U3L5IE7BFTNNS5ISLSFCIIU2.pdf` (`wsrc_01M67DG16AA6SHJACJZE1VRTYK`) has `provider_submission_outcome_unknown`, last updated 22:17:03Z. Job claim count is not a provider-request/retry count. No native query mutated data.
- **Decision and impact:** Correct the earlier public-status description: these are uncertain blocked OCRs, not known failures and not active conversions. No paid retry, original move, sync, repair, cancellation, deployment or state override is permitted to disguise the ambiguity. All selected originals, including 197 confirmed successes, remain at source because the existing move gate requires complete terminal accounting. The upload validation rejection is separate from OCR failure.
- **Next action:** Request explicit disposition for proceeding with only 197 confirmed successes and retaining all three unverified originals. Costs for unresolved OCR must remain unknown; no complete monetary total is asserted.

## Plan-variation ledger

### Proposed variation V-001: retain unresolved OCRs and process the confirmed subset

- **Baseline reference:** Phase 2 terminal OCR prerequisite and phase 3 complete accepted-source disposition.
- **Discovered evidence:** Two native conversion jobs are outcome_unknown without scheduled recovery; the public source status remains running. Independent read-only observation cannot convert these into confirmed failures or outputs.
- **Decision:** Pending user approval. Proposed handling is to retain both unknown originals and the rejected upload, move only 197 proven successes, then submit the single native sync for exactly those 197 eligible sources, with unknown separately reported.
- **Scope and downstream impact:** Would require a bounded toolkit disposition-gate correction and regression tests, without changing the product, models, original cohort, existing paid intent or server-side conversion states. No replacement files and no repeated OCR.
- **Approval:** Not yet requested/received at this checkpoint; present one concise question to the user before accepting the variation.
- **Resolution:** Pending.

### Approval and resumption 2026-10-31T00:27:17Z: V-001 accepted

- **Baseline reference:** Proposed variation V-001, preserving the original 200-source cohort and one-sync limit.
- **User approval:** The user answered `y` to processing the 197 successes while retaining the two unknown OCRs and one validation rejection, with no OCR retries.
- **Independently verified facts:** Chezmoi update and fast-forward sync both pass; default/current alpha remain at `62f78b1247dd9978fdf5b3364710b318848098d7`. Existing worktree changes and accepted runner/test/Make/manifest SHA values are unchanged. Saved state still has 199 accepted, one rejected, 197 completed and two running observations, all 200 moves not_eligible and sync not_started. Local folders remain 1032 non-verified PDFs, 60 verified PDFs and 60 verified Markdown files.
- **Decision:** Accept V-001 narrowly for the two named source IDs and their native unknown-job evidence. Unknown status and cost remain unknown, never relabeled as failed or completed. Do not use generic force flags, state edits, upload/OCR retries, replacement documents or product changes.
- **Impact:** A delegated helper-only gate adjustment and regression tests are needed before the authorized 197 moves and one sync. Current native metadata must be refreshed so no unexpected eligible source enters the unfiltered workspace sync.
- **Resolution:** Approval is resolved; execution and fresh evidence remain pending.

### Checkpoint 2026-10-31: approved retention delta verified and gated

- **Event:** Narrow helper-only disposition support completed before any new mutation.
- **Planner prediction:** V-001 preserves native unknown state, exact source scope and no-replay behavior while allowing the approved successful subset.
- **Subagent claims:** The writer adds fixed cohort/source/job/name/hash/error bindings and fresh read-only retention evidence, separate exception accounting, and five additive regression methods; no input/state or original is modified.
- **Orchestrator finding:** Read the complete diff against preserved accepted snapshots, new regression tests and README. Only the approved private helper/test/Make/docs change. No force option, new endpoint, native conversion edit, upload/OCR replay or source/operation ID replacement exists. Unknowns remain running/nonterminal; proof is required before moves, sync and final verification. Reports explicitly distinguish 197/197 synchronized eligible successes from the original 200 selections.
- **Independently verified facts:** Parent root-Make passes 121 pinned-core plus 68 toolkit tests. Coverage is 147/162 changed executable lines (90,74%), full module 1562/1767 (88,40%) statements and 85,10% branch-aware. Independent quality PASS and focused security PASS apply to runner `ccda415c4979aa7aa6eb53524af368c155cbe4f3e35c7ba7b47191cc531a1706`, tests `804cfed8cdd3a216bb0215cc1717a1889029d4ddd270e2a474dea5fe6fd0e5c1`, Make extension `bb406c646683e9624dc1e3df6b3bf337ee6370fca01a265b9411eed909f45ca7` and README `b482470a9ed0dd0210f64be727660ba8cff38203723de48ed80cbccb672d8e41`. Saved paid state remains SHA `106dfec7ac4e053fae398a5c2acd14f82ce8e2915875dc368aeb487084f1a5be`; frozen manifest remains `b10df45dfa58569cbd81d67e693261dab01b0f8de51e5f89433616eb7d4e0abb`. No original moved during preparation.
- **Decision and impact:** Accept the approved variation and advance the quality cursor to this unchanged executable package. Fresh native proof is required at the next live gates; do not infer current state from the old public running labels.
- **Next action:** Native metadata refresh and exact 197-source moves, then one sync.

### Variation V-002: honor the native download lifecycle boundary

- **Baseline reference:** Phase 3 predicted a public original download before local relocation.
- **Discovered evidence:** Direct source inspection of `DownloadSourceWikiAction` establishes that public downloads are intentionally available only after lifecycle RAW. No failed live download was attempted. This makes the original verifier sequence incompatible with the user's required move-before-sync order. `SourceUploadService` and `RawObjectStore` already verify stored SHA/length before the accepted upload and preserve that identity in source/intent metadata.
- **Decision:** Use a fresh owner/workspace-scoped accepted-upload SHA/length/revision receipt plus local immutable hashes before moves. Keep actual owner-API original downloads and hash verification after sync reaches RAW. Metadata receipt evidence is explicitly distinct from download evidence; do not weaken or bypass public body-access policy.
- **Scope and downstream impact:** Private helper and synthetic tests only, no product/runtime/auth change. The first receipt delta passed 66/66 executable-line coverage and security review; quality required rechecking its 300-second timestamp after source preflight and before every move. The primary correction writer declined on a role conflict without touching files; the designated backend fallback applied only four guard lines and two regression tests. Parent reran 121 core plus 73 toolkit tests, 4/4 correction lines covered, with final quality PASS and focused security PASS. Final runner SHA is `a9487ef7d8b69cacc63b9c3118b02a6d8801eb47f8e8ca4a67229175e716a3de`, tests `b43bc2849a14b2b0663f8c20ec3650d32efe62845e6fe586f87cc97f6d0c6e6a`, README `a92229393eeaeb85260e4a8b0e248a088e321bcb2b508057717c381e4ec60eae`; Make remains `bb406c646683e9624dc1e3df6b3bf337ee6370fca01a265b9411eed909f45ca7`.
- **Approval:** No user-facing requirement changes; this correction enforces the already approved upload, move and sync order against the native contract. No new provider request or broader access is authorized.
- **Resolution:** Corrected source gate accepted before any actual move, with preserved paid state and frozen inputs.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-31T01:52:16Z: original moves independently confirmed

- **Event:** Phase 3 complete for the approved 197-source subset, with three original exceptions retained.
- **Planner prediction:** No-clobber moves preserve bytes and metadata; failed/unknown/rejected originals remain unverified, and all moves precede sync.
- **Subagent claims:** None for live work; these are parent-owned functional verification runs of the delegated, reviewed toolkit.
- **Orchestrator finding:** Fresh native read-only snapshot at `01:50:38.495Z` contains exactly 60 old RAWs, 197 completed inbox sources and two uploaded unknowns, no pending operation/outbox. All 197 source/accepted-intent SHA and byte pairs match the frozen cohort; both unknown jobs remain without lease or scheduled retry. The gated move command completes with 197 moved and three retained.
- **Independently verified facts:** Parent independently hashes all 200 original locations after moves and every prior 60 verified original. All hashes/lengths match. Non-verified PDF count is 835; verified PDF count is 257; verified Markdown remains 60. Success sources are absent from non-verified; the three exceptions remain there with matching hashes and no new destination file. The actual move-journal phase runs from `01:52:10.222728Z` through `01:52:16.566499Z`; prerequisite native source reads occurred before that interval.
- **Decision and impact:** Source-location requirement is complete; neither unknown OCR nor rejected upload was retried, moved or relabeled. A current scope snapshot is still needed before the unfiltered native sync.
- **Next action:** Refresh scope/retention proof and submit the one approved sync.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-31T01:54:00Z: single native sync accepted

- **Event:** Native kind-sync submission accepted exactly once.
- **Planner prediction:** Existing catalog is reused; only the 197 newly eligible sources enter inbox processing, and outbox is empty.
- **Subagent claims:** None.
- **Orchestrator finding:** Fresh read-only native scope at `01:53:27.748Z` and the local scope check both prove 259 source records, exactly 197 eligible inbox IDs, 60 prior RAWs, two unknown uploaded IDs, no outbox and no pending operation. The reviewed start-sync command rechecks these identities and local move receipts before its sole POST.
- **Independently verified facts:** Accepted operation is `wop_01M67TNH2T3E0EH8W8MTT4W2JH`, expected subset 197, single_sync_only true. Paid source IDs, original upload idempotency keys and both unknown statuses remain unchanged. The exact native operation start/finish times will be taken from the final snapshot, not inferred from this checkpoint heading.
- **Decision and impact:** Proceed read-only to terminal; no second sync, repair run or paid replay is authorized by an observation failure.
- **Next action:** Observe, independently verify final sources/catalog/original downloads, reconcile new costs and report exceptions.

#### Checkpoint 2026-10-31T02:28:01Z: terminal failure and retention reconciled

- **Event:** The sole sync is terminal failed; the user objective remains blocked for 113 sources, not automatically retried.
- **Planner prediction:** Scope and paid checkpoints remain stable even if providers fail; preserve precise failure evidence and originals.
- **Subagent claims:** No operational target verification was delegated. The optional documentation fallback returned HTTP 402 and did not write its proposed extra files.
- **Orchestrator finding:** The native canonical ledger identifies a single failed Terra leader invocation with http_402 at ordinal 85. All 113 unsucceeded inbox outcomes are deferred with wiki_orchestrator_unavailable, rather than 113 OCR or semantic classification failures. The runtime remains healthy with the same model mix.
- **Independently verified facts:** Native read-only terminal snapshot, owner operation/source/catalog verification and the produced report agree on 84 indexed, 113 deferred, 49 new categories, 35 reuse assignments and USD 6.797690922000 known cost. Source layout is 144 RAW, 113 inbox and two uploaded unknowns; old 60 RAWs are preserved. Parent rehashes all 260 local originals and confirms 197 moves, three unchanged retained originals and no verified Markdown change. All 84 new downloadable RAW originals pass native download hashes. Owner verification is false, with expected 257 RAWs versus actual 144 and 113 lifecycle-protected originals unavailable for download. Private report and CSV counts/modes are consistent, and no local runner remains.
- **Decision and impact:** Preserve failed terminal state and paid IDs. Do not weaken verification, lower its target to 84, change models, repair provider billing, run another sync or replay OCR. Keep the plan blocked pending external billing resolution and separately scoped residual recovery.
- **Next action:** Deliver the partial outcome, exact billing blocker and existing protected report/exception artifact paths to the user.

### Variation V-003: user-authorized residual-only recovery after top-up

- **Baseline reference:** Phase 4 single-operation boundary and the external billing blocker recorded at the first terminal failure.
- **User approval:** The user states OpenRouter is recharged and functioning and explicitly requests proceeding, answering the earlier offer to process only the 113 residual sources. This authorizes one new native sync with a fresh operation/key, not replay or mutation of the old failed terminal.
- **Discovered evidence:** At `2026-10-31T18:50:41.863Z`, parent owner/workspace-scoped read-only native observation confirms exactly 113 completed-conversion inbox IDs matching every old deferred ID, 144 already indexed RAWs, two unchanged uploaded unknowns, 97 categories, two prior terminal operations and no active operation/outbox. Chezmoi and Git fast-forward checks pass; alpha remains `62f78b1`. Three previous Markdown trace changes remain preserved.
- **Decision:** Accept recovery scoped exclusively to the 113 residual sources. No original uploads, OCR, local moves, provider/account/model changes, new workspace or broader paid pilot are authorized. No immutable prior state or operation is reset. A new private recovery directory keeps state, cost, timing and failure receipts separate.
- **Scope and downstream impact:** Prepare a small adapter around the pinned accepted client and operation normalizer, not another corpus-upload or move framework. Before the sole new POST prove exact eligible IDs and absence of foreign pending work; after terminal verify 257 RAW references if all 113 succeed, preserving previous 144 and both unknowns. Use one fresh idempotency namespace. Unknown request outcomes remain non-replayable.
- **Accounting caveat:** Directly inspected `SourceSummaryService` and queue snapshots show checkpoints are operation-file scoped, with no automatic cross-operation copy. The first residual source had completed classification, summary and proposal work before the previous leader HTTP 402; native recovery may generate those again on the new assignment. Preserve previous paid evidence and report any new cost separately and cumulatively; do not claim no inference repeats or copy/reset checkpoints to avoid native policy.
- **Approval:** Explicit user instruction after top-up. Provider availability will be observed during the actual approved workload, without standalone paid probes.
- **Resolution:** Native residual baseline verified; adapter preparation, gates and live recovery pending.

### Connectivity interruption checkpoint 2026-10-31

- **Event:** The backend preparation delegation was interrupted, and the user reports losing Internet connectivity. This is not a provider/implementation failure authorizing fallback.
- **Independently verified facts:** The recovery directory contains only the earlier read-only native-resumption-baseline.json, with no adapter, recovery state, submission intent or new operation receipt. The previous paid state is byte-identical at SHA `7e5876fdac2cd9f10762135c2c157410cb90e7159955208b9a0852b9f2d4d1fb`; its last terminal remains 84 succeeded and 113 deferred. No new operational command or local batch worker ran.
- **Decision:** Preserve the interruption and checkpoint. Do not retry the unchanged interrupted delegation or fall back automatically. No source upload, OCR, original move or new sync has occurred in the resumed scope.
- **Next action:** Ask whether to resume now; reconstruct and refresh scope before the next authorized mutation.

### Resumption confirmation 2026-10-31T20:14:46Z

- **User approval:** The user explicitly answers `y` to resuming the 113 residual sources after the connectivity interruption. The interrupted delegation is not treated as a provider failure or an automatic fallback.
- **Independently verified facts:** Chezmoi update and Git fast-forward checks pass, alpha remains synchronized and the prior paid state retains SHA `7e5876fdac2cd9f10762135c2c157410cb90e7159955208b9a0852b9f2d4d1fb`. The private recovery directory still contains only the read-only native baseline, with no implementation, submission journal or new operation.
- **Decision:** Proceed with newly authorized, bounded adapter preparation, preserving all earlier uploads, OCRs, originals and terminal evidence. The earlier four-domain discovery and native-contract analysis remain applicable; refresh target metadata before the single new sync.
- **Next action:** Specialized backend implementation, independent tests/review, native scope refresh and one residual-only operation.

### Implementation handoff 2026-10-31: backend member changed by user request

- **Event:** The user interrupts the slow C preparation and explicitly requests another backend member. C is terminated before handoff; this is a user-requested routing change, not automatic fallback after cancellation.
- **Independently verified facts:** The recovery directory still contains only native-resumption-baseline.json; no partial Python, test, state or submission file exists. Prior state/report/manifest SHA values are unchanged, and no local recovery worker or new sync exists.
- **Decision:** Assign the bounded residual adapter to backend-dev-b, not C or a general agent. Preserve the read-only native baseline and all previous paid state; there is no rejected partial code to clean up.
- **Next action:** Minimal implementation with reused pinned primitives, independent verification and gates, then exact residual-only native sync.

### Recovery implementation and acceptance checkpoint 2026-10-31

- **Event:** Backend-dev-b completed the new private residual adapter after the explicit user routing change. No partial C code existed and no automatic fallback after cancellation was used.
- **Planner prediction:** One fresh native sync for the exact 113 residual IDs, without source uploads, OCR, local moves or old-terminal replay.
- **Subagent claims:** The new adapter reuses the pinned client/operation helpers, validates all old paid-input hashes, gates the fresh metadata proof, journals intent before its sole POST and verifies exact source/catalog outcomes. No live call occurred during preparation.
- **Orchestrator finding:** Read all 902 source lines, 771 test lines, Make extension and README. Reused-helper, workspace, old outcome, source and category bindings are explicit. Parent root-Make passes 121 core, 73 prior helper and 25 new tests. New executable coverage is 644/696 statements with 90% branch-aware coverage. Independent quality and focused security verdicts are PASS. Non-blocking local-owner pin-read race, inherited credential mode behavior and hand-tampered state URL metadata limits are recorded, not broadened into target changes.
- **Independently verified facts:** Accepted package pins are runner `e79091aa3c62e69d875814f306e6c04add0fefc8b9193c0f024d74103b92a9b3`, tests `bfffda793debfbe63d81013a1898a16ca24a40adabb6e1171859831038208c1d`, Make `84b10beb70577677f16fee8ee82c80488a38331049b0f03b2815495fb8d1bcbb`, README `64a0a96b6e1d8e90731a6c4dda8aad48335300c91a28ec7947359c5ea672398d`. Fresh native scope at `21:10:16.257Z` contains the same 259 source IDs, 113 eligible inbox IDs, 144 RAW IDs, two unchanged unknown jobs, 97 categories, two terminal prior operations and no foreign pending work. Private prepare/preflight does not read credentials or callback. The start command validates fresh owner source metadata and proof age before its single durable POST, accepting `wop_01M69WTP4Q1SW4CJEZNWT0BHEN` for exactly 113 sources.
- **Decision and impact:** Advance the recovery quality cursor and observe read-only. The original 200-file upload, OCR, moves, failed terminal, report and audit remain immutable. No model, account, infrastructure, application or schema change was made.
- **Next action:** Native terminal/source/catalog/cost reconciliation.

### Recovery progress checkpoint 2026-10-31T21:27:40Z

- **Event:** Native read-only observation establishes 42 succeeded, one running and 70 pending residual source assignments, with no failed or deferred source. Provider invocations show 197 completed and three submitting at the snapshot.
- **Decision and impact:** The authorized workload is progressing after the reported top-up. An observation deadline stops only the client observer; it is not a failed sync and does not authorize another POST. Continue GET-only polling of the same operation.
- **Next action:** Await terminal; do not re-upload, retry OCR, move originals or create another operation.

### Recovery terminal checkpoint 2026-10-31T21:28:15Z: new backend blocker

- **Event:** The one authorized recovery sync terminated failed after 42 successes; 71 sources are deferred with internal_error. No subsequent operation was submitted.
- **Planner prediction:** Exact residual membership and honest partial-failure accounting, without re-upload, OCR, moves or terminal replay.
- **Subagent claims:** None for live execution; parent-owned native/owner verification only.
- **Orchestrator finding:** Native chronology and the original metadata identify the first affected source as recovery ordinal 43, wsrc_01M67DMDFWGN4ZV9BBYA27R6N2, AutoCad_Simple.pdf, one page and 3015 original bytes. Classification and authoritative summary completed, then all three proposers and both Terra calls completed before the backend error. The remaining 70 were deferred before classification. No new provider failure or HTTP 402 is recorded.
- **Independently verified facts:** The operation started at 21:11:12Z and finished at 21:28:15Z, 1023 seconds, 17m03s. Native audit contains 201 completed, priced model invocations; exact canonical sum USD 7.821879098000 agrees with the public projection. Owner verification correctly remains false: expected RAW 257 versus observed 186; 42 new original downloads match hashes and 71 non-RAW sources are retained as unprocessed rather than downloaded through a forbidden lifecycle. All previous 144 RAW references and 97 category IDs remain preserved; 22 categories are new, 119 total. The 42 new indexed sources have 20 reuse assignments: 19 into pre-recovery categories and one within a newly created recovery category. Global source layout is 186 RAW, 71 completed inbox and two uploaded unknowns.
- **Decision and impact:** The reported top-up allowed paid processing; the remaining blocker is a distinct internal backend error, not demonstrated credit exhaustion or 71 semantic errors. Bounded logs expose only internal_error and no concrete underlying exception. Do not speculate about a SQL, filesystem, category-name or model cause. Stop additional paid attempts pending diagnosis/repair authorization.
- **Next action:** Deliver partial recovery results and existing protected report/audit paths. Original 200-file artifacts stay immutable and all 260 local original locations have matching frozen hashes.

### Latest recovery outcome and evidence

The historical first-attempt outcome below remains preserved. The latest result is an additional 42 indexed sources, bringing the new batch to 126/197 indexed and leaving 71 eligible sources. The workspace contains 186 RAWs including the previous 60. All 197 OCR-successful local originals remain verified; the two unknown OCRs and one rejected upload remain non-verified, unchanged. No original was re-uploaded or moved, and no OCR was repeated during recovery.

| Recovery metric | Verified result |
| --- | --- |
| New operation | wop_01M69WTP4Q1SW4CJEZNWT0BHEN |
| Eligible / succeeded / deferred | 113 / 42 / 71 |
| Error code | internal_error, first at ordinal 43 |
| Time | 1023 s, 17m03s |
| New categories / total | 22 / 119 |
| Reuse assignments | 20, including 19 into prior categories and one within recovery |
| New provider invocations | 201, all completed and priced |
| Recovery known USD | 7.821879098000 |
| Combined two-sync known USD | 14.619570020000 |
| Complete monetary grand total | unavailable: old 199 OCRs and failed first-run Terra observation remain unpriced |

Recovery component costs are Terra USD 5.181319250000 for 46 calls, DeepSeek 0.436497448000 for 23, Mistral Large 1.043081900000 for 23, Haiku 0.790095700000 for 23, Decisions 0.284654800000 for 43, and ScaleDown 0.086230000000 for 43. They are provider-reported canonical observations, not added twice to the public projection. The one previously partially processed residual could incur fresh operation-scoped inference, as disclosed in V-003; no cross-operation checkpoint reuse is falsely claimed.

Private recovery artifacts are under `tmp/wiki-recovery-113-20261031/`: report.json, state.json, native-terminal-audit.json, fresh preflight proof and observer/check logs. The older tmp/wiki-batch-200-20261030 state/report/manifest/audit hashes remain unchanged. Owner checks verify 42 new RAW downloads and exact partial category/reference accounting; the desired all-113 result is not marked successful. Webhook snapshot contains 43 pending events and 149 HTTP-429 attempts; delivery/signature verification remains unconfirmed.

The recovery adapter remains unchanged after its pre-live quality/security PASS; parent tests pass 219 cases (121 core, 73 previous helper, 25 recovery), covering 644/696 executable statements with 90% branch-aware coverage. Generated output and parent-owned Markdown tracking have executable tests/coverage N/A, with independent exact sums, native/public comparisons, source-set and hash/mode checks. No local batch worker, second recovery sync, application patch, model/account change, terminal reset or publication was performed.

### Variation V-004: user-approved backend diagnosis and least-privilege repair

- **Approval:** The user explicitly answers `y` to analyzing and correcting the new backend internal_error before another 71-source attempt. This authorizes diagnosis and a bounded source correction, not implicit production SQL, schema changes, model changes or paid replay.
- **Baseline reference:** Phase 4 failure accounting and the new backend blocker at AutoCad_Simple.pdf.
- **Independently verified facts:** On resumption at 22:37 UTC, Chezmoi and Git sync pass; default/current alpha remains 62f78b1 with only previous trace changes. Recovery state/report/audit pins are recorded in the new ignored status snapshot. Parent reads the managed leader, worker, queue, reported-problem code/tests, internal dispatcher, lifecycle/catalog services and canonical grant runbooks.
- **Root-cause evidence:** Native wiki_file_attempts for the affected file records failed `managed_inbox_reported_problem` at 21:28:01Z, with no mutation intent and no RAW reference. This corrects the earlier category-creation hypothesis: the leader chose report_problem. Actual role envai_aaas_go_alpha has UPDATE/SELECT on wiki_operation_files including error_message, and that column is text. It has neither table SELECT nor any SELECT on wiki_category_entries.workspace_id, target_id or type. Queue.SetFileReportedProblem's NOT EXISTS guard reads exactly those three columns. An untyped PostgreSQL permission failure there propagates to Worker.Process, which defers the remaining pending/running files as internal_error. An independent read-only code analyst confirms this path and the omission in all three grant runbooks.
- **Decision:** Preserve the RAW-not-exists safety predicate, owner/workspace/lease/fence checks, reported-problem limits and no-replay policy. Prove the failure with a restricted local runtime role, then grant only SELECT(workspace_id,target_id,type) in canonical provisioning instructions and verify that message persistence succeeds without table-wide SELECT or extra writes. No engine/schema/prompt/model change is currently indicated.
- **Scope and downstream impact:** Envai repository only: focused deployment/usage runbook corrections and a PostgreSQL regression using synthetic local fixtures. Production remains read-only during diagnosis. Because the cause and minimal repair are now concrete permission/config mechanics, use one backend writer, not an architectural race; backend-dev-c remains excluded by the user. Reuse local pinned container tooling rather than introducing dependencies or touching production data.
- **Resolution:** Missing permission and incident path independently verified; local failing/passing regression, canonical correction and applicable reviews are pending. Exact production SQL requires the operational approval workflow before application.

### Permission diagnosis checkpoint 2026-10-31: actual-role SQLSTATE confirmed

- **Event:** Root cause proven with the actual deployed Go role without changing data or privileges.
- **Source/task boundary:** The backend implementation member declined the new source/test task because it selected a nested-orchestrator workflow; no partial code or test exists. C remains user-excluded and no general or unrelated role was used to implement that code task. The finding instead resolves to a production runtime-permission operation, so the task naturally switches from code orchestration to the more specific infrastructure-operator role. No Go/PHP application or test code is transferred to the operator for direct implementation.
- **Operational discovery:** The operator reads active SSH aliases and the selected cluster entrypoint INFRA context, verifies current control-plane placement on worker-6 and gateway on worker-4, then identifies the exact envai-api PostgreSQL container on h-sp-db1 by its configured host port 5415. The control-plane owner cannot SET ROLE and that safe read-only attempt is recorded as inconclusive rather than a catalog test.
- **Independently verified facts:** On h-sp-db1, the configured PostgreSQL administrator connects to envai_aaas_alpha and verifies owner envai_aaas_laravel_alpha. Inside BEGIN READ ONLY, SET LOCAL ROLE envai_aaas_go_alpha succeeds and SELECT current_user confirms that role. The exact scoped SELECT/NOT EXISTS catalog guard then fails with SQLSTATE 42501; connection close rolls the transaction back without a commit. This is an actual deployed-role permission reproduction, not an executed local regression or a production UPDATE.
- **Decision:** No application image/code/schema fix is indicated. Preserve the existing queue guard and add only column SELECT(workspace_id,type,target_id). Production permission changes remain gated by the infrastructure command-consent contract. The separate local test implementation remains unperformed and is not claimed as passed.
- **Canonical source correction:** The operator makes only minimal Markdown changes in docs/self-hosting/deployment.md, docs/execution-usage-recovery.md and docs/envai-aaas-postgres-redis-deployment.md, documenting the narrow required grant, why it is needed and checks denying broader reads/writes. These are non-executable runbook changes, not a code implementation fallback. Markdownlint and git diff --check pass. Executable tests and delta coverage are N/A for this documentation-only correction; no automatic code or security gate is run on pure Markdown. All paid state/report/audit hashes remain unchanged and no test container was started.
- **Next action:** Ask consent for one additive GRANT transaction, verify the three column reads, keep description/table-wide reads and writes ungranted, and rerun only the harmless guard query in read-only mode. A later paid 71-source sync remains a separate operational step.

### Grant application checkpoint 2026-11-01: narrow repair committed and verified

- **Approval:** The user answers `y` to the displayed exact SSH/psql transaction on h-sp-db1, container 0876ec0f4e1e, database envai_aaas_alpha. The consent excludes a new sync.
- **Pre-change verification:** The database and owner are correct, runtime role exists without superuser, all three required column SELECT privileges are absent, and broader table/description reads plus catalog INSERT/UPDATE/DELETE are denied.
- **Applied operation:** The exact approved transaction commits only GRANT SELECT(workspace_id,type,target_id) ON public.wiki_category_entries TO envai_aaas_go_alpha, with a 2-second lock timeout. No row data, schema structure, service specification, image, model, account key or terminal snapshot changes. No restart or deployment occurs.
- **Independently verified facts:** Effective column reads are true, while table-wide SELECT, description SELECT, catalog INSERT/UPDATE/DELETE and schema CREATE remain false. In a fresh BEGIN READ ONLY transaction, SET LOCAL ROLE confirms envai_aaas_go_alpha and the identical scoped NOT EXISTS guard now returns true, where it previously raised 42501. EXPLAIN FORMAT JSON of the full guarded UPDATE succeeds without ANALYZE, so no UPDATE is executed; the verification transaction rolls back. This confirms permission coverage, not a paid indexing result or synthetic local regression.
- **Post-change scope:** At 00:08:22Z, native read-only counters show 186 preserved RAWs, exactly 71 completed eligible inbox sources, no outbox, no active operation and two unchanged outcome_unknown OCR jobs without lease/retry. No source, OCR or sync was replayed.
- **Runbook maintenance:** The selected manager INFRA.md is maintained in place with the exact column grant and before/after verification boundaries; SHA bdf1a8a2c7f6e1e3d9d0eae99c439b39f5c29a4ecab2b9090997ae1971c99ae7. Canonical local grant documents already contain the minimal correction. Source code and test files remain unchanged; tests/coverage N/A for these non-executable documentation/ACL operations, with actual role/guard/plan checks performed instead. The earlier local-test delegation failure is preserved, not bypassed into direct application-code editing.
- **Decision and impact:** The missing-permission defect is repaired without widening the catalog data surface. A legitimate report_problem may still fail one document; the corrected path should persist that typed owner-visible outcome rather than abort unrelated files. This operational fact is not proof all 71 documents are indexable.
- **Next action:** Ask separate finite paid-sync consent and only then execute the 71-source business-flow verification.

### Seventy-one-source consent and acceptance checkpoint 2026-11-01

- **Approval:** The user answers `y` to exactly one new paid sync on api-alpha.envai.it, same workspace, key wiki-recovery-71-20261101-sync-v1, without uploads, OCR, original moves, or reprocessing 186 RAWs. The operator performs all API actions and target verification directly; no subagent is delegated target access.
- **Preflight evidence:** Fresh scoped native metadata at 00:14:31.542978Z matches exactly the 71 deferred IDs from the previous immutable terminal, all completed/inbox/pending. It also confirms 186 existing RAWs, two unchanged uploaded unknowns, 119 category IDs, no active operation/outbox and the repaired three-column grant. The actual execution container is healthy with zero restarts and the same four configured models.
- **Applied operation:** A new private manifest and intent journal in tmp/wiki-recovery-71-20261101 bind the approved key, old-state hash, exact expected source IDs, category IDs and earlier RAWs. The operator reuses the reviewed hash-pinned HTTP/client/normalization/private-write primitives, revalidates owner metadata and proof age, fsyncs intent before the sole POST and never invokes old start/upload/OCR/move phases. Operation wop_01M6A7CYA5T7HD8K9T2C1CR7ZA is accepted for 71 sources. No previous state or operation is reset.
- **Progress evidence:** Native operation-file metadata confirms AutoCad_Simple.pdf, ordinal 1, failed with managed_inbox_reported_problem and a non-null owner message. Other sources have 35 succeeded, one running and 34 pending. This proves the previously failing report persistence now works and processing continues past the document. A client observation deadline is not a second POST or server cancellation.
- **Decision and impact:** Permission repair is confirmed in the actual business path. Preserve the legitimate per-document problem as an exception, not an internal backend failure or a basis for automatic paid replay. Source and test code remain unchanged during this operational phase.
- **Next action:** Observe the same operation to terminal and verify success/failure subsets, original downloads, catalogue preservation, problem message and exact cost totals.

## Closure evidence

### Final outcome

The authorized local relocation is complete, but the native sync is not successful. Operation `wop_01M67TNH2T3E0EH8W8MTT4W2JH` started at `2026-10-31T01:54:57Z` and ended failed at `02:25:51Z`, a native duration of 1854 seconds, 30m54s. Exactly 84 sources succeeded and 113 were deferred with `wiki_orchestrator_unavailable`; outbox is skipped_empty with zero selected sources. Existing 60 RAWs are preserved, giving 144 indexed RAW sources, not the intended 257.

The decisive ledger row is `ainv_01M67WDFJ3SF1G0BD60THRBZ8W`: provider openrouter, requested model openai/gpt-6.1-terra, managed_inbox_leader, failed `http_402` at `02:25:29Z`, resolved model and canonical cost null. Its source is ordinal 85, `7VDYUYI25N4D4JRD7SKH4HJVX7GYRRFJ.pdf`; the following 112 sources were not classified before the batch was deferred. HTTP 402 establishes a billing/payment eligibility rejection, not a semantic category failure. The runtime ledger does not preserve the provider error body, so a specific exhausted balance versus key/reservation limit is not independently certified.

| Metric | Observed result |
| --- | --- |
| Selected originals / source POSTs | 200 / 200, once each |
| Accepted uploads / validation rejections | 199 / 1 |
| Completed OCR / unknown OCR | 197 / 2 |
| Native completed OCR pages | 1388 |
| Originals moved / retained | 197 / 3 |
| New indexed / deferred | 84 / 113 |
| Existing indexed preserved / total RAW | 60 / 144 |
| Existing categories / new categories / total | 48 / 49 / 97 |
| Successful new-category assignments / reuse | 49 / 35 |
| Reuse into pre-existing / within-batch categories | 23 / 12 documents |
| Distinct categories reused by the new indexed subset | 25 |
| Team file attempts / actual category creations | 50 / 49 |
| Operation invocations | 420, 419 completed and one failed |
| Separate OCR invocations | 199, 197 completed and two unknown |
| Current-batch known cost | USD 6.797690922000 |
| Unpriced invocations | 200: all 199 OCRs plus the failed Terra call |

| Component | Calls | Known USD |
| --- | --- | --- |
| Terra leader | 100, including one failed | 4.192480250000 |
| DeepSeek proposer | 50 | 0.423046132000 |
| Mistral Large proposer | 50 | 1.157745400000 |
| Haiku proposer | 50 | 0.640528700000 |
| Luna Decisions | 85 | 0.300886800000 |
| ScaleDown summaries | 85 | 0.083003640000 |

Native canonical and owner projections agree exactly; no old cost or duplicate native/public total is added. All 200 resource scopes remain price-pending, so the complete monetary total remains unknown. Classification ran for 85 files, 50 new_category and 35 assigned; only 49 actual new categories were created before the failed leader response. The partial 84-source result cannot establish classification accuracy or overall quality for the original 200.

All 197 moved PDFs and the three retained PDFs were rehashed after the terminal, together with the previous 60 verified PDFs, and all 260 match their frozen identities. Local counts remain 835 non-verified PDFs, 257 verified PDFs and 60 untouched verified Markdown files. The two unknown OCRs and the MIME rejection remain exactly the three previously approved exceptions. The 113 sync-deferred originals remain in the verified folder because their OCR succeeded; they are not OCR failures.

Owner verification explicitly fails, as it should: expected RAW 257 versus observed 144. It checks all 84 downloadable new RAW originals by SHA; the 113 non-RAW sources return the native source_unavailable boundary and are recorded unavailable, not bypassed or relabeled as OCR failures. Existing categories and old RAWs are preserved. `failures.csv` has 116 exception rows: two unknown OCRs, one validation rejection and 113 sync deferrals.

Protected evidence is retained in `tmp/wiki-batch-200-20261030/report.json`, `documents.csv`, `failures.csv` and `native-terminal-audit.json`, with scoped native receipts, move journal and offline-check evidence. No additional Markdown/model/category export was produced: the primary documentation member remains unavailable under the session routing rule and the fallback returned HTTP 402 with `limit_source=openrouter_credits`; no alternate role was used to evade that failure. This optional documentation failure is separate from the already verified product-runtime 402 and does not prove the same provider-account identity.

At native snapshot `02:28:01.681Z`, 85 webhook events remain pending with 286 HTTP-429 delivery attempts; delivery and signature success are not claimed. Post-run execution remains healthy with zero restarts/OOM and the approved four-model mix. No local runner remains, and no second sync, original re-upload, OCR retry, model fallback, server repair, budget change, deletion, cancellation or publication was performed.

### Quality and security evidence

All applicable executable slices were independently tested and gated before live use. The final native-contract helper correction passes parent root-Make 121 unchanged core plus 73 toolkit tests, with 66/66 receipt lines and 4/4 final freshness-guard lines covered. Whole-module statement coverage is 1633/1834, 89.04%, with 85.93% branch-aware coverage. Final quality and focused security verdicts are PASS on runner `a9487ef7d8b69cacc63b9c3118b02a6d8801eb47f8e8ca4a67229175e716a3de` and tests `b43bc2849a14b2b0663f8c20ec3650d32efe62845e6fe586f87cc97f6d0c6e6a`. Receipt/retention scopes, callback/credential isolation, no paid replay, no-clobber moves and source/destination inode/hash proof remain enforced. Earlier rejection/correction evidence is preserved above.

Generated operational data and Markdown updates have executable tests/coverage N/A, with exact native/public amount reconciliation, source-location hashes, source and exception counts, original downloads, private modes, static Markdown/link checks and diff checks. Passing helper gates does not convert the observed failed live sync into success.

### Operation record

The existing [classification operation record](../operations/2026-10-19-single-document-decisions-classification.md) receives a concise dated update linking this living plan and recording the external billing blocker. The task remains blocked on the 113 residual sources; preserve terminal paid checkpoints and request a separately scoped recovery only after billing eligibility is restored.
