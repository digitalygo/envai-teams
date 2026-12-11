---
status: completed
created_at: 2026-08-11
updated_at: 2026-11-09
files_edited:
  - apps/control-plane/tests/Feature/Http/Actions/v1/Image/ProvidersAndFallbackTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Image/BytePlusGenerateActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php
  - apps/control-plane/tests/Unit/Jobs/AI/SubmitSynchronousImageGenerationTest.php
  - apps/control-plane/tests/Unit/Services/AI/BytePlus/BytePlusProviderDriverTest.php
  - apps/control-plane/tests/Unit/Services/AI/Fal/FalModelDriversTest.php
  - apps/control-plane/tests/Unit/Services/AI/ProviderRegistryTest.php
rationale:
  - Replace invalid image fixtures with valid binary images.
  - Align provider expectations with approved current behavior.
  - Restore registry fake compatibility with the current model-driver constructor.
  - Return the complete Laravel suite to zero failures without changing runtime logic.
supporting_docs:
  - ../../directives/images/DRC-generation-scoped-media-retention.md
  - ../../directives/images/DRC-canonical-image-generation-contract.md
  - ../../directives/images/DRC-async-image-generation-lifecycle.md
  - ../../directives/providers/DRC-ai-provider-driver-architecture.md
  - ../../../../../.github/CONTRIBUTING.md
---

# Provider test expectation alignment

## Summary of changes

Corrected the nine previously reported Laravel failures by updating test
fixtures and expectations to the approved current provider behavior. No
production class, configuration, route, migration, dependency, or API contract
changed.

## Technical reasoning

The Vertex upload tests previously stored plain text while declaring the files
as PNG images. The synchronous job correctly rejected those bytes during MIME
validation. The tests now use the shared valid one-pixel PNG fixture while
retaining assertions for successful completion, exact upstream Base64, one
HTTP request, and absence of the persisted upload id in the provider payload.

BytePlus defaults `watermark` to `false`, and Seedream 5.0 Lite defaults its
output format to JPEG. The tests now assert those values and use real generated
JPEG bytes for `b64_json` normalization instead of plain text labeled as an
image.

Fal Nano Banana 2 pricing expectations now match the current pricing table:
82,000 micros for 1K, 162,000 micros for 4K, and 246,000 micros for three 1K
images. Nano Banana 2 Edit and all other provider prices remain unchanged.

The ProviderRegistry fake now forwards `CanonicalResolutionTier` as the fifth
dependency required by `AbstractModelDriver`. Registry assertions and runtime
dependency injection remain unchanged.

## Impact assessment

- The nine failing tests now pass without weakening their behavioral checks.
- Image fixtures exercise real MIME-valid data.
- Provider pricing and default-setting tests describe current production
  behavior.
- Runtime attack surface and public behavior are unchanged.
- One pre-existing risky test remains outside the six changed files, but it
  does not fail the suite.

## Validation steps

- Ran the six changed test files: 183 tests passed with 581 assertions.
- Ran the complete Laravel suite: 1,263 tests passed with 3,802 assertions,
  zero failures, and one pre-existing risky test.
- Ran the complete Laravel suite with code coverage enabled: total application
  line coverage is 77.6 percent.
- Ran Laravel Pint in check mode across 276 files.
- Ran `git diff --check` successfully.
- Incremental quality review passed for patch SHA-256
  `4c7f93f42754606917a613416ad6ab6cd7b298301619087404d2c4a86bc95b01`.
- Direct cumulative security review passed for diff SHA-256
  `f311b8a8a476c6f74c3d190088d1bf8051dec17aef166b3839e08415a83e0daa`.

## Follow-up 2026-11-09: deterministic generation fixture deadlines

### Change and rationale

Control plane CI run `42266471691` failed in `ProvidersAndFallbackTest.php`
while inserting a routing-history fixture. The database correctly requires
`expires_at = created_at + interval '2 hours'`. The shared test helper already
sets both timestamps from one anchor, but 56 helper-created fixtures then
overrode expiry using a later `now()`. Crossing a wall-clock second between
those reads made the fixture invalid.

Removed only those 56 redundant assignments. The five deadline assignments
on manually created records remain unchanged: their missing creation time is
derived from the supplied deadline by the existing test hook. All existing
tests and assertions remain intact. Two deterministic regression cases advance
the local test clock by one and two seconds before saving, verify the original
persisted creation time and deadline, assert the exact 7200-second interval,
and restore the clock in `finally`.

### Verification of the follow-up

- The leader independently ran root Make tests against an isolated PostgreSQL
  `testing` database: 125 provider, retention-schema and media-clock tests,
  541 assertions, all passing without warnings.
- The entire provider file passed three additional sequential runs, each with
  91 tests and 327 assertions. The new cases use no sleeps or global clock
  freezing, and no test was skipped, deleted or weakened.
- Explicit Pint on the changed file and `git diff --check` pass.
- Quality judgment `quality-gate-a` returned `PASS` for the one-file package
  manifest `3e8f1850ad51123316143b5ffb8182230569e89d30be78615bb0055f57c653f1`.
- Application delta coverage is N/A: no production executable line changed.
  Execution of the new test bodies is established by the test runs, not
  represented as a production line-coverage percentage.

### Impact and publication boundary

No application, migration, retention rule, shared helper, dependency or CI
configuration changed. The immutable database constraint remains enforced.
A new automatic security review and runtime rebuild are not applicable to
this test-only correction. The inspected disposable PHP/PostgreSQL harness
was reused and then its container, network, volume, generated credentials
and derived image were removed. Existing services and unrelated local edits
remain untouched. Logs and the reviewed-file manifest are private artifacts
under `/tmp/envai-provider-fixture-clock-20261109/`.

The user authorized committing and pushing this fix to the existing topic
branch and checking all remote CI runs. Those publication results are verified
in the subsequent commit workflow; no remote success is asserted here before
that workflow completes.
