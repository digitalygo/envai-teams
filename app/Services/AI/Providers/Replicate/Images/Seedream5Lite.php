<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class Seedream5Lite extends AbstractReplicateImageModelDriver
{
    public static function model(): string
    {
        return 'replicate/bytedance/seedream-5-lite';
    }

    public static function canonicalModel(): string
    {
        return 'bytedance/seedream-5-lite';
    }

    public static function provider(): string
    {
        return 'replicate';
    }

    public static function upstreamModel(): string
    {
        return 'bytedance/seedream-5-lite';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['input_images', 'resolution', 'aspect_ratio', 'format'];
    }

    /**
     * @return array<int, string>
     */
    public function requiredFields(): array
    {
        return [];
    }

    /**
     * @return array<int, string>
     */
    protected function resolutionTiers(): array
    {
        return ['2', '3'];
    }

    /**
     * @return array<string, string>
     */
    protected function resolutionMap(): array
    {
        return [
            '2k' => '2K',
            '3k' => '3K',
        ];
    }

    /**
     * @return array<string, mixed>
     */
    public function defaultValues(): array
    {
        return [
            'resolution' => '3K',
            'format' => 'png',
        ];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'sequential_image_generation' => ['type' => 'string', 'default' => 'disabled'],
            'max_images' => ['type' => 'int', 'default' => 1],
        ];
    }

    protected function resolveUpstreamFormatValue(ImageGenerationRequestData $request): ?string
    {
        $resolved = $this->resolveFormatValue($request);

        if ($resolved === 'webp') {
            return $this->defaultValues()['format'] ?? 'png';
        }

        if ($resolved === 'jpg') {
            return 'jpeg';
        }

        return $resolved;
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [
            'prompt' => $request->prompt,
            'output_format' => $this->resolveUpstreamFormatValue($request),
            'aspect_ratio' => $this->resolveAspectRatioValue($request),
        ];

        $resolvedResolution = $this->resolveResolutionValue($request);
        if ($resolvedResolution !== null) {
            $input['size'] = $resolvedResolution;
        }

        $images = $this->resolveImageInput($request);
        if ($images !== null && $images !== []) {
            $input['image_input'] = $images;
        }

        $settings = $this->mergeModelSettings($request);
        if (isset($settings['sequential_image_generation'])) {
            $input['sequential_image_generation'] = $settings['sequential_image_generation'];
        }
        if (isset($settings['max_images'])) {
            $input['max_images'] = $settings['max_images'];
        }

        return $input;
    }

    protected function inputImageFieldMode(): string
    {
        return 'multi';
    }

    protected function imageFieldName(): string
    {
        return 'image_input';
    }

    protected function supportsAspectRatio(): bool
    {
        return true;
    }

    protected function supportsFormat(): bool
    {
        return true;
    }

    protected function supportsQuality(): bool
    {
        return false;
    }

    protected function supportsResolution(): bool
    {
        return true;
    }

    protected function supportsDimensions(): bool
    {
        return false;
    }

    protected function supportsMatchInputImageAspectRatio(): bool
    {
        return true;
    }

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        $imageCount = count($response->images);
        if ($imageCount === 0) {
            return null;
        }

        $perImageMicros = 35_000;

        return new PriceData(
            amountMicros: $perImageMicros * $imageCount,
            currency: 'USD',
            source: 'calculated',
            breakdown: [
                'per_image_micros' => $perImageMicros,
                'image_count' => $imageCount,
            ],
        );
    }

    /**
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [
            'flat' => ['key' => 'flat', 'label' => 'Flat rate', 'amount_micros' => 35_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
