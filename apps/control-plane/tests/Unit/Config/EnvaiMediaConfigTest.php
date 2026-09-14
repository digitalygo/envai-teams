<?php

declare(strict_types=1);

describe('envai media config', function (): void {
    it('resolves the generation-scoped retention and staging defaults', function (): void {
        expect(config('envai.media.retention_seconds'))->toBe(7200);
        expect(config('envai.media.staging_seconds'))->toBe(7200);
    });

    it('keeps the fixed retention and staging limits when the environment tries to extend them', function (): void {
        putenv('ENVAI_MEDIA_RETENTION_SECONDS=86400');
        putenv('ENVAI_MEDIA_STAGING_SECONDS=86400');
        $_ENV['ENVAI_MEDIA_RETENTION_SECONDS'] = '86400';
        $_ENV['ENVAI_MEDIA_STAGING_SECONDS'] = '86400';
        $_SERVER['ENVAI_MEDIA_RETENTION_SECONDS'] = '86400';
        $_SERVER['ENVAI_MEDIA_STAGING_SECONDS'] = '86400';

        try {
            $resolved = require config_path('envai.php');

            expect($resolved['media']['retention_seconds'])->toBe(7200);
            expect($resolved['media']['staging_seconds'])->toBe(7200);
        } finally {
            putenv('ENVAI_MEDIA_RETENTION_SECONDS');
            putenv('ENVAI_MEDIA_STAGING_SECONDS');
            unset($_ENV['ENVAI_MEDIA_RETENTION_SECONDS'], $_ENV['ENVAI_MEDIA_STAGING_SECONDS']);
            unset($_SERVER['ENVAI_MEDIA_RETENTION_SECONDS'], $_SERVER['ENVAI_MEDIA_STAGING_SECONDS']);
        }
    });

    it('defaults encryption off outside production', function (): void {
        expect(config('envai.media.encryption_enabled'))->toBeFalse();
    });

    it('resolves the dedicated keyring connection and prefix', function (): void {
        expect(config('envai.media.key_connection'))->toBe('media_keyring');
        expect(config('envai.media.key_prefix'))->toBe('envai:media:key:');
    });

    it('defines the media keyring redis connection on the shared database selection without a connection prefix', function (): void {
        expect(config('database.redis.media_keyring.database'))->toBe('0');
        expect(config('database.redis.media_keyring.database'))->toBe(config('database.redis.default.database'));
        expect(config('database.redis.media_keyring.options.prefix'))->toBe('');
    });

    it('follows the shared REDIS_DB selection and ignores any media-specific database override', function (): void {
        putenv('REDIS_DB=5');
        putenv('REDIS_MEDIA_KEY_DB=9');
        $_ENV['REDIS_DB'] = '5';
        $_ENV['REDIS_MEDIA_KEY_DB'] = '9';
        $_SERVER['REDIS_DB'] = '5';
        $_SERVER['REDIS_MEDIA_KEY_DB'] = '9';

        try {
            $resolved = require config_path('database.php');

            expect($resolved['redis']['media_keyring']['database'])->toBe('5');
            expect($resolved['redis']['default']['database'])->toBe('5');
        } finally {
            putenv('REDIS_DB');
            putenv('REDIS_MEDIA_KEY_DB');
            unset($_ENV['REDIS_DB'], $_ENV['REDIS_MEDIA_KEY_DB'], $_SERVER['REDIS_DB'], $_SERVER['REDIS_MEDIA_KEY_DB']);
        }
    });
});
