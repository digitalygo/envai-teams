<?php

declare(strict_types=1);

use App\Services\AI\Lifecycle\ImageStorageDiskResolver;
use App\Services\Media\Exceptions\MediaConfigurationException;
use App\Services\Media\ManagedMediaObjectKey;

beforeEach(function (): void {
    $this->resolver = new ImageStorageDiskResolver;
});

it('resolves the default filesystem disk outside production', function (): void {
    config()->set('filesystems.default', 'local');

    expect($this->resolver->disk())->toBe('local');
});

it('follows the default filesystem disk selection', function (): void {
    config()->set('filesystems.default', 'public');

    expect($this->resolver->disk())->toBe('public');
});

it('rejects an undefined default disk', function (): void {
    config()->set('filesystems.default', 'missing-disk');

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'not defined');
});

it('rejects a non s3 default disk in production', function (): void {
    config()->set('filesystems.default', 'local');
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must use the s3 driver');
});

it('accepts a production s3 default disk that relies on the default credential chain', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('filesystems.disks.s3.options', ['mup_threshold' => 64 * 1024 * 1024]);
    app()['env'] = 'production';

    expect($this->resolver->disk())->toBe('s3');
});

it('rejects a production s3 default disk whose multipart threshold is not above the media maximum', function (int $threshold): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('filesystems.disks.s3.options', ['mup_threshold' => $threshold]);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must set options.mup_threshold above the media object maximum');
})->with([
    'at the media maximum' => 50 * 1024 * 1024,
    'below the media maximum' => 16 * 1024 * 1024,
]);

it('rejects a production s3 default disk without a multipart threshold', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('filesystems.disks.s3.options', []);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must set options.mup_threshold above the media object maximum');
});

it('rejects a production s3 default disk with a non integer multipart threshold', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('filesystems.disks.s3.options', ['mup_threshold' => '67108864']);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must set options.mup_threshold above the media object maximum');
});

it('rejects a production s3 default disk with a missing bucket', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', '');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'requires a bucket and region');
});

it('rejects a production s3 default disk with a missing region', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', '');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'requires a bucket and region');
});

it('rejects a production s3 default disk with non-private visibility', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'public');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must use private visibility');
});

it('rejects a production s3 default disk when visibility is missing', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3', [
        'driver' => 's3',
        'bucket' => 'private-media',
        'region' => 'eu-central-1',
        'retain_visibility' => false,
        'throw' => true,
    ]);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must use private visibility');
});

it('rejects a production s3 default disk when throw is not exactly true', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', false);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must throw storage failures');
});

it('rejects a production s3 default disk when retain_visibility is not exactly false', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', true);
    config()->set('filesystems.disks.s3.throw', true);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must set retain_visibility to false');
});

it('rejects a production s3 default disk with a configured ACL option', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('filesystems.disks.s3.options', ['ACL' => 'public-read']);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must not configure ACL or grant options');
});

it('rejects a production s3 default disk with a nested grant option', function (): void {
    config()->set('filesystems.default', 's3');
    config()->set('filesystems.disks.s3.bucket', 'private-media');
    config()->set('filesystems.disks.s3.region', 'eu-central-1');
    config()->set('filesystems.disks.s3.visibility', 'private');
    config()->set('filesystems.disks.s3.retain_visibility', false);
    config()->set('filesystems.disks.s3.throw', true);
    config()->set('filesystems.disks.s3.options', ['params' => ['GrantRead' => 'uri="http://example.com"']]);
    app()['env'] = 'production';

    expect(fn (): string => $this->resolver->disk())
        ->toThrow(RuntimeException::class, 'must not configure ACL or grant options');
});

it('validates the default disk and managed prefix together', function (): void {
    config()->set('filesystems.default', 'missing-disk');

    expect(fn () => $this->resolver->assertConfigured())
        ->toThrow(RuntimeException::class, 'not defined');
});

it('accepts a safe lower-case managed storage prefix', function (): void {
    ManagedMediaObjectKey::assertSafePrefix('media/v1/local');
    ManagedMediaObjectKey::assertSafePrefix('media/v1/alpha');

    expect(true)->toBeTrue();
});

it('rejects unsafe managed storage prefixes', function (string $prefix): void {
    expect(fn () => ManagedMediaObjectKey::assertSafePrefix($prefix))
        ->toThrow(MediaConfigurationException::class, 'safe lower-case path');
})->with([
    'empty' => '',
    'uppercase' => 'Media/V1',
    'leading slash' => '/media/v1',
    'trailing slash' => 'media/v1/',
    'single segment' => 'media',
    'space' => 'media v1',
    'traversal' => 'media/../v1',
    'backslash' => 'media\\v1',
]);

it('builds managed upload object keys from generated identifiers only', function (): void {
    config()->set('envai.media.storage_prefix', 'media/v1/local');

    expect(ManagedMediaObjectKey::upload('upl_01J4ZZZZZZZZZZZZZZZZZZZZZZ'))
        ->toBe('media/v1/local/uploads/upl_01J4ZZZZZZZZZZZZZZZZZZZZZZ/original.enc');
    expect(ManagedMediaObjectKey::uploadPlain('upl_01J4ZZZZZZZZZZZZZZZZZZZZZZ'))
        ->toBe('media/v1/local/uploads/upl_01J4ZZZZZZZZZZZZZZZZZZZZZZ/original');
});

it('builds generated object keys and recognizes only managed keys', function (): void {
    config()->set('envai.media.storage_prefix', 'media/v1/local');

    expect(ManagedMediaObjectKey::generated('igr_01J4ZZZZZZZZZZZZZZZZZZZZZZ', 0, 'png'))
        ->toBe('media/v1/local/generated/igr_01J4ZZZZZZZZZZZZZZZZZZZZZZ/igr_01J4ZZZZZZZZZZZZZZZZZZZZZZ_0.png');
    expect(ManagedMediaObjectKey::isManaged('media/v1/local/uploads/id/original.enc'))->toBeTrue();
    expect(ManagedMediaObjectKey::isManaged('uploads/id/original.enc'))->toBeFalse();
});
