# ScaleDown wiki classifier

Contract verification: 2026-10-14. Source baseline: the current files published
at `a56a8ecb2e1bdabdda4f2e0d8d738419616baf7d`, snapshotted before this change.

## Current selection notice

Since 2026-10-15 the wiki Decisions classifier (`wiki_query_category_index`,
source classification, and reclassification on `/api/alpha/decisions`) is
configured by `WIKI_DECISIONS_MODEL` and defaults to
`openai/gpt-6-luna-decisions` when unset or blank after trimming whitespace.
Managed wiki chat roles are configured separately via `WIKI_SUPERVISOR_MODEL`
and `WIKI_SUBAGENT_MODEL` across both `inbox` and `outbox`, with legacy
`WIKI_MAINTENANCE_MODEL` retained only as an independent fallback for each
missing or blank chat role. Decisions requests reuse the shared
37-provider `provider.only` allowlist (all 36 previously trusted providers plus
canonical `scaledown`) with `allow_fallbacks=false`, without Chat or
alternate-model fallback, while `openrouter.SummaryPolicy()` remains narrower
(`provider.only: ["scaledown"]`, `allow_fallbacks: false` for
`scaledown/summarize`), and Decisions validation still enforces complete choice
probability distributions.

On 2026-10-20 a one-time manual candidate trial of `scaledown/classify-1`
(`67` POSTs: `66` completed typed responses with `text` selected after
`canary-object` returned HTTP `400`) passed contract and local budget gates but
did not pass the frozen semantic adoption gates (`42/60` reference agreement vs
`54/60` required, `2/3` heldout-family novelty, and `3/4` `noul` relevance); see
the [single-document Decisions classification operation record](../../../substrate/traces/operations/2026-10-19-single-document-decisions-classification.md).
`WIKI_DECISIONS_MODEL` therefore remains `openai/gpt-6-luna-decisions` by
default, with no prompt, summary-cap, or production deployment change. The rest
of this document is the historical `scaledown/classify-1` validation of
2026-10-14; its recorded results and scope are preserved and it is not a corpus
calibration or live provider validation of `openai/gpt-6-luna-decisions` or any
configured override model.

## Current cardinality notice

Current code in `internal/wiki/classifier.go` and `internal/wiki/worker.go`
classifies and reclassifies one pending source at a time (`len(documents) > 1`
rejected before any provider call), sending one full source and one
`file_id`-keyed `choice` question alongside the shared category catalog per
provider evaluation (`NewCategory: true` without a provider call when the
catalog is empty; reclassification may evaluate a pending source again after
categories change). Persisted `InboxBatchSize` (`batch_sizes.inbox`, default
`25`) is only snapshot scheduling metadata (`batch_index`), not provider or
operation cardinality. Category `Query` batching (up to 200 metadata
questions), OCR conversion, and managed-agent `RunFile` calls are unchanged,
and sources are never truncated so a single large source can still fail
`WIKI_DECISIONS_MAX_INPUT_BYTES` (`input_too_large`) or provider context limits.
The sections below preserve the 2026-10-14 validation baseline, dates, and
results unchanged.

## Provider contract

