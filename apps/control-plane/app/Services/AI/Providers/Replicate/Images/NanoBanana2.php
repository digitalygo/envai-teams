<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class NanoBanana2 extends AbstractReplicateImageModelDriver
{
    public static function model(): string
    {
        return 'replicate/google/nano-banana-2';
    }

    public static function canonicalModel(): string
    {
        return 'google/nano-banana-2';
    }

    public static function provider(): string
    {
        return 'replicate';
    }

    public static function upstreamModel(): string
    {
        return 'google/nano-banana-2';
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
        return ['1', '2', '4'];
    }

    /**
     * @return array<string, string>
     */
    protected function resolutionMap(): array
    {
        return [
            '1k' => '1K',
            '2k' => '2K',
            '4k' => '4K',
        ];
    }

    /**
     * @return array<string, mixed>
     */
    public function defaultValues(): array
    {
        return [
            'resolution' => '1K',
            'format' => 'jpg',
        ];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'google_search' => ['type' => 'bool', 'default' => false],
            'image_search' => ['type' => 'bool', 'default' => false],
        ];
    }

    protected function resolveUpstreamFormatValue(ImageGenerationRequestData $request): ?string
    {
        $resolved = $this->resolveFormatValue($request);

        if ($resolved === 'webp') {
            return $this->defaultValues()['format'] ?? 'jpg';
        }

        return $resolved;
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [
            'prompt' => $request->prompt,
            'output_format' => $this->resolveUpstreamFormatValue($request),
        ];

        $input['aspect_ratio'] = $this->resolveAspectRatioValue($request);
        $resolvedResolution = $this->resolveResolutionValue($request);
        if ($resolvedResolution !== null) {
            $input['resolution'] = $resolvedResolution;
        }

        $images = $this->resolveImageInput($request);
        if ($images !== null && $images !== []) {
            $input['image_input'] = $images;
        }

        $settings = $this->mergeModelSettings($request);
        if (isset($settings['google_search'])) {
            $input['google_search'] = $settings['google_search'];
        }
        if (isset($settings['image_search'])) {
            $input['image_search'] = $settings['image_search'];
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

        $resolution = $record->effective_payload['resolution'] ?? '1k';

        $perImageMicros = match ($resolution) {
            '1k' => 67_000,
            '2k' => 101_000,
            '4k' => 151_000,
            default => null,
        };

        if ($perImageMicros === null) {
            return null;
        }

        return new PriceData(
            amountMicros: $perImageMicros * $imageCount,
            currency: 'USD',
            source: 'calculated',
            breakdown: [
                'per_image_micros' => $perImageMicros,
                'image_count' => $imageCount,
                'resolution' => $resolution,
            ],
        );
    }

    /**
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [
            'resolution_1k' => ['key' => 'resolution_1k', 'label' => '1K resolution', 'amount_micros' => 67_000, 'currency' => 'USD', 'source' => 'calculated'],
            'resolution_2k' => ['key' => 'resolution_2k', 'label' => '2K resolution', 'amount_micros' => 101_000, 'currency' => 'USD', 'source' => 'calculated'],
            'resolution_4k' => ['key' => 'resolution_4k', 'label' => '4K resolution', 'amount_micros' => 151_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
