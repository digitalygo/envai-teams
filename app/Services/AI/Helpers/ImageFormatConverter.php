<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

final class ImageFormatConverter
{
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
