<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Image;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ImageUploadResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'id' => (string) $this->resource->getKey(),
            'mime_type' => $this->resource->mime_type,
            'size' => $this->resource->size,
            'original_filename' => $this->resource->original_filename,
            'expires_at' => $this->resource->expires_at?->toIso8601String(),
            'created_at' => $this->resource->created_at?->toIso8601String(),
        ];
    }
}
