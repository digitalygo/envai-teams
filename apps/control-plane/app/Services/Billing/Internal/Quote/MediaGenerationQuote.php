<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal\Quote;

final readonly class MediaGenerationQuote
{
    public function __construct(
        public string $maximumAmount,
        public string $currency,
        public array $attemptAmounts,
    ) {}
}
