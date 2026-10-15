# Wiki V1 verification and review guide

**Status:** Current engineering verification record and review map for Wiki V1 and ATP contract v3. Test counts and coverage figures in this document record verified local and CI runs rather than live paid-provider or production S3 readiness. See the [documentation index](index.md), [workspace knowledge](guides/workspace-knowledge.md), [testing](contributing/testing.md), [Wiki V1 integration](wiki.md), and [wiki document conversion](wiki-conversion.md).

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
- FFS: full serial Go suite **90.6% total statement coverage**, managed PostgreSQL
  race suite **90.9%**, plus **123 Python checks**; native API/migrate/converter
  builds and vet pass. FFS includes the independently reproduced lock-wait fixes.
- PHP SDK: **2,139 tests, 8,821 assertions**, 25 optional MySQL skips on PHP 8.4
  with PostgreSQL 18 and an isolated Illuminate 12 harness. Executable delta
  coverage is **578/579 (99.83%)**; only a MySQL-specific branch is unexecuted. Actual HTTP and Go
  journal fixtures validate against shared schemas and hydrate typed DTOs.
- Runtime/configuration validation: **241 Python checks**, modified-workflow
  actionlint, JSON parsing and whitespace checks pass. Configuration, Markdown
  and generated fixtures have no executable-line coverage denominator.

The final full Laravel suite with PostgreSQL 18 and an isolated Redis 8 server
is green: **2,810 passed, 13 existing skips, zero failures** (12,755 assertions).
All 76 previously observed image/DNS failures were resolved. The adjacent image
security fixes have **48/48 changed executable lines covered (100%)**, with a
202-test/582-assertion focused run and an independent 138-test/430-assertion review.
The fixes pin validated outbound connections, canonicalize IP-address checks,
reject special-use address ranges consistently and isolate test DNS. Production
SSRF guards remain enabled; no additional tests were skipped or weakened.

A subsequent PHP CI run exposed unmatched webhook requests escaping partial
provider-only HTTP fakes and repeatedly waiting on real network timeouts. Exact
webhook mocks and a fail-fast HTTP isolation guard now block and report stray
requests, even when application code catches their exceptions. Successful
fixtures assert persisted delivery, HTTP 204 and the POST target. The final full
suite above runs with this guard; independent focused review passed 500 tests /
2,364 assertions plus 20 polling/recovery tests / 73 assertions. The test helper
has 13/13 executable lines covered, including teardown and fresh-test isolation.
These ten test-only file changes do not modify production behavior or extend
the CI timeout.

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

## Confirmed pre-existing defects fixed in this PR

The approved follow-up scope includes the defects discovered by the full gates:

- Some image tests also omitted webhook stubs in partial HTTP fakes, allowing
  unintended real requests and a CI timeout. Exact fixtures plus a fail-fast
  stray-request guard make this test transport fully isolated and deterministic.
- Existing image tests used live DNS despite mocked HTTP, and native DNS errors
  could escape as exceptions. An injectable resolver keeps tests deterministic
  while production still validates every returned A/AAAA address and fails closed.
- The image prober had a DNS-rebinding window; alternate IPv6 spellings and
  differing special-use range policies bypassed older checks. Validated-address
  pinning, packed-address checks and one shared policy close those gaps.
- The client-tool timeout race test could expire before its expected request
  event under scheduler load. Controlled time and synchronized contenders now
  verify both possible outcomes; 30,000 race iterations passed alongside the
  full suite, and the independent real-timer timeout test remains unchanged.
- Go 1.26.9 replaces vulnerable build pins. The separately linked edge HTTP/2
  dependency is minimally upgraded to x/net v0.60.0 with strengthened rollback
  guards. Upstream security regressions and final source vulnerability scans pass.
- The PHP SDK retry-policy test replaces a scheduler-time threshold with exact
  injected sleep/transport-order assertions. Both modes passed repeated coverage
  runs and mutation checks; production retains the same default sleeping behavior.

These fixes are separate commits on the same review branch. See the FFS companion
PR for the independently corrected archive-test concurrency fixtures and its
final CI evidence. No unrelated feature or deployment was added.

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

## Negotiated contract 3 migration

The migration is an explicit, breaking contract upgrade. Canonical ATP routes use `/api/v1/atp/v3` and the exact selector/acknowledgment `X-Envai-Contract-Version: 3`. Legacy events use the original immutable numeric schema and finite atomic replay; unrepresentable REST pages or event tails fail wholly with426. New wiki routes require3 before effects. Internal dispatch, provider callbacks and public JWKS retain their independent signature contracts.

Execution-plane delta gates passed on PostgreSQL18 and without PostgreSQL: all30 packages under race, vet and lint. Version migration coverage is231/242 changed-block statements (95.5%) and249/267 executable changed lines (93.3%). Isolated cost-presence coverage is100%; it distinguishes genuine reported zero from missing amounts and preserves own-agent/tool attribution. Accepted version, terminal version, legacy provenance and immutable bytes are exercised across spool/journal/recovery. See execution-plane reports for exact commands.

