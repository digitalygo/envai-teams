---
document_type: mycelium-plan
plan_id: 2026-11-02-provider-billing-activation
status: blocked
created_at: 2026-11-02
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-02
last_updated_at: 2026-11-05
---

# Provider billing readiness and activation

## Current execution snapshot

- **Status:** Mistral OCR no-hold source slice completed and independently verified. The overall activation plan remains blocked on storage/runtime prerequisites; no deployment is claimed and ElevenLabs is unchanged.
- **Baseline identity:** `2026-11-02-provider-billing-activation`, version 1.
- **Execution baseline:** Approved feature branch `527fbfd`, private 2515-file baseline.
- **Active phase:** Phase 3, pending separately authorized runtime activation and its prerequisites.
- **Last verified checkpoint:** Parent verified the completed no-hold implementation, 473 mapped tests, exact delta coverage, quality/security PASS and cleanup. All 22 pre-existing container IDs/images/mounts are unchanged; no task test service, network or database volume remains.
- **Last successful checks:** November 5: 473 Pest tests / 2,989 assertions, zero mapped errors/failures/skips; Pint 863 files; changed executable coverage 510/534 (95.51%), migration 100%; 14 private helper tests with coverage 88.15%/90.08%/96.72%; 16 isolated preflight checks; quality/security PASS. Earlier slice evidence is preserved below.
- **Open blockers:** No configured durable S3-compatible storage for originals and provider-visible temporary URLs. Need the intended storage target/credentials before completing activation. PDF tool image, FFS connection/scoped tokens and role-model configuration also need completion. ElevenLabs has a documented failure-event implementation gap in addition to deferred configuration.
- **Required approvals and gates:** User explicitly approved implementation and temporary Fly approximation. Delta tests, at least 80% executable delta coverage, independent quality and focused security before activation. No Git publication or arbitrary paid-message replay.
- **Next action:** Obtain the unresolved storage/runtime inputs before proposing activation. Apply the new incremental admission-mode migration before the new source in any future authorized rollout, with backups and the normal gates. Do not automatically rerun OCR, migrate the demo or publish Git changes.

## Planner baseline

### Problem statement

Tools cannot reserve because Exa/Sprites/OCR/transcription tariffs are absent. Gateway credentials are not mapped. LLM reservations unnecessarily require usable catalog prices before the existing median/one-euro hold. Fly's published billing units differ from existing estimated usage, and the user explicitly accepts that approximation temporarily.

### Research and evidence

The [provider tariff investigation](../research/2026-11-02-exa-and-code-execution-billing.md) records official pricing sources, corrected Vertex findings, safe runtime probes, current models, provider-reported cost behavior and the Sprites API evidence limit. [Billing requirements](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md) and [billing expectations](../../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md) need narrow amendments for the user's new decisions. The [chat repair plan](2026-11-02-chat-billing-fix.md) supplies current deployment continuity and prior test patterns.

### Hypotheses, decisions, and rationale

This is medium-plus financial and runtime work. Known, separable changes use single writers, not competing implementations: the root causes and desired policies are explicit. Separate ownership avoids races on financial services and source promotion.

- OpenRouter admission retains exact median or one-euro holds and actual-cost settlement. Missing, negative or malformed catalog rates do not become zero or prevent the hold; valid complete rates may still provide optional routing caps. `max_price` absence has an unambiguous empty-object contract. Available model and usable context bounds remain required. A null completion limit uses an explicit configurable 4096-token cap clipped to context; invalid non-null limits still fail closed. No catalog data migration or per-agent MAX_TOKENS field is added.
- Exa uses official versioned operation-level conservative maxima that cover every currently allowed search type, result count and requested content option. Final settlement remains the provider-reported `costDollars`; unknown results remain unknown. No new Exa products are enabled.
- Sprites temporarily bills the existing wall-time estimate for one CPU and 0.5 GB RAM at the verified public rates, with finite lifetime and cleanup bounds. It is explicitly an approximation, omits storage and is never labeled provider-reported actual cost. Uncertain execution outcomes keep conservative financial handling. The exception is limited to Sprites and must be removed when the provider changes.
- Mistral OCR uses a pinned/version-matched OCR 4.1 tariff, not a mutable latest alias with an older price. ElevenLabs uses Scribe v2 file transcription. Both require account/model/unit agreement and bounded pages/audio duration; no invented account usage or zero-price fallback. Published rate conversion uses exact decimal arithmetic and explicit rounding.
- No application changes reach live PHP until verified because the live containers bind repository source. Tests run against a private copied snapshot and disposable PostgreSQL `testing` database without real credentials.
- Preserve the canonical wrapper's mail, preparation and gateway fixes. Only scoped source/image/config changes are promoted. Existing service credentials may be consumed from approved private files without printing or rotating them. Missing credentials block only that integration's activation, not unrelated source work.

