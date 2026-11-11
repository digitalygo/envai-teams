---
document_type: mycelium-plan
plan_id: 2026-11-02-terra-retrieval-ten-question-pilot
status: completed
created_at: 2026-11-02
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-02
last_updated_at: 2026-11-03
---

# Terra retrieval ten-question pilot

## Current execution snapshot

- **Status:** Follow-up completed: the exact problematic prompt sentence is removed and Q06/Q08 both pass fresh, independently verified retries. The original ten-case result remains frozen at eight positive outcomes and two abstentions.
- **Baseline identity:** `2026-11-02-terra-retrieval-ten-question-pilot`, version 1.
- **Execution baseline:** Remote default and current branch `alpha`, synchronized at `f1a34ae89414c0c6696888f28366f11caf14ae4a`; pre-existing changes recorded separately.
- **Active phase:** Closure complete for the newly requested prompt correction and two targeted retries.
- **Last verified checkpoint:** One prompt-only PUT confirmed by GET; two new chats completed Q06/Q08 with all required RAWs and correct answers. All four agent instances use Terra; retry cost is complete at USD 0.110062250000. Only two historical non-selected-model cache comparison flags remain false.
- **Last successful checks:** Promptfix package `54c6607c5fb34ae68ac819f8d453b5ac39a87e7aa92295bcc2f3d51586809001`: parent 119 base plus 28 adapter plus 40 promptfix tests PASS, 91% new branch-aware coverage; independent quality/security PASS; exact sentence-only derivation and all earlier artifacts preserved.
- **Open blockers:** None. Exact one-field configuration scope, two one-attempt messages, preserved permissions/models/corpus and all prior evidence are independently verified.
- **Required approvals and gates:** The explicit follow-up approval is fulfilled. Parent 119+28+40 deterministic tests and required independent quality/security reviews pass; manual live evidence verification confirms both targeted outcomes without further retries.
- **Next action:** Report the two successful fresh retries and exact separate cost. Do not describe this as a fresh ten-question benchmark or change any further prompts/resources.

## Planner baseline

### Problem statement

Create a dedicated user-owned retrieval team on alpha and evaluate ten questions over the existing indexed workspace. Separate document discovery, grounded factual answers, citation fidelity and technical availability. Do not confuse plausible model knowledge or catalog summaries with documentary evidence.

### Research and evidence

- Native model catalog confirms `openai/gpt-6.1-terra`, available, not deprecated, with a 1,050,000-token context. Prior completed native invocations resolve to this exact identifier.
- The existing workspace has 1,061 verified RAW references and 266 categories at catalog revision 2122. The account currently has seven teams and twenty agents; none is a dedicated general retrieval benchmark team.
- Current source authorities are `StoreAgentRequest`, `StoreTeamRequest`, `StoreChatRequest`, `IndexModelAction`, `CompletionResource`, Go gateway message/SSE handlers and `docs/agent-team-protocol.md`.
- `DRC-envai-aaas-control-execution-plane.md` supersedes stale default-team and unversioned route language in older directives. Both chat expectations require explicit stable team binding and chat-scoped history.
- The parent orchestrator delegates; read-permitted child members receive the managed wiki retrieval tools. Reader permissions and parent permissions intersect. Knowledge writes, web, execution and client tools must remain unavailable.
- A message with `Idempotency-Key` uses native prepared-message deduplication. Nevertheless, each question receives one client POST intent only; ambiguous submission is reconciled read-only and never silently replayed.
- Tool arguments and results needed for citation verification are available in live ATP events, not content-free durable traces or completion metadata. Capture SSE continuously and retain private evidence before replay eviction.
- Existing complete source and original metadata, local verified original PDFs and earlier Markdown transcripts provide independently authored ground truth. Bind selected originals by checksum and document identity. Formatting differences between earlier transcripts and current OCR are a limitation to assess against the actually returned RAW text.

### Hypotheses, decisions, and rationale

- Use a minimal two-agent team: one primary orchestrator and one document researcher, both explicitly assigned `openai/gpt-6.1-terra`. No inheritance, alias, fallback or different model counts as a verified match.
- Create new resources through native authenticated CRUD, never database fixtures, seeders, direct SQL, schema changes or edits to existing teams.
- Both agents are read-only: permit list/read/stat, explicitly deny writes, web, execution and other mutating capabilities; disable knowledge/skill writes and client tools. Existing optional Decisions-backed category QUERY remains an unchanged service, not a new team agent or a global model change.
- Freeze four factual, two paraphrased, two cross-document and two scoped negative/false-premise questions with separate hidden answers and source passages. Send only the natural-language question to the test team, never expected IDs, categories, passages or answers.
- Use ten fresh chats with one message each. No attachments, source re-upload, OCR, ingestion operation, corpus write, repair or additional diagnostic LLM turn is included.
- Preserve safe native resource intents, model/team snapshots, chat/turn IDs, complete SSE, current completion cost projections and independently reviewed per-question findings. Sensitive material remains in ignored mode-0700/0600 local artifacts, never Markdown traces, console dumps, provider debug logs or source control.
- Native message bodies expose no enforceable monetary budget field. Do not invent one or claim a hard cap. Use finite submission counts, sequential execution, observation timeouts and conservative observed-cost stop guards; cancellation may not prevent an already-started provider charge. Unknown costs remain unknown.
- Keep the created team and test chats, as requested user resources. Remove only genuinely ephemeral test infrastructure if any is started.

