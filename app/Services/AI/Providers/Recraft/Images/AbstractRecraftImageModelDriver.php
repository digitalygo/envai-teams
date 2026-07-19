<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Recraft\Images;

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

abstract class AbstractRecraftImageModelDriver extends AbstractImageModelDriver
{
    private const string DEFAULT_ASPECT_FALLBACK = '1:1';

    private const int MAX_INLINE_IMAGE_BYTES = 25 * 1024 * 1024;

    private const int MAX_AGGREGATE_INLINE_IMAGE_BYTES = 100 * 1024 * 1024;

    private ?string $lastSizeViolationCode = null;

    private const array ASPECT_TO_SIZE_MAP = [
        '1:1' => '1024x1024',
        '4:3' => '1365x1024',
        '3:4' => '1024x1365',
        '3:2' => '1536x1024',
        '2:3' => '1024x1536',
        '16:9' => '1820x1024',
        '9:16' => '1024x1820',
    ];

    private const array ASPECT_TO_SIZE_MAP_PRO = [
        '1:1' => '2048x2048',
        '4:3' => '2732x2048',
        '3:4' => '2048x2732',
        '3:2' => '3072x2048',
        '2:3' => '2048x3072',
        '16:9' => '2688x1536',
        '9:16' => '1536x2688',
    ];

    abstract public function isVector(): bool;

    abstract protected function perImageMicros(): int;

    public function supportsSvgFormat(): bool
    {
        return $this->isVector();
    }

    protected function isProFamily(): bool
    {
        return false;
    }

    public static function provider(): string
    {
        return 'recraft';
    }

