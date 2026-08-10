<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class RecraftV4Pro extends AbstractReplicateImageModelDriver
{
    public static function model(): string
    {
        return 'replicate/recraft-ai/recraft-v4-pro';
    }

    public static function canonicalModel(): string
    {
        return 'recraft-ai/recraft-v4-pro';
    }

    public static function provider(): string
    {
        return 'replicate';
    }

    public static function upstreamModel(): string
    {
        return 'recraft-ai/recraft-v4-pro';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['aspect_ratio'];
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
        return [];
    }

    /**
     * @return array<string, string>
     */
    protected function resolutionMap(): array
    {
        return [];
    }

    /**
     * @return array<string, mixed>
     */
    public function defaultValues(): array
    {
        return [];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool}>
     */
    public function modelSettingsSchema(): array
    {
        return [];
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        return [
            'prompt' => $request->prompt,
            'aspect_ratio' => $this->resolveAspectRatioValue($request),
        ];
    }

    protected function inputImageFieldMode(): string
    {
        return 'none';
    }

    protected function imageFieldName(): string
    {
        return '';
    }

    protected function supportsAspectRatio(): bool
    {
        return true;
    }

    protected function supportsFormat(): bool
    {
        return false;
    }

    protected function supportsQuality(): bool
    {
        return false;
    }

    protected function supportsResolution(): bool
    {
        return false;
    }

    protected function supportsDimensions(): bool
    {
        return false;
    }

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        $imageCount = count($response->images);
        if ($imageCount === 0) {
            return null;
        }

        $perImageMicros = 250_000;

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
            'flat' => ['key' => 'flat', 'label' => 'Flat rate', 'amount_micros' => 250_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
