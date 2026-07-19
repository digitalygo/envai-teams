---
type: integration
priority: high
area: providers
---

# Replicate phase 1 image model drivers from exported CSV

## Purpose & Context

Envai needs a first production wave of Replicate image model drivers. The source inventory for this phase is the file `substrate/tmp/replicate_models_with_params.csv`, exported from another project's database. That CSV is a migration and analysis artifact only. It must help author concrete PHP model-driver classes, but it must never become the runtime source of truth for model definitions.

This directive defines the exact phase 1 Replicate roster, how CSV fields map into Envai canonical fields, how remaining fields become `model_settings`, and how image inputs must be handled. It depends on:

- `substrate/directives/providers/DRC-ai-provider-driver-architecture.md`
- `substrate/directives/providers/DRC-ai-provider-php-skeleton.md`
- `substrate/directives/images/DRC-canonical-image-generation-contract.md`
- `substrate/directives/images/DRC-async-image-generation-lifecycle.md`
- `substrate/directives/providers/DRC-required-image-providers.md`

The CSV currently contains 11 rows but only 10 distinct upstream model slugs. The slug `openai/gpt-image-1.5` appears twice with identical parameter schema and must be implemented once in phase 1 unless a later directive intentionally splits it into two public model codes with different defaults.

## Actors and Roles

- **Replicate provider driver**: submits predictions, handles provider-level webhooks, and polls non-terminal requests.
- **Replicate model drivers**: one concrete class per distinct upstream slug from the CSV, each implementing payload mapping and lifecycle normalization.
- **Shared helpers**: normalize canonical `input_images`, convert base64 inputs into provider-accepted URI form when needed, map `jpeg` to `jpg`, and handle resolution conversions.
- **API clients**: send canonical Envai requests with `model`, `prompt`, `webhook_url`, optional `input_images`, and optional `model_settings`.

## Implementation Requirements

### CSV handling rules

- `substrate/tmp/replicate_models_with_params.csv` is a planning input only.
- The runtime implementation must encode the resulting model definitions in PHP classes under `app/Services/AI/Providers/<Provider>/<Capability>/<Model>.php`.
- Do not read the CSV at runtime.
- Do not mirror CSV rows into database model definitions.
- `invisible_to_user` from the CSV is presentation metadata from another project and has no direct meaning in Envai. It must not hide fields in this project.
- For Envai phase 1:
  - shared canonical fields stay top-level,
  - all remaining provider-native fields become keys in `model_settings_schema`,
  - CSV defaults become Envai `default_values` or `model_settings` defaults,
  - users may override those defaults through `model_settings` unless a later directive marks a setting as system-controlled.

### Public model-code rule for phase 1

- To let development start immediately, the public Envai `model` code for every Replicate phase-1 driver must match the exact upstream Replicate slug from the CSV.
- This means phase-1 public model codes are values such as `google/nano-banana-2` and `black-forest-labs/flux-kontext-max`.
- A later naming directive may introduce aliases, but phase 1 must not block on alias design.

### Phase 1 Replicate roster

Phase 1 must create one concrete model driver for each distinct slug below.

| Public `model` code | Upstream Replicate slug | CSV label | Input mode |
| --- | --- | --- | --- |
| `google/nano-banana-2` | `google/nano-banana-2` | Nano Banana 2 | multi-image |
| `google/nano-banana-pro` | `google/nano-banana-pro` | Nano Banana Pro | multi-image |
| `qwen/qwen-image` | `qwen/qwen-image` | Qwen Image (uncensored) | single-image optional |
| `black-forest-labs/flux-2-max` | `black-forest-labs/flux-2-max` | FLUX.2 Max | multi-image |
| `black-forest-labs/flux-kontext-max` | `black-forest-labs/flux-kontext-max` | FLUX Kontext Max | single-image optional |
| `prunaai/p-image` | `prunaai/p-image` | Pruna P Image (uncensored) | text-only |
| `prunaai/p-image-edit` | `prunaai/p-image-edit` | Pruna P Image Edit (uncensored) | multi-image |
| `openai/gpt-image-1.5` | `openai/gpt-image-1.5` | GPT Image 1.5 | multi-image |
| `bytedance/seedream-5-lite` | `bytedance/seedream-5-lite` | Seedream 5 Lite | multi-image |
| `recraft-ai/recraft-v4-pro` | `recraft-ai/recraft-v4-pro` | Recraft V4 Pro | text-only |

