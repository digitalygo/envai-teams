<?php

declare(strict_types=1);

use App\Services\AI\Lifecycle\ImageStorageDiskResolver;

beforeEach(function (): void {
    $this->resolver = new ImageStorageDiskResolver;
});

it('defaults uploads to the local disk and artifacts to the public disk outside production', function (): void {
    expect($this->resolver->uploadDisk())->toBe('local');
    expect($this->resolver->artifactDisk())->toBe('public');
    expect($this->resolver->privateArtifactDisk())->toBe('local');
});

it('resolves configured upload and artifact disks outside production', function (): void {
    config()->set('envai.images.upload_disk', 'public');
    config()->set('envai.images.artifact_disk', 'local');
    config()->set('envai.images.private_artifact_disk', 's3');

    expect($this->resolver->uploadDisk())->toBe('public');
    expect($this->resolver->artifactDisk())->toBe('local');
    expect($this->resolver->privateArtifactDisk())->toBe('s3');
});

it('rejects an unknown upload disk configuration', function (): void {
    config()->set('envai.images.upload_disk', 'missing-upload-disk');

    expect(fn (): string => $this->resolver->uploadDisk())
        ->toThrow(RuntimeException::class, 'not defined');
});

it('rejects an unknown artifact disk configuration', function (): void {
    config()->set('envai.images.artifact_disk', 'missing-artifact-disk');

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'not defined');
});

it('rejects an unknown private artifact disk configuration', function (): void {
    config()->set('envai.images.private_artifact_disk', 'missing-private-disk');

    expect(fn (): string => $this->resolver->privateArtifactDisk())
        ->toThrow(RuntimeException::class, 'not defined');
});

it('rejects a non s3 upload disk in production', function (): void {
    config()->set('envai.images.upload_disk', 'public');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->uploadDisk())
        ->toThrow(RuntimeException::class, 'must use the s3 driver');
});

it('rejects a non s3 artifact disk in production', function (): void {
    config()->set('envai.images.artifact_disk', 'local');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'must use the s3 driver');
});

it('rejects a non s3 private artifact disk in production', function (): void {
    config()->set('envai.images.private_artifact_disk', 'local');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->privateArtifactDisk())
        ->toThrow(RuntimeException::class, 'must use the s3 driver');
});

it('accepts a production s3 private artifact disk that relies on the default credential chain', function (): void {
    config()->set('filesystems.disks.image-private', [
        'driver' => 's3',
        'key' => null,
        'secret' => null,
        'region' => 'eu-central-1',
        'bucket' => 'private-artifacts',
    ]);
    config()->set('envai.images.private_artifact_disk', 'image-private');
    app()['env'] = 'production';

    expect($this->resolver->privateArtifactDisk())->toBe('image-private');
});

it('validates upload, artifact and private artifact disks together', function (): void {
    config()->set('envai.images.private_artifact_disk', 'missing-private-disk');

    expect(fn () => $this->resolver->assertConfiguredDisks())
        ->toThrow(RuntimeException::class, 'not defined');
});

it('accepts a production s3 artifact disk that relies on the default credential chain', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'key' => null,
        'secret' => null,
        'region' => 'eu-central-1',
        'bucket' => 'private-artifacts',
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect($this->resolver->artifactDisk())->toBe('image-artifacts');
});

it('accepts a production s3 upload disk that relies on the default credential chain', function (): void {
    config()->set('filesystems.disks.s3.bucket', 'private-uploads');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('envai.images.upload_disk', 's3');
    app()['env'] = 'production';

    expect($this->resolver->uploadDisk())->toBe('s3');
});

it('rejects a production s3 artifact disk with a missing bucket', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => '',
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'requires a bucket and region');
});

it('rejects a production s3 artifact disk with a missing region', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => '',
        'bucket' => 'private-artifacts',
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'requires a bucket and region');
});