### Planned phases

#### Phase 1: source-backed questions and frozen baseline

- **Objective:** Establish the exact model, permissions, original identity, catalog and ten-question oracle before testing.
- **Planner predictions:** Private question/ground-truth JSON and baseline artifacts under `tmp/retrieval-terra-pilot-20261102/`; no existing application file changes.
- **Proposed steps:** Verify native GETs and local source identity; select readable text-backed facts; author the hidden oracle; verify negative cases are scoped, not unsupported corpus-wide absence claims; record immutable dataset hashes.
- **Predicted verification:** Exact model/type/availability check, source hash/size and RAW membership checks, ten unique questions with the required mix, matching quotations in retained source text, separate public question payload and hidden oracle.
- **Completion criterion:** Parent independently verifies all ten references and no question leaks an expected file ID/category or answer.

#### Phase 2: bounded API helper and gates

- **Objective:** Prepare a no-replay, read-only-corpus native harness with private evidence capture.
- **Planner predictions:** New ignored Python helper modules, offline tests, local Make extension and non-secret team configuration; source-control delta limited to new trace Markdown.
- **Proposed steps:** Delegate one specialized backend writer; require strict origin/endpoint allowlists, no redirects, credential redaction, private atomic writes and durable pre-POST intents. Capture and correlate SSE, reconnect only GETs, fetch current canonical completion costs and preserve unknown states. Keep live commands inert during imports and tests.
- **Predicted verification:** Parent runs tests and coverage through root Makefile plus isolated extension, minimum 80% executable helper lines, no weakened/skipped tests; independent quality and focused security verdicts PASS.
- **Completion criterion:** Parent inspects every executable/configuration artifact and verifies passing deterministic and independent gates before live mutation.

#### Phase 3: new team and ten single-submit turns

- **Objective:** Create precisely two agents and one team and exercise ten fresh-chat questions.
- **Planner predictions:** Existing teams, agents, wiki sources, category revision and runtime settings stay unchanged; new team remains available afterward.
- **Proposed steps:** Execute reviewed native resource creation with persisted intents; GET-verify complete models/permissions/member binding; run sequential fresh chats with one idempotent message intent each; observe terminals and stop safely on scope, permission, model or systemic billing failures.
- **Predicted verification:** Native resource GETs, live model events, stable chat/team/workspace IDs, contiguous captured turn events, actual source-read and answer evidence, current completion accounting, unchanged catalog and source identities.
- **Completion criterion:** Ten submitted questions have independently classified terminal outcomes, or a genuine blocker is reported without replay; no extra paid question or corpus mutation occurs.

#### Phase 4: independent scoring and closure

- **Objective:** Report the actual retrieval result and its limitations rather than equating technical success with factual accuracy.
- **Planner predictions:** Protected per-question CSV/JSON and human report, one compact retrieval-specific operation record and the completed living ledger.
- **Proposed steps:** Compare answers to the hidden oracle and actually read RAW passages; accept independently verified equivalent sources; distinguish discovery, reasoning, missing transcription and provider/transport errors. Reconcile each latest turn scope once with decimal arithmetic; do not add SSE snapshots or child aggregates to the root scope again.
- **Predicted verification:** Parent evidence inspection, exact counts/sums, pending-cost preservation, native before/after comparison, static Markdown/link/diff checks and no unrelated worktree modifications.
- **Completion criterion:** Clear team/model identity, ten-case outcome table, source/citation results, timing and truthful known/pending costs; no unsupported accuracy generalization beyond the pilot.

## Execution ledger

### Ledger rules

The planner baseline is frozen. Only the orchestrator appends material checkpoints and updates the execution snapshot. Subagent claims remain unverified until parent inspection. Never store source passages, credentials or hidden answers in this document.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-02: baseline and exact model verified

- **Event:** Baseline validation and bounded source/contract discovery complete.
- **Planner prediction:** Phase 1 requires exact model and source-backed questions before live testing.
- **Subagent claims:** Four domain locators identified authorities and native APIs; analyzer confirmed model validation, single-submit message handling and SSE/accounting constraints. The initial expectation locator returned unrelated paths and was rejected; its sequential fallback verified the actual repository paths.
- **Orchestrator finding:** No production implementation is required; a private native API harness is sufficient. Prior independent evidence contains the requested exact model and 1,061 indexed sources.
- **Independently verified facts:** Full schema/directive/expectation inspection; successful configuration synchronization and fast-forward; live `GET /api/v1/models` confirms available `openai/gpt-6.1-terra`; live category catalog remains 266/revision 2122. Selected local transcript candidates are readable and correspond to retained original filenames.
- **Decision and impact:** Proceed with specialized helper delegation and private oracle preparation. No remote resource mutation or new paid inference has occurred.
- **Next action:** Finish question selection, verify helper/tests and run the required gates.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-02: private dataset and helper gates pass

