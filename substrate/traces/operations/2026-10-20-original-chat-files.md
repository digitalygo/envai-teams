---
status: completed
created_at: 2026-10-20
updated_at: 2026-12-09
files_edited: [apps/control-plane/app/Services/ChatAttachments, apps/control-plane/app/Services/Wiki/SourceUploadService.php, apps/control-plane/app/Services/Wiki/RawObjectStore.php, apps/control-plane/app/Console/Commands/CleanupChatAttachments.php, apps/control-plane/database/migrations/2026_10_20_000001_add_original_file_pipeline_metadata.php, apps/control-plane/database/migrations/2026_10_20_000002_refine_chat_message_input_deadline_precision.php, apps/execution-plane/internal/attachments, apps/execution-plane/internal/chat, apps/execution-plane/internal/orchestrator, apps/execution-plane/internal/completions, apps/execution-plane/internal/gateway, packages/contracts/openapi.yaml, packages/contracts/wiki.json, docs/openapi.yaml, docs/guides/chat-attachments.md, docs/reference/errors.md, compose.yaml]
rationale: [Deliver original chat files to native model input without automatic OCR, Preserve scoped private accepted content and bounded retention, Keep optional original inbox staging separate from ordinary wiki conversion]
supporting_docs: [../plans/2026-10-20-original-chat-files.md, ../plans/2026-12-04-ocr-first-protected-chat-documents.md, ../../../docs/guides/chat-attachments.md]
---

# Original chat files without automatic OCR

## Summary of changes

Native chat uploads become ready after original storage and validation, with conversion status not_required and no OCR/transcription job. The gateway sends byte-identical original content parts to the model. PDF requests explicitly select OpenRouter's native engine and disallow provider fallback, rather than relying on a default that can invoke OCR.

Wiki source intake gains optional processing=original: stage the original in inbox without conversion or automatic maintenance. Omission retains the existing convert behavior. Native retry rejects with 409 attachment_retry_not_permitted; explicit legacy conversion retry remains compatible. The future OCR tool was not implemented.

## Technical reasoning

Accepted originals have scoped private snapshots, a committed planned-key intent before storage I/O, fenced preparation/cleanup and immutable per-row retention deadlines. Private references persist through server hydration, authorized fork, compaction and delegation. Public restore cannot introduce file authority. Original bytes, base64 data and storage coordinates are excluded from public snapshots, traces, completions, journals and native provider error messages.

Two incremental Laravel migrations add snapshot/processing metadata and refine accepted/created timestamp precision. Go performs no DDL. The existing internal resolver supports private content retrieval; no public endpoint or image-generation policy was added. Unsupported native formats/model capabilities fail explicitly rather than triggering a converter. Native limits are 20 MiB per file and 24 MiB combined; model token limits remain provider-enforced. Image mapping is not a promise that the upload endpoint accepts images.

## Impact assessment

The feature branch incorporates alpha a220413, including the new wiki summary routing policy, without changing the unrelated tenancy checkout. SDK support is in [SDK pull request 11](https://github.com/digitalygo/envai-teams-sdk-php/pull/11), commit 68c048bd2e7877ad8929c75eaa47b70143b37563. Consumers require the new original-file capability flags and SDK support; older clients that assume conversion completion must be upgraded in the coordinated rollout.

No production deployment, real file upload/deletion, paid model request, tag or SDK release was performed. User authorization covers this feature PR, not merging or production migrations. BudgetMind's development integration uses an explicit exact-SHA SDK pin until the tagged release is available.

## Validation steps

The leader independently ran the declared root Makefile commands through owned isolated Podman resources, not shared application databases. No live model credentials were supplied.

```bash
make DC='podman exec -i -e DB_DATABASE=testing -e LOG_CHANNEL=null -e REDIS_HOST=redis' CP=2773807b0338 test-laravel
make COMPOSE=./tmp/native-chat-files-verification/compose-exec go ARGS='test -race -count=1 ./...'
make COMPOSE=./tmp/native-chat-files-verification/compose-exec go ARGS='vet ./...'
make test-debug-ui test-scenario-example
git diff --check origin/alpha
```

- Final merged tree: 2962 PHP tests passed, 13 existing opt-in skips, 13948 assertions; full Go race/vet passed, 158 debug UI and 23 scenario tests passed.
- Full PHP coverage before the upstream merge covers identical feature PHP logic: changed statements 321/349 (91.98%), affected Actions/Requests 100%. Go changed blocks 279/308 (90.58%), plus all 17 executable merge-resolution lines covered. Explicit Pint checks cover all 23 changed PHP files, including new files.
- A fresh 36-test PHP run and Go race run cover the final formatting/comment corrections. Canonical and mirrored OpenAPI are byte-identical; frozen events-v2 is unchanged.
- Final quality PASS binds the 60-path package 1ca92b4273f22c64654844d9fc46deaf76f8e0ff3b6547d258133e3b93c325cc. Focused security PASS closed the initial orphan-copy finding after durable intent/recovery fixes; only comment removal and error-reference documentation changed afterward, not executable tokens.
- SDK checks and the full remote PHP 8.2–8.5 CI matrix pass. No skipped delta test was used to obtain a passing result.

The repository has no pull request template. AGENTS.md, CONTRIBUTING.md and the relevant control/execution, chat, auth and private-storage directives were read. The image-format expectation remains scoped to image generation and is not rewritten to mandate OCR for chat. Full reasoning and corrections are in the linked living plan; ignored verification files and credentials are excluded from commits.

## Reviewer and rollout notes

Review native payload hash equality, no converter jobs in either original path, private snapshot crash/replay/cleanup, exact expiry, model capability failures, trusted routing and provider-error redaction. Apply migrations with the control plane before starting matching gateway consumers; preserve the documented least-privilege grants and perform the existing deployment preflights. Publish the SDK, update consumers, and coordinate server capability activation. Do not silently fall back to OCR when a component is older.

Rollback is a reviewed forward compatibility change or the established backed-up deployment procedure, never a destructive schema rollback or erasure of pending storage obligations. Original-only sources remain staged until an explicitly requested future workflow handles them. This operation records verified source readiness, not a live-provider acceptance claim.

## Update 2026-12-09: stage originals without managed Wiki

`WIKI_ORIGINAL_SOURCES_ENABLED` now enables only the existing private `processing=original` upload and scoped metadata read when managed Wiki is off. Both planes require the literal value `true`; the default is off. A shared visibility guard covers GET and upload replay, including withdrawal. Download authorization, the managed Wiki worker, OCR, PII and billing are unchanged. No schema change or new endpoint.

Independent verification passed 608 PHP tests and 3,797 assertions on disposable PostgreSQL, 100% statement coverage in the affected actions, requests and helpers, Pint on 40 files, four scoped Go race suites and vet, the unchanged OCR checker (13,996 states, 531,848 transitions, no violations) and 92 cross-plane conformance assertions. Quality and defensive review passed for the corrected code. See the [OCR plan checkpoint](../plans/2026-12-04-ocr-first-protected-chat-documents.md) for scope and results.

The local gateway was rebuilt and the previous image retained. BudgetMind's authenticated preflight confirmed ATP v3 and the expected disabled attachment capabilities. Both Wiki flags remain off; the update did not enable any real provider, upload a file or send a turn. Activation with a writable bucket requires replacement and verified revocation of the exposed project key. No commit, push or remote deployment.
