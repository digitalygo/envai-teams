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

it('deletes every version of an exact accepted-input key with bounded pagination', function (): void {
    $this->disk->versionResponses = [
        ['Versions' => [['Key' => 'accepted-key', 'VersionId' => 'v1'], ['Key' => 'accepted-key', 'VersionId' => 'v2'], ['Key' => 'accepted-key/child', 'VersionId' => 'child']], 'DeleteMarkers' => [['Key' => 'accepted-key', 'VersionId' => 'marker']], 'IsTruncated' => true, 'NextKeyMarker' => 'accepted-key', 'NextVersionIdMarker' => 'v2'],
        ['Versions' => [['Key' => 'accepted-key', 'VersionId' => 'v3']], 'DeleteMarkers' => [], 'IsTruncated' => false],
        ['Versions' => [], 'DeleteMarkers' => [], 'IsTruncated' => false],
    ];

    $this->store->deleteAllVersions('s3', 'accepted-key');

    $deleted = array_values(array_filter($this->disk->calls, fn (array $call): bool => $call[0] === 'delete'));
    expect(array_column(array_column($deleted, 1), 'VersionId'))->toBe(['v1', 'v2', 'marker', 'v3']);
    expect(array_column(array_column($deleted, 1), 'Key'))->toBe(['accepted-key', 'accepted-key', 'accepted-key', 'accepted-key']);
    expect(array_column($this->disk->calls, 0))->toBe(['list_versions', 'delete', 'delete', 'delete', 'list_versions', 'delete', 'list_versions']);
    expect($this->disk->calls[4][1]['KeyMarker'])->toBe('accepted-key')->and($this->disk->calls[4][1]['VersionIdMarker'])->toBe('v2');
});

it('bounds exact-key version pagination and keeps the cleanup intent on overflow', function (): void {
    for ($page = 0; $page < 32; $page++) {
        $this->disk->versionResponses[] = ['Versions' => [], 'DeleteMarkers' => [], 'IsTruncated' => true, 'NextKeyMarker' => 'accepted-key-'.$page, 'NextVersionIdMarker' => 'v'.$page];
    }

    expect(fn () => $this->store->deleteAllVersions('s3', 'accepted-key'))->toThrow(WikiException::class, 'original delete unconfirmed');
    expect(count(array_filter($this->disk->calls, fn (array $call): bool => $call[0] === 'list_versions')))->toBe(32);
});

it('fails closed on invalid version identities and stalled listing cursors', function (): void {
    $this->disk->versionResponses = [['Versions' => [['Key' => 'accepted-key']], 'DeleteMarkers' => [], 'IsTruncated' => false]];
    expect(fn () => $this->store->deleteAllVersions('s3', 'accepted-key'))->toThrow(WikiException::class, 'original delete unconfirmed');
    $this->disk->calls = [];
    $this->disk->versionResponses = [['Versions' => [], 'DeleteMarkers' => [], 'IsTruncated' => true]];
    expect(fn () => $this->store->deleteAllVersions('s3', 'accepted-key'))->toThrow(WikiException::class, 'original delete unconfirmed');
    expect(array_column($this->disk->calls, 0))->toBe(['list_versions']);
});

it('preserves cleanup obligations when exact-key version deletion fails', function (): void {
    $this->disk->versionResponses = [['Versions' => [['Key' => 'accepted-key', 'VersionId' => 'v1'], ['Key' => 'accepted-key', 'VersionId' => 'v2']], 'DeleteMarkers' => [], 'IsTruncated' => false]];
    $this->disk->deleteFailure = 403;

    expect(fn () => $this->store->deleteAllVersions('s3', 'accepted-key'))->toThrow(WikiException::class, 'original delete unconfirmed');
    expect(count(array_filter($this->disk->calls, fn (array $call): bool => $call[0] === 'delete')))->toBe(2);
});

it('preserves a failed exact-key version listing for cleanup retry', function (): void {
    $this->disk->versionsFailure = 403;

    expect(fn () => $this->store->deleteAllVersions('s3', 'accepted-key'))->toThrow(WikiException::class, 'original delete unconfirmed');
    expect(array_column($this->disk->calls, 0))->toBe(['list_versions']);
});

it('copies a versioned private original into an immutable accepted snapshot', function (): void {
    $result = $this->store->copy('s3', 'original-key', $this->disk->version, 'accepted-key', hash('sha256', 'text'), 4, 'text/plain');
    expect($result['version_id'])->toBe($this->disk->version);
    expect(array_column($this->disk->calls, 0))->toBe(['get', 'put', 'head']);
    expect($this->disk->calls[0][1]['VersionId'])->toBe($this->disk->version)->and($this->disk->calls[1][1]['Key'])->toBe('accepted-key')->and($this->disk->calls[1][1]['IfNoneMatch'])->toBe('*');
});

it('fails after a private accepted write when post-put verification fails', function (): void {
    $this->disk->headFailure = 403;

    expect(fn () => $this->store->copy('s3', 'original-key', $this->disk->version, 'accepted-key', hash('sha256', 'text'), 4, 'text/plain'))->toThrow(WikiException::class, 'original storage unavailable');
    expect(array_column($this->disk->calls, 0))->toBe(['get', 'put', 'head'])->and($this->disk->content)->toBe('text');
});

it('recovers an already written accepted snapshot after a precondition failure', function (): void {
    $this->disk->putFailure = 412;
    expect($this->store->copy('s3', 'original-key', $this->disk->version, 'accepted-key', hash('sha256', 'text'), 4, 'text/plain')['version_id'])->toBe($this->disk->version);
    expect(array_column($this->disk->calls, 0))->toBe(['get', 'put', 'head']);
});

it('fails an accepted snapshot copy on access denial', function (): void {
    $this->disk->putFailure = 403;
    expect(fn () => $this->store->copy('s3', 'original-key', $this->disk->version, 'accepted-key', hash('sha256', 'text'), 4, 'text/plain'))->toThrow(WikiException::class, 'original storage unavailable');
});

it('fails an accepted snapshot copy when the source disappeared', function (): void {
    $this->disk->getFailure = 404;
    expect(fn () => $this->store->copy('s3', 'original-key', $this->disk->version, 'accepted-key', hash('sha256', 'text'), 4, 'text/plain'))->toThrow(WikiException::class, 'original not found');
});
