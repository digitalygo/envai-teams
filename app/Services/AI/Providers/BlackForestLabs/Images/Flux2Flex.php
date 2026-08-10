<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BlackForestLabs\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class Flux2Flex extends AbstractBflImageModelDriver
{
    private const int MAX_INPUT_IMAGES = 8;

    public static function model(): string
    {
        return 'black-forest-labs/flux/flux-2-flex';
    }

    public static function canonicalModel(): string
    {
        return 'flux/flux-2-flex';
    }

    public static function upstreamModel(): string
    {
        return '/v1/flux-2-flex';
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
        ];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool, enum?: array<int, string|int|float>, range?: array<int, int|float>}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'seed' => ['type' => 'int', 'default' => null],
            'safety_tolerance' => ['type' => 'int', 'default' => 2, 'range' => [0, 6]],
            'guidance' => ['type' => 'float', 'default' => 5.0, 'range' => [1.5, 10.0]],
            'steps' => ['type' => 'int', 'default' => 50, 'range' => [1, 50]],
            'prompt_upsampling' => ['type' => 'bool', 'default' => true],
        ];
    }

    protected function mapCanonicalToInput(ImageGenerationRequestData $request): array
    {
        $input = [
            'prompt' => $request->prompt,
            'width' => 1024,
            'height' => 1024,
        ];

        if ($request->dimensions !== null) {
            $input['width'] = $request->dimensions->width;
            $input['height'] = $request->dimensions->height;
        }

        $format = $this->resolveFormatValue($request);
        if ($format !== null) {
            $input['output_format'] = $format;
        }

        if ($request->inputImages !== null && $request->inputImages !== []) {
            $uris = $this->imageInputNormalizer->toDataUriArray($request->inputImages);
            foreach ($uris as $i => $uri) {
                if ($i >= self::MAX_INPUT_IMAGES) {
                    break;
                }
                $key = $i === 0 ? 'input_image' : 'input_image_'.($i + 1);
                $input[$key] = $uri;
            }
        }

        $settings = $this->mergeModelSettings($request);
        foreach (['seed', 'safety_tolerance', 'guidance', 'steps', 'prompt_upsampling'] as $key) {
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

        $outputMp = $this->computeOutputMegapixels($record);
        $inputMp = $this->computeInputMegapixels($record);

        $perMpMicros = 50_000;
        $outputCost = (int) ceil($outputMp * $perMpMicros);
        $inputCost = (int) ceil($inputMp * $perMpMicros);
        $amountMicros = $outputCost + $inputCost;

        return new PriceData(
            amountMicros: $amountMicros,
            currency: 'USD',
            source: 'calculated',
            breakdown: [
                'image_count' => $imageCount,
                'output_mp' => $outputMp,
                'input_mp' => $inputMp,
                'output_cost_micros' => $outputCost,
                'input_cost_micros' => $inputCost,
                'per_mp_micros' => $perMpMicros,
            ],
        );
    }

    /**
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [
            'per_mp' => ['key' => 'per_mp', 'label' => 'Per MP (output + input)', 'amount_micros' => 50_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
