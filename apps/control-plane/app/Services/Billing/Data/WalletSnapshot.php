<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

final readonly class WalletSnapshot
{
    public function __construct(
        public string $companyId,
        public string $currency,
        public string $balance,
        public string $reserved,
        public string $available,
        public int $revision,
        public bool $enabled,
        public bool $paymentsConfigured,
        public bool $paymentMethodConfigured,
        public AutoRechargeSnapshot $autoRecharge,
        public string $financialState = 'normal',
        public ?string $financialReviewReason = null,
    ) {}

    public function toArray(): array
    {
        return [
            'company_id' => $this->companyId,
            'currency' => $this->currency,
            'balance' => $this->balance,
            'reserved' => $this->reserved,
            'available' => $this->available,
            'revision' => $this->revision,
            'enabled' => $this->enabled,
            'payments_configured' => $this->paymentsConfigured,
            'payment_method_configured' => $this->paymentMethodConfigured,
            'auto_recharge' => $this->autoRecharge->toArray(),
            'financial_state' => $this->financialState,
            'financial_review_reason' => $this->financialReviewReason,
        ];
    }
}
