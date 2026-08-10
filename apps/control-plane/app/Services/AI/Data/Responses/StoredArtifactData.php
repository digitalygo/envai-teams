<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Responses;

final readonly class StoredArtifactData
{
    public function __construct(
        public string $disk,
        public string $path,
        public string $mimeType,
        public int $size,
        public ?string $publicUrl = null,
        public ?string $downloadUrl = null,
    ) {}
}
