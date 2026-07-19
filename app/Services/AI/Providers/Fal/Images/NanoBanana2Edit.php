<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Fal\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class NanoBanana2Edit extends AbstractFalImageModelDriver
{
    public static function model(): string
    {
        return 'fal/google/nano-banana-2-edit';
    }

    public static function canonicalModel(): string
    {
        return 'google/nano-banana-2';
    }

    public static function upstreamModel(): string
    {
        return 'fal-ai/nano-banana-2/edit';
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
        return ['input_images'];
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
            'format' => 'png',
            'aspect_ratio' => '1:1',
        ];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool, enum?: array<int, string>, range?: array<int, int>}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'num_images' => ['type' => 'int', 'default' => 1, 'range' => [1, 4]],
            'seed' => ['type' => 'int', 'default' => null],
            'safety_tolerance' => ['type' => 'string', 'default' => '4', 'enum' => ['1', '2', '3', '4', '5', '6']],
            'system_prompt' => ['type' => 'string', 'default' => ''],
            'limit_generations' => ['type' => 'bool', 'default' => true],
            'enable_web_search' => ['type' => 'bool', 'default' => false],
            'thinking_level' => ['type' => 'string', 'default' => null, 'enum' => ['minimal', 'high']],
        ];
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [
            'prompt' => $request->prompt,
            'output_format' => $this->resolveFormatValue($request),
        ];

        $resolvedResolution = $this->resolveResolutionValue($request);
        if ($resolvedResolution !== null) {
            $input['resolution'] = $resolvedResolution;
        }

        $input['aspect_ratio'] = $this->resolveAspectRatioValue($request);

        $imageUrls = $this->imageInputNormalizer->toDataUriArray($request->inputImages ?? []);
        if ($imageUrls !== []) {
            $input['image_urls'] = $imageUrls;
        }

        $settings = $this->mergeModelSettings($request);
        foreach (['num_images', 'seed', 'safety_tolerance', 'limit_generations', 'enable_web_search'] as $key) {
            if (isset($settings[$key]) && $settings[$key] !== null) {
                $input[$key] = $settings[$key];
            }
        }
        if (isset($settings['system_prompt']) && $settings['system_prompt'] !== '') {
            $input['system_prompt'] = $settings['system_prompt'];
        }
        if (isset($settings['thinking_level']) && $settings['thinking_level'] !== null) {
            $input['thinking_level'] = $settings['thinking_level'];
        }

        return $input;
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

    protected function upstreamFormatEnum(): array
    {
        return ['jpeg', 'png', 'webp'];
    }

    protected function acceptsInputImages(): bool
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
            '1k' => 39_000,
            '2k' => 59_000,
            '4k' => 88_000,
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
            'resolution_1k' => ['key' => 'resolution_1k', 'label' => '1K resolution', 'amount_micros' => 39_000, 'currency' => 'USD', 'source' => 'calculated'],
            'resolution_2k' => ['key' => 'resolution_2k', 'label' => '2K resolution', 'amount_micros' => 59_000, 'currency' => 'USD', 'source' => 'calculated'],
            'resolution_4k' => ['key' => 'resolution_4k', 'label' => '4K resolution', 'amount_micros' => 88_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
