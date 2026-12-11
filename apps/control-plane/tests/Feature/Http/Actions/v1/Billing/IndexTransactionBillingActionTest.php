<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\BillingTransaction;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Billing\BillingLedger;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('lists only the company transactions with customer safe top-up fields', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $other = $this->billingCompany();

    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '100.00'));
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($other, '10.00'));

    $response = $this->actingAs($admin)
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/transactions')
        ->assertOk()
        ->assertJsonCount(1, 'data')
        ->assertJsonPath('meta.total', 1)
        ->assertJsonPath('data.0.kind', 'topup_credit')
        ->assertJsonPath('data.0.amount', '100.000000000000')
        ->assertJsonPath('data.0.status', 'paid')
        ->assertJsonPath('data.0.credit_amount', '100.000000000000')
        ->assertJsonMissingPath('data.0.fee_amount')
        ->assertJsonMissingPath('data.0.subtotal_amount')
        ->assertJsonMissingPath('data.0.source_amount')
        ->assertJsonMissingPath('data.0.source_currency');

    expect($response->json('data.0.id'))->toBeString();
});

it('paginates transactions and validates the page size', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);

    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '100.00'));

    $this->actingAs($admin)
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/transactions?per_page=1&page=1')
        ->assertOk()
        ->assertJsonPath('meta.per_page', 1)
        ->assertJsonPath('meta.total', 1);

    $this->actingAs($admin)
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/transactions?per_page=0')
        ->assertStatus(422);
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
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/transactions')
        ->assertForbidden();

    $this->actingAs($this->billingAdmin($foreign))
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/transactions')
        ->assertNotFound();
});

it('returns an empty page without billing table reads when payments are disabled', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);

    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '100.00'));
    config()->set('billing_payments.enabled', false);

    $this->actingAs($admin)
        ->getJson('/api/v1/companies/'.$company->getKey().'/billing/transactions')
        ->assertOk()
        ->assertJsonCount(0, 'data')
        ->assertJsonPath('meta.total', 0);

    expect(BillingTransaction::query()->count())->toBe(1);
});
