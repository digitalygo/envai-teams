<?php

declare(strict_types=1);

namespace App\Services\Media\Data;

final readonly class EncryptedObject
{
    public function __construct(
        public string $ciphertext,
        public MediaEncryptionEnvelope $envelope,
    ) {}
}
