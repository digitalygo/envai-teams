<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

use App\Models\ImageUploadRecord;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\UploadRehydrationException;
use Illuminate\Support\Facades\Storage;

final readonly class DtoRehydrationHelper
{
    /**
     * @param  array<string, mixed>  $requestPayload
     * @param  array<string, mixed>  $effectivePayload
     * @param  list<string>|null  $providers
     */
    public function buildDto(
        string $canonicalModel,
        array $requestPayload,
        array $effectivePayload,
        ?array $providers,
    ): ImageGenerationRequestData {
        $dimensions = null;
        if (isset($effectivePayload['dimensions']) && is_array($effectivePayload['dimensions'])) {
            $dimensions = new ImageDimensionsData(
                width: (int) ($effectivePayload['dimensions']['width'] ?? 0),
                height: (int) ($effectivePayload['dimensions']['height'] ?? 0),
            );
        }

        $inputImages = null;
        $rawImages = $effectivePayload['input_images'] ?? $requestPayload['input_images'] ?? null;
        if (is_array($rawImages) && $rawImages !== []) {
            $inputImages = [];
            foreach ($rawImages as $img) {
                if (! is_array($img)) {
                    continue;
                }

                $typeStr = (string) ($img['type'] ?? 'url');
                $type = InputImageType::tryFrom($typeStr) ?? InputImageType::Url;
                $payload = (string) ($img['payload'] ?? '');

                if ($type === InputImageType::UploadId && $payload !== '') {
                    $inputImages[] = $this->resolveUploadImage($payload, $img);

                    continue;
                }

                $inputImages[] = new InputImageData(
                    type: $type,
                    payload: $payload,
                    reference: isset($img['reference']) ? (string) $img['reference'] : null,
                    mimeType: isset($img['mime_type']) ? (string) $img['mime_type'] : null,
                );
            }
        }

        $inputImage = $this->rehydrateSingularImageField($requestPayload, $effectivePayload, 'input_image');
        $maskImage = $this->rehydrateSingularImageField($requestPayload, $effectivePayload, 'mask_image');
        $objectsImage = $this->rehydrateSingularImageField($requestPayload, $effectivePayload, 'objects_image');

        return new ImageGenerationRequestData(
            model: $canonicalModel,
            prompt: $effectivePayload['prompt'] ?? ($requestPayload['prompt'] ?? ''),
            webhookUrl: $requestPayload['webhook_url'] ?? '',
            inputImages: $inputImages,
            inputImage: $inputImage,
            maskImage: $maskImage,
            objectsImage: $objectsImage,
            resolution: $effectivePayload['resolution'] ?? null,
            dimensions: $dimensions,
            aspectRatio: $effectivePayload['aspect_ratio'] ?? ($requestPayload['aspect_ratio'] ?? null),
            format: $effectivePayload['format'] ?? ($requestPayload['format'] ?? null),
            quality: isset($effectivePayload['quality']) ? (int) $effectivePayload['quality'] : null,
            modelSettings: $effectivePayload['model_settings'] ?? ($requestPayload['model_settings'] ?? null),
            providers: $providers,
        );
    }

    /**
     * @param  array<string, mixed>  $requestPayload
     * @param  array<string, mixed>  $effectivePayload
     */
    private function rehydrateSingularImageField(array $requestPayload, array $effectivePayload, string $fieldName): ?InputImageData
    {
        $img = $effectivePayload[$fieldName] ?? $requestPayload[$fieldName] ?? null;
        if (! is_array($img) || $img === []) {
            return null;
        }

        $typeStr = (string) ($img['type'] ?? 'url');
        $type = InputImageType::tryFrom($typeStr) ?? InputImageType::Url;
        $payload = (string) ($img['payload'] ?? '');

        if ($type === InputImageType::UploadId && $payload !== '') {
            return $this->resolveUploadImage($payload, $img);
        }

        return new InputImageData(
            type: $type,
            payload: $payload,
            reference: isset($img['reference']) ? (string) $img['reference'] : null,
            mimeType: isset($img['mime_type']) ? (string) $img['mime_type'] : null,
        );
    }

    /**
     * @param  array<string, mixed>  $img
     */
    private function resolveUploadImage(string $uploadId, array $img): InputImageData
    {
        $upload = ImageUploadRecord::query()->find($uploadId);
        if ($upload === null) {
            throw new UploadRehydrationException(
                "Upload record {$uploadId} not found.",
                uploadId: $uploadId,
                reasonCode: 'upload_unavailable',
            );
        }

        if ($upload->isExpired()) {
            throw new UploadRehydrationException(
                "Upload record {$uploadId} has expired.",
                uploadId: $uploadId,
                reasonCode: 'upload_expired',
            );
        }

        $disk = Storage::disk($upload->disk);
        $content = $disk->get($upload->file_path);

        if ($content === null) {
            throw new UploadRehydrationException(
                "Upload file for {$uploadId} is no longer available.",
                uploadId: $uploadId,
                reasonCode: 'upload_unavailable',
            );
        }

        return new InputImageData(
            type: InputImageType::Base64,
            payload: base64_encode($content),
            reference: isset($img['reference']) ? (string) $img['reference'] : null,
            mimeType: isset($img['mime_type']) ? (string) $img['mime_type'] : $upload->mime_type,
            uploadId: $uploadId,
        );
    }
}
