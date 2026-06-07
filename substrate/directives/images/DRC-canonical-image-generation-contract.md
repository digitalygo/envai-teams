---
type: api
priority: high
area: images
---

# Canonical image-generation request contract

## Purpose & Context

Envai needs one stable public contract for image generation regardless of the upstream provider or model driver selected behind the gateway. This directive defines the concrete day-one canonical request shape for image-generation endpoints and depends on `substrate/directives/providers/DRC-ai-provider-driver-architecture.md` for the underlying provider-registration, driver, mapping, and response-normalization architecture.

The current bootstrap code in `app/Http/Requests/v1/Tests/Images/GenerateImageRequest.php` and `app/Actions/v1/Tests/Images/GenerateImageAction.php` still uses `model_code` and `files`. That is temporary bootstrap naming only. Any real provider-backed image endpoint must expose the canonical field set defined here: `model`, `prompt`, `webhook_url`, `input_images`, `resolution`, `dimensions`, `aspect_ratio`, `format`, `quality`, `model_settings`, and `providers`. `model`, `prompt`, and `webhook_url` are required.

This directive exists to prevent provider-specific request fields from leaking into the public API and to fix one canonical meaning for the fields that all drivers must normalize.

## Actors and Roles

- **API client**: sends only the canonical top-level fields defined in this directive. The client must not send provider-native field names.
- **Form Request and Action layer**: validates canonical syntax, rejects unknown top-level fields, builds the canonical image request DTO, and delegates execution.
- **Provider registry**: owns globally unique concrete model codes and resolves each to a provider-driver class and model-driver class pair.
- **Image router**: resolves the canonical `model` key to a set of candidate concrete models, narrows them to the optional `providers` subset, scores eligible candidates, and returns a routing decision with an ordered fallback chain.
- **Provider dispatcher**: executes the concrete routing decision by instantiating the chosen provider-driver and model-driver pair and dispatching the upstream call.
- **Image provider and model drivers**: provider drivers own transport; model drivers map canonical request fields into provider payloads and normalize provider responses back into the canonical response DTO.
- **API resource layer**: serializes only canonical output fields and never exposes raw provider payloads.

## Implementation Requirements

### Base request shape

Every image-generation endpoint must expose exactly these canonical top-level request fields:

1. `model`
2. `prompt`
3. `webhook_url`
4. `input_images`
5. `resolution`
6. `dimensions`
7. `aspect_ratio`
8. `format`
9. `quality`
10. `model_settings`
11. `providers`

Rules:

- Only `model`, `prompt`, and `webhook_url` are required.
- `input_images`, `resolution`, `dimensions`, `aspect_ratio`, `format`, `quality`, `model_settings`, and `providers` are optional.
- Unknown top-level request fields must be rejected with a 422 validation error.
- Provider-specific field names such as `model_code`, `files`, `image`, `size`, `width`, `height`, `output_format`, or similar aliases must not appear in public endpoint contracts.
- Form Requests validate the canonical HTTP shape first; provider support checks happen only after model resolution.
- Model resolution must use the class-based provider registry and image router architecture defined by `DRC-ai-provider-driver-architecture.md`; image model definitions must not be stored in or resolved from a database.

### Canonical field semantics

#### `model`

- Required string.
- Stable client-facing canonical alias in the form `<vendor>/<model>`, for example `google/nano-banana-2` or `flux/flux-kontext`.
- Must resolve through the image router to one or more concrete provider-bound model codes such as `vertex/google/nano-banana-2`.
- Canonical model codes may be shared across multiple providers. Concrete provider-bound model codes in the form `<provider>/<vendor>/<model>` must be globally unique.
- The image router delegates to the provider registry for concrete resolution and to the routing layer for provider selection and fallback.
- Model resolution for `model` is class-backed and must not query a database table.
- Must not be treated as a raw upstream provider model identifier.
- Replaces the bootstrap-only `model_code` field in any non-test image endpoint.

#### `prompt`

- Required non-empty string.
- Must be trimmed before validation failure is evaluated.
- Empty string after trim is invalid.
- General maximum length must be 5000 characters unless a later directive replaces this limit.

#### `webhook_url`

- Required string.
- Client-owned callback target that Envai must persist with the generation request and use for outbound completion webhooks after finalization.
- For the current test phase, this field must be accepted with minimal validation only. Do not require ownership verification, callback challenge flows, request signing agreements, domain allowlists, or advanced URL policy checks.
- `webhook_url` belongs to Envai lifecycle handling and must not be forwarded to upstream AI providers as part of the provider payload.

