<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class SourceUploadLimits
{
    public const STANDARD_BYTES = 1_000_000_000;

    public const TRANSCRIPTION_BYTES = 3_000_000_000;

    public static function bytes(string $format, bool $transcription): int
    {
        if ($transcription && in_array(strtolower($format), ['mp3', 'mp4'], true)) {
            return self::TRANSCRIPTION_BYTES;
        }

        return (int) config('wiki.max_upload_bytes', self::STANDARD_BYTES);
    }
}
