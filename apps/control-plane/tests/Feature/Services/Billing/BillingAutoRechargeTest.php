<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\BillingAutoRechargeSetting;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Billing\BillingLedger;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('defaults to disabled with the configured nominal and threshold', function (): void {
    $company = $this->billingCompany();
    $snapshot = app(BillingLedger::class)->autoRechargeSnapshot((string) $company->getKey());

    expect($snapshot->enabled)->toBeFalse()
        ->and($snapshot->amount)->toBe('10.000000000000')
        ->and($snapshot->threshold)->toBe('5.000000000000')
        ->and($snapshot->state)->toBe('disabled')
        ->and($snapshot->configVersion)->toBe(0)
        ->and(BillingAutoRechargeSetting::query()->count())->toBe(0);
});

it('enforces the minimum amount and threshold', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $ledger = app(BillingLedger::class);

    expect($this->billingException(fn (): mixed => $ledger->updateAutoRecharge((string) $company->getKey(), true, '9.99', '5', 'consent-v1', $admin))->errorCode)
        ->toBe('billing_auto_recharge_invalid')
        ->and($this->billingException(fn (): mixed => $ledger->updateAutoRecharge((string) $company->getKey(), true, '10', '4.99', 'consent-v1', $admin))->errorCode)
        ->toBe('billing_auto_recharge_invalid');
});

it('requires consent when enabling and arms an episode strictly below threshold', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $ledger = app(BillingLedger::class);

    expect($this->billingException(fn (): mixed => $ledger->updateAutoRecharge((string) $company->getKey(), true, '10', '5', null, $admin))->errorCode)
        ->toBe('billing_auto_recharge_consent_required');

    $enabled = $ledger->updateAutoRecharge((string) $company->getKey(), true, '10', '5', 'consent-v1', $admin);
    $setting = BillingAutoRechargeSetting::query()->where('company_id', $company->getKey())->firstOrFail();

    expect($enabled->enabled)->toBeTrue()
        ->and($enabled->state)->toBe('armed')
        ->and($enabled->armed)->toBeTrue()
        ->and($enabled->consentVersion)->toBe('consent-v1')
        ->and($enabled->episodeId)->not->toBeNull()
        ->and($enabled->configVersion)->toBe(2)
        ->and($setting->consent_at)->not->toBeNull();

    $disabled = $ledger->updateAutoRecharge((string) $company->getKey(), false, '10', '5', 'consent-v1', $admin);

    expect($disabled->enabled)->toBeFalse()
        ->and($disabled->state)->toBe('disabled')
        ->and($disabled->armed)->toBeFalse()
        ->and($disabled->configVersion)->toBe(3);
});

it('does not arm when the posted balance already meets the threshold', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '100.00'));

    $snapshot = $ledger->updateAutoRecharge((string) $company->getKey(), true, '10', '5', 'consent-v1', $admin);

    expect($snapshot->state)->toBe('idle')
        ->and($snapshot->armed)->toBeFalse()
        ->and($snapshot->episodeId)->toBeNull();
});

it('denies automatic recharge changes to assigned users', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    $assigned = User::factory()->create();
    CompanyMembership::factory()->create([
        'company_id' => $company->getKey(),
        'user_id' => $assigned->getKey(),
        'role' => CompanyRole::User,
    ]);

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->updateAutoRecharge(
        (string) $company->getKey(),
        true,
        '10',
        '5',
        'consent-v1',
        $assigned,
    ))->errorCode)->toBe('billing_forbidden');
});
