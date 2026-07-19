<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BytePlus\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractImageModelDriver;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;

abstract class AbstractBytePlusImageModelDriver extends AbstractImageModelDriver
{
    private const int MAX_INLINE_IMAGE_BYTES = 25 * 1024 * 1024;

    private const int MAX_AGGREGATE_INLINE_IMAGE_BYTES = 100 * 1024 * 1024;

    private const int MAX_REFERENCE_IMAGES = 14;

    private const int MAX_TOTAL_IMAGES = 15;

    private ?string $lastSizeViolationCode = null;

    abstract protected function perImageMicros(): int;

    abstract protected function defaultOutputFormat(): string;

    /**
     * @return array<int, string>
     */
    abstract protected function resolutionTiers(): array;

    /**
     * @return array<string, string>
     */
    abstract protected function resolutionMap(): array;

    abstract protected function supportsFormat(): bool;

    abstract protected function supportsResolution(): bool;

    abstract protected function supportsDimensions(): bool;

    /**
     * @return array<int, string>
     */
    abstract protected function optimizePromptModes(): array;

    protected function resolveUpstreamOutputFormat(?string $canonicalFormat): ?string
    {
        return $canonicalFormat;
    }

    public static function provider(): string
    {
        return 'byteplus';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        $fields = ['input_images'];

        if ($this->supportsResolution()) {
            $fields[] = 'resolution';
        }

        if ($this->supportsDimensions()) {
            $fields[] = 'dimensions';
        }

        if ($this->supportsFormat()) {
            $fields[] = 'format';
        }

        return $fields;
    }

    /**
     * @return array<int, string>
     */
    public function requiredFields(): array
    {
        return [];
    }

    /**
     * @return array<string, mixed>
     */
    public function defaultValues(): array
    {
        $tiers = $this->resolutionTiers();
        sort($tiers, SORT_NUMERIC);
        $lowestTier = $tiers[0];

        $defaults = [
            'resolution' => $this->resolutionMap()[$this->tierToCanonical($lowestTier)] ?? null,
        ];

        if ($this->supportsFormat()) {
            $defaults['format'] = $this->defaultOutputFormat();
        }

        return array_filter($defaults, fn ($v): bool => $v !== null);
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool, enum?: array<int, string>, range?: array<int, int>}>
     */
    public function modelSettingsSchema(): array
    {
        $schema = [
            'watermark' => ['type' => 'bool', 'default' => false],
            'sequential_image_generation' => ['type' => 'string', 'default' => 'disabled', 'enum' => ['auto', 'disabled']],
            'max_images' => ['type' => 'int', 'default' => 1, 'range' => [1, 15]],
        ];

        $modes = $this->optimizePromptModes();
        if ($modes !== []) {
            $schema['optimize_prompt_mode'] = ['type' => 'string', 'default' => $modes[0], 'enum' => $modes];
        }

        return $schema;
    }

    protected function tierToCanonical(string $numericTier): string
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

    public function normalizeRequest(ImageGenerationRequestData $request): ImageGenerationRequestData
    {
        $this->validateSupportedFields($request);

        $unsupportedError = $this->checkUnsupportedExplicitFields($request);
        if ($unsupportedError !== null) {
            throw $unsupportedError;
        }

        $this->validateInputImageLimits($request);

        $effectiveResolution = $this->resolveEffectiveCanonicalResolution($request);
        $mergedSettings = $this->mergeModelSettings($request);

        $effectiveDimensions = $request->dimensions;
        if ($effectiveResolution === null && $request->resolution !== null && $request->resolution !== '' && $request->resolution !== '0' && $this->deterministicAdaptationPath('resolution') === 'dimensions') {
            $effectiveDimensions = $this->canonicalResolutionTier->toDimensions($request->resolution, $request->aspectRatio);
        }

        if ($this->supportsFormat()) {
            $effectiveFormat = ($request->format !== null && $request->format !== '' && $request->format !== '0')
                ? $request->format
                : $this->defaultOutputFormat();
        } else {
            $effectiveFormat = ($request->format !== null && $request->format !== '' && $request->format !== '0')
                ? $request->format
                : null;
        }

        return new ImageGenerationRequestData(
            model: $request->model,
            prompt: $request->prompt,
            webhookUrl: $request->webhookUrl,
            inputImages: $request->inputImages,
            resolution: $effectiveResolution,
            dimensions: $effectiveDimensions,
            aspectRatio: null,
            format: $effectiveFormat,
            quality: null,
            modelSettings: $mergedSettings !== [] ? $mergedSettings : null,
        );
    }

