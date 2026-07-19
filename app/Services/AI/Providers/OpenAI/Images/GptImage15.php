<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\OpenAI\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class GptImage15 extends AbstractOpenAIImageModelDriver
{
    public static function model(): string
    {
        return 'openai/openai/gpt-image-1.5';
    }

    public static function canonicalModel(): string
    {
        return 'openai/gpt-image-1.5';
    }

    public static function provider(): string
    {
        return 'openai';
    }

    public static function upstreamModel(): string
    {
        return 'gpt-image-1.5';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['input_images', 'aspect_ratio', 'format', 'quality'];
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
            'format' => 'png',
            'quality' => 80,
        ];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'quality_mode' => ['type' => 'string', 'default' => 'auto', 'enum' => ['low', 'medium', 'high', 'auto']],
            'background' => ['type' => 'string', 'default' => 'auto', 'enum' => ['transparent', 'opaque', 'auto']],
            'input_fidelity' => ['type' => 'string', 'default' => 'low', 'enum' => ['high', 'low']],
            'moderation' => ['type' => 'string', 'default' => 'auto', 'enum' => ['auto', 'low']],
            'number_of_images' => ['type' => 'int', 'default' => 1, 'range' => [1, 10]],
        ];
    }

    /**
     * @return array<int, string>
     */
    protected function openAiFormatValues(): array
    {
        return ['png', 'jpeg', 'webp'];
    }

    protected function inputImageFieldMode(): string
    {
        return 'multi';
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
        return true;
    }

    protected function supportsResolution(): bool
    {
        return false;
    }

    protected function supportsResolutionAsQualityMode(): bool
    {
        return true;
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

        $qualityMode = $record->effective_payload['model_settings']['quality_mode'] ?? 'high';
        $effectiveSize = $this->resolveEffectiveSizeFromRecord($record);

        $sizeBucket = in_array($effectiveSize, ['1536x1024', '1024x1536'], true) ? 'non_square' : 'square';

        $perImageMicros = match ($sizeBucket) {
            'square' => match ($qualityMode) {
                'low' => 9_000,
                'medium' => 34_000,
                'high' => 133_000,
                'auto' => 133_000,
                default => null,
            },
            'non_square' => match ($qualityMode) {
                'low' => 13_000,
                'medium' => 50_000,
                'high' => 200_000,
                'auto' => 200_000,
                default => null,
            },
        };

        if ($perImageMicros === null) {
            return null;
        }

        return new PriceData(
            amountMicros: $perImageMicros * $imageCount,
            currency: 'USD',
            source: 'openai_direct',
            breakdown: [
                'per_image_micros' => $perImageMicros,
                'image_count' => $imageCount,
                'quality_mode' => $qualityMode,
                'size' => $effectiveSize,
                'auto_policy' => $qualityMode === 'auto' ? 'auto_treated_as_high' : null,
            ],
        );
    }

    /**
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [
            'quality_low_square' => ['key' => 'quality_low_square', 'label' => 'Low quality, square', 'amount_micros' => 9_000, 'currency' => 'USD', 'source' => 'openai_direct'],
            'quality_medium_square' => ['key' => 'quality_medium_square', 'label' => 'Medium quality, square', 'amount_micros' => 34_000, 'currency' => 'USD', 'source' => 'openai_direct'],
            'quality_high_square' => ['key' => 'quality_high_square', 'label' => 'High quality, square', 'amount_micros' => 133_000, 'currency' => 'USD', 'source' => 'openai_direct'],
            'quality_auto_square' => ['key' => 'quality_auto_square', 'label' => 'Auto quality, square', 'amount_micros' => 133_000, 'currency' => 'USD', 'source' => 'openai_direct'],
            'quality_low_non_square' => ['key' => 'quality_low_non_square', 'label' => 'Low quality, non-square', 'amount_micros' => 13_000, 'currency' => 'USD', 'source' => 'openai_direct'],
            'quality_medium_non_square' => ['key' => 'quality_medium_non_square', 'label' => 'Medium quality, non-square', 'amount_micros' => 50_000, 'currency' => 'USD', 'source' => 'openai_direct'],
            'quality_high_non_square' => ['key' => 'quality_high_non_square', 'label' => 'High quality, non-square', 'amount_micros' => 200_000, 'currency' => 'USD', 'source' => 'openai_direct'],
            'quality_auto_non_square' => ['key' => 'quality_auto_non_square', 'label' => 'Auto quality, non-square', 'amount_micros' => 200_000, 'currency' => 'USD', 'source' => 'openai_direct'],
        ];
    }
}
