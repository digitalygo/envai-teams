---
status: completed
created_at: 2026-08-11
files_edited:
  - apps/control-plane/tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php
  - docs/openapi.yaml
  - packages/contracts/README.md
rationale:
  - Document every current Laravel image and support route in the shared OpenAPI source.
  - Derive request, response, lifecycle, environment, signature, and error contracts from implemented behavior.
  - Set the local OpenAPI server to the control-plane port requested by the client.
  - Add endpoint-level webhook regression evidence for documented authentication and duplicate branches.
supporting_docs:
  - ../../directives/images/DRC-canonical-image-generation-contract.md
  - ../../directives/images/DRC-async-image-generation-lifecycle.md
  - ../../directives/providers/DRC-ai-provider-driver-architecture.md
  - ../../../../../docs/openapi.yaml
  - ../../../../../packages/contracts/README.md
  - ../../../../../.github/CONTRIBUTING.md
---

# Complete image OpenAPI contract

## Summary of changes

Expanded `docs/openapi.yaml` from the M2 Workspace and Chat surface to the
complete control-plane HTTP surface currently registered by Laravel. The
specification now contains 15 operations: the health probe, seven Workspace
and Chat operations, and seven image or support operations.

The OpenAPI server URL is now `http://localhost:8111/api/v1`. The shared
contracts README lists the same operation inventory and describes the distinct
access boundaries for local image routes, the test receipt route, signed
artifacts, and provider webhooks.

## Technical reasoning

The image contract follows the current Actions, Form Requests, Resources,
middleware, provider drivers, and feature tests. Where older directives
describe a smaller day-one field set, the specification records the validated
behavior that clients can call today.

The documented image and support operations are:

- `POST /tests/images/generate`
- `POST /images/generations`
- `GET /images/generations/{record}`
- `POST /images/uploads`
- `GET /images/models`
- `GET /artifacts/download`
- `POST /webhooks/providers/{provider}`

No authentication scheme was invented. Generation, status, upload, and
image-model routes remain hidden outside `local` and `testing`. The legacy test
receipt route authorizes only those environments and is throttled to 10
requests per minute. Artifact delivery requires a relative signed URL.
Provider webhook ingress keeps provider-specific signature verification and
returns explicit provider errors for unsupported providers.

The canonical generation schema documents the implemented 50 MiB aggregate
budget for upload references. Every `upload_id` occurrence across singular and
plural image fields contributes to the budget, and an over-budget request
returns 422 before persistence or provider dispatch.

The webhook feature suite gained direct coverage for missing Replicate
signature headers, providers without webhook support, unknown providers, and
duplicate acknowledgement with `IgnoredDuplicate` persistence. No production
behavior changed.

## Impact assessment

- OpenAPI clients can discover the full current image-generation lifecycle and
  support endpoints.
- Multipart upload, async acceptance, lifecycle status, result files, pricing,
  model catalog, binary artifact, and webhook response shapes are now explicit.
- Security boundaries are represented as implemented without adding bearer,
  session, JWT, or API-key schemes to image routes.
- Streaming routes remain outside this specification because their Go handlers
  are still stubs.
- The existing nine unrelated image-provider suite failures remain outside
  this documentation and test delta.

## Validation steps

- Parsed the specification as OpenAPI 3.1 with the exact server URL.
- Verified 15 unique operations across 12 paths.
- Resolved all 112 internal references.
- Matched all 15 operations against Laravel `route:list` output.
- Ran 12 mapped image and provider test files: 382 tests passed with 1,243 assertions.
- Ran the webhook endpoint file independently: 8 tests passed with 26 assertions.
- Ran Laravel Pint in check mode across 276 files.
- Ran Markdown lint on `packages/contracts/README.md` with zero findings.
- Ran `git diff --check` successfully.
- Incremental quality review passed for patch SHA-256 `19f031e7a1d0305acf0d7d43ab65b5ff0e8fa56664f973259b69b6a18995ef01`.
- Cumulative security review passed for diff SHA-256 `27f41e0135a8901f78d4e33c6273c44f300fabca5151c7574a5471bb0a5efe88`.
