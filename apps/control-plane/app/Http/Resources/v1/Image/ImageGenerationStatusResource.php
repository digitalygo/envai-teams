<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Image;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;
use Illuminate\Support\Facades\URL;

final class ImageGenerationStatusResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        $data = [
            'id' => (string) $this->resource->getKey(),
            'status' => $this->resource->status,
            'provider' => $this->resource->provider,
            'initial_provider' => $this->resource->initial_provider,
            'routed' => $this->resource->routed,
            'model' => $this->resource->model,
            'created_at' => $this->resource->created_at?->toIso8601String(),
            'submitted_at' => $this->resource->submitted_at?->toIso8601String(),
            'completed_at' => $this->resource->completed_at?->toIso8601String(),
            'expires_at' => $this->resource->expires_at?->toIso8601String(),
        ];

        if ($this->resource->result_payload !== null && $this->resource->result_payload !== []) {
            $data['result'] = $this->resource->result_payload;
        }

        if ($this->resource->error_payload !== null && $this->resource->error_payload !== []) {
            $data['error'] = $this->resource->error_payload;
        }

        if ($this->resource->result_files !== null && $this->resource->result_files !== []) {
            $data['files'] = $this->signFileDownloadUrls($this->resource->result_files);
        }

        if ($this->resource->price_amount_micros !== null) {
            $data['price'] = [
                'amount' => number_format((int) $this->resource->price_amount_micros / 1_000_000, 6, '.', ''),
                'currency' => $this->resource->price_currency,
                'source' => $this->resource->price_source,
            ];
        }

        if ($this->resource->usage !== null) {
            $data['usage'] = $this->resource->usage;
        }

        if ($this->resource->cost_usd !== null) {
            $data['cost_usd'] = (float) round((float) $this->resource->cost_usd, 8);
        }

        if ($this->resource->duration_ms !== null) {
            $data['duration_ms'] = $this->resource->duration_ms;
        }

        return $data;
    }

    /**
     * Sign download URLs fresh on every status read: signatures in the
     * persisted result_files payload go stale, while a freshly signed,
     * origin-relative URL is signature-authorized and does not depend on the
     * public storage symlink or APP_URL. Internal consumers (the
     * execution-plane gateway) resolve it against their configured origin.
     *
     * The underlying model attribute is never mutated: entries are copied
     * before the download_url key is added or overridden.
     *
     * @param  array<int, mixed>  $files
     * @return array<int, mixed>
     */
    private function signFileDownloadUrls(array $files): array
    {
        return array_map(function (mixed $file): mixed {
            if (! is_array($file)) {
                return $file;
            }

            $signed = $file;
            $path = $file['path'] ?? null;

            if (is_string($path) && $path !== '') {
                $signed['download_url'] = URL::temporarySignedRoute(
                    'artifacts.download',
                    now()->addDay(),
                    ['path' => $path],
                    absolute: false,
                );
            }

            return $signed;
        }, $files);
    }
}
