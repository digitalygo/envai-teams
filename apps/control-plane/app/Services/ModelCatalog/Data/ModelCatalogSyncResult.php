<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog\Data;

final readonly class ModelCatalogSyncResult
{
    public function __construct(
        public int $created,
        public int $updated,
        public int $unavailable,
        public bool $overlapping,
    ) {}

    public static function overlapping(): self
    {
        return new self(created: 0, updated: 0, unavailable: 0, overlapping: true);
    }
}