### Planned phases

#### Phase 1: isolated preparation and authority alignment

- **Objective:** Establish safe implementation/test isolation and record the two approved policy exceptions.
- **Planner predictions:** Private source snapshot and PHP/Go harness; billing directive, billing expectation and narrow legacy Sprite pricing clarification.
- **Proposed steps:** Prepare copied source and no-egress fixture harness; amend rules without changing currency, tenancy, key, unknown-cost or no-retry rules.
- **Predicted verification:** Snapshot hash checks, dedicated testing database preflight, original live identities unchanged, Markdown validation.
- **Completion criterion:** Writers can work without touching live-bound PHP; policy wording matches user authorization.

#### Phase 2: LLM admission and provider tariff slices

- **Objective:** Implement independent LLM and non-LLM changes with mapped regressions.
- **Planner predictions:** PHP quote DTO/service/response and config plus Go spend-bound handling; tool/conversion tariffs, conversion model/account matching, exact-rate rounding and relevant reporting defaults; tests and shared fixtures as needed. No migrations or new endpoints.
- **Proposed steps:** Delegate separate ownership, then inspect combined diff. Exercise missing/negative prices, null/invalid token caps, frozen holds, actual costs above/below hold, tool denials, Exa bounds, Sprite time/cleanup bounds, OCR/audio matching and unknown outcomes.
- **Predicted verification:** Root Make scoped PHP tests/Pint and Go race/vet; coverage; cross-language contract evidence; no paid providers.
- **Completion criterion:** All delta/upstream tests pass and reviewed source has no collateral changes.

#### Phase 3: runtime preparation, review and scoped activation

- **Objective:** Make verified supported integrations available on the demo without rolling back previous features.
- **Planner predictions:** Canonical private wrapper/overlay, exact patched gateway source build, explicit credential mounts/environment and provider settings; no migrations, seeds or balance changes.
- **Proposed steps:** Verify actual live environment, image/source provenance and data metadata; freeze code/runtime package; quality/security review; promote only approved source changes and recreate only necessary consumers after checking active work.
- **Predicted verification:** Test exact deployment source as well as repository source, verify installed image/config and unchanged services, run provider-free technical readiness probes. Any live paid smoke requires explicit bounded authorization and is not assumed from static readiness.
- **Completion criterion:** Verified activation for integrations with supplied prerequisites; remaining credential blockers clearly recorded. Remove disposable resources and retain required persistent build inputs.

## Execution ledger

### Ledger rules

Only the orchestrator updates checkpoints and status. Baseline predictions remain immutable; scope changes and blocked activation belong in the variation ledger. Traces stay outside frozen executable review packages.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-02: scope and safety confirmed

- **Planner prediction:** Existing deployment and financial controls can be preserved while implementing isolated fixes.
- **Subagent claims:** Independent source analysis confirms optional-price coupling, safe conservative Exa quotes, conversion model-matching issue and policy amendments needed for the Sprite exception.
- **Orchestrator finding:** Read current quote and metering source; live PHP binds repository files. Root environment lacks the provider credentials. Standard private files exist for Exa and Mistral only; user asked for remaining paths.
- **Independently verified facts:** Branch/HEAD synchronized; 2515 hashes captured; actual live mounts inspected; no service or data changed.
- **Decision and impact:** Use a private snapshot, bounded single writers and explicit rule amendments. USD/EUR parity is unchanged despite an inaccurate locator suggestion to revise it.
- **Next action:** Prepare isolated harness and authoritative wording.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-02: isolated implementation and verification

