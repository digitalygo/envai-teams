---
type: integration
priority: high
area: providers
---

# Required image providers and official API references

## Purpose & Context

Envai must implement a fixed roster of image-capable providers on top of the class-based provider-driver and model-driver architecture defined in `substrate/directives/providers/DRC-ai-provider-driver-architecture.md` and the canonical image request contract defined in `substrate/directives/images/DRC-canonical-image-generation-contract.md`.

This directive defines which image providers are mandatory and records the official API documentation that must be used as the implementation source of truth. The references below were researched and verified against official provider documentation on 2026-05-30.

This directive defines **which providers must be implemented**, not the full model roster per provider. Follow-up directives may narrow which concrete model-driver classes ship first for each provider.

## Actors and Roles

- **Architecture owners**: maintain the mandatory provider roster and update official references when vendors move or rename docs.
- **Provider-driver implementers**: build one provider-driver class per required provider and one or more model-driver classes per provider using the official docs listed here.
- **Reviewers**: verify implementation choices against official provider docs, not against blogs, SDK marketing pages, or community snippets.
- **Operations**: provision credentials and environment configuration for each required provider once implementation starts.

## Implementation Requirements

### Mandatory provider roster

All providers listed below are mandatory. None may be dropped merely because another provider exposes overlapping upstream models.

| Provider key | Official provider or product name | Required | Provider type | Notes |
| --- | --- | --- | --- | --- |
| `replicate` | Replicate | Yes | Inference platform | Unified prediction API; model schema varies per model |
| `openrouter` | OpenRouter | Yes | Gateway platform | Image generation routed through unified OpenRouter surfaces |
| `fal` | fal.ai | Yes | Inference platform | Unified model API with many image model endpoints |
| `openai` | OpenAI | Yes | First-party model API | Direct Images API and image-capable Responses surfaces |
| `vertex` | Google Vertex AI / Google AI Studio family | Yes | First-party cloud and developer API family | Docs split across Vertex AI, Imagen, Gemini, and Google AI Studio |
| `runware` | Runware | Yes | Inference platform | Task-based unified API |
| `black-forest-labs` | Black Forest Labs | Yes | First-party model API | FLUX family docs and API |
| `recraft` | Recraft | Yes | First-party model API | Raster and vector image generation APIs |
| `byteplus` | BytePlus ModelArk / Seedream | Yes | First-party cloud API family | Branding split across BytePlus, ModelArk, and Seedream |

### Provider implementation rules

- Every mandatory provider must have a dedicated provider-driver class registered in `ProviderRegistry`.
- Every mandatory provider must expose at least one concrete image model-driver class before the provider is considered implemented.
- The official documentation URLs below are the primary implementation references. Secondary articles, SDK abstractions, wrappers, or examples may help, but they must not override the official docs.
- Platform or gateway providers such as Replicate, OpenRouter, fal.ai, and Runware are still first-class providers in Envai and must not be collapsed into their upstream model vendors.
- When a provider documentation surface is split across multiple official products or brands, the implementation must record the exact chosen API surface in planning and review artifacts.
- If a provider later changes branding, URL structure, or product packaging, update this directive before treating the new docs location as authoritative.

### Official provider references

#### Replicate

