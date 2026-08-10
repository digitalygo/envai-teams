<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BlackForestLabs\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;

final class Flux2Klein9b extends AbstractBflImageModelDriver
{
    private const int MAX_INPUT_IMAGES = 4;

    public static function model(): string
    {
        return 'black-forest-labs/flux/flux-2-klein-9b';
    }

    public static function canonicalModel(): string
    {
        return 'flux/flux-2-klein-9b';
    }

    public static function upstreamModel(): string
    {
        return '/v1/flux-2-klein-9b';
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
     * @return array<string, array{type: string, default: mixed, required?: bool}>
     */
    public function modelSettingsSchema(): array
    {
        return [
            'seed' => ['type' => 'int', 'default' => null],
            'safety_tolerance' => ['type' => 'int', 'default' => 2, 'range' => [0, 6]],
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
        foreach (['seed', 'safety_tolerance'] as $key) {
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

        $firstOutputMpMicros = 15_000;
        $additionalOutputMpMicros = 2_000;
        $inputMpMicros = 2_000;

        $outputCost = $firstOutputMpMicros;
        if ($outputMp > 1.0) {
            $outputCost += (int) ceil(($outputMp - 1.0) * $additionalOutputMpMicros);
        }
        $inputCost = (int) ceil($inputMp * $inputMpMicros);
        $amountMicros = $outputCost + $inputCost;

        return new PriceData(
            amountMicros: $amountMicros,
            currency: 'USD',
            source: 'calculated',
            breakdown: [
                'image_count' => $imageCount,
                'output_mp' => $outputMp,
                'input_mp' => $inputMp,
                'first_output_mp_micros' => $firstOutputMpMicros,
                'additional_output_mp_micros' => $additionalOutputMpMicros,
                'input_mp_micros' => $inputMpMicros,
            ],
        );
    }

    /**
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [
            'first_output_mp' => ['key' => 'first_output_mp', 'label' => 'First output MP', 'amount_micros' => 15_000, 'currency' => 'USD', 'source' => 'calculated'],
            'additional_output_mp' => ['key' => 'additional_output_mp', 'label' => 'Additional output MP', 'amount_micros' => 2_000, 'currency' => 'USD', 'source' => 'calculated'],
            'input_mp' => ['key' => 'input_mp', 'label' => 'Per input MP', 'amount_micros' => 2_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }
}
