<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final readonly class ConvertedDocument
{
    public function __construct(public string $path, public array $metadata = [], public array $usage = []) {}

    public function checksum(): string
    {
        return hash_file('sha256', $this->path);
    }

    public function bytes(): int
    {
        return filesize($this->path);
    }

    public function remove(): void
    {
        if (is_file($this->path)) {
            unlink($this->path);
        }
    }
}
