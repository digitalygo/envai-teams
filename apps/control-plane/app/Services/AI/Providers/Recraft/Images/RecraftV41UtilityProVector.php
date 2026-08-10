<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Recraft\Images;

final class RecraftV41UtilityProVector extends AbstractRecraftImageModelDriver
{
    public static function model(): string
    {
        return 'recraft/recraft-ai/recraft-v4.1-utility-pro-vector';
    }

    public static function canonicalModel(): string
    {
        return 'recraft-ai/recraft-v4.1-utility-pro-vector';
    }

    public static function upstreamModel(): string
    {
        return 'recraftv4_1_utility_pro_vector';
    }

    public function isVector(): bool
    {
        return true;
    }

    protected function perImageMicros(): int
    {
        return 300_000;
    }

    protected static function catalogPerImageMicros(): int
    {
        return 300_000;
    }

    protected function isProFamily(): bool
    {
        return true;
    }
}
