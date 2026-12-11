<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments\Data;

use App\Services\Billing\Payments\StripePayload;

final readonly class TaxCalculationData
{
    public function __construct(
        public string $id,
        public int $amountTotal,
        public int $taxAmount,
        public string $currency,
        public ?string $taxabilityReason,
    ) {}

    public static function fromArray(array $calculation): self
    {
        $taxAmount = StripePayload::int($calculation, 'tax_amount_exclusive');

        if ($taxAmount === null) {
            $taxAmount = 0;

            foreach (StripePayload::array($calculation, 'tax_breakdown') as $breakdown) {
                if (is_array($breakdown)) {
                    $taxAmount += StripePayload::int($breakdown, 'amount') ?? 0;
                }
            }
        }

        return new self(
            (string) ($calculation['id'] ?? ''),
            StripePayload::int($calculation, 'amount_total') ?? 0,
            $taxAmount,
            strtoupper((string) ($calculation['currency'] ?? '')),
            StripePayload::string($calculation, 'taxability_reason'),
        );
    }
}
