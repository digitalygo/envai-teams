---
document_type: mycelium-plan
plan_id: 2026-11-02-provider-billing-activation
status: blocked
created_at: 2026-11-02
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-02
last_updated_at: 2026-11-03
---

# Provider billing readiness and activation

## Current execution snapshot

- **Status:** Code and scoped deployment verified; remaining provider activation blocked on credentials and prerequisites.
- **Baseline identity:** `2026-11-02-provider-billing-activation`, version 1.
- **Execution baseline:** Approved feature branch `527fbfd`, private 2515-file baseline.
- **Active phase:** Phase 3, remaining external provider activation only.
- **Last verified checkpoint:** Version 3 applied successfully, all 33 application files promoted and independently verified, twelve healthy services, data preserved and disposable tests removed.
- **Last successful checks:** PHP 165 tests, 1148 assertions, zero failures/errors/skips; Pint 20 files; Go nine-package race/vet and exact deployment-source tests; 100% covered modified production lines; 52 private runtime tests and strict preflight.
- **Open blockers:** Sprites and ElevenLabs credential files not available in the checked locations; requested from user.
- **Required approvals and gates:** User explicitly approved implementation and temporary Fly approximation. Delta tests, at least 80% executable delta coverage, independent quality and focused security before activation. No Git publication or arbitrary paid-message replay.
- **Next action:** Obtain the requested private Sprites and ElevenLabs credential paths. Complete each provider's prerequisites before claiming live execution; no automatic message replay or paid smoke.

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

## Plan-variation ledger

### Variation V-001: missing Sprite credentials must not hold funds

- **Baseline reference:** Phase 3 requires live prerequisites before activation.
- **Discovered evidence:** Filling global tariffs while the production Sprite adapter has no token would otherwise reach provider authentication only after reserving credit, risking unknown holds for an unavailable service.
- **Decision:** Add a narrow internal readiness check before both session and one-shot invocation/reservation and before direct provider HTTP. Missing credentials return a structured configuration error without reserving or calling the provider. Configured/fake execution behavior remains covered.
- **Approval:** Within the requested safe activation and existing fail-closed financial requirements; no new paid provider or data operation.
- **Resolution:** Dedicated regression tests and nine-package race runs pass; no credentials invented.

## Closure evidence

### Final outcome

Implemented and promoted the 33-file application delta and three narrowly amended governance documents. OpenRouter admission and Exa runtime configuration are deployed; Sprites approximate accounting and all conversion tariffs are present. Sprites and ElevenLabs live use remain credential-blocked; Mistral conversion activation still needs its runtime/pipeline prerequisites. No full live paid-provider success is claimed. The remaining blocker was requested from the user rather than bypassed.

### Quality and security evidence

Quality-gate-b and security-review-specialist-a PASS on v3 manifest SHA `29a3c918b64df338b80ec4be25549041bdbe30825b22f41b6b8cd8104d2e5dbf`. Parent PHP delta 165 tests / 1148 assertions with zero failures/errors/skips; Pint 20 files; Go nine-package race/vet plus exact deployment-source regression run; measured modified production coverage 100%. Runtime 58 tests, actual isolated final mount/bootstrap smoke and live postflight pass. Out-of-scope broader tests expose missing Stripe SDK and root-compose harness fixtures, not mapped delta failures. Source/configuration artifacts and sanitized evidence remain in `/home/lorenzo/.cache/envai-provider-billing-20261102`.

### Operation record

[Chat operation history](../operations/2026-10-24-console-team-test-chat.md) records the implementation, successful v3 deployment and remaining activation limits.
