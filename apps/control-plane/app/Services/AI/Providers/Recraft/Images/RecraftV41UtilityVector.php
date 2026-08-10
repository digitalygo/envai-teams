<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Recraft\Images;

final class RecraftV41UtilityVector extends AbstractRecraftImageModelDriver
{
    public static function model(): string
    {
        return 'recraft/recraft-ai/recraft-v4.1-utility-vector';
    }

    public static function canonicalModel(): string
    {
        return 'recraft-ai/recraft-v4.1-utility-vector';
    }

    public static function upstreamModel(): string
    {
        return 'recraftv4_1_utility_vector';
    }

    public function isVector(): bool
    {
        return true;
    }

    protected function perImageMicros(): int
    {
        return 80_000;
    }

    protected static function catalogPerImageMicros(): int
    {
        return 80_000;
    }
}
