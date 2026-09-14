<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Services\Media\Exceptions\MediaConfigurationException;

final class ProviderIdentifierLookup
{
    public static function hash(?string $identifier): ?string
    {
        if ($identifier === null || $identifier === '' || $identifier === '0') {
            return null;
        }

        return hash_hmac('sha256', $identifier, self::secret());
    }

    public static function secret(): string
    {
        $secret = config('envai.media.identifier_lookup_secret');

        if (! is_string($secret) || $secret === '') {
            throw new MediaConfigurationException('The media identifier lookup secret is not configured.');
        }

        return $secret;
    }
}
