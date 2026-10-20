---
document_type: mycelium-plan
plan_id: 2026-10-20-original-chat-files
status: in-progress
created_at: 2026-10-20
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-20
last_updated_at: 2026-10-20
---

# Original chat files without automatic OCR

## Current execution snapshot

- **Status:** In progress.
- **Baseline identity:** 2026-10-20-original-chat-files, version 1.
- **Execution baseline:** Clean Envai feature/native-chat-files worktree from origin/alpha at 2e388c28db9a2b5ffb87395459e6571cebac833b. Separate clean PHP SDK feature/native-chat-files checkout from origin/main at 80e0ade2a0fa479efca8a715a8adb15a184048d6. BudgetMind retains its approved dirty feature/movements worktrees.
- **Active phase:** Phase 1: recover isolated verification setup and implement the Envai original-file contract.
- **Last verified checkpoint:** Research and governance scope reviewed; original and SDK worktrees verified. The interrupted setup left only ignored verification resources, not source changes.
- **Last successful checks:** Git baseline/default-ref checks; code and official provider contract inspection.
- **Open blockers:** None to development. SDK publication and deployment are separate approvals, not implied by development permission.
- **Required approvals and gates:** User approved original files directly to the model, no automatic OCR, and a separate Envai worktree. OCR tools are explicitly future work. Preserve other checkout work, consumer previews, production data and credentials. Independent delta tests, coverage, quality and focused security gates required.
- **Next action:** Finish owned test environment, then implement the coupled server contract and SDK support with separate owners.

## Planner baseline

### Problem statement

The existing native attachment path is not native model input. It uploads an original, queues wiki conversion/OCR, waits for derived Markdown, then appends that text to the prompt. BudgetMind also uploads a separate wiki source, which independently triggers conversion even though wiki indexing is disabled. The user explicitly replaces this behavior: upload originals, send them through native model content parts, and leave OCR to a future agent tool.

### Research and evidence

