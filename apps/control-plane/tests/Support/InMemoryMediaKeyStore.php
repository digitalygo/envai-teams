<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaKeyNotFoundException;
use DateTimeInterface;

class InMemoryMediaKeyStore implements MediaKeyStore
{
    private array $keys = [];

    private array $expiries = [];

    public function put(string $keyId, string $key, DateTimeInterface $expiresAt): void
    {
        $this->keys[$keyId] = $key;
        $this->expiries[$keyId] = $expiresAt->getTimestamp();
    }

    public function get(string $keyId): string
    {
        if (! isset($this->keys[$keyId])) {
            throw new MediaKeyNotFoundException('Media key is missing or has expired.');
        }

        return $this->keys[$keyId];
    }

    public function delete(string $keyId): void
    {
        unset($this->keys[$keyId], $this->expiries[$keyId]);
    }

    public function has(string $keyId): bool
    {
        return isset($this->keys[$keyId]);
    }

    public function expiry(string $keyId): ?int
    {
        return $this->expiries[$keyId] ?? null;
    }

    public function keyIds(): array
    {
        return array_keys($this->keys);
    }
}
