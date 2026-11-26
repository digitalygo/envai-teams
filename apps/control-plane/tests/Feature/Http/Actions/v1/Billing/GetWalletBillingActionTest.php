<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\BillingWallet;
use App\Models\CompanyMembership;
use App\Models\User;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('returns the company wallet to an admin without internal fee fields', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);

    $this->actingAs($admin)
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/wallet')
        ->assertOk()
        ->assertJsonPath('data.company_id', (string) $company->getKey())
        ->assertJsonPath('data.currency', 'EUR')
        ->assertJsonPath('data.balance', '0.000000000000')
        ->assertJsonPath('data.available', '0.000000000000')
        ->assertJsonPath('data.enabled', true)
        ->assertJsonPath('data.payments_configured', true)
        ->assertJsonPath('data.financial_state', 'normal')
        ->assertJsonPath('data.financial_review_reason', null)
        ->assertJsonPath('data.auto_recharge.enabled', false)
        ->assertJsonMissingPath('data.fee_amount')
        ->assertJsonMissingPath('data.capability');
});

it('lets a global super admin read any company wallet', function (): void {
    $company = $this->billingCompany();

    $this->actingAs(User::factory()->superAdmin()->create())
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/wallet')
        ->assertOk()
        ->assertJsonPath('data.company_id', (string) $company->getKey());
});

it('forbids a company member and hides a foreign company', function (): void {
    $company = $this->billingCompany();
    $member = User::factory()->create();
    CompanyMembership::factory()->create([
        'company_id' => $company->getKey(),
        'user_id' => $member->getKey(),
        'role' => CompanyRole::User,
    ]);
    $foreign = $this->billingCompany();

    $this->actingAs($member)
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/wallet')
        ->assertForbidden()
        ->assertJsonPath('error.type', 'access_denied');

    $this->actingAs($this->billingAdmin($foreign))
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/wallet')
        ->assertNotFound();
});

it('returns a capability instead of a fake balance when payments are disabled', function (): void {
    config()->set('billing_payments.enabled', false);
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);

    $this->actingAs($admin)
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/wallet')
        ->assertOk()
        ->assertJsonPath('data.enabled', false)
        ->assertJsonPath('data.capability.configured', false)
        ->assertJsonPath('data.capability.reason', 'billing_disabled')
        ->assertJsonPath('data.balance', null)
        ->assertJsonPath('data.available', null)
        ->assertJsonPath('data.financial_state', null)
        ->assertJsonPath('data.financial_review_reason', null);

    expect(BillingWallet::query()->count())->toBe(0);
});

it('rejects a project bearer before the cookie fallback', function (): void {
    $company = $this->billingCompany();

    $this->withToken('envai_sk_invalid')
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/wallet')
        ->assertUnauthorized();
});

it('exposes a conservative financial review state without stripe internals', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $wallet = $this->walletWithCustomer($company);
    $wallet->forceFill([
        'balance_amount' => '100.000000000000',
        'revision' => 2,
        'financial_state' => 'review_required',
        'financial_review_reason' => 'refund_partial',
    ])->save();

    $this->actingAs($admin)
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/wallet')
        ->assertOk()
        ->assertJsonPath('data.balance', '100.000000000000')
        ->assertJsonPath('data.financial_state', 'review_required')
        ->assertJsonPath('data.financial_review_reason', 'refund_partial')
        ->assertJsonMissingPath('data.stripe_customer_id')
        ->assertJsonMissingPath('data.stripe_payment_method_id');
});
