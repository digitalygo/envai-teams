<?php

declare(strict_types=1);

use App\Services\Wiki\RawObjectStore;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\Storage;
use Tests\Support\VersionedObjectDisk;

beforeEach(function (): void {
    $this->disk = new VersionedObjectDisk;
    $this->disk->version = str_repeat('opaque-version-', 30);
    Storage::shouldReceive('disk')->with('s3')->andReturn($this->disk);
    config(['filesystems.disks.s3.bucket' => 'private-originals']);
    $this->store = app(RawObjectStore::class);
    $this->path = tempnam(sys_get_temp_dir(), 'wiki-original');
    file_put_contents($this->path, 'text');
});

afterEach(function (): void {
    unlink($this->path);
});

it('streams immutable S3 upload and verifies exact checksum and long version identity', function (): void {
    $result = $this->store->store('s3', 'original-key', $this->path, hash('sha256', 'text'), 4, 'text/plain');
    expect($result['version_id'])->toBe($this->disk->version);
    $put = $this->disk->calls[0][1];
    expect($put['IfNoneMatch'])->toBe('*')->and($put['ChecksumSHA256'])->toBe(base64_encode(hash('sha256', 'text', true)))->and($put['ContentLength'])->toBe(4);
    expect($this->disk->calls[1][1]['VersionId'])->toBe($this->disk->version);
    $this->store->delete('s3', 'original-key', $this->disk->version);
    expect($this->disk->calls[2][1]['VersionId'])->toBe($this->disk->version)->and($this->disk->calls[3][1]['VersionId'])->toBe($this->disk->version);
});

it('verifies compatible S3 with a bounded stream when checksum header unavailable', function (): void {
    $this->disk->checksumHeader = false;
    expect($this->store->verify('s3', 'original-key', $this->disk->version, hash('sha256', 'text'), 4)['version_id'])->toBe($this->disk->version);
    expect(array_column($this->disk->calls, 0))->toBe(['head', 'get']);
    expect($this->disk->calls[1][1]['VersionId'])->toBe($this->disk->version);
});

it('recovers an existing immutable object without writing it again after precondition failure', function (): void {
    $this->disk->putFailure = 412;
    expect($this->store->store('s3', 'original-key', $this->path, hash('sha256', 'text'), 4, 'text/plain')['version_id'])->toBe($this->disk->version);
    expect(array_column($this->disk->calls, 0))->toBe(['put', 'head']);
});

it('fails explicitly on checksum size access denial and ambiguous deletes', function (): void {
    expect(fn () => $this->store->verify('s3', 'original-key', null, hash('sha256', 'wrong'), 4))->toThrow(WikiException::class, 'original checksum mismatch');
    expect(fn () => $this->store->verify('s3', 'original-key', null, hash('sha256', 'text'), 8))->toThrow(WikiException::class, 'original checksum mismatch');
    $this->disk->putFailure = 403;
    expect(fn () => $this->store->store('s3', 'original-key', $this->path, hash('sha256', 'text'), 4, 'text/plain'))->toThrow(WikiException::class, 'original storage unavailable');
    $this->disk->headFailure = 404;
    expect(fn () => $this->store->verify('s3', 'original-key', null, hash('sha256', 'text'), 4))->toThrow(WikiException::class, 'original not found');
    $this->disk->headFailure = 403;
    expect(fn () => $this->store->verify('s3', 'original-key', null, hash('sha256', 'text'), 4))->toThrow(WikiException::class, 'original storage unavailable');
    $this->disk->deleteFailure = 403;
    expect(fn () => $this->store->delete('s3', 'original-key', $this->disk->version))->toThrow(WikiException::class, 'original delete unconfirmed');
});

it('discovers nested orphan objects with their exact S3 version inside the owner prefix', function (): void {
    $this->disk->keys = ['chat/owner/derived/orphan.md', 'chat/foreign/derived/private.md'];
    expect($this->store->objects('s3', 'chat/owner'))->toBe([
        ['key' => 'chat/owner/derived/orphan.md', 'version_id' => $this->disk->version],
    ]);
    expect($this->disk->calls)->toBe([
        ['head', ['Bucket' => 'private-originals', 'Key' => 'chat/owner/derived/orphan.md']],
    ]);
});

it('tolerates concurrently removed orphan objects but preserves access failures for retry', function (): void {
    $this->disk->keys = ['chat/owner/derived/orphan.md'];
    $this->disk->headFailure = 404;
    expect($this->store->objects('s3', 'chat/owner'))->toBe([]);
    $this->disk->headFailure = 403;
    expect(fn () => $this->store->objects('s3', 'chat/owner'))->toThrow(WikiException::class, 'original storage unavailable');
});
