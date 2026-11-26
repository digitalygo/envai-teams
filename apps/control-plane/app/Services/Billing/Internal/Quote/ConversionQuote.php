<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal\Quote;

final readonly class ConversionQuote
{
    public function __construct(
        public string $maximumAmount,
        public string $currency,
        public string $tariffId,
        public string $tariffVersion,
        public string $unit,
        public string $maxUnits,
        public array $maxPrice,
    ) {}
}