#### `input_images`

- Optional array of image inputs.
- Omitted `input_images` means the request is valid as text-to-image.
- Present `input_images` means the request is image-guided, edit, variation, or multimodal image generation depending on model capability.
- Each item must normalize internally to one canonical image-source object with:
  - `type`: one of `url`, `base64`, or `upload_id`
  - payload value matching that type
  - `reference`: nullable string used as a caller-provided identifier or prompt reference for that image
  - optional normalized metadata such as `mime_type`
- The canonical source type is separate from the resolved binary image format of the asset behind that source.
- For day one, product-supported input image formats are `png`, `jpeg`, and `webp`.
- `url` values must be publicly reachable by the upstream provider. Private network URLs, localhost URLs, or filesystem-only paths are not valid canonical image inputs.
- `base64` values are allowed canonically, but model drivers and shared helpers must convert them into the provider-accepted transport form before submission.
- `upload_id` values must be Envai-generated identifiers obtained from a prior call to the dedicated image upload endpoint. Each uploaded image is retained for 24 hours; after expiry the `upload_id` becomes invalid and the generation request must be rejected before transport.
- Model drivers may transform canonical image-source objects into provider payload semantics, but the canonical contract must not expose multipart upload files as a first-class `input_images[*].type`.
- Shared media helpers must normalize and convert file payloads whenever the same transformation is reusable across more than one model driver, including mime-aware conversion such as jpeg to webp.
- If a resolved input image uses one product-supported format and the selected model surface requires another product-supported format, the model driver must transcode the asset before transport instead of rejecting the request.
- If the resolved model driver does not support image input, the request must fail before transport.

#### `resolution`

- Optional symbolic resolution tier string.
- Canonical examples are `1k`, `2k`, `4k`, and higher future `Nk` tiers added by later directives or model-driver support.
- Intended as the compact client-facing preset for output size when the client does not want to send explicit pixel dimensions.
- Must use lowercase `k` suffix format.
- Actual supported tokens and their provider-specific dimension mapping must be declared by the resolved model driver and resolved through shared resolution helpers rather than duplicated ad hoc inside many model drivers.

#### `dimensions`

- Optional structured output-size object.
- Shape must be `{ width: int, height: int }`.
- `width` and `height` must be positive integers.
- `dimensions` is the authoritative explicit size object and takes precedence over `resolution` when both are present.

#### Relationship between `resolution` and `dimensions`

- Clients may send only `resolution`, only `dimensions`, both, or neither.
- If only `resolution` is present, the application must resolve it through the resolved model driver into effective dimensions or the nearest provider-native preset family.
- If only `dimensions` is present, the application may derive an internal resolution tier when a matching preset exists, but this reverse lookup is optional and not required by the public contract.
- If both are present, `dimensions` wins and becomes the effective size used for provider dispatch.
- If both are absent, the resolved model driver default size rules apply.
- If both are present and do not describe the same effective size, the request must not fail for that reason alone; `resolution` is ignored in favor of `dimensions`.

#### Resolution fallback policy

- When a model exposes a provider-native preset family for size and canonical `resolution` does not map exactly, the model driver must:
  1. choose the nearest higher supported preset when one exists,
  2. otherwise choose the highest supported preset.
- Example policy:
  - requested `1k`, supported `2k` and `3k` -> use `2k`
  - requested `4k`, supported `1k`, `2k`, and `3k` -> use `3k`
- This fallback applies only to models with deterministic preset-size families. Models without deterministic size-family mapping must still reject explicit canonical `resolution`.

#### `aspect_ratio`

- Optional string.
- Allowed canonical values are ratio strings in `WIDTH:HEIGHT` form such as `1:1`, `1:2`, `2:1`, `3:2`, `4:5`, `16:9`, and the special token `as_input_image`.
- If omitted, the effective canonical aspect ratio defaults to `1:1`.
- If `aspect_ratio` is `as_input_image` and at least one input image exists, the effective canonical aspect ratio becomes the aspect ratio of the first input image.
- If `aspect_ratio` is `as_input_image` and no input image exists or the aspect ratio cannot be derived, fallback to `1:1`.
- If the resolved model exposes a provider-native aspect-ratio preset family and the requested canonical aspect ratio is unavailable, fallback to `1:1`.
- `dimensions` remains authoritative. When `dimensions` is present, `aspect_ratio` becomes advisory only and must not override explicit width and height.

