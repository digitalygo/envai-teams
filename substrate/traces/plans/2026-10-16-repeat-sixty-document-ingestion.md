---
document_type: mycelium-plan
plan_id: 2026-10-16-repeat-sixty-document-ingestion
status: blocked
created_at: 2026-10-16
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-16T16:43:04Z
last_updated_at: 2026-10-17
---

# Repeat sixty-document ingestion in a new alpha workspace

## Current execution snapshot

- **Status:** Test executed and blocked at conversion: all sixty uploads were accepted, but all sixty conversions exhausted technical retries with `storage_unavailable`. No inbox operation was submitted.
- **Baseline identity:** `2026-10-16-repeat-sixty-document-ingestion`, version 1.
- **Execution baseline:** Default branch `alpha`, commit `b68653eff78ca81bfdb88d85cc2edd017b711be0`; three pre-existing Markdown modifications preserved as recorded in the ignored workspace-state snapshot.
- **Active phase:** Phase 3 blocked because no source converted; phase 4 outcome reporting and integrity verification completed.
- **Last verified checkpoint:** Workspace `wsp_01M53WEXXCGGFFRH2YAN0MHQRJ` contains sixty retained originals, all independently stream-hashed against the approved manifest. All sixty jobs failed after three technical attempts, with no remaining scheduled retry, no provider attempt, and no FFS handle.
- **Last successful checks:** Reviewed helper retains 121 passing mocked tests and 99.66% line coverage without executable changes. Live checks verified sixty retained originals, terminal source identities, zero provider invocations, zero pending scopes, sixty CSV rows, protected modes, and unchanged original local hashes. Markdownlint, structural checks, five local links, and `git diff --check` passed.
- **Open blockers:** `envai-aaas-alpha_fake-filesystem` has zero running replicas against desired one. Its latest tasks completed with exit code zero before this upload, and its restart policy is `any` with ten maximum attempts. The underlying reason for those exits is not established. FFS recovery and any explicit conversion retry are outside the completed test scope and require separate operator consent.
- **Required approvals and gates:** User approved real Mistral/OpenRouter costs without an automatic spend ceiling, new workspace only, four uploads maximum, one inbox operation, same webhook, no deploy, no source edits, no automatic resubmission of uncertain mutations. Runner changes require local tests, at least 80% executable delta coverage, delegated quality review, and focused secrets-handling security review before live mutation.
- **Next action:** Deliver the failed-conversion report and retain all originals. Diagnose and restore FFS only under a separately agreed operational scope; do not resubmit uploads or an empty inbox run.

## Planner baseline

### Problem statement

Repeat the prior sixty-PDF managed-wiki load using identical originals in a new `wiki-load-60-20261016` workspace at `https://api-alpha.envai.it`. Observe conversion and then submit exactly one inbox operation with the historical webhook. Preserve the previous workspace and all historical artifacts. Report per-document outcomes and exact known provider consumption, with incomplete pricing explicit.

### Research and evidence

- The prior Pi session is `01a13f11-d4dd-702d-88cb-3bc461f9c8f7`, associated with the sibling `swarm` checkout. The approved protocol appears in its 2026-10-15 user/assistant exchanges.
- The historical manifest is `swarm/tmp/envai-aaas-alpha/wiki-load-60-20261015-manifest.json`; its content digest is `bda1fe9cf51e5dbfa811d72f9d7548fcd24cf0e21f60c2cd170d4051d7c9bab3`. It contains exactly sixty top-level regular PDFs from `/var/home/luca/Documents/test-documenti-envai`, with 666 manifest pages and 17,961,862 bytes. Independent verification found no changes or symlinks and no extra top-level PDF.
- Historical scripts are `wiki_load_60_native.py`, `wiki_load_60_inbox.py`, and `wiki_load_60_verify.py` in that directory. They hardcode old paths and dates and do not fully represent later manual handling of deterministic upload rejections and challenged-origin verification.
- [Workspace knowledge](../../../docs/guides/workspace-knowledge.md) defines single-file requests, terminal conversion observation, finite inbox snapshots, RAW catalog visibility, signed webhooks, and exact per-scope cost aggregation.
- [Auth and isolation directive](../../../apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md) and [Infrastructure directive](../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md) govern ownership, canonical paths, durable usage intent, unknown costs, and no repetition of ambiguous paid calls. No expectation specifically governs wiki bulk ingestion; the image-format expectation is not a wiki authorization.
- Current repository source can prepare empty-password and prefixed PDFs server-side while preserving original bytes. Deployment parity is unverified, so previous negative cases must not be forced.