- **Subagent claims:** Two source slices implement optional LLM routing rates, separate null completion fallback, conservative Exa holds, temporary Sprite approximation metadata/rates, pinned OCR 4.1 and exact Scribe hour-to-duration pricing. A follow-up adds Sprite credential readiness before invocation/reservation/provider execution.
- **Orchestrator finding:** Reviewed production diffs and critical tests. Fixed an upstream Go expectation for the new reporting rates, stale OCR renderer metadata, unsafe missing-key access in approximation validation and unsupported whole-second transcription rounding. Unknown outcomes, source binding, frozen holds and actual-cost settlement outside the approved Sprite exception remain intact.
- **Independently verified facts:** Root Make PHP 165 tests / 1148 assertions with no errors, failures or skips; Pint passes on 20 changed PHP files. Nine Go packages pass race tests and vet; the same packages pass against the exact deployment source with staged regressions. Parent computed modified executable-line coverage from Cobertura and Go profiles: 100% in every changed production file. Broader unrelated PHP checks exposed 11 missing Stripe SDK test dependencies and one unavailable root-Compose fixture; these were not repaired or suppressed. Conversion tests now run with private tool binaries and none are excluded.
- **Decision and impact:** Source is frozen as 33 application files. Quality initially failed only because a changed Go comment remained; delegated removal preserves executable behavior and affected tests/vet were rerun. Version 2 app manifest SHA `9c9a0753a300e5066dd59661509e0625fd7d3063ce2a1b83e6e02a9c55ea6cea`. No application source had been promoted to the live-bound repository.
- **Next action:** Review and activate the exact runtime candidate, not the unrelated repository/runtime drift.

#### Checkpoint 2026-11-05: Mistral no-hold exception approved

- **Planner prediction:** OCR required measured or bounded pages before a monetary hold, and the original provider activation slice required no schema changes.
- **User approval:** The user requests no Mistral OCR credit reservation or billing page pre-count for speed, and explicitly confirms that already-started OCR may overdraw the wallet or exceed project/key caps. New work must still reject exhausted available credit or applicable caps. Other providers, including ElevenLabs, stay unchanged.
- **Orchestrator finding:** Reusing source-bound admission records and existing settlement/recovery avoids a parallel money ledger. Normal reservation APIs must still reject zero; a dedicated Mistral OCR admission path must verify the persisted invocation, provider, purpose, active attempt, owner/claim/fence and tenancy. Frozen pricing readiness stays required, but a page maximum does not. Existing PDF validation and completeness checks are not removed merely to avoid billing estimates; no new rendering service is added.
- **Independently verified facts:** Read reservation, source-binding, quote, integration, conversion-runner and attempt services. The existing migration's positive-amount check prevents durable zero-hold records. Current feature HEAD `f7a79066d4c2e87445fbb8d4aadc84f646bdfbfd` is synchronized, and previous source/status/trace changes are preserved. The old private test harness uses an outdated source snapshot and cannot be treated as current evidence.
- **Decision and impact:** Medium-plus financial change; one backend writer, no race because a schema migration is required. Add only the narrowly necessary incremental schema support, preserve legacy nonzero holds, use current-source disposable PostgreSQL/PHP tests without real credentials, and independently run delta coverage, quality and focused security gates. A small DB authorization/admission record is not a monetary reservation and remains necessary for idempotent accounting and cap-period attribution.
- **Next action:** Delegate governance, single-writer code/schema/tests, and separately owned private test harness. Do not migrate or recreate the demo.

#### Checkpoint 2026-11-05: no-hold implementation verified and closed