#### `format`

- Optional string enum.
- Allowed canonical values for day one are `png`, `jpeg`, and `webp`.
- If omitted, the resolved model driver default format applies.
- If explicitly provided and inside the product-supported set, the request remains valid even when the resolved model driver does not emit that format natively.
- If the resolved model driver or upstream provider returns a different binary image format than the effective canonical `format`, the model driver must use shared conversion helpers to transcode the payload before populating the canonical response DTO, persisting final artifacts, and serializing the response.
- If a client supplies a `format` value outside the product-supported set, the request must fail with 422 before transport.

#### `quality`

- Optional integer from 1 to 100.
- Represents canonical output quality level, not a provider-native enum.
- If omitted, the resolved model driver default quality applies.
- If explicitly provided but unsupported by the resolved model driver, the request must fail before transport.

#### `model_settings`

- Optional object.
- Dedicated canonical container for model-specific settings that Envai does not define as shared top-level canonical fields.
- The container name is canonical and stable, but the allowed nested keys and value shapes depend on the resolved model driver.
- Nested keys must be validated only after `model` resolution against the resolved model-driver schema.
- `model_settings` must not contain duplicates of the shared top-level canonical fields such as `prompt`, `input_images`, `resolution`, `dimensions`, `aspect_ratio`, `format`, or `quality`.
- Unknown or unsupported nested keys must fail with 422 before provider dispatch.
- If a setting becomes broadly shared across models and providers, it must be promoted out of `model_settings` into a top-level canonical field through a new directive rather than remaining permanently model-specific.

#### `providers`

- Optional array of provider key strings, for example `['fal', 'vertex']`.
- Restricts the image router to the specified subset of providers when selecting a concrete provider for the given canonical `model`.
- Each element must be a valid registered provider key. Unknown or unsupported provider keys must fail with 422 before routing.
- The array must contain distinct values. Duplicate provider keys are invalid.
- If omitted, all compatible providers registered for the canonical model are eligible for routing.
- If present but no eligible candidate remains after provider-subset and capability filtering, the request must fail with 422.
- If only one provider remains after filtering, the router performs direct resolution instead of comparative scoring.
- This field is a routing constraint only. It does not affect the canonical request DTO shape and must not be forwarded to upstream providers.

#### Image upload endpoint

Envai must expose a dedicated image upload endpoint that produces the canonical `upload_id` source type.

- The endpoint accepts a single multipart image file per request.
- On success, it returns an Envai-generated identifier whose value is used as the `upload_id` payload with `type: upload_id` in subsequent image-generation requests.
- Uploaded images are retained for 24 hours from time of upload. After this retention window, the `upload_id` expires and is no longer valid as a canonical image source.
- The endpoint must return 422 for unsupported file types and oversized payloads.
- The upload endpoint is not part of the image-generation request contract itself and must have its own dedicated route, Form Request, and Action.
- Generation requests referencing an `upload_id` must verify the stored upload exists and has not expired before dispatch. Expired or missing uploads return 422.

### Validation and normalization rules

