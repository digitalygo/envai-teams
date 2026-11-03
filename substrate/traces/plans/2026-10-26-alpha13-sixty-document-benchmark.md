---
document_type: mycelium-plan
plan_id: 2026-10-26-alpha13-sixty-document-benchmark
status: completed
created_at: 2026-10-26
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-26T00:07:40Z
last_updated_at: 2026-10-26
---

# Repeat the sixty-document benchmark on alpha.13

## Current execution snapshot

- Status: Benchmark execution and independent verification completed, with an application failure: 60 uploads and OCRs completed, 36 inbox files succeeded and 24 were deferred. No retry or repair followed. Full protected reports are ready.
- Baseline identity: 2026-10-26-alpha13-sixty-document-benchmark, version 1.
- Execution baseline: Envai Teams default/current branch alpha, clean at 36489c47a4c3e4c874f9f3a793432d3ad06b3d3d after fast-forward synchronization. Sibling deployment source and all old benchmark directories are read-only.
- Active phase: Phase 4 closed; report handoff only.
- Last verified checkpoint: Single operation wop_01M5V1JAV8021PMD168FM4YFQC terminal failed at 03:11:38Z, 36 succeeded/24 deferred. Native and owner API costs match USD 18.373616760000 for 218 priced calls; all 60 OCR calls remain unpriced. Independent public verification matches 36 downloadable originals and 36 visible RAW entries, while native storage retains 37 physical links.
- Last successful checks: Parent root-Makefile runs pass 121 unchanged core, 24 launcher and 11 continuation tests, zero skips; launcher 235/243 and continuation 246/295 executable lines covered, with independent quality/security PASS before live mutations. Final local preflight re-verifies every original hash. Owner verification matches the terminal snapshot, 36 original downloads and the complete visible catalog; parent independently checks all 60 detailed rows, category occupancy, 61 scopes and exact cost sums. No application delta or active local task runner remains.
- Open blockers: None for report delivery. Application deferrals and unknown OCR prices remain unresolved. Diagnosis/repair or another paid operation requires a separate scope; no successful full-corpus indexing is claimed.
- Required approvals and gates: The user-authorized finite sixty-document/one-inbox workflow is complete. All new executable glue passed parent-run offline tests, at least 80% changed-line coverage and independent quality/security judgments before its live use. No monetary cap was specified or old unlimited-spend consent inherited. Production repair, credential changes, another inbox, speculative paid probes and uncertain client replay remain unauthorized.
- Next action: Deliver report.md, exact costs, timings, category/reuse data and failure limitations. Preserve the workspace, originals and evidence; do not start another operation or repair services.

## Planner baseline

### Problem statement

Repeat the same sixty original PDFs in a genuinely new workspace on the user's newly deployed version. Measure acquisition, conversion and indexing timing, exact known provider consumption and unpriced scopes, category creation and reuse, category occupancy and names/descriptions, classifier/summary/leader/proposer calls and observed failures/retries, and owner-visible reported problems. Compare against alpha.11 without claiming a controlled causal result when models, OCR or upload concurrency differ. Preserve old workspaces, originals and private artifacts.

### Research and evidence

