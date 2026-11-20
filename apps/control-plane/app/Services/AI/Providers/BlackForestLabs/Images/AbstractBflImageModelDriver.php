<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BlackForestLabs\Images;

use App\Models\ImageGenerationAttemptRecord;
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
use App\Services\Billing\FallbackBillingPolicy;
use Brick\Math\BigDecimal;
use Brick\Math\Exception\MathException;
use Brick\Math\RoundingMode;

abstract class AbstractBflImageModelDriver extends AbstractImageModelDriver
{
    private const string DEFAULT_ASPECT_FALLBACK = '1:1';

    public static function provider(): string
    {
        return 'black-forest-labs';
    }

    abstract protected function mapCanonicalToInput(ImageGenerationRequestData $request): array;

    abstract protected function acceptsInputImages(): bool;

    abstract protected function supportsAspectRatio(): bool;

    abstract protected function supportsFormat(): bool;

    abstract protected function supportsQuality(): bool;

    abstract protected function supportsResolution(): bool;

    abstract protected function supportsDimensions(): bool;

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
            return self::DEFAULT_ASPECT_FALLBACK;
        }

        $ratio = $request->aspectRatio ?? null;

        if ($ratio === null || $ratio === '' || $ratio === '0' || $ratio === 'as_input_image') {
            return self::DEFAULT_ASPECT_FALLBACK;
        }

        return $ratio;
    }

    /**
     * @return array<int, string>|null null means all canonical raster formats supported
     */
    protected function supportedUpstreamFormats(): ?array
    {
        return null;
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

        return $this->clampUpstreamFormat($format);
    }

    protected function clampUpstreamFormat(string $canonicalFormat): string
    {
        $allowed = $this->supportedUpstreamFormats();

        if ($allowed !== null && ! in_array($canonicalFormat, $allowed, true)) {
            return $this->defaultValues()['format'] ?? 'png';
        }

        return $canonicalFormat;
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

        $canonicalFormat = $this->resolveNormalizedCanonicalFormat($request, $effectiveFormat);

        $effectiveDimensions = $request->dimensions;
        if ($effectiveResolution === null && $request->resolution !== null && $request->resolution !== '' && $request->resolution !== '0' && $this->deterministicAdaptationPath('resolution') === 'dimensions') {
            $effectiveDimensions = $this->canonicalResolutionTier->toDimensions($request->resolution, $request->aspectRatio);
        }

        return new ImageGenerationRequestData(
            model: $request->model,
            prompt: $request->prompt,
            webhookUrl: $request->webhookUrl,
            inputImages: $request->inputImages,
            inputImage: $request->inputImage,
            maskImage: $request->maskImage,
            objectsImage: $request->objectsImage,
            resolution: $effectiveResolution,
            dimensions: $effectiveDimensions,
            aspectRatio: $effectiveAspectRatio,
            format: $canonicalFormat,
            quality: $effectiveQuality,
            modelSettings: $mergedSettings !== [] ? $mergedSettings : null,
        );
    }

    /**
     * Preserve original canonical format intent even when upstream format is clamped.
     */
    private function resolveNormalizedCanonicalFormat(ImageGenerationRequestData $request, ?string $effectiveFormat): ?string
    {
        if ($effectiveFormat === null) {
            return null;
        }

        $explicitFormat = $request->format ?? null;
        if ($explicitFormat !== null && $explicitFormat !== '' && $explicitFormat !== '0') {
            return $explicitFormat;
        }

        return $effectiveFormat;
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
        $status = $this->mapBflStatus($payload['status'] ?? null);

        if ($status->isTerminal() && $status === GenerationStatus::Succeeded) {
            $response = $this->normalizeSuccess($payload, $record);

            if ($response->images === []) {
                return new LifecycleUpdateData(
                    status: GenerationStatus::Processing,
                    meta: [
                        'bfl_status' => $payload['status'] ?? null,
                        'bfl_warning' => 'Ready payload had no valid output URLs; retrying.',
                    ],
                    priceEvidenceRejected: $this->hasRejectedProviderPriceEvidence($payload),
                    priceObservation: $this->extractPriceObservation($payload, 'lifecycle_non_terminal', false),
                );
            }

            $explicitPrice = $this->extractExplicitProviderPrice($payload);
            $priceEvidenceRejected = $explicitPrice === null && $this->hasRejectedProviderPriceEvidence($payload);

            return new LifecycleUpdateData(
                status: $status,
                response: $response,
                price: $this->getPrice($record, $response, $payload),
                priceEvidenceRejected: $priceEvidenceRejected,
                priceObservation: $this->extractPriceObservation($payload, 'terminal_succeeded', $explicitPrice !== null),
            );
        }

        if ($status->isTerminal()) {
            $price = $status === GenerationStatus::Failed ? $this->extractExplicitProviderPrice($payload) : null;
            $priceEvidenceRejected = $status === GenerationStatus::Failed
                && $price === null
                && $this->hasRejectedProviderPriceEvidence($payload);

            return new LifecycleUpdateData(
                status: $status,
                failure: $this->normalizeFailure($payload, $record),
                price: $price,
                providerConfirmedFailure: $status === GenerationStatus::Failed,
                priceEvidenceRejected: $priceEvidenceRejected,
                priceObservation: $this->extractPriceObservation($payload, 'terminal_failed', $price !== null),
            );
        }

        return new LifecycleUpdateData(
            status: $status,
            meta: ['bfl_status' => $payload['status'] ?? null],
            priceEvidenceRejected: $this->hasRejectedProviderPriceEvidence($payload),
            priceObservation: $this->extractPriceObservation($payload, 'lifecycle_non_terminal', false),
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

        $result = $payload['result'] ?? [];

        $imageUrls = $this->extractImageUrls($result);

        foreach ($imageUrls as $url) {
            if ($this->isValidOutputUrl($url)) {
                $images[] = $this->buildGeneratedImage($url, $effectiveFormat);
            }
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

        if (isset($data['url']) && is_string($data['url']) && $data['url'] !== '' && $data['url'] !== '0') {
            $urls[] = $data['url'];
        }

        $candidates = $data['sample'] ?? $data['images'] ?? null;

        if (is_string($candidates) && $candidates !== '' && $candidates !== '0') {
            $urls[] = $candidates;
        } elseif (is_array($candidates) && array_is_list($candidates)) {
            foreach ($candidates as $item) {
                if (is_string($item)) {
                    $urls[] = $item;
                } elseif (is_array($item) && isset($item['url'])) {
                    $urls[] = (string) $item['url'];
                }
            }
        } elseif (is_array($candidates)) {
            foreach ($candidates as $item) {
                if (is_string($item)) {
                    $urls[] = $item;
                } elseif (is_array($item) && isset($item['url'])) {
                    $urls[] = (string) $item['url'];
                }
            }
        }

        return $urls;
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeFailure(array $payload, ImageGenerationRequestRecord $record): NormalizedFailureData
    {
        $status = $payload['status'] ?? null;
        $error = $payload['error'] ?? ($payload['message'] ?? null);
        $rawMessage = is_string($error) ? $error : ($status ?? 'Unknown error');

        logger()->warning('BFL generation failure', [
            'request_id' => (string) $record->getKey(),
            'model' => static::model(),
            'bfl_status' => $status,
            'error_hash' => hash('sha256', $rawMessage),
        ]);

        return new NormalizedFailureData(
            code: 'bfl_error',
            message: 'Image generation failed',
            meta: [
                'bfl_status' => $status,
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

    /**
     * @param  array<string, mixed>  $rawPayload
     */
    public function getPrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response, array $rawPayload): ?PriceData
    {
        $explicitPrice = $this->extractExplicitProviderPrice($rawPayload);
        if ($explicitPrice !== null) {
            return $explicitPrice;
        }

        if ($this->hasRejectedProviderPriceEvidence($rawPayload)) {
            return null;
        }

        if ($this->hasPriorRejectedPriceEvidence($record)) {
            return null;
        }

        return $this->calculatePrice($record, $response);
    }

    /**
     * @param  array<string, mixed>  $rawPayload
     * @return array<string, mixed>|null
     */
    public function extractPriceObservation(array $rawPayload, string $stage, bool $settled): ?array
    {
        $hasCurrency = array_key_exists('currency', $rawPayload) && $rawPayload['currency'] !== null;
        $hasCost = array_key_exists('cost', $rawPayload) && $rawPayload['cost'] !== null;

        if (! $hasCurrency && ! $hasCost) {
            return null;
        }

        $reportedCurrency = null;
        if ($hasCurrency) {
            $reportedCurrency = is_string($rawPayload['currency'])
                ? mb_substr(strtoupper(trim($rawPayload['currency'])), 0, 16)
                : '[invalid_type]';
        }

        $reportedCost = null;
        if ($hasCost) {
            $rawCost = $rawPayload['cost'];
            if (is_bool($rawCost)) {
                $reportedCost = '[bool]';
            } elseif (is_int($rawCost) || is_float($rawCost)) {
                $reportedCost = is_finite((float) $rawCost) ? (string) $rawCost : '[non_finite]';
            } elseif (is_string($rawCost)) {
                $reportedCost = mb_substr(trim($rawCost), 0, 32);
            } else {
                $reportedCost = '[non_scalar]';
            }
        }

        $explicitPrice = $this->extractExplicitProviderPrice($rawPayload);
        $rejected = $explicitPrice === null && $this->hasRejectedProviderPriceEvidence($rawPayload);

        $rejectionReason = null;
        if ($rejected) {
            $rejectionReason = ($reportedCurrency !== null && $reportedCurrency !== 'USD')
                ? 'unsupported_currency'
                : 'malformed_cost';
        }

        return [
            'stage' => $stage,
            'settled' => $settled && $explicitPrice !== null && ! $rejected,
            'rejected' => $rejected,
            'rejection_reason' => $rejectionReason,
            'reported_cost' => $reportedCost,
            'reported_currency' => $reportedCurrency,
            'amount_micros' => $explicitPrice?->amountMicros,
        ];
    }

    private function hasPriorRejectedPriceEvidence(ImageGenerationRequestRecord $record): bool
    {
        $attemptId = $record->current_attempt_id;
        if (! is_string($attemptId) || $attemptId === '') {
            return false;
        }

        $attempt = $record->relationLoaded('attempts')
            ? $record->attempts->first(fn (ImageGenerationAttemptRecord $item): bool => (string) $item->getKey() === $attemptId)
            : ImageGenerationAttemptRecord::query()->whereKey($attemptId)->first();

        if (! $attempt instanceof ImageGenerationAttemptRecord) {
            return false;
        }

        $marker = is_array($attempt->price_breakdown)
            ? ($attempt->price_breakdown[FallbackBillingPolicy::POLICY_KEY] ?? null)
            : null;

        return is_array($marker) && ($marker['price_evidence_rejected'] ?? false) === true;
    }

    public function hasRejectedProviderPriceEvidence(array $rawPayload): bool
    {
        $hasCurrency = array_key_exists('currency', $rawPayload) && $rawPayload['currency'] !== null;
        $hasCost = array_key_exists('cost', $rawPayload) && $rawPayload['cost'] !== null;

        if (! $hasCurrency && ! $hasCost) {
            return false;
        }

        if ($hasCurrency && (! is_string($rawPayload['currency']) || strtoupper(trim($rawPayload['currency'])) !== 'USD')) {
            return true;
        }

        if (! $hasCost) {
            return false;
        }

        return $this->extractExplicitProviderPrice($rawPayload) === null;
    }

    public function extractExplicitProviderPrice(array $rawPayload): ?PriceData
    {
        $currency = $rawPayload['currency'] ?? null;
        if ($currency !== null && (! is_string($currency) || strtoupper(trim($currency)) !== 'USD')) {
            return null;
        }

        $cost = $rawPayload['cost'] ?? null;
        if (is_bool($cost)) {
            return null;
        }

        if (is_int($cost)) {
            $rawCost = (string) $cost;
        } elseif (is_float($cost)) {
            if (! is_finite($cost)) {
                return null;
            }

            $rawCost = (string) $cost;
        } elseif (is_string($cost)) {
            $rawCost = trim($cost);
            if ($rawCost === '' || strlen($rawCost) > 128) {
                return null;
            }

            if (preg_match('/^[+-]?(?:\d+(?:\.\d+)?|\.\d+)(?:[eE][+-]?\d+)?$/', $rawCost) !== 1) {
                return null;
            }

            if (preg_match('/[eE][+-]?(\d+)$/', $rawCost, $expMatches) === 1 && strlen($expMatches[1]) > 4) {
                return null;
            }
        } else {
            return null;
        }

        try {
            $decimal = BigDecimal::of($rawCost);
        } catch (MathException) {
            return null;
        }

        if ($decimal->isNegative()) {
            return null;
        }

        $scaled = $decimal->multipliedBy(10_000)->toScale(0, RoundingMode::HALF_UP);
        if ($scaled->isGreaterThan(PHP_INT_MAX)) {
            return null;
        }

        $amountMicros = $scaled->toInt();

        return new PriceData(
            amountMicros: $amountMicros,
            currency: 'USD',
            source: 'provider',
            breakdown: [
                'bfl_cost_credits' => $decimal->toFloat(),
                'bfl_input_mp' => $rawPayload['input_mp'] ?? null,
                'bfl_output_mp' => $rawPayload['output_mp'] ?? null,
            ],
        );
    }

    protected function computeOutputMegapixels(ImageGenerationRequestRecord $record): float
    {
        [$width, $height] = $this->resolveDimensions($record);

        return round(($width * $height) / 1_000_000, 2);
    }

    protected function computeInputMegapixels(ImageGenerationRequestRecord $record): float
    {
        $imageCount = $this->resolveInputImageCount($record);

        if ($imageCount === 0) {
            return 0.0;
        }

        [$width, $height] = $this->resolveDimensions($record);
        $perImageMp = ($width * $height) / 1_000_000;

        return round($perImageMp * $imageCount, 2);
    }

    /**
     * @return array{int, int}
     */
    private function resolveDimensions(ImageGenerationRequestRecord $record): array
    {
        $effective = $record->effective_payload ?? [];

        if (isset($effective['dimensions']) && is_array($effective['dimensions'])) {
            return [
                (int) ($effective['dimensions']['width'] ?? 1024),
                (int) ($effective['dimensions']['height'] ?? 1024),
            ];
        }

        $payload = $record->request_payload ?? [];

        return [
            (int) ($payload['width'] ?? 1024),
            (int) ($payload['height'] ?? 1024),
        ];
    }

    private function resolveInputImageCount(ImageGenerationRequestRecord $record): int
    {
        $effective = $record->effective_payload ?? [];

        if (isset($effective['input_images']) && is_array($effective['input_images'])) {
            return count($effective['input_images']);
        }

        $payload = $record->request_payload ?? [];

        $count = 0;

        if (isset($payload['input_image']) && is_string($payload['input_image']) && $payload['input_image'] !== '') {
            $count = 1;
        }

        for ($i = 2; $i <= 8; $i++) {
            $key = 'input_image_'.$i;
            if (isset($payload[$key]) && is_string($payload[$key]) && $payload[$key] !== '') {
                $count++;
            }
        }

        return $count;
    }

    /**
     * @return string[]
     */
    private function bflAuthorizedHosts(): array
    {
        return [
            'bfl.ai',
            'delivery.bfl.ai',
        ];
    }

    private function isValidOutputUrl(string $url): bool
    {
        $scheme = parse_url($url, PHP_URL_SCHEME);
        $host = parse_url($url, PHP_URL_HOST);

        if ($scheme !== 'https') {
            return false;
        }

        if ($host === null || $host === '' || $host === '0') {
            return false;
        }

        $host = mb_strtolower($host);
        foreach ($this->bflAuthorizedHosts() as $allowed) {
            $allowedLower = mb_strtolower($allowed);
            if ($host === $allowedLower || str_ends_with($host, '.'.$allowedLower)) {
                return true;
            }
        }

        return false;
    }

    protected function mapBflStatus(?string $bflStatus): GenerationStatus
    {
        return match ($bflStatus) {
            'Ready' => GenerationStatus::Succeeded,
            'Error', 'Failed', 'Request Moderated', 'Content Moderated' => GenerationStatus::Failed,
            'Pending' => GenerationStatus::Queued,
            'Processing', 'In Progress' => GenerationStatus::Processing,
            default => GenerationStatus::Submitted,
        };
    }
}
