<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Recraft\Images;

final class RecraftV4 extends AbstractRecraftImageModelDriver
{
    public static function model(): string
    {
        return 'recraft/recraft-ai/recraft-v4';
    }

    public static function canonicalModel(): string
    {
        return 'recraft-ai/recraft-v4';
    }

    public static function upstreamModel(): string
    {
        return 'recraftv4';
    }

    public function isVector(): bool
    {
        return false;
    }

    protected function perImageMicros(): int
    {
        return 40_000;
    }

    protected static function catalogPerImageMicros(): int
    {
        return 40_000;
    }
}
