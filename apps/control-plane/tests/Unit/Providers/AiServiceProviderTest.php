<?php

declare(strict_types=1);

use App\Providers\AiServiceProvider;
use App\Services\Media\Exceptions\MediaConfigurationException;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Filesystem\FilesystemManager;

it('validates the default disk unconditionally in production', function (): void {
    config()->set('filesystems.default', 'local');
    app()['env'] = 'production';

    expect(fn () => (new AiServiceProvider(app()))->boot())
        ->toThrow(RuntimeException::class, 'must use the s3 driver');
});

it('fails production boot when the default disk is undefined', function (): void {
    config()->set('filesystems.default', 'missing-disk');
    app()['env'] = 'production';

    expect(fn () => (new AiServiceProvider(app()))->boot())
        ->toThrow(RuntimeException::class, 'not defined');
});

it('fails production boot when the managed storage prefix is unsafe', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('filesystems.disks.s3.options', ['mup_threshold' => 64 * 1024 * 1024]);
    config()->set('envai.media.storage_prefix', 'Media/V1');
    app()['env'] = 'production';

    expect(fn () => (new AiServiceProvider(app()))->boot())
        ->toThrow(MediaConfigurationException::class, 'safe lower-case path');
});

it('fails production boot when the s3 multipart threshold is not above the media maximum', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('filesystems.disks.s3.options', ['mup_threshold' => 50 * 1024 * 1024]);
    app()['env'] = 'production';

    expect(fn () => (new AiServiceProvider(app()))->boot())
        ->toThrow(RuntimeException::class, 'must set options.mup_threshold above the media object maximum');
});

it('skips disk validation outside production', function (): void {
    config()->set('filesystems.default', 'missing-disk');
    app()['env'] = 'local';

    (new AiServiceProvider(app()))->boot();

    expect(true)->toBeTrue();
});

it('registers the private acl s3 creator from register before any boot', function (): void {
    app()->forgetInstance('filesystem');
    app()->forgetInstance(FilesystemManager::class);
    Storage::clearResolvedInstances();

    (new AiServiceProvider(app()))->register();

    $disk = Storage::build([
        'driver' => 's3',
        'key' => 'test-access-key',
        'secret' => 'test-secret-key',
        'region' => 'eu-central-1',
        'bucket' => 'test-artifacts',
        'endpoint' => 'http://127.0.0.1:9',
        'use_path_style_endpoint' => true,
        'visibility' => 'private',
        'retain_visibility' => false,
        'throw' => true,
    ]);

    assert($disk instanceof AwsS3V3Adapter);

    expect($disk->getClient()->getHandlerList()->hasMiddleware('envai-s3-private-object'))->toBeTrue();
});