### Common field-mapping rules for Replicate

- `prompt` always maps from canonical top-level `prompt` to provider field `prompt`.
- Canonical `webhook_url` never maps to Replicate payload.
- Canonical `input_images` accepts `url`, `base64`, and `upload_id` source types.
- For Replicate phase 1, all provider image-input fields in the CSV are URI-based. Therefore:
  - canonical `url` payloads pass through as-is when the provider field expects a URI or array of URIs,
  - canonical `base64` payloads must be converted by shared helpers into provider-accepted URI form before submission,
  - canonical `upload_id` payloads must be resolved to the stored image by the Action or shared helpers and then converted to provider-accepted URI form before submission,
  - canonical `input_images[*].reference` is preserved in local request snapshots and for client correlation, but is not forwarded to Replicate unless a later directive adds model-specific prompt preprocessing.
- Canonical `aspect_ratio` is a shared top-level field in Envai phase 1.
  - `as_input_image` must map to provider-native values such as `match_input_image` when the model exposes that preset.
  - when omitted, the effective canonical aspect ratio defaults to `1:1` even if the source CSV used a different provider-native default.
  - when a model exposes an aspect-ratio preset family but the requested ratio is unsupported, fallback to `1:1`.
- Canonical `format` maps to provider field `output_format` when available.
  - Envai `jpeg` must map to provider `jpg` when the Replicate model uses `jpg`.
  - Provider `jpg` responses must normalize back to Envai `jpeg`.
- Canonical numeric `quality` maps directly only to provider-native numeric fields such as `output_quality` or `output_compression`.
- Provider-native enum fields named `quality` are not canonical `quality`; they must live in `model_settings`, for example `model_settings.quality_mode`.
- CSV fields not covered by shared canonical top-level fields must live in `model_settings_schema`.

### Replicate input-image mapping rules

#### Multi-image provider fields

The following provider fields map from the full canonical `input_images` array in order:

- `image_input`
- `input_images`
- `images`

Rules:

- Preserve input order.
- Extract each provider item from the canonical image object's payload after helper normalization.
- Ignore `reference` for outbound provider payload.

#### Single-image provider fields

The following provider fields map from only the first canonical `input_images` item:

- `image`
- `input_image`

Rules:

- If the client sends zero images, map null and continue when the provider field is optional.
- If the client sends more than one image to a single-image model, return 422 before transport.
- Ignore `reference` for outbound provider payload.

### Sizing and format mapping rules

#### Canonical `dimensions`

- Use canonical `dimensions` only when the Replicate model exposes explicit width and height fields and the mapping is deterministic.
- For phase 1, direct width and height mapping is allowed only for `prunaai/p-image`.
- For `black-forest-labs/flux-2-max`, explicit `dimensions` support must remain disabled until provider behavior with hidden width and height fields is verified in implementation tests. Until then, unsupported explicit `dimensions` must return 422 for that model.

#### Canonical `resolution`

- `google/nano-banana-2` and `google/nano-banana-pro` both support provider-native `1K`, `2K`, and `4K` presets through the field `resolution`.
- `google/nano-banana-2`: canonical `resolution` maps to provider field `resolution` with default effective fallback `1K`.
- `google/nano-banana-pro`: canonical `resolution` maps to provider field `resolution` with default effective fallback `2K`.
- `black-forest-labs/flux-2-max`: canonical `resolution` maps to provider field `resolution` using:
  - `1k` -> `1 MP`
  - `2k` -> `2 MP`
  - `4k` -> `4 MP`
  - provider-only `0.5 MP` remains accessible through `model_settings.resolution_preset` until a later canonical tier exists.
- `bytedance/seedream-5-lite`: canonical `resolution` maps to provider field `size` using:
  - `2k` -> `2K`
  - `3k` -> `3K`
