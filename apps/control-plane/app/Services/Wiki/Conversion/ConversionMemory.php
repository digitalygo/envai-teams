<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class ConversionMemory
{
    public static function limit(int $configured, int $expansionFactor = 16): int
    {
        $limit = trim((string) ini_get('memory_limit'));
        if ($limit === '-1') {
            return $configured;
        }
        $factor = match (strtolower(substr($limit, -1))) {
            'g' => 1073741824, 'm' => 1048576, 'k' => 1024, default => 1,
        };
        $available = ((int) $limit * $factor) - memory_get_usage(true) - 33554432;

        return min($configured, max(0, intdiv($available, $expansionFactor)));
    }
}
