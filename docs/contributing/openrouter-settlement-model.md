# OpenRouter settlement model

This bounded check covers retries and replacement evidence for one admitted
OpenRouter invocation. The [billing directive][drc] and [billing expectation][exp]
define policy. The checker explores a projection of that policy, not PHP code
or database isolation.

## State and bounds

[The transition model][model] starts with either an untouched hold or a
historical debit of 2 for ID 1, whose supplier amount of 3 exceeds its catalog
amount of 2. That difference makes accidental repricing observable. A posted ID
distinguishes a settled zero from an unresolved hold. The ledger records the
last pending result category, net debit, movement count and hold release count.

Each state admits 24 actions:

- Twenty observations pair a validated supplier value (unavailable, explicit
  zero, 1, 2 or 3) with a frozen calculation (incomplete usage, complete but
  unpriced usage, valid zero or 2). Values represent ordered amounts after
  normalization, not literal prices. Untrusted zero counts as unavailable.
  No action combines values from different observations.
- Four settlement calls omit the declared observation ID or specify 1, 2 or 3.
  IDs represent successive canonical winners for the bound invocation, not raw
  arrival order. Only three winners fit in the model. Further observations
  leave the state unchanged. A lower-ranked arrival that leaves the winner
  unchanged is equivalent to retrying against the existing evidence.

The bound permits an unresolved observation, catalog-only recovery and a later
verified zero, with retries before and after each change. Calls are atomic and
serialized. The check assumes immutable observations, production ordering by
provenance, time and ID, and validated currency, counts and rates. It does not
compute decimal prices, model races inside transactions, check other providers
or prove eventual delivery. It makes no fairness assumption.

## Invariants and conformance

[The checker][checker] compares every edge with an independent outcome table
and accounting checks. Observing cannot move money. Mismatched IDs and posted-ID
retries preserve state. Missing evidence cannot debit or release a hold.
Unresolved replacements cannot undo a settlement. A first known result releases
once, including zero. Net debit equals the selected amount after each settlement.
A replacement updates identity and posts one signed difference only if the
amount changes.

[SettleBillingAction][action] enters the internal settlement service. These
cases in [SettleBillingActionTest.php][pest] exercise the production path through
signed requests or the ledger:

- [SourceBindingValidator::aiSettlementEvidence][source] selects the bound
  winner, checks declared IDs and recognizes posted keys. The case
  `preserves a posted historical OpenRouter debit until a different canonical
  observation replaces it`
  checks historical replay, stale ID rejection and a positive adjustment.
- [ModelCatalogCharge][catalog] supplies the calculation and completeness
  categories through `frozenAmount` and `hasCompleteUsage`. The case
  `settles one OpenRouter response at the exact higher usable amount and
  replays once`
  covers explicit zero, relative price order, single-source decisions and exact
  amounts. Two cases check pending results:
  `keeps unresolved OpenRouter holds and distinguishes missing pricing from
  incomplete usage` and
  `does not borrow a live OpenRouter tariff when the frozen revision is invalid`.
- [BillingReservationService][service] updates the reservation, hold, wallet
  and movements through `settle` and `postConsumption`. The case
  `reconciles an unknown OpenRouter hold to catalog usage then credits a late
  verified zero once`
  checks a declared ID without evidence, recovery, a credit and duplicate delivery.

## Running the checks

From the repository root, use the [module's Go 1.26.12 toolchain][go]. The
standalone checker uses only the standard library. The gateway does not import it.

```bash
make COMPOSE='podman compose' go ARGS='test -count=1 -v -cover ./internal/openroutersettlementformal'
make COMPOSE='podman compose' go ARGS='vet ./internal/openroutersettlementformal'
```

[The test entry points][tests] check the breadth-first fixed point and inject
faults to exercise counterexample reporting. The queue drains without a depth
cutoff. Expected counts include self-loops:

| Root | States | Edges | Changes | Self-loops |
| --- | ---: | ---: | ---: | ---: |
| Held | 591 | 14,184 | 5,627 | 8,557 |
| Historical | 175 | 4,200 | 996 | 3,204 |

After the [database safety preflight](testing.md) on an isolated testing
database, run conformance separately:

```bash
make DC='podman compose exec -e DB_DATABASE=testing' test-laravel ARGS='tests/Feature/Http/Actions/v1/Billing/SettleBillingActionTest.php'
```

Retain both exit statuses, the revision, Go version, per-root counts, coverage
and Pest summary. A model failure reports a shortest action trace and the
failing edge. A missing or failed run leaves verification incomplete.

[drc]: ../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md
[exp]: ../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md
[model]: ../../apps/execution-plane/internal/openroutersettlementformal/model.go
[checker]: ../../apps/execution-plane/internal/openroutersettlementformal/checker.go
[action]: ../../apps/control-plane/app/Actions/v1/Billing/SettleBillingAction.php
[pest]: ../../apps/control-plane/tests/Feature/Http/Actions/v1/Billing/SettleBillingActionTest.php
[source]: ../../apps/control-plane/app/Services/Billing/SourceBindingValidator.php
[catalog]: ../../apps/control-plane/app/Services/Billing/ModelCatalogCharge.php
[service]: ../../apps/control-plane/app/Services/Billing/BillingReservationService.php
[go]: ../../apps/execution-plane/go.mod
[tests]: ../../apps/execution-plane/internal/openroutersettlementformal/model_test.go