- The public Form Request for real image generation must validate `model`, `prompt`, and `webhook_url` as required and the other eight fields as optional.
- The public Form Request must not validate provider-specific allowlists directly. It validates syntax; the image router validates the routable `model`.
- Each `input_images` item must contain `type`, payload, and optional nullable `reference`.
- `input_images[*].type` must be either `url`, `base64`, or `upload_id`.
- When `input_images[*].type` is `upload_id`, the payload must be a string matching the upload-id format produced by the image upload endpoint.
- If `input_images[*].reference` is present, it must be a string or explicit null.
- `resolution` must match the canonical symbolic tier format with lowercase `k` suffix, such as `1k`, `2k`, or `4k`.
- `aspect_ratio` must be either `as_input_image` or a strict `WIDTH:HEIGHT` string.
- `dimensions.width` and `dimensions.height` must be integers greater than zero.
- When both `resolution` and `dimensions` are present, the Action or DTO factory must use `dimensions` as the effective size source.
- When `aspect_ratio` is absent, the Action or DTO factory must apply effective fallback `1:1`.
- When `aspect_ratio` is `as_input_image`, the Action or DTO factory or model driver must resolve it from the first input image or fallback to `1:1`.
- If `format` or `quality` is absent, defaults may be injected by the resolved model driver.
- `webhook_url` must be persisted as part of the local request row and handed to the outbound Envai webhook system, not to provider payload mapping.
- `providers` must be an array of distinct provider key strings. An empty array is invalid.
- Each provider key in `providers` must match a registered provider key. Unknown keys must fail with 422.
- If `model_settings` is present, it must be a JSON object-like structure and not a scalar or top-level array.
- If `quality`, `dimensions`, or `model_settings` is explicitly supplied by the client but unsupported by the resolved model driver, the request must fail with a validation-style error before the upstream HTTP call.
- If `input_images` is explicitly supplied but the resolved model driver does not support image input at all, the request must fail with a validation-style error before the upstream HTTP call.
- If a resolved input image binary format falls outside the product-supported set, the request must fail with a validation-style error before the upstream HTTP call.
- If `format` is explicitly supplied and belongs to the product-supported set, the model driver must fulfill it through normalization and conversion rules even when the provider-native output format differs.
- If `resolution` or `aspect_ratio` is explicitly supplied, the model driver must first apply canonical fallback rules when the provider exposes compatible preset families before deciding whether the field is unsupported.
- The canonical request DTO for images must expose both the raw client intent and the normalized effective values used for provider mapping.
- Resolution normalization and reusable file/media conversions must go through shared helper classes defined by the provider-driver architecture directive.

### Transport and mapping rules

- Drivers must receive one canonical image request DTO produced from the eleven public fields above.
- Drivers may rename, omit, split, combine, or convert these fields only after the canonical request DTO has been built.
- `model` resolves to a provider-driver class and model-driver class pair that together supply upstream model ID, provider slug, defaults, and mapping rules.
- `resolution` and `dimensions` must never both be forwarded independently if the provider accepts only one sizing mechanism. The model driver must choose the provider-native representation from the normalized canonical size state, with `dimensions` taking precedence when both were supplied by the client.
- `aspect_ratio` must map to provider-native aspect-ratio fields when they exist, or participate in derived size selection when the provider uses coupled size presets.
- `quality` must map from the canonical 1 to 100 scale into provider-native enums or numeric scales inside the model driver.
- `format` must map from the canonical enum into provider-native format names inside the model driver.
- `format` remains the user-facing output contract. The model driver may use another provider-native transport or return format internally, but the finalized canonical response, persisted output artifact, and surfaced metadata must match the effective canonical `format`.
- `input_images` must remain the only public top-level field for input imagery, even when providers require singular image fields, file IDs, or multipart parts.
- `input_images[*].reference` is canonical metadata for Envai and client correlation. Model drivers must not rely on providers supporting an equivalent field.
- `input_images[*].type: upload_id` entries must be resolved to the stored uploaded image by the Action or DTO factory or shared helpers before the model driver receives the DTO. Model drivers must not receive upload_ids.
- `model_settings` must be mapped per nested key according to the resolved model-driver schema and driver rules. Drivers must not forward the object blindly unless the model driver explicitly defines a pass-through mapping for the target provider.
- `webhook_url` must be consumed only by Envai persistence and outbound webhook delivery. Provider drivers and model drivers must not send it upstream.
- If provider input requires a different file representation or image format than the canonical client payload, the model driver must invoke shared media/file helpers before transport.
- When the resolved input image format differs from the provider-native input format but remains inside the product-supported set, the model driver must transcode before transport rather than reject the request.

### Response implications

The canonical image response DTO and Resource must be consistent with the request contract.

- Public responses must echo the canonical `model` value, not a raw upstream model identifier.
- Public responses must include the effective output size, aspect ratio, and format actually used after default resolution.
- Public responses should include the effective quality when that value is known after normalization.
- Generated image artifacts must be exposed through a provider-agnostic output collection.
- Provider-specific extra metadata may remain internal unless another directive explicitly promotes it into the public contract.
- Public responses must never claim a canonical `format` that does not match the actual emitted binary payload after any conversion.
- Persisted generated-file artifacts must match the public canonical `format` after any required conversion.

### Migration requirement for current bootstrap endpoint

- The current dry-run test endpoint may keep `model_code` and `files` while it remains a test-only bootstrap route.
- The first real provider-backed image endpoint must use `model` and `input_images` from day one.
- No production image endpoint may expose both `model` and `model_code` or both `files` and `input_images` in the public request contract.

