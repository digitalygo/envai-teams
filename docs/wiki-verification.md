# Wiki V1 verification and review guide

The coordinated change implements the approved wiki lifecycle across Envai Teams,
its existing FFS, and the PHP SDK. Markdown remains authoritative in FFS PostgreSQL;
Envai stores identities, lifecycle/catalog projections, invocation evidence and
immutable event metadata. Original files and temporary conversion transport
payloads use private S3. No customer billing or settlement is enabled.

## Review map

| Boundary | Implementation and evidence |
| --- | --- |
| Upload and native/OCR/audio conversion | `app/Services/Wiki/Conversion`, `SourceUploadService`, conversion jobs and scheduled recovery; [conversion contract](wiki-conversion.md) |
| Queue, claims, batches and managed teams | `internal/wiki`, `internal/orchestrator/managed_run.go`; [execution validation](../apps/execution-plane/docs/wiki-validation.md) |
| RAW withdrawal, artifact CAS and reference recovery | `SourceLifecycleService`, `ArtifactService`, catalog services and FFS managed API; real database lock-wait and crash tests |
| GET/QUERY and access isolation | Catalog actions, actor-bound internal dispatch, Decisions adapter and legacy namespace guards; deterministic GET remains exhaustive |
| Per-invocation usage and terminal recovery | `UsageRecorder`, Go `internal/usage` and `internal/completions`; [durability runbook](execution-usage-recovery.md) |
| Events and webhooks | Durable event/outbox records, bounded SSRF-safe delivery, existing Ed25519 signing keys/JWKS; [public contract](wiki.md) |
| PHP integrator | Typed services/metadata, exact-byte signature verification and transactional receipt/application outbox; SDK `docs/WIKI_VALIDATION.md` |

Control-plane class paths above are relative to `apps/control-plane/app/Services/Wiki`
unless otherwise specified. Go paths are relative to `apps/execution-plane`.
The executable contracts are in `packages/contracts`; synthetic cross-repository
fixtures include normal and recovered terminal metadata and Ed25519 vectors.

## Local validation results

- Control-plane mapped wiki/usage tests: **374 passed, 1,612 assertions** on
  PostgreSQL 18. Changed executable lines in its domain/action scope:
  **1,183/1,287 (91.92%)**; every owned production file meets 80%, every new action
  meets 95%. Whole-project Pint passes.
- Conversion suite: **128 passed, 523 assertions**, included in the broader wiki
  test selection above. Conversion-owned executable-line coverage is
  **1,156/1,270 (91.024%)**; actions, jobs, claims and commands are 100%.
- Managed execution-plane ownership: **87.0% changed-block statement coverage**,
  **82.1% instrumented changed-line coverage**; real PostgreSQL and race tests,
  vet and golangci-lint pass. The recovery runbook records its separate scope.
- Durable turn/accounting ownership: **1,152/1,422 changed instrumented lines
  (81.01%)**, **86.64% changed-block statements**. Full real-PostgreSQL Go race
  suite passes with serial package execution; the normal no-database race suite
  also passes with parallel packages. Separate-node recovery tests retain real
  concurrency and were independently repeated ten times.
- FFS: full serial Go suite **90.5% total statement coverage**, managed PostgreSQL
  race suite **90.9%**, plus **123 Python checks**; native API/migrate/converter
  builds and vet pass. FFS includes the independently reproduced lock-wait fixes.
- PHP SDK: **2,136 tests, 8,813 assertions**, 25 optional MySQL skips on PHP 8.4
  with PostgreSQL 18 and an isolated Illuminate 12 harness. Executable delta
  coverage is **576/577 (99.83%)**; only a MySQL-specific branch is unexecuted. Actual HTTP and Go
  journal fixtures validate against shared schemas and hydrate typed DTOs.
- Runtime/configuration validation: **237 Python checks**, modified-workflow
  actionlint, JSON parsing and whitespace checks pass. Configuration, Markdown
  and generated fixtures have no executable-line coverage denominator.

The full Laravel run before the final additive conversion-diagnostics fields,
with PostgreSQL 18 and an isolated Redis 8 server, completed
with **2,676 passed, 13 skipped and 76 failures** (9,441 assertions). The failures
are in unchanged image-provider, image-webhook and DNS-dependent tests; none is
in the mapped wiki/completion/auth/workspace-file delta. A representative run on
the preserved, byte-identical baseline reproduced **18 failures and 66 passes**
in the original image-webhook/DNS test files. This is an explicit non-green full
suite result, not a claim that every one of the 76 failures was independently
reproduced on the baseline. The final 374-test mapped run includes the subsequent
diagnostics change. No unrelated tests were weakened or changed.

