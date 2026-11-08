<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

final readonly class MediaPurgeResult
{
    public function __construct(
        public int $absorbed,
        public string $pricedTotal,
        public int $unknownCount,
        public string $heldTotal,
    ) {}

    public function toArray(): array
    {
        return [
            'absorbed' => $this->absorbed,
            'priced_total' => $this->pricedTotal,
            'unknown_count' => $this->unknownCount,
            'held_total' => $this->heldTotal,
        ];
    }
}