### Hypotheses, decisions, and rationale

Use a single delegated operational writer, not a race, because requests have irreversible paid side effects. Keep all new runner artifacts under ignored `envai-teams/tmp/wiki-load-60-20261016/`; the sibling `swarm` repository and source corpus are read-only. Test and review before live work. Keep submission and observation phases separate so retries of a tool call cannot replay mutations. Stop on ambiguous mutations, authentication or identity failures, redirects, or a CAPTCHA; do not evade access controls. Do not reproduce the prior result counts as assertions. Native server retries may occur according to deployed policy, but the client must not manually repeat ambiguous work.

### Planned phases

#### Phase 1: prepare and verify the bounded operational runner

- **Objective:** A locally tested, reviewed runner with fresh state and output paths.
- **Planner predictions:** New scripts, tests, and manifest under ignored `tmp/wiki-load-60-20261016/`; no application, contract, deployment, model configuration, credential, or historical-artifact edits.
- **Proposed steps:** Adapt the historical protocol with strict original-manifest verification, protected durable state, new idempotency namespace, deterministic validation rejection accounting, no uncertain-request replay, exact costs, identity checks, no redirects, and bounded response sizes and concurrency.
- **Predicted verification:** Independent local mocked tests and coverage, source inspection, delegated quality judgment, and focused security judgment. No paid API calls during tests.
- **Completion criterion:** All mapped tests pass, executable delta coverage is at least 80%, quality and security verdicts pass, and only intended local artifacts changed.

#### Phase 2: preflight and upload the sixty originals

- **Objective:** Create exactly one new workspace and submit the approved corpus once.
- **Planner predictions:** Read-only native authenticated HTTPS preflight succeeds; at most sixty single-file source requests, four at a time, using credentials read only inside the client and never printed.
- **Proposed steps:** Verify origin, contract, authenticated access, and source hashes; create the new workspace; record its ID before uploads; persist submission intent before each request; classify deterministic validation rejections separately and stop uncertain work without retry.
- **Predicted verification:** Inspect protected state, immutable source digest, workspace identity, per-file response IDs and byte sizes, and submission counts.
- **Completion criterion:** All sixty planned files have deterministic accepted or rejected outcomes, or the task is explicitly blocked with uncertain state preserved.

#### Phase 3: observe conversion and run one inbox operation

- **Objective:** Process one finite snapshot after every accepted conversion is terminal.
- **Planner predictions:** Some files may fail conversion; those remain in the report. Eligible documents are re-read before the single operation submission.
- **Proposed steps:** Poll with bounded concurrency; do not trigger conversion retries. Once terminal, verify every eligible source belongs to the new workspace and is pending in inbox. Persist operation submission intent before the POST; observe only afterward.
- **Predicted verification:** Accepted-source IDs match observed workspace ownership; operation ID, kind, selected snapshot, and terminal per-file outcomes reconcile.
- **Completion criterion:** Exactly one operation was submitted and reached a verified terminal state, or an explicit blocker identifies preserved in-flight or uncertain work.

#### Phase 4: verify outcomes, report costs, and close

