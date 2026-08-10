<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Recraft\Images;

final class RecraftV2 extends AbstractRecraftImageModelDriver
{
    public static function model(): string
    {
        return 'recraft/recraft-ai/recraft-v2';
    }

    public static function canonicalModel(): string
    {
        return 'recraft-ai/recraft-v2';
    }

    public static function upstreamModel(): string
    {
        return 'recraftv2';
    }

    public function isVector(): bool
    {
        return false;
    }

    protected function perImageMicros(): int
    {
        return 22_000;
    }

    protected static function catalogPerImageMicros(): int
    {
        return 22_000;
    }

    protected function generationFamily(): string
    {
        return 'v2';
    }
}
