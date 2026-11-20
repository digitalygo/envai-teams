<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Fal\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractImageModelDriver;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;

abstract class AbstractFalImageModelDriver extends AbstractImageModelDriver
{
    protected const DEFAULT_ASPECT_FALLBACK = '1:1';

    public static function provider(): string
    {
        return 'fal';
    }

    abstract protected function mapCanonicalToInput(ImageGenerationRequestData $request): array;

    abstract protected function supportsAspectRatio(): bool;

    abstract protected function supportsFormat(): bool;

    abstract protected function supportsQuality(): bool;

    abstract protected function supportsResolution(): bool;

    abstract protected function supportsDimensions(): bool;

    abstract protected function acceptsInputImages(): bool;

    /**
     * @return array<int, string>
     */
    abstract protected function upstreamFormatEnum(): array;

    protected function defaultAspectRatio(): string
    {
        return self::DEFAULT_ASPECT_FALLBACK;
    }

    /**
     * @return array<int, string>
     */
    abstract protected function resolutionTiers(): array;

    /**
     * @return array<string, string>
     */
    abstract protected function resolutionMap(): array;

    protected function resolveResolutionValue(ImageGenerationRequestData $request): ?string
    {
        if (! $this->supportsResolution()) {
            return null;
        }

        if ($request->resolution === null || $request->resolution === '' || $request->resolution === '0') {
            return $this->defaultValues()['resolution'] ?? null;
        }

        $map = $this->resolutionMap();
        if (isset($map[$request->resolution])) {
            return $map[$request->resolution];
        }

        $requestedTier = $this->canonicalResolutionTier->tierToFloat($request->resolution);
        $available = $this->resolutionTiers();
        $numericTiers = array_map(fn (string $t): int => (int) $t, $available);
        sort($numericTiers);

        foreach ($numericTiers as $tier) {
            if ($tier >= $requestedTier) {
                $key = (string) $tier;

                return $map[$this->tierToCanonical($key)] ?? null;
            }
        }

        $highest = end($numericTiers);
        $key = (string) $highest;

        return $map[$this->tierToCanonical($key)] ?? null;
    }

    private function tierToCanonical(string $numericTier): string
    {
        $tier = (int) $numericTier;

        return "{$tier}k";
    }

    protected function resolveEffectiveCanonicalResolution(ImageGenerationRequestData $request): ?string
    {
        if (! $this->supportsResolution()) {
            return null;
        }

        if ($request->resolution === null || $request->resolution === '' || $request->resolution === '0') {
            $default = $this->defaultValues()['resolution'] ?? null;

            if ($default === null) {
                return null;
            }

            $inverted = array_flip($this->resolutionMap());

            return $inverted[$default] ?? null;
        }

        $map = $this->resolutionMap();
        if (isset($map[$request->resolution])) {
            return $request->resolution;
        }

        $requestedTier = $this->canonicalResolutionTier->tierToFloat($request->resolution);
        $available = $this->resolutionTiers();
        $numericTiers = array_map(fn (string $t): int => (int) $t, $available);
        sort($numericTiers);

        $resolvedTier = null;
        foreach ($numericTiers as $tier) {
            if ($tier >= $requestedTier) {
                $resolvedTier = $tier;

                break;
            }
        }

        if ($resolvedTier === null) {
            $resolvedTier = end($numericTiers);
        }

        return $this->tierToCanonical((string) $resolvedTier);
    }

