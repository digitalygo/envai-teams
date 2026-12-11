<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments\Data;

use App\Services\Billing\Data\TopupQuote;

final readonly class TopupCheckoutResult
{
    public function __construct(
        public string $topupId,
        public string $checkoutUrl,
        public TopupQuote $quote,
        public string $taxStatus,
    ) {}

    public function toArray(): array
    {
        return [
            'topup_id' => $this->topupId,
            'checkout_url' => $this->checkoutUrl,
            'credit_amount' => $this->quote->creditAmount,
            'amount_before_tax' => $this->quote->amountBeforeTax,
            'currency' => $this->quote->currency,
            'quote_version' => $this->quote->quoteVersion,
            'tax_status' => $this->taxStatus,
        ];
    }
}
