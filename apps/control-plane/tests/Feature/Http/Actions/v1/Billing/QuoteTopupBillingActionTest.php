<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\CompanyMembership;
use App\Models\User;
use Tests\Support\BillingFixtures;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class, InteractsWithHumanSession::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('returns an exact nominal quote without the internal fee field', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-up-quotes', [
            'credit_amount' => '100.00',
        ])
        ->assertOk()
        ->assertJsonPath('data.credit_amount', '100.000000000000')
        ->assertJsonPath('data.amount_before_tax', '105.500000000000')
        ->assertJsonPath('data.currency', 'EUR')
        ->assertJsonPath('data.quote_version', (string) config('billing.topup.fee_policy_version'))
        ->assertJsonPath('data.tax_status', 'stripe_tax_pending')
        ->assertJsonMissingPath('data.fee_amount')
        ->assertJsonMissingPath('data.fee_minor');

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-up-quotes', [
            'credit_amount' => '10.00',
        ])
        ->assertOk()
        ->assertJsonPath('data.amount_before_tax', '10.550000000000');
});

it('rejects zero, negative, and fractional-cent credit amounts', function (string $amount, string $code): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);

    $this->actingAs($admin)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-up-quotes', [
            'credit_amount' => $amount,
        ])
        ->assertStatus(422)
        ->assertJsonPath('error.type', 'billing_error')
        ->assertJsonPath('error.code', $code);
})->with([
    'zero' => ['0', 'billing_invalid_amount'],
    'negative' => ['-1.00', 'billing_invalid_amount'],
    'fractional cent' => ['10.001', 'billing_amount_not_representable_in_minor_units'],
]);

it('forbids a company member and rejects a disabled feature', function (): void {
    $company = $this->billingCompany();
    $member = User::factory()->create();
    CompanyMembership::factory()->create([
        'company_id' => $company->getKey(),
        'user_id' => $member->getKey(),
        'role' => CompanyRole::User,
    ]);

    $this->actingAs($member)
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-up-quotes', ['credit_amount' => '10'])
        ->assertForbidden();

    config()->set('billing.enabled', false);

    $this->actingAs($this->billingAdmin($company))
        ->postJson('/api/v1/companies/'.$company->getKey().'/billing/top-up-quotes', ['credit_amount' => '10'])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_disabled');
});

it('requires a real session cookie and csrf token', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $this->useDatabaseSessionsWithCsrf();

    $this->bootstrapHumanSession();
    $this->postWithHumanCsrf('/api/v1/auth/login', [
        'email' => $admin->email,
        'password' => 'password',
    ])->assertOk();

    $uri = '/api/v1/companies/'.$company->getKey().'/billing/top-up-quotes';

    $this->postWithHumanCsrfToken($uri, ['credit_amount' => '10'], null)->assertStatus(419);
    $this->postWithHumanCsrf($uri, ['credit_amount' => '10'])
        ->assertOk()
        ->assertJsonPath('data.amount_before_tax', '10.550000000000');
});
