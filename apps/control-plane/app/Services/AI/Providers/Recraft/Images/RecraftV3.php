<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Recraft\Images;

final class RecraftV3 extends AbstractRecraftImageModelDriver
{
    public static function model(): string
    {
        return 'recraft/recraft-ai/recraft-v3';
    }

    public static function canonicalModel(): string
    {
        return 'recraft-ai/recraft-v3';
    }

    public static function upstreamModel(): string
    {
        return 'recraftv3';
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

    protected function generationFamily(): string
    {
        return 'v3';
    }
}
