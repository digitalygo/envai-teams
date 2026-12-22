<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

use App\Exceptions\MediaPipelineException;
use App\Models\ImageGenerationProviderEvent;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\Media\StagedUploadService;
use Illuminate\Database\UniqueConstraintViolationException;
use Illuminate\Support\Facades\DB;
use Throwable;

final readonly class ProviderEventRecorder
{
    public function __construct(
        private GenerationRetentionGuard $guard,
        private StagedUploadService $stagedUploads,
    ) {}

    /**
     * Keys considered sensitive and always redacted from stored payloads.
     */
    private const array SECRET_KEY_PATTERNS = [
        'authorization', 'auth', 'api_key', 'apiKey', 'apikey',
        'token', 'access_token', 'accessToken',
        'secret', 'signature', 'password', 'credential',
        'private_key', 'privateKey',
    ];

    /**
     * Field paths known to contain binary/image blobs that must be
     * replaced by hash + size (+ mime when derivable).
     */
    private const array BLOB_FIELD_PATHS = [
        'data.*.b64_json',
        'inlineData.data',
        'inline_data.data',
        'b64_json',
        'b64Json',
        'base64',
        'image_bytes',
        'imageBytes',
        'raw_bytes',
        'rawBytes',
    ];

    public function recordSubmitAck(
        ?string $requestId,
        ?string $attemptId,
        string $provider,
        ?string $providerRequestId,
        ?string $providerJobId,
        array $payload,
    ): void {
        $this->store(
            requestId: $requestId,
            attemptId: $attemptId,
            provider: $provider,
            providerEventId: $providerJobId ?? $providerRequestId,
            providerJobId: $providerJobId,
            eventKind: 'submit-ack',
            payload: $payload,
            status: ProviderEventStatus::Accepted,
        );
    }

    public function recordSubmitError(
        ?string $requestId,
        ?string $attemptId,
        string $provider,
        ?string $providerRequestId,
        ?string $providerJobId,
        int $httpStatus,
        array $payload,
    ): void {
        $sanitized = $this->sanitize($payload);

        $sanitized['_http_status'] = $httpStatus;

        $this->store(
            requestId: $requestId,
            attemptId: $attemptId,
            provider: $provider,
            providerEventId: $providerJobId ?? $providerRequestId,
            providerJobId: $providerJobId,
            eventKind: 'submit-error',
            payload: $sanitized,
            status: ProviderEventStatus::Accepted,
        );
    }

    public function recordPolling(
        ?string $requestId,
        ?string $attemptId,
        string $provider,
        ?string $providerRequestId,
        ?string $providerJobId,
        array $payload,
    ): void {
        $this->store(
            requestId: $requestId,
            attemptId: $attemptId,
            provider: $provider,
            providerEventId: $providerJobId ?? $providerRequestId,
            providerJobId: $providerJobId,
            eventKind: 'polling',
            payload: $payload,
            status: ProviderEventStatus::Accepted,
        );
    }

    public function recordPollingError(
        ?string $requestId,
        ?string $attemptId,
        string $provider,
        ?string $providerRequestId,
        ?string $providerJobId,
        int $httpStatus,
        array $payload,
    ): void {
        $sanitized = $this->sanitize($payload);

        $sanitized['_http_status'] = $httpStatus;

        $this->store(
            requestId: $requestId,
            attemptId: $attemptId,
            provider: $provider,
            providerEventId: $providerJobId ?? $providerRequestId,
            providerJobId: $providerJobId,
            eventKind: 'polling-error',
            payload: $sanitized,
            status: ProviderEventStatus::Accepted,
        );
    }

    public function recordWebhook(
        ?string $requestId,
        ?string $attemptId,
        string $provider,
        ?string $providerEventId,
        ?string $providerJobId,
        array $payload,
        ?ProviderEventStatus $status = null,
    ): void {
        $this->store(
            requestId: $requestId,
            attemptId: $attemptId,
            provider: $provider,
            providerEventId: $providerEventId,
            providerJobId: $providerJobId,
            eventKind: 'webhook',
            payload: $payload,
            status: $status ?? ProviderEventStatus::Accepted,
        );
    }

    /**
     * Sanitize a provider payload for safe storage.
     *
     * - Redacts secret/header-like keys.
     * - Replaces binary blob fields with hash + size (+ mime when derivable).
     * - Recursively processes nested arrays.
     *
     * @param  array<string, mixed>  $payload
     * @return array<string, mixed>
     */
    public function sanitize(array $payload): array
    {
        return $this->sanitizeArray($payload);
    }

    /**
     * @param  array<string, mixed>  $payload
     * @return array<string, mixed>
     */
    private function sanitizeArray(array $payload, string $path = ''): array
    {
        $result = [];

        foreach ($payload as $key => $value) {
            $currentPath = $path === '' ? (string) $key : "{$path}.{$key}";

            if ($this->isSecretKey($key)) {
                $result[$key] = '[redacted]';

                continue;
            }

            if (is_array($value)) {
                $result[$key] = $this->sanitizeArray($value, $currentPath);

                continue;
            }

            if ($this->isBlobField($currentPath, $value)) {
                $result[$key] = $this->replaceBlob($value);

                continue;
            }

            if (is_string($value) && ! mb_check_encoding($value, 'UTF-8')) {
                $result[$key] = [
                    '_binary_hash' => hash('sha256', $value),
                    '_binary_size' => strlen($value),
                ];

                continue;
            }

            $result[$key] = $value;
        }

        return $result;
    }

    private function isSecretKey(string|int $key): bool
    {
        $lower = mb_strtolower((string) $key);

        foreach (self::SECRET_KEY_PATTERNS as $pattern) {
            if ($lower === $pattern) {
                return true;
            }

            if (str_contains($lower, $pattern)) {
                return true;
            }
        }

        return false;
    }

    private function isBlobField(string $path, mixed $value): bool
    {
        if (! is_string($value)) {
            return false;
        }

        if (strlen($value) < 100) {
            return false;
        }

        foreach (self::BLOB_FIELD_PATHS as $pattern) {
            if ($this->pathMatchesPattern($path, $pattern)) {
                return true;
            }
        }

        if ($this->isDataUri($value)) {
            return true;
        }

        if ($this->looksLikeBase64Payload($value)) {
            return true;
        }

        return false;
    }

    private function pathMatchesPattern(string $path, string $pattern): bool
    {
        $pathParts = explode('.', $path);
        $patternParts = explode('.', $pattern);

        if (count($pathParts) > count($patternParts)) {
            $pathParts = array_slice($pathParts, -count($patternParts));
        }

        if (count($pathParts) !== count($patternParts)) {
            return false;
        }

        foreach ($patternParts as $i => $p) {
            if ($p === '*') {
                continue;
            }

            $pathPart = $pathParts[$i] ?? '';

            if (mb_strtolower($pathPart) !== mb_strtolower($p)) {
                return false;
            }
        }

        return true;
    }

    private function isDataUri(string $value): bool
    {
        return str_starts_with($value, 'data:');
    }

    private function looksLikeBase64Payload(string $value): bool
    {
        if (! $this->isValidBase64($value)) {
            return false;
        }

        $decodedSize = strlen(base64_decode($value, true));

        return $decodedSize > 100;
    }

    private function isValidBase64(string $value): bool
    {
        $trimmed = rtrim($value, '=');

        return (bool) preg_match('/^[A-Za-z0-9+\/]+$/', $trimmed)
            && base64_decode($value, true) !== false;
    }

    /**
     * Replace a binary/blob value with hash + byte size (+ mime when derivable).
     *
     * _blob_size and _blob_hash use decoded bytes when the value is base64 or
     * data-URI encoded; otherwise they fall back to the raw string.
     *
     * @return array{_blob_hash: string, _blob_size: int, _blob_mime?: string}
     */
    private function replaceBlob(string $value): array
    {
        $decoded = $this->decodePayload($value);

        $result = [
            '_blob_hash' => hash('sha256', $decoded),
            '_blob_size' => strlen($decoded),
        ];

        $mime = $this->deriveMimeType($value);

        if ($mime !== null) {
            $result['_blob_mime'] = $mime;
        }

        return $result;
    }

    /**
     * Decode a possibly-encoded binary payload to its raw bytes.
     */
    private function decodePayload(string $value): string
    {
        if (str_starts_with($value, 'data:')) {
            $commaPos = strpos($value, ',');
            if ($commaPos !== false) {
                $encoded = substr($value, $commaPos + 1);
                $decoded = base64_decode($encoded, true);

                if ($decoded !== false) {
                    return $decoded;
                }
            }

            return $value;
        }

        if ($this->isValidBase64($value)) {
            $decoded = base64_decode($value, true);

            if ($decoded !== false) {
                return $decoded;
            }
        }

        return $value;
    }

    private function deriveMimeType(string $value): ?string
    {
        if (preg_match('/^data:([^;]+);/', $value, $matches)) {
            return $matches[1];
        }

        $header = substr($value, 0, 40);
        $decoded = base64_decode(substr($value, 0, 40), true);

        if ($decoded === false || strlen($decoded) < 8) {
            return null;
        }

        if (str_starts_with($decoded, "\x89PNG")) {
            return 'image/png';
        }

        if (str_starts_with($decoded, "\xFF\xD8\xFF")) {
            return 'image/jpeg';
        }

        if (str_starts_with($decoded, 'RIFF') && str_contains(substr($decoded, 0, 12), 'WEBP')) {
            return 'image/webp';
        }

        if (str_starts_with($decoded, 'GIF8')) {
            return 'image/gif';
        }

        if (str_starts_with($decoded, '<svg')) {
            return 'image/svg+xml';
        }

        return null;
    }

    public function webhookPayloadHash(string $requestId, array $sanitizedPayload): string
    {
        $hashKey = config('envai.media.encryption_enabled') === true
            ? $this->stagedUploads->getGenerationKey($requestId)
            : config('app.key');

        if (! is_string($hashKey) || $hashKey === '') {
            throw MediaPipelineException::retryable();
        }

        $encoded = json_encode($sanitizedPayload, JSON_THROW_ON_ERROR | JSON_INVALID_UTF8_SUBSTITUTE);

        return hash_hmac('sha256', $encoded, $hashKey);
    }

    public function payloadHash(?string $requestId, array $payload): ?string
    {
        $sanitized = $this->sanitize($payload);

        try {
            $encoded = json_encode($sanitized, JSON_THROW_ON_ERROR | JSON_INVALID_UTF8_SUBSTITUTE);
        } catch (\JsonException) {
            $encoded = 'encoding-failure:'.gettype($payload);
        }

        $hashKey = $this->resolveHashKey($requestId);

        if ($hashKey === null) {
            return null;
        }

        return hash_hmac('sha256', $encoded, $hashKey);
    }

    private function resolveHashKey(?string $requestId): ?string
    {
        if ($requestId === null || $requestId === '' || config('envai.media.encryption_enabled') !== true) {
            return (string) config('app.key');
        }

        try {
            return $this->stagedUploads->getGenerationKey($requestId);
        } catch (Throwable) {
            return null;
        }
    }

    private function store(
        ?string $requestId,
        ?string $attemptId,
        string $provider,
        ?string $providerEventId,
        ?string $providerJobId,
        string $eventKind,
        array $payload,
        ProviderEventStatus $status,
    ): void {
        if ($requestId === null || $requestId === '' || $attemptId === null || $attemptId === '') {
            return;
        }

        $sanitizedPayload = $this->sanitize($payload);

        try {
            $encoded = json_encode($sanitizedPayload, JSON_THROW_ON_ERROR | JSON_INVALID_UTF8_SUBSTITUTE);
        } catch (\JsonException) {
            $encoded = 'encoding-failure:'.gettype($payload);
        }

        $hashKey = $this->resolveHashKey($requestId);

        if ($hashKey === null) {
            return;
        }

        if (config('envai.media.encryption_enabled') === true) {
            try {
                $this->stagedUploads->getGenerationKey($requestId);
            } catch (Throwable) {
                return;
            }
        }

        $payloadHash = hash_hmac('sha256', $encoded, $hashKey);

        try {
            DB::transaction(function () use ($requestId, $attemptId, $provider, $providerEventId, $providerJobId, $eventKind, $sanitizedPayload, $payloadHash, $status): void {
                if ($this->guard->activeRequest($requestId, null, true) === null) {
                    return;
                }

                if ($this->guard->activeAttemptForRequest($requestId, $attemptId, true) === null) {
                    return;
                }

                $event = new ImageGenerationProviderEvent;
                $event->request_id = $requestId;
                $event->attempt_id = $attemptId;
                $event->provider = $provider;
                $event->provider_event_id = $providerEventId;
                $event->provider_job_id = $providerJobId;
                $event->event_kind = $eventKind;
                $event->payload_hash = $payloadHash;
                $event->payload = $sanitizedPayload;
                $event->processed_at = now();
                $event->status = $status->value;
                $event->save();
            });
        } catch (UniqueConstraintViolationException) {
        }
    }
}
