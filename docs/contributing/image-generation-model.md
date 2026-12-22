# Image generation model mapping

The [checker](../../apps/execution-plane/internal/imagegenerationformal/)
uses Go 1.26.10 and the standard library only. It does not import the product
or call providers. The charge model connects durable evidence to billing and
deletion. It starts after ingestion, not inside the webhook dispatch model.
The policy sources are:

- [Company credit directive](../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md)
  and [customer expectation](../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md)
- [Async lifecycle](../../apps/control-plane/substrate/directives/images/DRC-async-image-generation-lifecycle.md)
  and [generation retention](../../apps/control-plane/substrate/directives/images/DRC-generation-scoped-media-retention.md)
- [Company and project tenancy](../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md)
  and [access and accountability](../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md)

`explore.go` starts a breadth-first search at each specified root. It checks every
input at every reachable state, including retries, rejected inputs and edges
back to known states. Replies and dispatch effects are checked even on state
self-loops. The search ends when the queue drains, not at a trace length.
`checker_test.go`, `charge_test.go`, `removal_test.go`,
`removal_ordinary_test.go` and `removal_schedule_test.go` check counts and inject transitions
that must produce named counterexamples with a trace. Depth is the longest
shortest path from the root.

| Root | Inputs | States | Edges | Depth |
| --- | ---: | ---: | ---: | ---: |
| `fallback{}` | 21 | 2,346 | 49,266 | 10 |
| `webhook{}` | 19 | 62 | 1,178 | 6 |
| `charge{}` | 20 | 6,659 | 133,180 | 12 |
| `removal{}` | 22 | 836 | 18,392 | 12 |
| `removalProject{}` | 21 | 466 | 9,786 | 12 |
| `removalScope`, neither covered | 17 | 128 | 2,176 | 9 |
| `removalScope`, original only | 17 | 304 | 5,168 | 10 |
| `removalScope`, replacement only | 17 | 248 | 4,216 | 10 |
| `removalScope`, both covered | 17 | 608 | 10,336 | 11 |
| `ordinaryRemoval{}` | 20 | 270 | 5,400 | 10 |
| `scheduleRoot` | 2 | 13 | 26 | 4 |
| `removal`, ordinary S3 | 23 | 1,310 | 30,130 | 13 |
| `removal`, covered with explicit lease expiry | 23 | 1,460 | 33,580 | 13 |
| `removalScope`, both covered with explicit lease expiry | 18 | 608 | 10,944 | 11 |

## Fallback evidence

`fallback.go` starts before acceptance with no attempts, frozen identities or
known customer amount. It samples zero to two ordered attempt rows. Each row
is a snapshot, not an upstream execution. The parent can close even over an
unfinished snapshot to test rejection. A missing second row differs from a
terminal row with no submission evidence. Only submitted rows contribute.

`settle` asks for the **exceptional** charge, not the ordinary fully priced
or legacy path. A false result means no known charge from this policy.
`freeze` is a separate logical step even when PHP calls both operations
within one settlement. Each absorbed identity can acquire a late supplier
price once. Integers stand for exact units at parity: 2 for a priced failure,
3 for a priced success, 0 for explicit zero, 7 for a late price and -1 for
missing evidence, never a debit. `known` means already accounted, not merely
computable. `frozenAmount` represents the exact sum at a successful live attestation.
Here a nonempty mask assumes that attestation succeeded. A stored mask alone
does not imply it. The charge model separates the legacy mask from a snapshot.
The fallback model excludes price
extraction, revisions of non-absorbed amounts, decimal conversion, physical
storage, ledger internals and corrupted stored masks.

The following mappings use unique Pest title prefixes from
[FallbackImageBillingPolicyTest](../../apps/control-plane/tests/Feature/Services/Billing/FallbackImageBillingPolicyTest.php).
PHP entry points are relative to `apps/control-plane/app`.

- `pin`, `legacy`, `invalid`: `Actions/v1/Image/Generate` calls
  `FallbackBillingPolicy::initialPin`. `serverPinOnlyAtAcceptance` forbids
  repinning. Cases: `pins new Generate acceptances` and
  `leaves legacy unmarked and malformed policy versions unchanged`.
- Attempt snapshots, `terminal`, `expire`, `loseKey`, `freeze`:
  `Services/Billing/FallbackBillingPolicy::freezeIfEligible` enters
  `firstChargeView`. `prepareLiveCharge` resolves submitted components before
  `freezeAbsorbedAttempts` classifies eligible failures.
  `exactEligibleFailures` requires exactly the submitted, certain, unpriced
  failures. Ambiguous failures (including missing certainty), rejected price
  evidence and unpriced successes block the entire exception. Cases:
  `does not freeze missing`, `rejects frozen charge resolution for non-terminal`,
  `fails closed and keeps hold open for non-absorbable outcomes`,
  `preserves sticky ACK rejected JPY`, `freezes only strictly before` and
  `does not freeze while the generation key is lost`.
- `settle`, `lateFirst`, `lateSecond`, repeated `freeze` and `settle`:
  `SourceBindingValidator::mediaSettlementEvidence` consumes
  `FallbackBillingPolicy::resolveCustomerCharge`. `freezeBeforeKnown`,
  `immutableAbsorbedSet` and `verifiedSumWithoutRetrocharge` distinguish a
  known zero from an unresolved hold and exclude even later priced absorbed
  identities. Cases: `settles verified fallback`, `settles all-failed`,
  `settles priced zero`, `includes BFL failed reported cost`,
  `keeps an already frozen mask` and `freezes absorbed attempts before settlement`.

