<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Services\Media\Exceptions\MediaConfigurationException;

final class MediaEncryptionConfiguration
{
    public function assertProductionReady(): void
    {
        if (config('envai.media.encryption_enabled') !== true) {
            throw new MediaConfigurationException('Media encryption must be enabled in production.');
        }

        $connection = config('envai.media.key_connection');
        $prefix = config('envai.media.key_prefix');
        $redisConnections = config('database.redis');

        if (! is_string($connection) || $connection === '') {
            throw new MediaConfigurationException('The media keyring connection must be configured in production.');
        }

        if (! is_array($redisConnections) || ! isset($redisConnections[$connection]) || ! is_array($redisConnections[$connection])) {
            throw new MediaConfigurationException('The media keyring connection must exist in the Redis configuration in production.');
        }

        $keyring = $redisConnections[$connection];

        if (empty($keyring['host']) && empty($keyring['url'])) {
            throw new MediaConfigurationException('The media keyring connection requires a host or URL in production.');
        }

        if (! is_string($prefix) || $prefix === '') {
            throw new MediaConfigurationException('The media keyring key prefix must be configured in production.');
        }

        $lookupSecret = config('envai.media.identifier_lookup_secret');

        if (! is_string($lookupSecret) || strlen($lookupSecret) < 32) {
            throw new MediaConfigurationException('The media identifier lookup secret must be configured in production.');
        }
    }
}
