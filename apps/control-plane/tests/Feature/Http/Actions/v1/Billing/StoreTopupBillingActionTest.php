<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\BillingTopup;
use App\Models\BillingTransaction;
use App\Models\CompanyMembership;
use App\Models\User;
use Illuminate\Support\Facades\Http;
use Tests\Support\BillingFixtures;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class, InteractsWithHumanSession::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('persists a pending top-up before stripe and creates an idempotent checkout', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $this->walletWithCustomer($company);
    $persistedBeforeStripe = false;

    Http::fake(function ($request) use ($company, &$persistedBeforeStripe) {
        if (str_contains($request->url(), '/v1/checkout/sessions')) {
            parse_str($request->body(), $form);
            $legacyFilter = array_key_exists('payment_method_types', $form);
            $nameUpdate = ($form['customer_update']['name'] ?? null) === 'auto';

            if ($legacyFilter || ! $nameUpdate) {
                return Http::response(['error' => ['type' => 'invalid_request_error', 'message' => 'parameter_validation']], 400);
            }

            $topupId = (string) ($form['metadata']['topup_id'] ?? '');
            $topup = BillingTopup::query()->whereKey($topupId)->firstOrFail();
            $persistedBeforeStripe = $topup !== null
                && $topup->stripe_checkout_session_id === null
                && $topup->stripe_payment_intent_id === null
                && $topup->status === BillingTopup::STATUS_PENDING;

            return Http::response($this->checkoutSession($company, $topup), 200);
        }

        return Http::response([], 500);
    });

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-ups', [
            'credit_amount' => '100.00',
            'quote_version' => (string) config('billing.topup.fee_policy_version'),
        ])
        ->assertOk()
        ->assertJsonPath('data.credit_amount', '100.000000000000')
        ->assertJsonPath('data.amount_before_tax', '105.500000000000')
        ->assertJsonPath('data.tax_status', 'stripe_tax_pending')
        ->assertJsonMissingPath('data.fee_amount');

    expect($persistedBeforeStripe)->toBeTrue();

    $topup = BillingTopup::query()->sole();

    expect($topup->status)->toBe(BillingTopup::STATUS_PENDING)
        ->and($topup->credited_at)->toBeNull()
        ->and($topup->stripe_payment_intent_id)->toBeNull()
        ->and($topup->stripe_checkout_session_id)->toStartWith('cs_test_')
        ->and($topup->fee_bps)->toBe(550)
        ->and($topup->tax_policy_version)->toBe((string) config('billing_payments.version'))
        ->and(BillingTransaction::query()->count())->toBe(0);

    Http::assertSent(function ($request) use ($topup): bool {
        parse_str($request->body(), $form);

        return str_contains($request->url(), '/v1/checkout/sessions')
            && $request->method() === 'POST'
            && $request->hasHeader('Content-Type', 'application/x-www-form-urlencoded')
            && $request->hasHeader('Stripe-Version', (string) config('billing_payments.stripe.api_version'))
            && $request->hasHeader('Idempotency-Key', 'billing_checkout:'.$topup->getKey())
            && ($form['mode'] ?? null) === 'payment'
            && ($form['allowed_payment_method_types'] ?? null) === ['card']
            && ! array_key_exists('payment_method_types', $form)
            && ($form['customer_update'] ?? null) === ['name' => 'auto', 'address' => 'auto']
            && ($form['automatic_tax']['enabled'] ?? null) === 'true'
            && ($form['tax_id_collection']['enabled'] ?? null) === 'true'
            && ($form['line_items'][0]['price_data']['unit_amount'] ?? null) === '10550'
            && ($form['line_items'][0]['price_data']['product_data']['tax_code'] ?? null) === 'txcd_test_credit'
            && ($form['metadata']['topup_id'] ?? null) === (string) $topup->getKey();
    });

    Http::assertSentCount(1);
});

it('rejects a stale quote before any stripe call', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $this->walletWithCustomer($company);
    Http::fake();

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-ups', [
            'credit_amount' => '100.00',
            'quote_version' => 'stale-version',
        ])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_quote_stale');

    expect(BillingTopup::query()->count())->toBe(0);
    Http::assertNothingSent();
});

it('cancels the local attempt when stripe is unavailable', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $this->walletWithCustomer($company);
    Http::fake(['api.stripe.com/v1/checkout/sessions' => Http::response(['error' => ['code' => 'server_error']], 500)]);

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-ups', [
            'credit_amount' => '10.00',
            'quote_version' => (string) config('billing.topup.fee_policy_version'),
        ])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_stripe_unavailable');

    expect(BillingTopup::query()->sole()->status)->toBe(BillingTopup::STATUS_CANCELLED)
        ->and(BillingTopup::query()->sole()->credited_at)->toBeNull()
        ->and(BillingTransaction::query()->count())->toBe(0);
});

it('denies a company member, a disabled feature, and a bearer key', function (): void {
    $company = $this->billingCompany();
    $member = User::factory()->create();
    CompanyMembership::factory()->create([
        'company_id' => $company->getKey(),
        'user_id' => $member->getKey(),
        'role' => CompanyRole::User,
    ]);
    Http::fake();

    $this->actingAs($member)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-ups', [
            'credit_amount' => '10.00',
            'quote_version' => (string) config('billing.topup.fee_policy_version'),
        ])
        ->assertForbidden();

    config()->set('billing_payments.enabled', false);

    $this->actingAs($this->billingAdmin($company))
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-ups', [
            'credit_amount' => '10.00',
            'quote_version' => (string) config('billing.topup.fee_policy_version'),
        ])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_disabled');

    $this->withToken('envai_sk_invalid')
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-ups', [
            'credit_amount' => '10.00',
            'quote_version' => (string) config('billing.topup.fee_policy_version'),
        ])
        ->assertUnauthorized();
});

it('requires csrf on the human top-up endpoint', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $this->walletWithCustomer($company);
    $this->useDatabaseSessionsWithCsrf();
    Http::fake();

    $this->bootstrapHumanSession();
    $this->postWithHumanCsrf('/api/v1/auth/login', [
        'email' => $admin->email,
        'password' => 'password',
    ])->assertOk();

    $uri = '/api/v1/companies/'.$company->getKey().'/billing/top-ups';
    $payload = [
        'credit_amount' => '10.00',
        'quote_version' => (string) config('billing.topup.fee_policy_version'),
    ];

    $this->postWithHumanCsrfToken($uri, $payload, null)->assertStatus(419);
    expect(BillingTopup::query()->count())->toBe(0);
});
