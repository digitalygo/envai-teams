<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;

final class BillingPaymentsConfig
{
    public function __construct(private readonly BillingConfig $billing) {}

    public function enabled(): bool
    {
        return $this->billing->enabled() && config('billing_payments.enabled', false) === true;
    }

    public function assertEnabled(): void
    {
        if (! $this->enabled()) {
            throw new BillingException('billing_disabled', 402);
        }
    }

    public function version(): string
    {
        return (string) config('billing_payments.version', '2026-10-30.1');
    }

    public function assertPaymentConfigured(): void
    {
        $this->assertEnabled();

        if (! $this->billing->stripeCredentialsConfigured()) {
            throw new BillingException('billing_payments_not_configured', 503);
        }

        $this->taxCode();
        $this->checkoutSuccessUrl('companies');
        $this->checkoutCancelUrl('companies');
    }

    public function assertSetupConfigured(): void
    {
        $this->assertEnabled();

        if (! $this->billing->stripeCredentialsConfigured()) {
            throw new BillingException('billing_payments_not_configured', 503);
        }

        $this->setupSuccessUrl('companies');
        $this->setupCancelUrl('companies');
    }

    public function assertWebhookConfigured(): void
    {
        $secret = config('billing.stripe.webhook_secret');

        if (! is_string($secret) || trim($secret) === '') {
            throw new BillingException('billing_webhook_not_configured', 503);
        }
    }

    public function paymentsConfigured(): bool
    {
        return $this->billing->paymentsConfigured();
    }

    public function taxCode(): string
    {
        $code = config('billing_payments.stripe.tax_code');

        if (! is_string($code) || trim($code) === '') {
            throw new BillingException('billing_tax_code_not_configured', 503);
        }

        return trim($code);
    }

    public function apiBase(): string
    {
        return rtrim((string) config('billing_payments.stripe.api_base', 'https://api.stripe.com'), '/');
    }

    public function apiVersion(): string
    {
        return (string) config('billing_payments.stripe.api_version', '2026-09-30.endive');
    }

    public function timeoutSeconds(): int
    {
        return max(1, (int) config('billing_payments.stripe.timeout_seconds', 15));
    }

    public function connectTimeoutSeconds(): int
    {
        return max(1, (int) config('billing_payments.stripe.connect_timeout_seconds', 5));
    }

    public function webhookToleranceSeconds(): int
    {
        return max(1, (int) config('billing_payments.stripe.webhook_tolerance_seconds', 300));
    }

    public function webhookBodyLimitBytes(): int
    {
        return max(1, (int) config('billing_payments.stripe.webhook_body_limit_bytes', 1048576));
    }

    public function checkoutSuccessUrl(string $companyId): string
    {
        return $this->url('billing_payments.checkout.success_url', $companyId);
    }

    public function checkoutCancelUrl(string $companyId): string
    {
        return $this->url('billing_payments.checkout.cancel_url', $companyId);
    }

    public function setupSuccessUrl(string $companyId): string
    {
        return $this->url('billing_payments.setup.success_url', $companyId);
    }

    public function setupCancelUrl(string $companyId): string
    {
        return $this->url('billing_payments.setup.cancel_url', $companyId);
    }

    public function checkoutPaymentMethodTypes(): array
    {
        return $this->stringList('billing_payments.checkout.payment_method_types', ['card']);
    }

    public function autoRechargePaymentMethodTypes(): array
    {
        return $this->stringList('billing_payments.auto_recharge.payment_method_types', ['card']);
    }

    public function autoRechargeScanLimit(): int
    {
        return max(1, (int) config('billing_payments.auto_recharge.scan_limit', 50));
    }

    public function autoRechargeThreeDSecure(): ?string
    {
        $value = trim((string) config('billing_payments.auto_recharge.request_three_d_secure', ''));

        return $value === 'any' ? 'any' : null;
    }

    public function autoRechargeSubmissionLeaseSeconds(): int
    {
        return max(1, (int) config('billing_payments.auto_recharge.submission_lease_seconds', 300));
    }

    public function autoRechargeTaxBehavior(): string
    {
        return (string) config('billing_payments.auto_recharge.tax_behavior', 'exclusive');
    }

    public function queue(): string
    {
        return (string) config('billing_payments.queue', 'default');
    }

    private function url(string $key, string $companyId): string
    {
        $url = (string) config($key, '');

        if ($url === '') {
            throw new BillingException('billing_url_not_configured', 503);
        }

        return str_replace('{company}', rawurlencode($companyId), $url);
    }

    private function stringList(string $key, array $default): array
    {
        $value = config($key, $default);

        if (! is_array($value)) {
            return $default;
        }

        $strings = array_values(array_filter($value, fn (mixed $item): bool => is_string($item) && $item !== ''));

        return $strings === [] ? $default : $strings;
    }
}
