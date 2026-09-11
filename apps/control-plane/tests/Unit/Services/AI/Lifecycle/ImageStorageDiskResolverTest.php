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
        'visibility' => 'private',
        'retain_visibility' => false,
        'throw' => true,
    ]);
    config()->set('envai.images.private_artifact_disk', 'image-private');
    app()['env'] = 'production';

    expect($this->resolver->privateArtifactDisk())->toBe('image-private');
});

it('accepts a production s3 artifact disk that relies on the default credential chain', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'key' => null,
        'secret' => null,
        'region' => 'eu-central-1',
        'bucket' => 'private-artifacts',
        'visibility' => 'private',
        'retain_visibility' => false,
        'throw' => true,
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect($this->resolver->artifactDisk())->toBe('image-artifacts');
});

it('accepts a production s3 upload disk that relies on the default credential chain', function (): void {
    config()->set('filesystems.disks.s3.bucket', 'private-uploads');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('envai.images.upload_disk', 's3');
    app()['env'] = 'production';

    expect($this->resolver->uploadDisk())->toBe('s3');
});

it('validates upload, artifact and private artifact disks together', function (): void {
    config()->set('envai.images.private_artifact_disk', 'missing-private-disk');

    expect(fn () => $this->resolver->assertConfiguredDisks())
        ->toThrow(RuntimeException::class, 'not defined');
});

it('rejects a production s3 artifact disk with a missing bucket', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => '',
        'visibility' => 'private',
        'retain_visibility' => false,
        'throw' => true,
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
        'visibility' => 'private',
        'retain_visibility' => false,
        'throw' => true,
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'requires a bucket and region');
});

it('rejects a production s3 upload disk with non-private visibility', function (): void {
    config()->set('filesystems.disks.image-upload', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'uploads',
        'visibility' => 'public',
        'retain_visibility' => false,
        'throw' => true,
    ]);
    config()->set('envai.images.upload_disk', 'image-upload');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->uploadDisk())
        ->toThrow(RuntimeException::class, 'must use private visibility');
});

it('rejects a production s3 artifact disk with non-private visibility', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'artifacts',
        'visibility' => 'public',
        'retain_visibility' => false,
        'throw' => true,
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'must use private visibility');
});

it('rejects a production s3 private artifact disk with non-private visibility', function (): void {
    config()->set('filesystems.disks.image-private', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'private-artifacts',
        'visibility' => 'public',
        'retain_visibility' => false,
        'throw' => true,
    ]);
    config()->set('envai.images.private_artifact_disk', 'image-private');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->privateArtifactDisk())
        ->toThrow(RuntimeException::class, 'must use private visibility');
});

it('rejects a production s3 artifact disk when visibility is missing', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'artifacts',
        'retain_visibility' => false,
        'throw' => true,
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'must use private visibility');
});

it('rejects a production s3 artifact disk when throw is not exactly true', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'artifacts',
        'visibility' => 'private',
        'retain_visibility' => false,
        'throw' => false,
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'must throw storage failures');
});

it('rejects a production s3 artifact disk when retain_visibility is not exactly false', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'artifacts',
        'visibility' => 'private',
        'retain_visibility' => true,
        'throw' => true,
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'must set retain_visibility to false');
});

it('rejects a production s3 artifact disk when retain_visibility is missing', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'artifacts',
        'visibility' => 'private',
        'throw' => true,
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'must set retain_visibility to false');
});

it('rejects a production s3 artifact disk with a configured ACL option', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'artifacts',
        'visibility' => 'private',
        'retain_visibility' => false,
        'throw' => true,
        'options' => ['ACL' => 'public-read'],
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'must not configure ACL or grant options');
});

it('rejects a production s3 artifact disk with a nested grant option', function (): void {
    config()->set('filesystems.disks.image-artifacts', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'artifacts',
        'visibility' => 'private',
        'retain_visibility' => false,
        'throw' => true,
        'options' => ['params' => ['GrantRead' => 'uri="http://example.com"']],
    ]);
    config()->set('envai.images.artifact_disk', 'image-artifacts');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'must not configure ACL or grant options');
});

it('rejects the production s3 alias disk when visibility is non-private', function (): void {
    config()->set('filesystems.disks.s3.bucket', 'private-artifacts');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'public');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('envai.images.private_artifact_disk', 's3');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->privateArtifactDisk())
        ->toThrow(RuntimeException::class, 'must use private visibility');
});

it('rejects the production s3 alias disk when visibility is not configured', function (): void {
    config()->set('filesystems.disks.s3', [
        'driver' => 's3',
        'region' => 'eu-central-1',
        'bucket' => 'artifacts',
        'retain_visibility' => false,
        'throw' => true,
    ]);
    config()->set('envai.images.artifact_disk', 's3');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->artifactDisk())
        ->toThrow(RuntimeException::class, 'must use private visibility');
});