    /**
     * @return array<string, mixed>
     */
    protected function mergeModelSettings(ImageGenerationRequestData $request): array
    {
        $schema = $this->modelSettingsSchema();
        $merged = [];

        $reservedCanonicalKeys = ['prompt', 'input_images', 'input_image', 'mask_image', 'objects_image', 'resolution', 'dimensions', 'aspect_ratio', 'format', 'quality'];

        $providedSettings = $request->modelSettings ?? [];
        foreach ($providedSettings as $key => $value) {
            if (in_array($key, $reservedCanonicalKeys, true)) {
                throw new ProviderResponseException(
                    "Canonical field '{$key}' cannot be used as a model_setting. Use the top-level field instead.",
                    meta: ['field' => 'model_settings.'.$key, 'model' => static::model()],
                );
            }

            if (! array_key_exists($key, $schema)) {
                throw new ProviderResponseException(
                    "Unknown model_setting '{$key}' for model '".static::model()."'.",
                    meta: ['field' => 'model_settings.'.$key, 'model' => static::model()],
                );
            }

            $def = $schema[$key];
            $type = $def['type'] ?? 'mixed';
            $enum = $def['enum'] ?? null;
            $range = $def['range'] ?? null;

            if ($value !== null && $value !== '' && $value !== '0' && ! $this->validateSettingType($value, $type)) {
                throw new ProviderResponseException(
                    "Model_setting '{$key}' expected type '{$type}' for model '".static::model()."'.",
                    meta: ['field' => 'model_settings.'.$key, 'model' => static::model()],
                );
            }

            if ($value !== null && is_array($enum) && ! in_array($value, $enum, true)) {
                throw new ProviderResponseException(
                    "Model_setting '{$key}' must be one of: ".implode(', ', $enum),
                    meta: ['field' => 'model_settings.'.$key, 'model' => static::model()],
                );
            }

            if ($value !== null && is_array($range) && count($range) === 2 && is_numeric($range[0]) && is_numeric($range[1])) {
                $num = is_numeric($value) ? (float) $value : null;
                if ($num === null || $num < (float) $range[0] || $num > (float) $range[1]) {
                    throw new ProviderResponseException(
                        "Model_setting '{$key}' must be between {$range[0]} and {$range[1]}.",
                        meta: ['field' => 'model_settings.'.$key, 'model' => static::model()],
                    );
                }
            }
        }

        foreach ($schema as $key => $def) {
            $defaultValue = $def['default'] ?? null;
            $merged[$key] = $request->modelSettings[$key] ?? $defaultValue;
        }

        return $merged;
    }

    private function validateSettingType(mixed $value, string $type): bool
    {
        return match ($type) {
            'int' => is_int($value),
            'integer' => is_int($value),
            'float' => is_int($value) || is_float($value),
            'number' => is_int($value) || is_float($value),
            'bool' => is_bool($value),
            'boolean' => is_bool($value),
            'string' => is_string($value),
            'array' => is_array($value),
            'mixed' => true,
            default => true,
        };
    }

    protected function resolveAspectRatioValue(ImageGenerationRequestData $request): string
    {
        if (! $this->supportsAspectRatio()) {
            return $this->defaultAspectRatio();
        }

        $ratio = $request->aspectRatio ?? null;

        if ($ratio === null || $ratio === '' || $ratio === '0' || $ratio === 'as_input_image') {
            return $this->defaultAspectRatio();
        }

        return $ratio;
    }

    protected function resolveFormatValue(ImageGenerationRequestData $request): ?string
    {
        if (! $this->supportsFormat()) {
            return null;
        }

        $format = $request->format ?? null;
        if ($format === null || $format === '' || $format === '0') {
            return $this->defaultValues()['format'] ?? null;
        }

        $enum = $this->upstreamFormatEnum();

        if (! in_array($format, $enum, true)) {
            return $this->defaultValues()['format'] ?? null;
        }

        return $format;
    }

    protected function resolveQualityValue(ImageGenerationRequestData $request): ?int
    {
        if (! $this->supportsQuality()) {
            return null;
        }

        return $request->quality ?? ($this->defaultValues()['quality'] ?? null);
    }

    /**
     * @param  array<string, mixed>  $input
     * @return array<string, mixed>
     */
    protected function cleanInput(array $input): array
    {
        return array_filter($input, fn ($v): bool => $v !== null);
    }