    private function validateInputImageLimits(ImageGenerationRequestData $request): void
    {
        $inputImages = $request->inputImages;
        $refCount = $inputImages !== null ? count($inputImages) : 0;

        if ($refCount > self::MAX_REFERENCE_IMAGES) {
            throw new ProviderResponseException(
                'BytePlus model '.static::model().' supports a maximum of '.self::MAX_REFERENCE_IMAGES.' reference images.',
                meta: ['model' => static::model(), 'field' => 'input_images', 'count' => $refCount, 'limit' => self::MAX_REFERENCE_IMAGES],
            );
        }

        $settings = $request->modelSettings ?? [];
        $isBatch = isset($settings['sequential_image_generation']) && $settings['sequential_image_generation'] === 'auto';
        $maxImages = isset($settings['max_images']) ? (int) $settings['max_images'] : 1;

        if ($isBatch && ($refCount + $maxImages) > self::MAX_TOTAL_IMAGES) {
            throw new ProviderResponseException(
                'BytePlus model '.static::model().' total of reference images plus generated images must not exceed '.self::MAX_TOTAL_IMAGES.'.',
                meta: ['model' => static::model(), 'ref_count' => $refCount, 'max_images' => $maxImages, 'limit' => self::MAX_TOTAL_IMAGES],
            );
        }
    }

    protected function checkUnsupportedExplicitFields(ImageGenerationRequestData $request): ?ProviderResponseException
    {
        if ($request->inputImages !== null) {
            return null;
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

        if ($request->format !== null && $request->format !== '' && $request->format !== '0' && ! $this->supportsFormat()) {
            if (! in_array($request->format, self::supportedRasterFormats(), true)) {
                return new ProviderResponseException(
                    'Model '.static::model().' does not support explicit format.',
                    meta: ['model' => static::model(), 'field' => 'format'],
                );
            }
        }

        if ($request->quality !== null) {
            return new ProviderResponseException(
                'Model '.static::model().' does not support explicit quality.',
                meta: ['model' => static::model(), 'field' => 'quality'],
            );
        }

        if ($request->aspectRatio !== null) {
            return new ProviderResponseException(
                'Model '.static::model().' does not support explicit aspect_ratio.',
                meta: ['model' => static::model(), 'field' => 'aspect_ratio'],
            );
        }

        return null;
    }

    /**
     * @param  array<string, mixed>  $input
     * @return array<string, mixed>
     */
    protected function cleanInput(array $input): array
    {
        return array_filter($input, fn ($v): bool => $v !== null);
    }

    public function buildProviderPayload(ImageGenerationRequestData $request): array
    {
        $settings = $this->mergeModelSettings($request);

        $inputImages = $request->inputImages;

        $payload = [
            'model' => static::upstreamModel(),
            'prompt' => $request->prompt,
            'response_format' => 'b64_json',
        ];

        if ($request->dimensions !== null) {
            $payload['size'] = $request->dimensions->width.'x'.$request->dimensions->height;
        } elseif ($request->resolution !== null && $request->resolution !== '' && $request->resolution !== '0') {
            $resolved = $this->resolveResolutionValue($request);
            if ($resolved !== null) {
                $payload['size'] = $resolved;
            }
        }

        if ($this->supportsFormat() && $request->format !== null && $request->format !== '' && $request->format !== '0') {
            $payload['output_format'] = $this->resolveUpstreamOutputFormat($request->format);
        }

        if ($inputImages !== null && $inputImages !== []) {
            $imagePayloads = $this->imageInputNormalizer->toDataUriArray($inputImages);
            if ($imagePayloads !== []) {
                $payload['image'] = count($imagePayloads) === 1
                    ? $imagePayloads[0]
                    : $imagePayloads;
            }
        }

        if (isset($settings['watermark'])) {
            $payload['watermark'] = $settings['watermark'];
        }

        $isBatch = isset($settings['sequential_image_generation']) && $settings['sequential_image_generation'] === 'auto';

        if ($isBatch) {
            $payload['sequential_image_generation'] = 'auto';
            if (isset($settings['max_images'])) {
                $payload['sequential_image_generation_options'] = [
                    'max_images' => $settings['max_images'],
                ];
            }
        }

        if (isset($settings['optimize_prompt_mode'])) {
            $payload['optimize_prompt_options'] = [
                'mode' => $settings['optimize_prompt_mode'],
            ];
        }

        return $this->cleanInput($payload);
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function interpretLifecyclePayload(array $payload, ImageGenerationRequestRecord $record): LifecycleUpdateData
    {
        $data = $payload['data'] ?? null;

        if (! is_array($data) || $data === []) {
            return new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: new NormalizedFailureData(
                    code: 'byteplus_no_data',
                    message: 'BytePlus response contained no image data.',
                    meta: [],
                ),
            );
        }

        $response = $this->normalizeSuccess($payload, $record);

        if ($response->images === []) {
            $failureCode = $this->lastSizeViolationCode ?? 'byteplus_no_images';
            $failureMessage = $this->lastSizeViolationCode !== null
                ? 'BytePlus inline image exceeds size limits.'
                : 'BytePlus response contained no usable images.';
            $this->lastSizeViolationCode = null;

            return new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: new NormalizedFailureData(
                    code: $failureCode,
                    message: $failureMessage,
                    meta: [],
                ),
            );
        }

        return new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: $response,
            price: $this->getPrice($record, $response, $payload),
        );
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeSuccess(array $payload, ImageGenerationRequestRecord $record): ImageGenerationResponseData
    {
        $this->lastSizeViolationCode = null;

        $images = [];
        $data = $payload['data'] ?? [];

        if (! is_array($data) || ! array_is_list($data)) {
            return new ImageGenerationResponseData(
                model: static::model(),
                provider: static::provider(),
                prompt: $record->request_payload['prompt'] ?? '',
                images: [],
            );
        }

        $requestPayload = $record->request_payload ?? [];
        $effectivePayload = $record->effective_payload ?? [];
        $canonicalFormat = $effectivePayload['format']
            ?? $requestPayload['format']
            ?? $this->defaultOutputFormat();

        $upstreamFormat = $this->resolveUpstreamOutputFormat($canonicalFormat);
        $mimeType = $upstreamFormat === 'jpeg' ? 'image/jpeg' : 'image/png';

        $emptyResponse = fn (): ImageGenerationResponseData => new ImageGenerationResponseData(
            model: static::model(),
            provider: static::provider(),
            prompt: $requestPayload['prompt'] ?? '',
            images: [],
            format: $upstreamFormat,
        );

        $aggregateEstimated = 0;

        foreach ($data as $item) {
            if (! is_array($item)) {
                continue;
            }

            $b64 = $item['b64_json'] ?? null;
            if (! is_string($b64) || $b64 === '' || $b64 === '0') {
                continue;
            }

            $estimatedBytes = (int) floor(strlen($b64) * 3 / 4);

            if ($estimatedBytes > self::MAX_INLINE_IMAGE_BYTES) {
                $this->lastSizeViolationCode = 'byteplus_inline_image_too_large';

                logger()->warning('BytePlus inline image rejected: estimated size exceeds per-image limit', [
                    'model' => static::model(),
                    'estimated_bytes' => $estimatedBytes,
                    'limit_bytes' => self::MAX_INLINE_IMAGE_BYTES,
                ]);

                return $emptyResponse();
            }

            $aggregateEstimated += $estimatedBytes;

            if ($aggregateEstimated > self::MAX_AGGREGATE_INLINE_IMAGE_BYTES) {
                $this->lastSizeViolationCode = 'byteplus_inline_image_too_large';

                logger()->warning('BytePlus inline images rejected: aggregate estimated size exceeds limit', [
                    'model' => static::model(),
                    'aggregate_estimated_bytes' => $aggregateEstimated,
                    'limit_bytes' => self::MAX_AGGREGATE_INLINE_IMAGE_BYTES,
                ]);

                return $emptyResponse();
            }
        }

        foreach ($data as $item) {
            if (! is_array($item)) {
                continue;
            }

            $b64 = $item['b64_json'] ?? null;
            if (is_string($b64) && $b64 !== '' && $b64 !== '0') {
                $decoded = base64_decode($b64, true);
                if ($decoded === false) {
                    continue;
                }

                if (strlen($decoded) > self::MAX_INLINE_IMAGE_BYTES) {
                    $this->lastSizeViolationCode = 'byteplus_inline_image_too_large';

                    logger()->warning('BytePlus inline image rejected: decoded size exceeds per-image limit', [
                        'model' => static::model(),
                        'decoded_bytes' => strlen($decoded),
                        'limit_bytes' => self::MAX_INLINE_IMAGE_BYTES,
                    ]);

                    return $emptyResponse();
                }

                $images[] = new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: $mimeType,
                    binaryPayload: $decoded,
                    sourceUrl: null,
                    format: $upstreamFormat,
                );

                continue;
            }
        }

