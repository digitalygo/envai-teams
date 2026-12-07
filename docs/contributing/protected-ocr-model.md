# Protected OCR model mapping

The [independent Go checker][model] covers the ordering and retry invariants of
[phase 2][plan], under the [billing directive][billing],
[billing expectation][expectation], and [PII directive][pii]. It is not imported
by the application and uses only the Go standard library.

## Bounds and effects

- One opted-in turn, one fixed claim, two distinct protected OCR attachment
  revisions, and one attempt identity per `(input, attachment)`. The two roots
  start before acceptance, with either both pins or a missing second pin.
- Breadth-first search applies all 38 inputs at every reachable state, including
  duplicates, and stops only at a checked fixed point or the first violation.
  A stutter means no change to the tracked effects, not necessarily an API
  refusal. Counters distinguish zero, one, and two or more effects. Invalid
  actions and duplicates do not create new attempt identities.
- Preparation and the paid gate abstract verified artifact provenance and
  admission with positive available credit and cap room, no financial lock,
  and a frozen tariff. A denial is terminal for this attempt; reopening the gate
  does not resend. Grant atomically consumes the only entitlement. Its holder
  can enter the external call after cancellation or expiry in this model; this
  represents a scheduling gap, not authorization for a fresh call.
- An observed response represents known, billable usage. Only it can produce a
  debit, even if cancellation, lease loss, expiry, or a later receipt failure
  prevents delivery. Ambiguity never authorizes a debit, marks work free, or
  gives another send. Provider rejection is also non-retriable; the worker can
  conservatively send it down the ambiguous branch. A transport `402` and a
  local admission `402` are not the same effect.
- Only an unexpired receipt can be opened under a live claim. Text returned to
  the gateway must be text-only, valid, and settled; the model checks an explicit
  projection effect after the receipt, not readiness inferred from a status bit.
  Already obtained valid text remains valid after receipt expiry. The PII state
  summarizes successful initial preflight, including durable dictionary changes
  when any are needed. No model boundary, including the first title call, can
  open with one missing or invalid projection, failed PII, or a lost claim.

## Refinement and conformance targets

| Model input or effect | Production boundary | Conformance target |
| --- | --- | --- |
| Accept, reserve, prepare | [`MessagePreparation::prepare`][prepare], [`Runtime.AcceptTurn`][accept], [`ProtectedOcrAttemptService::reserve` and artifact binding][attempt], [`ProtectedOcrInputPreparer`][preparer] | [Cross-plane test][conformance]: real upload, prepared pin, denied pre-acceptance poll with zero jobs/OCR, committed Go acceptance, two polls enqueue one job. `AcceptedInputSnapshotTest`, `ProtectedOcrAttemptServiceTest`: incomplete snapshot, duplicate reserve, stale claim and immutable artifact. |
| Grant, send, ambiguity | [`markSubmitted`][attempt], [`ProtectedOcrBillingAdmission::admit`][admission], [`ProtectedOcrWork::run`][worker] and [`MistralOcrProvider::submitTextOnly`][transport] | [Cross-plane test][conformance]: one text-only OCR request for the verified, private PDF and no duplicate on redelivery. `ProtectedTurnMistralOcrNoHoldTest`: one grant and zero held. `ProtectedOcrAttemptServiceTest`: one OCR request even after an ambiguous response or provider `402`. |
| Complete, expire, cancel, settle | [`storeReceipt`, `openReceipt`, `pruneExpired`][attempt]; [`recordOutcome`][admission] and [`BillingLedger::settle`][ledger] | [Cross-plane test][conformance]: sealed receipt, exact text on a live claim and one settled debit after replay. `ProtectedOcrAttemptServiceTest`: late receipt, exact expiry, dedup after prune and settlement even when the response cannot produce complete text. `ProtectedTurnMistralOcrNoHoldTest`: no debit on unknown. |
| Projection, PII, first model | [`ProtectedOcrWork::poll`][worker], [`Chat.protectOCRFiles`][chat], [`Chat.preparePrivacyTurn`][privacy], [`PostgresStore.Save`][store] | `TestProtectedOCRTurnCarriesPseudonymizedExtractedText`, `TestProtectedOCRFailuresHaveZeroModelCalls`, `TestProtectedOCRPIIErrorHasZeroModelCalls`: inspect captured model payload and require zero calls for invalid or missing second attachment, cancellation, or failed PII. |

Conformance is separate from the model. The isolated cross-plane test below
establishes the normal PDF sequence; the ordinary PHP HTTP polling test
substitutes the worker and the PHP worker fixture itself synthesizes acceptance.
Neither substitutes for the cross-plane test. Run the mapped ordinary Pest
cases on an isolated PostgreSQL `testing` database after the [test preflight][testing],
and run the gateway cases with
`make go ARGS='test -race -count=1 -run ProtectedOCR ./internal/chat ./internal/gateway'`.

