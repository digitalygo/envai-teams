<?php

declare(strict_types=1);

namespace Tests\Support;

use RuntimeException;

final class FailingStagingDeleteMediaKeyStore extends InMemoryMediaKeyStore
{
    public function delete(string $keyId): void
    {
        if (str_starts_with($keyId, 'upload:')) {
            throw new RuntimeException('redis unavailable');
        }

        parent::delete($keyId);
    }
}