- The [related operation record](../operations/2026-10-19-single-document-decisions-classification.md) records the historical alpha.11 workspace, 60 successful OCRs/summaries, 59 RAWs, 56 newly created categories, three existing-category assignments, 57 team runs and incomplete monetary pricing.
- The frozen corpus digest is bda1fe9cf51e5dbfa811d72f9d7548fcd24cf0e21f60c2cd170d4051d7c9bab3, with 60 files, 17,961,862 bytes and 666 manifest pages. The user-preserved files are now under /var/home/luca/Documents/test-documenti-envai/verificati-pdf; no folder restoration or local OCR is needed.
- The existing tmp/wiki-load-60-20261019/wiki_load_runner.py has seven separately callable phases, protected atomic state, strict native HTTPS/contract acknowledgement and identity checks, a no-replay mutation journal, and Decimal scope aggregation. Keep its reviewed bytes unchanged. Its defaults point to old paths/names, four upload workers and a 180-second upload timeout, so a fresh isolated binding is required.
- Read-only deployment source currently pins alpha.13 and names proposer models moonshotai/kimi-k3.1-pro, anthropic/claude-sonnet-5.5 and google/gemini-4-argon, with supervisor openai/gpt-6.1-sol, classifier openai/gpt-6-luna-decisions and summary scaledown/summarize. These source values are not proof of the active deployment and must not be overwritten with the prior three Luna defaults.
- Applicable infrastructure and auth/isolation directives require scoped ownership, durable paid intents, metadata-only usage/events/spool, explicit unknown prices and no ambiguous paid replay. No wiki-specific EXP exists. Image-generation directives are not the governing contract for wiki ingestion.
- The original [repeat plan](2026-10-16-repeat-sixty-document-ingestion.md) is historical and remains blocked for its own old workspace. The [completed proposer plan](2026-10-25-inbox-category-proposal-team.md) proves implementation and local gates, not deployment readiness. This new run needs its own immutable identity and ledger.

### Hypotheses, decisions, and rationale

- Medium+ operational scope: live application mutations and provider spend are irreversible. Use one live operational writer, never a race. Keep all new private artifacts under tmp/wiki-load-60-20261026-alpha13 with mode 0700/0600. No other repository is modified.
- Fresh workspace name and idempotency namespace must bind alpha13 and this run. Do not clone old state or reuse prior workspace, source or operation IDs. Keep the historical receiver unchanged, read it only in process, and never print its capability-bearing URL.
- Verify the deployed image revisions, three actual proposer models, supervisor/classifier/summary, ready FFS/workers and new error_message schema before paid work. Native metadata observation uses read-only commands and PostgreSQL READ ONLY transactions; never query original or summary bodies or expose credentials, full environment, webhook targets or provider bodies.
- Reuse the unchanged runner with a minimal separately tested launcher that changes only run identity, protected paths, the validated moved corpus paths, serial upload concurrency and the upload timeout to 1200 seconds. This avoids the historical four-worker/180-second ambiguity pattern. Preserve manifest ordering and byte hashes. Record the changed upload concurrency when comparing timings.
- No automatic client mutation retry. Persist intent before workspace creation, each upload and the single inbox POST; stop on uncertainty, wrong identity/authentication, redirects or challenges. Observation windows do not cancel server work or authorize another submission. Server-managed retries remain part of the explicitly requested deployed workflow.
- Submit exactly one inbox only after accepted conversions are terminal and eligible sources are revalidated. Retain conversion failures without forcing a placeholder or manual OCR retry. Read-only observations may continue when deadlines expire, using the same durable state.
- New proposer invocations use purpose inbox_category_proposal and stable slot AgentIDs. Gather requested and served models, costs, duration, attempt/failure counts and reported problems through scoped native metadata plus public GET. Do not infer provider downtime from timeouts or model explanations.
- Compare every source and the final operation against the fresh binding. Count newly created categories from the initially empty catalog, reused assignments and successful RAW links separately. Preserve final category names/descriptions and occupancy; no target category count, forced merges or naming changes are part of the benchmark.
- Sum each latest distinct upload scope and the one operation scope with Decimal by currency. Separate known subtotal from complete total, priced calls from unpriced/pending calls and observed durations from cumulative concurrent-provider time. Native purpose/model aggregates reconcile to public scope projections, never add to them twice.
- No application or deployment edits, manual provider probes, key rotation, seeding, summary reset, old-workspace cleanup, commit or publication. New helper code follows deterministic and judgment gates before live mutations; an unchanged reused runner retains its prior review but its tests are rerun independently.

### Planned phases

#### Phase 1: verify readiness and fresh runner bindings