- **Objective:** Auditable per-document results, exact known costs, webhook and integrity evidence with honest limitations.
- **Planner predictions:** Current GET metadata supplies newest per-source and operation usage projections. Native downloads are available only for processed RAW sources. Old OCR pricing may remain unknown.
- **Proposed steps:** Reconcile catalog RAW entries with processed files; compare downloadable original SHA-256 where authorized native access permits; verify scoped webhook receipts with current public JWKS if accessible; sum distinct latest scopes with Decimal per currency; produce protected JSON and CSV reports.
- **Predicted verification:** Independently inspect artifacts, sums, scope counts, terminal reconciliation, preserved pre-existing hashes, and absence of temporary local processes. Record any CAPTCHA or inaccessible verification channel without bypass.
- **Completion criterion:** Functional outcome and all verification limitations are explicit, report artifacts exist, costs are exact and pending is never zero, and a compact operation record links this plan.

## Execution ledger

### Ledger rules

The orchestrator alone updates this ledger. Preserve the baseline and append material evidence with source labels. A failed application outcome does not authorize a second inbox run.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-16T16:43:04Z: approval and baseline validation

- **Event:** Execution authorized; phase 1 begins.
- **Planner prediction:** Reuse protocol with fresh local state and a new workspace.
- **Subagent claims:** Prior read-only analysis identified hardcoded old paths, deterministic-rejection handling gaps, and historical verification drift.
- **Orchestrator finding:** Scope is medium complexity because it mutates hosted data and consumes paid providers. Mechanical runner adaptation does not require competing writers.
- **Independently verified facts:** Sixty original files match the historical manifest; current checkout is the default branch, synchronized after a safe fast-forward, and all three pre-existing modified files retain their original SHA-256 hashes. User explicitly confirmed the new-run scope and real costs.
- **Decision and impact:** Preserve all old artifacts; no cross-repository edits, deployment changes, or access-control bypass. Tests and reviews precede live mutations.
- **Next action:** Delegate local runner and tests.

#### Checkpoint 2026-10-16: local runner verified and reviewed

- **Event:** Phase 1 completed after one bounded correction; no live credential read, API request, workspace creation, or provider call occurred.
- **Planner prediction:** Tests and delegated reviews precede irreversible requests.
- **Subagent claims:** The first implementation supplied the runner, mocked tests, fresh protected manifest, and operating instructions. Initial quality judgment failed because source GET responses did not compare their valid-shaped `file_id` to the expected file ID; the security judgment passed.
- **Orchestrator finding:** Inspected the complete runner and corrected identity validator. Delegated the three-line equality guard plus three regression tests without changing requirements, scope, or the source corpus. Webhook signature verification is explicitly deferred, not claimed as passed.
- **Independently verified facts:** Root Makefile temporary target `wiki-load-local-check` ran local-only manifest preflight and all 121 tests successfully. Coverage reports 1,159/1,163 executable lines, 99.66%. Script SHA-256 is `946977098a843ae3481a28761570e7e3b0cf5b47cec39c132ce0107f844abcb3`; test SHA-256 is `acda68a868d7119462dcc69a65654036435f29603b5fb883b57bd1124b97d0b4`. `quality-gate-a` returned `PASS` on this corrected package. `security-review-specialist-a` returned `PASS` on the same package. Pre-existing modifications remain unchanged.
- **Decision and impact:** Quality cursor advances to this package. Only reviewed phases may now execute against the approved native HTTPS origin. No SSH or alternate origin is authorized by this checkpoint.
- **Next action:** Execute read-only native preflight; inspect its evidence before creating the new workspace.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-16T17:16:26Z: authentication blocks execution before mutation