## Inputs & Outputs

### Canonical public request fields

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `model` | string | Yes | Stable client-facing canonical alias resolved through the image router |
| `prompt` | string | Yes | Text instruction for the generation request |
| `webhook_url` | string | Yes | Client callback target persisted by Envai for outbound completion webhooks |
| `input_images` | array | No | Optional array of canonical image-source inputs |
| `resolution` | string | No | Symbolic target-size tier such as `1k`, `2k`, or `4k` |
| `dimensions` | object | No | Structured target size `{ width, height }`, authoritative when both size fields are present |
| `aspect_ratio` | string | No | Optional canonical ratio such as `1:1`, `16:9`, or `as_input_image`; defaults to `1:1` |
| `format` | enum string | No | Requested output format: `png`, `jpeg`, or `webp` |
| `quality` | integer | No | Requested canonical quality from 1 to 100 |
| `model_settings` | object | No | Model-specific settings container validated against the resolved model-driver schema |
| `providers` | array of strings | No | Optional subset of provider keys restricting the router candidate set |

### Canonical public response fields

| Field | Type | Nullable | Description |
| --- | --- | --- | --- |
| `model` | string | No | Canonical model key used for routing |
| `prompt` | string | No | Prompt actually executed |
| `images` | array | No | Provider-agnostic generated image artifacts |
| `dimensions` | object | Yes | Effective output width and height |
| `aspect_ratio` | string | Yes | Effective output aspect ratio after fallback and normalization |
| `format` | string | Yes | Effective output format |
| `quality` | integer | Yes | Effective output quality when known |
| `provider` | string | No | Selected provider slug |
| `warnings` | array | Yes | Non-fatal normalization or fallback notices approved for public exposure |

## Edge / Failure Cases

- **Missing required field**: absence of `model`, `prompt`, or `webhook_url` returns 422.
- **Blank prompt**: prompt containing only whitespace returns 422 after trim.
- **Unknown extra field**: any unexpected top-level field returns 422.
- **Unknown model**: unresolvable canonical `model` returns 422 before driver dispatch.
- **Duplicate concrete model code registration**: application boot must fail before requests are served when two providers register the same concrete model code.
- **Unknown provider key in `providers`**: any element not matching a registered provider key returns 422.
- **Empty `providers` array**: returns 422.
- **Duplicate provider keys in `providers`**: returns 422.
- **No eligible candidate after `providers` filtering**: when the subset yields zero compatible providers after capability filtering, returns 422.
- **No input images**: request remains valid and routes as text-to-image if the resolved model driver supports that mode.
- **Input images sent to a model driver without image-input support**: request returns 422 before transport.
- **Unsupported input image type**: any `input_images[*].type` different from `url`, `base64`, or `upload_id` returns 422.
- **Unsupported input image binary format**: if the resolved source image is not `png`, `jpeg`, or `webp`, return 422 before transport.
- **Expired upload_id**: an `input_images[*].upload_id` whose 24-hour retention window has elapsed returns 422 before transport.
- **Invalid or missing upload_id**: an `input_images[*].upload_id` that does not reference a stored upload record returns 422 before transport.
- **Missing or invalid input image reference**: `reference` may be null, but if present with a non-string value it returns 422.
- **Invalid resolution token**: malformed or non-canonical values such as missing lowercase `k` suffix return 422.
- **Invalid aspect_ratio token**: malformed values that are neither `as_input_image` nor strict `WIDTH:HEIGHT` return 422.
- **aspect_ratio as_input_image without usable input image**: fallback to `1:1`.
- **Unsupported explicit aspect_ratio preset**: when the model has an aspect-ratio preset family but lacks the requested value, fallback to `1:1`.
- **Different resolution and dimensions**: when both are present, `dimensions` wins and `resolution` is ignored for effective sizing.
- **Invalid providers shape**: non-array `providers` returns 422.
- **Invalid model_settings shape**: non-object `model_settings` returns 422.
- **Unsupported model_settings key**: any nested key not declared by the resolved model driver returns 422 before transport.
- **Duplicated canonical meaning inside model_settings**: nested keys attempting to override shared canonical fields return 422.
- **Explicit format outside the product-supported set**: client-supplied `format` outside `png`, `jpeg`, or `webp` returns 422.
- **Unsupported explicit quality**: client-supplied `quality` not supported by the resolved model driver returns 422.
- **Input-image conversion required**: when provider input requires a different product-supported image encoding than the client supplied, shared media helpers must transcode before transport. Only a technical conversion failure may fail the request.
- **Output-format mismatch**: when the provider returns jpeg but the effective canonical response must be webp, the model driver must transcode before response serialization.
- **Image conversion failure**: if jpeg to webp or similar transcoding fails, return a stable failure and never emit mismatched metadata and binary payload.
- **Provider supports neither explicit size nor quality**: omitted field may default silently, but explicit client intent must not be ignored; reject before transport.

