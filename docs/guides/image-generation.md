# Image generation

Envai exposes an asynchronous, provider-routed image generation API under `/api/v1/images/*`. Clients discover supported canonical image models from `GET /api/v1/images/models`, optionally stage input images via `POST /api/v1/images/uploads`, submit generation jobs to `POST /api/v1/images/generations`, poll job status at `GET /api/v1/images/generations/{record}`, and download generated files through signed URLs at `GET /api/v1/artifacts/download`.

This guide works identically for hosted API consumers ([Hosted quickstart](../getting-started/hosted.md)) and self-hosted API consumers ([Self-hosted overview](../getting-started/self-hosted.md)). Before running the examples below, export `BASE_URL` and `ENVAI_API_KEY` in your shell.

```bash
set -o pipefail
```

## Key differences from the LLM catalog

- **Separate model catalog**: `GET /api/v1/images/models` is completely separate from `GET /api/v1/models`. Image models are class-backed canonical aliases (for example `google/nano-banana-2` or `flux/flux-kontext`) that the image router maps to concrete upstream provider drivers at request time.
- **Asynchronous job lifecycle**: `POST /api/v1/images/generations` persists the request, dispatches it to the selected upstream provider, and returns `202 Accepted` with a generation ID (`igr_<ulid>`). You track progress by polling `GET /api/v1/images/generations/{record}` and receiving the outbound completion webhook at your `webhook_url`.
- **Project-scoped and time-bounded**: `POST /api/v1/images/uploads` and `POST /api/v1/images/generations` require a project API key (`Authorization: Bearer envai_sk_...`). Every staged upload (`upl_<ulid>`) and every image generation (`igr_<ulid>`) belongs to the calling key's project (`project_id`) and records its originating `api_key_id`, with an immutable 2-hour retention deadline (`expires_at`). At and after `expires_at`, status reads and artifact downloads return `404 Not Found`.

## 1. Inspect the image model catalog

List the available canonical image models, their registered providers, price classes, and supported `model_settings` schemas with `GET /api/v1/images/models`:

```bash
curl --fail-with-body --silent --show-error \
  "$BASE_URL/api/v1/images/models" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
| jq '.data[] | {model, providers, model_settings}'
```

Each entry in `.data` contains:

- `model`: canonical model code to pass in `POST /api/v1/images/generations`.
- `providers`: list of upstream provider keys registered for this model (for example `["fal", "replicate", "vertex"]`).
- `price_classes`: informational provider pricing tiers (`key`, `label`, `providers_count`, and `average_price: { amount, currency }`).
- `model_settings`: array of model-specific setting definitions (`key`, `type`, `providers`, `default`, `enum`, `range`, `defaults_by_provider`) accepted inside the `model_settings` request object.

### Provider readiness and configuration

A new generation is admitted only when every provider in the authorized routing chain, including each fallback candidate, has its required credentials, webhook binding, and base URL configured. A missing or invalid provider configuration answers `503` with `error.type` and `error.code` set to `provider_configuration_error` before any generation record is created, any credit is reserved, or any provider HTTP request is sent. The check does not skip, reorder, or silently remove a provider from the chain. An `Idempotency-Key` replay of an already accepted generation still returns the original generation even if that provider configuration has since been removed.

The worker repeats the readiness check before it marks an attempt as submitted. If credentials disappear between acceptance and submission and no attempt has been sent, the generation becomes `cancelled` with `provider_configuration_error`, its held credit is released through the existing no-call proof, and its provisional content-free unknown contribution is removed. If an earlier attempt was already sent, the hold is not released as a no-call: known costs are settled and a genuinely ambiguous outcome stays `unknown`.

Required configuration by registered provider:

| Provider | Required configuration |
| --- | --- |
| `openai` | `OPENAI_API_KEY`, `OPENAI_BASE_URL` |
| `vertex` | `VERTEX_AI_API_KEY` |
| `replicate` | `REPLICATE_API_TOKEN`, `REPLICATE_WEBHOOK_SECRET`, `REPLICATE_BASE_URL`, `APP_URL` |
| `fal` | `FAL_API_KEY`, `FAL_WEBHOOK_USER_ID`, `FAL_BASE_URL`, `APP_URL` |
| `black-forest-labs` | `BLACK_FOREST_LABS_API_KEY`, `BLACK_FOREST_LABS_WEBHOOK_SECRET`, `BLACK_FOREST_LABS_BASE_URL`, `APP_URL` |
| `recraft` | `RECRAFT_API_KEY`, `RECRAFT_BASE_URL` |
| `byteplus` | `BYTEPLUS_API_KEY`, `BYTEPLUS_BASE_URL` |

