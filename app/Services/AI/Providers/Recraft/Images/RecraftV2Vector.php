<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Recraft\Images;

final class RecraftV2Vector extends AbstractRecraftImageModelDriver
{
    public static function model(): string
    {
        return 'recraft/recraft-ai/recraft-v2-vector';
    }

    public static function canonicalModel(): string
    {
        return 'recraft-ai/recraft-v2-vector';
    }

    public static function upstreamModel(): string
    {
        return 'recraftv2_vector';
    }

    public function isVector(): bool
    {
        return true;
    }

    protected function perImageMicros(): int
    {
        return 44_000;
    }

    protected static function catalogPerImageMicros(): int
    {
        return 44_000;
    }

    protected function generationFamily(): string
    {
        return 'v2';
    }
}
