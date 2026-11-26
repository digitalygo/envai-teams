---
status: completed
created_at: 2026-10-17
files_edited:
  - substrate/traces/plans/2026-10-16-repeat-sixty-document-ingestion.md
  - tmp/wiki-load-60-20261016/wiki-load-60-20261016-state.json
  - tmp/wiki-load-60-20261016/wiki-load-60-20261016-report.json
  - tmp/wiki-load-60-20261016/wiki-load-60-20261016-documents.csv
  - tmp/wiki-load-60-20261016/storage-verification-20261017T030632Z.json
  - 'h-sp-manager1:/root/INFRA.md'
rationale:
  - Execute the approved identical sixty-PDF upload in a new alpha workspace and retain evidence of the conversion blocker.
  - Distinguish durable original uploads from FFS availability, successful conversion, and billable provider work.
supporting_docs:
  - substrate/traces/plans/2026-10-16-repeat-sixty-document-ingestion.md
  - docs/guides/workspace-knowledge.md
  - docs/wiki-conversion.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
---

# Sixty-document ingestion with unavailable filesystem

## Summary of changes

Executed the authorized fixed-corpus test against `https://api-alpha.envai.it` in new workspace `wsp_01M53WEXXCGGFFRH2YAN0MHQRJ`, named `wiki-load-60-20261016`. All sixty uploads were accepted and retained, but all sixty conversions failed with `storage_unavailable`. No inbox operation or provider invocation was submitted. This record closes observation of the test, not the desired successful ingestion; the [living plan](../plans/2026-10-16-repeat-sixty-document-ingestion.md) remains blocked.

The operator separately authorized replacing the expired development credential with a new thirty-day key for the same existing owner and scope, without changing the old key, its local file, or signing material. Native control-plane and contract-3 execution-plane authentication passed before the test. Credential values are not included here or in the reports.

## Technical reasoning

The exact approved manifest contains sixty top-level regular PDFs, with content digest `bda1fe9cf51e5dbfa811d72f9d7548fcd24cf0e21f60c2cd170d4051d7c9bab3` and 17,961,862 total bytes. The runner reverified every SHA-256 before submission, used at most four concurrent uploads, persisted submission intent, and performed no automatic resubmissions. The original corpus, historical workspace, and prior reports remain unchanged.

### Why conversion failed

- The managed FFS API service `envai-aaas-alpha_fake-filesystem` had zero running replicas against desired one.
- Its latest task completed at `2026-10-17T01:30:11Z`, before the upload began at approximately `02:53:36Z`. Recent tasks completed with exit code zero; the configured restart policy is `any` with ten maximum attempts. The underlying reason for those exits was not established.
- Conversion calls FFS scope and receipt handling before downloading and submitting an original to OCR. The new workspace had sixty failed conversion jobs, each with failure count three and technical retries exhausted, zero remaining retry timestamps, zero provider attempts, and zero FFS handles.
- All sixty originals were independently read from private S3 and stream-hashed against the approved local hashes. The error therefore does not mean that the original uploads were lost or that Mistral rejected the PDFs.

No source converted successfully, so the inbox eligibility guard recorded `no_eligible_sources` without making an operation POST. An empty inbox run, a second upload, service restart, configuration edit, or explicit conversion retry would not repair this test and was not performed.

## Impact assessment

| Surface | Verified outcome |
| --- | --- |
| New source uploads | 60 accepted, 0 validation rejections, 0 uncertain submissions |
| Retained originals | 60 SHA-256 and byte-count matches, 17,961,862 bytes |
| Conversion | 0 completed, 60 terminal failures with `storage_unavailable` |
| Inbox and indexing | Not started; operation ID remains null |
| OCR and LLM provider attempts | 0 |
| Usage scopes | 60 complete, zero invocations, basis `none`, zero pending scopes |
| Runtime remediation | None; existing unavailable FFS service was not restarted or changed |

There is no AI provider consumption to add for this test. Empty currency totals represent zero invocations, not unpriced work treated as zero. This does not claim that underlying object-storage or infrastructure billing is free.

### Protected local artifacts

All paths below are inside the ignored, mode-0700 directory `tmp/wiki-load-60-20261016/`; generated state and reports have mode 0600. The directory also contains credential material and must not be shared or exported wholesale.

- `wiki-load-60-20261016-report.json`: aggregate result, usage scopes, eligibility blocker, and integrity evidence.
- `wiki-load-60-20261016-documents.csv`: sixty per-document outcomes.
- `wiki-load-60-20261016-state.json`: durable submission and observation state, retained to prevent accidental replay.
- `storage-verification-20261017T030632Z.json`: scoped read-only database and streamed S3 verification, plus sanitized FFS service evidence.
- `live-upload-20261017T025336Z.jsonl`: original accepted-upload summary.
- `live-conversions-20261017T025559Z.jsonl` and `live-conversions-20261017T030144Z.jsonl`: bounded conversion observations.

## Validation steps

- Reconfirmed default branch `alpha` at `b68653eff78ca81bfdb88d85cc2edd017b711be0` and preserved all three pre-existing Markdown modifications by their initial SHA-256 hashes.
- Verified that the reviewed runner remained byte-identical to package `946977098a843ae3481a28761570e7e3b0cf5b47cec39c132ce0107f844abcb3`, previously independently checked with 121 passing mocked tests, 99.66% executable line coverage, delegated quality PASS, and focused security PASS.
- Re-ran authenticated native preflight and all sixty source hashes before creating exactly one new workspace; reconciled sixty distinct returned source IDs with the protected manifest.
- Observed public terminal conversion metadata, then independently queried only this workspace through an explicit read-only PostgreSQL transaction. Confirmed all sixty jobs exhausted technical retries and no provider attempt exists.
- Streamed and hashed every original through app-native, owner/workspace-scoped private S3 reads without printing or persisting document contents. This is not a bypass of the public RAW download gate.
- Refetched every source once for latest usage projections, confirmed zero invocations and zero pending scopes, and generated protected JSON and CSV reports without poll or webhook double counting.
- Webhook verification and RAW catalog checks are not applicable because no inbox operation or processed source exists. No successful conversion, OCR quality, indexing, or artifact-generation claim is made.
- No executable source changed during live execution, so new application delta tests, coverage, and automatic review gates are N/A. Cached Markdownlint passed on this record and the living plan with only MD013 disabled; structural checks and all five local Markdown links passed, as did `git diff --check`.
- Independently reconciled the sixty CSV rows, report/state identities, closed zero-invocation usage scopes, protected output modes, unchanged reviewed helper hashes, and all original local hashes. No temporary runner process, test server, or test container remains.
- Updated the manager runbook in place to reflect the unavailable FFS API and require actual FFS readiness before future corpus uploads. No deployment, restart, scaling, or runtime configuration change accompanied that documentation maintenance.

### Follow-up boundary

Restore and diagnose FFS under a separately approved operational scope. Require a running FFS task and working configured readiness before any further corpus conversion test. Keep the existing sixty originals and failed conversion states; do not blindly re-upload them, reset their jobs, or repeat paid work. Any explicit retry must be scoped after the service is healthy and preserve the no-ambiguous-provider-replay rule.
