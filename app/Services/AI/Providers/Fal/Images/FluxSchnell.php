<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Fal\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class FluxSchnell extends AbstractFalImageModelDriver
{
    /**
     * @var array<string, array{width: int, height: int}>
     */
    private const array IMAGE_SIZE_PRESETS = [
        'square_hd' => ['width' => 1024, 'height' => 1024],
        'square' => ['width' => 512, 'height' => 512],
        'portrait_4_3' => ['width' => 768, 'height' => 1024],
        'portrait_16_9' => ['width' => 576, 'height' => 1024],
        'landscape_4_3' => ['width' => 1024, 'height' => 768],
        'landscape_16_9' => ['width' => 1024, 'height' => 576],
    ];

    public static function model(): string
    {
        return 'fal/flux/flux-schnell';
    }

    public static function canonicalModel(): string
    {
        return 'flux/flux-schnell';
    }

    public static function upstreamModel(): string
    {
        return 'fal-ai/flux/schnell';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['dimensions', 'format', 'aspect_ratio'];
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
            'format' => 'jpeg',
            'image_size' => 'square_hd',
        ];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool, enum?: array<int, string>, range?: array<int, int>}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'num_inference_steps' => ['type' => 'int', 'default' => 4, 'range' => [1, 12]],
            'seed' => ['type' => 'int', 'default' => null],
            'guidance_scale' => ['type' => 'float', 'default' => 3.5, 'range' => [1, 20]],
            'num_images' => ['type' => 'int', 'default' => 1, 'range' => [1, 4]],
            'enable_safety_checker' => ['type' => 'bool', 'default' => true],
            'acceleration' => ['type' => 'string', 'default' => 'none', 'enum' => ['none', 'regular', 'high']],
        ];
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [
            'prompt' => $request->prompt,
        ];

        $format = $this->resolveFormatValue($request);
        if ($format !== null) {
            $input['output_format'] = $format;
        }

        $input['image_size'] = $this->resolveImageSize($request);

        $settings = $this->mergeModelSettings($request);
        foreach (['num_inference_steps', 'seed', 'guidance_scale', 'num_images', 'enable_safety_checker', 'acceleration'] as $key) {
            if (isset($settings[$key]) && $settings[$key] !== null) {
                $input[$key] = $settings[$key];
            }
        }

        return $input;
    }

    /**
     * @return string|array{width: int, height: int}
     */
    private function resolveImageSize(ImageGenerationRequestData $request): string|array
    {
        if ($request->dimensions !== null) {
            return [
                'width' => $request->dimensions->width,
                'height' => $request->dimensions->height,
            ];
        }

        $preset = $this->defaultValues()['image_size'] ?? 'square_hd';

        if ($request->aspectRatio !== null && $request->aspectRatio !== '' && $request->aspectRatio !== '0') {
            $preset = $this->aspectRatioToPreset($request->aspectRatio);
        }

        return $preset;
    }

    private function aspectRatioToPreset(string $ratio): string
    {
        return match ($ratio) {
            '1:1' => 'square_hd',
            '4:3' => 'landscape_4_3',
            '3:4' => 'portrait_4_3',
            '16:9' => 'landscape_16_9',
            '9:16' => 'portrait_16_9',
            default => 'square_hd',
        };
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
        return true;
    }

    protected function upstreamFormatEnum(): array
    {
        return ['jpeg', 'png'];
    }

    protected function acceptsInputImages(): bool
    {
        return false;
    }

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        $imageCount = count($response->images);
        if ($imageCount === 0) {
            return null;
        }

        $perImageMicros = 5_000;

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
            'flat' => ['key' => 'flat', 'label' => 'Flat rate', 'amount_micros' => 5_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