Mapping caveat for peer review: `ProtectedOcrWork::run` in the inspected worktree
settles reported usage and calls `project` for validation before `storeReceipt`;
`poll` returns text only after `openReceipt`. The checker verifies receipt before
returning text. The worker's validation order is not evidence that the receipt
precedes *every* execution of the projection function. If that stricter order
is required, this source path does not conform.

## Exact exclusions

No other turns, tenants, claims or lease reacquisition, new revisions, manifest
sizes other than two slots, or unprotected/native/Wiki paths. Time is binary per
attachment, using the earliest relevant deadline; no clocks, lease renewal, or
poll/backoff bounds. Commits are atomic edges. Both slot orders are explored even
where the gateway currently polls sequentially. No SQL lock, queue, process,
transaction rollback, or network implementation is exercised; duplicate
commands represent replay, not process history. No byte or format parsing,
crypto, token/dictionary content, actual tariff arithmetic, balances or cap
resets, accounting reconciliation after an ambiguous send, ATP events, or model
behavior after first entry. No eventual completion, fairness, or other liveness
claim.

## Run the normal synthetic conformance test

From the repository root:

```bash
make COMPOSE='docker compose' test-protected-ocr-conformance
```

Use `COMPOSE='podman compose'` when the Compose provider supports `up --wait`
and the same images are already available in its local store. Run as a non-root
user with `openssl` and Composer dev dependencies installed under
`apps/control-plane/vendor`. The target uses local images: `postgres:18-alpine`,
`redis:alpine`, `envai-gateway-dev:local` (with the repository's Go module cache),
and `sail-8.5/app:latest` (with PHP's PostgreSQL extension and Poppler). Pin a
run to local tags or digests with `OCR_CONFORMANCE_POSTGRES_IMAGE`,
`OCR_CONFORMANCE_REDIS_IMAGE`, `OCR_CONFORMANCE_GO_IMAGE`, and
`OCR_CONFORMANCE_PHP_IMAGE`. The script generates a fresh Laravel key and
PostgreSQL password each run and uses the caller's UID and GID for the Go and PHP
containers. The repo's root `.env` is not loaded; the target refuses nonempty
`.env` or `.env.testing` files inside `apps/control-plane`. The test does not
build or pull images or fetch dependencies.

The target creates a unique Compose project with an internal network and no
published ports. Laravel applies the existing migrations to `ocr_conformance`.
The Pest case is outside the ordinary suites and does not use their fixture
transaction: Laravel commits application-generated rows before the test-only Go
process connects to the same PostgreSQL database and runs `Runtime.AcceptTurn`
with the production Redis-backed journal. The test runs the real database queue
via `queue:work --once`; only Mistral's HTTP response is faked. Storage uses the
real Laravel private local disk and its signed URL. The target removes its
containers, volumes, network and scratch files on exit, including a failed test.
Rollback is teardown, not a migration or data reset on another stack.

This test covers one synthetic, one-page PDF and sequential acceptance replay,
poll replay and queue redelivery. It does not test the Go message endpoint,
production database grants or PgBouncer, S3, a live provider, PII or model
inference, concurrency or crash recovery. Provider `402` and invalid projection
remain separate worker regression cases, not cross-plane or live tests.

## Run the checker

From the repository root with the local toolchain container:

```bash
make go ARGS='test -race -count=1 -cover -v ./internal/protectedocrformal'
```

With the repository-pinned Go 1.26.10 already installed, the equivalents are:

```bash
cd apps/execution-plane
GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off \
  go test -race -count=1 -cover -v ./internal/protectedocrformal
GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go vet ./internal/protectedocrformal
```

[model]: ../../apps/execution-plane/internal/protectedocrformal
[conformance]: ../../apps/control-plane/tests/Integration/ProtectedOcrConformanceTest.php
[plan]: ../../substrate/traces/plans/2026-12-04-ocr-first-protected-chat-documents.md
[billing]: ../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md
[expectation]: ../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md
[pii]: ../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md
[prepare]: ../../apps/control-plane/app/Services/ChatAttachments/MessagePreparation.php
[accept]: ../../apps/execution-plane/internal/orchestrator/turn_journal.go
[attempt]: ../../apps/control-plane/app/Services/ChatAttachments/ProtectedOcrAttemptService.php
[preparer]: ../../apps/control-plane/app/Services/ChatAttachments/ProtectedOcrInputPreparer.php
[admission]: ../../apps/control-plane/app/Services/ChatAttachments/ProtectedOcrBillingAdmission.php
[worker]: ../../apps/control-plane/app/Services/ChatAttachments/ProtectedOcrWork.php
[transport]: ../../apps/control-plane/app/Services/Wiki/Conversion/MistralOcrProvider.php
[ledger]: ../../apps/control-plane/app/Services/Billing/BillingLedger.php
[chat]: ../../apps/execution-plane/internal/chat/protected_ocr.go
[privacy]: ../../apps/execution-plane/internal/chat/privacy.go
[store]: ../../apps/execution-plane/internal/pii/store.go
[testing]: testing.md