- **Subagent claims:** The primary backend writer left useful partial code before an invalid-tool failure; the sequential fallback preserved and completed it. A separate writer amended only billing governance/guide, and a separately owned private harness isolated verification. No racing schema writers were used.
- **Orchestrator finding:** Dedicated persisted-source-bound Mistral admission records hold exactly zero and retain existing settlement, accounting periods and idempotency. Incremental migration `2026_11_05_000001_add_admission_mode_to_billing_reservations` defaults legacy records to reserved mode, constrains no-hold records, and refuses destructive rollback while zero records exist. The generic positive reservation API and its wire representation remain unchanged. Frozen tariff readiness no longer requires billing page maxima; existing PDF validation and completeness are retained.
- **Corrections required by parent:** Missing-admission pre-submit rejection, no unintended serialized mode field, wallet-before-reservation lock order, and safe recovery of provably unsubmitted prepared OCR with expired ownership. Recovery updates only current ownership/lease/fence after persisted source/claim and no-submission checks; it preserves tariff, payer, financial mode and periods and rejects stale workers. The first isolated bootstrap failed on missing read-only mount targets; the corrected snapshot helper creates only safe empty directories. Initial recovery assertions failed because PostgreSQL JSONB reordered tariff keys; a persisted baseline fixed the assertions without weakening type/value checks. Final Pint-only import correction changed no behavior.
- **Independently verified facts:** Root Make plus `/home/lorenzo/.cache/envai-mistral-postpaid-20261105/Makefile` ran `mistral-source-sync`, `mistral-harness-up`, `mistral-preflight`, `mistral-coverage`, `mistral-pint`, and `mistral-source-verify`. Preflight proved a fresh dedicated PostgreSQL 18 `testing` database, no DB_URL/config cache/provider credentials, private read-only source and internal no-egress network. Parent JUnit records 473 tests / 2,989 assertions, zero errors/failures/skips. Coverage was independently mapped from Clover to changed executable lines: 510/534 (95.51%); every changed executable file exceeds 80%, migration 25/25 (100%). Pint passed on 863 files. Fourteen synthetic helper tests passed with actual executable coverage 88.15%, 90.08% and 96.72%. No provider request or real accounting operation was executed.
- **Test mapping:** Billing feature/unit suites cover ordinary holds, exact settlement, periods and monetary rules; six internal admission/reserve/settle/release/notice/payload suites cover unchanged upstream contracts; all `tests/Unit/Wiki/Conversion` cover provider fakes, document validation, recovery and unknown outcomes. New focused cases cover DOCX runner submission without billing page bounds, PDF/DOCX zero holds, exhausted credit/caps and financial review, frozen tariffs, overage by two in-flight jobs, idempotency, missing/released admission, forged/current/stale claims, legacy positive holds, migration constraints and safe rollback.
- **Out-of-scope evidence:** Parent separately reproduced eleven `ReceiveStripeWebhookBillingActionTest` errors caused by missing `Stripe\\WebhookSignature` in the reused host vendor. These unrelated route tests were not skipped, weakened or repaired. The mapped Mistral/upstream suite is green; the private Composer dry-run preflight is not proof that every optional test dependency is installed.
- **Gates:** `quality-gate-a` PASS and strict read-only, response-only `security-review-specialist-a` PASS on the 24-artifact manifest SHA `6f837d3ade590c9d1e1ed5ccc228328dd0122193bbad8716942abbd9b39c889b`. Reviews found no blocking issue. A non-blocking stale documentation-status advisory was resolved with Markdown-only edits after the gate; executable artifacts and financial requirements remain unchanged.
- **Cleanup and preservation:** Parent `mistral-harness-down` removed both test containers, the internal network and database volume. Parent `mistral-no-collateral` confirmed all 22 baseline container IDs/images/mounts unchanged and no added container. Earlier incompatible Podman attempts were cleaned up; Docker was the compatible fallback. No live migration, deployment, data reset, secret/configuration change, credit mutation, provider retry, commit or push occurred. Persistent private source/evidence remain for reproducibility only.
- **Decision and impact:** The approved Mistral-only source slice is complete. The earlier DOCX billing page-bound blocker is resolved in source; storage and other runtime prerequisites still block activation. Other providers, especially ElevenLabs, remain unchanged. Full evidence is under the private harness `php/evidence/` directory.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-02: frozen activation package accepted

- **Subagent claims:** Candidate uses the existing deployed Go source plus six approved production-file changes, a complete immutable PHP snapshot, explicit Exa credential mapping, canonical/compatibility wrapper continuity and four scoped consumer recreations.
- **Orchestrator finding:** Earlier build preparation incorrectly installed wrappers without approval. Parent detected this, delegated bounded restoration and verified original wrapper bytes and unchanged running services. Build is now private-only; only the gated apply may install wrappers. A first archive tree/revision discrepancy was retained as historical evidence; it is not the accepted image.
- **Independently verified facts:** Final Go and PHP trees exactly match their recorded revisions; Go differs from the previously deployed source only in the six intended files. Candidate image is `sha256:fb3fbe3f78c99999ad563e72d5496ae4eec86c9f985f778a90dce983e61237c5`, Go revision `6b64d63c83fe5e2e9f1ab3117c9ef1eceafe20b422a874c8a6d54f64e157223d`, PHP revision `c50bee2b3af984167aaa96c8b0e48b5e984fbf2d5c9794a3f81ad999ff53f82f`. Runtime tests 52 and strict preflight pass. Parent reran affected race/vet suites after the comment correction.
- **Decision and impact:** Quality-gate-b PASS and security-review-specialist-a PASS on review manifest v2 SHA `f46b8e053f9aa7ac61078ffe771b1e717b571186dcd3641af3baebea2842dec1` (49 files). Apply may wire only the available Exa credential; Sprite/ElevenLabs credentials are still absent. Mistral tariff/source readiness is not full wiki/upload activation. No paid live smoke is claimed.
- **Next action:** Scoped apply, independent postflight and source promotion with baseline guards.

