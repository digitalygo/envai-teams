<?php

declare(strict_types=1);

namespace App\Services\Billing;

final class BillingConfig
{
    public const string CURRENCY = 'EUR';

    public function enabled(): bool
    {
        return config('billing.enabled', false) === true;
    }

    public function assertEnabled(): void
    {
        if (! $this->enabled()) {
            throw new BillingException('billing_disabled', 402);
        }
    }

    public function feeBasisPoints(): int
    {
        return (int) config('billing.topup.fee_basis_points', 550);
    }

    public function feePolicyVersion(): string
    {
        return (string) config('billing.topup.fee_policy_version', '2026-10-30');
    }

    public function minorUnitScale(): int
    {
        return (int) config('billing.topup.minor_unit_scale', 2);
    }

    public function minimumAutoRechargeAmount(): Money
    {
        return Money::fromDecimal((string) config('billing.auto_recharge.minimum_amount', '10'));
    }

    public function minimumAutoRechargeThreshold(): Money
    {
        return Money::fromDecimal((string) config('billing.auto_recharge.minimum_threshold', '5'));
    }

    public function defaultAutoRechargeAmount(): Money
    {
        return Money::fromDecimal((string) config('billing.auto_recharge.default_amount', '10'));
    }

    public function defaultAutoRechargeThreshold(): Money
    {
        return Money::fromDecimal((string) config('billing.auto_recharge.default_threshold', '5'));
    }

    public function stripeLivemode(): bool
    {
        return config('billing.stripe.livemode', false) === true;
    }

    public function paymentsConfigured(): bool
    {
        return $this->enabled()
            && config('billing_payments.enabled', false) === true
            && $this->stripeCredentialsConfigured()
            && $this->nonEmpty(config('billing_payments.stripe.tax_code'))
            && $this->nonEmpty(config('billing_payments.checkout.success_url'))
            && $this->nonEmpty(config('billing_payments.checkout.cancel_url'));
    }

    public function stripeCredentialsConfigured(): bool
    {
        return $this->nonEmpty(config('billing.stripe.secret'))
            && $this->nonEmpty(config('billing.stripe.webhook_secret'));
    }

    public function internalChannelConfigured(): bool
    {
        return $this->nonEmpty(config('billing.internal_channel.secret'));
    }

    public function assertCurrency(string $currency): void
    {
        if (strtoupper($currency) !== self::CURRENCY) {
            throw new BillingException('billing_invalid_currency', 422);
        }
    }

    public function supportsProviderCostCurrency(string $currency): bool
    {
        return in_array(strtoupper($currency), [self::CURRENCY, 'USD'], true);
    }

    private function nonEmpty(mixed $value): bool
    {
        return is_string($value) && trim($value) !== '';
    }
}
