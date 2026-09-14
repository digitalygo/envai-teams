<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Responses;

final readonly class StoredArtifactData
{
    public function __construct(
        public string $artifactId,
        public string $disk,
        public string $objectKey,
        public string $mimeType,
        public int $size,
        public ?string $wrappedKey,
        public ?array $envelope,
        public string $downloadUrl,
    ) {}
}
