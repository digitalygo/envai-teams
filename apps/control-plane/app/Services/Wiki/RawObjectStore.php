<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use Aws\Exception\AwsException;
use Illuminate\Support\Facades\Storage;

class RawObjectStore
{
    public function store(string $disk, string $key, string $localPath, string $sha256, int $bytes, string $mime): array
    {
        $storage = Storage::disk($disk);
        $stream = fopen($localPath, 'rb');
        if ($stream === false) {
            throw new WikiException('upload_unreadable', 422);
        }
        try {
            if (method_exists($storage, 'getClient')) {
                try {
                    $result = $storage->getClient()->putObject(['Bucket' => config('filesystems.disks.'.$disk.'.bucket'), 'Key' => $key, 'Body' => $stream, 'ContentLength' => $bytes, 'ContentType' => $mime, 'IfNoneMatch' => '*', 'ChecksumSHA256' => base64_encode(hex2bin($sha256)), 'Metadata' => ['sha256' => $sha256]]);
                } catch (AwsException $e) {
                    if ($e->getStatusCode() !== 412) {
                        throw new WikiException('original_storage_unavailable', 503);
                    }

                    return $this->verify($disk, $key, null, $sha256, $bytes);
                }

                return $this->verify($disk, $key, isset($result['VersionId']) ? (string) $result['VersionId'] : null, $sha256, $bytes);
            }
            if (! app()->environment('testing')) {
                throw new WikiException('private_s3_required', 503);
            }
            if (! $storage->exists($key) && ! $storage->put($key, $stream, ['visibility' => 'private'])) {
                throw new WikiException('original_storage_unavailable', 503);
            }

            return $this->verify($disk, $key, null, $sha256, $bytes);
        } finally {
            fclose($stream);
        }
    }

    public function verify(string $disk, string $key, ?string $version, string $sha256, int $bytes): array
    {
        $storage = Storage::disk($disk);
        if (method_exists($storage, 'getClient')) {
            try {
                $args = ['Bucket' => config('filesystems.disks.'.$disk.'.bucket'), 'Key' => $key];
                if ($version !== null) {
                    $args['VersionId'] = $version;
                }
                $result = $storage->getClient()->headObject($args);
                if ((int) $result['ContentLength'] !== $bytes || ($result['Metadata']['sha256'] ?? null) !== $sha256) {
                    throw new WikiException('original_checksum_mismatch', 503);
                }
                if (isset($result['ChecksumSHA256'])) {
                    if (! hash_equals(base64_encode(hex2bin($sha256)), (string) $result['ChecksumSHA256'])) {
                        throw new WikiException('original_checksum_mismatch', 503);
                    }
                } else {
                    if (isset($result['VersionId'])) {
                        $args['VersionId'] = $result['VersionId'];
                    }
                    $body = $storage->getClient()->getObject($args)['Body'];
                    $hash = hash_init('sha256');
                    $seen = 0;
                    while (! $body->eof()) {
                        $chunk = $body->read(65_536);
                        $seen += strlen($chunk);
                        if ($seen > $bytes) {
                            $body->close();
                            throw new WikiException('original_checksum_mismatch', 503);
                        }
                        hash_update($hash, $chunk);
                    }
                    $body->close();
                    if ($seen !== $bytes || ! hash_equals($sha256, hash_final($hash))) {
                        throw new WikiException('original_checksum_mismatch', 503);
                    }
                }

                return ['version_id' => isset($result['VersionId']) ? (string) $result['VersionId'] : $version];
            } catch (AwsException $e) {
                throw new WikiException($e->getStatusCode() === 404 ? 'original_not_found' : 'original_storage_unavailable', $e->getStatusCode() === 404 ? 404 : 503);
            }
        }
        if (! app()->environment('testing')) {
            throw new WikiException('private_s3_required', 503);
        }
        if (! $storage->exists($key)) {
            throw new WikiException('original_not_found', 404);
        }
        if ($storage->size($key) !== $bytes || ! hash_equals($sha256, hash('sha256', $storage->get($key)))) {
            throw new WikiException('original_checksum_mismatch', 503);
        }

        return ['version_id' => null];
    }

    public function objects(string $disk, string $prefix): array
    {
        $storage = Storage::disk($disk);
        $objects = [];
        foreach ($storage->allFiles($prefix) as $key) {
            $version = null;
            if (method_exists($storage, 'getClient')) {
                try {
                    $result = $storage->getClient()->headObject(['Bucket' => config('filesystems.disks.'.$disk.'.bucket'), 'Key' => $key]);
                    $version = isset($result['VersionId']) ? (string) $result['VersionId'] : null;
                } catch (AwsException $error) {
                    if ($error->getStatusCode() === 404) {
                        continue;
                    }
                    throw new WikiException('original_storage_unavailable', 503);
                }
            }
            $objects[] = ['key' => $key, 'version_id' => $version];
        }

        return $objects;
    }

    public function delete(string $disk, string $key, ?string $version): void
    {
        $storage = Storage::disk($disk);
        if (method_exists($storage, 'getClient')) {
            $args = ['Bucket' => config('filesystems.disks.'.$disk.'.bucket'), 'Key' => $key];
            if ($version !== null) {
                $args['VersionId'] = $version;
            }
            try {
                $storage->getClient()->deleteObject($args);
                $storage->getClient()->headObject($args);
            } catch (AwsException $e) {
                if ($e->getStatusCode() === 404) {
                    return;
                }
                throw new WikiException('original_delete_unconfirmed', 503);
            }
            throw new WikiException('original_delete_unconfirmed', 503);
        }
        if (! app()->environment('testing')) {
            throw new WikiException('private_s3_required', 503);
        }
        if (! $storage->delete($key) || $storage->exists($key)) {
            throw new WikiException('original_delete_unconfirmed', 503);
        }
    }
}
