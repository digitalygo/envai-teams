<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Responses;

final readonly class PriceData
{
    /**
     * @param  array<string, mixed>|null  $breakdown
     */
    public function __construct(
        public int $amountMicros,
        public string $currency,
        public string $source,
        public ?array $breakdown = null,
    ) {}

    public function toDecimalString(): string
    {
        return number_format($this->amountMicros / 1_000_000, 6, '.', '');
    }

    /**
     * @return array<string, mixed>
     */
    public function toArray(): array
    {
        return [
            'amount' => $this->toDecimalString(),
            'currency' => $this->currency,
            'source' => $this->source,
        ];
    }
}
