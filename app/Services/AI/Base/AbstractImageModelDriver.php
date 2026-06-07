<?php

declare(strict_types=1);

namespace App\Services\AI\Base;

use App\Services\AI\Contracts\GeneratesImages;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Helpers\ImageFormatConverter;

abstract class AbstractImageModelDriver extends AbstractModelDriver implements GeneratesImages
{
    /**
     * Common aspect ratios ordered by frequency of use. Each entry is
     * [label, width/height ratio, tolerance for matching].
     *
     * @var array<int, array{string, float, float}>
     */
    protected const COMMON_ASPECT_RATIOS = [
        ['1:1', 1.0, 0.05],
        ['4:3', 1.3333, 0.08],
        ['3:2', 1.5, 0.08],
        ['16:9', 1.7778, 0.08],
        ['2:3', 0.6667, 0.08],
        ['3:4', 0.75, 0.08],
        ['9:16', 0.5625, 0.08],
        ['21:9', 2.3333, 0.1],
        ['9:21', 0.4286, 0.1],
    ];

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

    /**
     * Derive the nearest supported aspect ratio from given dimensions.
     * Falls back to '1:1' if no reasonable match found.
     *
     * @param  array<int, string>  $supportedRatios
     */
    protected function deriveAspectRatioFromDimensions(ImageDimensionsData $dims, array $supportedRatios): string
    {
        if ($dims->height <= 0 || $dims->width <= 0) {
            return '1:1';
        }

        $ratio = (float) $dims->width / (float) $dims->height;

        $best = '1:1';
        $bestDistance = INF;
        $supportedFloats = [];

        foreach ($supportedRatios as $label) {
            $parts = explode(':', $label);
            if (count($parts) !== 2) {
                continue;
            }

            $wr = is_numeric($parts[0]) ? (float) $parts[0] : 0;
            $hr = is_numeric($parts[1]) ? (float) $parts[1] : 0;
            if ($hr <= 0) {
                continue;
            }

            $supportedFloats[$label] = $wr / $hr;
        }

        $threshold = 1.2;

        foreach ($supportedFloats as $label => $supportedRatio) {
            $distance = $ratio > 0 ? abs($supportedRatio - $ratio) / $ratio : INF;
            if ($distance < $threshold && $distance < $bestDistance) {
                $bestDistance = $distance;
                $best = $label;
            }
        }

        return $best;
    }

    protected function validateSupportedFields(ImageGenerationRequestData $request): void
    {
        $fields = $this->supportedFields();

        if ($request->inputImages !== null && $request->inputImages !== []) {
            $this->validateInputImageFormats($request->inputImages);
        }

        $singularImages = [];
        if ($request->inputImage !== null) {
            $singularImages[] = $request->inputImage;
        }
        if ($request->maskImage !== null) {
            $singularImages[] = $request->maskImage;
        }
        if ($request->objectsImage !== null) {
            $singularImages[] = $request->objectsImage;
        }
        if ($singularImages !== []) {
            $this->validateInputImageFormats($singularImages);
        }

        $requestData = [
            'input_images' => $request->inputImages,
            'input_image' => $request->inputImage,
            'mask_image' => $request->maskImage,
            'objects_image' => $request->objectsImage,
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
                if ($this->deterministicAdaptationPath($field) === null) {
                    throw new ProviderResponseException(
                        "Field '{$field}' is not supported by model '".static::model()."'.",
                        meta: ['field' => $field, 'model' => static::model()],
                    );
                }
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
