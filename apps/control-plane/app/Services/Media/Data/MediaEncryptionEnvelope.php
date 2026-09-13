<?php

declare(strict_types=1);

namespace App\Services\Media\Data;

use App\Services\Media\Exceptions\MediaEncryptionException;

final readonly class MediaEncryptionEnvelope
{
    public const VERSION = 1;

    public const ALGORITHM = 'aes-256-gcm';

    public function __construct(
        public int $version,
        public string $algorithm,
        public string $nonce,
        public string $tag,
    ) {}

    public static function fromArray(array $envelope): self
    {
        $version = $envelope['version'] ?? null;
        $algorithm = $envelope['algorithm'] ?? null;
        $nonce = $envelope['nonce'] ?? null;
        $tag = $envelope['tag'] ?? null;

        if (! is_int($version) || ! is_string($algorithm) || ! is_string($nonce) || ! is_string($tag)) {
            throw new MediaEncryptionException('Media encryption envelope metadata is malformed.');
        }

        if ($algorithm !== self::ALGORITHM) {
            throw new MediaEncryptionException('Media encryption envelope algorithm is unsupported.');
        }

        return new self($version, $algorithm, $nonce, $tag);
    }

    public function toArray(): array
    {
        return [
            'version' => $this->version,
            'algorithm' => $this->algorithm,
            'nonce' => $this->nonce,
            'tag' => $this->tag,
        ];
    }
}