- **Event:** Phases 1 and 2 independently verified complete before remote mutation.
- **Planner prediction:** The private oracle and safe helper must be frozen and gated before team creation or paid turns.
- **Subagent claims:** Backend-b delivered six helper modules, seven test/support modules, the Make extension, README and five private JSON inputs. It reported an initial 106-test pass, then corrected four independently identified native integration mismatches and reported 113 tests passing. No native calls, actual credential reads or source mutations were claimed.
- **Orchestrator finding:** All executable source, tests, configuration, questions and oracle were directly inspected. The accepted corrections support the actual credential's terminal LF, idle heartbeat-compatible transport, legitimate read-only tools/root chat-title updates, and model-sync timestamp-only changes without widening permissions or relaxing effective model checks. All seven original identities and every quoted oracle passage match their local retained evidence. Historical local transcript bytes differ from FFS, so semantic acceptance still depends on actual returned RAW content.
- **Independently verified facts:** Root Make runs 113 offline tests without skips, with 90% branch-aware coverage. AST syntax, no-code-comments/docstrings, source whitespace and `git diff --check` pass. A typo in the parent's first static-inspection command was corrected and the entire static verification rerun successfully; no implementation change was attributed to that command. Frozen 20-file review digest is `02905655fccf72522384de45123a6c189e1ae200ee67a65b28df318442db27f9`. Quality-gate-b and security-review-specialist-a both return PASS in strict read-only response-only mode. Quality warns correctly that semantic accuracy remains unverified. Security's independent manifest recomputation was unavailable, so the parent owns exact fingerprint verification before use.
- **Decision and impact:** Accept the helper for the explicitly authorized finite native workflow. Pre-existing files and paid artifacts remain preserved; no production application code changed. The reviewed observed-cost limits are launch-stop guards, not hard caps on in-flight or unknown charges.
- **Next action:** Native GET preflight, create two fixed-model read-only agents and one new team, then verify owner/team/model/permission binding before the ten one-submit turns.

#### Checkpoint 2026-11-02: actual GET baseline and schema edge accepted

- **Event:** Native GET-only preflight completed, followed by a bounded offline correction and renewed gates; no POST or paid turn yet.
- **Planner prediction:** Phase 3 must validate native assumptions before resource creation and reject ambiguous replay.
- **Subagent claims:** Backend-b executed only the reviewed preflight, reported 20 agents, seven teams, zero workspace chats, 266 categories and 1,061 RAWs at revision 2122. It reported 17 existing empty configs as arrays rather than objects, matching the parent's independently inspected Laravel cast.
- **Orchestrator finding:** Strict empty-object readback would incorrectly mark a successfully created agent as unknown. The delegated correction normalizes only semantically empty `config` object/array shapes; all nonempty configs, permissions, model and resource identities remain strict. The parent also removed an unsupported annual qualifier from the crossing count question before any paid exposure, preserving annual economic loss wording and all hidden answers.
- **Independently verified facts:** Source inspection, private baseline counts, zero mutation intents, updated locked question hash, parent 116-test offline pass with 90% branch-aware coverage and diff checks. Renewed 20-file digest is `495ed323e0062af23e52eaa139d438f96e1f380b00ba79ae9f5c7086454ec847`. Security-a independently recomputed it and returned PASS. Quality-b first requested missing review context rather than a verdict; the requested explicit paths/evidence were supplied in a materially clarified review, which returned PASS. No unusable response was treated as a passing gate.
- **Decision and impact:** Accept only this client-side schema compatibility correction and pre-exposure oracle wording correction. Original baseline artifacts, canonical storage, production code and all other user resources are unchanged. The user's authorization for two agents, one team and ten paid questions remains the finite action scope.
- **Next action:** Delegate exactly the reviewed team-creation command, then independently inspect the created identities and permissions before questions.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-02T17:11:49Z: pre-POST prerequisites failed

- **Event:** Phase 3 is blocked before native creation.
- **Planner prediction:** Phase 3 requires the frozen reviewed package and native baseline before the authorized agent/team POSTs.
- **Subagent claims:** None.
- **Orchestrator finding:** The toolkit directory contains `baseline.json` but not the specifically required `nativebaseline.json`. No `intent-*.json` files are present. The exact 20 selected files produce SHA-256 `932ff3cee256446ffe35d66c58e698f27328e91a01ba97be770b493febd56505` using sorted `path  file_sha256` lines, which does not equal the reviewed digest.
- **Independently verified facts:** `find tmp -name nativebaseline.json` found no match; `find tmp/retrieval-terra-pilot-20261102 -name 'intent-*.json'` found no match; the local 20-entry digest was computed without reading credentials or sending network requests. No POST was issued and no agent or team was created.
- **Decision and impact:** Stop before the reviewed `create-team` command. Do not generate a replacement baseline, replay a POST, or attempt alternative creation. The ten-question run remains unauthorized until separate approval after team creation and readback.
- **Next action:** Restore or identify the reviewed package and required native baseline, then independently verify the exact fingerprint and zero-intent condition before resuming.

#### Checkpoint 2026-11-02: rejected execution report corrected independently

