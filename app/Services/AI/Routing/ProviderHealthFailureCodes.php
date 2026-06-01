<?php

declare(strict_types=1);

namespace App\Services\AI\Routing;

final class ProviderHealthFailureCodes
{
    public const array PROVIDER_HEALTH_CODES = [
        'provider_timeout',
        'provider_connection_error',
        'provider_5xx',
        'provider_502',
        'provider_503',
        'provider_504',
        'provider_transport_error',
        'provider_unavailable',
        'provider_429',
        'provider_unknown_error',
        'submission_failure',
        'polling_unexpected_response',
    ];

    public const array PROVIDER_4XX_CODES = [
        'provider_4xx',
        'provider_400',
        'provider_401',
        'provider_402',
        'provider_403',
        'provider_404',
        'provider_413',
    ];

    public const float PROVIDER_4XX_RATIO_THRESHOLD = 0.20;

    public static function isProviderHealthFailure(?string $code): bool
    {
        if ($code === null || $code === '') {
            return false;
        }

        return in_array($code, self::PROVIDER_HEALTH_CODES, true);
    }

    public static function isProvider4xxFailure(?string $code): bool
    {
        if ($code === null || $code === '') {
            return false;
        }

        return in_array($code, self::PROVIDER_4XX_CODES, true);
    }
}
