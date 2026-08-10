---
title: Activating and configuring the Google Vertex AI provider
created_at: 2026-05-31
audience: engineers
scope: envai-api Vertex AI image generation provider setup
---

# Activating and configuring the Google Vertex AI provider

## What was added to the codebase

A first-pass **Vertex AI provider** (`vertex`) wraps the Gemini image-generation models exposed through the
[Vertex AI generateContent API](https://cloud.google.com/vertex-ai/generative-ai/docs/multimodal/image-generation)
using the express-mode endpoint (API key as query parameter, no project/location in URL).

### New files

| Area | Files |
|---|---|
| Provider driver | `app/Services/AI/Vertex/VertexProviderDriver.php` |
| Abstract image driver | `app/Services/AI/Vertex/Images/AbstractVertexImageModelDriver.php` |
| Nano Banana 2 driver | `app/Services/AI/Vertex/Images/NanoBanana2.php` |
| Nano Banana Pro driver | `app/Services/AI/Vertex/Images/NanoBananaPro.php` |
| Unit tests | `tests/Unit/Services/AI/Vertex/VertexModelRegistrationTest.php`, `VertexPayloadMappingTest.php`, `VertexFinalizationTest.php` |
| Feature test | `tests/Feature/Http/Actions/v1/Image/VertexGenerateActionTest.php` |

### Configuration entries

**`config/services.php`** (committed baseline):

```php
'vertex' => [
    'api_key'  => env('VERTEX_AI_API_KEY'),
],
```

**`.env.example`**:

```ini
VERTEX_AI_API_KEY=
```

### Public model codes

| Model code | Upstream model (express mode) | Default resolution |
|---|---|---|
| `vertex/nano-banana-2` | `gemini-3.1-flash-image-preview` | `1K` |
| `vertex/nano-banana-pro` | `gemini-3-pro-image-preview` | `2K` |

These coexist with the existing Replicate-hosted `google/nano-banana-*` codes — the model
registry boots both providers without collision.

### Routing

No new routes were added. Requests use the existing

```
POST /api/v1/images/generations
```

endpoint. Set the `model` field to one of the Vertex codes above and the
`ProviderDispatcher` / `ProviderRegistry` resolves it to the `vertex` provider
automatically.

### Supported fields

Both models accept `input_images` (base64 or `upload_id`), `resolution` (`1k`/`2k`/`4k`),
`aspect_ratio`, and `format`. Unsupported or invalid Vertex-specific combinations fail with
validation-style errors instead of being forwarded blindly.

---

## Google Cloud setup steps

### 1. Enable the Vertex AI API in your Google Cloud project

1. Go to [console.cloud.google.com](https://console.cloud.google.com).
2. Create a new project or pick an existing one.
3. Navigate to **APIs & Services → Library**.
4. Search for "Vertex AI API" and click **Enable**.

### 2. Create an API key

- Go to **APIs & Services → Credentials**.
- Click **+ Create Credentials → API Key**.
- Copy the generated key. Optionally restrict it to the Vertex AI API scope.

### 3. Verify API key access

```bash
curl "https://aiplatform.googleapis.com/v1/publishers/google/models/gemini-3.1-flash-image-preview:generateContent?key=YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "contents": [{"role": "user", "parts": [{"text": "A blue cat"}]}],
    "generationConfig": {"responseModalities": ["IMAGE", "TEXT"]}
  }'
```

A 200 with a `candidates` array containing inline image data confirms the setup is working.

> **Reference**: [Vertex AI Gemini image generation guide](https://cloud.google.com/vertex-ai/generative-ai/docs/multimodal/image-generation)
> and the [Gemini API image generation page](https://ai.google.dev/gemini-api/docs/image-generation).
> The express-mode endpoint pattern is documented under the Vertex AI Gemini Enterprise Agent Platform / express mode.

---

## Environment variables for this repo

Add this to your `.env` file:

```ini
VERTEX_AI_API_KEY=your-api-key-from-gcp-console
```

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `VERTEX_AI_API_KEY` | Yes | — | Google Cloud API key for Vertex AI express mode |

The driver reads from `config('services.vertex.api_key')` at runtime, never from `env()` directly.
The driver uses the Vertex AI express-mode endpoint (`aiplatform.googleapis.com/v1`) with the API
key passed as a query parameter (`?key=`). No GCP project ID or location is needed for this mode.
If `api_key` is missing/empty, a `ProviderTransportException` is thrown with a descriptive message.

---

## Sample request payloads

### Minimal generation with Nano Banana 2

```json
{
  "model": "vertex/nano-banana-2",
  "prompt": "A beautiful sunset over the mountains",
  "webhook_url": "https://example.com/webhook"
}
```

```bash
curl -X POST http://localhost/api/v1/images/generations \
  -H "Content-Type: application/json" \
  -d '{
    "model": "vertex/nano-banana-2",
    "prompt": "A beautiful sunset over the mountains",
    "webhook_url": "https://example.com/webhook"
  }'
```

### Nano Banana Pro with aspect ratio, resolution, and format

```json
{
  "model": "vertex/nano-banana-pro",
  "prompt": "A cyberpunk city at night",
  "webhook_url": "https://example.com/webhook",
  "aspect_ratio": "16:9",
  "resolution": "4k",
  "format": "webp"
}
```

### With a base64 input image

```json
{
  "model": "vertex/nano-banana-2",
  "prompt": "Add a dragon to this landscape",
  "webhook_url": "https://example.com/webhook",
  "input_images": [
    {
      "type": "base64",
      "payload": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
      "mime_type": "image/png"
    }
  ]
}
```

All requests return `202 Accepted` with a job resource containing `id`, `status`, `provider` (`"vertex"`),
`model`, `webhook_url`, `status_url`, and `created_at`. The result payload and generated image files are
attached to the record on completion.

---

## Important limitations of this first pass

| Limitation | Detail |
|---|---|
| **No fastest-provider router** | The system does not route between Replicate and Vertex versions of the same model. Clients must explicitly choose `vertex/nano-banana-*`. |
| **No `url` input_images** | Vertex models reject `input_images` of type `url`. The action-level validation returns a 422 for `url` images on Vertex models. Use `base64` or `upload_id` instead. |
| **No price calculation** | `calculatePrice()` returns `null` for both Vertex models. Price data (`price_amount_micros`) is absent from status responses and outbound webhook payloads. |
| **No webhook or polling support** | `verifyWebhook()`, `parseWebhook()`, and `poll()` return empty stubs. Vertex responses are consumed synchronously from the initial `generateContent` call. |
| **No model settings** | `modelSettingsSchema()` returns an empty array. Provider-native parameters beyond `aspectRatio`, `imageSize`, `imageOutputOptions`, and `responseModalities` are not surfaced. |
| **Synchronous only** | The driver expects Vertex to return a response inline. If Vertex adds async/operation-based endpoints, the driver will need a poll loop or webhook path. |
| **No dedicated format validation per model** | Both models accept `png`, `jpeg`, `webp` at the FormRequest level. The driver maps canonical formats to MIME types but does not enforce per-model format constraints. |

### What works now

- Minimal text-to-image generation through both `vertex/nano-banana-2` and `vertex/nano-banana-pro`.
- Single-image and multi-image responses (the driver extracts every `inlineData` part from every candidate).
- `resolution` tier mapping (`1k`→`1K`, `2k`→`2K`, `4k`→`4K`) including above-highest fallback.
- `aspect_ratio` with `as_input_image` falling back to `1:1` (Vertex does not accept `match_input_image`).
- `format` normalization to provider MIME types and back to canonical format in responses.
- Safety-filter detection (`SAFETY` finish reason and `HIGH`/`MEDIUM` probability ratings on restricted categories).
- Persisted result files on storage disk with metadata.
- Full Pest test coverage at both unit (model registration, payload mapping, finalization) and feature (end-to-end HTTP + mocked provider) levels.
