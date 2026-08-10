---
title: Activating and configuring the fal.ai provider
created_at: 2026-06-01
audience: engineers
scope: envai-api fal.ai image-generation provider setup
---

# Activating and configuring the fal.ai provider

## What was added to the codebase

Envai now includes a first-pass **fal.ai provider** under the provider key `fal`.

### Implemented public model codes

| Envai model code | Upstream fal endpoint | Current scope |
| --- | --- | --- |
| `fal/nano-banana-2` | `fal-ai/nano-banana-2` | text-to-image |
| `fal/nano-banana-pro` | `fal-ai/nano-banana-pro` | text-to-image |
| `fal/flux-2-pro` | `fal-ai/flux-2-pro` | text-to-image |
| `fal/flux-schnell` | `fal-ai/flux/schnell` | text-to-image |

### Current first-pass limitations

- These four codes are wired to the documented **base text-to-image** endpoints.
- `input_images` is intentionally rejected for these four codes. fal documents separate edit or image-to-image surfaces for those families; they should be added later as distinct Envai model codes.
- Smart routing by fastest provider or recent success rate is **not** implemented in this pass. The current repository architecture still resolves one public `model` code to one provider/model-driver pair.
- Outside `local` and `testing`, Fal webhook verification now fails closed unless `FAL_WEBHOOK_USER_ID` is configured.

## Curated fal model-family list

fal exposes many upstream model families behind one platform. This is a curated list from the official fal docs pages reviewed in this session.

| Family | Example fal endpoints | Notes |
| --- | --- | --- |
| Google Nano Banana | `fal-ai/nano-banana-2`, `fal-ai/nano-banana-pro` | Best schema fit for Envai canonical `resolution` and `aspect_ratio` |
| Black Forest Labs FLUX | `fal-ai/flux/schnell`, `fal-ai/flux/dev`, `fal-ai/flux-2-pro`, `fal-ai/flux-pro/v1.1-ultra` | Large family; image size is usually `image_size` enum or `{width,height}` object |
| OpenAI | `fal-ai/gpt-image-1/text-to-image` | Different schema; better as a later dedicated adapter |
| Recraft | `fal-ai/recraft/v3/text-to-image`, `fal-ai/recraft/v4/pro/text-to-image` | Design and typography oriented |
| ByteDance / Seedream | `fal-ai/bytedance/seedream/v4/text-to-image`, `fal-ai/bytedance/seedream/v4.5/text-to-image`, `fal-ai/bytedance/seedream/v5/lite/text-to-image` | Good later candidates for expansion |
| Other catalog families | `fal-ai/qwen-image`, `fal-ai/z-image/turbo`, `fal-ai/ideogram/v3`, `fal-ai/wan/v2.7/text-to-image` | Useful follow-up pool; each needs its own schema check before coding |

Treat this as a rollout shortlist, not a frozen exhaustive catalog. fal updates its gallery frequently.

## Account activation steps

### 1. Create or select the correct fal account

fal works with personal accounts and team accounts. API keys belong to the **active account context**, not to the individual engineer.

1. Sign in at <https://fal.ai/dashboard>.
2. Select the correct personal or team account from the dashboard account switcher.
3. If your company uses SSO, keep using the same login method consistently to avoid duplicate personal accounts.

### 2. Create an API key

1. Open <https://fal.ai/dashboard/keys>.
2. Click **Create Key**.
3. Choose **API** scope.
4. Copy the key immediately.

Official fal examples use `FAL_KEY`. This repository reads the same secret from `FAL_API_KEY`.

### 3. Configure repository environment variables

Add these values to your local `.env`:

```ini
FAL_API_KEY=your-fal-api-key
FAL_WEBHOOK_USER_ID=your-fal-webhook-user-id
```

| Variable | Required | Purpose |
| --- | --- | --- |
| `FAL_API_KEY` | Yes | fal API key used for queue submit, polling, and result retrieval |
| `FAL_WEBHOOK_USER_ID` | Required outside `local` and `testing` | Binds incoming Fal webhooks to the expected Fal account by checking `X-Fal-Webhook-User-Id` |

### 4. Capture the Fal webhook user id

fal documents that every signed webhook includes these headers:

- `X-Fal-Webhook-Request-Id`
- `X-Fal-Webhook-User-Id`
- `X-Fal-Webhook-Timestamp`
- `X-Fal-Webhook-Signature`

To populate `FAL_WEBHOOK_USER_ID`, send one test request from a `local` or `testing` environment to a temporary webhook receiver you control, then copy the exact value of `X-Fal-Webhook-User-Id` into `.env`.

Without this value, Envai accepts Fal webhooks only in `local` and `testing`. In other environments it fails closed by design.

### 5. Verify the fal account works

Minimal direct fal check:

```bash
curl -X POST "https://fal.run/fal-ai/flux/schnell" \
  -H "Authorization: Key YOUR_FAL_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"prompt":"a cute cat"}'
```

Queue-mode check, which is closer to the Envai integration:

```bash
curl -X POST "https://queue.fal.run/fal-ai/nano-banana-2" \
  -H "Authorization: Key YOUR_FAL_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"prompt":"a cinematic mountain sunset"}'
```

Expected queue response shape:

```json
{
  "request_id": "...",
  "response_url": "...",
  "status_url": "...",
  "cancel_url": "...",
  "queue_position": 0
}
```

## How Envai talks to fal

- Auth header: `Authorization: Key {api_key}`
- Submit base URL: `https://queue.fal.run/{endpoint}`
- Status states: `IN_QUEUE`, `IN_PROGRESS`, `COMPLETED`
- Completion webhooks: signed with ED25519 keys from `https://rest.fal.ai/.well-known/jwks.json`
- Fal image outputs are provider-hosted URLs; Envai still downloads and stores artifacts through its own finalization path

## Example Envai requests

### Nano Banana 2

```json
{
  "model": "fal/nano-banana-2",
  "prompt": "A cinematic mountain sunset",
  "webhook_url": "https://example.com/webhook",
  "resolution": "2k",
  "aspect_ratio": "16:9",
  "format": "png",
  "model_settings": {
    "num_images": 1,
    "enable_web_search": false
  }
}
```

### FLUX.2 Pro with explicit dimensions

```json
{
  "model": "fal/flux-2-pro",
  "prompt": "A futuristic city square at night",
  "webhook_url": "https://example.com/webhook",
  "dimensions": {
    "width": 1280,
    "height": 720
  },
  "format": "jpeg",
  "model_settings": {
    "seed": 42,
    "enable_safety_checker": true
  }
}
```

## Known follow-up work

- Add dedicated Fal edit and image-to-image model codes instead of overloading the base text endpoints.
- Add more Fal families from the curated list above after per-model schema review.
- Add smart provider selection once the repository introduces a directive and telemetry layer for latency and success-rate routing.

## Sources used

- <https://fal.ai/docs/documentation/setting-up/accounts-and-identity>
- <https://fal.ai/docs/documentation/setting-up/authentication>
- <https://fal.ai/docs/documentation/model-apis/inference/queue>
- <https://fal.ai/docs/documentation/model-apis/inference/webhooks>
- <https://fal.ai/models/fal-ai/nano-banana-2/api>
- <https://fal.ai/models/fal-ai/nano-banana-pro/api>
- <https://fal.ai/models/fal-ai/flux/schnell/api>
- <https://fal.ai/models/fal-ai/flux-2-pro/api>