#### Checkpoint 2026-11-03: failed mount, rollback and verified correction

- **Event:** The first approved apply failed because the immutable read-only PHP source lacked `.env` and `vendor` mount targets. No application files had been promoted. Parent explicitly authorized restoring only the two wrappers and four consumers to their previous configuration.
- **Independently verified facts:** Rollback restored all twelve healthy original images; eight unrelated service IDs were unchanged. Counts, wallet balances/reservations and key states matched. The failure was deployment preparation, not a failed application test or database change.
- **Correction:** The private freeze helper now creates only a zero-byte regular `.env` placeholder and an empty `vendor` directory, validates them against symlink/type/nonempty/missing errors, and retains original read-only secret/vendor bind mounts. No secret or dependency content is copied into the snapshot. The parent independently ran a real Docker mount/start/bootstrap smoke with the exact frozen PHP tree and nested targets against disposable `testing`; it passed.
- **Gate evidence:** Parent ran 58 runtime tests, strict runtime preflight and no-active-work check. Helper coverage is 95.4% and 90%; all 33 application hashes, PHP revision and Go source revision are unchanged. Original pre-attempt baseline is archived; only the four known rollback-created container IDs were refreshed after proving identical images, mounts, networks and environment. Quality-gate-b PASS and security-review-specialist-a PASS on v3 review SHA `29a3c918b64df338b80ec4be25549041bdbe30825b22f41b6b8cd8104d2e5dbf`.
- **Current candidate:** Latest rebuilt image `sha256:667e1448a7fa008f47f0b52740aba3c7ecfca2b9386a11ecbec882027ccb869d`, same reviewed Go source revision. The previous activation marker was invalidated; a new explicit parent authorization is required for the retry.
- **Next action:** Scoped v3 apply and postflight; no new feature or financial policy change.

#### Checkpoint 2026-11-03: successful apply and source promotion

- **Subagent claims:** The explicit v3 retry installed canonical/compatibility wrappers, recreated only gateway, control plane, queue and scheduler, passed runtime checks, then promoted exactly the 33 frozen application files with baseline guards and scoped backups.
- **Independently verified facts:** Parent rehashed all 49 reviewed files and all 33 promoted application files. Twelve services are healthy. Eight unrelated IDs/images are identical to the original pre-task baseline. All ports and network memberships are unchanged. Only the three PHP source mounts changed; vendor, secret and storage binds are preserved. Gateway runs image `sha256:667e1448a7fa008f47f0b52740aba3c7ecfca2b9386a11ecbec882027ccb869d`. Its Exa credential equals the authorized private source in memory, without values or hashes emitted. SMTP, preparation token equality and enabled billing remain verified.
- **Provider-free functional probes:** Exa search/contents now quote `0.205000000000` and `0.030000000000`; Sprite exec/session quote `0.004119600000` with 300000 ms power and 5000 ms cleanup limits. `typesafe/jev-router` with negative catalog rates and `nvidia/switchyard` with null completion limit both produce usable technical quotes without routing price fields; the latter is capped at 4096. OCR 4.1 and Scribe v2 tariff model identifiers are loaded. These are readiness checks, not live paid provider execution.
- **Preservation:** Parent independently compared before/after counts, wallet balances/reservations and all API-key states; exact equality. No schema, seed, free credit, new message, project-key issuance, commit or push. A missing Sprite token still blocks before any hold or provider call. ElevenLabs credentials remain absent. Mistral key discovery does not mean full conversion/wiki activation.
- **Cleanup:** Two private harness containers, their network/database volume and two task-created Podman compiler-cache volumes were removed. All twelve demo services remain healthy. Persistent frozen source/build inputs, private runtime credentials, backups and verification evidence remain intentionally available.
- **Gate continuity:** Version 3 quality and focused security PASS apply to the unchanged deployed package. Independent postflight passes; no executable changes followed that gate. A redundant postflight judgment request asked for its input packet and did not issue a new verdict; it is not reported as another PASS.
- **Decision:** Source implementation is verified and the ready subset is deployed. The overall activation plan remains blocked, not falsely completed, until the missing provider credentials/prerequisites are supplied.

