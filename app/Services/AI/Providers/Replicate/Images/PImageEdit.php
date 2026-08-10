<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class PImageEdit extends AbstractReplicateImageModelDriver
{
    public static function model(): string
    {
        return 'replicate/prunaai/p-image-edit';
    }

    public static function canonicalModel(): string
    {
        return 'prunaai/p-image-edit';
    }

    public static function provider(): string
    {
        return 'replicate';
    }

    public static function upstreamModel(): string
    {
        return 'prunaai/p-image-edit';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['input_images', 'aspect_ratio'];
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
        return [
            'turbo' => ['type' => 'bool', 'default' => true],
            'replicate_weights' => ['type' => 'string', 'default' => 'default'],
            'seed' => ['type' => 'int', 'default' => null],
            'disable_safety_checker' => ['type' => 'bool', 'default' => true],
        ];
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [
            'prompt' => $request->prompt,
            'aspect_ratio' => $this->resolveAspectRatioValue($request),
        ];

        $images = $this->resolveImageInput($request);
        if ($images !== null && $images !== []) {
            $input['images'] = $images;
        }

        $settings = $this->mergeModelSettings($request);
        if (isset($settings['turbo'])) {
            $input['turbo'] = $settings['turbo'];
        }
        if (isset($settings['replicate_weights'])) {
            $input['replicate_weights'] = $settings['replicate_weights'];
        }
        if (isset($settings['seed'])) {
            $input['seed'] = $settings['seed'];
        }
        if (isset($settings['disable_safety_checker'])) {
            $input['disable_safety_checker'] = $settings['disable_safety_checker'];
        }

        return $input;
    }

    protected function inputImageFieldMode(): string
    {
        return 'multi';
    }

    protected function imageFieldName(): string
    {
        return 'images';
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

        $perImageMicros = 10_000;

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
            'flat' => ['key' => 'flat', 'label' => 'Flat rate', 'amount_micros' => 10_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
