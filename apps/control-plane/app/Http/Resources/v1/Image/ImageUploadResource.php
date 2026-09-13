<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Image;

use App\Models\ImageUploadRecord;
use App\Services\Media\StagedUploadService;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;
use RuntimeException;
use Throwable;

final class ImageUploadResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        $upload = $this->resource;

        return [
            'id' => (string) $upload->getKey(),
            'mime_type' => $upload->mime_type,
            'size' => $upload->size,
            'original_filename' => $this->originalFilename($upload),
            'expires_at' => $upload->expires_at?->toIso8601String(),
            'created_at' => $upload->created_at?->toIso8601String(),
        ];
    }

    private function originalFilename(ImageUploadRecord $upload): string
    {
        $envelope = $upload->encryption_envelope;
        $encrypted = is_array($envelope) && is_string($envelope['filename'] ?? null);

        if (! $encrypted) {
            return (string) $upload->original_filename;
        }

        try {
            $service = app(StagedUploadService::class);

            return $service->decryptFilename($upload, $service->getStagingKey((string) $upload->getKey()));
        } catch (Throwable $exception) {
            throw new RuntimeException('Upload metadata is unavailable.', 0, $exception);
        }
    }

    public function toResponse($request)
    {
        return parent::toResponse($request)->setStatusCode(201);
    }
}
