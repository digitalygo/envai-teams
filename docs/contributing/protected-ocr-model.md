# Protected OCR model mapping

The [independent Go checker][model] covers the ordering and retry invariants of
[phase 2][plan], under the [billing directive][billing],
[billing expectation][expectation], and [PII directive][pii]. It is not imported
by the application and uses only the Go standard library.

## Bounds and effects

- One opted-in turn, one fixed claim, and two distinct protected attachment
  revisions. Each slot has a fixed kind chosen by the server-side format: an
  OCR slot follows the OCR lifecycle below (for a DOCX input its prepared
  artifact is the validated rendered PDF, `docx_pdf`), and a direct-text slot
  reads a pinned TXT or Markdown snapshot directly. Six roots are explored:
  two OCR slots, two direct slots, both mixed orders, and a missing second
  pin for an OCR pair and for a mixed pair. One attempt identity exists per
  `(input, attachment)` for OCR slots; direct slots never reserve an attempt.
- Breadth-first search applies all 43 inputs at every reachable state,
  including duplicates, and stops only at a checked fixed point or the first
  violation. Counters distinguish zero, one, and two or more effects.
  Invalid actions and duplicates do not create new attempt identities.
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
- A direct slot has no OCR effects by construction: no reservation, paid
  grant, send, receipt, or debit is reachable for it, in either slot order.
  Its only lifecycle is a valid direct read, a failed direct read (missing,
  invalid, or out-of-scope snapshot), and then a valid or invalid projection.
  A direct projection requires the direct read and a live claim, never a
  receipt or settlement. A replayed claim is a terminal claim state like
  cancellation and lease loss for disclosure purposes: it blocks new direct
  reads, projections, PII commitment, and the first model call, while an
  already granted OCR send may still be accounted for.
- The public capability for the direct path is
  `chat_attachment_direct_text_pii`, independent of `chat_attachment_ocr_pii`:
  a mixed turn requires both. The Go flag is
  `CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED` (also requiring
  `CHAT_ATTACHMENTS_ENABLED=true` in Go); the matching PHP flag is
  `direct_text_enabled`. The internal content purpose is
  `direct_text`, reused on the accepted-input read contract. The gateway
  signals support to the control plane with the optional prepare field
  `direct_text_supported`; without a positive signal and its own active flag,
  the control plane must not produce or return `direct_text`, and a replay
  without the signal is rejected without reclassifying the admitted input.
- Only an unexpired receipt can be opened under a live claim. Text returned to
  the gateway must be text-only, valid, and settled; the model checks an explicit
  projection effect after the receipt, not readiness inferred from a status bit.
  Already obtained valid text remains valid after receipt expiry. The PII state
  summarizes successful initial preflight, including durable dictionary changes
  when any are needed. No model boundary, including the first title call, can
  open with one missing or invalid projection of either kind, failed PII, or a
  lost, cancelled, or replayed claim.

## Refinement and conformance targets