- **Event:** Phase 2 blocked; phases 3 and 4 have not started.
- **Planner prediction:** Native authenticated preflight must pass before creating a workspace or submitting any PDF.
- **Subagent claims:** At 17:15:44Z the delegated operator verified the reviewed runner hash and executed only `preflight` with `umask 077`. The first GET to `/api/v1/workspaces` returned `unauthenticated`; exit code was 4, the contract probe was not reached, and no retries or alternate origin, SSH, or credentials were attempted.
- **Orchestrator finding:** This is an authentication blocker, not evidence of a CAPTCHA, a provider failure, or successful ingestion. Do not infer whether the key expired or was revoked. The user must supply a valid native credential through the existing local secret file.
- **Independently verified facts:** Read `tmp/wiki-load-60-20261016/live-preflight.jsonl`: `{"code":"unauthenticated","event":"phase_failed","phase":"preflight"}`. It is mode 0600 and 75 bytes; protected stderr is empty. No live state file or runner process exists. All three pre-existing modified-file SHA-256 hashes remain unchanged, and `git diff --check` passes. No paid provider request or application mutation was submitted.
- **Decision and impact:** Preserve tested local helpers and manifest for resumption. Do not change authentication configuration, create a key, use server-side privileges, or try another access channel without an explicit new authorization. This blocker does not authorize replay of future uncertain requests.
- **Next action:** Await a valid key placed locally by the user, then revalidate the artifact hashes and native preflight. Upload and inbox phases remain unexecuted.

#### Checkpoint 2026-10-16T23:07:14Z: explicit same-key retry remains rejected

- **Event:** User stated the key should still be valid and explicitly requested another attempt. One read-only preflight retry completed; phase 2 remains blocked.
- **Planner prediction:** Revalidate the reviewed helper and native authentication before any application mutation.
- **Subagent claims:** At 23:06:49Z the delegated operator verified the reviewed script and test hashes, used the same credential only inside the reviewed client, and repeated the existing `preflight` command with protected new timestamped logs. The first GET failed again with `unauthenticated`, exit code 4; no contract probe, second request, alternate key, SSH, upload, inbox, or provider call followed.
- **Orchestrator finding:** A repeated authentication failure does not establish that the key expired or must be replaced. The failure can require server-side diagnosis, which is not silently authorized by retry permission. Preserve the credential and all prior evidence.
- **Independently verified facts:** Read `tmp/wiki-load-60-20261016/live-preflight-retry-20261016T230649Z.jsonl`, containing the same sanitized `unauthenticated` phase failure. It is 75 bytes and mode 0600; stderr is empty and mode 0600. No live state exists. Script and test SHA-256 values match the passing quality/security package; all three pre-existing Markdown hashes are unchanged; `git diff --check` passes. No executable delta was introduced, so prior gates remain continuous and no new test or review pass is required.
- **Decision and impact:** Do not repeat authentication indefinitely or change credentials, server configuration, or access channels. Offer read-only server-side diagnosis with explicit operational consent. The sixty-document task remains unexecuted and without provider consumption from this attempt.
- **Next action:** Report the verified retry outcome and await diagnostic authorization or a credential decision.

#### Checkpoint 2026-10-17T02:53:18Z: authorization and credential blocker resolved

- **Event:** User separately authorized server-side diagnosis, new key creation, and then continuation of the original load test.
- **Planner prediction:** A valid native credential and successful preflight precede all source mutations.
- **Subagent claims:** None; the infrastructure operator performed target actions directly, without delegating SSH or API access.
- **Orchestrator finding:** Private token metadata and read-only database verification established that the old key expired at 2026-10-16T16:30:06Z and was not revoked. After explicit consent, native ApiKeyService created one thirty-day key for the same existing owner and `completions:write` scope, without changing the old key, signing key, runtime configuration, or user accounts. A subsequent explicit user request authorized proceeding with the test.
- **Independently verified facts:** New key ID is `key_01M53W95AM3BSG9FV87P8NZQEF`, expiry 2026-11-16T02:50:28Z. Its separate operator-local secret file has mode 0600, and authenticated native HTTPS control-plane and contract-3 execution-plane GETs returned 200. No secret values were printed. Runner and tests still match their passing package hashes, and all pre-existing modified-file hashes remain unchanged.
- **Decision and impact:** Use the new credential through the runner's existing RunPaths parameter, without editing the reviewed helper or original credential file. Preserve the original workspace name and manifest despite the date crossing midnight.
- **Next action:** Run authenticated preflight, then exactly one fresh workspace/upload phase.

#### Checkpoint 2026-10-17T02:55:59Z: sixty source uploads accepted