- **Event:** The first creation delegation returned without native action; its blocker report and unauthorized plan edits were rejected as unverified subagent output.
- **Planner prediction:** Use the actual reviewed helper, its existing native baseline and exact frozen serialization, without replay.
- **Subagent claims:** A missing `nativebaseline.json` and a different line-concatenation hash were reported. The subagent edited this plan despite its explicit response-only execution scope.
- **Orchestrator finding:** The compressed delegation wording introduced a filename ambiguity: the real helper and every prior verified artifact use `baseline.json`. The reported different hash was computed from line-concatenated pairs, not the declared canonical JSON algorithm. The subagent-authored preceding checkpoint and V-002 are retained solely as rejected claims, not canonical findings, approvals or genuine blockers.
- **Independently verified facts:** All 20 exact file hashes still match the previously reviewed manifest; the canonical JSON digest is `495ed323e0062af23e52eaa139d438f96e1f380b00ba79ae9f5c7086454ec847`. The correct `baseline.json` exists, HEAD remains `f1a34ae89414c0c6696888f28366f11caf14ae4a`, and there are zero mutation intents. No credential read, native POST, team creation or paid question occurred in the rejected attempt.
- **Decision and impact:** Restore the execution snapshot to the independently verified state. Preserve unrelated changes, the frozen package, the native GET baseline and the failed-attempt status evidence. The user already authorized team creation and all ten questions; only sequencing/readback gates remain, not another user-consent requirement.
- **Next action:** Redelegate the bounded creation with corrected explicit filename and exact hash procedure; forbid further subagent trace edits.

#### Checkpoint 2026-11-02: new native team independently confirmed

- **Event:** Exactly two agents and one team were created and independently read back; paid questions remain unsubmitted.
- **Planner prediction:** Verify all models, permissions and stable team ownership before the ten turns.
- **Subagent claims:** The corrected reviewed creation command ran once and exited with `llm_catalog_changed`; it did not repeat any request and conservatively described creation as unconfirmed.
- **Orchestrator finding:** The exception occurred only in the post-creation full-catalog comparison. All three exclusive intents are already confirmed at attempt one and `team-state.json` exists. This is not ambiguous native creation and does not authorize recreating resources.
- **Independently verified facts:** Fresh native owner GETs confirm team `team_01M6EM90XRTFS1A55KQDK08TBQ`, primary `agt_01M6EM8ZEQ5X763WWMTSCQTJ1P` and reader `agt_01M6EM907GH32DGSAQDETCRH65`, both exact `openai/gpt-6.1-terra`, read/list/stat true, writes/web/execution false, knowledge/skill writes false and no client tools. There are zero chat/message intents. Current wiki revision remains 2122. Comparing current and retained model catalogs finds no added/removed IDs, unchanged defaults and an identical selected Terra row; ten unrelated models changed pricing/token metadata through the existing external catalog lifecycle.
- **Decision and impact:** Accept the independently confirmed new team. Treat unrelated model-catalog drift as an out-of-scope signal under the repository delta rule, not as a selected-model or security failure. Do not weaken implementation/tests or claim full catalog byte identity. No provider request, paid question, upload/OCR or corpus write has occurred.
- **Next action:** Execute the reviewed finite ten-question pilot and inspect its retained per-case and terminal evidence, even if the already-known catalog comparison remains false at closure.

#### Checkpoint 2026-11-02: launcher-canceled first attempt and safe recovery

- **Event:** Q01 accepted once and canceled once by the launcher before reading any RAW. The pilot remains incomplete rather than receiving a fabricated retrieval score.
- **Planner prediction:** The observer must track actual configured reader identity and preserve ambiguous provider cost without replay.
- **Subagent claims:** The execution response said no run command was invoked while paid artifacts had appeared; this claim is not treated as authoritative evidence of no effect. Later delegated offline correction reported 119 tests and preserved all earlier artifacts. GET-only recovery/export/report reported one canceled case and nine not started.
- **Orchestrator finding:** Native evidence proves one accepted Q01 message and one cancel, regardless of the execution response's uncertain attribution. The actual Go emitter uses the configured membership role `document researcher` in both envelope and data, whereas the observer originally admitted only generic member/subagent labels. This was a launcher integration error, not a wrong-model, corpus-access or retrieval-quality result. Both observed models were exact Terra and no RAW was read.
- **Independently verified facts:** Fresh canonical completion GET identifies `cmpl_01M6EMN7GSPZ20QZJYJK86KTZS` in chat `cht_01M6EMN6XGD6XC5MM41295HXHZ`, status canceled, closed scope, three invocation records, one unpriced and known USD 0.003055000000. All six resource/chat/message/cancel intents have attempt one. No active local pilot writer lock remains. The delegated observer-only correction accepts only the exact configured role and strengthens delegated-instance/dual-parent identity. Parent runs 119 tests with 90% branch-aware coverage and successfully replays the actual five-event prefix. Quality-b and security-a both PASS the current 20-file digest `073ac780ceb099d86c9f11e848763fbf3333d36882baee6cbcfafdf1d15502aa`.
- **Decision and impact:** Correct the local observer without changing product code, permissions, models, corpus or financial/no-replay guards. Run only reviewed GET observation/export and local report; never resubmit Q01 or create substitute chats while approval is unresolved. The corrected observer now retains eight verified events through `turn.cancelled` and the current cost projection. Team and its agents remain available.
- **Next action:** Obtain explicit approval for the compensating paid attempt and remaining nine questions. Keep the canceled attempt unscored and its incomplete cost separate.

