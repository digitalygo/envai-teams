<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BytePlus\Images;

final class Seedream50Lite extends AbstractBytePlusImageModelDriver
{
    public static function model(): string
    {
        return 'byteplus/seedream/seedream-5-0-lite';
    }

    public static function canonicalModel(): string
    {
        return 'seedream/seedream-5-0-lite';
    }

    public static function upstreamModel(): string
    {
        return 'seedream-5-0-260128';
    }

    protected function perImageMicros(): int
    {
        return 35_000;
    }

    protected static function catalogPerImageMicros(): int
    {
        return 35_000;
    }

    /**
     * @return array<int, string>
     */
    protected function resolutionTiers(): array
    {
        return ['2', '3', '4'];
    }

    /**
     * @return array<string, string>
     */
    protected function resolutionMap(): array
    {
        return [
            '2k' => '2K',
            '3k' => '3K',
            '4k' => '4K',
        ];
    }

    protected function supportsFormat(): bool
    {
        return true;
    }

    protected function defaultOutputFormat(): string
    {
        return 'jpeg';
    }

    protected function resolveUpstreamOutputFormat(?string $canonicalFormat): ?string
    {
        if ($canonicalFormat === 'webp') {
            return 'jpeg';
        }

        return $canonicalFormat;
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
