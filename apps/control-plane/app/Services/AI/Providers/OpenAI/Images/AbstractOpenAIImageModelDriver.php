<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\OpenAI\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractImageModelDriver;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;

abstract class AbstractOpenAIImageModelDriver extends AbstractImageModelDriver
{
    protected const DEFAULT_ASPECT_FALLBACK = '1:1';

    /**
     * @var array<string, string>
     */
    protected const ASPECT_TO_SIZE_MAP = [
        '1:1' => '1024x1024',
        '3:2' => '1536x1024',
        '2:3' => '1024x1536',
    ];

    private const int MAX_INLINE_IMAGE_BYTES = 25 * 1024 * 1024;

    private const int MAX_AGGREGATE_INLINE_IMAGE_BYTES = 100 * 1024 * 1024;

    private ?string $lastSizeViolationCode = null;

    /**
     * @return array<int, string>
     */
    abstract protected function openAiFormatValues(): array;

    abstract protected function inputImageFieldMode(): string;

    abstract protected function supportsAspectRatio(): bool;

    abstract protected function supportsFormat(): bool;

    abstract protected function supportsQuality(): bool;

    abstract protected function supportsResolution(): bool;

    abstract protected function supportsDimensions(): bool;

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

    protected function resolveOpenAiFormatValue(ImageGenerationRequestData $request): string
    {
        $format = $request->format ?? ($this->defaultValues()['format'] ?? 'webp');

        if (! in_array($format, $this->openAiFormatValues(), true)) {
            $format = 'png';
        }

        return $format;
    }

    protected function resolveOutputCompressionValue(ImageGenerationRequestData $request): ?int
    {
        if (! $this->supportsQuality()) {
            return null;
        }

        return $request->quality ?? ($this->defaultValues()['quality'] ?? null);
    }

    protected function resolveAspectRatioValue(ImageGenerationRequestData $request): ?string
    {
        if (! $this->supportsAspectRatio()) {
            return null;
        }

        $ratio = $request->aspectRatio ?? null;
        if ($ratio === null || $ratio === '' || $ratio === '0' || $ratio === 'as_input_image') {
            return null;
        }

        if (! array_key_exists($ratio, self::ASPECT_TO_SIZE_MAP)) {
            return null;
        }

        return $ratio;
    }

    protected function resolveSizeValue(ImageGenerationRequestData $request): ?string
    {
        if (! $this->supportsAspectRatio()) {
            return null;
        }

        $ratio = $request->aspectRatio ?? null;
        if ($ratio === null || $ratio === '' || $ratio === '0' || $ratio === 'as_input_image') {
            return null;
        }

        return self::ASPECT_TO_SIZE_MAP[$ratio] ?? null;
    }

    /**
     * @param  InputImageData[]|null  $images
     * @return array<int, string>|null
     */
    protected function resolveInputImagesForEdits(?array $images): ?array
    {
        if ($images === null || $images === []) {
            return null;
        }

        return $this->imageInputNormalizer->toDataUriArray($images);
    }

    public function buildProviderPayload(ImageGenerationRequestData $request): array
    {
        $inputImages = $request->inputImages;
        $settings = $this->mergeModelSettings($request);

        $payload = [
            'model' => static::upstreamModel(),
            'prompt' => $request->prompt,
        ];

        $format = $this->resolveOpenAiFormatValue($request);
        $payload['output_format'] = $format;

        $compression = $this->resolveOutputCompressionValue($request);
        if ($compression !== null && in_array($format, ['jpeg', 'webp'], true)) {
            $payload['output_compression'] = $compression;
        }

        $size = $this->resolveSizeValue($request);
        if ($size !== null) {
            $payload['size'] = $size;
        }

        if (isset($settings['quality_mode'])) {
            $payload['quality'] = $settings['quality_mode'];
        }
        if (isset($settings['background'])) {
            $payload['background'] = $settings['background'];
        }
        if (isset($settings['moderation'])) {
            $payload['moderation'] = $settings['moderation'];
        }
        if (isset($settings['number_of_images'])) {
            $payload['n'] = $settings['number_of_images'];
        }

        $resolvedImages = $this->resolveInputImagesForEdits($inputImages);
        if ($resolvedImages !== null && $resolvedImages !== []) {
            $payload['images'] = array_map(
                fn (string $uri): array => ['image_url' => $uri],
                $resolvedImages,
            );

            if (isset($settings['input_fidelity'])) {
                $payload['input_fidelity'] = $settings['input_fidelity'];
            }
        }

        return $this->cleanInput($payload);
    }

    /**
     * @return string 'generations' | 'edits'
     */
    public function resolveOpenAiEndpoint(ImageGenerationRequestData $request): string
    {
        if ($request->inputImages !== null && $request->inputImages !== []) {
            return 'edits';
        }

        return 'generations';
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
        $effectiveFormat = $this->resolveOpenAiFormatValue($request);
        $effectiveQuality = $this->resolveOutputCompressionValue($request);
        $mergedSettings = $this->mergeModelSettings($request);

        $effectiveDimensions = $request->dimensions;

        if ($request->resolution !== null && $request->resolution !== '' && $request->resolution !== '0') {
            $adaptation = $this->deterministicAdaptationPath('resolution');
            if ($adaptation === 'dimensions') {
                $effectiveDimensions = $this->canonicalResolutionTier->toDimensions($request->resolution, $request->aspectRatio);
            } elseif ($adaptation === 'quality_mode') {
                $mergedSettings['quality_mode'] = static::mapResolutionToQualityMode($request->resolution);
            }
        }

        if ($request->dimensions !== null && $this->deterministicAdaptationPath('dimensions') === 'aspect_ratio' && $effectiveAspectRatio === null) {
            $effectiveAspectRatio = $this->deriveAspectRatioFromDimensions(
                $request->dimensions,
                array_keys(self::ASPECT_TO_SIZE_MAP),
            );
        }

        return new ImageGenerationRequestData(
            model: $request->model,
            prompt: $request->prompt,
            webhookUrl: $request->webhookUrl,
            inputImages: $request->inputImages,
            resolution: null,
            dimensions: $effectiveDimensions,
            aspectRatio: $effectiveAspectRatio,
            format: $effectiveFormat,
            quality: $effectiveQuality,
            modelSettings: $mergedSettings !== [] ? $mergedSettings : null,
        );
    }