### Expiry and deletion

The owner decision distinguishes a known but unposted charge from an unknown
hold. `freeze` requires `now < expires_at` and an available key. PHP checks
`retentionActive` and repeats `expires_at > clock_timestamp()` on the locked
row before saving. `expire` represents `now >= expires_at`, including equality.
It changes only the clock flag. `immutableDeadline` and `noExpiredEffects`
reject reopening, a new freeze, ordinary settlement, late evidence or any
other change after expiry except the first `purge`.

- `read` represents an authorized status read. `guardedReads` forbids success
  after expiry or key loss and forbids raw content access by billing. See
  `Actions/v1/Image/Get::asController` and [GetActionTest](../../apps/control-plane/tests/Feature/Http/Actions/v1/Image/GetActionTest.php),
  `returns status one second before` and
  `returns 404 when the generation key is no longer available`.
- `purge` models one successful deletion transaction for one reservation.
  `Services/Media/GenerationPurgeService::purgeExpiredRequests` locks an expired
  request through `purgeExpiredRequest`, which calls
  `BillingLedger::absorbMediaGeneration` before deletion. `purgeFrozenCharge`
  requires first posting of the pre-expiry attestation, including a known
  zero, without summing attempts at deletion.
- `liveDebitDelta` checks the debit on live settlement and retries.
  `accountedOnce` rejects a second posting during purge. `unknownBookkeeping`
  and `noChargeFromUnknown` preserve an unresolved hold without a debit or a
  known zero. `unknownHold` denotes the aggregate outcome, not a fresh hold.
  The sample treats `unfinished` as lacking submission evidence. Fully priced
  ordinary settlements are outside the exceptional charge outputs. PHP also
  preserves already unknown reservations without retrying them during purge.
- `purgeDeletesGraph` collapses every successful deletion into one empty,
  expired sink. Retries have no effects. Aggregate results appear only on the
  edge, not in a permanent per-generation record. The model does not schedule
  purge, simulate transaction failures or prove a wall-clock deletion bound.

`TestFallbackPurge` and `FallbackImageBillingPolicyTest` case
`purges expired fallback billing exactly once` cover first posting, prior
settlement and a missed freeze. The PHP case also includes an ID-only legacy
mask. It writes the live snapshot through `freezeIfEligible` in the attested
cases, changes the priced attempt from 40,000 USD micros to 93,000 EUR micros,
then checks balances, aggregates, deletion and replay after the deadline.

## First charge and atomic deletion

`charge.go` checks the 2026-12-15 decision in the company credit directive.
One root selects one held reservation and one terminal submitted attempt:
`ordinary` has no settled price, `ordinaryEUR` has a persisted price of 2 EUR,
and `fallback` has a confirmed failed attempt plus a fixed successful peer
worth 3 USD units under a valid pin. `legacyMask` starts expired with only
absorbed IDs. Units represent exact normalized amounts, not floating point.
An empty currency means no attestation. Zero with a currency is known.

### Evidence before freeze

Eight independent bits record the presence of durable same-attempt facts:
callback and poll each offer 0 USD, 2 USD or unreadable evidence, plus a
rejected price and a provisional unsettled quote. Repeated inputs are
idempotent. `unrelated` covers a different attempt, job or irrelevant event.
`freeze` reads the current set while live. `resolveBeforeFreeze` checks the
result against a separate case table, not a preferred source or arrival order.

- Equal verified pairs count once. Amount or currency disagreement and
  rejected prices block both attestation and absorption. For unreadable
  evidence the sampled independent proof is an exact observation from the
  other channel. A quote alone cannot supply that proof. With no relevant
  price or blocker, only the confirmed fallback failure is absorbed. A
  verified failed component, including zero, is priced instead.
- `liveChargeIntegrity` protects the pair and absorption decision from late
  facts, repeated freeze and posting retries. `post` is the first live debit
  and release after freeze. Both steps can occur within one PHP call. A
  failed resolution leaves the hold intact. `expire` closes the live window,
  including equality. `closedAtExpiry` rejects even a new evidence read.
- `Services/AI/Lifecycle/DurableAttemptPriceEvidence::resolve` filters and
  combines observations in `evaluate`, `pertinent` and `combine`.
  [DurableAttemptPriceEvidenceTest](../../apps/control-plane/tests/Unit/Services/AI/Lifecycle/DurableAttemptPriceEvidenceTest.php)
  covers `test_concordant_sources_and_duplicates_produce_one_exact_price_in_either_order`,
  `test_rejected_or_conflicting_evidence_does_not_select_a_winner`,
  `test_unreadable_callback_needs_independent_poll_verification`,
  `test_unrelated_events_and_unsettled_quotes_do_not_change_failure_certainty`
  and `test_expiry_before_and_during_evaluation_prevents_access_or_use`.
