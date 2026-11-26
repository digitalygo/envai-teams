<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Models\BillingTopup;
use App\Services\Billing\Money;

final readonly class TopupSnapshot
{
    public function __construct(
        public string $id,
        public string $companyId,
        public string $currency,
        public string $creditAmount,
        public string $feeAmount,
        public string $subtotalAmount,
        public ?string $taxAmount,
        public ?string $totalAmount,
        public string $status,
        public string $fundingSource,
        public bool $credited,
        public bool $reversed,
        public ?string $creditedAt,
        public ?string $reversedAt,
        public ?string $stripeCheckoutSessionId,
        public ?string $stripePaymentIntentId,
        public ?bool $stripeLivemode,
        public ?string $taxStatus,
    ) {}

    public static function fromModel(BillingTopup $topup): self
    {
        return new self(
            (string) $topup->getKey(),
            (string) $topup->company_id,
            (string) $topup->currency,
            Money::fromDecimal((string) $topup->credit_amount)->toDecimalString(),
            Money::fromDecimal((string) $topup->fee_amount)->toDecimalString(),
            Money::fromDecimal((string) $topup->subtotal_amount)->toDecimalString(),
            $topup->tax_amount === null ? null : Money::fromDecimal((string) $topup->tax_amount)->toDecimalString(),
            $topup->total_amount === null ? null : Money::fromDecimal((string) $topup->total_amount)->toDecimalString(),
            (string) $topup->status,
            (string) $topup->funding_source,
            $topup->credited_at !== null,
            $topup->reversed_at !== null,
            $topup->credited_at?->toIso8601String(),
            $topup->reversed_at?->toIso8601String(),
            $topup->stripe_checkout_session_id,
            $topup->stripe_payment_intent_id,
            $topup->stripe_livemode,
            $topup->tax_status,
        );
    }

    public function toArray(): array
    {
        return [
            'id' => $this->id,
            'credit_amount' => $this->creditAmount,
            'amount_before_tax' => $this->subtotalAmount,
            'tax_amount' => $this->taxAmount,
            'total_amount' => $this->totalAmount,
            'currency' => $this->currency,
            'status' => $this->status,
            'credited' => $this->credited,
            'reversed' => $this->reversed,
            'credited_at' => $this->creditedAt,
            'reversed_at' => $this->reversedAt,
        ];
    }
}