Coverage scopes are reported separately rather than averaged into a misleading
whole-platform percentage. Database concurrency tests use real independent
connections/processes; provider calls use synthetic responses.

## Cross-runtime test

[`scripts/wiki-integration/run.sh`](../scripts/wiki-integration/run.sh) starts real
FFS and Laravel HTTP servers against separate PostgreSQL databases, then drives
them through the Go managed runtime. It covers two asynchronous native uploads,
inbox classification/reclassification, foreground child delegation, artifact
create/update CAS and reference projection, claim-bound retrieval, immediate
withdrawal, sync/outbox, source deletion, mono-source artifact deletion and a
multi-source rewrite preserving the remaining source.

The checked scenario produces 24 scripted provider HTTP invocations, matched by
24 durable ledger records, and five durable events. It uses the Go race detector.
Provider responses are local HTTP fixtures; original storage is explicitly
substituted with Laravel's local testing disk. This proves cross-runtime wire and
state-machine compatibility, not a live S3 or paid-provider integration.

## Independent failure review

The final implementation includes regression coverage for confirmed failures
found during independent review:

- FFS destination-parent, table and lease-row waits passing a grant's expiry.
- Application claim renewal/admission/completion waiting past lease expiry.
- A known terminal outside the bounded recovery batch being replaced by an
  inferred failure, and persisted terminal data diverging from emitted totals.
- Source withdrawal during original-object acquisition and between streamed
  chunks; late conversion cannot restore RAW visibility.
- Retryable pre-provider failures closing the usage scope, duplicate deliveries
  bypassing backoff/exhaustion, and never-submitted intents stranded on withdrawal.
- Recovery gaps between external FFS/S3 effects and catalog/lifecycle projections.
- Public idempotency-key boundaries, historical completion hydration, and actual
  chat-enriched terminal snapshots differing from the shared schema.

No semantic old-context barrier was added: an agent may still create an artifact
from information it read earlier. Current RAW reads/references remain gated,
CAS and expiry fencing remain mandatory, and staging is immediately effective.

## Compatibility and rollout

Legacy completion and ATP USD-cost fields can now be null when the provider cost
is unknown. Consumers with float-only assumptions must update before activation.
Historical completions without a ledger scope retain their original numeric
cost and omit the new usage projection. Functional status and current usage cost
are independent; late evidence never changes an immutable terminal event.

Apply Laravel migrations and the FFS managed migration together with the reviewed
runtime versions. Review the minimum existing-role DML permissions and per-node
persistent observation volume requirements in the durability runbook. Neither
this code change nor its tests provision real credentials or execute a deployment.

Existing legacy Markdown is not automatically adopted as an uploaded source.
Inventory/import or quarantine is an explicit rollout operation. Rollback must
not remove managed RAW/tombstone access restrictions.

## Verification limits

Local validation uses Go 1.26.9, PHP 8.4.24 and PostgreSQL 18.3. Docker is unavailable
in the implementation environment, so image builds, full Compose/SeaweedFS feature
runs and the complete PHP version matrix are left to repository CI. Execution-plane
and edge module/image pins now use the Go 1.26.9 security release, with the official
multi-platform Docker image digest verified against the registry. The edge
provenance gate enforces the same minimum patch level. The separately linked edge
`golang.org/x/net` dependency is upgraded from `v0.59.0` to the security-fixed
`v0.60.0`, without other dependency upgrades. Final source vulnerability scans
find no reachable vulnerabilities; the unused OpenPGP module advisory and scan
limitations are documented in the execution-plane validation report. Local
binary builds do not replace the image build and runtime checks required in CI.

No paid provider request, credential creation, merge or deployment was performed.
Account access to the exact Decisions API/model, QUERY recall calibration,
authenticated Mistral/ElevenLabs callbacks and account limits/tariffs, large-file
proxy behavior and real S3 service verification remain explicit release gates.
Unknown costs remain pending, never fabricated as zero. Fixtures and coverage are
not evidence that those deployment/provider gates have passed.
