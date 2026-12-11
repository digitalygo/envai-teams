<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Services\Billing\BillingException;

final readonly class VerifiedTopup
{
    public function __construct(
        public string $companyId,
        public string $currency,
        public string $creditAmount,
        public string $feeAmount,
        public string $subtotalAmount,
        public ?string $taxAmount,
        public ?string $totalAmount,
        public int $creditMinor,
        public int $feeMinor,
        public int $subtotalMinor,
        public ?int $taxMinor,
        public ?int $totalMinor,
        public int $feeBps,
        public string $feePolicyVersion,
        public ?string $taxPolicyVersion,
        public string $taxStatus,
        public ?string $stripeCheckoutSessionId,
        public ?string $stripePaymentIntentId,
        public ?string $stripeCustomerId,
        public ?bool $stripeLivemode,
        public string $idempotencyKey,
        public ?string $createdByUserId,
        public ?string $autoRechargeSettingId,
        public string $fundingSource = 'manual',
        public ?string $consentVersion = null,
    ) {
        if (trim($companyId) === '' || trim($idempotencyKey) === '') {
            throw new BillingException('billing_topup_invalid', 422);
        }

        if (($stripeCheckoutSessionId === null || trim($stripeCheckoutSessionId) === '')
            && ($stripePaymentIntentId === null || trim($stripePaymentIntentId) === '')) {
            throw new BillingException('billing_topup_invalid', 422);
        }

        if (! in_array($fundingSource, ['manual', 'automatic'], true)) {
            throw new BillingException('billing_topup_invalid', 422);
        }
    }
}