- **Event:** Phase 2 completed. Exactly one workspace was created and sixty distinct sources were accepted; no validation rejection or uncertain upload occurred.
- **Planner prediction:** Upload the exact sixty originals with at most four workers and persist every submission intent.
- **Subagent claims:** None.
- **Orchestrator finding:** Native preflight returned authenticated HTTP 200 and reverified all sixty SHA-256 values. The reviewed upload function created `wsp_01M53WEXXCGGFFRH2YAN0MHQRJ`, accepted all sixty files, and recorded no automatic resubmissions.
- **Independently verified facts:** Protected state contains sixty distinct accepted file IDs, each with a submission intent, the approved manifest digest, and no operation ID. Upload wall time was 121.909 seconds. Safe execution output is retained in `tmp/wiki-load-60-20261016/live-upload-20261017T025336Z.jsonl`.
- **Decision and impact:** Preserve every original and source ID; observe conversion only before deciding inbox eligibility.
- **Next action:** Poll conversions and inspect errors read-only, without explicit retries.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-17T03:06:32Z: unavailable FFS blocks every conversion before OCR

- **Event:** All sixty conversions reached a terminal failed outcome. Phase 3 is blocked; no eligible inbox snapshot exists.
- **Planner prediction:** Wait for accepted conversions to settle, process only eligible sources, and record failures without manual replay.
- **Subagent claims:** None.
- **Orchestrator finding:** Public metadata reports `storage_unavailable` for every source. Manager-level discovery shows FFS API at 0/1; the latest five tasks are complete with exit code zero, and the most recent completed at 01:30:11Z, before the upload began. Configured FFS endpoint and token are present, so the observed failure is not a missing original S3 upload or an absent token configuration. The code reaches FFS scope/receipt handling before OCR submission. The underlying reason FFS tasks exit remains unknown.
- **Independently verified facts:** Read-only app-native PostgreSQL queries scoped to the new workspace show sixty failed conversion jobs, failure_count three and technical retries exhausted for all sixty, zero next_retry_at values, zero provider attempts, and zero FFS handles. The final public poll also reports sixty terminal failures. Bounded manager logs were inspected without printing raw bodies, tokens, or document content. No service restart, scale, deployment, provider replay, or application mutation was used for diagnosis.
- **Decision and impact:** Do not run an empty inbox or retry any upload. The reviewed start-inbox eligibility guard recorded local `blocked: no_eligible_sources` without submitting an operation.
- **Next action:** Verify retained originals and latest zero-invocation cost scopes, generate reports, and hand off FFS recovery as a separately consented task.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-17T03:07:04Z: protected reports and original integrity verified

- **Event:** Phase 4 reporting completed with the application failure explicit; successful full ingestion is not claimed.
- **Planner prediction:** Retain originals, reconcile current resource metadata, and report exact known provider consumption without treating unknown costs as zero.
- **Subagent claims:** None.
- **Orchestrator finding:** All sixty S3 originals match both the database metadata and local manifest by byte count and streamed SHA-256. This uses explicitly scoped app-native server-side reads; it does not bypass the public RAW download gate. No webhook event or artifact is expected because no inbox operation exists.
- **Independently verified facts:** Integrity verification covered 17,961,862 bytes across sixty originals. A final authenticated GET of every source confirmed sixty failed terminal conversions and sixty usage scopes with zero invocations and basis `none`; no pending scope or priced addend exists. Protected JSON and sixty-row CSV reports were generated under `tmp/wiki-load-60-20261016/`. `operation_id` is null and the inbox submission is locally blocked, not accepted.
- **Decision and impact:** The AI workflow consumed zero OCR/LLM calls; this statement excludes any underlying object-storage or infrastructure billing. Original PDFs, new workspace, source metadata, and failure evidence remain retained. No automatic second test is authorized by this outcome.
- **Next action:** Deliver report paths, preserve the blocked boundary, and request a separate scope before runtime recovery or explicit conversion retries.

#### Checkpoint 2026-10-17: static closure and collateral checks

