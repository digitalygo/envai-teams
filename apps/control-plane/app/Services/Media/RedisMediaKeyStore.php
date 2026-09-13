<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaKeyIntegrityException;
use App\Services\Media\Exceptions\MediaKeyNotFoundException;
use App\Services\Media\Exceptions\MediaKeyStoreException;
use DateTimeImmutable;
use DateTimeInterface;
use Illuminate\Redis\Connections\Connection;
use Illuminate\Redis\RedisManager;

final class RedisMediaKeyStore implements MediaKeyStore
{
    public const KEY_BYTES = 32;

    private const KEY_ID_PATTERN = '/^(?:generation:igr|upload:upl)_[0-7][0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{25}\\z/';

    public function __construct(
        private readonly RedisManager $redis,
        private readonly string $connection,
        private readonly string $prefix,
    ) {}

    public function put(string $keyId, string $key, DateTimeInterface $expiresAt): void
    {
        $this->assertValidKeyId($keyId);

        if (strlen($key) !== self::KEY_BYTES) {
            throw new MediaKeyIntegrityException('Media key material has an invalid size.');
        }

        $expiryMilliseconds = $this->epochMilliseconds($expiresAt);

        if ($expiryMilliseconds <= $this->epochMilliseconds(new DateTimeImmutable)) {
            throw new MediaKeyStoreException('Media key expiry is already in the past.');
        }

        $stored = $this->connection()->set($this->storageKey($keyId), $key, 'PXAT', $expiryMilliseconds, 'NX');

        if ($stored !== true) {
            throw new MediaKeyStoreException('Media key already exists for the requested identifier.');
        }
    }

    public function get(string $keyId): string
    {
        $this->assertValidKeyId($keyId);

        $key = $this->connection()->get($this->storageKey($keyId));

        if (! is_string($key) || $key === '') {
            throw new MediaKeyNotFoundException('Media key is missing or has expired.');
        }

        if (strlen($key) !== self::KEY_BYTES) {
            throw new MediaKeyIntegrityException('Media key material has an invalid size.');
        }

        return $key;
    }

    public function delete(string $keyId): void
    {
        $this->assertValidKeyId($keyId);

        $this->connection()->del($this->storageKey($keyId));
    }

    private function assertValidKeyId(string $keyId): void
    {
        if (preg_match(self::KEY_ID_PATTERN, $keyId) !== 1) {
            throw new MediaKeyIntegrityException('Media key identifier is invalid.');
        }
    }

    private function connection(): Connection
    {
        return $this->redis->connection($this->connection);
    }

    private function storageKey(string $keyId): string
    {
        return $this->prefix.$keyId;
    }

    private function epochMilliseconds(DateTimeInterface $moment): int
    {
        return ($moment->getTimestamp() * 1000) + (int) $moment->format('v');
    }
}
