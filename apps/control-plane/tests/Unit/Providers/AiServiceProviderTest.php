<?php

declare(strict_types=1);

use App\Providers\AiServiceProvider;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Filesystem\FilesystemManager;

it('validates all selected disks unconditionally in production', function (): void {
    config()->set('envai.images.upload_disk', 'missing-upload-disk');
    config()->set('envai.images.artifact_disk', 'missing-artifact-disk');
    config()->set('envai.images.private_artifact_disk', 'missing-private-disk');
    app()['env'] = 'production';

    expect(fn () => (new AiServiceProvider(app()))->boot())
        ->toThrow(RuntimeException::class, 'not defined');
});

it('skips disk validation outside production', function (): void {
    config()->set('envai.images.upload_disk', 'missing-upload-disk');
    config()->set('envai.images.artifact_disk', 'missing-artifact-disk');
    config()->set('envai.images.private_artifact_disk', 'missing-private-disk');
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