- For preset-based models, resolution fallback must follow the shared rule:
  - if the exact canonical tier exists, use it,
  - otherwise choose the nearest higher available preset,
  - otherwise choose the highest available preset.
- The mapping `1k` -> `1 MP` for `black-forest-labs/flux-2-max` is a provider-family preset translation, not a literal pixel conversion.
- Models without a compatible preset field must reject explicit canonical `resolution` rather than silently ignore it.

#### Canonical `aspect_ratio`

- `google/nano-banana-2` and `google/nano-banana-pro`: canonical `aspect_ratio` maps to provider field `aspect_ratio` with `as_input_image` -> `match_input_image`.
- `qwen/qwen-image`: canonical `aspect_ratio` maps to provider field `aspect_ratio`.
- `black-forest-labs/flux-2-max`: canonical `aspect_ratio` maps to provider field `aspect_ratio` with fallback `1:1`.
- `black-forest-labs/flux-kontext-max`: canonical `aspect_ratio` maps to provider field `aspect_ratio` with `as_input_image` -> `match_input_image`.
- `prunaai/p-image-edit`: canonical `aspect_ratio` maps to provider field `aspect_ratio` with `as_input_image` -> `match_input_image`.
- `openai/gpt-image-1.5`: canonical `aspect_ratio` maps to provider field `aspect_ratio`.
- `bytedance/seedream-5-lite`: canonical `aspect_ratio` maps to provider field `aspect_ratio` with `as_input_image` -> `match_input_image`.
- `recraft-ai/recraft-v4-pro`: canonical `aspect_ratio` maps to provider field `aspect_ratio`.
- `prunaai/p-image` does not expose a usable aspect-ratio preset family in the CSV for phase 1; explicit canonical `aspect_ratio` must return 422 for that model unless a later directive adds deterministic width-and-height derivation.

#### Canonical `format`

- `output_format` exists on these phase-1 models and must map from canonical `format`:
  - `google/nano-banana-2`
  - `google/nano-banana-pro`
  - `qwen/qwen-image`
  - `black-forest-labs/flux-2-max`
  - `black-forest-labs/flux-kontext-max`
  - `openai/gpt-image-1.5`
  - `bytedance/seedream-5-lite`
- `prunaai/p-image`, `prunaai/p-image-edit`, and `recraft-ai/recraft-v4-pro` do not expose `output_format` in the CSV and must reject explicit canonical `format` in phase 1.

#### Canonical `quality`

- Canonical numeric `quality` maps directly on:
  - `qwen/qwen-image` -> `output_quality`
  - `black-forest-labs/flux-2-max` -> `output_quality`
  - `openai/gpt-image-1.5` -> `output_compression`
- For all other phase-1 Replicate models, explicit canonical `quality` must return 422 unless a later directive adds a deterministic mapping.
- Provider-native enum `quality` on `openai/gpt-image-1.5` must become `model_settings.quality_mode` with CSV default `high`.

### Per-model mapping details

#### `google/nano-banana-2`

- Canonical mappings:
  - `prompt` -> `prompt`
  - `input_images` -> `image_input`
  - `resolution` -> `resolution` with provider presets `1K`, `2K`, `4K` and fallback default `1K`
  - `aspect_ratio` -> `aspect_ratio` with `as_input_image` -> `match_input_image`
  - `format` -> `output_format` with default `jpg`
- `model_settings` keys:
  - `google_search` default `false`
  - `image_search` default `false`

#### `google/nano-banana-pro`

- Canonical mappings:
  - `prompt` -> `prompt`
  - `input_images` -> `image_input`
  - `resolution` -> `resolution` with provider presets `1K`, `2K`, `4K` and fallback default `2K`
  - `aspect_ratio` -> `aspect_ratio` with `as_input_image` -> `match_input_image`
  - `format` -> `output_format` with default `jpg`
- `model_settings` keys:
  - `safety_filter_level` default `block_only_high`

#### `qwen/qwen-image`

- Canonical mappings:
  - `prompt` -> `prompt`
  - first `input_images` item -> `image`
  - `aspect_ratio` -> `aspect_ratio`
  - `format` -> `output_format` with default `webp`
  - `quality` -> `output_quality` with default `80`