- [OpenRouter's model page](https://openrouter.ai/scaledown/classify-1) identifies
  `scaledown/classify-1` as a Decisions model supporting choice, yes/no and
  ordered-scale questions. It describes calibrated probabilities and
  request compatibility with TypeSafe's Decisions interface.
- The unauthenticated [model endpoint catalog](https://openrouter.ai/api/v1/models/scaledown/classify-1/endpoints)
  lists the provider slug `scaledown`, a 1,000,000-token context window, and
  input/output modalities ending in `decisions`. Its listed price at verification
  is USD 0.04 per million input tokens and zero per output token, with a 20%
  promotional discount. These are observed prices, not billing constants.
- The [Decisions API reference](https://openrouter.ai/docs/api/api-reference/alphadecisions/submit-a-decisions-request)
  and [OpenAPI specification](https://openrouter.ai/openapi.json) define
  `POST /api/alpha/decisions` with bearer authentication, `model`, `state`,
  `questions`, and optional provider routing. Responses contain typed `answers`,
  served `model`, usage tokens, and optional `id`, `provider`, and `usage.cost`.
- Each source uses a `choice` question over existing categories plus the explicit
  `new_category` alternative. Query pertinence uses one `noul` question per entry.
  The [official classification example](https://openrouter.ai/docs/cookbook/evaluate-and-optimize/jev-classification)
  distinguishes exclusive choices from independently evaluated yes/no labels.
  Multiple entries can therefore qualify; query scores are not normalized across
  the candidate set. Sorting and thresholding remain local application policy.

The adapter pins only `scaledown` and explicitly disables provider fallbacks.
The shared provider allowlist for other model calls is unchanged. No Chat,
generation, reranking, or alternate-model fallback is introduced. The existing
Decisions request and internal result types suffice; no public API, DTO, SDK or
database migration changes are required.

## Preserved guarantees and limits

The decoded answer map must have exactly the expected identities and answer
types. Every choice distribution must cover all allowed choices,
contain finite probabilities in [0, 1], and total 1 within the existing tolerance.
The generic upstream schema marks choice probabilities optional; the wiki
deliberately rejects an omitted or partial distribution. No values are invented
from confidence and no partial classification is accepted.

Query retains independent relevance probabilities, inclusive threshold comparison,
descending score then ascending entry ID, evaluated/total counts, and explicit
incomplete-batch errors. The default 0.5 threshold is an uncalibrated application
policy. The provider's calibration description does not establish precision or
recall on the workspace corpus; deterministic GET remains available.

The 200-question batch cap and default 8 MiB serialized-input cap are application
limits, not verified ScaleDown maximums. Bytes are not tokens. Complete inputs
are never silently truncated; provider context or payload rejection remains an
explicit error. The inspected catalog/schema do not establish a model-specific
question maximum or account throughput allowance. Actual account access and
limits must be checked during an authorized release smoke.

Accounting retains requested and served model identifiers separately, returned
`usage.cost` with the existing 12-decimal normalization, missing-cost uncertainty,
genuine zero costs, and intent
creation before provider calls. Invalid responses retain observed costs.
Authentication, redirects, HTTP error handling, cancellation, durable accounting
retries, and no automatic replay of ambiguous paid calls are unchanged.

## Verification

The model/routing regression fails against the preserved source baseline: the
old model and shared provider list do not satisfy the selected provider contract.
Local HTTP fixtures cover the selected model, dedicated route, restricted
routing, full source content, classification/reclassification, dated served-model
provenance, 405-entry query batching, threshold equality, sorting, multiple
relevant entries, and rejection of incomplete batches or choice distributions.
Rejected responses keep their cost observations and are not replayed.

Final validation used Go 1.26.9 and an isolated PostgreSQL 18 database populated
by Laravel migrations. All 30 execution-plane packages passed the full uncached
race suite. Package serialization prevents separate test spools from sharing
global recovery sweeps against the same database:

```sh
cd apps/control-plane
APP_ENV=testing php artisan migrate --force --no-interaction
cd ../execution-plane
go test -race -p 1 -count=1 -coverprofile=/tmp/scaledown-final.cover ./...
go vet ./...
GOLANGCI_LINT_CACHE=/tmp/scaledown-lint-cache golangci-lint run \
  --max-same-issues=0 --max-issues-per-linter=0 ./...
```

Vet passed and lint reported zero issues. The full race run measured 92.6%
statement coverage for `internal/decisions`, 85.8% for `internal/wiki`, and 100%
for `internal/openrouter`. The executable production delta is one changed line,
covered (100%); its containing coverprofile block has four covered statements.
The model constant and documentation have no executable-line denominator. Exact
model selection is asserted by the HTTP regressions. Delta lines were determined
by comparing the final files to their pre-edit snapshots, not the imported Git
working tree's older HEAD.

Two initial full runs without package serialization failed the unchanged
`TestReviewKnownTerminalBeyondSpoolBatch`; this occurred both with and without
coverage. Its isolated race run passed ten repetitions. Concurrent packages had
shared one database while maintaining separate terminal spools; the final run
uses the existing serialized database-test convention, with no skipped or
weakened assertions. The first lint attempt could not create its default cache
on the read-only home filesystem; rerunning with a writable cache passed.

No authenticated or paid provider calls were performed. Release still requires
an authorized account smoke, complete-choice-distribution verification, and
corpus-specific relevance calibration.

The local Laravel/FFS/Go HTTP cross-runtime lifecycle was rerun with the reviewed
ScaleDown source under the race detector: it passed in 16.43 seconds (17.491
seconds for the package). It covered native uploads through an S3-compatible
emulator, inbox and reclassification, artifact CAS and references, staging,
sync/outbox, and all 12 invalid-content regressions. It recorded 24 synthetic
provider calls and five durable events. The emulator is not a production S3
verification, and synthetic responses do not establish live provider behavior.