- `FallbackBillingPolicy::prepareLiveCharge` passes resolved components to
  `storeVerifiedCharge`. `SourceBindingValidator::mediaSettlementEvidence`
  checks the bound snapshot on first settlement.
  [DurableCallbackBillingTest](../../apps/control-plane/tests/Feature/Services/Billing/DurableCallbackBillingTest.php)
  maps to `debits a single exact verified price`, `never settles or absorbs`,
  `charges a verified failed component`, `uses independent poll proof` and
  `lets the webhook job settle from its own processing event`. These cases
  distinguish original attempt data from the effective price, check later
  events and exercise an unrelated live correction after posting.
  `settles a pinned terminal single attempt` maps to `ordinary`: a valid pin
  alone does not permit absorption. The test records the callback and poll
  in both insertion orders before calling `BillingLedger::settle`. Agreement
  charges USD 0.04 once. A one-micro difference leaves the full hold in place.
  Retrying changes neither wallet balance nor reserved funds. These are
  sequential writes, not a guarantee of query order or a worker interleaving.

### Deletion transaction

`purge` and `cleanup` represent scheduled deletion and project cleanup.
`Services/Cleanup/MediaProjectCleanup::purge` passes the project ID to the
same `GenerationPurgeService::purgeExpiredRequest` used by the scheduler.
The outer transaction locks the expired row, calls billing and deletes the
graph. `BillingReservationService::absorbLockedGeneration` calls
`MediaChargeAttestation::verifiedAmount` for a held, unaggregated reservation.
It checks the amount, currency, freeze time, identity and reservation binding,
not the mutable attempts. Key deletion after commit is not key recovery.

- `deleteWithoutRecovery` requires graph removal without evidence retrieval.
  `exactAttestedDebit` checks the pair and release together. `retainUnknownHold`
  requires an unknown aggregate without debit or release when the snapshot
  is absent. `noRepost` and `inertReplay` forbid a second posting. Outcomes
  are edge effects. The deleted sink contains no financial or source data.
- `rollbackPurge` and `rollbackCleanup` model a failed graph delete after
  accounting. `atomicRollback` requires the entire prior state and no visible
  effects. Either path may retry.
  [BillingMediaPurgeTest](../../apps/control-plane/tests/Feature/Services/Billing/BillingMediaPurgeTest.php)
  exercises both callers in `atomically charges only the live attestation`
  and `preserves only an unknown aggregate hold`. The former injects a delete
  failure, checks rollback, retries and checks wallet, both cap periods and
  aggregate. It rejects attempt reads, key retrieval and HTTP calls.
  `distinguishes a verified zero` checks missing, copied, tampered and late
  evidence on scheduled deletion.
- [BillingMediaBillingTest](../../apps/control-plane/tests/Feature/Services/Billing/BillingMediaBillingTest.php)
  covers `keeps a historical hold unknown` despite a mutable price.
  [ContentCleanupServiceTest](../../apps/control-plane/tests/Feature/Services/Cleanup/ContentCleanupServiceTest.php)
  covers `keeps the project intent pending while a live generation remains`,
  `holds an ambiguous in-flight generation` and `reconciles an already paid
  generation exactly before purging it`. The last case checks a supplier
  aggregate, not a wallet debit.

### Sensitivity and proof limits

`TestChargeCounterexamples` requires 21 named mutations to yield nonempty
traces with the expected invariant. For example, `ordinary callback0 poll2
freeze` exposes either source preference. Other faults include absorbing an
unreadable quote, repricing, changing currency, releasing an unknown hold,
leaking a rolled-back debit and replaying deletion. The fixed point includes
109,042 self-loops. No fairness, delivery or deletion latency is assumed.

The checker assumes normalized evidence, correct correlation, a live key,
valid binding on successful freeze and serialized transaction outcomes. It
does not verify payload parsing, storage integrity, SQL isolation, expiry
inside a transaction, object erasure or key custody. BFL event recovery in
PHP is not evidence of equivalent behavior for other providers. A late fact
models information available after freeze, not permission to ingest a late
webhook. The checker excludes live adjustments of unrelated posted components,
provider-specific catalog fallback and invalid snapshot encodings. It does
not compose arbitrary multi-attempt graphs with queue interleavings.

The model tracks currency on the debit to check snapshot identity. PHP
validates the pair but applies the amount to the EUR wallet at parity. Wallet
totals alone cannot establish source currency. The PHP cases sample paths,
not every combination of callback, freeze, rollback and cross-path replay.
The mapping is not a conformance result. Both checker and production tests
must run on the same revision.

## Pending media removal (e320 and e353)

`TestRemovalFixedPoints` checks three separate projections, not their full
Cartesian product. The first checks one writer and two reclaim tokens. The
second uses successful closure from the first as an input for each of two
objects. The third summarizes all remaining objects per project as a pending
bit. These are safety checks, not a proof of refinement between projections.
`closed`, the debit count, writer history and presence are checker state, not
new stored records. PHP paths below are relative to `apps/control-plane/app`.

### Scope of the synthetic protocol

`Services/Media/MediaRemovalCoverage::enabled` requires unit-test mode and
`envai.media.synthetic_writer_epoch`. In that mode `admitting` and `clear`
require `media_writer_epochs.covered_from_birth` for each relevant project.
`qualified` accepts only the configured test disk instance with the exact
local Laravel and Flysystem adapter classes. This is **test-only**. With the
switch off, `clear` rejects every nonempty project scope, even with no
journal rows. An existing epoch also blocks ordinary admission for that
project. No model root grants real coverage or qualifies a live storage
profile. `e259` remains inactive.

