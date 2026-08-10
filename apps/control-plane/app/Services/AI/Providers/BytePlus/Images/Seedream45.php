<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BytePlus\Images;

final class Seedream45 extends AbstractBytePlusImageModelDriver
{
    public static function model(): string
    {
        return 'byteplus/seedream/seedream-4-5';
    }

    public static function canonicalModel(): string
    {
        return 'seedream/seedream-4-5';
    }

    public static function upstreamModel(): string
    {
        return 'seedream-4-5-251128';
    }

    protected function perImageMicros(): int
    {
        return 40_000;
    }

    protected static function catalogPerImageMicros(): int
    {
        return 40_000;
    }

    /**
     * @return array<int, string>
     */
    protected function resolutionTiers(): array
    {
        return ['2', '4'];
    }

    /**
     * @return array<string, string>
     */
    protected function resolutionMap(): array
    {
        return [
            '2k' => '2K',
            '4k' => '4K',
        ];
    }

    protected function supportsFormat(): bool
    {
        return false;
    }

    protected function defaultOutputFormat(): string
    {
        return 'jpeg';
    }

    protected function supportsResolution(): bool
    {
        return true;
    }

    protected function supportsDimensions(): bool
    {
        return true;
    }

    /**
     * @return array<int, string>
     */
    protected function optimizePromptModes(): array
    {
        return ['standard'];
    }
}
