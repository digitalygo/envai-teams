---
type: integration
priority: high
area: providers
---

# Mandatory parity and input-asset normalization for new AI providers

## Purpose & Context

Envai must keep one stable canonical API while upstream providers and model surfaces continue to differ in request payload shape, file-input capabilities, response envelopes, and transport rules. The existing provider-driver architecture already defines where provider logic belongs, but new provider onboarding still needs one explicit, non-negotiable rule: implementers must adapt the provider to Envai, never adapt Envai or API clients to provider quirks.

This directive supplements:

- `substrate/directives/providers/DRC-ai-provider-driver-architecture.md`
- `substrate/directives/images/DRC-canonical-image-generation-contract.md`
- `substrate/directives/providers/DRC-required-image-providers.md`

It makes provider parity mandatory and defines how canonical file or asset inputs must be normalized when a provider or model surface cannot consume them directly. Official Google Vertex AI documentation for image-generation and image-editing flows includes surfaces that require inline image bytes through base64 fields such as `bytes_base64_encoded`. Therefore, a provider integration must not assume that a canonical image URL can always be forwarded unchanged to the upstream API.

## Actors and Roles

- **API client**: sends only canonical Envai fields and canonical asset source types such as `url`, `base64`, and `upload_id`. The client must never learn or care whether one provider expects a remote URI, inline base64, multipart bytes, or an uploaded provider file handle.
- **Action, Form Request, and Resource layers**: validate the canonical HTTP contract, build canonical DTOs, and serialize canonical responses. These layers must stay provider-agnostic and must not fetch remote assets only because one provider needs a different payload shape.
- **Provider driver implementer**: owns provider-wide transport, authentication, shared headers, and provider-wide error translation.
- **Model driver implementer**: owns the exact payload mapping rules for one concrete model surface, including asset normalization, model-specific validation, and response normalization.
- **Shared helper layer**: provides reusable byte fetching, MIME detection, format conversion, and encoding utilities used by multiple model drivers.
- **Reviewers**: verify that a new provider preserves the same canonical contract and does not push provider-specific behavior into public API layers.

## Implementation Requirements

### Provider parity is mandatory

- A provider is not considered integrated merely because authentication works or the upstream API returns a response.
- A provider is integrated only when it preserves the same canonical request contract, canonical response contract, lifecycle expectations, and stable error envelope already defined for the capability.
- New providers and new model surfaces must fit into the existing provider-driver and model-driver architecture. They must not introduce provider-specific top-level HTTP fields, alternate route signatures, or special-case controller or Action logic.
- If one provider or model surface cannot represent a canonical field, the implementation must either:
  - map it correctly inside the model driver,
  - derive or convert it through approved shared helpers, or
  - reject it with the same stable pre-transport validation-style failure pattern used by the rest of Envai.
- For supported-format mismatches, the derive-or-convert path is mandatory. The reject path does not apply merely because a provider or model surface prefers another native input or output format.
- Provider-specific behavior must be absorbed inside provider drivers, model drivers, and shared helpers. It must never leak into clients, routes, Actions, Form Requests, or Resources.

### Asset normalization belongs to the model driver

- Canonical asset inputs such as `input_images` may arrive as `url`, `base64`, or `upload_id`.
- A canonical `upload_id` reference is valid only inside the staged upload window or the bound generation window. The model driver must resolve it while the generation is active. At or after `expires_at` the reference fails closed and the client must upload the asset again, per `substrate/directives/images/DRC-generation-scoped-media-retention.md`.
- The resolved concrete model driver must decide which provider-native asset form is required by the exact upstream surface it wraps.
- If the upstream surface accepts remote URIs or provider file references, the model driver may map the canonical asset into that form after canonical validation.
- If the upstream surface requires inline bytes, base64, multipart uploads, or another non-URL representation, the model driver must perform the conversion before the transport call.
- The mandatory normalization flow for provider-native inline asset payloads is:
  1. resolve the canonical source item,
  2. fetch or load the bytes when the source is `url` or `upload_id`,
  3. determine or validate the MIME type,
  4. transcode through shared helpers when provider input requirements differ from the canonical asset format,
  5. encode the payload into the provider-native inline representation,
  6. place that inline payload under the exact provider field expected by the chosen model surface.
- Reusable byte fetching, MIME inspection, transcoding, and base64 encoding must live in shared helpers. The model driver decides when to invoke those helpers and how the final provider payload is assembled.
- Provider drivers own authenticated transport. They must not become the place where individual model-field mappings or per-model asset branching accumulate unless the entire provider surface truly shares the exact same rule.

### Bidirectional format conversion is mandatory

