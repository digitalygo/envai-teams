<?php

declare(strict_types=1);

namespace App\Services\Media\Contracts;

use DateTimeInterface;

interface MediaKeyStore
{
    public function put(string $keyId, string $key, DateTimeInterface $expiresAt): void;

    public function get(string $keyId): string;

    public function delete(string $keyId): void;
}
