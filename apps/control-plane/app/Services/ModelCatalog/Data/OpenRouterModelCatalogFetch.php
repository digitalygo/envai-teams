<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog\Data;

use Carbon\CarbonImmutable;

final readonly class OpenRouterModelCatalogFetch
{
    /**
     * @param  list<mixed>  $entries
     */
    public function __construct(
        public array $entries,
        public CarbonImmutable $capturedAt,
    ) {}
}