- Format normalization must work in both directions: canonical client asset to provider-native input, and provider-native output back to the effective canonical response format requested by the client.
- A provider or model surface native format limitation alone is never a valid reason to reject a product-supported input or output format.
- If the provider accepts only one input format and the client supplies another supported canonical format, the model driver must transcode the asset before transport.
- If the provider returns one output format but the effective canonical response must use another supported format, the model driver must transcode the returned bytes before building the canonical response DTO.
- Example input rule: if the provider accepts only `jpeg` but the client sends `png`, Envai must convert the input asset to `jpeg` before the upstream call.
- Example output rule: if the client requests `webp` but the provider returns `jpeg`, Envai must convert the returned file to `webp` before the response is finalized and exposed to the client.
- The canonical response metadata and the persisted output artifact must describe the post-conversion effective format, never the original provider-native format when a conversion has already occurred.
- When the provider uses format aliases such as `jpg` while the canonical contract uses `jpeg`, the model driver must normalize names consistently in both directions in addition to any required binary transcoding.

### Provider and model-surface specificity

- Input normalization requirements are defined by the exact provider API surface and concrete model driver, not by provider brand alone.
- Do not write blanket rules such as "Vertex never accepts URLs" or "OpenAI always accepts URLs" unless the official docs for the exact wrapped surface prove that statement.
- Different model surfaces under the same provider key may require different asset strategies. One model driver may pass a `fileUri`, while another model driver under the same provider must fetch bytes and send inline base64.
- When the same public canonical model alias is offered through multiple providers, each provider's model driver must still preserve the same client-facing semantics even when their provider-native payloads differ completely.

### Vertex-family example for required inline base64 conversion

- For Google Vertex AI or Google AI Studio image surfaces that require inline image bytes or base64 request fields such as `bytes_base64_encoded`, the Vertex model driver must not forward raw canonical URLs to the upstream API.
- If Envai exposes a Vertex-backed image model such as a Nano Banana, Imagen, or similar surface that accepts only inline bytes for image input, the corresponding Vertex model driver must:
  - fetch the resource behind a canonical `url` input,
  - resolve or validate the MIME type,
  - convert the bytes into the provider-required base64 representation,
  - submit that inline payload to Vertex,
  - keep the public Envai request contract unchanged.
- If another Google surface officially supports `fileUri` or another file-reference mechanism, the model driver for that surface may use that transport shape instead. The source of truth remains the official contract of the exact wrapped surface.

### Mandatory implementation flow for every new provider or model surface

1. Read the official upstream documentation for the exact capability and asset-input mechanism of the chosen surface.
2. Record which canonical asset source types are supported and which provider-native transport shapes they map to.
3. Implement provider-wide auth and transport in the provider driver.
4. Implement payload mapping, asset normalization, and response normalization in the concrete model driver.
5. Reuse shared helpers for byte loading, MIME detection, transcoding, and encoding instead of duplicating low-level logic.
6. Register the provider driver and model driver inside the existing registry architecture.
7. Add tests proving that the new provider preserves the same canonical request, canonical response, requested output-format behavior, and stable failure behavior expected from existing providers.

### Required parity verification

- Every new provider or new model surface must ship with tests for canonical asset-input paths and canonical failure semantics.
- Tests must prove that provider-specific normalization happens before transport and does not change the public API contract.
- For canonical asset inputs, the minimum verification set is:
  - `url` input path,
  - `base64` input path,
  - `upload_id` input path when the capability supports stored assets,
  - at least one failing asset-resolution or asset-conversion path.
- For format behavior, the minimum verification set is:
  - one input-side conversion case such as `png` to provider-required `jpeg`,
  - one output-side conversion case such as provider-returned `jpeg` to requested `webp`,
  - one alias-normalization case when provider naming differs from canonical naming, such as `jpg` to `jpeg`.
- When two providers expose the same canonical model alias or equivalent capability behavior, tests must prove that they still emit the same canonical response shape and the same stable error family for equivalent supported requests.

## Inputs & Outputs

### Inputs to provider onboarding and normalization

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| canonical request DTO | typed object | Yes | Provider-agnostic request built from validated API input |
| canonical asset items | array | No | Canonical `input_images` or similar asset inputs using `url`, `base64`, or `upload_id` |
| resolved concrete model driver | class instance | Yes | Chooses the exact provider-native mapping rules for one upstream surface |
| shared normalization helpers | services | Yes | Byte fetching, MIME detection, format conversion, and encoding helpers |
| official upstream API contract | document reference | Yes | Exact provider documentation for the wrapped surface |

### Outputs expected from implementation