#### Checkpoint 2026-11-04: credential wiring resumed

- **User decision:** The user populated other provider variables and explicitly postponed ElevenLabs webhook work. Continue the existing activation task only where those supplied credentials permit it.
- **Independently verified facts:** Current source branch `6f61fe0` is synchronized. Root `.env` is ignored and mode `0600`; only presence, uniqueness and placeholder checks were output. `SPRITES_TOKEN` and `MISTRAL_API_KEY` are populated; `ELEVENLABS_API_KEY` is absent. No secret values, fingerprints or new account identifiers were produced.
- **Orchestrator finding:** The canonical demo wrapper uses the reviewed frozen source/image and a separate single-line Exa credential file. The preparation wrapper already delegates to the canonical entrypoint, but historical chat-fix and provider-billing standalone wrappers could recreate older configuration if reused. The new layer must preserve the immutable canonical baseline and make retained entrypoints converge without recursion.
- **Decision:** A private two-key file and four-service environment-only overlay are sufficient. Map Sprite only to gateway and Mistral only to control plane, queue and scheduler. Keep wiki/attachment flags, Mistral account/verified limits, ElevenLabs configuration, images, mounts, data and other secrets unchanged. Do not expose a public webhook, rebuild applications, migrate, issue keys, replay messages or run paid provider smoke.
- **Next action:** Delegate private staging and synthetic tests, then independently review the exact runtime delta before explicit apply authorization.

#### Checkpoint 2026-11-04: credential runtime candidate reviewed

- **Subagent claims:** New private staging package under `/home/lorenzo/.cache/envai-provider-credentials-20261104` contains the two-key file, environment-only overlay, immutable canonical base, bounded wrappers and gated rollout/rollback helpers. Nothing has been installed or restarted.
- **Orchestrator finding:** Reviewed actual source and tests. Required follow-up corrections for placeholder validation, exact baseline checking, a mistaken rejection of already enabled billing, strict post-apply credential comparison and a test that referenced the real approval marker. No live billing settings were changed. Rejected an apparent 100% coverage result caused by trace summary without missing-line accounting; the corrected measurement is authoritative.
- **Independently verified facts:** Root Make executes 41 synthetic tests successfully; actual executable-line coverage is 82.7% for `gated_rollout.py` and 86.9% for `provider_credentials.py`. Full read-only rollout preflight passes with twelve healthy live services, thirteen declared services, no active turn/wiki/conversion/queue work, exact existing IDs/images and unchanged root dotenv bytes compared only in memory. Shell syntax and repository diff checks pass. Application executable tests/coverage are N/A for this environment-only change; new helper tests and coverage are not exempt.
- **Gate outcome:** Quality-gate-b PASS and focused security-review-specialist-a PASS on the fourteen-artifact hash package `52a4671c72ecfaf1037c052063ef4ef5ec9ac0a7d0f10c9e314a286f9a32056e`. Real credential values/files are excluded from review output and hashes. Reused, unchanged older comparison helpers are an explicit review limitation.
- **Decision:** Permit a narrowly scoped apply only after a parent approval marker pins the reviewed artifact hashes. A failure may use only the preauthorized rollback of the same three entrypoints and four consumers, without touching data or bypassing active work checks.
- **Next action:** Apply and independently verify actual environment values in memory, unchanged image/source/mount/network configuration, four recreated consumers/eight preserved services, billing/wallet/key metadata and disabled conversion flags.

#### Checkpoint 2026-11-04: supplied credentials connected

