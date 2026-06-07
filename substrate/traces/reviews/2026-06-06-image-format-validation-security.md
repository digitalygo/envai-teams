---
status: completed
created_at: 2026-06-06
updated_at: 2026-06-06
reviewer: security-review-specialist
target: Image input format validation and normalization path
scope: Focused review of current session changes in GenerateRequest, image model-driver format handling, ImageFormatConverter, ImageInputNormalizer, ImageRouter, and directly relevant provider paths that consume normalized input images.
supporting_docs:
  - git status --short and focused git diff for requested files
  - substrate/directives/images/DRC-canonical-image-generation-contract.md
  - substrate/directives/providers/DRC-ai-provider-driver-architecture.md
  - substrate/directives/providers/DRC-provider-onboarding-parity-and-asset-normalization.md
  - substrate/expectations/images/EXP-supported-file-formats-are-handled-automatically.md
  - substrate/traces/reviews/2026-05-30-image-generation-foundation-security.md
topic: security review for image format handling and validation changes
---

## Summary

Two low risks remain. Vertex image inputs can bypass actual binary format validation by trusting `mime_type` metadata. URL-preserving providers validate one Envai fetch but still pass the original client URL upstream, so provider-fetched bytes can differ from validated bytes.

## Scope and methodology

Reviewed git status, focused diff, requested files, directly relevant request/action/DTO/Vertex/provider-normalizer neighbors, current directives, expectation, and existing review threads. Source review only. No Docker, Sail, scanner, network validation, provider calls, queue workers, migrations, or active endpoint tests run.

## Findings by severity

### Low

#### 🟡 risk: Vertex trusts client-controlled image MIME metadata

- **Location** — `app/Http/Requests/v1/Image/GenerateRequest.php:42`; `app/Http/Requests/v1/Image/GenerateRequest.php:211-228`; `app/Actions/v1/Image/Generate.php:267-283`; `app/Services/AI/Base/AbstractImageModelDriver.php:50-57`; `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:217-232`
- **Evidence** — Request validation allowlists `input_images.*.mime_type` and checks base64 syntax, but does not detect actual bytes. `Generate` copies client `mime_type` into `InputImageData`, including for `upload_id` when supplied. `AbstractImageModelDriver::validateInputImageFormats()` checks only `$image->mimeType`. Vertex then builds `inlineData.mimeType` from `$img->mimeType ?? 'image/png'` and forwards raw base64 payload bytes. Vertex does not call `ImageInputNormalizer::validateBase64ImageContent()`, `toDataUriArray()`, or `toUriArray()` before transport.
- **Impact** — For Vertex-backed `google/nano-banana-2` and `google/nano-banana-pro`, a client can submit GIF or other unsupported bytes as base64, or submit a GIF `upload_id` while overriding `mime_type` to `image/png`. Envai accepts the metadata and can send unsupported bytes upstream under a supported MIME type, bypassing the product-supported format boundary before transport. Current image routes are `env.local_testing` gated, reducing current exposure.
- **False-positive notes** — OpenAI, BytePlus, Fal edit, and several BFL/Replicate paths call `ImageInputNormalizer`, which detects actual MIME for base64/data URI inputs. This finding targets Vertex's separate inline payload builder.
- **Remediation** — Do not trust request `mime_type` as proof. Decode and detect actual MIME for every base64/data-URI/upload-backed input before any model driver builds provider payloads. Make Vertex consume the same normalizer or move binary validation into the shared base validation. Do not let client metadata override stored upload MIME without byte verification. Add Vertex tests for GIF-as-PNG base64 and GIF `upload_id` with overridden `mime_type`; expect 422 before provider dispatch.

#### 🟡 risk: URL image validation is not authoritative when raw URLs are forwarded

- **Location** — `app/Services/AI/Helpers/ImageInputNormalizer.php:63-66`; `app/Services/AI/Helpers/ImageInputNormalizer.php:227-307`; `app/Services/AI/Helpers/ImageInputNormalizer.php:310-319`; `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:260-285`; `app/Services/AI/BlackForestLabs/Images/Flux2Max.php:102-109`
- **Evidence** — `toUriArray()` calls `validateUrlImageContent()` for URL inputs, but returns the original client URL unchanged. `fetchAndValidateUrlImage()` validates only Envai's own fetch result. Replicate and BFL URL-mode payload builders then pass the returned URI to upstream providers, so those providers perform their own later fetch.
- **Impact** — An attacker-controlled URL can return a valid PNG/WebP/JPEG to Envai, then return different bytes, an unsupported format, oversized content, or a DNS-rebound target to the provider based on source IP, user agent, time, or DNS changes. Envai's binary-format validation is therefore not a guarantee for URL-preserving providers. Risk is mostly provider-side SSRF/parser exposure and product contract bypass; current image routes remain local/testing gated.
- **False-positive notes** — Envai's own URL fetch path now has private-host checks, DNS pinning, redirects disabled, content-type checks, byte-size checks, and binary MIME sniffing. The gap is the post-validation handoff of the original URL to a different fetcher.
- **Remediation** — For providers where Envai must enforce supported input formats, send the fetched validated bytes as a data URI or provider file upload instead of forwarding the original URL. If a provider must receive a raw URL, document that Envai cannot prove provider-fetched bytes match validation, and restrict that path to models where provider-side URL fetching is acceptable. Add tests that assert URL-mode providers do not receive the original URL when format enforcement is required.