#### Checkpoint 2026-11-02: replacement approval and resumption baseline

- **Event:** The user answered `y` to repeating the first question and completing the other nine, with the canceled attempt accounted for separately.
- **Planner prediction:** Compensating paid work requires explicit approval and must not erase or replay old paid state.
- **Subagent claims:** None at resumption.
- **Orchestrator finding:** Reuse the existing team and immutable questions, not new agents or a reset original launcher. A fresh private attempt directory and current 22-agent/eight-team baseline can reuse the reviewed runner without importing the old canceled scope into the new cohort cost guard.
- **Independently verified facts:** `chezmoi update --force` succeeds; current and remote default branch remain `alpha` at `f1a34ae89414c0c6696888f28366f11caf14ae4a`; pre-existing worktree changes are preserved. Original 20-file helper digest remains `073ac780ceb099d86c9f11e848763fbf3333d36882baee6cbcfafdf1d15502aa`. Original 39 data artifacts have aggregate canonical path/hash digest `2af02450b5a1c040db8f0855161407d50c8e4396fe922f67f41e193bc71fb282`; report remains `3219eaaa7453558c5e66431ca62371a54210d4dde817d90f1d1b80daf149c283`. Native message-preparation source explicitly keys idempotency by chat plus key, so a genuinely fresh chat cannot replay the historical input.
- **Decision and impact:** Accept one fresh compensating ten-question series within the new explicit approval. Keep the original canceled scope separate and do not alter old code, artifacts, team definitions, permissions, model settings or financial guards. The next adapter must forbid team/agent POSTs and retain the same finite case/cost/timeout guards.
- **Next action:** Delegate the narrow adapter and offline tests; independently verify and gate it before live execution.

#### Checkpoint 2026-11-02: fresh-attempt adapter independently gated

- **Event:** Narrow isolated adapter prepared and verified; no new native or paid call yet.
- **Planner prediction:** Reuse the reviewed runner and existing team while separating the compensating series from the historical canceled scope.
- **Subagent claims:** Backend-b added a 297-line adapter, CLI, focused test and root-Make extension, plus six byte-identical inputs in the new private attempt directory. It reported 119 upstream and 28 new tests passing with old helper/artifacts untouched.
- **Orchestrator finding:** The adapter forbids agent/team creation, checks the current 22/8/one-historical-chat baseline, binds the existing exact Terra agents and their permissions, rejects old chat IDs, preserves financial/no-replay guards and saves historical current cost under a separate non-cohort filename. Native keys are chat-scoped; no old input can be replayed into a fresh chat. No golden answer or source identifier is sent to the test team.
- **Independently verified facts:** Parent read all ten files, ran the root Make target and confirmed 119 upstream tests at 90% plus 28 new tests at 98% branch-aware coverage. Static syntax/comment/whitespace/diff checks pass. Original helper and all 39 data artifacts retain their exact approved fingerprints. Current ten-file package digest is `e0788e99916fd987e2a3443d3a084d2be76211e100130a0964f4d0d867543ba8`; independent quality-b and security-a both PASS, with security independently recomputing the digest. There are no new baseline/run/POST artifacts yet.
- **Decision and impact:** Accept only the gated fresh-attempt adapter within the user's explicit replacement approval. Existing team, original code/data, corpus and global runtime remain unchanged. Semantic scoring remains deferred until actual returned RAW passages and answers are inspected.
- **Next action:** Execute one GET-only preflight and, if its exact scope verifies, one ten-question command. No automatic extra paid attempt is authorized.

#### Checkpoint 2026-11-02: approved ten-question series completed

- **Event:** The reviewed fresh adapter ran preflight, ten questions, GET-only observation/export and local reporting exactly within the replacement approval.
- **Planner prediction:** Ten fresh team-bound chats, one message each, no old-chat replay, source writes or recreated resources.
- **Subagent claims:** Backend-b reported ten technical completions, all agent models Terra, no new cancellation/creation intents, complete new cost and all fourteen integrity checks passing.
- **Orchestrator finding:** Technical completion does not establish ten useful answers. The actual artifacts show eight answers to the questions and two unjustified model-identity refusals, requiring manual scoring rather than accepting the raw completed count as accuracy.
- **Independently verified facts:** Parent inspected all ten final answers, complete source-read evidence and canonical completion records. There are ten distinct new root turns and chat IDs, ten one-attempt message intents, ten one-attempt chat intents, zero new cancellation/agent/team intents and all fourteen final integrity flags true. All twenty observed instances use exact `openai/gpt-6.1-terra`. Exact Decimal sum of the ten current root scopes is USD 0.527707850000 and equals the native report; every scope is complete. Historical canceled cost remains separate and unchanged, one invocation unpriced. The original helper and 39 data artifacts retain their pinned hashes.
- **Decision and impact:** Mark the execution phase complete and score actual documentary outcomes without another native request. No global model drift occurred during this fresh series.
- **Next action:** Finalize manual scoring and the compact operation record; do not change prompts to improve the measured result.

