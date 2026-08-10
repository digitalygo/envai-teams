<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BytePlus\Images;

final class Seedream40 extends AbstractBytePlusImageModelDriver
{
    public static function model(): string
    {
        return 'byteplus/seedream/seedream-4-0';
    }

    public static function canonicalModel(): string
    {
        return 'seedream/seedream-4-0';
    }

    public static function upstreamModel(): string
    {
        return 'seedream-4-0-250828';
    }

    protected function perImageMicros(): int
    {
        return 30_000;
    }

    protected static function catalogPerImageMicros(): int
    {
        return 30_000;
    }

    /**
     * @return array<int, string>
     */
    protected function resolutionTiers(): array
    {
        return ['1', '2', '4'];
    }

    /**
     * @return array<string, string>
     */
    protected function resolutionMap(): array
    {
        return [
            '1k' => '1K',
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
        return ['standard', 'fast'];
    }
}
