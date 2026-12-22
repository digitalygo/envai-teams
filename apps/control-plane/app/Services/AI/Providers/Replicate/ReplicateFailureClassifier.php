<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate;

use App\Services\AI\Data\Responses\NormalizedFailureData;

final readonly class ReplicateFailureClassifier
{
    public const string CODE_REPLICATE_ERROR = 'replicate_error';

    public const string ERROR_TYPE_CONTENT_FILTER = 'content_filter';

    public const string MESSAGE_GENERIC = 'Image generation failed';

    public const string MESSAGE_CONTENT_FILTER = 'Provider blocked the input or output as sensitive.';

    private const string PHRASE_PATTERN = '/\b(?:the )?(?:input or output|input|output) was flagged as sensitive\b/i';

    private const string E005_CODE_PATTERN = '/(?<![A-Za-z0-9])E005(?![A-Za-z0-9])/';

    public static function classify(array $payload): NormalizedFailureData
    {
        $error = $payload['error'] ?? null;
        $status = $payload['status'] ?? null;
        $rawMessage = self::extractRawMessage($error, $status);
        $meta = [
            'replicate_status' => $status,
            'error_hash' => hash('sha256', $rawMessage),
        ];

        if (self::isContentFilterE005($payload, $error)) {
            $meta['error_type'] = self::ERROR_TYPE_CONTENT_FILTER;

            return new NormalizedFailureData(
                code: self::CODE_REPLICATE_ERROR,
                message: self::MESSAGE_CONTENT_FILTER,
                meta: $meta,
            );
        }

        return new NormalizedFailureData(
            code: self::CODE_REPLICATE_ERROR,
            message: self::MESSAGE_GENERIC,
            meta: $meta,
        );
    }

    private static function extractRawMessage(mixed $error, mixed $status): string
    {
        return match (true) {
            is_string($error) => $error,
            is_array($error) && is_string($error['message'] ?? null) => $error['message'],
            is_string($status) => $status,
            default => 'Unknown error',
        };
    }

    private static function isContentFilterE005(array $payload, mixed $error): bool
    {
        if (self::hasStructuredE005Code($payload, $error)) {
            return true;
        }

        $message = match (true) {
            is_string($error) => $error,
            is_array($error) && is_string($error['message'] ?? null) => $error['message'],
            default => null,
        };

        if ($message === null || trim($message) === '') {
            return false;
        }

        return preg_match(self::PHRASE_PATTERN, $message) === 1
            && preg_match(self::E005_CODE_PATTERN, $message) === 1;
    }

    private static function hasStructuredE005Code(array $payload, mixed $error): bool
    {
        $candidates = [
            $payload['error_code'] ?? null,
            $payload['code'] ?? null,
        ];

        if (is_array($error)) {
            $candidates[] = $error['code'] ?? null;
            $candidates[] = $error['error_code'] ?? null;
        }

        foreach ($candidates as $candidate) {
            if (is_string($candidate) && strtoupper(trim($candidate)) === 'E005') {
                return true;
            }
        }

        return false;
    }
}