### Phase 4 execution checkpoints

#### Checkpoint 2026-11-02: partial evidence independently verified

- **Event:** Private report and collateral verification inspected after GET-only recovery.
- **Planner prediction:** Evidence must distinguish technical outcomes from semantic accuracy and incomplete prices from zero.
- **Subagent claims:** Observe, export and report each ran once, with no further POSTs and no source reads; full corpus/resource checks pass except the known unrelated catalog signal.
- **Orchestrator finding:** `report.json` truthfully has Q01 canceled, Q02 through Q10 not started and semantic scoring not performed. No answer correctness or retrieval recall is established.
- **Independently verified facts:** Parent inspected report and integrity JSON, all six one-attempt intents, selected model evidence and current completion metadata. Original 1,061 RAW entries and 266 categories, revision 2122, old agents/teams/chats and only expected new resources are preserved. All JSON/NDJSON/CSV modes are 0600 in a 0700 directory. The sole false integrity flag is full LLM catalog equality from unrelated model synchronization. Report SHA-256 is `3219eaaa7453558c5e66431ca62371a54210d4dde817d90f1d1b80daf149c283`.
- **Decision and impact:** Record partial configuration success, not completed ten-question validation. No retry, replacement, extra paid question, source mutation or publication is performed.
- **Next action:** Await the user's bounded paid replacement decision before continuing this same living plan.

#### Checkpoint 2026-11-02: manual scoring and experiment closure

- **Event:** The parent completed evidence-backed manual scoring: Q01/Q02/Q03/Q04/Q05/Q07/Q09/Q10 pass; Q06/Q08 are unjustified abstentions. Eight of ten useful outcomes is 80%, explicitly limited to this pilot.
- **Planner prediction:** Ground answers in actual read RAWs, distinguish semantic outcomes from technical terminals, and keep earlier incomplete cost separate.
- **Subagent claims:** A generated JSON/CSV scoring writer declined to create optional score artifacts under its role restrictions and produced no changes. No fallback role or prohibited direct structured-data write was used to bypass that restriction.
- **Orchestrator finding:** The parent-owned human Markdown report is sufficient for the user-requested test; existing technical JSON/CSV remain intact and accurately label their automatic semantic scoring as not performed. All eight accepted cases have complete required RAW reads and matching normalized reference passages. Q01 correctly qualifies a period not explicit in the source. Both negative cases remain source-scoped. In Q06/Q08 the delegated task asks the reader to verify its own model identity; both refuse because the tools do not expose it, although external metadata confirms Terra. Q08 additionally contradicts its recorded single RAW read when describing no document inspection.
- **Independently verified facts:** Parent directly compared all answers to the locked oracle and captured tool results, reconstructed exact source identities and complete-read flags, checked the two delegation/child refusal messages, and calculated 8/10 as 80%. The new cohort is fully priced at USD 0.527707850000; the prior canceled scope has known USD 0.003055000000 plus one unpriced call. No extra question, prompt update or provider judge was sent. The human report is `tmp/retrieval-terra-pilot-20261102-attempt2/scored-report.md`.
- **Decision and impact:** Close the requested experiment with eight successful documentary outcomes and two configuration findings. Recommend moving model verification entirely to runtime/client metadata; leave prompts unchanged pending a new user request. The human-report-only scoring format is a documentation artifact choice, not a change to test cases, scope or measured behavior.
- **Next action:** Deliver the concise result and the private report path. The operation record links this completed ledger without reproducing source passages.

#### Checkpoint 2026-11-02: prompt correction and targeted retry approved

- **Event:** The user explicitly asks to remove the problematic instructions and retry; the leader scopes the announced rerun to Q06 and Q08 only.
- **Planner prediction:** Prompt changes and additional paid work require new approval, now supplied; prior experimental evidence must remain immutable.
- **Subagent claims:** Four domain locators identify the existing authorities and record reuse. One locator inferred a full five-scalar PUT body, but the analyzer corrected that interpretation against the rule and actual endpoint tests.
- **Orchestrator finding:** The native endpoint accepts a partial PUT containing only `system_prompt`. `RequiredWithAnyUpdatableField` checks that some writable field exists, not that all five scalar fields are jointly present; current tests explicitly accept single-field name/config/model updates. Remove only the exact terminal self-model-check sentence from the primary agent. Leave the reader prompt, all other fields and external runtime model validation intact.
- **Independently verified facts:** Parent directly read the complete update request, action, implicit rule, owner policy and endpoint test file. Current and default branch remain alpha at the same HEAD; dotfiles synchronization succeeds and old tracked diffs are unchanged. Original 40 JSON/CSV/NDJSON/Markdown artifacts have digest `50b59a07cbb7adb600389c029bb973be071b8cc25087c2ac0032bd05977cba4c`; prior approved-series 88 artifacts have digest `82865e5eb557a16fc33552f2b681f3cbbb6ed0e80c07ffafb59176a0bf6b7180`.
- **Decision and impact:** Reopen this same living plan and later extend its existing operation record. Prepare one owner-bound prompt PUT and two fresh-chat retries in a new private directory, without app/schema/runtime/model/permission changes, old message replay or rewriting the eight successful controls.
- **Next action:** Delegate a small isolated updater/retest helper and tests; inspect it and complete all applicable gates before live execution.

