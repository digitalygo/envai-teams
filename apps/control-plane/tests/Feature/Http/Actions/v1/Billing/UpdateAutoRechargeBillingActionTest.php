<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\BillingAutoRechargeSetting;
use App\Models\BillingTopup;
use App\Models\BillingWallet;
use App\Models\CompanyMembership;
use App\Models\User;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('enables automatic top-up with consent and the minimum amount and threshold', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);

    $this->actingAs($admin)
        ->putJson('/api/v1/companies/'.$company->getKey().'/billing/auto-recharge', [
            'enabled' => true,
            'amount' => '10.00',
            'threshold' => '5.00',
            'consent_version' => 'auto-consent-2026-10',
        ])
        ->assertOk()
        ->assertJsonPath('data.enabled', true)
        ->assertJsonPath('data.amount', '10.000000000000')
        ->assertJsonPath('data.threshold', '5.000000000000')
        ->assertJsonPath('data.state', 'armed')
        ->assertJsonPath('data.consent_version', 'auto-consent-2026-10');

    $setting = BillingAutoRechargeSetting::query()->sole();

    expect($setting->armed)->toBeTrue()
        ->and($setting->episode_id)->not->toBeNull()
        ->and($setting->consent_at)->not->toBeNull();
});

it('enforces the automatic minimums and consent', function (string $amount, string $threshold, ?string $consent, string $code): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);

    $this->actingAs($admin)
        ->putJson('/api/v1/companies/'.$company->getKey().'/billing/auto-recharge', [
            'enabled' => true,
            'amount' => $amount,
            'threshold' => $threshold,
            'consent_version' => $consent,
        ])
        ->assertStatus(422)
        ->assertJsonPath('error.code', $code);
})->with([
    'amount below ten' => ['9.99', '5.00', 'consent', 'billing_auto_recharge_invalid'],
    'threshold below five' => ['10.00', '4.99', 'consent', 'billing_auto_recharge_invalid'],
    'missing consent' => ['10.00', '5.00', null, 'billing_auto_recharge_consent_required'],
]);

it('cancels only queued automatic work when disabled', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $setting = BillingAutoRechargeSetting::query()->create([
        'id' => 'bar_'.(string) Str::ulid(),
        'company_id' => (string) $company->getKey(),
        'enabled' => true,
        'amount' => '10.000000000000',
        'threshold' => '5.000000000000',
        'state' => BillingAutoRechargeSetting::STATE_ARMED,
        'armed' => true,
        'config_version' => 1,
        'consent_version' => 'consent',
        'consent_at' => now(),
    ]);
    $queued = $this->pendingTopup($company, [
        'status' => BillingTopup::STATUS_QUEUED,
        'funding_source' => 'automatic',
        'auto_recharge_setting_id' => $setting->getKey(),
        'consent_version' => 'consent',
        'idempotency_key' => 'automatic_topup:'.(string) Str::ulid(),
    ]);
    $submittingCompany = $this->billingCompany();
    $submittingAdmin = $this->billingAdmin($submittingCompany);
    $submittingSetting = BillingAutoRechargeSetting::query()->create([
        'id' => 'bar_'.(string) Str::ulid(),
        'company_id' => (string) $submittingCompany->getKey(),
        'enabled' => true,
        'amount' => '10.000000000000',
        'threshold' => '5.000000000000',
        'state' => BillingAutoRechargeSetting::STATE_SUBMITTING,
        'armed' => false,
        'config_version' => 1,
        'consent_version' => 'consent',
        'consent_at' => now(),
    ]);
    $submitting = $this->pendingTopup($submittingCompany, [
        'status' => BillingTopup::STATUS_SUBMITTING,
        'funding_source' => 'automatic',
        'auto_recharge_setting_id' => $submittingSetting->getKey(),
        'stripe_payment_intent_id' => 'pi_submitted_'.(string) Str::ulid(),
        'idempotency_key' => 'automatic_topup:'.(string) Str::ulid(),
    ]);

    $this->actingAs($admin)
        ->putJson('/api/v1/companies/'.$company->getKey().'/billing/auto-recharge', [
            'enabled' => false,
            'amount' => '10.00',
            'threshold' => '5.00',
            'consent_version' => 'consent',
        ])
        ->assertOk()
        ->assertJsonPath('data.enabled', false)
        ->assertJsonPath('data.state', 'disabled');

    $this->actingAs($submittingAdmin)
        ->putJson('/api/v1/companies/'.$submittingCompany->getKey().'/billing/auto-recharge', [
            'enabled' => false,
            'amount' => '10.00',
            'threshold' => '5.00',
            'consent_version' => 'consent',
        ])
        ->assertOk();

    expect($queued->refresh()->status)->toBe(BillingTopup::STATUS_CANCELLED)
        ->and($submitting->refresh()->status)->toBe(BillingTopup::STATUS_SUBMITTING);
});

it('denies a company member and a disabled feature', function (): void {
    $company = $this->billingCompany();
    $member = User::factory()->create();
    CompanyMembership::factory()->create([
        'company_id' => $company->getKey(),
        'user_id' => $member->getKey(),
        'role' => CompanyRole::User,
    ]);

    $this->actingAs($member)
        ->putJson('/api/v1/companies/'.$company->getKey().'/billing/auto-recharge', [
            'enabled' => true,
            'amount' => '10.00',
            'threshold' => '5.00',
            'consent_version' => 'consent',
        ])
        ->assertForbidden();

    config()->set('billing_payments.enabled', false);

    $this->actingAs($this->billingAdmin($company))
        ->putJson('/api/v1/companies/'.$company->getKey().'/billing/auto-recharge', [
            'enabled' => true,
            'amount' => '10.00',
            'threshold' => '5.00',
            'consent_version' => 'consent',
        ])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_disabled');
});

it('does not clear a financial review state through the user toggle', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $wallet = $this->walletWithCustomer($company, true);
    $wallet->forceFill([
        'balance_amount' => '100.000000000000',
        'revision' => 2,
        'financial_state' => 'review_required',
        'financial_review_reason' => 'refund_partial',
    ])->save();

    $this->actingAs($admin)
        ->putJson('/api/v1/companies/'.$company->getKey().'/billing/auto-recharge', [
            'enabled' => true,
            'amount' => '10.00',
            'threshold' => '5.00',
            'consent_version' => 'consent',
        ])
        ->assertOk();

    expect(BillingWallet::query()->sole()->financial_state)->toBe('review_required')
        ->and(BillingWallet::query()->sole()->financial_review_reason)->toBe('refund_partial');
});