    public function normalizeRequest(ImageGenerationRequestData $request): ImageGenerationRequestData
    {
        $this->validateSupportedFields($request);

        $unsupportedError = $this->checkUnsupportedExplicitFields($request);
        if ($unsupportedError !== null) {
            throw $unsupportedError;
        }

        $effectiveAspectRatio = $this->resolveAspectRatioValue($request);
        $effectiveFormat = $this->resolveFormatValue($request);
        $effectiveQuality = $this->resolveQualityValue($request);
        $effectiveResolution = $this->resolveEffectiveCanonicalResolution($request);
        $mergedSettings = $this->mergeModelSettings($request);

        $canonicalFormat = $request->format;
        if ($canonicalFormat === null || $canonicalFormat === '' || $canonicalFormat === '0') {
            $canonicalFormat = $effectiveFormat !== null
                ? $this->imageFormatConverter->providerToCanonical($effectiveFormat)
                : null;
        }

        $effectiveDimensions = $request->dimensions;
        if ($effectiveResolution === null && $request->resolution !== null && $request->resolution !== '' && $request->resolution !== '0' && $this->deterministicAdaptationPath('resolution') === 'dimensions') {
            $effectiveDimensions = $this->canonicalResolutionTier->toDimensions($request->resolution, $request->aspectRatio);
        }

        return new ImageGenerationRequestData(
            model: $request->model,
            prompt: $request->prompt,
            webhookUrl: $request->webhookUrl,
            inputImages: $request->inputImages,
            resolution: $effectiveResolution,
            dimensions: $effectiveDimensions,
            aspectRatio: $effectiveAspectRatio,
            format: $canonicalFormat,
            quality: $effectiveQuality,
            modelSettings: $mergedSettings !== [] ? $mergedSettings : null,
        );
    }

    protected function checkUnsupportedExplicitFields(ImageGenerationRequestData $request): ?ProviderResponseException
    {
        if ($request->inputImages !== null && ! $this->acceptsInputImages()) {
            return new ProviderResponseException(
                'Model '.static::model().' does not support input images on this endpoint.',
                meta: ['model' => static::model(), 'field' => 'input_images'],
            );
        }

        if ($request->resolution !== null && $request->resolution !== '' && $request->resolution !== '0' && ! $this->supportsResolution()) {
            if ($this->deterministicAdaptationPath('resolution') === null) {
                return new ProviderResponseException(
                    'Model '.static::model().' does not support explicit resolution.',
                    meta: ['model' => static::model(), 'field' => 'resolution'],
                );
            }
        }

        if ($request->dimensions !== null && ! $this->supportsDimensions()) {
            return new ProviderResponseException(
                'Model '.static::model().' does not support explicit dimensions.',
                meta: ['model' => static::model(), 'field' => 'dimensions'],
            );
        }

        if ($request->aspectRatio !== null && $request->aspectRatio !== '' && $request->aspectRatio !== '0' && ! $this->supportsAspectRatio()) {
            return new ProviderResponseException(
                'Model '.static::model().' does not support explicit aspect_ratio.',
                meta: ['model' => static::model(), 'field' => 'aspect_ratio'],
            );
        }

        if ($request->format !== null && $request->format !== '' && $request->format !== '0' && ! $this->supportsFormat()) {
            if (! in_array($request->format, self::supportedRasterFormats(), true)) {
                return new ProviderResponseException(
                    'Model '.static::model().' does not support explicit format.',
                    meta: ['model' => static::model(), 'field' => 'format'],
                );
            }
        }

        if ($request->quality !== null && ! $this->supportsQuality()) {
            return new ProviderResponseException(
                'Model '.static::model().' does not support explicit quality.',
                meta: ['model' => static::model(), 'field' => 'quality'],
            );
        }

        return null;
    }