The provider directive lists nine mandatory providers, including `openrouter` and `runware`. Those two are not registered in the current image provider registry and therefore cannot be selected by the image router. This guide does not claim their implementation or availability.

> [!note]
> Paired-image editing models that require mask or garment companion inputs (`flux/flux-tools/outpainting-v1`, `flux/flux-tools/erase-v1`, `flux/flux-tools/vto-v1`, and `flux/flux-pro-1.0-fill`) remain disabled from the public catalog and routing until end-to-end paired-field runtime support is enabled.

## 2. Optional: upload a staged input image

When your workflow uses an input image (`input_image` or `input_images`), you can pass a publicly reachable HTTPS `url`, a `base64` payload, or an `upload_id` staged through `POST /api/v1/images/uploads` (throttled at 20 requests per minute):

```bash
UPLOAD_ID="$(
  curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/images/uploads" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -F "file=@./reference.png;type=image/png" \
  | jq -er '.data.id'
)"
export UPLOAD_ID
echo "UPLOAD_ID=$UPLOAD_ID"
```

The endpoint returns `201 Created` with `.data` containing `id` (`upl_<ulid>`), `mime_type`, `size`, `original_filename`, `created_at`, and `expires_at`.

### Staged upload rules and single-generation binding

- `file` must be an image of type `png`, `jpeg`, `webp`, or `gif` no larger than 10 MB (`10240` KB), within a per-project active upload quota of 200 MiB. (Note: when used as a canonical generation input source, resolved input images must be `png`, `jpeg`, or `webp`.)
- An unbound staged upload expires 2 hours (`7200` seconds) after upload acceptance.
- Referencing `UPLOAD_ID` in `POST /api/v1/images/generations` atomically binds the upload to that single generation in the same project and gives it the generation's fresh 2-hour `expires_at` deadline. Cross-project `upload_id` references are rejected (`422 validation_error`).
- **Single-use across generations**: once bound to a generation, an `upload_id` cannot be reused in any second generation (`422 validation_error`). Upload the file again if you need to run another generation. Duplicate references to the same `upload_id` within a single generation request deduplicate to one binding, and the aggregate size of all uploaded images in one generation request cannot exceed 50 MiB.

## 3. Create an asynchronous image generation

Submit a generation request to `POST /api/v1/images/generations` (throttled at 30 requests per minute):

```bash
read -r -p "Image model code (from /api/v1/images/models): " IMAGE_MODEL
export IMAGE_MODEL
read -r -p "Your public HTTPS webhook receiver URL: " WEBHOOK_URL
export WEBHOOK_URL

GENERATION_RESPONSE="$(
  jq -n \
    --arg model "$IMAGE_MODEL" \
    --arg prompt "Isometric technical diagram of a two-plane cloud gateway on a clean light background" \
    --arg webhook_url "$WEBHOOK_URL" \
    '{
      model: $model,
      prompt: $prompt,
      webhook_url: $webhook_url,
      aspect_ratio: "16:9",
      resolution: "1k",
      format: "png"
    }' \
  | curl --fail-with-body --silent --show-error \
    -X POST "$BASE_URL/api/v1/images/generations" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
    -H "Content-Type: application/json" \
    --data-binary @-
)"
echo "$GENERATION_RESPONSE" | jq .
GENERATION_ID="$(echo "$GENERATION_RESPONSE" | jq -er '.data.id')"
export GENERATION_ID
echo "GENERATION_ID=$GENERATION_ID"
```

Each generation is a billable job. The `webhook_url` must be a real public HTTPS endpoint that you own and that the server can reach, because the server validates it against server-side request forgery (SSRF) rules (no `localhost`, private or reserved IPs, or cloud metadata hosts) before it accepts the job. A placeholder such as `example.com` is not expected to work.