| Model input or effect | Production boundary | Conformance target |
| --- | --- | --- |
| Accept, reserve, prepare | [`MessagePreparation::prepare`][prepare], [`Runtime.AcceptTurn`][accept], [`ProtectedOcrAttemptService::reserve` and artifact binding][attempt], [`ProtectedOcrInputPreparer`][preparer] | [Cross-plane test][conformance]: real upload, prepared pin, denied pre-acceptance poll with zero jobs/OCR, committed Go acceptance, two polls enqueue one job. `AcceptedInputSnapshotTest`, `ProtectedOcrAttemptServiceTest`: incomplete snapshot, duplicate reserve, stale claim and immutable artifact. |
| Grant, send, ambiguity | [`markSubmitted`][attempt], [`ProtectedOcrBillingAdmission::admit`][admission], [`ProtectedOcrWork::run`][worker] and [`MistralOcrProvider::submitTextOnly`][transport] | [Cross-plane test][conformance]: one text-only OCR request for the verified, private PDF and no duplicate on redelivery. `ProtectedTurnMistralOcrNoHoldTest`: one grant and zero held. `ProtectedOcrAttemptServiceTest`: one OCR request even after an ambiguous response or provider `402`. |
| Complete, expire, cancel, settle | [`storeReceipt`, `openReceipt`, `pruneExpired`][attempt]; [`recordOutcome`][admission] and [`BillingLedger::settle`][ledger] | [Cross-plane test][conformance]: sealed receipt, exact text on a live claim and one settled debit after replay. `ProtectedOcrAttemptServiceTest`: late receipt, exact expiry, dedup after prune and settlement even when the response cannot produce complete text. `ProtectedTurnMistralOcrNoHoldTest`: no debit on unknown. |
| Direct read, mixed turn, replay | `direct_text` classification in [`MessagePreparation::prepare`][prepare], the `direct_text` purpose in [`AcceptedInputStore::read`][accepted], the `direct_text_supported` prepare signal, and the Go protected preflight resolving slots by kind before [`Chat.preparePrivacyTurn`][privacy] | [Cross-plane test][conformance] direct and mixed cases: a pinned TXT resolves only after Go acceptance under a live claim, a stale fence and a tampered snapshot are rejected without skipping the slot, and mixed TXT+PDF creates exactly one OCR attempt, one provider object, and one debit for the PDF. Go preflight-to-model cases (teammate runtime) must assert zero model calls for a failed direct slot in either order and pseudonymized direct text in the captured payload. |
| Projection, PII, first model | [`ProtectedOcrWork::poll`][worker], [`Chat.protectOCRFiles`][chat], [`Chat.preparePrivacyTurn`][privacy], [`PostgresStore.Save`][store] | `TestProtectedOCRTurnCarriesPseudonymizedExtractedText`, `TestProtectedOCRFailuresHaveZeroModelCalls`, `TestProtectedOCRPIIErrorHasZeroModelCalls`: inspect captured model payload and require zero calls for invalid or missing second attachment, cancellation, or failed PII. |

Conformance is separate from the model. The isolated cross-plane test below
establishes the normal PDF and DOCX-renderer sequences and the direct and
mixed sequences; the ordinary PHP HTTP polling test
substitutes the worker and the PHP worker fixture itself synthesizes acceptance.
Neither substitutes for the cross-plane test. Run the mapped ordinary Pest
cases on an isolated PostgreSQL `testing` database after the [test preflight][testing],
and run the gateway cases with
`make go ARGS='test -race -count=1 -run ProtectedOCR ./internal/chat ./internal/gateway'`
and `make go ARGS='test -race -count=1 -run DirectText ./internal/chat ./internal/gateway ./internal/attachments'`.
The direct and mixed cross-plane cases are compositional: they prove the
real PHP preparation, Go `AcceptTurn`, and accepted-input read over the
committed database, zero OCR rows, jobs, reservations, and provider sends for
the direct slot, and exactly one of each for the OCR slot in a mixed turn.
They do not by themselves prove the Go preflight-to-model boundary; that
remains the Go runtime tests mapped above, run by the same script.

Mapping caveat for peer review: `ProtectedOcrWork::run` in the inspected worktree
settles reported usage and calls `project` for validation before `storeReceipt`;
`poll` returns text only after `openReceipt`. The checker verifies receipt before
returning text. The worker's validation order is not evidence that the receipt
precedes *every* execution of the projection function. If that stricter order
is required, this source path does not conform.

For new protected chat DOCX attachments (`docx_pdf`), local isolated DOCX-to-PDF
rendering and completeness validation occur before the Mistral submission
boundary: the original DOCX is conserved, only a validated PDF pinned to the
original revision and authorized send is admitted to Mistral via a private
short-lived URL, and invalid or incomplete conversion aborts before Mistral with
no fallback to the original DOCX. The formal checker's verified-artifact
provenance, PDF-only Mistral submission, no-monetary-pre-count / actual-page
settlement, privacy-after-OCR, and no-blind-replay invariants apply unchanged;
byte and format rendering remain outside the formal model's exclusions. The
cross-plane conformance test below covers this path with a real isolated
pinned Gotenberg renderer and a synthetic DOCX fixture; only Mistral is
faked.