- **Subagent claims:** The explicit parent-approved apply and post commands passed, installing only the reviewed three entrypoints and recreating gateway, control plane, queue and scheduler. No rollback was needed.
- **Independently verified facts:** Parent rechecked all fourteen frozen artifact hashes and independently invoked read-only postflight. Twelve services are healthy; the four intended consumer IDs changed and eight unrelated IDs are preserved. Every service keeps its original image, mounts and networks; the gateway remains `667e1448…`, and all PHP services retain the reviewed immutable source mount. Existing environment values, SMTP, matching preparation tokens and enabled billing remain unchanged.
- **Credential evidence:** Live Sprite token matches the supplied root value only in the gateway; live Mistral key matches only in the three PHP consumers. Comparisons were in memory without printing values or secret hashes. Laravel bootstrap independently confirms Mistral key present, account absent and verified limits false; ElevenLabs key/webhook absent, wiki/attachments false and billing true. Root dotenv bytes, wallet and API-key metadata remain unchanged.
- **Scope and limits:** No external provider HTTP request, execution, conversion, upload, message replay, migration, seed, credit mutation or Git publication. This proves installation, not provider authentication or successful paid work. Mistral conversion is not activated; ElevenLabs webhook is explicitly deferred.
- **Evidence:** Private apply/post proofs and `evidence/parent-post-verification.json` under `/home/lorenzo/.cache/envai-provider-credentials-20261104`. No ephemeral service was started; synthetic test directories were automatically removed. Persistent private runtime inputs and sanitized proof remain required for future recreations.
- **Decision:** The two-key wiring slice is complete. The original broader activation plan remains blocked on the stated conversion prerequisites; its earlier missing-Sprite-credential blocker is resolved.

#### Checkpoint 2026-11-04: explicit feature activation and genuine storage blocker

- **User amendment:** The user points out that both root feature flags are already true and explicitly requests Mistral activation. Preserving false flags was the previous narrow credential-wiring scope, not the desired final feature state. No root dotenv value had been rewritten; the separate demo profile failed to consume the user's settings.
- **Independently verified facts:** A corrected line-by-line dotenv inspection confirms both flags true and the four S3 credential/bucket/endpoint fields empty. An initial whitespace regex incorrectly crossed empty assignment lines; its false-positive S3 result is rejected. Runtime PHP lacks S3 settings and `pdfinfo`/`qpdf`/audio tools. FFS uses a disabled loopback-port-9 S3 endpoint. Parent read-only health probes confirm `http://ffs` unreachable and `http://ffs:8080/healthz` returns 200. Laravel reports zero pending migrations.
- **Provider evidence:** Parent made one unbilled `GET /v1/models` using the already installed Mistral key: HTTP 200 and `mistral-ocr-4-1` listed. No OCR request was submitted. Official OCR schema returns `usage_info.pages_processed` and nullable document bytes, not a monetary cost; the final amount must be calculated using the applicable versioned page tariff. No broad model-prefix matching is accepted as tariff evidence.
- **ElevenLabs audit:** Success callback verification, nonce correlation, durable spool, deduplication and conditional known-transcript retrieval are implemented. The documented `webhook_error` event is not accepted by the decoder, so it cannot finalize provider failures; its jobs may remain pending recovery. The flow is not complete merely by adding webhook configuration. Do not implement or deploy its webhook implicitly while it is deferred.
- **Decision:** No flag toggle, image change, provider activation, schema change, upload or restart was applied in this investigation. Storage is a genuine missing input, not another request for the already provided Mistral key. Continue once the intended storage target is identified; do not expose file APIs without durable storage or fabricate a DOCX page bound.

## Plan-variation ledger

### Variation V-001: missing Sprite credentials must not hold funds

- **Baseline reference:** Phase 3 requires live prerequisites before activation.
- **Discovered evidence:** Filling global tariffs while the production Sprite adapter has no token would otherwise reach provider authentication only after reserving credit, risking unknown holds for an unavailable service.
- **Decision:** Add a narrow internal readiness check before both session and one-shot invocation/reservation and before direct provider HTTP. Missing credentials return a structured configuration error without reserving or calling the provider. Configured/fake execution behavior remains covered.
- **Approval:** Within the requested safe activation and existing fail-closed financial requirements; no new paid provider or data operation.
- **Resolution:** Dedicated regression tests and nine-package race runs pass; no credentials invented.

### Variation V-002: honor explicitly requested feature flags

