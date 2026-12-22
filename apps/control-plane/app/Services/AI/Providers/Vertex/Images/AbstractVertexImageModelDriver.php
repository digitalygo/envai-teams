<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Vertex\Images;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractImageModelDriver;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\ProviderResponseException;

abstract class AbstractVertexImageModelDriver extends AbstractImageModelDriver
{
    protected const DEFAULT_ASPECT_RATIO = '1:1';

    private const int MAX_INLINE_IMAGE_BYTES = 50 * 1024 * 1024;

    /**
     * @return array<int, string>
     */
    abstract protected function allowedAspectRatios(): array;

    /**
     * @return array<int, string>
     */
    abstract protected function resolutionTiers(): array;

    /**
     * @return array<string, string>
     */
    abstract protected function resolutionMap(): array;

    public function normalizeRequest(ImageGenerationRequestData $request): ImageGenerationRequestData
    {
        $this->validateSupportedFields($request);
        $this->validateInputImageTypes($request);
        $this->validateModelSettings($request);

        $effectiveFormat = $this->resolveFormatValue($request);
        $effectiveAspectRatio = $this->resolveAspectRatio($request->aspectRatio);

        $effectiveResolution = $this->resolveEffectiveCanonicalResolution($request);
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
            format: $effectiveFormat !== null ? $this->imageFormatConverter->providerToCanonical($effectiveFormat) : null,
            quality: null,
            modelSettings: null,
        );
    }

    private function validateInputImageTypes(ImageGenerationRequestData $request): void
    {
        $images = $request->inputImages;
        if ($images === null || $images === []) {
            return;
        }

        foreach ($images as $img) {
            if ($img->type === InputImageType::Url) {
                throw new ProviderResponseException(
                    'Vertex models do not support input_images of type url. Use base64 or upload_id.',
                    meta: ['model' => static::model()],
                );
            }
        }
    }

    private function validateModelSettings(ImageGenerationRequestData $request): void
    {
        $settings = $request->modelSettings;
        if ($settings !== null && $settings !== []) {
            throw new ProviderResponseException(
                'Vertex models do not support model_settings.',
                meta: ['model' => static::model()],
            );
        }
    }

    protected function resolveAspectRatio(?string $aspectRatio): string
    {
        $allowed = $this->allowedAspectRatios();

        if ($aspectRatio === null || $aspectRatio === '' || $aspectRatio === '0') {
            return self::DEFAULT_ASPECT_RATIO;
        }

        if ($aspectRatio === 'as_input_image') {
            return self::DEFAULT_ASPECT_RATIO;
        }

        if (in_array($aspectRatio, $allowed, true)) {
            return $aspectRatio;
        }

        return self::DEFAULT_ASPECT_RATIO;
    }

    protected function resolveResolutionValue(ImageGenerationRequestData $request): ?string
    {
        if ($request->resolution === null || $request->resolution === '' || $request->resolution === '0') {
            return $this->defaultValues()['resolution'] ?? null;
        }

        $map = $this->resolutionMap();
        if (isset($map[$request->resolution])) {
            return $map[$request->resolution];
        }

        $requestedTier = $this->canonicalResolutionTier->tierToFloat($request->resolution);
        $available = $this->resolutionTiers();
        $numericTiers = array_map('intval', $available);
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

    protected function resolveEffectiveCanonicalResolution(ImageGenerationRequestData $request): ?string
    {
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
        $numericTiers = array_map('intval', $available);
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

    protected function tierToCanonical(string $numericTier): string
    {
        return "{$numericTier}k";
    }

    protected function resolveFormatValue(ImageGenerationRequestData $request): ?string
    {
        $format = $request->format ?? null;
        if ($format === null || $format === '' || $format === '0') {
            return $this->defaultValues()['format'] ?? null;
        }

        return $this->imageFormatConverter->canonicalToProvider($format);
    }

    protected function mimeTypeForFormat(?string $format): string
    {
        return match ($format) {
            'jpeg', 'jpg' => 'image/jpeg',
            'webp' => 'image/png',
            default => 'image/png',
        };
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
        $parts = [];

        $parts[] = ['text' => $request->prompt];

        $images = $request->inputImages;
        if ($images !== null && $images !== []) {
            foreach ($images as $img) {
                if (str_starts_with($img->payload, 'data:')) {
                    $commaPos = strpos($img->payload, ',');
                    $data = $commaPos !== false ? substr($img->payload, $commaPos + 1) : $img->payload;
                } else {
                    $data = $img->payload;
                }

                $actualMime = $this->imageInputNormalizer->validateBase64ImageContent($data);

                $parts[] = [
                    'inlineData' => [
                        'mimeType' => $actualMime,
                        'data' => $data,
                    ],
                ];
            }
        }

        $generationConfig = [
            'responseModalities' => ['IMAGE', 'TEXT'],
            'imageConfig' => [],
        ];

        $format = $this->resolveFormatValue($request);
        $mimeType = $format !== null ? $this->mimeTypeForFormat($format) : null;
        if ($mimeType !== null) {
            $generationConfig['imageConfig']['imageOutputOptions'] = [
                'mimeType' => $mimeType,
            ];
        }

        $aspectRatio = $this->resolveAspectRatio($request->aspectRatio);
        $generationConfig['imageConfig']['aspectRatio'] = $aspectRatio;

        $resolution = $this->resolveResolutionValue($request);
        if ($resolution !== null) {
            $generationConfig['imageConfig']['imageSize'] = $resolution;
        }

        if ($generationConfig['imageConfig'] === []) {
            unset($generationConfig['imageConfig']);
        }

        return $this->cleanInput([
            'contents' => [
                [
                    'role' => 'user',
                    'parts' => $parts,
                ],
            ],
            'generationConfig' => $generationConfig,
        ]);
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function interpretLifecyclePayload(array $payload, ImageGenerationRequestRecord $record): LifecycleUpdateData
    {
        $candidates = $payload['candidates'] ?? null;

        if (! is_array($candidates) || $candidates === []) {
            return new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: new NormalizedFailureData(
                    code: 'vertex_no_candidates',
                    message: 'Vertex response contained no candidates.',
                    meta: [],
                ),
            );
        }

        $candidate = $candidates[0] ?? [];
        if (! is_array($candidate)) {
            return new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: new NormalizedFailureData(
                    code: 'vertex_invalid_candidate',
                    message: 'Vertex response candidate was malformed.',
                    meta: [],
                ),
            );
        }

        $finishReason = $candidate['finishReason'] ?? null;
        $safetyRatings = $candidate['safetyRatings'] ?? [];

        $localSafetyBlocked = false;
        $providerBlocked = $finishReason === 'SAFETY';
        if (is_array($safetyRatings)) {
            foreach ($safetyRatings as $rating) {
                if (! is_array($rating)) {
                    continue;
                }

                if (($rating['blocked'] ?? null) === true) {
                    $localSafetyBlocked = true;
                    $providerBlocked = true;

                    break;
                }

                if (in_array($rating['category'] ?? null, ['HARM_CATEGORY_SEXUALLY_EXPLICIT', 'HARM_CATEGORY_HATE_SPEECH', 'HARM_CATEGORY_DANGEROUS_CONTENT'], true)) {
                    $probability = $rating['probability'] ?? '';
                    if (in_array($probability, ['HIGH', 'MEDIUM'], true)) {
                        $localSafetyBlocked = true;
                    }
                }
            }
        }

        if ($finishReason === 'SAFETY' || $localSafetyBlocked) {
            return new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: new NormalizedFailureData(
                    code: 'vertex_safety_block',
                    message: 'Image generation blocked by safety filters',
                    meta: ['finish_reason' => $finishReason],
                ),
                providerConfirmedFailure: $providerBlocked,
            );
        }

        $response = $this->normalizeSuccess($payload, $record);

        if ($response->images === []) {
            return new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: new NormalizedFailureData(
                    code: 'vertex_no_image_parts',
                    message: 'Vertex response contained no generated image payloads.',
                    meta: [],
                ),
            );
        }

        return new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: $response,
        );
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeSuccess(array $payload, ImageGenerationRequestRecord $record): ImageGenerationResponseData
    {
        $images = [];
        $resolvedFormat = null;

        $candidates = $payload['candidates'] ?? [];
        if (! is_array($candidates)) {
            $candidates = [];
        }

        foreach ($candidates as $candidate) {
            if (! is_array($candidate)) {
                continue;
            }

            $content = $candidate['content'] ?? [];
            $parts = $content['parts'] ?? [];
            if (! is_array($parts)) {
                continue;
            }

            foreach ($parts as $part) {
                if (! is_array($part)) {
                    continue;
                }

                $inlineData = $part['inlineData'] ?? null;
                if (! is_array($inlineData)) {
                    continue;
                }

                $data = $inlineData['data'] ?? null;
                if (! is_string($data) || $data === '') {
                    continue;
                }

                $estimatedBytes = (int) floor(strlen($data) * 3 / 4);
                if ($estimatedBytes > self::MAX_INLINE_IMAGE_BYTES) {
                    logger()->warning('Vertex inline image skipped: estimated size exceeds limit', [
                        'model' => static::model(),
                        'estimated_bytes' => $estimatedBytes,
                        'limit_bytes' => self::MAX_INLINE_IMAGE_BYTES,
                    ]);

                    continue;
                }

                $decoded = base64_decode($data, true);
                if ($decoded === false) {
                    continue;
                }

                if (strlen($decoded) > self::MAX_INLINE_IMAGE_BYTES) {
                    logger()->warning('Vertex inline image skipped: decoded size exceeds limit', [
                        'model' => static::model(),
                        'decoded_bytes' => strlen($decoded),
                        'limit_bytes' => self::MAX_INLINE_IMAGE_BYTES,
                    ]);

                    continue;
                }

                $mimeType = $inlineData['mimeType'] ?? 'image/png';
                $format = $this->imageFormatConverter->providerToCanonical(
                    $this->formatFromMimeType($mimeType),
                );

                if ($resolvedFormat === null) {
                    $resolvedFormat = $format;
                }

                $images[] = new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: $mimeType,
                    binaryPayload: $decoded,
                    sourceUrl: null,
                    format: $format,
                );
            }
        }

        $requestPayload = $record->request_payload ?? [];

        return new ImageGenerationResponseData(
            model: static::model(),
            provider: static::provider(),
            prompt: $requestPayload['prompt'] ?? '',
            images: $images,
            format: $resolvedFormat,
        );
    }

    /**
     * @param  array<string, mixed>  $payload
     */
    public function normalizeFailure(array $payload, ImageGenerationRequestRecord $record): NormalizedFailureData
    {
        $error = $payload['error'] ?? [];
        $code = is_array($error) ? ($error['code'] ?? 'vertex_error') : 'vertex_error';
        $message = is_array($error) ? ($error['message'] ?? 'Unknown error') : (string) $error;

        logger()->warning('Vertex generation failure', [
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

    public function calculatePrice(ImageGenerationRequestRecord $record, ImageGenerationResponseData $response): ?PriceData
    {
        return null;
    }

    private function formatFromMimeType(string $mimeType): string
    {
        return match ($mimeType) {
            'image/jpeg' => 'jpg',
            'image/webp' => 'webp',
            default => 'png',
        };
    }
}