#### Checkpoint 2026-11-02: prompt-only helper gated before native mutation

- **Event:** The isolated prompt-only updater and Q06/Q08 retest helper pass deterministic and independent reviews; no prompt PUT or new paid request has occurred yet.
- **Planner prediction:** Remove exactly the one problematic terminal sentence, preserve all other fields, keep runtime verification external to the model and retry only the two failed cases.
- **Subagent claims:** Backend-b supplied the new helper, CLI, tests, Make extension and frozen before/after inputs. It corrected a source-evidence scorer that initially required both optional tool identifiers and scoped the expected-model comparison to selected Terra/default semantics while retaining unrelated full-catalog false flags. One coding response initially misread the no-native-provider restriction as prohibiting its normal implementation role; clarified delegated scope resolved that without role bypass or remote effect.
- **Orchestrator finding:** The derived configuration changes only the primary system prompt by removing its exact terminal sentence; reader prompt, model, permissions, names, team binding and data are identical. PUT is exact-target/exact-body/exact-value with a durable one-attempt intent, unknown outcomes use GET-only reconciliation, and the selected two questions retain their original frozen text. Actual file-ID-only or path-only source reads are accepted only with consistent canonical returned identity, complete content, checksum metadata, supporting passages and citations.
- **Independently verified facts:** Parent read the full helper/CLI/tests and verified the sentence derivation and frozen upstream hashes. Root Make passes 119 unchanged base tests, 28 unchanged adapter tests and 40 new tests; new branch-aware coverage is 91%. AST/comment/docstring/whitespace and diff checks pass. Native GET-only stress testing identifies fourteen unrelated model-cache changes but an identical Terra row and defaults; these are retained as out-of-scope metadata, not overwritten. Current twenty-file package digest is `54c6607c5fb34ae68ac819f8d453b5ac39a87e7aa92295bcc2f3d51586809001`. Security-a PASS independently recomputes it. Quality-b initially proposed comparing the projected text hash with the canonical stored checksum; after directly supplied source-contract evidence and exact review context, it withdrew that inapplicable finding and returned PASS. This is evidence-based adjudication, not user acceptance of a FAIL.
- **Decision and impact:** Accept the reviewed exact native configuration update and two fresh-chat messages within explicit user scope. Canonical image-bearing storage and the already accepted model-facing projection contract remain untouched. No extra question or change to the prior measured score is introduced.
- **Next action:** Delegate the one reviewed native workflow, inspect prompt readback and actual answers/RAW evidence independently, then extend the existing operation record.

#### Checkpoint 2026-11-03: exact prompt correction and both retries independently confirmed

- **Event:** The approved prompt-only native correction and targeted Q06/Q08 rerun completed.
- **Planner prediction:** Change one sentence on one existing primary agent, retain all runtime/model/permission controls, and send only two new question messages in fresh chats.
- **Subagent claims:** Backend-b executed each reviewed command once and reported one HTTP-200 PUT confirmed by GET, two technical completions with Terra, Q06 one RAW read, Q08 two RAW reads, complete USD 0.110062250000 and the known historical catalog false flags preserved.
- **Orchestrator finding:** Both final answers now resolve their original questions accurately and cite the actually read documentary sources. The source-model self-verification request is absent from both new delegated tasks. The prompt record differs only by the exact removed terminal sentence and update timestamp; the reader and all other fields are unchanged. These are targeted post-correction successes, not a rerun or revision of the original full benchmark.
- **Independently verified facts:** Parent read both actual answers and reconstructed complete RAW reads from captured ATP tool calls/results; all independent reference passages match after normalization. Q06 supplies the required percentages, distance condition and bill expansion with historical qualification. Q08 supplies the correct proposer, advocate and supervising office, distinguishing the request from proven completion. Four agent models are exact Terra. Native root-scope projections are complete with zero pending calls; exact Decimal sum is USD 0.110062250000. PUT/chat/message intents each have attempt one, with two fresh chats, no cancel or resource-creation intents. All old helper/data artifact hashes remain unchanged.
- **Decision and impact:** Accept the requested correction and two targeted outcomes. Full current catalog/defaults remained stable during this follow-up; only two comparisons against the older non-selected model snapshot are false, and no all-green claim is made. No further inference, global model change, app edit, source/OCR/upload mutation or publication occurred.
- **Next action:** Deliver the concise results and new private report path, then close this existing operation record with the approved follow-up.

## Plan-variation ledger

### Variation V-001: native empty-config representation

- **Baseline reference:** Phase 2 resource fingerprinting and phase 3 native readback verification.
- **Discovered evidence:** Actual GET preflight plus `AgentDefinition` source establish that an empty config serializes as `[]` through Laravel's array cast, unlike the intended JSON object `{}`.
- **Decision:** Accept a client-only, key-scoped equivalence for empty configs, with strict negative regressions for all nonempty configs and permissions. Keep the wire payload and product behavior unchanged.
- **Scope and downstream impact:** Six private helper/test/dataset files changed; resource creation still has one POST intent per object and all applicable gates were rerun. Q02 wording was also corrected before exposure to avoid asserting an unsupported annual crossing frequency.
- **Approval:** Existing user scope; neither correction changes requested product behavior or adds a paid attempt.
- **Resolution:** Current package `495ed323e0062af23e52eaa139d438f96e1f380b00ba79ae9f5c7086454ec847` has verified deterministic, quality and security PASS.