- **Baseline reference:** November 4 two-key wiring preserved the prior false feature flags as a scope boundary.
- **New evidence and approval:** User explicitly states both root flags are true and asks to activate Mistral. Parent confirms those values. The next activation scope must reflect true flags rather than reuse the previous disabled-feature assertion.
- **Impact:** Requires a new reviewed runtime configuration, durable storage, PDF tools and internal wiki service wiring. Existing application data and all unrelated credentials remain preserved; no reset or missing-price bypass is authorized.
- **Resolution:** Blocked on identifying/configuring private S3-compatible storage. No live changes were applied while that prerequisite is missing.

### Variation V-003: Mistral OCR charges without a monetary hold

- **Baseline reference:** OCR verified page bounds and pre-reservation, and the original no-schema-change provider slice.
- **Discovered evidence:** Mistral returns actual processed pages after OCR; DOCX billing pre-count adds rendering dependencies. Existing settlement already accepts actual costs above a hold, but the database disallows zero-hold admission records.
- **Decision:** Implement a Mistral OCR-only no-hold mode with durable source-bound accounting and actual page-tariff settlement. No estimate, epsilon hold, local DOCX rendering, price bypass or free-unknown outcome is permitted. Ordinary reservations and existing nonzero records retain their original meaning.
- **Scope and downstream impact:** Narrow billing admission, conversion tariff readiness, one incremental schema change, focused tests and billing governance. Preserve existing document integrity checks, other providers, HTTP contracts, secret/configuration values and live data. No runtime activation is included while its earlier prerequisites remain unresolved.
- **Approval:** Explicit user request followed by explicit confirmation of possible negative balances and cap overshoot for work already started; new work remains denied when available wallet or applicable caps are exhausted.
- **Resolution:** Completed and independently verified in the November 5 no-hold checkpoint. No deployment claim.

## Closure evidence

### Final outcome

Implemented and promoted the 33-file application delta and three narrowly amended governance documents. OpenRouter admission and Exa runtime configuration are deployed; Sprites approximate accounting and all conversion tariffs are present. On November 4, the supplied Sprite token and Mistral API key were connected to their runtime consumers. Sprite execution has not been tested with a real provider call; Mistral conversion still needs account, verified limits and pipeline prerequisites. ElevenLabs key remains absent and its webhook is explicitly deferred. No full live paid-provider success is claimed.

The November 5 Mistral-only no-hold source follow-up is now complete and locally verified, including its incremental migration and recovery safeguards. It is not deployed and does not imply that the broader activation prerequisites are met. The original bounded-page policy above is preserved as historical evidence and superseded only for Mistral by Variation V-003.

### Quality and security evidence

Quality-gate-b and security-review-specialist-a PASS on v3 manifest SHA `29a3c918b64df338b80ec4be25549041bdbe30825b22f41b6b8cd8104d2e5dbf`. Parent PHP delta 165 tests / 1148 assertions with zero failures/errors/skips; Pint 20 files; Go nine-package race/vet plus exact deployment-source regression run; measured modified production coverage 100%. Runtime 58 tests, actual isolated final mount/bootstrap smoke and live postflight pass. Out-of-scope broader tests expose missing Stripe SDK and root-compose harness fixtures, not mapped delta failures. Source/configuration artifacts and sanitized evidence remain in `/home/lorenzo/.cache/envai-provider-billing-20261102`.

The November 4 environment-only follow-up has independent quality/security PASS on hash package `52a4671c72ecfaf1037c052063ef4ef5ec9ac0a7d0f10c9e314a286f9a32056e`, 41 synthetic tests, true helper executable coverage 82.7% and 86.9%, actual preflight and independent postflight. Application tests/coverage are N/A for that configuration-only slice; no application executable source or image changed.

November 5 quality-gate-a and focused security-review-specialist-a PASS apply to manifest `6f837d3ade590c9d1e1ed5ccc228328dd0122193bbad8716942abbd9b39c889b`. Parent verified 473 mapped tests, 95.51% executable delta coverage (migration 100%), Pint and helper/isolation checks. Only documentation status and these traces changed afterward. Eleven unrelated Stripe SDK errors remain separately reported. Disposable resources are removed and baseline containers preserved.

### Operation record

[Chat operation history](../operations/2026-10-24-console-team-test-chat.md) records the implementation, successful v3 deployment and remaining activation limits.
