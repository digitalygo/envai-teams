<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class FluxKontextMax extends AbstractReplicateImageModelDriver
{
    public static function model(): string
    {
        return 'replicate/black-forest-labs/flux-kontext-max';
    }

    public static function canonicalModel(): string
    {
        return 'flux/flux-kontext';
    }

    public static function provider(): string
    {
        return 'replicate';
    }

    public static function upstreamModel(): string
    {
        return 'black-forest-labs/flux-kontext-max';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['input_image', 'aspect_ratio', 'format'];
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
            'format' => 'png',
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

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'safety_tolerance' => ['type' => 'int', 'default' => 6],
            'prompt_upsampling' => ['type' => 'bool', 'default' => true],
        ];
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [
            'prompt' => $request->prompt,
            'output_format' => $this->resolveUpstreamFormatValue($request),
            'aspect_ratio' => $this->resolveAspectRatioValue($request),
        ];

        $image = $this->resolveImageInput($request);
        if ($image !== null && $image !== '') {
            $input['input_image'] = $image;
        }

        $settings = $this->mergeModelSettings($request);
        if (isset($settings['safety_tolerance'])) {
            $input['safety_tolerance'] = $settings['safety_tolerance'];
        }
        if (isset($settings['prompt_upsampling'])) {
            $input['prompt_upsampling'] = $settings['prompt_upsampling'];
        }

        return $input;
    }

    protected function inputImageFieldMode(): string
    {
        return 'single';
    }

    protected function imageFieldName(): string
    {
        return 'input_image';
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

        $perImageMicros = 80_000;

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
            'flat' => ['key' => 'flat', 'label' => 'Flat rate', 'amount_micros' => 80_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
