<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use Carbon\CarbonImmutable;

final readonly class SpendPeriodSnapshot
{
    public function __construct(
        public ?string $id,
        public CarbonImmutable $startsAt,
        public ?CarbonImmutable $endsAt,
        public string $spent,
        public string $reserved,
        public ?string $remaining,
        public int $resetVersion,
    ) {}

    public function toArray(): array
    {
        return [
            'starts_at' => $this->startsAt->toIso8601String(),
            'ends_at' => $this->endsAt?->toIso8601String(),
            'spent' => $this->spent,
            'reserved' => $this->reserved,
            'remaining' => $this->remaining,
            'reset_version' => $this->resetVersion,
        ];
    }
}
