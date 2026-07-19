<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BlackForestLabs\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Exceptions\ProviderResponseException;

final class FluxPro10Fill extends AbstractBflImageModelDriver
{
    public static function model(): string
    {
        return 'black-forest-labs/flux/flux-pro-1.0-fill';
    }

    public static function canonicalModel(): string
    {
        return 'flux/flux-pro-1.0-fill';
    }

    public static function upstreamModel(): string
    {
        return '/v1/flux-pro-1.0-fill';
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
        return ['input_images', 'format', 'dimensions'];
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
            'format' => 'jpeg',
        ];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool, range?: array<int, int|float>}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'seed' => ['type' => 'int', 'default' => null],
            'safety_tolerance' => ['type' => 'int', 'default' => 2, 'range' => [0, 6]],
            'steps' => ['type' => 'int', 'default' => 50, 'range' => [15, 50]],
            'guidance' => ['type' => 'float', 'default' => 60.0, 'range' => [1.5, 100.0]],
            'prompt_upsampling' => ['type' => 'bool', 'default' => false],
        ];
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [];

        if ($request->prompt !== '' && $request->prompt !== '0') {
            $input['prompt'] = $request->prompt;
        }

        if ($request->inputImages === null || count($request->inputImages) !== 2) {
            throw new ProviderResponseException(
                'FLUX.1 Fill requires exactly two input images: the source image and the mask. Use input_images[0] for image, input_images[1] for mask.',
                meta: ['model' => self::model(), 'field' => 'input_images'],
            );
        }

        $input['image'] = $this->imageInputNormalizer->firstDataUri([$request->inputImages[0]]);
        $input['mask'] = $this->imageInputNormalizer->firstDataUri([$request->inputImages[1]]);

        if ($request->dimensions !== null) {
            $input['width'] = $request->dimensions->width;
            $input['height'] = $request->dimensions->height;
        }

        $format = $this->resolveFormatValue($request);
        if ($format !== null) {
            $input['output_format'] = $format;
        }

        $settings = $this->mergeModelSettings($request);
        foreach (['seed', 'safety_tolerance', 'steps', 'guidance', 'prompt_upsampling'] as $key) {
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

        $perImageMicros = 50_000;

        return new PriceData(
            amountMicros: $perImageMicros * $imageCount,
            currency: 'USD',
            source: 'calculated',
            breakdown: [
                'image_count' => $imageCount,
                'per_image_micros' => $perImageMicros,
            ],
        );
    }

    /**
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [
            'per_image' => ['key' => 'per_image', 'label' => 'Per image', 'amount_micros' => 50_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