The JSON examples below are static, illustrative request and response bodies with synthetic identifiers and placeholder hosts. They are not runnable as written and are not logs of a real run.

To include a single staged input image on a model that supports single-image input, pass `input_image`:

```json
{
  "model": "flux/flux-kontext",
  "prompt": "Convert the background to a warm studio gradient",
  "webhook_url": "https://client.example.com/webhooks/envai-images",
  "input_image": {
    "type": "upload_id",
    "payload": "upl_01j5abcdefghjkmnpqrstvwxyz",
    "reference": "source-subject",
    "mime_type": "image/png"
  },
  "aspect_ratio": "as_input_image",
  "format": "webp"
}
```

### Canonical request fields

`POST /api/v1/images/generations` accepts only these 14 canonical top-level fields. Any unrecognized top-level field (such as `size`, `width`, `height`, `image`, or `output_format`) is rejected with `422 validation_error`:

| Field | Required | Type and constraints |
| --- | --- | --- |
| `model` | Yes | Canonical model alias string (`max: 255`) from `GET /api/v1/images/models`. |
| `prompt` | Yes | Non-empty trimmed text instruction (`max: 5000` characters). |
| `webhook_url` | Yes | Valid `https://` URL (`max: 2048` characters). Must not target `localhost`, private/reserved IPs, or cloud metadata hosts. Never forwarded to upstream providers. |
| `input_image` | No | Single image source object (`type`: `url`, `base64`, or `upload_id`; `payload`: string up to 10 MB; optional `reference` and `mime_type` in `image/png`, `image/jpeg`, `image/webp`). Mutually exclusive with `input_images`. |
| `input_images` | No | Array of 1 to 10 image source objects for multi-image models. Mutually exclusive with `input_image`, `mask_image`, and `objects_image`. Single-image-only models reject `input_images` even with one item; use `input_image` instead. |
| `mask_image` | No | Companion mask image object; requires `input_image` and is forbidden with `input_images`. |
| `objects_image` | No | Companion object image; requires `input_image` and is forbidden with `input_images`. |
| `resolution` | No | Symbolic preset tier: `"0.5k"`, `"1k"`, `"2k"`, `"3k"`, or `"4k"`. When a model uses preset size families and lacks an exact match, it falls back to the nearest higher preset (or highest supported preset). |
| `dimensions` | No | Explicit `{ "width": <int>, "height": <int> }` with positive integers. Takes precedence over `resolution` and `aspect_ratio` when both are supplied. Rejected with `422` if the selected model does not support explicit dimensions. |
| `aspect_ratio` | No | One of `"1:1"`, `"16:9"`, `"9:16"`, `"4:3"`, `"3:4"`, `"3:2"`, `"2:3"`, `"21:9"`, `"9:21"`, or `"as_input_image"`. Defaults to `"1:1"`. |
| `format` | No | Output format (`"png"`, `"jpeg"`, `"webp"`, or `"svg"` in schema validation; product-supported raster formats `png`, `jpeg`, and `webp` are automatically transcoded when the upstream model uses a different native raster format). |
| `quality` | No | Integer from `1` to `100`. Rejected with `422` if unsupported by the selected model driver. |
| `model_settings` | No | Object of model-specific keys declared by the model in `GET /api/v1/images/models`. Must not duplicate canonical top-level fields. |
| `providers` | No | Non-empty array of distinct provider slugs restricting router candidate selection. |

### Optional `Idempotency-Key` header

`POST /api/v1/images/generations` supports an optional `Idempotency-Key` request header (`1` to `255` bytes):

- When `Idempotency-Key` is omitted, every accepted `POST` starts a new generation.
- When `Idempotency-Key` is provided, the control plane stores only its SHA-256 hash (`idempotency_key_hash`, unique per `project_id`) on the live generation graph and compares the incoming request against the generation-encrypted `request_payload`.
- Repeating the same `Idempotency-Key` and canonical payload within the same project while the generation is active (`now < expires_at`) and its Redis unwrap key is intact returns the original generation and preserves its origin `api_key_id` without re-dispatching or re-billing, even when retried with another valid key of the same project.
- Reusing the same `Idempotency-Key` with a different payload, or after the live generation expired or lost its Redis key before purge, returns `409 Conflict`. Once the 2-hour hard purge deletes the generation graph, the hash is removed with it and the same header starts a new operation.