## Exact exclusions

No other turns, tenants, claims or lease reacquisition, new revisions, manifest
sizes other than two slots, or unprotected/native/Wiki paths. The historical
`protected_text` PDF path is out of scope and is not reused for direct text.
Time is binary per
attachment, using the earliest relevant deadline; no clocks, lease renewal, or
poll/backoff bounds. Commits are atomic edges. Both slot orders are explored even
where the gateway currently polls sequentially. A replayed claim is modeled
as a live claim presented again, not as a second turn. No SQL lock, queue, process,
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
`sail-8.5/app:latest` (with PHP's PostgreSQL extension and Poppler), and the
pinned `gotenberg/gotenberg:9.13.0-libreoffice` digest for DOCX rendering. Pin a
run to local tags or digests with `OCR_CONFORMANCE_POSTGRES_IMAGE`,
`OCR_CONFORMANCE_REDIS_IMAGE`, `OCR_CONFORMANCE_GO_IMAGE`,
`OCR_CONFORMANCE_PHP_IMAGE`, and `OCR_CONFORMANCE_DOCX_IMAGE`. The script
generates a fresh Laravel key and PostgreSQL password each run and uses the
caller's UID and GID for the Go and PHP containers. The repo's root `.env` is
not loaded; the target refuses nonempty `.env` or `.env.testing` files inside
`apps/control-plane`. The test does not build or pull images or fetch
dependencies.

The target creates a unique Compose project with internal networks and no
published ports; the renderer shares a separate internal network only with
the test `control-plane`, never with PostgreSQL, Redis or the Go toolchain.
On a Docker host whose default address pools are exhausted
or collide, pass throwaway explicit subnets with
`OCR_CONFORMANCE_SUBNET=<cidr>` and
`OCR_CONFORMANCE_RENDERER_SUBNET=<cidr>`; the defaults are the private
`10.250.250.0/24` and `10.250.251.0/24`. Each case
runs against its own disposable database, `ocr_conformance_pdf`,
`ocr_conformance_docx`, `ocr_conformance_direct`, or `ocr_conformance_mixed`,
created and migrated inside this throwaway stack
only, so cases never depend on execution order and no shared database is
reset or migrated. Laravel applies the existing migrations to the per-case
database.
The Pest case is outside the ordinary suites and does not use their fixture
transaction: Laravel commits application-generated rows before the test-only Go
process connects to the same PostgreSQL database and runs `Runtime.AcceptTurn`
with the production Redis-backed journal. The test runs the real database queue
via `queue:work --once`; only Mistral's HTTP response is faked. Storage uses the
real Laravel private local disk and its signed URL. The target removes its
containers, volumes, network and scratch files on exit, including a failed test.
Rollback is teardown, not a migration or data reset on another stack.

This test covers one synthetic one-page PDF and one synthetic DOCX rendered
to a pinned PDF by the isolated Gotenberg service, plus sequential acceptance
replay, poll replay and queue redelivery. For the DOCX case it asserts that
the private provider artifact is a PDF whose verified page count and
extracted fixture text match, that the original DOCX is unchanged, and that
OCR is charged once for the reported pages. It also covers, each in its own
disposable database, a direct-only TXT turn resolved after acceptance with a
stale-fence rejection, a prepare replay, and zero OCR attempts, jobs, billing
rows, or provider sends, and a mixed TXT+PDF turn in that order whose tampered
direct snapshot is rejected with a checksum error while the PDF alone creates
one attempt, one provider object, one settled debit, and one provider send.
It does not test the Go message endpoint,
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
[accepted]: ../../apps/control-plane/app/Services/ChatAttachments/AcceptedInputStore.php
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