## Remediation timeline

1. Fix Vertex actual-byte validation before enabling Vertex image inputs outside local/testing routes.
2. Decide whether raw URL forwarding can remain for providers with provider-native URL support; if not, convert URL inputs to Envai-controlled bytes before transport.

## Validation notes

Retest Vertex with base64 GIF disguised as `image/png`, data URI GIF disguised as PNG, and GIF `upload_id` with overridden `mime_type`; expect 422 before queued provider dispatch. Retest BFL/Replicate URL inputs with a mocked URL that serves different bytes on second fetch; expect provider payload to use validated bytes/data URI or request rejection, not original URL forwarding. No Docker, Sail, scanner, network validation, provider calls, queue workers, migrations, or active endpoint tests run.

## Update: 2026-06-06 by security-review-specialist

### Prior finding status

- Vertex trusts client-controlled image MIME metadata (low): resolved — `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php:220-232` now strips any data URI prefix, calls `ImageInputNormalizer::validateBase64ImageContent()`, and writes returned actual MIME into `inlineData.mimeType`. `app/Services/AI/Helpers/ImageInputNormalizer.php:33-53` strictly decodes base64, detects MIME from bytes, and allowlists only `image/png`, `image/jpeg`, and `image/webp`. Tests cover GIF-as-PNG base64, mismatched declared MIME, upload-backed GIF, and prefixed data URI GIF at `tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php:973-1089`.
- URL image validation is not authoritative when raw URLs are forwarded (low): unresolved — `app/Services/AI/Helpers/ImageInputNormalizer.php:60-67` validates URL bytes but returns original client URL unchanged; `app/Services/AI/Helpers/ImageInputNormalizer.php:227-319` validates only Envai's fetch result. URL-preserving providers still pass that original URL upstream, including Replicate at `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:260-285` and BFL Flux 2 Max at `app/Services/AI/BlackForestLabs/Images/Flux2Max.php:102-109`.

### New findings

None.

### New validation notes

Source review only. No Docker, Sail, scanner, network validation, provider calls, queue workers, migrations, or active endpoint tests run.

## Update: 2026-06-06 by security-review-specialist

### Prior finding status

- URL image validation is not authoritative when raw URLs are forwarded (low): resolved — active Replicate and BFL input-image payload paths now send Envai-fetched bytes as data URIs instead of original client URLs. `app/Services/AI/Helpers/ImageInputNormalizer.php:139-144` routes URL inputs through `fetchUrlAsDataUri()`, and `app/Services/AI/Helpers/ImageInputNormalizer.php:368-372` encodes validated response bytes into `data:{mime};base64,...`. Replicate now calls `firstDataUri()` and `toDataUriArray()` at `app/Services/AI/Replicate/Images/AbstractReplicateImageModelDriver.php:260-285`. BFL Flux 2 models now call `toDataUriArray()` before filling `input_image*`, for example `app/Services/AI/BlackForestLabs/Images/Flux2Max.php:102-109`; tool drivers now call `firstDataUri()` for source/mask/person/garment fields, for example `app/Services/AI/BlackForestLabs/Images/FluxOutpaintingV1.php:101`, `app/Services/AI/BlackForestLabs/Images/FluxEraseV1.php:98-99`, and `app/Services/AI/BlackForestLabs/Images/FluxVtoV1.php:96-97`. Focused grep found no app provider still calling `toUriArray()`, `firstUri()`, or `normalizeForProvider()`.

### New findings

None.

### New validation notes

Reviewed latest focused diff, requested provider files, helper code, tests, and direct call sites. `toUriArray()` remains a raw-URL-preserving helper at `app/Services/AI/Helpers/ImageInputNormalizer.php:60-67`, but reviewed app provider paths no longer use it for payload dispatch. Tests assert data URI payloads for Replicate at `tests/Unit/Services/AI/Replicate/ReplicateModelDriversTest.php:562-582` and BFL at `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:424-452` and `tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php:455-499`. No Docker, Sail, scanner, provider calls, queue workers, migrations, or active endpoint tests run. Network access was limited to markdownlint configuration sync, not application/provider validation.
