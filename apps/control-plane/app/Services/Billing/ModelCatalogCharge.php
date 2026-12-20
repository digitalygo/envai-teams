<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\LlmModel;
use Brick\Math\BigDecimal;
use Brick\Math\RoundingMode;
use Throwable;

final class ModelCatalogCharge
{
    public const string SOURCE = 'envai_model_catalog_v1';

    private const array RATE_KEYS = [
        'prompt',
        'completion',
        'input_cache_read',
        'input_cache_write',
        'input_cache_write_1h',
    ];

    public static function snapshot(LlmModel $model): array
    {
        $catalog = $model->catalog_metadata;

        if (! self::hasRevision($catalog)) {
            return [];
        }

        return [
            'source' => self::SOURCE,
            'revision' => $catalog['revision'],
            'unit' => 'per_million_tokens',
            'rates' => self::rates($catalog['rates_per_million'] ?? null) ?? [],
        ];
    }

    private static function hasRevision(mixed $catalog): bool
    {
        return is_array($catalog) && is_string($catalog['revision'] ?? null)
            && preg_match('/^[a-f0-9]{40,64}$/D', $catalog['revision']) === 1;
    }

    public static function frozenAmount(mixed $tariff, mixed $rawUnits): ?Money
    {
        return self::hasRevision($tariff) ? self::amount($tariff, $rawUnits) : null;
    }

    public static function hasCompleteUsage(mixed $rawUnits): bool
    {
        return self::tokenClasses($rawUnits) !== null;
    }

    private static function tokenClasses(mixed $rawUnits): ?array
    {
        if (! is_array($rawUnits)) {
            return null;
        }

        $input = self::tokens($rawUnits['input_tokens'] ?? null);
        $output = self::tokens($rawUnits['output_tokens'] ?? null);
        $cacheRead = self::tokens($rawUnits['cached_read_tokens'] ?? null);
        $cacheWrite = self::tokens($rawUnits['cached_write_tokens'] ?? null);
        $cacheWriteOneHour = self::tokens($rawUnits['cached_write_1h_tokens'] ?? 0);

        if ($input === null || $output === null || $cacheRead === null
            || $cacheWrite === null || $cacheWriteOneHour === null || $cacheWriteOneHour > $cacheWrite
            || $cacheRead > $input || $cacheWrite > $input - $cacheRead) {
            return null;
        }

        return [
            'prompt' => $input - $cacheRead - $cacheWrite,
            'completion' => $output,
            'input_cache_read' => $cacheRead,
            'input_cache_write' => $cacheWrite - $cacheWriteOneHour,
            'input_cache_write_1h' => $cacheWriteOneHour,
        ];
    }

    public static function amount(array $tariff, mixed $rawUnits): ?Money
    {
        if (($tariff['source'] ?? null) !== self::SOURCE
            || ($tariff['unit'] ?? null) !== 'per_million_tokens') {
            return null;
        }

        $rates = self::rates($tariff['rates'] ?? null);
        $units = self::tokenClasses($rawUnits);
        if ($rates === null || $units === null) {
            return null;
        }

        try {
            $total = BigDecimal::zero();

            foreach ($units as $key => $count) {
                if ($count === 0) {
                    continue;
                }

                if (! array_key_exists($key, $rates)) {
                    return null;
                }

                $total = $total->plus(BigDecimal::of($rates[$key])->multipliedBy($count));
            }

            return Money::fromDecimal((string) $total->dividedBy('1000000', Money::SCALE, RoundingMode::HalfUp));
        } catch (Throwable) {
            return null;
        }
    }

    private static function rates(mixed $raw): ?array
    {
        if (! is_array($raw) || ! isset($raw['prompt'], $raw['completion'])) {
            return null;
        }

        $rates = [];

        foreach (self::RATE_KEYS as $key) {
            if (! array_key_exists($key, $raw)) {
                continue;
            }

            if (! is_string($raw[$key]) || preg_match('/^(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,24})?$/D', $raw[$key]) !== 1) {
                return null;
            }

            $rates[$key] = $raw[$key];
        }

        return $rates;
    }

    private static function tokens(mixed $value): ?int
    {
        if (is_int($value)) {
            return $value >= 0 ? $value : null;
        }

        if (! is_string($value) || preg_match('/^(?:0|[1-9][0-9]{0,15})$/D', $value) !== 1) {
            return null;
        }

        return (int) $value;
    }
}