### Ordinary tenant and technical journal

`TestRemovalOrdinaryFixedPoints` adds two ordinary projections in
[removal_ordinary.go](../../apps/execution-plane/internal/imagegenerationformal/removal_ordinary.go)
and two explicit lease-expiry runs without replacing the original roots.
`ordinaryRemoval` starts before admission with one project, one workspace,
one company, no coverage and one independent foreign obligation. `start`
admits one graph with one attested charge. `output` samples one unlinked
locator. It can remain at a null send state, advance to unknown, or receive
a terminal reply. Technical eligibility and the use of distinct tokens are
expanded separately in the writer projection. `confirmOutput` summarizes a
current successful technical observation including any required grace. It
must drain a due null or terminal row, never an unknown one. `failedDelete`
leaves the obligation retryable. `confirmForeign` can drain the foreign row
independently. Neither action associates a row with a project or proves
historical coverage (`independentForeignReclaim`, `noOrdinaryEnrollment`).

- `cut` and `cutCompany` revoke access and stop admission. `generationDeadline`
  remains independent. `scheduler` can purge before or after either cut.
  `cleanup` can purge after a cut even before `workspaceDone` or confirmation.
  `ContentCleanupService::executeProject` calls `MediaProjectCleanup::purge`
  before checking dependencies. Both callers use the same graph transaction.
  `projectCheck` checks `oneCharge`, `purgeRollback`, `independentPurge` and
  `preserveEachObligation` here too. A failed transaction leaves both the
  charge and graph untouched. The ordinary `BillingMediaPurgeTest` case
  `purges at the database deadline without waiting for legacy writes or storage confirmation`
  checks an active write and an unconfirmed object with an unknown hold.
  `ContentCleanupServiceTest` checks `reconciles an already paid generation exactly before purging it`.
  The failed deletion and outer rollback case below uses the shared transaction
  with synthetic attribution, not an ordinary S3 call.
- `attemptProject`, `completeCompany`, `missingChild` and `oldCompletedChild`
  sample final reads in `ContentCleanupService::complete`, not separate jobs.
  The last two substitute a missing or previously completed own project intent
  for the pending one at that read. A missing or pending child blocks the parent.
  A completed child cannot supply coverage. `ownPendingReason` distinguishes
  `cleanup_dependencies_pending`, `cleanup_media_pending` and
  `cleanup_media_unconfirmed`. `noOrdinaryCompletion` requires new intents to
  remain pending with null `finished_at`, including after `overrun` and an
  empty journal. The model folds transient processing into the attempt. It
  does not model alert delivery, rewriting a prior completed intent or the
  zero-project company case. `ContentCleanupServiceTest` exercises these limits:
  `never promotes an unqualified historical project even after ordinary reclamation succeeds`
  runs the four ordinary project/company and purge orders plus a synthetic
  negative control. It checks access loss, workspace delay, reclamation and
  overrun warnings. `requires own project intents and independent proof even when old completed children are not reopened`
  checks missing and old children. `can finish a cut company with no projects or dependent intents`
  checks the empty scope, which bypasses `assertClear`.
- `DeleteProjectActionTest` case `cuts the project graph, revokes keys and preserves accounting`
  and `DeleteCompanyActionTest` case `cuts every project, revokes every key and preserves company accounting`
  check the ordinary HTTP responses. The workspace can finish independently.

The `ordinaryS3` writer starts with no locator. `reserve` creates only the
journal (`reserved` represents SQL null here, not `SEND_RESERVED`).
`MediaObjectJournal::put` commits `SEND_UNKNOWN` before `putOnce` can issue
one application `PutObject`. `nestedPut`, duplicate dispatch and nested S3
deletion issue no storage command. `reply` records terminal success. A crash
or timeout can leave the unlinked row unknown even after late arrival.
For unlinked S3 rows, `MediaObjectReclaimer::objectAbsent` requires a confirmed
`DeleteObject` and never substitutes a read. Non-S3 unlinked rows still accept
a successful delete or observed absence. `finalize` still requires a current,
unexpired token and unchanged null or terminal send state. `deleted` models
an integer 204 from the matching `DeleteObject`, not physical absence.
`absent` alone leaves even a reserved or terminal row pending. The
`absenceReserved` and `absenceTerminal` mutations independently check that
`confirmedClosure` rejects both shortcuts. Neither observation can close an
unknown claim, even after a later reply.
The worker releases unsuccessful claims for retry. A fresh eligible claim
with sufficient evidence must close without tenant proof, not just be allowed
to close. No schedule or eventual storage response is assumed.

`MediaConcurrencyTest` cases `commits ordinary send authority and drains only a successful single S3 PUT`
and `keeps S3 outside nested upload and generated compensation and refuses duplicate uncertain sends`
exercise the Laravel S3 adapter with a mock AWS handler, including a successful
reply, missing metadata, unexpected statuses, a retryable timeout, repeated
deletes and a separate missing-object read. The `unexpected delete` and
`missing delete metadata` cases retain the terminal row without a `HeadObject`
fallback. Only a retry returning 204 drains it. The unknown case issues its
own `HeadObject` outside reclamation and the row remains pending.
[MediaS3OperationsTest](../../apps/control-plane/tests/Unit/Services/Media/MediaS3OperationsTest.php)
checks the SDK result boundary: only integer status 200 for `PutObject` and
204 for `DeleteObject` count. These tests check application command count,
not network delivery, transport
replay, bucket semantics or real removal. The model does not infer a reply
from a read. Non-S3 legacy send behavior is not a single-command claim.

