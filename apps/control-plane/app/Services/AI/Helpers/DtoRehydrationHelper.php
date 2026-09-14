<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

use App\Models\ImageUploadRecord;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\UploadRehydrationException;
use App\Services\Media\StagedUploadService;
use App\Services\Media\UploadContentReader;
use Throwable;

final readonly class DtoRehydrationHelper
{
    public function __construct(
        private UploadContentReader $uploadReader,
        private StagedUploadService $stagedUploads,
    ) {}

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
        string $requestId,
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
                    $inputImages[] = $this->resolveUploadImage($payload, $img, $requestId);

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

        $inputImage = $this->rehydrateSingularImageField($requestPayload, $effectivePayload, 'input_image', $requestId);
        $maskImage = $this->rehydrateSingularImageField($requestPayload, $effectivePayload, 'mask_image', $requestId);
        $objectsImage = $this->rehydrateSingularImageField($requestPayload, $effectivePayload, 'objects_image', $requestId);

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
    private function rehydrateSingularImageField(array $requestPayload, array $effectivePayload, string $fieldName, string $requestId): ?InputImageData
    {
        $img = $effectivePayload[$fieldName] ?? $requestPayload[$fieldName] ?? null;
        if (! is_array($img) || $img === []) {
            return null;
        }

        $typeStr = (string) ($img['type'] ?? 'url');
        $type = InputImageType::tryFrom($typeStr) ?? InputImageType::Url;
        $payload = (string) ($img['payload'] ?? '');

        if ($type === InputImageType::UploadId && $payload !== '') {
            return $this->resolveUploadImage($payload, $img, $requestId);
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
    private function resolveUploadImage(string $uploadId, array $img, string $requestId): InputImageData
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

        if ((string) $upload->request_id !== $requestId) {
            throw new UploadRehydrationException(
                "Upload record {$uploadId} is not bound to this generation.",
                uploadId: $uploadId,
                reasonCode: 'upload_unavailable',
            );
        }

        try {
            $generationKey = is_array($upload->encryption_envelope)
                ? $this->stagedUploads->getGenerationKey($requestId)
                : null;
            $content = $this->uploadReader->read($upload, $requestId, $generationKey);
        } catch (UploadRehydrationException $e) {
            throw $e;
        } catch (Throwable $e) {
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
