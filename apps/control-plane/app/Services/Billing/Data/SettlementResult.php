<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Services\Billing\Money;

final readonly class SettlementResult
{
    public function __construct(
        public ReservationSnapshot $reservation,
        public string $chargedAmount,
        public string $releasedAmount,
        public bool $unknown,
        public ?string $sourceAmount,
        public ?string $sourceCurrency,
        public ?string $reason,
    ) {}

    public static function make(
        ReservationSnapshot $reservation,
        Money $charged,
        Money $released,
        bool $unknown,
        ?string $sourceAmount,
        ?string $sourceCurrency,
        ?string $reason,
    ): self {
        return new self(
            $reservation,
            $charged->toDecimalString(),
            $released->toDecimalString(),
            $unknown,
            $sourceAmount,
            $sourceCurrency,
            $reason,
        );
    }

    public function toArray(): array
    {
        return [
            'reservation' => $this->reservation->toArray(),
            'charged_amount' => $this->chargedAmount,
            'released_amount' => $this->releasedAmount,
            'unknown' => $this->unknown,
            'source_amount' => $this->sourceAmount,
            'source_currency' => $this->sourceCurrency,
            'reason' => $this->reason,
        ];
    }
}
