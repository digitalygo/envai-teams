<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Helpers\AspectRatioNormalizer;
use App\Services\AI\Helpers\CanonicalResolutionTier;
use App\Services\AI\Helpers\ImageFormatConverter;
use App\Services\AI\Helpers\ImageInputNormalizer;
use App\Services\AI\Helpers\RemoteImageProber;
use App\Services\AI\Helpers\ResolutionNormalizer;

final class Flux2Max extends AbstractReplicateImageModelDriver
{
    public function __construct(
        AspectRatioNormalizer $aspectRatioNormalizer,
        ResolutionNormalizer $resolutionNormalizer,
        ImageInputNormalizer $imageInputNormalizer,
        ImageFormatConverter $imageFormatConverter,
        CanonicalResolutionTier $canonicalResolutionTier,
        private readonly RemoteImageProber $remoteImageProber,
    ) {
        parent::__construct($aspectRatioNormalizer, $resolutionNormalizer, $imageInputNormalizer, $imageFormatConverter, $canonicalResolutionTier);
    }

    public static function model(): string
    {
        return 'replicate/black-forest-labs/flux-2-max';
    }

    public static function canonicalModel(): string
    {
        return 'flux/flux-2-max';
    }

    public static function provider(): string
    {
        return 'replicate';
    }

    public static function upstreamModel(): string
    {
        return 'black-forest-labs/flux-2-max';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        return ['input_images', 'resolution', 'aspect_ratio', 'format', 'quality'];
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
        return ['1', '2', '4'];
    }

    /**
     * @return array<string, string>
     */
    protected function resolutionMap(): array
    {
        return [
            '1k' => '1 MP',
            '2k' => '2 MP',
            '4k' => '4 MP',
        ];
    }

