# Image generation model mapping

The [checker](../../apps/execution-plane/internal/imagegenerationformal/)
uses Go 1.26.10 and the standard library only. It does not import the product
or call providers. The models check separate safety properties, not the
composition of webhook handling with billing. The policy sources are:

- [Company credit directive](../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md)
  and [customer expectation](../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md)
- [Async lifecycle](../../apps/control-plane/substrate/directives/images/DRC-async-image-generation-lifecycle.md)
  and [generation retention](../../apps/control-plane/substrate/directives/images/DRC-generation-scoped-media-retention.md)

`explore.go` starts a breadth-first search at each zero value. It checks every
input at every reachable state, including retries, rejected inputs and edges
back to known states. Replies and dispatch effects are checked even on state
self-loops. The search ends when the queue drains, not at a trace length.
`checker_test.go` checks the resulting counts and injects incorrect transitions
that must produce named counterexamples with a trace. Depth is the longest
shortest path from the root.

| Root | Inputs | States | Edges | Depth |
| --- | ---: | ---: | ---: | ---: |
| `fallback{}` | 21 | 2,346 | 49,266 | 10 |
| `webhook{}` | 18 | 62 | 1,116 | 6 |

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
computable. `frozenAmount` represents the exact sum implied by stable,
normalized financial facts, not a stored PHP amount. The model excludes price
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
  `Services/Billing/FallbackBillingPolicy::freezeIfEligible` checks the pin,
  deadline, key, terminal parent and attempts, then classifies submissions.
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
  `returns status one second before` and `returns 404 when the generation key is no longer available`.
- `purge` models one successful deletion transaction for one reservation.
  `Services/Media/GenerationPurgeService::purgeExpiredRequests` locks an expired
  request and calls `BillingLedger::absorbMediaGeneration` before deleting it.
  `BillingReservationService::absorbMediaGeneration` calls `settle` only for a
  held reservation. `purgeFrozenCharge` permits and requires first posting of
  the pre-expiry verified sum, including a known zero. Exact addition of
  unchanged normalized amounts is not repricing. No raw reread, reconstruction,
  key restoration, retention extension or wait for evidence is allowed.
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
settlement and a missed freeze. The PHP fixture supplies the pre-expiry mask
and unchanged prices, then checks wallet, held and priced aggregates, supplier
unknown counts, graph deletion and a second purge. It does not exercise the
freeze write itself. [BillingMediaPurgeTest](../../apps/control-plane/tests/Feature/Services/Billing/BillingMediaPurgeTest.php)
checks the ordinary known and unknown aggregate paths separately.

### Conformance limits at 5d21b1c

Full conformance is blocked. `frozenFinancialFacts` assumes stable priced
components. `freezeIfEligible` persists absorbed IDs and a timestamp, not the
sum or a snapshot of non-absorbed prices. `resolveCustomerCharge` sums current
attempt amounts. The `freezes absorbed attempts before settlement` case changes
40,000 to 50,000 micros after freeze and observes a live adjustment. It does
not show a price change during purge, but the mask alone cannot establish
amount immutability. The unchanged-price purge case cannot close that gap.

`submittedAttempts` and `SourceBindingValidator::wasSubmitted` can access
provider identifiers when `submitted_at` is absent. With encryption enabled,
`EncryptedGenerationIdentifier::get` can request a key and decrypt a non-null
identifier. The model's raw-read prohibition is not proof that PHP avoids
that path. Also, `Services/Cleanup/MediaProjectCleanup::purge` can call
`MediaBillingAggregateService::reconcile` and `settleMediaGeneration` before
its separate deletion transaction. That path does not map to the atomic
`purge` edge. The checker cannot establish deletion-only settlement there.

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
  `acknowledges without dispatch when the database clock reaches the deadline after commit`
  sets the database clock to the original deadline at that recheck. It checks
  the generic reply, one queued event, the unchanged deadline and zero jobs.
  `immutableDeadline` and `expiredAfterCommit` reject ignoring expiry while
  pending or publishing anyway. `TestExpiryBeforeDispatchRecheck` also checks
  that expiry preempts `dispatchError`, so no failure is recorded.
- [RecoverProviderWebhookEventsTest](../../apps/control-plane/tests/Feature/Console/Commands/RecoverProviderWebhookEventsTest.php):
  `Console/Commands/RecoverProviderWebhookEvents::handle` selects failed or
  stale queued/processing rows while active. `boundedActiveRecovery` models
  `recover` and `batchFull` as positions 50 and 51 in one ordered selection.
  `recovers failed, stale queued, and stale processing webhook events within the active window`
  starts with an empty jobs table. A stale queued row without a job represents
  the persisted state after `interrupt` and `age`, not a simulated process crash.
  `dispatches the oldest 50 eligible events and recovers event 51 after the first batch is claimed`
  creates 51 eligible rows in reverse `updated_at` order with distinct times.
  It checks the event IDs in job payloads against the oldest 50 events in ascending
  `updated_at` order and checks that event 51 stays queued without a job. The fixture then
  gives the first 50 fresh processing leases. A second invocation must enqueue
  only event 51.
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
make COMPOSE="podman compose" go ARGS="test -count=1 -cover -v ./internal/imagegenerationformal"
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
conformance tests/Feature/Http/Actions/v1/Image/GetActionTest.php
conformance tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php
conformance tests/Feature/Console/Commands/RecoverProviderWebhookEventsTest.php
conformance tests/Unit/Jobs/AI/ProcessProviderWebhookEventTest.php
conformance tests/Unit/Jobs/AI/PollImageGenerationRequestTest.php
```

To rerun the after-commit recheck and recovery cases individually in the same shell:

```bash
conformance tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php 'acknowledges without dispatch when the database clock reaches the deadline after commit'
conformance tests/Feature/Console/Commands/RecoverProviderWebhookEventsTest.php 'recovers failed, stale queued'
conformance tests/Feature/Console/Commands/RecoverProviderWebhookEventsTest.php 'dispatches the oldest 50 eligible events'
```