### Initial `202 Accepted` response

This response is synthetic. `envai.example.com` stands in for your own service origin.

```json
{
  "data": {
    "id": "igr_01j5abcdefghjkmnpqrstvwxyz",
    "status": "accepted",
    "provider": "fal",
    "initial_provider": "fal",
    "routed": true,
    "model": "google/nano-banana-2",
    "webhook_url": "https://client.example.com/webhooks/envai-images",
    "status_url": "https://envai.example.com/api/v1/images/generations/igr_01j5abcdefghjkmnpqrstvwxyz",
    "created_at": "2026-10-15T12:10:00+00:00",
    "expires_at": "2026-10-15T14:10:00+00:00"
  }
}
```

## 4. Poll generation status and download artifacts

Poll `GET /api/v1/images/generations/{record}` while the generation is inside its 2-hour active window. Console clients that require strict encrypted-runtime guarantees can pass `require_encryption=1`, which returns `404` before loading any payload when media encryption is disabled or the generation key is missing, and sets `Cache-Control: private, no-store` on success:

```bash
curl --fail-with-body --silent --show-error \
  "$BASE_URL/api/v1/images/generations/$GENERATION_ID" \
  -H "Authorization: Bearer $ENVAI_API_KEY" \
  -H "Accept: application/json" \
| jq .
```

The `status` field progresses through the canonical lifecycle states:

- Non-terminal: `accepted`, `submitted`, `queued`, `processing`
- Terminal: `succeeded`, `failed`, `cancelled`

When `status` is `succeeded`, `.data` includes `result`, `files`, and optional execution metadata (`price`, `usage`, `cost_usd`, `duration_ms`). The example is synthetic: the artifact ID and signature are placeholders, so the URL cannot be downloaded.

```json
{
  "data": {
    "id": "igr_01j5abcdefghjkmnpqrstvwxyz",
    "status": "succeeded",
    "provider": "fal",
    "initial_provider": "fal",
    "routed": true,
    "model": "google/nano-banana-2",
    "created_at": "2026-10-15T12:10:00+00:00",
    "submitted_at": "2026-10-15T12:10:01+00:00",
    "completed_at": "2026-10-15T12:10:08+00:00",
    "expires_at": "2026-10-15T14:10:00+00:00",
    "result": {
      "model": "google/nano-banana-2",
      "provider": "fal",
      "format": "png",
      "aspect_ratio": "16:9",
      "dimensions": {
        "width": 1344,
        "height": 768
      }
    },
    "files": [
      {
        "artifact_id": "art_01j5abcdefghjkmnpqrstvwxyz",
        "mime_type": "image/png",
        "size": 412904,
        "download_url": "/api/v1/artifacts/download?artifact=art_01j5abcdefghjkmnpqrstvwxyz&expires=1792073400&generation=igr_01j5abcdefghjkmnpqrstvwxyz&signature=8f4a9c2e1b7d6a5f0e3c8b4d2a1f9e8c7b6a5d4f3e2c1b0a9f8e7d6c5b4a3f2e"
      }
    ],
    "price": {
      "amount": "0.040000",
      "currency": "USD",
      "source": "catalog"
    },
    "cost_usd": 0.04,
    "duration_ms": 7120
  }
}
```

### Download the generated artifact

The `download_url` is a relative signed path (the control plane generates it without the origin). Prepend only your `BASE_URL` and leave the path and query string byte for byte unchanged. Do not recompute or reorder the query, because any change invalidates the signature. Download it before `expires_at`:

```bash
DOWNLOAD_PATH="$(
  curl --fail-with-body --silent --show-error \
    "$BASE_URL/api/v1/images/generations/$GENERATION_ID" \
    -H "Authorization: Bearer $ENVAI_API_KEY" \
    -H "Accept: application/json" \
  | jq -er '.data.files[0].download_url'
)"

curl --fail-with-body --silent --show-error \
  "$BASE_URL$DOWNLOAD_PATH" \
  -o output.png
```

