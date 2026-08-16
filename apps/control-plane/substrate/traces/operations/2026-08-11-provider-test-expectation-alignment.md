---
status: completed
created_at: 2026-08-11
files_edited:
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
