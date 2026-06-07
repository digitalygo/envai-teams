<?php

declare(strict_types=1);

namespace App\Services\AI\Base;

use App\Services\AI\Contracts\GeneratesImages;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Helpers\ImageFormatConverter;

abstract class AbstractImageModelDriver extends AbstractModelDriver implements GeneratesImages
{
    public static function capability(): string
    {
        return 'images';
    }

    public function supportsSvgFormat(): bool
    {
        return false;
    }

    /**
     * @return array<int, string>
     */
    public static function supportedRasterFormats(): array
    {
        return ImageFormatConverter::SUPPORTED_RASTER_FORMATS;
    }

    /**
     * Validate input image binary formats are within the supported raster set.
     *
     * For mime-type-hint checks. Actual binary validation for base64 and
     * upload_id inputs happens during normalization via toDataUriArray and
     * toUriArray. For url inputs, validation happens during fetch.
     *
     * @param  InputImageData[]|null  $images
     *
     * @throws ProviderResponseException
     */
    protected function validateInputImageFormats(?array $images): void
    {
        if ($images === null || $images === []) {
            return;
        }

        foreach ($images as $image) {
            $mimeType = $image->mimeType ?? null;
            if ($mimeType === null) {
                continue;
            }

            if (! in_array($mimeType, ImageFormatConverter::SUPPORTED_RASTER_MIME_TYPES, true)) {
                throw new ProviderResponseException(
                    "Input image format '{$mimeType}' is not supported. Supported formats: png, jpeg, webp.",
                    meta: ['field' => 'input_images', 'model' => static::model(), 'mime_type' => $mimeType],
                );
            }
        }
    }

    protected function validateSupportedFields(ImageGenerationRequestData $request): void
    {
        $fields = $this->supportedFields();

        if ($request->inputImages !== null && $request->inputImages !== []) {
            $this->validateInputImageFormats($request->inputImages);
        }

        $requestData = [
            'input_images' => $request->inputImages,
            'resolution' => $request->resolution,
            'dimensions' => $request->dimensions,
            'aspect_ratio' => $request->aspectRatio,
            'format' => $request->format,
            'quality' => $request->quality,
        ];

        $alwaysAcceptedFormats = self::supportedRasterFormats();

        foreach ($requestData as $field => $value) {
            if ($value === null) {
                continue;
            }

            if ($field === 'format' && in_array($value, $alwaysAcceptedFormats, true)) {
                continue;
            }

            if (! in_array($field, $fields, true)) {
                throw new ProviderResponseException(
                    "Field '{$field}' is not supported by model '".static::model()."'.",
                    meta: ['field' => $field, 'model' => static::model()],
                );
            }
        }

        if ($request->format === 'svg' && ! $this->supportsSvgFormat()) {
            throw new ProviderResponseException(
                "Model '".static::model()."' does not support svg format.",
                meta: ['field' => 'format', 'model' => static::model()],
            );
        }
    }
}
