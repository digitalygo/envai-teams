<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Models\BillingTopup;
use App\Models\BillingWallet;
use App\Models\Company;
use App\Services\Billing\Data\VerifiedTopup;
use Closure;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Illuminate\Testing\TestResponse;
use InvalidArgumentException;
use Stripe\WebhookSignature;

trait StripePaymentsFixtures
{
    protected function enablePayments(): void
    {
        config()->set('billing.enabled', true);
        config()->set('billing_payments.enabled', true);
        config()->set('billing.stripe.secret', 'sk_test_billing');
        config()->set('billing.stripe.webhook_secret', 'whsec_billing');
        config()->set('billing.stripe.livemode', false);
        config()->set('billing_payments.stripe.tax_code', 'txcd_test_credit');
        config()->set('billing_payments.checkout.success_url', 'https://console.test/companies/{company}/billing?topup={CHECKOUT_SESSION_ID}');
        config()->set('billing_payments.checkout.cancel_url', 'https://console.test/companies/{company}/billing');
        config()->set('billing_payments.setup.success_url', 'https://console.test/companies/{company}/billing?setup={CHECKOUT_SESSION_ID}');
        config()->set('billing_payments.setup.cancel_url', 'https://console.test/companies/{company}/billing');
    }

    protected function customerId(Company $company): string
    {
        return 'cus_test_'.substr((string) $company->getKey(), -10);
    }

    protected function walletWithCustomer(Company $company, bool $withPaymentMethod = false): BillingWallet
    {
        return BillingWallet::query()->create([
            'id' => 'bwal_'.(string) Str::ulid(),
            'company_id' => (string) $company->getKey(),
            'currency' => 'EUR',
            'balance_amount' => '0.000000000000',
            'reserved_amount' => '0.000000000000',
            'revision' => 1,
            'stripe_customer_id' => $this->customerId($company),
            'stripe_payment_method_id' => $withPaymentMethod ? 'pm_test_'.substr((string) $company->getKey(), -10) : null,
            'payment_method_configured_at' => $withPaymentMethod ? now() : null,
        ]);
    }

    protected function pendingTopup(Company $company, array $overrides = []): BillingTopup
    {
        $id = 'btop_'.(string) Str::ulid();

        return BillingTopup::query()->create(array_replace([
            'id' => $id,
            'company_id' => (string) $company->getKey(),
            'created_by_user_id' => null,
            'auto_recharge_setting_id' => null,
            'currency' => 'EUR',
            'credit_amount' => '100.000000000000',
            'fee_amount' => '5.500000000000',
            'subtotal_amount' => '105.500000000000',
            'tax_amount' => null,
            'total_amount' => null,
            'credit_minor' => 10000,
            'fee_minor' => 550,
            'subtotal_minor' => 10550,
            'tax_minor' => null,
            'total_minor' => null,
            'fee_bps' => 550,
            'fee_policy_version' => (string) config('billing.topup.fee_policy_version'),
            'tax_policy_version' => (string) config('billing_payments.version'),
            'tax_status' => 'stripe_tax_pending',
            'status' => BillingTopup::STATUS_PENDING,
            'funding_source' => 'manual',
            'stripe_checkout_session_id' => null,
            'stripe_payment_intent_id' => null,
            'stripe_customer_id' => $this->customerId($company),
            'stripe_livemode' => false,
            'consent_version' => null,
            'idempotency_key' => 'manual_topup:'.$id,
        ], $overrides));
    }

    protected function verifiedFromLocal(BillingTopup $topup): VerifiedTopup
    {
        return new VerifiedTopup(
            (string) $topup->company_id,
            (string) $topup->currency,
            (string) $topup->credit_amount,
            (string) $topup->fee_amount,
            (string) $topup->subtotal_amount,
            $topup->tax_amount === null ? null : (string) $topup->tax_amount,
            $topup->total_amount === null ? null : (string) $topup->total_amount,
            (int) $topup->credit_minor,
            (int) $topup->fee_minor,
            (int) $topup->subtotal_minor,
            $topup->tax_minor === null ? null : (int) $topup->tax_minor,
            $topup->total_minor === null ? null : (int) $topup->total_minor,
            (int) $topup->fee_bps,
            (string) $topup->fee_policy_version,
            $topup->tax_policy_version,
            (string) $topup->tax_status,
            $topup->stripe_checkout_session_id,
            $topup->stripe_payment_intent_id,
            $topup->stripe_customer_id,
            $topup->stripe_livemode,
            (string) $topup->idempotency_key,
            $topup->created_by_user_id,
            $topup->auto_recharge_setting_id,
            (string) $topup->funding_source,
            $topup->consent_version,
        );
    }

    protected function checkoutSession(Company $company, BillingTopup $topup, array $overrides = []): array
    {
        $id = 'cs_test_'.(string) Str::ulid();
        $intentId = 'pi_test_'.(string) Str::ulid();
        $taxMinor = (int) ($topup->total_minor ?? 0) - (int) $topup->subtotal_minor;

        return array_replace_recursive([
            'id' => $id,
            'object' => 'checkout.session',
            'mode' => 'payment',
            'status' => 'complete',
            'payment_status' => 'paid',
            'customer' => $topup->stripe_customer_id ?? $this->customerId($company),
            'payment_intent' => $intentId,
            'setup_intent' => null,
            'amount_subtotal' => (int) $topup->subtotal_minor,
            'amount_total' => (int) $topup->subtotal_minor + max(0, $taxMinor),
            'total_details' => ['amount_tax' => max(0, $taxMinor)],
            'currency' => 'eur',
            'livemode' => false,
            'metadata' => [
                'company_id' => (string) $company->getKey(),
                'topup_id' => (string) $topup->getKey(),
            ],
            'url' => 'https://checkout.stripe.test/'.$id,
            'client_reference_id' => (string) $topup->getKey(),
        ], $overrides);
    }

