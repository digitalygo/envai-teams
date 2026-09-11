<?php

declare(strict_types=1);

use App\Providers\AiServiceProvider;

it('skips disk validation during package discovery when no container role is present', function (): void {
    config()->set('envai.container_role', null);
    config()->set('envai.images.artifact_disk', 'missing-artifact-disk');
    app()['env'] = 'production';

    (new AiServiceProvider(app()))->boot();

    expect(true)->toBeTrue();
});

it('validates all selected disks when a container role is present in production', function (): void {
    config()->set('filesystems.disks.image-upload', ['driver' => 's3', 'region' => 'eu-central-1', 'bucket' => 'uploads']);
    config()->set('envai.images.upload_disk', 'image-upload');
    config()->set('filesystems.disks.image-artifacts', ['driver' => 's3', 'region' => 'eu-central-1', 'bucket' => 'artifacts']);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    config()->set('envai.container_role', 'app');
    config()->set('envai.images.private_artifact_disk', 'missing-private-disk');
    app()['env'] = 'production';

    expect(fn () => (new AiServiceProvider(app()))->boot())
        ->toThrow(RuntimeException::class, 'not defined');
});
