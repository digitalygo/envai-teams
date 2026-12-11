<?php

declare(strict_types=1);

namespace App\Services\Wiki\Data;

use App\Models\WikiArtifact;
use App\Models\WikiSource;
use Carbon\CarbonImmutable;

final readonly class ManagedWikiDocument
{
    public string $name;

    public function __construct(
        public string $kind,
        public string $id,
        public string $path,
        public string $handle,
        public int $revision,
        public string $checksum,
        public string $status,
        public ?CarbonImmutable $createdAt,
        public ?CarbonImmutable $updatedAt,
        public int $size,
        public WikiSource|WikiArtifact $record,
    ) {
        $this->name = basename($path);
    }

    public function withSize(int $size): self
    {
        return new self(
            $this->kind,
            $this->id,
            $this->path,
            $this->handle,
            $this->revision,
            $this->checksum,
            $this->status,
            $this->createdAt,
            $this->updatedAt,
            $size,
            $this->record,
        );
    }

    public function wiki(): array
    {
        $wiki = [
            'kind' => $this->kind,
            'id' => $this->id,
            'revision' => $this->revision,
            'status' => $this->status,
        ];

        if ($this->createdAt !== null) {
            $wiki['created_at'] = $this->createdAt->toIso8601String();
        }

        if ($this->updatedAt !== null) {
            $wiki['updated_at'] = $this->updatedAt->toIso8601String();
        }

        return $wiki;
    }
}
