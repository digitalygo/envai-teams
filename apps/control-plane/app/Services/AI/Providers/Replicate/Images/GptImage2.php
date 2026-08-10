<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class GptImage2 extends AbstractReplicateImageModelDriver
{
    /**
     * @var array<int, string>
     */
    private const SUPPORTED_ASPECT_RATIOS = ['1:1', '3:2', '2:3'];

    public static function model(): string
    {
        return 'replicate/openai/gpt-image-2';
    }

    public static function canonicalModel(): string
    {
        return 'openai/gpt-image-2';
    }

    public static function provider(): string
    {
        return 'replicate';
    }

    public static function upstreamModel(): string
    {
        return 'openai/gpt-image-2';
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
        return [
            'format' => 'webp',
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
            'background' => ['type' => 'string', 'default' => 'auto', 'enum' => ['auto', 'opaque']],
            'moderation' => ['type' => 'string', 'default' => 'auto', 'enum' => ['auto', 'low']],
            'number_of_images' => ['type' => 'int', 'default' => 1, 'range' => [1, 10]],
        ];
    }

    protected function resolveUpstreamFormatValue(ImageGenerationRequestData $request): ?string
    {
        $resolved = $this->resolveFormatValue($request);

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
            'output_compression' => $this->resolveQualityValue($request),
            'aspect_ratio' => $this->resolveAspectRatioValue($request),
        ];

        $images = $this->resolveImageInput($request);
        if ($images !== null && $images !== []) {
            $input['input_images'] = $images;
        }

        $settings = $this->mergeModelSettings($request);
        if (isset($settings['quality_mode'])) {
            $input['quality'] = $settings['quality_mode'];
        }
        if (isset($settings['background'])) {
            $input['background'] = $settings['background'];
        }
        if (isset($settings['moderation'])) {
            $input['moderation'] = $settings['moderation'];
        }
        if (isset($settings['number_of_images'])) {
            $input['number_of_images'] = $settings['number_of_images'];
        }

        return $input;
    }

    protected function inputImageFieldMode(): string
    {
        return 'multi';
    }

    protected function imageFieldName(): string
    {
        return 'input_images';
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

    protected function resolveAspectRatioValue(ImageGenerationRequestData $request): string
    {
        $ratio = $request->aspectRatio ?? self::DEFAULT_ASPECT_FALLBACK;

        if (! in_array($ratio, self::SUPPORTED_ASPECT_RATIOS, true)) {
            return self::DEFAULT_ASPECT_FALLBACK;
        }

        return $ratio;
    }

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        $imageCount = count($response->images);
        if ($imageCount === 0) {
            return null;
        }

        $qualityMode = $record->effective_payload['model_settings']['quality_mode'] ?? 'auto';

        $perImageMicros = match ($qualityMode) {
            'auto' => 128_000,
            'low' => 12_000,
            'medium' => 47_000,
            'high' => 128_000,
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
                'quality_mode' => $qualityMode,
            ],
        );
    }

    /**
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [
            'quality_low' => ['key' => 'quality_low', 'label' => 'Low quality', 'amount_micros' => 12_000, 'currency' => 'USD', 'source' => 'calculated'],
            'quality_medium' => ['key' => 'quality_medium', 'label' => 'Medium quality', 'amount_micros' => 47_000, 'currency' => 'USD', 'source' => 'calculated'],
            'quality_high' => ['key' => 'quality_high', 'label' => 'High quality', 'amount_micros' => 128_000, 'currency' => 'USD', 'source' => 'calculated'],
            'quality_auto' => ['key' => 'quality_auto', 'label' => 'Auto quality', 'amount_micros' => 128_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