`expireLease` and `expireCleanup` make a token unusable before replacement.
Expiry shares the released state for finalization. `TestRemovalExpiredCleanupCounterexample`,
`TestRemovalOrdinaryCounterexamples` and `TestRemovalOrdinaryS3Counterexamples`
inject stale completion, storage and child gates, rollback leaks, empty-journal
completion, cross-tenant inference, duplicate sends and premature unknown
closure. Each requires a named failing edge and trace.

### Bounded retry rotation

`TestRemovalScheduleFixedPoint` checks [removal_schedule.go](../../apps/execution-plane/internal/imagegenerationformal/removal_schedule.go)
separately from completion. `ContentCleanupService::processDue` selects one
slot per modeled poll. Two never-confirmable projects start at creation rank
0 and return to pending after each claim. An unrelated company retry stays
eligible at last-start rank 1. `pollFresh` excludes an older processing
workspace (rank -1). `pollStale` admits it once, after which it leaves the
queue. `workspaceLeaseEligibility` checks both cases. `oneClaimPerPoll`
requires a successful claim each round until the company takes a slot.
`claim` increments attempts and persists a strictly newer `started_at` rank
that survives release. The search stutters after the company claim.

`boundedRetryRotation` requires the company slot by poll three, or four if
the stale workspace takes a slot. This assumes serial polls, a strictly
advancing clock at stored precision, no arrivals or competing claims, and
no interruption between claims and releases. It establishes neither a
wall-clock bound nor operational liveness under contention, clock ties,
new work or scheduler failure. It does not imply project completion.

The ranks abstract `COALESCE(started_at, created_at)`. Array order breaks
project ties. `TestRemovalScheduleCounterexample` restores attempts first,
then fixed kind, creation and ID order. Three fresh polls then select only
projects. It also checks a fresh lease violation and a missed claim.
Runtime SQL filtering, sorting and batch size are not proved by the model.
[ContentCleanupServiceTest](../../apps/control-plane/tests/Feature/Services/Cleanup/ContentCleanupServiceTest.php)
case `rotates pending projects behind an unrelated company retry without waiting for workspace cleanup to purge media`
exercises the query with 26 projects, a fresh workspace lease and a batch of
25. The retry completes on the second poll and expired media is purged while
the workspace remains processing.

### Covered writer, reply and removal

[removal.go](../../apps/execution-plane/internal/imagegenerationformal/removal.go)
starts with one unused locator and no claim. `reserve` creates the journal and
its project reference together. `authorize` commits `unknown` before one
`dispatch`. `cut` bars new reservations and authorizations, not an already
authorized PUT. `crash` can intervene before or after dispatch. `timeout`
after dispatch loses the reply, but `arrive` can still make the object present
after an earlier deletion. Only a recorded successful `reply` makes the writer
terminal, even after parent loss. This does not publish an artifact.

`expire` or `compensate` makes the parent inactive. `claim` and `replace`
sample two distinct tokens, folding elapsed grace, backoff and lease expiry
into eligibility. Replacement can interrupt the first worker. `deleteFailed`,
`stillPresent` (delete succeeded but presence check did not establish absence),
`unqualifiedDelete` and `deletedAbsent` are storage inputs, not writer replies.
Only a never-authorized reservation needs no I/O. Otherwise closure requires
both successful deletion and observed absence under a qualified terminal
claim, an unchanged send state and the current token. `rollback` preserves
the pair even when the object has already disappeared. `overrun` never closes
it. Unknown can persist forever, even through repeated successful deletes.
There is no fairness assumption, TTL completion or `e259` exemption.

- `Actions/v1/Image/Upload::handle` and `Services/AI/Lifecycle/ArtifactStorageService::persistGeneratedImages`
  use `MediaObjectJournal::reserveUpload`, `reserveOutput` and `put` with
  `Services/Tenancy/TenantLocks::lockLiveMediaProject`. `atomicPair`,
  `admissionFence`, `authorizedSinglePut` and `noRecreation` map to
  [MediaConcurrencyTest](../../apps/control-plane/tests/Feature/Services/Media/MediaConcurrencyTest.php):
  `commits attribution and send authority`, `never mistakes a crash`,
  `rejects generated reservations` and `reserves generated output`.
  The tests use independent database connections, a synthetic commit loss
  and local storage. The upload case reads the committed pair and `unknown`
  just before the terminal update, not inside the PUT. The crash case stops
  after authorization commit, before I/O. Duplicate compensation uses
  `retainDeleteIntent`, not insertion. [MediaObjectJournalTest](../../apps/control-plane/tests/Unit/Services/Media/MediaObjectJournalTest.php)
  covers `rolls back both references` and `rejects a missing parent`.
  [GenerationScopedRetentionSchemaTest](../../apps/control-plane/tests/Unit/Migrations/GenerationScopedRetentionSchemaTest.php)
  checks `keeps removal attribution private with only two restrictive references`.