- Objective: Establish correct active deployment, identical sixty-PDF corpus, valid native access and safe isolated launcher.
- Planner predictions: New ignored launcher/config/tests/Makefile extension and read-only deployment evidence; no app, schema, model, origin or credential edits. The existing runner and old artifacts remain byte-identical.
- Proposed steps: Inspect read-only active versions/model whitelist/schema and availability; validate manifest and moved source hashes; prepare deterministic new paths/names and single-writer lock; rerun 121 original mocked tests and new glue tests; close quality and focused security before mutations.
- Predicted verification: Exact old-runner hash, all sixty membership/size/hash matches, fresh paths, serial timeout binding only for source POST, no redirects/retries, journal protection, no token or receiver output, at least 80% executable glue coverage, successful native authentication without side effects.
- Completion criterion: Parent independently verifies readiness, tests, exact source hashes and both applicable gate verdicts. Any readiness failure blocks paid work without repair.

#### Phase 2: acquire originals and observe conversion

- Objective: Create one new workspace and submit the exact sixty originals once, then observe conversion.
- Planner predictions: Protected fresh state with one workspace and at most sixty source submissions; serial requests and 1200-second upload timeout; no source mutations elsewhere.
- Proposed steps: Journal and submit workspace/upload phase once; inspect accepted IDs and identities; observe accepted conversions in bounded windows without explicit retries; record acquisition/conversion times and immutable originals.
- Predicted verification: No duplicate file IDs, original digest preserved, each submission intent reconciles to a deterministic result or explicit uncertain blocker, all accepted conversions reach terminal observation before inbox.
- Completion criterion: Each planned file has a deterministic outcome or the run is blocked with uncertain state preserved. No second paid pass is implicit.

#### Phase 3: run one inbox and collect live metadata

- Objective: Exercise the deployed three-proposer pipeline and collect detailed costs, category reuse, attempts and reported problems.
- Planner predictions: One inbox operation only, finite snapshot, unchanged classification and summary policy, configured mixed proposer models and server retry limits.
- Proposed steps: Revalidate eligible sources; journal/submit one inbox; poll public operation and scoped native progress read-only; retain timing, summaries' metadata only, model-purpose/AgentID invocation rows, classifications and categories, and reported-problem text only in protected owner-facing artifacts.
- Predicted verification: One operation bound to the new workspace, exact selected IDs, reconciled terminal file outcomes, distinct model/slot calls and metered retries, no client replay or RAW false success.
- Completion criterion: Verified terminal operation or explicit preserved in-flight/blocking state, never an invented successful result.

#### Phase 4: reconcile, compare and report

- Objective: Produce complete safe JSON/CSV/Markdown evidence and an honest comparison to alpha.11.
- Planner predictions: Generated protected reports, final public/native metadata and category catalog, source-file hashes, compact operation update linking this plan.
- Proposed steps: Reconcile public and native counts/cost scopes and time boundaries; derive category occupancy/reuse and per-model costs/calls/latency; inspect failure reasons; attempt native authorized original integrity and receiver verification only where permitted; state missing pricing or challenged channels without bypass.
- Predicted verification: Sixty CSV rows, exact Decimal addends and pending counts, no double counting, final categories and RAW links agree, preserved old artifacts/source hashes, no temporary resources or background operational writer left running after completion.
- Completion criterion: Independently checked outcome and limitations delivered, new workspace/documents retained, no unrequested cleanup, deployment or second run.

## Execution ledger

### Ledger rules

Only the orchestrator updates this plan. Append material decisions and independently verified facts; subagent claims alone do not close phases. Keep the baseline frozen and record deviations with approval state.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-26T00:07:40Z: new run scope and baseline established