    /**
     * @return array<string, mixed>
     */
    public function defaultValues(): array
    {
        return [
            'resolution' => '1 MP',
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
            'resolution_preset' => ['type' => 'string', 'default' => null],
            'safety_tolerance' => ['type' => 'int', 'default' => 1],
            'seed' => ['type' => 'int', 'default' => null],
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

        $images = $this->resolveImageInput($request);
        if ($images !== null && $images !== []) {
            $input['input_images'] = $images;
        }

        $settings = $this->mergeModelSettings($request);

        $resolvedResolution = $this->resolveResolutionValue($request);
        if ($resolvedResolution !== null) {
            $input['resolution'] = $resolvedResolution;
        } elseif (isset($settings['resolution_preset']) && is_string($settings['resolution_preset']) && $settings['resolution_preset'] !== '' && $settings['resolution_preset'] !== '0') {
            $input['resolution'] = $settings['resolution_preset'];
        }

        if (isset($settings['safety_tolerance'])) {
            $input['safety_tolerance'] = $settings['safety_tolerance'];
        }
        if (isset($settings['seed'])) {
            $input['seed'] = $settings['seed'];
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
        return true;
    }

    protected function supportsDimensions(): bool
    {
        return false;
    }

    protected function checkUnsupportedExplicitFields(ImageGenerationRequestData $request): ?ProviderResponseException
    {
        if ($request->dimensions !== null) {
            return new ProviderResponseException(
                'Model '.self::model().' does not support explicit dimensions in phase 1.',
                meta: ['model' => self::model(), 'field' => 'dimensions'],
            );
        }

        return parent::checkUnsupportedExplicitFields($request);
    }

    public function normalizeRequest(ImageGenerationRequestData $request): ImageGenerationRequestData
    {
        $normalized = parent::normalizeRequest($request);

        $inputMp = $this->computeInputMegapixelsFromImages($normalized->inputImages);

        if ($inputMp === null) {
            throw new ProviderResponseException(
                'One or more input image URLs could not be safely measured. Only publicly accessible HTTP/HTTPS image URLs are supported for Flux2Max.',
                meta: ['model' => self::model(), 'field' => 'input_images'],
            );
        }

        return new ImageGenerationRequestData(
            model: $normalized->model,
            prompt: $normalized->prompt,
            webhookUrl: $normalized->webhookUrl,
            inputImages: $normalized->inputImages,
            resolution: $normalized->resolution,
            dimensions: $normalized->dimensions,
            aspectRatio: $normalized->aspectRatio,
            format: $normalized->format,
            quality: $normalized->quality,
            modelSettings: $normalized->modelSettings,
            inputMegapixels: $inputMp,
        );
    }

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        $imageCount = count($response->images);
        if ($imageCount === 0) {
            return null;
        }

        $resolution = $record->effective_payload['resolution'] ?? '1k';

        $megapixels = match ($resolution) {
            '1k' => 1,
            '2k' => 2,
            '4k' => 4,
            default => null,
        };

        if ($megapixels === null) {
            return null;
        }

        $inputMp = $record->effective_payload['input_megapixels'] ?? null;

        if ($inputMp === null) {
            return null;
        }

        $runCostMicros = 40_000;
        $perMpMicros = 30_000;
        $outputMpCostMicros = $megapixels * $perMpMicros;
        $inputMpCostMicros = (int) ($inputMp * $perMpMicros);
        $perImageMicros = $runCostMicros + $outputMpCostMicros + $inputMpCostMicros;

        $breakdown = [
            'per_image_micros' => $perImageMicros,
            'image_count' => $imageCount,
            'resolution' => $resolution,
            'megapixels' => $megapixels,
            'run_cost_micros' => $runCostMicros,
            'output_megapixel_micros' => $perMpMicros,
            'output_megapixel_cost_micros' => $outputMpCostMicros,
            'input_megapixels' => $inputMp,
            'input_megapixel_micros' => $perMpMicros,
            'input_megapixel_cost_micros' => $inputMpCostMicros,
        ];

        return new PriceData(
            amountMicros: $perImageMicros * $imageCount,
            currency: 'USD',
            source: 'calculated',
            breakdown: $breakdown,
        );
    }

    /**
     * Baseline for 1 MP output, no input images. Actual price varies by resolution and input image megapixels.
     *
     * @return array<string, array{key: string, label: string, amount_micros: int|null, currency: string|null, source: string|null}>
     */
    public static function catalogPricingSchema(): array
    {
        return [
            'formula_baseline_1mp' => ['key' => 'formula_baseline_1mp', 'label' => 'Baseline: 1 MP output, no input images', 'amount_micros' => 70_000, 'currency' => 'USD', 'source' => 'calculated'],
        ];
    }

    /**
     * @param  InputImageData[]|null  $inputImages
     */
    private function computeInputMegapixelsFromImages(?array $inputImages): ?float
    {
        if ($inputImages === null || $inputImages === []) {
            return 0.0;
        }

        $totalMp = 0.0;

        foreach ($inputImages as $image) {
            $type = $image->type->value ?? null;

            if ($type === 'url') {
                $dimensions = $this->remoteImageProber->probe($image->payload);
                if ($dimensions === null) {
                    return null;
                }

                $totalMp += ($dimensions[0] * $dimensions[1]) / 1_000_000.0;

                continue;
            }

            if ($type === 'base64') {
                $mp = $this->computeBase64ImageMegapixelsFromPayload($image->payload);
                if ($mp === null) {
                    return null;
                }

                $totalMp += $mp;

                continue;
            }

            return null;
        }

        return $totalMp;
    }

    private function computeBase64ImageMegapixelsFromPayload(string $payload): ?float
    {
        if ($payload === '') {
            return null;
        }

        if (str_contains($payload, ',')) {
            $parts = explode(',', $payload, 2);
            $payload = $parts[1] ?? $payload;
        }

        $binary = base64_decode($payload, true);
        if ($binary === false) {
            return null;
        }

        $info = @getimagesizefromstring($binary);
        if ($info === false || ! isset($info[0], $info[1]) || $info[0] === 0 || $info[1] === 0) {
            return null;
        }

        return ($info[0] * $info[1]) / 1_000_000.0;
    }
}
