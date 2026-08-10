<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;

final readonly class ErrorNormalizer
{
    /**
     * Safe scalar meta keys allowed from provider exception meta.
     */
    private const array SAFE_EXCEPTION_META_KEYS = ['error_code', 'error_hash', 'error_type', 'driver_class'];

    /**
     * Safe scalar meta keys allowed from provider submission result meta.
     */
    private const array SAFE_SUBMISSION_META_KEYS = ['error_code', 'error_hash', 'error_type', 'http_status'];

    public static function fromException(ProviderResponseException|ProviderTransportException $e): NormalizedFailureData
    {
        if ($e instanceof ProviderTransportException) {
            return new NormalizedFailureData(
                code: 'provider_transport_error',
                message: 'Provider transport error occurred.',
                meta: self::extractSafeMeta($e->meta, self::SAFE_EXCEPTION_META_KEYS),
            );
        }

        $code = match ($e->statusCode) {
            400 => 'provider_400',
            401 => 'provider_401',
            402 => 'provider_402',
            403 => 'provider_403',
            404 => 'provider_404',
            408 => 'provider_timeout',
            413 => 'provider_413',
            422 => 'provider_422',
            429 => 'provider_429',
            default => match (true) {
                $e->statusCode >= 500 => 'provider_5xx',
                $e->statusCode >= 400 => 'provider_4xx',
                default => 'provider_unknown_error',
            },
        };

        $message = match ($code) {
            'provider_400' => 'Provider rejected the request as invalid.',
            'provider_401' => 'Provider authentication failed.',
            'provider_402' => 'Provider payment required.',
            'provider_403' => 'Provider denied access.',
            'provider_404' => 'Provider resource not found.',
            'provider_413' => 'Provider rejected request as too large.',
            'provider_422' => 'Provider rejected request parameters.',
            'provider_timeout' => 'Provider request timed out.',
            'provider_429' => 'Provider rate limit exceeded.',
            'provider_5xx' => 'Provider server error occurred.',
            'provider_4xx' => 'Provider client error occurred.',
            default => 'Provider returned an unexpected error.',
        };

        $meta = array_merge(
            ['http_status' => $e->statusCode],
            self::extractSafeMeta($e->meta, self::SAFE_EXCEPTION_META_KEYS),
        );

        return new NormalizedFailureData(code: $code, message: $message, meta: $meta);
    }

    public static function fromFailedSubmission(ProviderSubmissionResultData $submission): NormalizedFailureData
    {
        return new NormalizedFailureData(
            code: $submission->meta['failure_code'] ?? 'submission_failure',
            message: $submission->meta['failure_message'] ?? 'Generation submission failed.',
            meta: self::extractSafeMeta($submission->meta, self::SAFE_SUBMISSION_META_KEYS),
        );
    }

    /**
     * Derive a failure classification code from a provider exception.
     * Used by FallbackOrchestrator for fallback retryability gating.
     */
    public static function classifyException(ProviderResponseException|ProviderTransportException $e): string
    {
        if ($e instanceof ProviderTransportException) {
            return 'provider_transport_error';
        }

        return match ($e->statusCode) {
            400 => 'provider_400',
            401 => 'provider_401',
            402 => 'provider_402',
            403 => 'provider_403',
            404 => 'provider_404',
            408 => 'provider_timeout',
            413 => 'provider_413',
            422 => 'provider_422',
            429 => 'provider_429',
            default => match (true) {
                $e->statusCode >= 500 => 'provider_5xx',
                $e->statusCode >= 400 => 'provider_4xx',
                default => 'provider_unknown_error',
            },
        };
    }

    /**
     * Extract only safe scalar metadata keys from the given meta array.
     *
     * @param  array<string, mixed>  $meta
     * @param  list<string>  $allowedKeys
     * @return array<string, mixed>
     */
    private static function extractSafeMeta(array $meta, array $allowedKeys): array
    {
        $safe = [];

        foreach ($allowedKeys as $key) {
            if (! isset($meta[$key])) {
                continue;
            }

            $value = $meta[$key];

            if (! is_string($value) && ! is_int($value)) {
                continue;
            }

            if ($value === '' || $value === 0) {
                continue;
            }

            if (is_string($value) && trim($value) === '') {
                continue;
            }

            $safe[$key] = $value;
        }

        return $safe;
    }
}