- `MediaObjectReclaimer::claim`, `objectAbsent` and `finalize` implement the
  `reclaimToken`, `replyNotObservation`, `confirmedClosure` and
  `noPartialCommit` boundaries. `MediaConcurrencyTest` cases `keeps lost staging
  parents attributable` (lost and late terminal proof), `rejects generated
  reservations` (old and fresh tokens) and `commits attribution and send
  authority` (both purge orders, unavailable disk qualification, failed
  deletion, rollback after reference deletion, retry and duplicate) exercise
  these paths. [MediaObjectReclaimerTest](../../apps/control-plane/tests/Unit/Services/Media/MediaObjectReclaimerTest.php)
  checks `does not let live parents` and `does not steal a row` separately.
  The legacy `delete || absent` rule is not a covered confirmation.
- Adjacent regressions use the ordinary paths: `UploadActionTest` checks
  `writes the journal before the object`, `ArtifactStorageServiceTest` checks
  `retains the journal when the compensating delete is uncertain`, and
  `CutWriterConcurrencyTest` checks `rejects a writer that starts after the
  cut holds the parent locks`. These do not qualify a storage profile.

### Two objects and one deletion transaction

[removal_project.go](../../apps/execution-plane/internal/imagegenerationformal/removal_project.go)
starts before staging and generation admission. One staging locator and one
output can coexist. Losing outputs and intermediate objects with the same
journal protocol use the output abstraction, not additional slots. `start`
leaves staging independent. `bind` samples successful publication of a live
terminal upload to the same project and adopts the generation deadline.
`stageDeadline` and `generationDeadline` include equality. Each locator
can close independently when due, including before graph purge. A confirmation
input summarizes a successful reclaim, not merely a DELETE response.

- `sameProjectBind` maps to `Actions/v1/Image/Generate::assertJournalsBindable`
  and `bindUploads`, [GenerationBindingTest](../../apps/control-plane/tests/Feature/Http/Actions/v1/Image/GenerationBindingTest.php)
  `requires a covered staging journal`, and `MediaConcurrencyTest` cases
  `does not purge an upload bound` and `cannot bind an upload purged`.
- `independentPurge` and `preserveEachObligation` separate scheduled purge
  before or after a cut from intent-driven `cleanup` after a cut.
  `MediaProjectCleanup::purge` calls `GenerationPurgeService::purgeExpiredRequests`
  and `purgeExpiredUploads` with a project filter. Upload purge is a separate
  transaction. [PruneExpiredArtifactsTest](../../apps/control-plane/tests/Feature/Console/Commands/PruneExpiredArtifactsTest.php)
  checks `cascades a bound upload`, `hard-deletes an expired unbound upload`
  and `never overwrites a pending in-flight writer state`.
- `oneCharge` and `purgeRollback` sample one held, already attested charge.
  `BillingMediaPurgeTest` case `atomically charges only the live attestation`
  invokes each caller at equality with storage access forbidden. It checks
  failure during delete, outer rollback, retry, a single aggregate posting
  and a surviving `delete_pending` journal and reference. The charge model
  above covers unknown holds and price resolution. `allOwnObjects` requires
  the graph, upload and both obligations to be gone before completion.

### Project and company completion

[removal_scope.go](../../apps/execution-plane/internal/imagegenerationformal/removal_scope.go)
starts with a pending foreign project in company B, one unlinked legacy
orphan of indistinguishable origin and the original project in company A.
After `cutFirst`, `recreate` adds a same-name project with a different ID in
A. All four roots fix the two independent coverage facts in advance. Each
covered ID can have its own pending work at `cutCompany`. `reclaimLegacy`
removes no project bit and proves no coverage. The original has two cleanup
attempts, including replacement after release or expiry. The new project
and company sample current leases. `missingChild` samples a missing required
intent at the final read. Non-media dependencies are otherwise satisfied.
`exactChildren` requires completion on an eligible call even with foreign work
pending, and rejects it if either own child is missing or unfinished.

`Services/Cleanup/ContentCutService::deleteProject` and `deleteCompany` set
the cut. `ContentCleanupService::complete` checks `lockCutProjects`, `owns`,
`dependenciesCompleted`, `requiredChildrenCompleted` and
`MediaProjectCleanup::assertClear` under the final transaction. The latter
checks graphs and uploads before `MediaRemovalCoverage::clear`.
[ContentCleanupServiceTest](../../apps/control-plane/tests/Feature/Services/Cleanup/ContentCleanupServiceTest.php)
covers `never promotes an unqualified historical project`, `rechecks covered
projects and missing children`, `checks graph and pending references again`,
and `alerts once when an intent exceeds its deadline`.
`rejects covered project completion at lease expiry and after replacement`
checks the 300-second boundary before a replacement claim, then rejects the
old attempt and completes the current one. The separate workspace case is
`fences stale claims from completing or failing the current attempt`.
These are separate cases, not one concurrent run of the three projections.

`restoreWithoutContinuity` imposes external isolation of new admissions and
completion. **PHP does not establish restore continuity or implement that
isolation step.** The disabled-epoch test is not a restore test. No result
proves exclusion of old writers, backup reconciliation, namespace or version
coverage, SQL isolation, real S3 erasure, scheduler progress or a time bound.