- Event: User reports deployment and explicitly requests repeating the same sixty-document test in a new workspace with full metrics.
- Planner prediction: Reuse the preserved runner and corpus with fresh bindings; independently establish actual runtime readiness before paid work.
- Subagent claims: Four read-only locators identify historical plans, runner/tests and no wiki-specific EXP; source analysis confirms current purpose/AgentID changes and missing generic historical runner breakdowns. One directive locator over-selected image directives; those are not accepted as authority for this wiki run.
- Orchestrator finding: Existing source and docs provide the required wiki authority. The reviewed runner has the exact historical hash, but new paths/names and serial/long-timeout binding are necessary. Deployment source has the user's mixed proposer models, not three Luna models; active values need observation.
- Independently verified facts: Chezmoi exits zero; main checkout is clean/default alpha and synchronized at 36489c4. The new task directory does not exist. Sixty verified-PDF filenames are present at the discovered directory. No credential values, receiver URL, corpus bodies, API or SSH were read or used during discovery.
- Decision and impact: Prepare disjoint local binding and read-only runtime observation. The latest request authorizes this finite workflow, not inheritance of old unrestricted spend or speculative retries. No new monetary cap is invented.
- Next action: Native read-only preflight and local launcher verification, then inspect all evidence before workspace creation.

#### Checkpoint 2026-10-26: phase 1 readiness and corrected glue independently verified

- Event: Read-only native preflight, exact corpus verification, corrected launcher tests and both mandatory judgments are complete. No workspace or paid provider work has started.
- Planner prediction: Fresh bindings around the unchanged reviewed runner, safe input/output and authority checks before irreversible submissions.
- Subagent claims: Native operator reports healthy active alpha.13 services, OCI revision 36489c4, applied nullable error_message migration and the configured Kimi/Sonnet/Gemini mix; safe protected evidence is deployment-preflight.json. A broad implementation handoff initially refused due to role misclassification; a narrower explicit backend-worker handoff produced the local glue without changing app or historical files.
- Orchestrator finding: Parent inspected the actual native evidence and entire launcher. First new tests had three fixture defects, corrected only in test code. Quality identified a real receiver-capability logging violation even in protected files; V-001 records the logging-boundary correction, with no business/API change or actual receiver leak. Security and quality pass the corrected sources; no old verdict substitutes for the corrected package.
- Independently verified facts: Root Makefile local-check target passes 121 core and 24 glue tests. Corrected launcher covers 235/243 lines (96.71%) and 27/30 branches (90%); core covers 1159/1163 lines (99.66%). Launcher/test/mk/config/input hashes are d03cf7b6, d0cbd079, 6aaa8660, 7ad14f14 and c60900ee respectively, with full hashes in protected artifacts and reviewer evidence. Parent local-only and then authenticated native preflight both return exit zero; GET workspaces HTTP 200, contract probe 404 accepted by the existing reachable-surface check, all sixty original hashes matched, no state.json or workspace exists. Source originals and core are unchanged. The existing pooler is reported as PgDog, not changed by this benchmark; the FFS converter task/container timestamp discrepancy is recorded and will not be used as benchmark timing evidence.
- Decision and impact: Advance quality cursor to the corrected launcher package. The finite sixty-source/one-inbox workflow can start with one operator. Receiver/input capabilities remain only in necessary protected inputs/state; all log URLs and API-key patterns are redacted before write. Use client monotonic/phase and operation timestamps, not unrelated container ages, for timing.
- Next action: Exactly one fresh workspace/upload phase, then independent journal reconciliation and read-only conversion observation.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-26: first upload reconciled without a replay; untouched continuation verified