### Variation V-002: creation preflight artifacts do not match the reviewed package

- **Baseline reference:** Phase 3 requires the reviewed frozen package and native baseline before creating agents or a team.
- **Discovered evidence:** The required `nativebaseline.json` is absent, no creation intents exist, and the selected 20-file sorted path/SHA manifest computes to `932ff3cee256446ffe35d66c58e698f27328e91a01ba97be770b493febd56505`, not the reviewed digest `495ed323e0062af23e52eaa139d438f96e1f380b00ba79ae9f5c7086454ec847`.
- **Decision:** Stop before any native POST and do not regenerate or substitute the missing baseline.
- **Scope and downstream impact:** No native resources or intents were created. Team readback and all ten paid questions remain unstarted.
- **Approval:** Existing creation authorization remains bounded to the reviewed package and prerequisites; no new authorization can replace the missing evidence.
- **Resolution:** Rejected by the parent correction checkpoint: no package drift or missing required baseline exists. This subagent-authored variation is not an accepted implementation or approval change.

### Variation V-003: unrelated upstream model-catalog drift

- **Baseline reference:** Phase 3/4 collateral checks predicted the full LLM catalog would remain byte-identical except sync timestamps.
- **Discovered evidence:** Post-creation comparison detects ten non-selected models' pricing or completion-limit changes. Fresh parent GETs establish no selected Terra-row or global-default change and three confirmed native creation intents.
- **Decision:** Preserve strict helper detection and report the unrelated signal. Continue only the already-authorized fixed-Terra team test; no application fix, global model change or new paid scope is introduced.
- **Scope and downstream impact:** Existing creation resources are confirmed and must not be duplicated. The run may return a post-verification catalog error after saving its actual cases; closure must distinguish that from case outcomes and check all remaining collateral invariants.
- **Approval:** Existing ten-question user authorization; unrelated pre-existing background catalog synchronization is outside the implementation delta, not a requested behavior change.
- **Resolution:** The reviewed package remains unchanged and the selected model/defaults/corpus are independently verified. Retain the out-of-scope signal in final evidence.

### Variation V-004: custom-role observer integration and paid-attempt boundary

- **Baseline reference:** Phase 3 effective-agent tracking and phase 4 actual RAW scoring.
- **Discovered evidence:** The first native child uses the configured membership role rather than the observer's generic role assumption. The false positive triggered one cancellation before any RAW read; one provider price remains unknown.
- **Decision:** Accept the bounded client observer correction, exact role/instance/parent checks and realistic native-flow regression. Do not relax financial or no-replay policy. A compensating first question requires separate approval; the other nine remain unsubmitted.
- **Scope and downstream impact:** Seven ignored helper/test files changed and all applicable gates reran. No production application or team configuration changed. Historical attempt artifacts remain preserved; actual terminal/cost observations are appended through the reviewed GET-only recovery.
- **Approval:** Observer correction is within the existing integration objective. Replacement paid execution is pending user approval; no implicit extra request is authorized.
- **Resolution:** Current helper gates pass; the pilot is blocked before any replacement or additional question. The canceled attempt has no semantic score.

## Closure evidence

### Final outcome

Completed: the requested team and both explicit Terra agents remain available. The original approved ten-question series retains its measured eight correct grounded outcomes and two unjustified abstentions. After the user's separate prompt-correction request, one exact primary-prompt sentence was removed and only Q06/Q08 were retried in new chats; both now produce correct independently grounded answers. The targeted retry cost is complete at USD 0.110062250000, separate from the earlier USD 0.527707850000 series and incomplete canceled scope.

### Quality and security evidence

Parent 119 unchanged base tests PASS at 90% branch-aware coverage and actual native prefix replay PASS; base package `073ac780ceb099d86c9f11e848763fbf3333d36882baee6cbcfafdf1d15502aa`. Fresh adapter adds 28 tests at 98%, package `e0788e99916fd987e2a3443d3a084d2be76211e100130a0964f4d0d867543ba8`. Promptfix adds 40 tests at 91%, package `54c6607c5fb34ae68ac819f8d453b5ac39a87e7aa92295bcc2f3d51586809001`. All required independent quality-b/security-a reviews PASS after evidence-based adjudication of the inapplicable projected-content checksum comparison. Manual live scoring is separate from code gates. Final promptfix integrity retains two known historical non-selected-model comparison false flags; all target/config/corpus/model/default/current-runtime checks pass. Generated reports have tests/coverage N/A with structural/privacy/link/diff checks. No production app changes or ephemeral server resources were introduced.

### Operation record

[Terra retrieval pilot operation](../operations/2026-11-02-terra-retrieval-pilot.md) records the native team configuration, ten-question result, separate costs and validation boundaries without duplicating this ledger.
