<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog\Data;

use Carbon\CarbonImmutable;

final readonly class ModelCatalogSnapshot
{
    /**
     * @param  list<ModelCatalogEntry>  $entries
     */
    public function __construct(
        public array $entries,
        public CarbonImmutable $capturedAt,
    ) {}

    /**
     * @return list<string>
     */
    public function ids(): array
    {
        return array_map(
            fn (ModelCatalogEntry $entry): string => $entry->id,
            $this->entries,
        );
    }

    public function count(): int
    {
        return count($this->entries);
    }
}
