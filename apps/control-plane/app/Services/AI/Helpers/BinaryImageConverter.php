<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

final class BinaryImageConverter
{
    public function __construct(
        private ImageFormatConverter $formatConverter,
    ) {}

    public function toFormat(string $binary, string $targetFormat, string $sourceFormat = 'jpeg'): string
    {
        if ($sourceFormat === 'svg' || $targetFormat === 'svg') {
            return $binary;
        }

        return $this->formatConverter->convert($binary, $sourceFormat, $targetFormat);
    }

    public function detectMimeType(string $binary): ?string
    {
        $finfo = new \finfo(FILEINFO_MIME_TYPE);
        $mime = $finfo->buffer($binary);

        return $mime !== false ? $mime : null;
    }

    public function formatFromMimeType(string $mimeType): string
    {
        return match ($mimeType) {
            'image/jpeg' => 'jpeg',
            'image/webp' => 'webp',
            'image/svg+xml' => 'svg',
            default => 'png',
        };
    }

    public function detectFormat(string $binary): string
    {
        $mime = $this->detectMimeType($binary);

        return $mime !== null ? $this->formatFromMimeType($mime) : 'png';
    }

    public function mimeTypeForFormat(string $format): string
    {
        return match ($format) {
            'jpeg', 'jpg' => 'image/jpeg',
            'webp' => 'image/webp',
            'svg' => 'image/svg+xml',
            default => 'image/png',
        };
    }
}