    public function buildProviderPayload(ImageGenerationRequestData $request): array
    {
        $input = $this->mapCanonicalToInput($request);

        return $this->cleanInput($input);
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function interpretLifecyclePayload(array $payload, ImageGenerationRequestRecord $record): LifecycleUpdateData
    {
        $status = $this->mapFalStatus($payload['status'] ?? null);

        if ($status->isTerminal() && $status === GenerationStatus::Succeeded) {
            $response = $this->normalizeSuccess($payload, $record);

            return new LifecycleUpdateData(
                status: $status,
                response: $response,
                price: $this->getPrice($record, $response, $payload),
            );
        }

        if ($status->isTerminal()) {
            return new LifecycleUpdateData(
                status: $status,
                failure: $this->normalizeFailure($payload, $record),
                providerConfirmedFailure: $status === GenerationStatus::Failed,
            );
        }

        return new LifecycleUpdateData(
            status: $status,
            meta: ['fal_status' => $payload['status'] ?? null],
        );
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeSuccess(array $payload, ImageGenerationRequestRecord $record): ImageGenerationResponseData
    {
        $images = [];

        $effectiveFormat = $this->imageFormatConverter->providerToCanonical(
            $this->defaultValues()['format'] ?? 'png',
        );

        $imageData = $payload['payload'] ?? $payload;

        $imageUrls = $this->extractImageUrls($imageData);

        foreach ($imageUrls as $url) {
            $images[] = $this->buildGeneratedImage($url, $effectiveFormat);
        }

        $requestPayload = $record->request_payload ?? [];

        return new ImageGenerationResponseData(
            model: static::model(),
            provider: static::provider(),
            prompt: $requestPayload['prompt'] ?? '',
            images: $images,
            format: $effectiveFormat,
        );
    }

    /**
     * @param  array<string, mixed>  $data
     * @return array<int, string>
     */
    private function extractImageUrls(array $data): array
    {
        $urls = [];

        $candidates = $data['images'] ?? $data['data'] ?? $data;

        if (is_array($candidates) && array_is_list($candidates)) {
            foreach ($candidates as $item) {
                if (is_string($item)) {
                    $urls[] = $item;
                } elseif (is_array($item) && isset($item['url'])) {
                    $urls[] = (string) $item['url'];
                } elseif (is_array($item) && isset($item['image']) && is_array($item['image']) && isset($item['image']['url'])) {
                    $urls[] = (string) $item['image']['url'];
                }
            }
        } elseif (is_string($candidates) && $candidates !== '' && $candidates !== '0') {
            $urls[] = $candidates;
        }

        return $urls;
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeFailure(array $payload, ImageGenerationRequestRecord $record): NormalizedFailureData
    {
        $error = $payload['error'] ?? ($payload['message'] ?? null);
        $status = $payload['status'] ?? null;
        $rawMessage = is_string($error) ? $error : ($status ?? 'Unknown error');

        logger()->warning('Fal generation failure', [
            'request_id' => (string) $record->getKey(),
            'model' => static::model(),
            'fal_status' => $status,
            'error_hash' => hash('sha256', $rawMessage),
        ]);

        return new NormalizedFailureData(
            code: 'fal_error',
            message: 'Image generation failed',
            meta: [
                'fal_status' => $status,
                'error_hash' => hash('sha256', $rawMessage),
            ],
        );
    }

    protected function buildGeneratedImage(string $url, string $format): GeneratedImageData
    {
        return new GeneratedImageData(
            providerAssetId: null,
            mimeType: $format === 'jpeg' ? 'image/jpeg' : ($format === 'webp' ? 'image/webp' : 'image/png'),
            binaryPayload: null,
            sourceUrl: $url,
            format: $format,
        );
    }

    protected function mapFalStatus(?string $falStatus): GenerationStatus
    {
        return match ($falStatus) {
            'COMPLETED', 'OK' => GenerationStatus::Succeeded,
            'ERROR', 'FAILED' => GenerationStatus::Failed,
            'CANCELLED' => GenerationStatus::Cancelled,
            'IN_PROGRESS' => GenerationStatus::Processing,
            'IN_QUEUE' => GenerationStatus::Queued,
            default => GenerationStatus::Submitted,
        };
    }
}
