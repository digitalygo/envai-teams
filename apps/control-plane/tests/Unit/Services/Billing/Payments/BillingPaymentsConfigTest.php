<?php

declare(strict_types=1);

use App\Services\Billing\BillingException;
use App\Services\Billing\Payments\BillingPaymentsConfig;

it('ships inert versioned defaults and reports payments unconfigured', function (): void {
    expect(config('billing_payments.enabled'))->toBeFalse()
        ->and(config('billing_payments.stripe.api_base'))->toBe('https://api.stripe.com')
        ->and(config('billing_payments.stripe.api_version'))->toBe('2026-09-30.endive')
        ->and(config('billing_payments.stripe.tax_code'))->toBeNull()
        ->and(config('billing_payments.checkout.success_url'))->toBeNull()
        ->and(config('billing_payments.setup.success_url'))->toBeNull()
        ->and(config('billing_payments.queue'))->toBe('default')
        ->and(config('billing_payments.auto_recharge.submission_lease_seconds'))->toBe(300);

    config()->set('billing.enabled', true);

    expect(app(BillingPaymentsConfig::class)->enabled())->toBeFalse()
        ->and(app(BillingPaymentsConfig::class)->paymentsConfigured())->toBeFalse();

    config()->set('billing_payments.enabled', true);

    expect(app(BillingPaymentsConfig::class)->enabled())->toBeTrue()
        ->and(app(BillingPaymentsConfig::class)->paymentsConfigured())->toBeFalse();
});

it('is off by default and requires both deployment gates', function (): void {
    config()->set('billing.enabled', false);
    config()->set('billing_payments.enabled', true);
    $payments = app(BillingPaymentsConfig::class);

    expect($payments->enabled())->toBeFalse();

    try {
        $payments->assertEnabled();
        $this->fail('Expected billing_disabled');
    } catch (BillingException $exception) {
        expect($exception->errorCode)->toBe('billing_disabled')
            ->and($exception->status)->toBe(402);
    }

    config()->set('billing.enabled', true);
    config()->set('billing_payments.enabled', false);

    expect($payments->enabled())->toBeFalse();
});

it('requires a server tax code for payments but not for setup', function (): void {
    config()->set('billing.enabled', true);
    config()->set('billing_payments.enabled', true);
    config()->set('billing.stripe.secret', 'sk_test');
    config()->set('billing.stripe.webhook_secret', 'whsec_test');
    config()->set('billing_payments.stripe.tax_code', null);
    config()->set('billing_payments.setup.success_url', 'https://console.test/companies/{company}/billing?setup={CHECKOUT_SESSION_ID}');
    config()->set('billing_payments.setup.cancel_url', 'https://console.test/companies/{company}/billing');
    $payments = app(BillingPaymentsConfig::class);

    try {
        $payments->assertPaymentConfigured();
        $this->fail('Expected billing_tax_code_not_configured');
    } catch (BillingException $exception) {
        expect($exception->errorCode)->toBe('billing_tax_code_not_configured');
    }

    $payments->assertSetupConfigured();

    config()->set('billing_payments.stripe.tax_code', 'txcd_test');
    expect($payments->taxCode())->toBe('txcd_test');
});

it('builds configured return urls without replacing the stripe session placeholder', function (): void {
    config()->set('billing_payments.checkout.success_url', 'https://console.test/companies/{company}/billing?topup={CHECKOUT_SESSION_ID}');
    config()->set('billing_payments.setup.success_url', 'https://console.test/companies/{company}/billing?setup={CHECKOUT_SESSION_ID}');
    $payments = app(BillingPaymentsConfig::class);

    expect($payments->checkoutSuccessUrl('cmp_01'))->toBe('https://console.test/companies/cmp_01/billing?topup={CHECKOUT_SESSION_ID}')
        ->and($payments->setupSuccessUrl('cmp_01'))->toBe('https://console.test/companies/cmp_01/billing?setup={CHECKOUT_SESSION_ID}')
        ->and($payments->queue())->toBe((string) config('billing_payments.queue', 'default'));
});

it('derives end-to-end payment readiness from tax and return urls without network access', function (): void {
    config()->set('billing.enabled', true);
    config()->set('billing_payments.enabled', true);
    config()->set('billing.stripe.secret', 'sk_test');
    config()->set('billing.stripe.webhook_secret', 'whsec_test');
    config()->set('billing_payments.stripe.tax_code', 'txcd_test');
    config()->set('billing_payments.checkout.success_url', 'https://console.test/companies/{company}/billing');
    config()->set('billing_payments.checkout.cancel_url', 'https://console.test/companies/{company}/billing');
    config()->set('billing_payments.setup.success_url', 'https://console.test/companies/{company}/billing');
    config()->set('billing_payments.setup.cancel_url', 'https://console.test/companies/{company}/billing');
    $payments = app(BillingPaymentsConfig::class);

    expect($payments->paymentsConfigured())->toBeTrue();

    config()->set('billing_payments.stripe.tax_code', null);
    expect($payments->paymentsConfigured())->toBeFalse();

    config()->set('billing_payments.stripe.tax_code', 'txcd_test');
    config()->set('billing_payments.checkout.cancel_url', '');
    expect($payments->paymentsConfigured())->toBeFalse();

    config()->set('billing_payments.checkout.cancel_url', 'https://console.test/companies/{company}/billing');
    config()->set('billing_payments.enabled', false);
    expect($payments->paymentsConfigured())->toBeFalse();
});

it('omits three d secure unless the deployment explicitly requires any', function (): void {
    config()->set('billing_payments.auto_recharge.request_three_d_secure', null);
    expect(app(BillingPaymentsConfig::class)->autoRechargeThreeDSecure())->toBeNull();

    config()->set('billing_payments.auto_recharge.request_three_d_secure', 'automatic');
    expect(app(BillingPaymentsConfig::class)->autoRechargeThreeDSecure())->toBeNull();

    config()->set('billing_payments.auto_recharge.request_three_d_secure', 'any');
    expect(app(BillingPaymentsConfig::class)->autoRechargeThreeDSecure())->toBe('any');
});

it('does not require tax or checkout urls for payment method setup', function (): void {
    config()->set('billing.enabled', true);
    config()->set('billing_payments.enabled', true);
    config()->set('billing.stripe.secret', 'sk_test');
    config()->set('billing.stripe.webhook_secret', 'whsec_test');
    config()->set('billing_payments.stripe.tax_code', null);
    config()->set('billing_payments.checkout.success_url', '');
    config()->set('billing_payments.checkout.cancel_url', '');
    config()->set('billing_payments.setup.success_url', 'https://console.test/companies/{company}/billing?setup={CHECKOUT_SESSION_ID}');
    config()->set('billing_payments.setup.cancel_url', 'https://console.test/companies/{company}/billing');
    $payments = app(BillingPaymentsConfig::class);

    $payments->assertSetupConfigured();
    expect($payments->paymentsConfigured())->toBeFalse();
});