| Output | Type | Required | Description |
| --- | --- | --- | --- |
| provider-native payload | array or value object | Yes | Final payload shape accepted by the chosen upstream surface |
| canonical response DTO | typed object | Yes | Provider-agnostic response returned to the Resource layer with the effective post-conversion canonical format |
| stable domain exception | throwable | Yes | Safe, canonical failure when asset resolution, mapping, or transport fails |
| parity test coverage | tests | Yes | Proof that public behavior matches existing provider integrations |

## Edge / Failure Cases

- **Provider rejects remote URLs**: if the canonical source is a `url` but the chosen upstream surface requires inline bytes or base64, the model driver must resolve and convert the asset before transport instead of forwarding the URL.
- **Remote asset cannot be fetched**: if Envai cannot retrieve bytes from the canonical `url`, fail with a stable transformation or asset-resolution error before the upstream request is sent.
- **`upload_id` cannot be resolved**: if the referenced stored asset is missing, expired, bound to another generation, or unreadable, fail before transport with a stable application or validation-style error.
- **Unknown or incompatible MIME type**: if the provider requires a supported image format and the canonical asset cannot be validated or converted safely, fail before transport instead of sending ambiguous bytes.
- **Inline payload size limits**: if a provider surface only supports inline bytes up to a specific size and the canonical asset exceeds that limit, fail with a stable error unless another approved provider-native upload flow exists for that exact surface.
- **Format outside the product-supported set**: reject before transport with a clear validation-style failure rather than relying on provider-native validation errors.
- **Provider input format mismatch**: if the provider accepts only a different supported input format than the client supplied, convert the input asset through shared helpers before transport instead of rejecting the request prematurely.
- **Provider output format mismatch**: if the provider returns a different supported format than the effective canonical response format, transcode the returned bytes before persistence, finalization, and response serialization.
- **Output conversion failure**: if the provider response cannot be converted safely into the effective canonical response format, fail with a stable transformation error and do not emit mismatched binary data and metadata.
- **Mixed rules inside one provider family**: one concrete model driver under a provider may use URI transport while another must use base64. Keep those rules separated per model driver.
- **Multiple input images for a single-image surface**: reject before transport with a stable validation-style failure even if another provider accepts multi-image input for the same canonical capability.
- **Duplicated conversion logic**: if two model drivers repeat the same low-level byte, MIME, or base64 code, extract shared helpers instead of copying implementation details across drivers.

## Acceptance Criteria

- [ ] Adding a new provider or new model surface never changes the public canonical request fields, public canonical response shape, or shared API error envelope.
- [ ] Provider-specific asset normalization lives in model drivers and shared helpers, not in Actions, Form Requests, Resources, routes, or clients.
- [ ] When an upstream surface requires inline bytes or base64, canonical `url` and `upload_id` inputs are resolved into bytes and encoded before the provider transport call.
- [ ] When an upstream surface accepts only a different supported input format than the client supplied, the model driver transcodes the asset before the provider transport call.
- [ ] Product-supported formats are never rejected solely because the provider or model surface prefers a different native format.
- [ ] When an upstream surface officially accepts file or URI references, the model driver may use that provider-native representation without forcing unnecessary base64 conversion.
- [ ] Vertex-family model drivers that target image surfaces requiring inline base64 do not send raw remote URLs upstream.
- [ ] Shared helpers are reused for byte retrieval, MIME detection, transcoding, and encoding instead of duplicating low-level conversion logic across model drivers.
- [ ] When the provider returns a different supported output format than the user requested, the returned bytes are transcoded before the canonical response DTO, persisted artifact, and API response are finalized.
- [ ] Canonical metadata exposes the effective post-conversion format rather than leaking provider-native aliases or pre-conversion file details.
- [ ] Tests cover the canonical `url`, `base64`, and `upload_id` asset paths when supported, plus at least one failing asset-resolution or conversion path, including an expired or already-bound `upload_id`.
- [ ] Equivalent supported requests across different providers still normalize into the same canonical response structure and the same stable failure families.

## Constraints / Non-goals

- This directive does not replace `DRC-ai-provider-driver-architecture.md` or the canonical image contract directives. It strengthens them for provider onboarding and asset normalization.
- This directive does not define the full provider roster or the full model roster for any provider.
- This directive does not claim that every surface under one provider family has identical input rules. The exact wrapped surface remains the source of truth.
- This directive does not allow provider-specific top-level HTTP fields or require clients to submit provider-native payload shapes.

## Open Questions

- Should Envai add a reusable parity-test abstraction that every new provider or model driver must extend?
- For provider surfaces that only accept large binary uploads through a separate upload API, should Envai standardize one shared upload-helper workflow or document those flows per provider family?
