<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

final class ImageFormatConverter
{
    /**
     * @var array<int, string>
     */
    public const array SUPPORTED_RASTER_FORMATS = ['png', 'jpeg', 'webp'];

    /**
     * @var array<int, string>
     */
    public const array SUPPORTED_RASTER_MIME_TYPES = [
        'image/png',
        'image/jpeg',
        'image/webp',
    ];

    /**
     * @return array<int, string>
     */
    public function supportedFormats(): array
    {
        return ['png', 'jpeg', 'jpg', 'webp'];
    }

    public function canonicalToProvider(string $canonicalFormat): string
    {
        if ($canonicalFormat === 'jpeg') {
            return 'jpg';
        }

        return $canonicalFormat;
    }

    public function providerToCanonical(string $providerFormat): string
    {
        if ($providerFormat === 'jpg') {
            return 'jpeg';
        }

        return $providerFormat;
    }

    public function isSupportedRasterFormat(string $format): bool
    {
        return in_array($format, self::SUPPORTED_RASTER_FORMATS, true);
    }

    public function isSupportedRasterMimeType(string $mimeType): bool
    {
        return in_array($mimeType, self::SUPPORTED_RASTER_MIME_TYPES, true);
    }

    public function formatFromMimeType(string $mimeType): ?string
    {
        return match ($mimeType) {
            'image/png' => 'png',
            'image/jpeg' => 'jpeg',
            'image/webp' => 'webp',
            default => null,
        };
    }

    public function convert(string $binary, string $fromFormat, string $toFormat): string
    {
        if ($fromFormat === $toFormat) {
            return $binary;
        }

        $source = @imagecreatefromstring($binary);
        if ($source === false) {
            throw new \RuntimeException('Failed to decode image for conversion.');
        }

        ob_start();
        $success = match ($toFormat) {
            'jpeg', 'jpg' => imagejpeg($source, null, 90),
            'png' => imagepng($source, null, 9),
            'webp' => imagewebp($source, null, 90),
            default => false,
        };
        $output = ob_get_clean();
        imagedestroy($source);

        if ($success === false || $output === false) {
            throw new \RuntimeException("Failed to convert image from {$fromFormat} to {$toFormat}.");
        }

        return $output;
    }
}
