<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class TemporaryDocument
{
    public static function create(): string
    {
        $path = tempnam(sys_get_temp_dir(), 'wiki-conversion-');
        if ($path === false || ! chmod($path, 0600)) {
            throw new ConversionException('temporary_storage_unavailable', true);
        }

        return $path;
    }

    public static function write($stream, string $value): void
    {
        $offset = 0;
        while ($offset < strlen($value)) {
            $written = fwrite($stream, substr($value, $offset));
            if ($written === false || $written === 0) {
                throw new ConversionException('temporary_storage_full', true);
            }
            $offset += $written;
        }
    }
}