- `model_settings` keys:
  - `enhance_prompt` default `true`
  - `lora_weights` default `null`
  - `replicate_weights` default `null`
  - `lora_scale` default `1`
  - `extra_lora_weights` default `null`
  - `extra_lora_scale` default `null`
  - `strength` default `0.9`
  - `negative_prompt` default single-space string from CSV
  - `image_size` default `optimize_for_quality`
  - `go_fast` default `true`
  - `num_inference_steps` default `30`
  - `guidance` default `3`
  - `seed` default `null`
  - `disable_safety_checker` default `true`

#### `black-forest-labs/flux-2-max`

- Canonical mappings:
  - `prompt` -> `prompt`
  - `input_images` -> `input_images`
  - `resolution` -> provider `resolution` with megapixel mapping
  - `aspect_ratio` -> `aspect_ratio` with fallback `1:1`
  - `format` -> `output_format` with default `webp`
  - `quality` -> `output_quality` with default `80`
- `model_settings` keys:
  - `resolution_preset` optional provider-only escape for `0.5 MP`
  - `safety_tolerance` default `1`
  - `seed` default `null`
- Explicit canonical `dimensions` are out of scope for phase 1 unless provider behavior with hidden width and height fields is verified.

#### `black-forest-labs/flux-kontext-max`

- Canonical mappings:
  - `prompt` -> `prompt`
  - first `input_images` item -> `input_image`
  - `aspect_ratio` -> `aspect_ratio` with `as_input_image` -> `match_input_image`
  - `format` -> `output_format` with default `jpg`
- `model_settings` keys:
  - `safety_tolerance` default `6`
  - `prompt_upsampling` default `true`

#### `prunaai/p-image`

- Canonical mappings:
  - `prompt` -> `prompt`
  - `dimensions.width` -> `width`
  - `dimensions.height` -> `height`
- `model_settings` keys:
  - `prompt_upsampling` default `true`
  - `seed` default `null`
  - `disable_safety_checker` default `true`
- Explicit canonical `resolution`, `aspect_ratio`, `format`, and `input_images` are unsupported and must return 422.

#### `prunaai/p-image-edit`

- Canonical mappings:
  - `prompt` -> `prompt`
  - `input_images` -> `images`
  - `aspect_ratio` -> `aspect_ratio` with `as_input_image` -> `match_input_image`
- `model_settings` keys:
  - `turbo` default `true`
  - `replicate_weights` default `default`
  - `seed` default `null`
  - `disable_safety_checker` default `true`
- Explicit canonical `resolution`, `dimensions`, `format`, and `quality` are unsupported and must return 422.

#### `openai/gpt-image-1.5`

- This slug appears twice in the CSV with identical schema and must create one model driver in phase 1.
- Canonical mappings:
  - `prompt` -> `prompt`
  - `input_images` -> `input_images`
  - `aspect_ratio` -> `aspect_ratio`
  - `format` -> `output_format` with default `webp`
  - `quality` -> `output_compression` with default `80`
- `model_settings` keys:
  - `quality_mode` from provider field `quality`, default `high`
  - `background` default `auto`
  - `input_fidelity` default `low`
  - `moderation` default `low`
  - `number_of_images` default `1`
- Explicit canonical `resolution` and `dimensions` are unsupported in phase 1 and must return 422.

#### `bytedance/seedream-5-lite`

- Canonical mappings:
  - `prompt` -> `prompt`
  - `input_images` -> `image_input`
  - `resolution` -> provider `size` with `2k`/`3k` mapping
  - `aspect_ratio` -> `aspect_ratio` with `as_input_image` -> `match_input_image`
  - `format` -> `output_format` with default `png`
- `model_settings` keys:
  - `sequential_image_generation` default `disabled`
  - `max_images` default `1`

#### `recraft-ai/recraft-v4-pro`

- Canonical mappings:
  - `prompt` -> `prompt`
  - `aspect_ratio` -> `aspect_ratio`
- `model_settings` keys:
- Explicit canonical `input_images`, `resolution`, `dimensions`, `format`, and `quality` are unsupported and must return 422.

