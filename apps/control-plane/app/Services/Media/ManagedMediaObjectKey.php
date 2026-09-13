<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Services\Media\Exceptions\MediaConfigurationException;

final class ManagedMediaObjectKey
{
    private const UPLOAD_DIRECTORY = 'uploads';

    private const GENERATED_DIRECTORY = 'generated';

    public static function prefix(): string
    {
        return trim((string) config('envai.media.storage_prefix'), '/');
    }

    public static function upload(string $uploadId): string
    {
        return self::prefix().'/'.self::UPLOAD_DIRECTORY.'/'.$uploadId.'/original.enc';
    }

    public static function uploadPlain(string $uploadId): string
    {
        return self::prefix().'/'.self::UPLOAD_DIRECTORY.'/'.$uploadId.'/original';
    }

    public static function generated(string $requestId, int $index, string $format): string
    {
        return self::prefix().'/'.self::GENERATED_DIRECTORY.'/'.$requestId.'/'.$requestId.'_'.$index.'.'.$format;
    }

    public static function generatedOutput(string $requestId, string $attemptId, string $artifactId): string
    {
        return self::prefix().'/generations/'.$requestId.'/attempts/'.$attemptId.'/outputs/'.$artifactId.'.enc';
    }

    public static function isManaged(string $key): bool
    {
        $prefix = self::prefix();

        return $prefix !== '' && str_starts_with($key, $prefix.'/');
    }

    public static function assertSafePrefix(?string $prefix = null): void
    {
        $candidate = $prefix ?? self::prefix();

        if ($candidate !== trim($candidate) || $candidate === '' || preg_match('#^[a-z0-9]+(?:/[a-z0-9]+)+$#', $candidate) !== 1) {
            throw new MediaConfigurationException('The media storage prefix must be a safe lower-case path.');
        }
    }
}
