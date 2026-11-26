<?php

declare(strict_types=1);

namespace App\Exceptions;

use RuntimeException;

final class CronApiException extends RuntimeException
{
    private function __construct(
        public readonly string $errorType,
        public readonly int $statusCode,
    ) {
        parent::__construct($errorType);
    }

    public static function serviceUnavailable(): self
    {
        return new self('cron_service_unavailable', 503);
    }

    public static function invalidSignature(): self
    {
        return new self('invalid_cron_signature', 401);
    }

    public static function replayDetected(): self
    {
        return new self('cron_replay_detected', 401);
    }

    public static function invalidRequest(): self
    {
        return new self('invalid_cron_request', 400);
    }

    public static function payloadTooLarge(): self
    {
        return new self('payload_too_large', 413);
    }

    public static function scopeDenied(): self
    {
        return new self('cron_scope_denied', 403);
    }

    public static function notFound(string $errorType = 'cron_not_found'): self
    {
        return new self($errorType, 404);
    }

    public static function conflict(string $errorType): self
    {
        return new self($errorType, 409);
    }
}