### Model-settings policy for hidden CSV fields

- If a CSV field is not one of the shared canonical top-level fields and is not purely descriptive metadata, phase 1 must place it in `model_settings_schema` even when the source CSV marked it `invisible_to_user`.
- Envai phase 1 must preserve the CSV default value for those keys.
- Envai phase 1 must not create a separate hidden-field feature flag or UI-visibility layer at the API contract level.

### Replicate-specific response normalization notes

- Normalize provider `jpg` output to canonical `jpeg`.
- Preserve output order for models that can emit multiple images in future, even when CSV defaults imply one image.
- Artifact persistence and outbound client webhooks must follow the shared async lifecycle directive, not bespoke Replicate behavior.

## Inputs & Outputs

### Inputs to this directive

| Input | Type | Required | Description |
| --- | --- | --- | --- |
| `substrate/tmp/replicate_models_with_params.csv` | CSV file | Yes | Exported source inventory for phase-1 Replicate model and field definitions |
| canonical image contract | directive reference | Yes | Shared Envai request contract the Replicate drivers must honor |
| provider-driver architecture | directive reference | Yes | Class-based provider and model driver rules |

### Outputs expected from implementation

| Output | Type | Required | Description |
| --- | --- | --- | --- |
| Replicate provider driver | PHP class | Yes | One provider driver for Replicate |
| Replicate model drivers | PHP classes | Yes | One concrete model driver per distinct upstream slug in phase 1 |
| `model_settings_schema` definitions | PHP code | Yes | Defaults and validation for all non-canonical CSV fields |
| mapping tests | Pest tests | Yes | Tests proving canonical-to-provider field mapping for every phase-1 model |

## Edge / Failure Cases

- **Duplicate CSV row**: `openai/gpt-image-1.5` appears twice with identical schema. Do not create duplicate model drivers by accident.
- **Single-image model with many inputs**: models using provider field `image` or `input_image` must reject more than one canonical input image.
- **Base64 input on URI-only field**: convert to temporary public URL before provider submission or fail before transport if helper conversion is unavailable.
- **Unsupported explicit canonical field**: if a model has no deterministic mapping for canonical `resolution`, `dimensions`, `aspect_ratio`, `format`, or `quality`, return 422 rather than silently dropping the field, except where shared fallback rules explicitly apply.
- **CSV `invisible_to_user` drift**: never treat that flag as runtime hiding behavior in Envai.
- **Provider field alias drift**: `jpg` and `jpeg` must normalize consistently in both directions.

## Acceptance Criteria

- [ ] Phase 1 Replicate implementation covers all 10 distinct upstream slugs in `substrate/tmp/replicate_models_with_params.csv`.
- [ ] The CSV is used only as an authoring input and not as a runtime source of truth.
- [ ] `openai/gpt-image-1.5` duplicate CSV rows are collapsed into one phase-1 model driver unless a later directive intentionally splits them.
- [ ] Replicate model drivers accept canonical `input_images` with `url` and `base64` source types (after `upload_id` resolution by the Action layer) and preserve nullable `reference` metadata locally.
- [ ] Replicate model drivers implement canonical `aspect_ratio` as a top-level field, mapping `as_input_image` to provider-native equivalents where supported.
- [ ] Replicate preset-based size mappings apply nearest-higher-or-highest fallback instead of failing when an exact canonical `resolution` tier is unavailable.
- [ ] Every provider-native field not covered by shared canonical top-level fields is represented in `model_settings_schema` with its CSV default preserved.
- [ ] Models that require only one input image reject multiple canonical input images before transport.
- [ ] Mapping tests exist for prompt, image inputs, sizing, output format, quality or compression, and model-specific settings defaults across the phase-1 roster.

## Constraints / Non-goals

- This directive does not permit runtime CSV parsing for model definitions.
- This directive does not define aliases for public model codes beyond using the raw Replicate slugs in phase 1.
- This directive does not add a hidden-field feature to Envai.
- This directive does not standardize every provider-native enum into new top-level canonical fields.

## Open Questions

- After implementation tests, should `black-forest-labs/flux-2-max` gain deterministic `dimensions` support through hidden width and height fields?
