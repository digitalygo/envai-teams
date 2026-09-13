<?php

declare(strict_types=1);

use Aws\CommandInterface;
use Aws\MockHandler;
use Aws\Result;
use GuzzleHttp\Psr7\Utils;
use Illuminate\Filesystem\AwsS3V3Adapter as IlluminateAwsS3V3Adapter;
use Illuminate\Filesystem\FilesystemAdapter;
use League\Flysystem\AwsS3V3\AwsS3V3Adapter;
use League\Flysystem\Filesystem;
use League\Flysystem\UnableToSetVisibility;
use League\Flysystem\UnableToWriteFile;
use Psr\Http\Message\RequestInterface;
use Psr\Http\Message\StreamInterface;

function privateS3TestDisk(array $overrides = []): array
{
    $handler = new MockHandler;
    $captured = new ArrayObject;

    $httpHandler = function (CommandInterface $command, RequestInterface $request) use ($handler, $captured) {
        $captured[$command->getName()] = $request;

        return $handler($command, $request);
    };

    $disk = Storage::build(array_merge([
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
        'handler' => $httpHandler,
    ], $overrides));

    return ['disk' => $disk, 'mock' => $handler, 'captured' => $captured];
}

function productionS3TestDisk(array $overrides = []): array
{
    return privateS3TestDisk(array_merge([
        'options' => config('filesystems.disks.s3.options'),
    ], $overrides));
}

function maximumMediaStream(): StreamInterface
{
    $resource = fopen('php://temp/maxmemory:1048576', 'r+');
    fseek($resource, 50 * 1024 * 1024 - 1);
    fwrite($resource, 'a');
    rewind($resource);

    return Utils::streamFor($resource);
}

it('wires the AWS S3 Flysystem adapter for an s3 disk without contacting the network', function (): void {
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

    expect($disk)
        ->toBeInstanceOf(IlluminateAwsS3V3Adapter::class)
        ->toBeInstanceOf(FilesystemAdapter::class)
        ->and($disk->getAdapter())->toBeInstanceOf(AwsS3V3Adapter::class)
        ->and($disk->getDriver())->toBeInstanceOf(Filesystem::class);
});

it('sends an ordinary string write without an ACL header', function (): void {
    $context = privateS3TestDisk();
    $context['mock']->append(new Result([]));

    $context['disk']->put('generated/plain.png', 'payload');

    expect(isset($context['captured']['PutObject']))->toBeTrue();
    expect($context['captured']['PutObject']->hasHeader('x-amz-acl'))->toBeFalse()
        ->and($context['captured']['PutObject']->getHeaderLine('x-amz-acl'))->toBe('');
});

it('uploads a payload at the media maximum with a single PutObject under the production threshold', function (): void {
    $context = productionS3TestDisk();
    $context['mock']->append(new Result([]));

    $context['disk']->put('generated/maximum.bin', maximumMediaStream());

    expect(config('filesystems.disks.s3.options.mup_threshold'))->toBeGreaterThan((int) config('envai.media.max_object_bytes'));
    expect($context['captured']->count())->toBe(1);
    expect(isset($context['captured']['PutObject']))->toBeTrue();
    expect(isset($context['captured']['CreateMultipartUpload']))->toBeFalse();
});

it('strips the ACL header from a deliberately low multipart threshold kept only for ACL coverage', function (): void {
    $context = privateS3TestDisk(['options' => ['mup_threshold' => 1]]);
    $context['mock']->append(new Result(['UploadId' => 'test-upload-id']));
    $context['mock']->append(new Result(['ETag' => '"part-etag"']));
    $context['mock']->append(new Result(['ETag' => '"complete-etag"']));

    $context['disk']->put('generated/multipart.png', str_repeat('a', 64));

    expect(isset($context['captured']['CreateMultipartUpload']))->toBeTrue();
    expect($context['captured']['CreateMultipartUpload']->hasHeader('x-amz-acl'))->toBeFalse()
        ->and($context['captured']['CreateMultipartUpload']->getHeaderLine('x-amz-acl'))->toBe('');
});

it('rejects a public per-write visibility override before transport', function (): void {
    $context = privateS3TestDisk();
    $context['mock']->append(new Result([]));

    expect(fn () => $context['disk']->put('generated/public.png', 'payload', ['visibility' => 'public']))
        ->toThrow(UnableToWriteFile::class, 'Explicit non-private ACLs');

    expect($context['captured']->count())->toBe(0);
});

it('rejects a configured explicit acl before transport', function (): void {
    $context = privateS3TestDisk(['options' => ['ACL' => 'public-read']]);
    $context['mock']->append(new Result([]));

    expect(fn () => $context['disk']->put('generated/configured.png', 'payload'))
        ->toThrow(UnableToWriteFile::class, 'Explicit non-private ACLs');

    expect($context['captured']->count())->toBe(0);
});

it('rejects a configured grant before transport', function (): void {
    $context = privateS3TestDisk(['options' => ['GrantRead' => 'uri="http://example.com"']]);
    $context['mock']->append(new Result([]));

    expect(fn () => $context['disk']->put('generated/grant.png', 'payload'))
        ->toThrow(UnableToWriteFile::class, 'Explicit GrantRead');

    expect($context['captured']->count())->toBe(0);
});

it('rejects set visibility before transport', function (): void {
    $context = privateS3TestDisk();

    expect(fn () => $context['disk']->setVisibility('generated/any.png', 'private'))
        ->toThrow(UnableToSetVisibility::class);

    expect($context['captured']->count())->toBe(0);
});

it('rejects a direct put object acl command before transport', function (): void {
    $context = privateS3TestDisk();

    expect(fn () => $context['disk']->getClient()->putObjectAcl([
        'Bucket' => 'test-artifacts',
        'Key' => 'generated/any.png',
        'ACL' => 'private',
    ]))->toThrow(RuntimeException::class, 'Object ACL updates are not allowed');

    expect($context['captured']->count())->toBe(0);
});

it('keeps ordinary reads working', function (): void {
    $context = privateS3TestDisk();
    $context['mock']->append(new Result(['Body' => Utils::streamFor('payload')]));

    expect($context['disk']->get('generated/read.png'))->toBe('payload');
    expect(isset($context['captured']['GetObject']))->toBeTrue();
    expect($context['captured']['GetObject']->hasHeader('x-amz-acl'))->toBeFalse()
        ->and($context['captured']['GetObject']->getHeaderLine('x-amz-acl'))->toBe('');
});