`GET /api/v1/artifacts/download` validates the URL's query parameters (`generation`, `artifact`, `expires`, and `signature`) and serves the file with `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, and `Cache-Control: no-store`. Modifying any query parameter returns `403 access_denied` (`Invalid signature.`). Once `expires_at` is reached, both `GET /api/v1/images/generations/{record}` and `GET /api/v1/artifacts/download` return `404 not_found`.

## Outbound webhooks, retention, and billing notes

- **Outbound client webhook delivery**: after a generation reaches a terminal state (`succeeded` or `failed`) and its artifacts are stored, the control plane dispatches an outbound HTTP POST to your `webhook_url` while the generation is still inside its 2-hour active window. If an upstream provider webhook is delayed or lost, a scheduled reconciler polls non-terminal attempts and finalizes the generation through the same pipeline. In the current phase, outbound image webhooks are delivered directly to `webhook_url` without an `Envai-Webhook-Signature` header; use `GET /api/v1/images/generations/{record}` with your bearer token whenever your application needs an authenticated read of the terminal status.
- **2-hour retention boundary**: `expires_at` (`created_at + 2 hours`) is immutable and never extended by reads or downloads. After `expires_at`, the purge scheduler hard-deletes the database request graph and reclaims stored objects from private object storage. On deployments with media encryption enabled (`ENVAI_MEDIA_ENCRYPTION_ENABLED=true`), durable records and objects are wrapped with a volatile Redis key whose absolute 2-hour TTL makes remnants undecipherable after expiry (and causes early `404` inaccessibility if Redis loses its volatile state). This retention boundary applies only to Envai-controlled storage; it does not cover copies you download before expiry or data retained by upstream providers under their own policies.
- **Pricing metadata and daily billing aggregates**: `price`, `usage`, and `cost_usd` on image generation status responses are informational provider and routing metadata, not a final customer invoice. When the 2-hour purge deletes the generation graph, per-generation content, payloads, and cost rows are removed completely; only content-free daily aggregates (`media_billing_aggregates`, keyed by `project_id`, `api_key_id`, `admission_day`, `currency`, and `cost_category`) survive for project and company usage reporting (see [Companies, projects, and principals](../concepts/tenancy.md)).
- **Permanent non-content metadata history (verified human sessions only)**: `GET /api/v1/images/generations` and `GET /api/v1/images/history/{record}` expose a project-scoped non-content metadata summary projection (`id`, `project_id`, `model`, `provider`, `status`, `created_at`, `submitted_at`, `completed_at`, `expires_at`, `queue_ms`, `run_ms`, `total_ms`, and live `cost`) for verified human sessions authorized on the live project (`X-Envai-Project-Id`). Project API keys are rejected (`401`), responses carry `Cache-Control: private, no-store`, `cost` is the exact priced `billing_contribution_amount` with a valid currency preserved without truncation, resolved from the active generation graph only while the database clock is before `expires_at` and the generation key is available (`null` after expiry or key loss), and deleting the project or company cuts access immediately and removes the summary rows. The list accepts `created_after` (inclusive) and `created_before` (exclusive) as strict absolute RFC 3339 instants with at most 6 fractional digits, requires `created_after` to be before `created_before` when both are present, uses a canonical base64url cursor holding a strict ISO datetime and canonical `igr_<ulid>`, and defaults `per_page` to 20 with a maximum of 50. Admission acquires the tenant mutation guard (`FOR SHARE` on the project and company) before inserting the request in the same transaction, so admission and a tenant cut (`FOR UPDATE` on company then project) serialize: either admission commits first and the later cut and bounded cleanup remove the summary, or the cut commits first and admission answers `404` without inserting. Updates only update an existing summary while the database clock is before `expires_at` and the tenant is live, so they never recreate a purged summary and never deadlock the request purge, which locks request rows without taking the project lock.

## Related documentation

- [HTTP API reference](../reference/api.md) for all image, artifact, and webhook routes.
- [Models reference](../reference/models.md) for how `GET /api/v1/images/models` differs from `GET /api/v1/models`.
- [Errors reference](../reference/errors.md) for `403`, `404`, `422`, and `429` error responses.
- [Configuration reference](../reference/configuration.md) and [Deployment](../self-hosting/deployment.md) for operator-side image provider credentials, private S3 storage, and media encryption settings.