`TestRemovalWriterCounterexamples`, `TestRemovalProjectCounterexamples` and
`TestRemovalScopeCounterexamples` require a trace and the named invariant for
each mutation. Faults include linking only at intent, dispatch twice, treating
timeout or early absence as proof, accepting a stale token, losing one pair,
waiting on storage before purge, double debit, inheriting a name, skipping a
child or coverage check and waiting on a foreign journal.

## Provider callbacks

`webhook.go` starts with one active, current, nonterminal attempt and no event,
job or winner. One callback identity can recur. Authentication and correlation
are input classes, not implementations of cryptography or lookup. A matched
callback assumes usable key material. The safe-ignore class includes confirmed
missing keys, not storage faults. Expiry means `now >= expires_at` and never
reverses. Supersession removes the attempt from active work.

The model splits commit from dispatch. While dispatch is pending it accepts
expiry, dispatch success or failure, and interruption. `expire` changes only
the deadline flag. Both dispatch inputs first check that flag. If expired,
the handler returns the generic 200 without publishing a job or changing the
committed event. Interruption ends the pending call without a reply. The
model excludes physical purge and the interval between a successful guard
and queue publication. It does not prove those operations atomic.

A job bit means dispatch has
occurred and redelivery is possible, not that a queue contains exactly one job.
A stale lease represents a dead worker, not a second concurrent publisher.
The worker and poller each offer one terminal outcome. Only the winning
publication counts. There is no scheduling fairness or eventual delivery claim.

- [HandleTest](../../apps/control-plane/tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php):
  `Actions/v1/ProviderWebhook/Handle::handle` calls
  `ProviderDispatcher::parseProviderWebhook` before ingestion.
  `authenticateFirst` and `safeIgnore` cover `unauthenticated`, `unmatched`,
  superseded, terminal and expired callbacks. Cases: `rejects webhook when
  secret is configured`, `acknowledges an unmatched webhook`, `ignores a
  webhook for a superseded attempt`, `acknowledges a webhook for an expired
  generation` and `checks request and attempt eligibility again`.
- `Handle` ingestion and `scheduleDispatch`: `callback` commits queued work
  before `dispatch`. `noQueue`, `rollback` (ingestion fault) and `conflict`
  (recheck after an insert conflict) cannot acknowledge a matched active
  callback without a durable event. `noUndurableSuccess`, `commitBeforeDispatch`
  and `liveDuplicateIsInert` map to `refuses synchronous fallback`,
  `retries a correlation or persistence fault`, `requires a successful save`,
  `acknowledges an insert conflict`, `does not enqueue a job when the transaction
  rolls back`, `does not enqueue a second job` and `still acknowledges a durable
  duplicate`. The outer test transaction rollback checks absence of enqueue,
  not the HTTP error path. While active, `dispatchError` leaves failed work
  when marking succeeds. Case: `leaves a recoverable event on queue dispatch failure`.
- `callback`, `expire`, `dispatch`: `Handle::scheduleDispatch` calls
  `activeRequest` after commit, before `dispatchDurably`. The HandleTest case
  `acknowledges without dispatch when the database clock reaches the
  deadline after commit`
  sets the database clock to the original deadline at that recheck. It checks
  the generic reply, one queued event, the unchanged deadline and zero jobs.
  `immutableDeadline` and `expiredAfterCommit` reject ignoring expiry while
  pending or publishing anyway. `TestExpiryBeforeDispatchRecheck` also checks
  that expiry preempts `dispatchError`, so no failure is recorded.
- [RecoverProviderWebhookEventsTest](../../apps/control-plane/tests/Feature/Console/Commands/RecoverProviderWebhookEventsTest.php):
  `Console/Commands/RecoverProviderWebhookEvents::handle` selects failed or
  stale queued/processing rows while active. `boundedActiveRecovery` models
  `recover` and `batchFull` as positions 50 and 51 in one ordered selection.
  `recovers failed, stale queued, and stale processing webhook events
  within the active window`
  starts with an empty jobs table. A stale queued row without a job represents
  the persisted state after `interrupt` and `age`, not a simulated process crash.
  `dispatches the oldest 50 eligible events and recovers event 51 after
  the first batch is claimed`
  creates 51 eligible rows in reverse `updated_at` order with distinct times.
  It checks the event IDs in job payloads against the oldest 50 events in ascending
  `updated_at` order and checks that event 51 stays queued without a job.
  The fixture then gives the first 50 fresh processing leases. A second
  invocation must enqueue only event 51.
