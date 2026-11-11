<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\BillingTopup;
use App\Models\BillingTransaction;
use App\Models\BillingWebhookReceipt;
use App\Models\CompanyMembership;
use App\Models\User;
use Illuminate\Support\Facades\Http;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('creates a setup checkout with a local setup reference and consent', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $this->walletWithCustomer($company);
    $session = $this->setupCheckoutSession($company);
    Http::fake(function ($request) use ($session) {
        parse_str($request->body(), $form);
        $legacyFilter = array_key_exists('payment_method_types', $form);
        $nameUpdate = ($form['customer_update']['name'] ?? null) === 'auto';

        if ($legacyFilter || ! $nameUpdate) {
            return Http::response(['error' => ['type' => 'invalid_request_error', 'message' => 'parameter_validation']], 400);
        }

        return Http::response($session, 200);
    });

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/payment-methods/setup', [
            'consent_version' => 'auto-recharge-consent-2026-10',
        ])
        ->assertOk()
        ->assertJsonPath('data.consent_version', 'auto-recharge-consent-2026-10')
        ->assertJsonPath('data.checkout_url', $session['url']);

    $receipt = BillingWebhookReceipt::query()->sole();
    $setupId = substr((string) $receipt->event_id, strlen('billing_setup:'));

    expect($receipt->event_type)->toBe('billing.setup.requested')
        ->and($receipt->object_id)->toBe($session['id'])
        ->and($receipt->company_id)->toBe((string) $company->getKey())
        ->and($receipt->state)->toBe('processed')
        ->and($receipt->event_id)->toBe('billing_setup:'.$setupId)
        ->and($setupId)->toStartWith('bset_')
        ->and($setupId)->not->toBe($session['metadata']['setup_id']);

    Http::assertSent(function ($request) use ($company, $setupId): bool {
        parse_str($request->body(), $form);

        return str_contains($request->url(), '/v1/checkout/sessions')
            && $request->method() === 'POST'
            && $request->hasHeader('Content-Type', 'application/x-www-form-urlencoded')
            && $request->hasHeader('Stripe-Version', (string) config('billing_payments.stripe.api_version'))
            && $request->hasHeader('Idempotency-Key', 'billing_setup_checkout:'.$setupId)
            && ($form['mode'] ?? null) === 'setup'
            && ($form['customer'] ?? null) === $this->customerId($company)
            && ($form['allowed_payment_method_types'] ?? null) === ['card']
            && ! array_key_exists('payment_method_types', $form)
            && ($form['customer_update'] ?? null) === ['name' => 'auto', 'address' => 'auto']
            && ($form['metadata']['company_id'] ?? null) === (string) $company->getKey()
            && ($form['metadata']['setup_id'] ?? null) === $setupId
            && ($form['metadata']['consent_version'] ?? null) === 'auto-recharge-consent-2026-10'
            && ($form['setup_intent_data']['metadata']['company_id'] ?? null) === (string) $company->getKey()
            && ($form['setup_intent_data']['metadata']['setup_id'] ?? null) === $setupId
            && ($form['setup_intent_data']['metadata']['consent_version'] ?? null) === 'auto-recharge-consent-2026-10'
            && ($form['tax_id_collection']['enabled'] ?? null) === 'true'
            && ($form['billing_address_collection'] ?? null) === 'required';
    });

    expect(BillingTopup::query()->count())->toBe(0)
        ->and(BillingTransaction::query()->count())->toBe(0);
});

it('requires consent and an authorized company admin', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $member = User::factory()->create();
    CompanyMembership::factory()->create([
        'company_id' => $company->getKey(),
        'user_id' => $member->getKey(),
        'role' => CompanyRole::User,
    ]);
    Http::fake();

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/payment-methods/setup', [])
        ->assertStatus(422);

    $this->actingAs($member)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/payment-methods/setup', [
            'consent_version' => 'consent',
        ])
        ->assertForbidden();

    Http::assertNothingSent();
});

it('rejects setup when payments are disabled or stripe fails', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $this->walletWithCustomer($company);

    config()->set('billing_payments.enabled', false);

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/payment-methods/setup', [
            'consent_version' => 'consent',
        ])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_disabled');

    Http::assertNothingSent();

    config()->set('billing_payments.enabled', true);
    Http::fake(['api.stripe.com/v1/checkout/sessions' => Http::response(['error' => ['code' => 'server_error']], 500)]);

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/payment-methods/setup', [
            'consent_version' => 'consent',
        ])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_stripe_unavailable');

    expect(BillingWebhookReceipt::query()->count())->toBe(0);
});
