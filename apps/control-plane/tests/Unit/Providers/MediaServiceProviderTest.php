<?php

declare(strict_types=1);

use App\Providers\MediaServiceProvider;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaConfigurationException;
use App\Services\Media\MediaEncryptionService;
use App\Services\Media\RedisMediaKeyStore;

it('binds the media key store and encryption service as singletons', function (): void {
    expect(app(MediaKeyStore::class))->toBeInstanceOf(RedisMediaKeyStore::class);
    expect(app(MediaEncryptionService::class))->toBeInstanceOf(MediaEncryptionService::class);
    expect(app(MediaEncryptionService::class))->toBe(app(MediaEncryptionService::class));
});

it('skips production validation outside production with encryption disabled', function (): void {
    config()->set('envai.media.encryption_enabled', false);
    app()['env'] = 'local';

    (new MediaServiceProvider(app()))->boot();

    expect(config('envai.media.encryption_enabled'))->toBeFalse();
});

it('fails production boot when encryption is disabled', function (): void {
    config()->set('envai.media.encryption_enabled', false);
    app()['env'] = 'production';

    expect(fn () => (new MediaServiceProvider(app()))->boot())
        ->toThrow(MediaConfigurationException::class, 'must be enabled in production');
});

it('fails production boot when the keyring connection is missing', function (): void {
    config()->set('envai.media.encryption_enabled', true);
    config()->set('envai.media.key_connection', 'missing-keyring');
    app()['env'] = 'production';

    expect(fn () => (new MediaServiceProvider(app()))->boot())
        ->toThrow(MediaConfigurationException::class, 'Redis configuration');
});

it('fails production boot when the keyring connection name is empty', function (): void {
    config()->set('envai.media.encryption_enabled', true);
    config()->set('envai.media.key_connection', null);
    app()['env'] = 'production';

    expect(fn () => (new MediaServiceProvider(app()))->boot())
        ->toThrow(MediaConfigurationException::class, 'connection must be configured');
});

it('fails production boot when the keyring connection has no endpoint', function (): void {
    config()->set('envai.media.encryption_enabled', true);
    config()->set('envai.media.key_connection', 'media_keyring');
    config()->set('database.redis.media_keyring.host', null);
    config()->set('database.redis.media_keyring.url', null);
    app()['env'] = 'production';

    expect(fn () => (new MediaServiceProvider(app()))->boot())
        ->toThrow(MediaConfigurationException::class, 'requires a host or URL');
});

it('fails production boot when the keyring prefix is empty', function (): void {
    config()->set('envai.media.encryption_enabled', true);
    config()->set('envai.media.key_prefix', '');
    app()['env'] = 'production';

    expect(fn () => (new MediaServiceProvider(app()))->boot())
        ->toThrow(MediaConfigurationException::class, 'key prefix must be configured');
});

it('fails production boot when the identifier lookup secret is missing or too short', function (): void {
    config()->set('envai.media.encryption_enabled', true);
    config()->set('envai.media.key_connection', 'media_keyring');
    config()->set('envai.media.key_prefix', 'envai:media:key:');
    config()->set('envai.media.identifier_lookup_secret', 'too-short');
    app()['env'] = 'production';

    expect(fn () => (new MediaServiceProvider(app()))->boot())
        ->toThrow(MediaConfigurationException::class, 'identifier lookup secret');
});

it('boots production when encryption and the keyring are configured', function (): void {
    config()->set('envai.media.encryption_enabled', true);
    config()->set('envai.media.key_connection', 'media_keyring');
    config()->set('envai.media.key_prefix', 'envai:media:key:');
    app()['env'] = 'production';

    (new MediaServiceProvider(app()))->boot();

    expect(true)->toBeTrue();
});
