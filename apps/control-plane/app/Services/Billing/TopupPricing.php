<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Services\Billing\Data\TopupQuote;
use Brick\Math\BigDecimal;
use Brick\Math\RoundingMode;

final class TopupPricing
{
    public function __construct(private readonly BillingConfig $config) {}

    public function quote(string $creditAmount): TopupQuote
    {
        $credit = Money::fromDecimal($creditAmount);

        if (! $credit->isPositive()) {
            throw new BillingException('billing_invalid_amount', 422);
        }

        $creditMinor = $credit->toMinorUnits($this->config->minorUnitScale());
        $fee = $this->fee($credit, $this->config->feeBasisPoints());
        $feeMinor = $fee->toMinorUnits($this->config->minorUnitScale());
        $subtotal = $credit->add($fee);

        return new TopupQuote(
            $credit->toDecimalString(),
            $fee->toDecimalString(),
            $subtotal->toDecimalString(),
            BillingConfig::CURRENCY,
            $this->config->feePolicyVersion(),
            'stripe_tax_pending',
            $creditMinor,
            $feeMinor,
            $creditMinor + $feeMinor,
        );
    }

    public function fee(Money $credit, int $basisPoints): Money
    {
        if ($basisPoints < 0 || $basisPoints > 10000) {
            throw new BillingException('billing_invalid_amount', 422);
        }

        try {
            return Money::fromDecimal((string) BigDecimal::of($credit->toDecimalString())
                ->multipliedBy($basisPoints)
                ->dividedBy(10000, $this->config->minorUnitScale(), RoundingMode::HalfUp));
        } catch (BillingException) {
            throw new BillingException('billing_invalid_amount', 422);
        }
    }
}