    protected function paymentIntent(Company $company, BillingTopup $topup, array $overrides = []): array
    {
        $id = (string) ($topup->stripe_payment_intent_id ?? 'pi_test_'.(string) Str::ulid());
        $taxMinor = (int) ($topup->tax_minor ?? 0);
        $totalMinor = (int) ($topup->total_minor ?? $topup->subtotal_minor);

        return array_replace_recursive([
            'id' => $id,
            'object' => 'payment_intent',
            'status' => 'succeeded',
            'amount' => $totalMinor,
            'amount_received' => $totalMinor,
            'total_details' => ['amount_tax' => $taxMinor],
            'currency' => 'eur',
            'customer' => $topup->stripe_customer_id ?? $this->customerId($company),
            'payment_method' => 'pm_test_'.substr((string) $company->getKey(), -10),
            'latest_charge' => 'ch_test_'.(string) Str::ulid(),
            'livemode' => false,
            'metadata' => [
                'company_id' => (string) $company->getKey(),
                'topup_id' => (string) $topup->getKey(),
            ],
        ], $overrides);
    }

    protected function setupCheckoutSession(Company $company, array $overrides = []): array
    {
        $id = 'cs_test_setup_'.(string) Str::ulid();
        $setupId = $overrides['metadata']['setup_id'] ?? 'bset_'.(string) Str::ulid();

        return array_replace_recursive([
            'id' => $id,
            'object' => 'checkout.session',
            'mode' => 'setup',
            'status' => 'complete',
            'payment_status' => 'no_payment_required',
            'customer' => $this->customerId($company),
            'payment_intent' => null,
            'setup_intent' => 'seti_test_'.(string) Str::ulid(),
            'amount_subtotal' => 0,
            'amount_total' => 0,
            'total_details' => ['amount_tax' => 0],
            'currency' => 'eur',
            'livemode' => false,
            'metadata' => [
                'company_id' => (string) $company->getKey(),
                'setup_id' => $setupId,
            ],
            'url' => 'https://checkout.stripe.test/'.$id,
        ], $overrides);
    }

    protected function setupIntent(array $overrides = []): array
    {
        return array_replace_recursive([
            'id' => 'seti_test_'.(string) Str::ulid(),
            'object' => 'setup_intent',
            'status' => 'succeeded',
            'customer' => 'cus_test',
            'payment_method' => 'pm_test_saved',
            'livemode' => false,
            'metadata' => [],
        ], $overrides);
    }

    protected function taxCalculation(BillingTopup $topup, int $taxMinor = 0): array
    {
        return [
            'id' => 'taxcalc_test_'.(string) Str::ulid(),
            'object' => 'tax.calculation',
            'amount_total' => (int) $topup->subtotal_minor + $taxMinor,
            'tax_amount_exclusive' => $taxMinor,
            'currency' => 'eur',
            'taxability_reason' => 'standard_rated',
        ];
    }

    protected function signedWebhook(string $type, array $object, ?string $eventId = null, bool $livemode = false): array
    {
        $payload = json_encode([
            'id' => $eventId ?? 'evt_test_'.(string) Str::ulid(),
            'object' => 'event',
            'type' => $type,
            'livemode' => $livemode,
            'data' => ['object' => $object],
        ], JSON_THROW_ON_ERROR);

        return [
            $payload,
            WebhookSignature::generateSignatureHeader($payload, (string) config('billing.stripe.webhook_secret')),
        ];
    }

    protected function fakeStripeObjectFetches(): Closure
    {
        $responses = [];

        Http::fake(function ($request) use (&$responses) {
            $path = (string) parse_url($request->url(), PHP_URL_PATH);
            $response = $responses[$path] ?? null;

            return $response === null
                ? Http::response(['error' => ['code' => 'unexpected_request']], 500)
                : Http::response($response, 200);
        });

        return function (array $object) use (&$responses): void {
            $prefix = match ($object['object'] ?? null) {
                'checkout.session' => '/v1/checkout/sessions/',
                'payment_intent' => '/v1/payment_intents/',
                'setup_intent' => '/v1/setup_intents/',
                'charge' => '/v1/charges/',
                'dispute' => '/v1/disputes/',
                'refund' => '/v1/refunds/',
                default => throw new InvalidArgumentException('Unsupported Stripe object fixture.'),
            };

            $responses[$prefix.(string) ($object['id'] ?? '')] = $object;
        };
    }

    protected function postStripeWebhook(string $payload, ?string $signature = null): TestResponse
    {
        $server = [
            'CONTENT_TYPE' => 'application/json',
            'HTTP_ACCEPT' => 'application/json',
        ];

        if ($signature !== null) {
            $server['HTTP_STRIPE_SIGNATURE'] = $signature;
        }

        return $this->call(
            'POST',
            '/api/v1/billing/webhooks/stripe',
            [],
            [],
            [],
            $server,
            $payload,
        );
    }
}