- [ProcessProviderWebhookEventTest](../../apps/control-plane/tests/Unit/Jobs/AI/ProcessProviderWebhookEventTest.php):
  `Jobs/AI/ProcessProviderWebhookEvent::claimEvent` and `execute` map to
  `claim`, `age`, `fail` and `finish`. `exclusiveLeaseAndReclaim` checks live
  exclusion and reclaim from 240 seconds, beyond the 180-second job timeout.
  `noExpiredEffects` blocks work at expiry. Cases: `does not second-process`,
  `recovers a dead worker`, `no-ops at and after the exact expires_at deadline`,
  `no-ops when the attempt is superseded` and HandleTest's `marks a live
  processing error` and `retries a stale processing event`.
- `poll`, `finish`: `Jobs/AI/PollImageGenerationRequest::handle` and
  `ProviderWebhookProcessor::process` use the shared finalization path.
  `oneTerminalWinner` and `terminalConvergence` map to `converges cleanly
  when polling finalizes` in the worker suite, `does not double count` in
  HandleTest and `no-ops for a terminal request` and `no-ops without polling`
  in [PollImageGenerationRequestTest](../../apps/control-plane/tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php).
- `mismatchedPoll` represents a response that fails the first
  `PollImageGenerationRequest::correlatedAttempt` check. The synthetic case
  `correlates typed poll responses before recording or interpreting them`
  in the same suite checks that conflicting job IDs or a changed attempt or
  provider produce no poll event, interpretation, status update, price or
  billing contribution. A separate request ID or missing echoed identifiers
  alone do not imply a mismatch. `mismatchedPollIsInert` requires unchanged
  state and no effects in all 62 states. The counterexample treats the response
  as a valid terminal `poll`. The webhook model checks that it cannot win,
  not how PHP compares identifiers or computes amounts. The charge model and
  `DurableCallbackBillingTest` cover amount resolution separately.

Recovery dispatches without claiming. Until workers advance the first batch,
repeated invocations can select the same rows. The test does not run workers
or assume an order for tied timestamps. The PHP cases exercise representative orderings,
not all interleavings. Neither the checker nor these mappings establish
atomicity across database commit, queue publication, expiry during I/O or
concurrent finalizers. They exclude queue internals, payload handling, real
clock drift, artifacts, outbound delivery and worker overlap past timeout.

## Run the checks

From the repository root, confirm `go1.26.10` and run the fixed points and
sensitivity tests:

```bash
make COMPOSE="podman compose" go ARGS="version"
make COMPOSE="podman compose" go ARGS="test -race -count=1 -cover -v ./internal/imagegenerationformal"
make COMPOSE="podman compose" go ARGS="vet ./internal/imagegenerationformal"
```

Run the [testing database preflight](testing.md) first. Use only a disposable
`testing` database, with `DB_URL` unset and no cached configuration. Run each
suite below against the same source revision. To select a single case, pass
its quoted title prefix as the second argument. These tests use PHP production
entry points with synthetic data, not live provider calls.

```bash
conformance() {
  make COMPOSE="podman compose" \
    DC="podman compose exec -e DB_DATABASE=testing" \
    test-laravel ARGS="$1 ${2:+--filter='$2'}"
}
conformance tests/Feature/Services/Billing/FallbackImageBillingPolicyTest.php
conformance tests/Feature/Services/Billing/BillingMediaPurgeTest.php
conformance tests/Feature/Services/Billing/BillingMediaBillingTest.php
conformance tests/Feature/Services/Billing/DurableCallbackBillingTest.php
conformance tests/Unit/Services/AI/Lifecycle/DurableAttemptPriceEvidenceTest.php
conformance tests/Feature/Services/Cleanup/ContentCleanupServiceTest.php
conformance tests/Feature/Http/Actions/v1/Project/DeleteProjectActionTest.php
conformance tests/Feature/Http/Actions/v1/Company/DeleteCompanyActionTest.php
conformance tests/Feature/Services/Cleanup/CutWriterConcurrencyTest.php
conformance tests/Feature/Services/Media/MediaConcurrencyTest.php
conformance tests/Feature/Console/Commands/PruneExpiredArtifactsTest.php
conformance tests/Feature/Http/Actions/v1/Image/UploadActionTest.php
conformance tests/Feature/Http/Actions/v1/Image/GenerationBindingTest.php
conformance tests/Unit/Services/AI/Lifecycle/ArtifactStorageServiceTest.php
conformance tests/Unit/Services/Media/MediaObjectJournalTest.php
conformance tests/Unit/Services/Media/MediaObjectReclaimerTest.php
conformance tests/Unit/Migrations/GenerationScopedRetentionSchemaTest.php
conformance tests/Unit/Contracts/OpenApiContractTest.php
cmp packages/contracts/openapi.yaml docs/openapi.yaml
conformance tests/Feature/Http/Actions/v1/Image/GetActionTest.php
conformance tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php
conformance tests/Feature/Console/Commands/RecoverProviderWebhookEventsTest.php
conformance tests/Unit/Jobs/AI/ProcessProviderWebhookEventTest.php
conformance tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php
```

To rerun the default route (including the synthetic negative control),
ordinary S3 and callback cases individually in the same shell:

```bash
conformance tests/Feature/Services/Cleanup/ContentCleanupServiceTest.php \
  'never promotes an unqualified historical project even after ordinary reclamation succeeds'
conformance tests/Feature/Services/Billing/BillingMediaPurgeTest.php \
  'purges at the database deadline without waiting for legacy writes or storage confirmation'
conformance tests/Feature/Services/Media/MediaConcurrencyTest.php \
  'commits ordinary send authority and drains only a successful single S3 PUT'
conformance tests/Feature/Services/Media/MediaConcurrencyTest.php \
  'keeps S3 outside nested upload and generated compensation and refuses duplicate uncertain sends'
conformance tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php \
  'acknowledges without dispatch when the database clock reaches'
recovery=tests/Feature/Console/Commands/RecoverProviderWebhookEventsTest.php
conformance "$recovery" 'recovers failed, stale queued'
conformance "$recovery" 'dispatches the oldest 50 eligible events'
```