- Event: Workspace creation succeeded at 01:20:09Z. The first source POST returned HTTP 503 original_storage_unavailable after 61.318 seconds, and the client stopped with one uncertain and 59 unsubmitted rows. No inbox was submitted.
- Planner prediction: One workspace, sixty originals at most once, no uncertain client replay, scoped read-only reconciliation before further work.
- Subagent claims: Native READ ONLY audit reports the intent later became accepted at 01:23:22Z, with the same original SHA and size, one converted source and one completed Mistral invocation with unknown price. Three conversion-job claims correspond to one provider attempt, not three OCR calls. Scheduler recovery is consistent with the timeline but its exact actor is not proven; the original storage exception was normalized and the underlying cause remains unknown. No repair or repeat request occurred.
- Orchestrator finding: Parent inspected the actual protected native artifact and independently fetched the source through the authenticated owner API: HTTP 200, exact ID/workspace/name/11943 bytes, revision two, lifecycle inbox, conversion completed, indexing pending, one invocation with pending price. The first upload must not be repeated. The 59 never-sent requests remain within the original finite authorization.
- Independently verified facts: Current client state is exactly one failed_or_uncertain plus 59 not_submitted/no-intent rows, operation_id null. Parent root Makefile reruns 121 unchanged core, 24 launcher and 11 new continuation tests: 156 pass, no skips. New continuation covers 246/295 executable lines (83.39%); branch coverage 73/106 (68.87%) is separately stated, not substituted for line coverage. Fresh quality PASS and security PASS cover resume_uploads.py 6cc7d546, test_resume_uploads.py 5ed0f4ed and Makefile extension 71b98e22 with launcher d03cf7b6 unchanged. Native proof is actually mode 0600 under 0700 as independently stat-checked; the review advisory claiming it was 0644 is not accepted as observed fact. Permissions of new non-secret helper files were tightened without content changes.
- Decision and impact: Accept V-002, adopt only the verified accepted ID via read-only owner GET, preserve the original 503/error/intent and original phase timing, and submit only untouched rows in original order. Additional batch timing and counters remain separate from the initial upload snapshot. No new workspace, original retry, OCR request replay, server mutation repair or inbox is authorized by this continuation.
- Next action: One live continuation invocation with the reviewed helper, then independently inspect actual row outcomes and conversion state.

#### Checkpoint 2026-10-26T02:39:53Z: sixty accepted originals and terminal conversions verified

- Event: Phase 2 completed; all sixty sources are accepted and conversion-completed in the same fresh workspace, with no duplicate client POST.
- Planner prediction: Resolve known identities without replay, continue only unsubmitted originals, then wait for terminal conversion before the single inbox.
- Subagent claims: The continuation execution handoff lacked usable exit/count output. Parent did not retry it; it independently inspected process state, the atomic journal and the settled batch. Native metadata collector independently reports sixty accepted intents and sixty source identities with zero metadata mismatch.
- Orchestrator finding: The recorded continuation ran 02:07:49.750644Z to 02:21:56.165787Z, 846.415 seconds, with exactly one reconciliation without POST and 59 new first submissions. Initial upload phase was 61.318 seconds, with its original 503 preserved. The diagnostic/glue-verification gap is real wall time, not runtime processing improvement. No process remained after completion.
- Independently verified facts: Atomic state contains sixty accepted rows and distinct file IDs; all have original manifest bindings. Read-only native snapshot at 02:36:05Z matches sixty names, byte counts and hashes, with sixty upload scopes and no operation/category yet. It then showed 58 completed, one running and one queued conversion; parent subsequent native API poll at 02:39:53Z verifies 60/60 completed with no conversion error. Native earlier 58 completed OCR rows report 655 pages; pending invocations and unpriced observations remain explicit, not zero. No inbox or paid Chat call is inferred from conversion completion.
- Decision and impact: The original sixty-upload authorization is fulfilled with exactly sixty client requests, one of which lost its original success acknowledgment and was later recovered by identity. Server job claims differ from provider submissions and will be reported separately. The single inbox can now be submitted after the existing per-source eligibility read checks.
- Next action: Start exactly one inbox, record operation binding, then observe all remaining work read-only and reconcile final costs/categories.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-26T03:11:38Z: one inbox reaches a verified failed terminal