    protected function checkUnsupportedExplicitFields(ImageGenerationRequestData $request): ?ProviderResponseException
    {
        if ($request->inputImages !== null && $this->inputImageFieldMode() === 'none') {
            return new ProviderResponseException(
                'Model '.static::model().' does not support input images.',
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
            if ($this->deterministicAdaptationPath('dimensions') === null) {
                return new ProviderResponseException(
                    'Model '.static::model().' does not support explicit dimensions.',
                    meta: ['model' => static::model(), 'field' => 'dimensions'],
                );
            }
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
                    code: 'openai_no_data',
                    message: 'OpenAI response contained no image data.',
                    meta: [],
                ),
            );
        }

        $response = $this->normalizeSuccess($payload, $record);

        if ($response->images === []) {
            $failureCode = $this->lastSizeViolationCode ?? 'openai_no_b64_images';
            $failureMessage = $this->lastSizeViolationCode !== null
                ? 'OpenAI inline image exceeds size limits.'
                : 'OpenAI response contained no b64_json image payloads.';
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
        $resolvedFormat = null;

        $data = $payload['data'] ?? [];
        if (! is_array($data)) {
            $data = [];
        }

        $requestPayload = $record->request_payload ?? [];
        $effectiveFormat = $requestPayload['format'] ?? 'png';

        $emptyResponse = fn (): ImageGenerationResponseData => new ImageGenerationResponseData(
            model: static::model(),
            provider: static::provider(),
            prompt: $requestPayload['prompt'] ?? '',
            images: [],
            format: null,
        );

        $aggregateEstimated = 0;

        foreach ($data as $item) {
            if (! is_array($item)) {
                continue;
            }

            $b64Json = $item['b64_json'] ?? null;
            if (! is_string($b64Json) || $b64Json === '') {
                continue;
            }

            $estimatedBytes = (int) floor(strlen($b64Json) * 3 / 4);

            if ($estimatedBytes > self::MAX_INLINE_IMAGE_BYTES) {
                $this->lastSizeViolationCode = 'openai_inline_image_too_large';

                logger()->warning('OpenAI inline image rejected: estimated size exceeds per-image limit', [
                    'model' => static::model(),
                    'estimated_bytes' => $estimatedBytes,
                    'limit_bytes' => self::MAX_INLINE_IMAGE_BYTES,
                ]);

                return $emptyResponse();
            }

            $aggregateEstimated += $estimatedBytes;

            if ($aggregateEstimated > self::MAX_AGGREGATE_INLINE_IMAGE_BYTES) {
                $this->lastSizeViolationCode = 'openai_inline_image_too_large';

                logger()->warning('OpenAI inline images rejected: aggregate estimated size exceeds limit', [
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

            $b64Json = $item['b64_json'] ?? null;
            if (! is_string($b64Json) || $b64Json === '') {
                continue;
            }

            $decoded = base64_decode($b64Json, true);
            if ($decoded === false) {
                continue;
            }

            if (strlen($decoded) > self::MAX_INLINE_IMAGE_BYTES) {
                $this->lastSizeViolationCode = 'openai_inline_image_too_large';

                logger()->warning('OpenAI inline image rejected: decoded size exceeds per-image limit', [
                    'model' => static::model(),
                    'decoded_bytes' => strlen($decoded),
                    'limit_bytes' => self::MAX_INLINE_IMAGE_BYTES,
                ]);

                return $emptyResponse();
            }

            $mimeType = $this->mimeTypeForFormat($effectiveFormat);

            if ($resolvedFormat === null) {
                $resolvedFormat = $effectiveFormat;
            }

            $images[] = new GeneratedImageData(
                providerAssetId: null,
                mimeType: $mimeType,
                binaryPayload: $decoded,
                sourceUrl: null,
                format: $effectiveFormat,
            );
        }

        return new ImageGenerationResponseData(
            model: static::model(),
            provider: static::provider(),
            prompt: $requestPayload['prompt'] ?? '',
            images: $images,
            format: $resolvedFormat,
        );
    }

    protected function resolveEffectiveSizeFromRecord(ImageGenerationRequestRecord $record): string
    {
        $aspectRatio = $record->effective_payload['aspect_ratio'] ?? null;

        return self::ASPECT_TO_SIZE_MAP[$aspectRatio] ?? '1024x1024';
    }

    protected function mimeTypeForFormat(string $format): string
    {
        return match ($format) {
            'jpeg' => 'image/jpeg',
            'webp' => 'image/webp',
            default => 'image/png',
        };
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeFailure(array $payload, ImageGenerationRequestRecord $record): NormalizedFailureData
    {
        $error = $payload['error'] ?? [];
        $code = is_array($error) ? ($error['code'] ?? 'openai_error') : 'openai_error';
        $message = is_array($error) ? ($error['message'] ?? 'Unknown error') : (string) $error;

        logger()->warning('OpenAI generation failure', [
            'request_id' => (string) $record->getKey(),
            'model' => static::model(),
            'error_code' => $code,
        ]);

        return new NormalizedFailureData(
            code: $code,
            message: 'Image generation failed',
            meta: [
                'error_hash' => hash('sha256', $message),
            ],
        );
    }
}