## Acceptance Criteria

- [ ] Real image-generation endpoints expose only the eleven canonical top-level fields: `model`, `prompt`, `webhook_url`, `input_images`, `resolution`, `dimensions`, `aspect_ratio`, `format`, `quality`, `model_settings`, and `providers`.
- [ ] Only `model`, `prompt`, and `webhook_url` are required; the other eight canonical fields remain optional.
- [ ] `model` is a canonical alias such as `google/nano-banana-2` resolved through the image router and is never treated as a direct upstream model identifier.
- [ ] Canonical model codes may be shared across providers. Concrete provider-bound model codes such as `vertex/google/nano-banana-2` are globally unique and duplicate concrete registration fails during boot.
- [ ] `providers` is optional and restricts the router to the specified subset of provider keys. Unknown keys, duplicates, or empty arrays are rejected with 422.
- [ ] When `providers` is present and yields zero compatible candidates after filtering, the request returns 422.
- [ ] `input_images` is the only public top-level field for source imagery and can be omitted for text-to-image flows.
- [ ] Every `input_images` item uses only `url`, `base64`, or `upload_id` as the canonical source type, and multipart upload files are not sent directly inside the image-generation request body.
- [ ] `upload_id` values are Envai-generated identifiers from a dedicated image upload endpoint with 24-hour retention.
- [ ] Expired or invalid `upload_id` references are rejected before provider transport.
- [ ] Every `input_images` item may carry a nullable `reference` string for caller-side image identification.
- [ ] `webhook_url` is persisted by Envai and reserved for outbound client webhook delivery rather than provider payload mapping.
- [ ] `aspect_ratio` is a canonical top-level field supporting ratio strings and `as_input_image`, with effective fallback `1:1`.
- [ ] `resolution` accepts canonical symbolic tiers such as `1k`, `2k`, and `4k`, with actual support resolved by the selected model driver.
- [ ] When canonical `resolution` cannot be matched exactly inside a provider-native preset family, the effective value falls back to the nearest higher preset or, if none exists, to the highest available preset.
- [ ] `resolution` and `dimensions` are normalized into one coherent size state, and `dimensions` takes precedence whenever both are present.
- [ ] `model_settings` is the only approved container for model-specific request settings that are not promoted to shared top-level canonical fields.
- [ ] Explicit unsupported values for `dimensions`, `quality`, or `model_settings` fail before the upstream HTTP call instead of being ignored silently, while `resolution` and `aspect_ratio` first apply canonical fallback rules where deterministic preset families exist.
- [ ] Product-supported input image formats `png`, `jpeg`, and `webp` are accepted across image-capable model drivers and transcoded before transport when the selected model requires another native input format.
- [ ] Product-supported output formats `png`, `jpeg`, and `webp` are fulfilled through final conversion when the selected model emits another native output format.
- [ ] Shared helper classes are used for reusable resolution normalization and file/media conversion logic, including image-format transcoding such as jpeg to webp.
- [ ] The `format` field in the canonical response always matches the actual emitted binary payload after any helper-driven conversion.
- [ ] Public responses expose canonical fields and never leak provider-specific request or response names.
- [ ] The first real provider-backed image endpoint uses `model` and `input_images`, not the bootstrap aliases `model_code` and `files`.

## Constraints / Non-goals

- This directive covers only the canonical contract for image-generation endpoints.
- This directive does not define text, embedding, audio, or batch endpoint contracts.
- This directive does not authorize provider-specific top-level escape hatches in the public API outside the dedicated canonical `model_settings` container.
- This directive does not define billing, fallback policy, or persistence behavior.
- This directive does not create separate top-level `width` or `height` fields; structured size belongs under `dimensions`.

## Open Questions

- Should a later directive promote a second nullable field such as `display_name`, or is canonical `reference` sufficient for all input-image identification needs?