- **Event:** Test evidence and documentation checked; the operational blocker remains explicit.
- **Planner prediction:** Preserve unrelated work and close only with independently inspected artifacts and verification limitations.
- **Subagent claims:** None.
- **Orchestrator finding:** Documentation-only audit additions and generated local evidence do not require a new executable quality/security gate. Manager runbook maintenance records current FFS unavailability and a readiness prerequisite, not a runtime repair.
- **Independently verified facts:** Cached Markdownlint passed on the plan and operation record with only MD013 disabled; structural checks verified one H1, heading progression, whitespace and trailing newlines, and all five local links. All sixty CSV rows reconcile with state and latest metadata. Local source hashes, protected modes, reviewed script/test hashes, and all three pre-existing Markdown hashes remain unchanged. `git diff --check` passed, and no temporary runner process, server, or container remains.
- **Decision and impact:** Keep the plan blocked, retain originals and evidence, and do not claim successful ingestion. No original was modified or deleted, no additional operation or provider work was submitted, and no runtime repair was applied.
- **Next action:** Deliver the result and await a separate FFS recovery scope.

## Plan-variation ledger

### Variation V-001: expired native credential and explicitly authorized replacement

- **Baseline reference:** Phase 1 predicted no credential edits, and phase 2 expected the retained key to authenticate.
- **Discovered evidence:** Initial native GETs failed. Subsequent explicitly authorized operator inspection proved the signed token and database expiry had elapsed, with the old key not revoked.
- **Decision:** After separate user confirmation, issue one new thirty-day key for the same existing owner and scope, saved to a new protected local path. Do not overwrite the old credential or rotate signing material.
- **Scope and downstream impact:** One API-key row and one new mode-0600 local credential file; runner source, manifest, workspace name, provider settings, and test limits unchanged.
- **Approval:** Explicit user `y` after a precise creation consent request, followed by `procedi col test` for resumption.
- **Resolution:** Credential and native HTTPS verification checkpoint above.

### Variation V-002: infrastructure availability prevents the planned inbox phase

- **Baseline reference:** Phases 2 and 3 assumed deployed source conversion could produce an eligible inbox snapshot.
- **Discovered evidence:** All uploads accepted, but FFS API was already at 0/1 before the test. Every conversion failed at FFS receipt handling, exhausted three technical attempts, and created no provider attempt.
- **Decision:** Finish observation and integrity/cost reporting, do not submit an empty inbox, and stop before any infrastructure change or explicit retry.
- **Scope and downstream impact:** The approved upload phase succeeded, while conversion/indexing did not. All originals are retained; recovery requires a separate operational scope and verification.
- **Approval:** Original test approval covers the completed run and read-only verification, not service recovery or a second paid run.
- **Resolution:** Phase 3 blocked and phase 4 report checkpoint above.

## Closure evidence

### Final outcome

The approved test ran in new workspace `wsp_01M53WEXXCGGFFRH2YAN0MHQRJ`: sixty uploads accepted and sixty originals stream-verified, but zero successful conversions or indexed files. Every conversion failed `storage_unavailable` with FFS API at 0/1 and no provider invocation. No inbox operation was submitted. The desired fully processed corpus is blocked pending separately authorized FFS recovery and an explicit retry decision.

### Quality and security evidence

Local helper package `946977098a843ae3481a28761570e7e3b0cf5b47cec39c132ce0107f844abcb3` retains its independently executed 121 passing mocked tests, 99.66% executable line coverage, delegated quality PASS, and focused security PASS. No executable source changed during the live run, so no new code delta gate applies. Authentication subsequently passed with the separately authorized new key. Live integrity, resource identity, terminal failure, and zero-provider-consumption claims are supported by actual GETs, scoped read-only SQL, and streamed S3 checks, not mocked tests. No temporary test server or container was started.

### Operation record

See [Sixty-document ingestion with unavailable filesystem](../operations/2026-10-17-sixty-document-ingestion-with-unavailable-filesystem.md) for the compact operation record and report locations.
