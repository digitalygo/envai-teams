<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Vertex\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class NanoBananaPro extends AbstractVertexImageModelDriver
{
    public static function model(): string
    {
        return 'vertex/google/nano-banana-pro';
    }

    public static function canonicalModel(): string
    {
        return 'google/nano-banana-pro';
    }

    public static function provider(): string
    {
        return 'vertex';
    }

    public static function upstreamModel(): string
    {
        return 'gemini-3-pro-image-preview';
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
     * @return array<string, mixed>
     */
    public function defaultValues(): array
    {
        return [
            'resolution' => '2K',
            'format' => 'png',
        ];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool}>
     */
    public function modelSettingsSchema(): array
    {
        return [];
    }

    /**
     * @return array<int, string>
     */
    protected function allowedAspectRatios(): array
    {
        return ['1:1', '2:3', '3:2', '3:4', '4:3', '4:5', '5:4', '9:16', '16:9', '21:9'];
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

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        $imageCount = count($response->images);
        if ($imageCount === 0) {
            return null;
        }

        $resolution = $record->effective_payload['resolution'] ?? '2k';

        $perImageMicros = match ($resolution) {
            '1k', '2k' => 150_000,
            '4k' => 300_000,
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
            'resolution_1k_2k' => ['key' => 'resolution_1k_2k', 'label' => '1K-2K resolution', 'amount_micros' => 150_000, 'currency' => 'USD', 'source' => 'calculated'],
            'resolution_4k' => ['key' => 'resolution_4k', 'label' => '4K resolution', 'amount_micros' => 300_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
