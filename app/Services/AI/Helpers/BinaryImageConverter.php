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
        return $this->formatConverter->convert($binary, $sourceFormat, $targetFormat);
    }

    public function detectMimeType(string $binary): ?string
    {
        $finfo = new \finfo(FILEINFO_MIME_TYPE);
        $mime = $finfo->buffer($binary);

        return $mime !== false ? $mime : null;
    }
}
