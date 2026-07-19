<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BlackForestLabs\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Exceptions\ProviderResponseException;

final class FluxOutpaintingV1 extends AbstractBflImageModelDriver
{
    public static function model(): string
    {
        return 'black-forest-labs/flux-tools/outpainting-v1';
    }

    public static function canonicalModel(): string
    {
        return 'flux/flux-tools/outpainting-v1';
    }

    public static function upstreamModel(): string
    {
        return '/v1/flux-tools/outpainting-v1';
    }

    public static function isPubliclyAvailable(): bool
    {
        return false;
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['input_images', 'dimensions', 'format'];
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

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool, enum?: array<int, string>}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'mode' => ['type' => 'string', 'default' => 'high', 'enum' => ['high', 'fast']],
            'auto_crop' => ['type' => 'bool', 'default' => false],
            'reference_offset_x' => ['type' => 'int', 'default' => null],
            'reference_offset_y' => ['type' => 'int', 'default' => null],
            'seed' => ['type' => 'int', 'default' => null],
            'safety_tolerance' => ['type' => 'int', 'default' => 2, 'range' => [0, 6]],
        ];
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [
            'width' => 1024,
            'height' => 1024,
        ];

        if ($request->inputImages === null || count($request->inputImages) !== 1) {
            throw new ProviderResponseException(
                'Outpainting requires exactly one input image.',
                meta: ['model' => self::model(), 'field' => 'input_images'],
            );
        }

        $input['input_image'] = $this->imageInputNormalizer->firstDataUri($request->inputImages);

        if ($request->prompt !== '' && $request->prompt !== '0') {
            $input['prompt'] = $request->prompt;
        }

        if ($request->dimensions !== null) {
            $input['width'] = $request->dimensions->width;
            $input['height'] = $request->dimensions->height;
        }

        $format = $this->resolveFormatValue($request);
        if ($format !== null) {
            $input['output_format'] = $format;
        }

        $settings = $this->mergeModelSettings($request);
        foreach (['mode', 'auto_crop', 'reference_offset_x', 'reference_offset_y', 'seed', 'safety_tolerance'] as $key) {
            if (isset($settings[$key]) && $settings[$key] !== null) {
                $input[$key] = $settings[$key];
            }
        }

        return $input;
    }

    protected function acceptsInputImages(): bool
    {
        return true;
    }

    protected function supportsAspectRatio(): bool
    {
        return false;
    }

    protected function supportsFormat(): bool
    {
        return true;
    }

    /**
     * @return array<int, string>
     */
    protected function supportedUpstreamFormats(): array
    {
        return ['png', 'jpeg'];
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

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        $imageCount = count($response->images);
        if ($imageCount === 0) {
            return null;
        }

        $outputMp = $this->computeOutputMegapixels($record);
        $mode = $this->resolveOutpaintingMode($record);

        if ($mode === 'fast') {
            $firstOutputMpMicros = 45_000;
            $additionalOutputMpMicros = 6_000;

            $outputCost = $firstOutputMpMicros;
            if ($outputMp > 1.0) {
                $outputCost += (int) ceil(($outputMp - 1.0) * $additionalOutputMpMicros);
            }
            $amountMicros = $outputCost;

            return new PriceData(
                amountMicros: $amountMicros,
                currency: 'USD',
                source: 'calculated',
                breakdown: [
                    'image_count' => $imageCount,
                    'output_mp' => $outputMp,
                    'mode' => 'fast',
                    'first_output_mp_micros' => $firstOutputMpMicros,
                    'additional_output_mp_micros' => $additionalOutputMpMicros,
                ],
            );
        }

        $perOutputMpMicros = 100_000;
        $amountMicros = (int) ceil($outputMp * $perOutputMpMicros);

        return new PriceData(
            amountMicros: $amountMicros,
            currency: 'USD',
            source: 'calculated',
            breakdown: [
                'image_count' => $imageCount,
                'output_mp' => $outputMp,
                'mode' => 'high',
                'per_output_mp_micros' => $perOutputMpMicros,
            ],
        );
    }

    private function resolveOutpaintingMode(ImageGenerationRequestRecord $record): string
    {
        $effective = $record->effective_payload ?? [];

        if (isset($effective['model_settings']['mode']) && is_string($effective['model_settings']['mode'])) {
            return $effective['model_settings']['mode'];
        }

        $payload = $record->request_payload ?? [];

        if (isset($payload['model_settings']['mode']) && is_string($payload['model_settings']['mode'])) {
            return $payload['model_settings']['mode'];
        }

        return 'high';
    }

    /**
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [
            'output_mp_high' => ['key' => 'output_mp_high', 'label' => 'Per output MP (high mode)', 'amount_micros' => 100_000, 'currency' => 'USD', 'source' => 'calculated'],
            'first_output_mp_fast' => ['key' => 'first_output_mp_fast', 'label' => 'First output MP (fast mode)', 'amount_micros' => 45_000, 'currency' => 'USD', 'source' => 'calculated'],
            'additional_output_mp_fast' => ['key' => 'additional_output_mp_fast', 'label' => 'Additional output MP (fast mode)', 'amount_micros' => 6_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