- Official docs hub: [replicate.com/docs](https://replicate.com/docs)
- HTTP API reference: [replicate.com/docs/reference/http](https://replicate.com/docs/reference/http)
- Prediction creation guide: [replicate.com/docs/topics/predictions/create-a-prediction](https://replicate.com/docs/topics/predictions/create-a-prediction)
- OpenAPI schema: [api.replicate.com/openapi.json](https://api.replicate.com/openapi.json)
- Verified note: Replicate exposes a unified prediction API, but image input and output schemas vary by model. Implementations must inspect per-model schema behavior instead of assuming one fixed image payload shape.

#### OpenRouter

- Image generation guide: [openrouter.ai/docs/guides/overview/multimodal/image-generation](https://openrouter.ai/docs/guides/overview/multimodal/image-generation)
- Image generation server tool: [openrouter.ai/docs/guides/features/server-tools/image-generation](https://openrouter.ai/docs/guides/features/server-tools/image-generation)
- Image models collection: [openrouter.ai/collections/image-models](https://openrouter.ai/collections/image-models)
- Full docs text index: [openrouter.ai/docs/llms-full.txt](https://openrouter.ai/docs/llms-full.txt)
- Verified note: OpenRouter is a gateway platform, not a first-party image model vendor. Parameter support varies by routed upstream model, so the provider-driver and model-driver split is mandatory here.

#### fal.ai

- Documentation hub: [fal.ai/docs/documentation](https://fal.ai/docs/documentation)
- Image generation API overview: [fal.ai/docs/model-api-reference/image-generation-api/overview](https://fal.ai/docs/model-api-reference/image-generation-api/overview)
- Model API reference index: [fal.ai/docs/model-api-reference](https://fal.ai/docs/model-api-reference)
- Text-to-image example: [fal.ai/docs/examples/image-generation/generate-images-from-text](https://fal.ai/docs/examples/image-generation/generate-images-from-text)
- Verified note: fal.ai exposes a unified platform with model-specific endpoints. Implementations must use official model pages for the exact image model-driver behavior.

#### OpenAI

- Image generation guide: [developers.openai.com/api/docs/guides/image-generation](https://developers.openai.com/api/docs/guides/image-generation)
- Images API reference: [developers.openai.com/api/reference/resources/images/](https://developers.openai.com/api/reference/resources/images/)
- Images and vision guide: [developers.openai.com/api/docs/guides/images-vision](https://developers.openai.com/api/docs/guides/images-vision)
- GPT Image 2 model page: [developers.openai.com/api/docs/models/gpt-image-2](https://developers.openai.com/api/docs/models/gpt-image-2)
- DALL-E 2 model page: [developers.openai.com/api/docs/models/dall-e-2](https://developers.openai.com/api/docs/models/dall-e-2)
- Verified note: OpenAI exposes both dedicated Images API surfaces and image-capable newer model surfaces. Model-driver implementations must document which OpenAI image path they target.

#### Google Vertex AI / Google AI Studio family

- Vertex AI Imagen generation guide: [cloud.google.com/vertex-ai/generative-ai/docs/image/generate-images](https://cloud.google.com/vertex-ai/generative-ai/docs/image/generate-images)
- Vertex AI Gemini image generation guide: [cloud.google.com/vertex-ai/generative-ai/docs/multimodal/image-generation](https://cloud.google.com/vertex-ai/generative-ai/docs/multimodal/image-generation)
- Vertex AI image overview: [docs.cloud.google.com/vertex-ai/generative-ai/docs/image/overview](https://docs.cloud.google.com/vertex-ai/generative-ai/docs/image/overview)
- Imagen API reference: [cloud.google.com/vertex-ai/generative-ai/docs/model-reference/imagen-api](https://cloud.google.com/vertex-ai/generative-ai/docs/model-reference/imagen-api)
- Gemini API image generation guide: [ai.google.dev/gemini-api/docs/image-generation](https://ai.google.dev/gemini-api/docs/image-generation)
- Gemini API reference: [ai.google.dev/api](https://ai.google.dev/api)
- Verified note: the user request called this provider “vertex studio”, but the official API surfaces are split between Vertex AI and Google AI Studio or Gemini API. Any implementation must explicitly record which Google image surface is being wrapped and why.

#### Runware

- Documentation hub: [runware.ai/docs/index](https://runware.ai/docs/index)
- Platform introduction: [runware.ai/docs/platform/introduction](https://runware.ai/docs/platform/introduction)
- Text-to-image guide: [runware.ai/docs/guides/text-to-image](https://runware.ai/docs/guides/text-to-image)
- Python platform docs: [runware.ai/docs/platform/python](https://runware.ai/docs/platform/python)
- Models overview: [runware.ai/docs/models](https://runware.ai/docs/models)
- Verified note: Runware is a task-based inference platform with a unified API endpoint. Image capabilities are nested inside its task structure rather than isolated in a dedicated image-only endpoint family.

#### Black Forest Labs

- Documentation hub: [docs.bfl.ml](https://docs.bfl.ml/)
- FLUX.2 text-to-image guide: [docs.bfl.ml/flux_2/flux2_text_to_image](https://docs.bfl.ml/flux_2/flux2_text_to_image)
- Quick start image generation guide: [docs.bfl.ml/quick_start/generating_images](https://docs.bfl.ml/quick_start/generating_images)
- API integration guidelines: [docs.bfl.ml/api_integration/integration_guidelines](https://docs.bfl.ml/api_integration/integration_guidelines)
- OpenAPI schema: [api.bfl.ai/openapi.json](https://api.bfl.ai/openapi.json)
- Verified note: Black Forest Labs is a first-party FLUX provider with its own official API. Use BFL docs as the source of truth rather than third-party gateways exposing FLUX.

#### Recraft

- Documentation hub: [recraft.ai/docs](https://www.recraft.ai/docs)
- Getting started: [recraft.ai/docs/api-reference/getting-started](https://www.recraft.ai/docs/api-reference/getting-started)
- Endpoints reference: [recraft.ai/docs/api-reference/endpoints](https://www.recraft.ai/docs/api-reference/endpoints)
- Styles reference: [recraft.ai/docs/api-reference/styles](https://www.recraft.ai/docs/api-reference/styles)
- Examples: [recraft.ai/docs/api-reference/examples](https://www.recraft.ai/docs/api-reference/examples)
- Verified note: Recraft exposes both raster and vector image-generation surfaces. Even if Envai starts with raster only, the provider remains mandatory as a dedicated provider implementation.

#### BytePlus

- ModelArk image generation section: [docs.byteplus.com/en/docs/modelark/1099455](https://docs.byteplus.com/en/docs/modelark/1099455)
- Image generation API reference: [docs.byteplus.com/en/docs/modelark/1541523](https://docs.byteplus.com/en/docs/modelark/1541523)
- Seedream 4.5 product page: [seed.bytedance.com/en/seedream4_5](https://seed.bytedance.com/en/seedream4_5)
- Image generation API Explorer: [api.byteplus.com/api-explorer/?action=ImageGenerations&groupName=Image+Generation+API&serviceCode=ark&version=2024-01-01](https://api.byteplus.com/api-explorer/?action=ImageGenerations&groupName=Image+Generation+API&serviceCode=ark&version=2024-01-01)
- Model list: [docs.byteplus.com/en/docs/modelark/1330310](https://docs.byteplus.com/en/docs/modelark/1330310)
- Verified note: BytePlus documentation is officially split across BytePlus, ModelArk, and Seedream branding. Implementers must use the ModelArk image-generation docs as the main API source of truth and treat Seedream as the model family name.

## Inputs & Outputs

### Inputs to this directive

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| mandatory provider list | array | Yes | The exact provider roster Envai must implement for images |
| official documentation URLs | array | Yes | Verified official references used as implementation source of truth |
| provider-driver architecture directive | document reference | Yes | The class-based provider and model driver architecture to follow |
| canonical image contract directive | document reference | Yes | The provider-agnostic request and response contract to preserve |

### Outputs expected from implementation

| Output | Type | Required | Description |
| --- | --- | --- | --- |
| provider-driver classes | code classes | Yes | One provider-driver class per mandatory provider |
| model-driver classes | code classes | Yes | One or more concrete image model-driver classes per mandatory provider |
| registry entries | code registration | Yes | ProviderRegistry entries for all mandatory providers |
| implementation references | review or planning evidence | Yes | Clear trace showing which official docs pages were followed |

## Edge / Failure Cases

- **Provider branding ambiguity**: Google and BytePlus expose multiple official brands and docs entry points. Implementers must record the exact official surface chosen and must not silently substitute a different product family.
- **Gateway versus first-party confusion**: OpenRouter, Replicate, fal.ai, and Runware are mandatory providers even when they route to models also available directly elsewhere.
- **Documentation split across pages**: if one provider splits image API details across guides, references, and model pages, all relevant official pages must be considered before coding.
- **Official docs move or rename**: update this directive first, then treat the new URL as authoritative.
- **Provider overlap**: do not remove a provider from scope merely because another provider offers the same upstream model family.

## Acceptance Criteria

- [ ] The directive lists exactly these mandatory image providers: Replicate, OpenRouter, fal.ai, OpenAI, Google Vertex AI or Google AI Studio family, Runware, Black Forest Labs, Recraft, and BytePlus.
- [ ] Every listed provider has one or more official API documentation references relevant to image generation.
- [ ] The directive clearly distinguishes gateway or inference-platform providers from first-party model vendors when that distinction affects implementation.
- [ ] The directive records official branding caveats where provider docs are split across multiple official product names or domains.
- [ ] Implementations following this directive will produce one provider-driver class per listed provider and at least one concrete image model-driver class per provider.
- [ ] Official provider docs are treated as the implementation source of truth instead of blogs, wrappers, or community posts.

## Constraints / Non-goals

- This directive does not define the full concrete model list that must ship for each provider.
- This directive does not replace `DRC-ai-provider-driver-architecture.md` or `DRC-canonical-image-generation-contract.md`; it depends on them.
- This directive does not authorize skipping a mandatory provider because a gateway or first-party vendor overlaps functionally with another entry in the roster.
- This directive does not freeze provider-order rollout phases. A follow-up directive may define implementation sequencing.

## Open Questions

- Which providers should ship in phase 1 versus later phases while still preserving the mandatory full roster?
- For the Google family, should Envai represent Vertex AI and Google AI Studio as one provider key or split them into separate provider-driver classes in a follow-up directive?
