<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class QwenImage extends AbstractReplicateImageModelDriver
{
    public static function model(): string
    {
        return 'replicate/qwen/qwen-image';
    }

    public static function canonicalModel(): string
    {
        return 'qwen/qwen-image';
    }

    public static function provider(): string
    {
        return 'replicate';
    }

    public static function upstreamModel(): string
    {
        return 'qwen/qwen-image';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['input_image', 'aspect_ratio', 'format', 'quality'];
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
            'enhance_prompt' => ['type' => 'bool', 'default' => true],
            'lora_weights' => ['type' => 'string', 'default' => null],
            'replicate_weights' => ['type' => 'string', 'default' => null],
            'lora_scale' => ['type' => 'float', 'default' => 1.0],
            'extra_lora_weights' => ['type' => 'string', 'default' => null],
            'extra_lora_scale' => ['type' => 'float', 'default' => null],
            'strength' => ['type' => 'float', 'default' => 0.9],
            'negative_prompt' => ['type' => 'string', 'default' => ' '],
            'image_size' => ['type' => 'string', 'default' => 'optimize_for_quality'],
            'go_fast' => ['type' => 'bool', 'default' => true],
            'num_inference_steps' => ['type' => 'int', 'default' => 30],
            'guidance' => ['type' => 'float', 'default' => 3.0],
            'seed' => ['type' => 'int', 'default' => null],
            'disable_safety_checker' => ['type' => 'bool', 'default' => true],
        ];
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [
            'prompt' => $request->prompt,
            'output_format' => $this->resolveFormatValue($request),
            'output_quality' => $this->resolveQualityValue($request),
            'aspect_ratio' => $this->resolveAspectRatioValue($request),
        ];

        $image = $this->resolveImageInput($request);
        if ($image !== null && $image !== '') {
            $input['image'] = $image;
        }

        $settings = $this->mergeModelSettings($request);
        $mappableSettings = [
            'enhance_prompt', 'lora_weights', 'replicate_weights', 'lora_scale',
            'extra_lora_weights', 'extra_lora_scale', 'strength', 'negative_prompt',
            'image_size', 'go_fast', 'num_inference_steps', 'guidance', 'seed',
            'disable_safety_checker',
        ];

        foreach ($mappableSettings as $key) {
            if (array_key_exists($key, $settings) && $settings[$key] !== null) {
                $input[$key] = $settings[$key];
            }
        }

        return $input;
    }

    protected function inputImageFieldMode(): string
    {
        return 'single';
    }

    protected function imageFieldName(): string
    {
        return 'image';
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

        $perImageMicros = 25_000;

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
            'flat' => ['key' => 'flat', 'label' => 'Flat rate', 'amount_micros' => 25_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