- Envai AttachmentService creates FileConversionJob and queues ConvertWikiSource. MessagePreparation requires completed conversion and reads only the derivative. The Go provider serializes string content only.
- Chat context, hydration, fork, compaction and delegation need deliberate original-file handling; adding base64 only to the first HTTP request would lose the file on subsequent model calls or expose content in public snapshots.
- Wiki SourceUploadService always schedules conversion. SourceStagingService already handles outbox independently. A separate explicit original-only upload mode is needed; normal wiki ingestion must retain its existing default.
- Installed PHP SDK DTOs accept arbitrary conversion status strings, but wait() recognizes only completed/failed. Source uploads have no processing-mode argument. A separate SDK checkout is available for the additive contract change.
- Official [OpenRouter PDF documentation](https://openrouter.ai/docs/guides/overview/multimodal/pdfs) requires an explicit file-parser PDF engine of native to avoid automatic Mistral OCR fallback. Omitting plugins does not disable parsing. Private originals can use bounded base64 data URLs, without public storage URLs.
- The model catalog has architecture.input_modalities. The official [endpoint specification](https://openrouter.ai/docs/api/api-reference/endpoints/list-endpoints) places architecture on the model response, not necessarily each provider endpoint. Do not build admission around an undocumented per-endpoint field or confuse image capability with native PDF capability.
- Image-format expectations and provider driver directives concern image-generation normalization. The area metadata, output-asset criteria and explicit image-capability wording establish that they do not require OCR for Go chat inputs. Existing image-generation behavior remains unchanged. Chat and wiki persistence are explicitly outside the generation-specific two-hour retention rule, while private storage and no-public-URL discipline remain applicable.

### Hypotheses, decisions, and rationale

- Preserve public upload, attachment ID and message attachment_ids conventions. New native uploads become ready once the original is durably stored and validated, without converter jobs, transcription, Markdown preparation or conversion costs. Represent no conversion explicitly, rather than inventing a converted derivative.
- Add conversion status not_required and capability discovery for original chat delivery and original-only wiki source staging. SDK polling treats ready plus not_required as terminal. Existing text-only calls and legacy accepted converted snapshots remain compatible.
- Wiki upload gains optional processing=original; omission keeps existing conversion behavior. Original mode stores the original and stages a source in inbox without conversion or wiki maintenance. Outbox withdrawal remains unchanged. Idempotency includes the mode without breaking existing default-mode fingerprints.
- Do not force automatic wiki creation into all native attachment uploads. Keep chat transport and workspace source ingestion separate; the consumer selects original-only staging for its own native attachments.
- File bytes are private content, never metadata. Persist immutable accepted-input references and checksums in the authorized content store, not public event bodies, traces, usage records, error text or metadata journals. Do not persist data URLs in publicly serialized context. Storage copying, encoding and integrity checks are not OCR and must preserve exact original bytes.
- Resolve originals through server-controlled owner/workspace/chat authority, bounded reads and hash verification. Never fetch an arbitrary client-provided URL/path. Accepted-input retention, withdrawal, expiry, deletion, concurrent submission, idempotent replay and cleanup need explicit tests; retries must not create duplicate paid work.
- Restore cannot manufacture file authority. Hydration and authorized server-side fork must preserve valid accepted content while public snapshots stay metadata-safe. Compaction and delegated agents must not silently lose files; capability checks apply to their resolved models too.
- OpenRouter receives original native content parts, with explicit native PDF engine and trusted routing preserved. No automatic alternate model, parser, OCR or transcript fallback. Unsupported formats/models fail explicitly before paid transport when the limitation is known; do not promise that every model accepts every binary format. Keep public Envai contracts provider-neutral.
- The upload itself and model response still take time. Remove the conversion wait, not durable upload, authorization, integrity or network bounds.
- This is a medium+ cross-plane and schema-sensitive task. The initial schema/control-plane/private-input slice has one backend writer. Avoid competing schema implementations and first freeze the shared contract; only independent files/repositories may be implemented concurrently. A broad race of incompatible storage schemas is prohibited.
- No paid acceptance probe, production rollout, remote sync, SDK release, tag or push is authorized. Use synthetic files and provider fakes. Preserve the unrelated tenancy branch and active BudgetMind services.

### Planned phases

#### Phase 1: server contract and original-file lifecycle

- **Objective:** Native original delivery and wiki original-only staging with safe content retention.
- **Planner predictions:** Attachment services, original-file validation, MessagePreparation/private snapshot handling, source ingestion, resources/contracts and a small incremental Laravel migration where needed. Existing migrations remain immutable; no data migration or production mutation.
- **Proposed steps:** Finish isolated PHP/PostgreSQL/Go verification; add native upload/readiness and original-only wiki mode; establish provider-neutral immutable content references and safe resolution; update canonical/mirrored OpenAPI.
- **Predicted verification:** Native upload creates no conversion job; original SHA unchanged; original inbox creates no OCR/transcription/wiki run; retry, scope, withdrawal, replay, expiry and size-bound tests; old wiki conversion unaffected; APR coverage >=90% and executable delta >=80%.
- **Completion criterion:** Reviewed contract and tested server lifecycle with no automatic conversion side effects or content leakage.

#### Phase 2: execution-plane native model transport

- **Objective:** Original files reach the model, including later context/delegation paths.
- **Planner predictions:** Provider message content parts, attachment resolver/client, chat/private persistence and runtime context handling, model modality admission, OpenRouter wire mapping and metadata redaction tests.
- **Proposed steps:** Integrate native references into turn admission and context; resolve bounded bytes only for provider transport; require native PDF engine and preserve trusted-provider rules; cover hydration/fork/restore/compaction and child agents.
- **Predicted verification:** Go unit/race/vet and consumer contract suites; fake provider decodes the submitted original and compares hashes; negative tests prove no OCR fallback, no bytes in events/journals and no paid call on unsupported input or integrity/scope failure.
- **Completion criterion:** Actual provider request serialization contains originals, not OCR text, and content remains available only through authorized context paths.

#### Phase 3: SDK and BudgetMind integration

- **Objective:** SDK clients understand ready originals and can explicitly stage originals in inbox; the consumer removes conversion-only waiting.
- **Planner predictions:** Additive optional SDK source-upload parameter, polling/DTO tests and updated contract fixtures; consumer native readiness/capability and source-upload calls; existing SDK preview/deletion UX retained.
- **Proposed steps:** Implement and test SDK support; integrate against the verified development SDK without patching installed vendor source or inventing a released version. Determine the reproducible consumer dependency handoff before changing its lockfile. Fail closed rather than silently use OCR on older servers.
- **Predicted verification:** SDK CI commands and full suite, consumer targeted/full tests and existing fixture browser checks, no automatic conversion in either branch, unchanged ordinary company library behavior.
- **Completion criterion:** Compatible SDK and consumer behavior verified; any package publication/deployment prerequisite explicit and never disguised as an installed release.

#### Phase 4: review, cleanup and handoff

- **Objective:** Independently verify the combined delta and document readiness accurately.
- **Planner predictions:** Focused correction loops, code/contract documentation updates and no unrelated source changes.
- **Proposed steps:** Run declared checks independently, quality and focused security review; inspect current PR templates; record coverage and runtime limitations; remove owned test resources and retain requested previews.
- **Predicted verification:** Frozen source manifests, no collateral changes, test/coverage evidence, PASS gates, no secret or original-file content in logs/snapshots, isolated test environment removed.
- **Completion criterion:** All applicable code gates pass or precise unresolved blockers are reported; no claim of remote deployment or paid acceptance without evidence.

## Execution ledger

### Ledger rules

Only the orchestrator updates this ledger. The baseline remains immutable. Subagent claims require independent source/artifact/test verification. Trace files are excluded from frozen code review packages.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-20: research and setup resumption

- **Event:** User resumed after verification setup was interrupted.
- **Planner prediction:** Isolated new worktree avoids mixing the ongoing tenancy rewrite into native files.
- **Subagent claims:** SDK cloned cleanly from main; Envai setup interrupted before a completion report.
- **Orchestrator finding:** Both feature branches contain no code changes. Two owned Podman containers and ignored verification files remain. The setup transcript ends with Request aborted, so continuation is a resumed bounded task, not provider-failure routing.
- **Independently verified facts:** Envai HEAD matches freshly fetched origin/alpha; SDK HEAD matches its resolved default main. No source change exists in either checkout. Original tenancy checkout and consumer services were not switched.
- **Decision and impact:** Preserve useful setup progress and resume it; do not recreate existing user resources. Image-governance conflict was rejected after reading full scope and independent analysis. Official endpoint docs also correct the preliminary per-endpoint-modality assumption.
- **Next action:** Complete hermetic setup, then begin implementation with the shared contract above.

### Phase 2 execution checkpoints

### Phase 3 execution checkpoints

### Phase 4 execution checkpoints

## Plan-variation ledger

## Closure evidence

### Final outcome

Pending.

### Quality and security evidence

Pending implementation.

### Operation record

Create a compact original-chat-files operation linked to this plan; no prior Envai attachment operation exists in this baseline.
