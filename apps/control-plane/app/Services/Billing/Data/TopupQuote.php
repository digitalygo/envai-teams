<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

final readonly class TopupQuote
{
    public function __construct(
        public string $creditAmount,
        public string $feeAmount,
        public string $amountBeforeTax,
        public string $currency,
        public string $quoteVersion,
        public string $taxStatus,
        public int $creditMinor,
        public int $feeMinor,
        public int $amountBeforeTaxMinor,
    ) {}

    public function toArray(): array
    {
        return [
            'credit_amount' => $this->creditAmount,
            'amount_before_tax' => $this->amountBeforeTax,
            'currency' => $this->currency,
            'quote_version' => $this->quoteVersion,
            'tax_status' => $this->taxStatus,
        ];
    }
}