- Event: Exactly one inbox was accepted at 02:45:23.561340Z, started 02:45:24Z and finished failed at 03:11:38Z, with 36 succeeded and 24 deferred assignments.
- Planner prediction: One finite snapshot, native source/operation binding, metadata-only observation and no implicit rerun on failure.
- Subagent claims: The first start handoff refused before any call; the next incorrectly read an absent aggregate field. Parent independently verified actual row upload_status/conversion_status/conversion_terminal fields and provided a bounded corrected handoff. The sole actual POST then returned accepted, with sixty expected file IDs and a durable operation ID. These handoff errors did not submit duplicate operations.
- Orchestrator finding: Public progress phase counts remained initial until terminal, so native per-file snapshots are required for intermediate progress. A first collector only enumerated categories referenced by nullable assignment category IDs; its one-category subset was rejected as a full catalog. The corrected snapshot enumerates every category in the fresh workspace and RAW links independently of nullable assignment IDs.
- Independently verified facts: Public terminal and native read-only snapshots agree on one operation, selected 60, succeeded 36 and deferred 24. Thirty-seven files reached classification and ready summaries: 29 new-category decisions and eight reuse assignments. Twenty-nine category records were created; 28 have visible RAW, while the last new-category file remains inbox/pending/storage_unavailable with a physical RAW link hidden by the public lifecycle gate. Other 23 rows are transient_failure with no classification or summary records. All 87 proposer requests and 218 operation invocations completed; no slot retry or owner-reported problem message is recorded. Individual proposal validity is not persisted, so completed requests must not be equated to 87 valid proposals.
- Decision and impact: Treat the benchmark application outcome as failed, not a successful sixty-document ingestion. Preserve the 36 confirmed files and the partial file's distinct storage/index state. Do not replay the operation, source or paid model call to repair metadata.
- Next action: Final public original-download/catalog verification, exact cost reconciliation, full category/attempt/timing reports and bounded read-only diagnosis.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-26: final evidence, comparison and retained-state handoff verified

- Event: Report data and human-readable report are complete, with application failure distinguished from successful verification of the observed state.
- Planner prediction: Exact deduplicated monetary scopes, source integrity and category/reuse mapping, honest unknowns and no unrequested repair.
- Subagent claims: Data writer produced metrics.json, timing.json, comparison-alpha11.json and three detailed CSVs; documentation writer produced report.md. Source analyst examined phase-error cleanup versus per-file preclassification errors and could not distinguish the cause of the 23 generic deferrals from available evidence.
- Orchestrator finding: The FFS task was unhealthy with health-check exit 8 and exited cleanly without OOM during the failure window; its replacement started about one second after file 37 was deferred. This is temporal correlation, not request-level proof for that file or a proven cause of the other 23 failures. Those rows could be cleanup of unfinished work or individual early failures. The initial original-object upload 503 is a separate unresolved cause. Neither event establishes a model/provider outage.
- Independently verified facts: Parent root-Makefile verify --download-originals and report phases exit zero. Checks verify the exact terminal snapshot, all source identities, complete consistent visible catalog and 36 original PDF hashes/sizes; verification has no failed checks or channel limitation. Webhook signature verification remains separately unavailable. Parent independently recounts 60 detailed rows/IDs, 29 categories, 37 physical and 36 visible RAW links, eight reuse assignments across six category IDs, 22 visible singleton categories, four with two entries, two with three and one empty. Model-cost CSV totals exactly USD 18.373616760000, identical to public and native operation projections, never summed twice. All 218 operation calls are priced and closed; all sixty separate OCR calls remain unpriced, across 61 deduplicated latest resource scopes. Sixty OCR attempts report 666 pages; 62 job claims are not 62 provider calls. Known Sol cost is USD 9.123171500000, 49.65% of the subtotal. Kimi/Sonnet/Gemini have 29 completed requests each, median provider latencies 36/3/6 seconds, with zero explicit slot retries.
- Decision and impact: Deliver a partial processing result with complete traceability, not a claim of sixty successes or a complete financial total. Inbox wall time is 1574 seconds (26m14s); workspace-intent-to-finish is 6688.987240 seconds, explicitly including 2798.957824 seconds of diagnosis/helper-verification pause. Active upload phases sum to 907.733 measured seconds; OCR overlaps them. On the 35 files successful in both this and alpha.11, category IDs decrease from 34 to 27, but semantic quality is not certified and the aggregate 36-versus-59 throughput is not comparable. The previously persistent agent_failed document now succeeds. Native webhook snapshot at 03:52:57Z retains 37 pending events and 154 HTTP-429 deliveries; no delivery or signature success is claimed.
- Next action: User receives protected report paths and chooses any separate diagnostic/repair/retry scope. Preserve all live data and old workspaces; finish with no local runner or temporary test service left running.

## Plan-variation ledger