        return new ImageGenerationResponseData(
            model: static::model(),
            provider: static::provider(),
            prompt: $requestPayload['prompt'] ?? '',
            images: $images,
            format: $upstreamFormat,
        );
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeFailure(array $payload, ImageGenerationRequestRecord $record): NormalizedFailureData
    {
        $error = $payload['error'] ?? ($payload['message'] ?? null);
        $rawMessage = is_string($error) ? $error : 'Unknown error';

        logger()->warning('BytePlus generation failure', [
            'request_id' => (string) $record->getKey(),
            'model' => static::model(),
            'error_hash' => hash('sha256', $rawMessage),
        ]);

        return new NormalizedFailureData(
            code: 'byteplus_error',
            message: 'Image generation failed',
            meta: [
                'error_hash' => hash('sha256', $rawMessage),
            ],
        );
    }

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        $imageCount = count($response->images);
        if ($imageCount === 0) {
            return null;
        }

        $perImage = $this->perImageMicros();

        return new PriceData(
            amountMicros: $perImage * $imageCount,
            currency: 'USD',
            source: 'calculated',
            breakdown: [
                'per_image_micros' => $perImage,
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
            'flat' => [
                'key' => 'flat',
                'label' => 'Flat rate',
                'amount_micros' => static::catalogPerImageMicros(),
                'currency' => 'USD',
                'source' => 'calculated',
            ],
        ];
    }

    protected static function catalogPerImageMicros(): int
    {
        return 40_000;
    }
}