REST negotiation passed the final full suite: 2,839 tests, 13 pre-existing skips, 13,013 assertions in174.17 seconds. All25 executable changed lines across the version helper, middleware and completion resource are covered (100%). Additional tests cover partial USD and foreign-currency rejection, invalid nested costs and scalar preservation. Root static suite246 tests passed. Independent migration review passed six critical Go packages under PostgreSQL race,71 control-plane contract/wiki tests with435 assertions, five static contract tests and extra legacy terminal-spool recovery probes; no blocking backend issue remained. Exact-head CI is recorded in the PR before readiness.

SDK rollout: PHP, Go, Python and TypeScript default to contract3, never silently downgrade, and reject an old or mismatched backend before new work where preflight can determine compatibility. The versioned mutation namespace protects the old-server race even after a successful preflight elsewhere. Install SDK releases before backend rollout and handle explicit compatibility errors until the backend/edge supports3. No deployment or live paid-provider smoke was performed.

The final cross-runtime regression ran actual FFS, Laravel HTTP and Go against two disposable PostgreSQL databases. Native conversion, inbox, reclassification, CAS/reference withdrawal and sync/outbox passed with24 scripted provider HTTP requests,24 ledger entries and five durable events. Provider calls and original-storage fixtures remained synthetic.

## Confirmed review remediation, 2026-10-14

This revision addresses the confirmed review findings without integrating PR 46 or changing the public contract:

- Artifact create/update rejects a missing, null or non-string `content` before filesystem access, mutation intent registration or lease changes. Explicit empty strings remain valid; deletion, actor authorization, CAS and receipt replay retain their existing behavior. Regression cases fail against the preceding implementation. The real FFS/Laravel/Go test also checks unchanged document bytes, revision, inventory, lease fence and absence of mutation intents for all 12 invalid-input cases.
- All five debug UI ATP requests use the v3 namespace and selector, the Node proxy forwards the selector, and successful JSON/SSE responses require acknowledgment `3`. Unknown costs remain unknown while numeric zero renders as zero. A real inline UI to Node proxy to Go HTTP test covers live/replayed events, the legacy gate, unknown/zero costs and cancellation under the race detector. A dedicated CI job runs the complete Node suite and repeats the real HTTP test five times.
- All 12 Wiki Actions expose a non-HTTP `handle` entry point. The 11 added boundaries receive Collections and explicit context, with validation/authorization and HTTP serialization retained in `asController`. Direct-run regressions cover every changed Action, including streamed source lifecycle rechecks.
- Binary conversion datasets retain their original bytes and assertions, with ASCII labels that produce valid UTF-8 JUnit XML. OpenAPI title punctuation and the Wiki heading are editorial changes only.

Verification on Go 1.26.9, PHP 8.4.24, PostgreSQL 18.3 and Redis 8.0.2:

- Complete Laravel suite: 2,863 passed, 13,114 assertions, one existing Docker-only skip. Full JUnit XML parses successfully. Full Pint and PHP syntax checks pass.
- Laravel changed executable lines: 30/30 covered. Eleven Wiki Actions have 100% coverage; DownloadSourceWikiAction has 35/36 statements covered (97.22%).
- Complete execution-plane race suite passes against a freshly migrated PostgreSQL database with package serialization. Vet, build and golangci-lint pass. The content guard has 3/3 changed statements and 4/4 instrumented changed lines covered.
- Debug UI: all 40 new regression cases pass; 37 fail against the preceding implementation. The complete local Node suite has 148 passes, two unchanged host network-interface enumeration failures (`uv_interface_addresses`/EPERM), and no skips. These host failures are not reported as a complete local UI pass. The real proxy/gateway integration passes all 15 scenarios across five race-enabled repetitions.
- Remediation-only UI coverage, measured against the verified PR-head snapshot: inline production 32/32, proxy 1/1 and response mock 4/4 changed executable lines covered. No changed executable lines are unmapped.
- The real FFS/Laravel/Go lifecycle passes with the new invalid-content checks, two native uploads, inbox/reclassification, artifact CAS/reference, staging and sync/outbox: 24 local scripted provider requests matched 24 durable invocation records, and five durable events.
- All 247 Python contract/configuration checks and workflow actionlint pass. The source OpenAPI copies remain identical. No SDK publication is required by these changes.

The local full-suite runtime is PHP 8.4.24; PHP 8.5 remains a separate repository CI check. Synthetic provider replies and local original-file storage in the cross-runtime harness do not establish paid-provider or real-S3 behavior. Live-provider testing requires separately supplied model selection, budget and secure credentials. No merge or deployment is part of this revision.