### Variation V-001: redact capability-bearing values before logging

- Baseline reference: Protected phase logs were intended to record safe progress without exposing credentials or receiver capabilities.
- Discovered evidence: Quality FAIL identified launcher redirection of the unchanged core's inbox summary, which includes webhook_url; CONTRIBUTING forbids logging secrets regardless of file mode.
- Decision: Add line-buffered logging-boundary URL/API-key redaction, including split writes, stderr and final fragments. Preserve safe phase/count/cost/timing fields and all native request/replay behavior.
- Scope and downstream impact: Only new launcher, its tests and README changed. Core, config, input manifest, models, API behavior, request bounds and historical artifacts remain unchanged. No actual receiver was logged before correction because only local-only preflight had run.
- Approval: Privacy compliance correction enforces the already approved no-secret-output boundary without changing agreed business scope or adding paid work; no new user approval required.
- Resolution: Parent reran all 145 offline tests, measured 96.71% executable launcher coverage, and received fresh quality PASS and focused security PASS before native authenticated preflight and any workspace creation.

### Variation V-002: recover accepted identity and continue only never-submitted originals

- Baseline reference: The initial helper performs one upload-phase invocation and refuses any phase replay once client state exists.
- Discovered evidence: The first upload's 503 was followed by an accepted durable server intent/source and one completed OCR, while 59 rows never acquired submission intents. Public owner GET confirms the authoritative identity independently of the native audit.
- Decision: Do not invoke the original upload phase again and do not POST the first file. Add a narrowly pinned continuation that accepts only matching read-only native proof plus live owner GET before local adoption, then sends only not_submitted rows without intents. Any new ambiguity blocks the batch again. A settled invocation is a zero-call no-op.
- Scope and downstream impact: Only new ignored resume helper/tests and the private Makefile/README change. Fixed same workspace, exact sixty manifest, namespaces, source bytes, one-inbox boundary, underlying core, launcher, credential and deployed application remain unchanged. Preserve first-failure evidence and record separate continuation time so diagnostic pauses are not hidden.
- Approval: The existing user request already authorizes all sixty first submissions in one new workspace. This continuation adds no source request beyond that set and repeats none; no new financial or production-repair approval is inferred.
- Resolution: Independently tested and quality/security PASS before continuation. Actual continuation subsequently completed all 59 untouched requests with no replay; all sixty conversions are verified complete in the phase 2 closure checkpoint.

## Closure evidence

### Final outcome

The authorized repeated test completed in workspace wsp_01M5TWP8HWHT3DZ1HZDWTS044V with exactly sixty source POSTs and one inbox operation wop_01M5V1JAV8021PMD168FM4YFQC. All sixty uploads and OCRs completed, but the operation failed with 36 succeeded and 24 deferred files. Twenty-nine categories were created from zero, with eight document reuse assignments across six categories. Twenty-eight categories have confirmed visible RAW; the final category has one unconfirmed physical link. No provider retry, operator repair, deployment or second paid run followed. All originals and workspace evidence remain retained.

### Quality and security evidence

All new executable glue was tested and reviewed before the relevant live mutation: unchanged core c418981a retains 121 passing tests; URL/key-redacting launcher d03cf7b6 has 24 passing tests and 235/243 executable lines covered; guarded continuation 6cc7d546 has 11 passing tests and 246/295 lines covered. Mandatory quality and focused security judgments are PASS for the exact corrected packages; original receiver logging was corrected and both passes rerun before inbox submission. Generated report/data/trace changes have executable tests and coverage N/A. Actual native/public terminal, scope/price, catalog and original-download verification supplies outcome evidence, not mocked tests. Protected artifacts remain under tmp/wiki-load-60-20261026-alpha13; source/application/deployment files are unchanged.

### Operation record

Completion is appended to the [related wiki operation](../operations/2026-10-19-single-document-decisions-classification.md#update-2026-10-26-live-alpha13-sixty-document-benchmark). Private raw inputs/state remain outside Git; the user-facing report and detailed data are retained in the protected benchmark directory.