    /**
     * @return array<int, string>
     */
    public function supportedFields(): array
    {
        $fields = ['aspect_ratio', 'format'];

        if (! $this->isVector()) {
            $fields[] = 'dimensions';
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
        return [];
    }

    /**
     * @return array<string, array{type: string, default: mixed, required?: bool, enum?: array<int, string>, range?: array<int, int>}>
     */
    public function modelSettingsSchema(): array
    {
        $schema = [
            'number_of_images' => ['type' => 'int', 'default' => 1, 'range' => [1, 6]],
            'controls' => ['type' => 'array', 'default' => null],
        ];

        if ($this->supportsStyle()) {
            $schema['style'] = ['type' => 'string', 'default' => null];
            $schema['style_id'] = ['type' => 'string', 'default' => null];
            $schema['negative_prompt'] = ['type' => 'string', 'default' => null];
        }

        if ($this->generationFamily() === 'v3') {
            $schema['text_layout'] = ['type' => 'array', 'default' => null];
        }

        return $schema;
    }

    protected function supportsStyle(): bool
    {
        return $this->generationFamily() === 'v3' || $this->generationFamily() === 'v2';
    }

    protected function generationFamily(): string
    {
        return 'v4_1';
    }

    public function buildProviderPayload(ImageGenerationRequestData $request): array
    {
        $settings = $this->mergeModelSettings($request);

        $payload = [
            'model' => static::upstreamModel(),
            'prompt' => $request->prompt,
        ];

        if ($request->dimensions !== null) {
            $payload['size'] = $request->dimensions->width.'x'.$request->dimensions->height;
        } elseif ($request->aspectRatio !== null) {
            $size = $this->resolveAspectSize($request->aspectRatio);
            if ($size !== null) {
                $payload['size'] = $size;
            }
        }

        foreach ($settings as $key => $value) {
            if ($key === 'style' && array_key_exists('style_id', $settings) && $settings['style_id'] !== null) {
                continue;
            }
            if ($key === 'style_id' && ($settings['style_id'] ?? null) === null) {
                continue;
            }
            if ($value === null || $value === []) {
                continue;
            }

            $providerKey = match ($key) {
                'number_of_images' => 'n',
                default => $key,
            };

            $payload[$providerKey] = $value;
        }

        return $this->cleanInput($payload);
    }

    /**
     * @param  array<string, mixed>  $input
     * @return array<string, mixed>
     */
    protected function cleanInput(array $input): array
    {
        return array_filter($input, fn ($v): bool => $v !== null);
    }

    private function resolveAspectSize(string $aspectRatio): ?string
    {
        $map = $this->isProFamily() ? self::ASPECT_TO_SIZE_MAP_PRO : self::ASPECT_TO_SIZE_MAP;

        if ($aspectRatio === 'as_input_image') {
            return $map[self::DEFAULT_ASPECT_FALLBACK] ?? null;
        }

        return $map[$aspectRatio] ?? null;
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

            if ($key === 'controls' && is_array($value) && array_is_list($value)) {
                throw new ProviderResponseException(
                    "Model_setting 'controls' must be an associative array (object) with string keys, not a list, for model '".static::model()."'.",
                    meta: ['field' => 'model_settings.controls', 'model' => static::model()],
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

        if (isset($providedSettings['style'], $providedSettings['style_id'])
            && $providedSettings['style'] !== null
            && $providedSettings['style_id'] !== null) {
            throw new ProviderResponseException(
                "Model_setting 'style' and 'style_id' are mutually exclusive for model '".static::model()."'.",
                meta: ['field' => 'model_settings', 'model' => static::model()],
            );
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

        $effectiveAspectRatio = $this->resolveAspectRatioValue($request);
        $mergedSettings = $this->mergeModelSettings($request);

        $effectiveDimensions = $request->dimensions;
        if ($request->resolution !== null && $request->resolution !== '' && $request->resolution !== '0' && $this->deterministicAdaptationPath('resolution') === 'dimensions') {
            $effectiveDimensions = $this->canonicalResolutionTier->toDimensions($request->resolution, $request->aspectRatio);
        }

        return new ImageGenerationRequestData(
            model: $request->model,
            prompt: $request->prompt,
            webhookUrl: $request->webhookUrl,
            inputImages: null,
            resolution: null,
            dimensions: $effectiveDimensions,
            aspectRatio: $effectiveAspectRatio,
            format: $request->format,
            quality: null,
            modelSettings: $mergedSettings !== [] ? $mergedSettings : null,
        );
    }

    private function resolveAspectRatioValue(ImageGenerationRequestData $request): ?string
    {
        $ratio = $request->aspectRatio ?? null;

        if ($ratio === null || $ratio === '' || $ratio === '0' || $ratio === 'as_input_image') {
            return self::DEFAULT_ASPECT_FALLBACK;
        }

        return $ratio;
    }

    protected function checkUnsupportedExplicitFields(ImageGenerationRequestData $request): ?ProviderResponseException
    {
        if ($request->inputImages !== null) {
            return new ProviderResponseException(
                'Model '.static::model().' does not support input images.',
                meta: ['model' => static::model(), 'field' => 'input_images'],
            );
        }

        if ($request->resolution !== null && $request->resolution !== '' && $request->resolution !== '0') {
            if ($this->deterministicAdaptationPath('resolution') === null) {
                return new ProviderResponseException(
                    'Model '.static::model().' does not support explicit resolution.',
                    meta: ['model' => static::model(), 'field' => 'resolution'],
                );
            }
        }

        if ($request->format !== null && $request->format !== '' && $request->format !== '0') {
            if ($this->isVector() && $request->format !== 'svg') {
                return new ProviderResponseException(
                    'Model '.static::model().' only supports svg format.',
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

        return null;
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
                    code: 'recraft_no_data',
                    message: 'Recraft response contained no image data.',
                    meta: [],
                ),
            );
        }

        $response = $this->normalizeSuccess($payload, $record);

        if ($response->images === []) {
            $failureCode = $this->lastSizeViolationCode ?? 'recraft_no_images';
            $failureMessage = $this->lastSizeViolationCode !== null
                ? 'Recraft inline image exceeds size limits.'
                : 'Recraft response contained no usable images.';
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

        $isVector = $this->isVector();
        $defaultMime = $isVector ? 'image/svg+xml' : 'image/png';
        $defaultFormat = $isVector ? 'svg' : 'png';

        $emptyResponse = fn (): ImageGenerationResponseData => new ImageGenerationResponseData(
            model: static::model(),
            provider: static::provider(),
            prompt: $record->request_payload['prompt'] ?? '',
            images: [],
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
                $this->lastSizeViolationCode = 'recraft_inline_image_too_large';

                logger()->warning('Recraft inline image rejected: estimated size exceeds per-image limit', [
                    'model' => static::model(),
                    'estimated_bytes' => $estimatedBytes,
                    'limit_bytes' => self::MAX_INLINE_IMAGE_BYTES,
                ]);

                return $emptyResponse();
            }

            $aggregateEstimated += $estimatedBytes;

            if ($aggregateEstimated > self::MAX_AGGREGATE_INLINE_IMAGE_BYTES) {
                $this->lastSizeViolationCode = 'recraft_inline_image_too_large';

                logger()->warning('Recraft inline images rejected: aggregate estimated size exceeds limit', [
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
                    $this->lastSizeViolationCode = 'recraft_inline_image_too_large';

                    logger()->warning('Recraft inline image rejected: decoded size exceeds per-image limit', [
                        'model' => static::model(),
                        'decoded_bytes' => strlen($decoded),
                        'limit_bytes' => self::MAX_INLINE_IMAGE_BYTES,
                    ]);

                    return $emptyResponse();
                }

                $images[] = new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: $defaultMime,
                    binaryPayload: $decoded,
                    sourceUrl: null,
                    format: $defaultFormat,
                );

                continue;
            }

            $url = $item['url'] ?? null;
            if (is_string($url) && $url !== '' && $url !== '0') {
                $images[] = new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: $defaultMime,
                    binaryPayload: null,
                    sourceUrl: $url,
                    format: $defaultFormat,
                );
            }
        }

        $requestPayload = $record->request_payload ?? [];

        return new ImageGenerationResponseData(
            model: static::model(),
            provider: static::provider(),
            prompt: $requestPayload['prompt'] ?? '',
            images: $images,
        );
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeFailure(array $payload, ImageGenerationRequestRecord $record): NormalizedFailureData
    {
        $error = $payload['error'] ?? ($payload['message'] ?? null);
        $rawMessage = is_string($error) ? $error : 'Unknown error';

        logger()->warning('Recraft generation failure', [
            'request_id' => (string) $record->getKey(),
            'model' => static::model(),
            'error_hash' => hash('sha256', $rawMessage),
        ]);

        return new NormalizedFailureData(
            code: 'recraft_error',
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
