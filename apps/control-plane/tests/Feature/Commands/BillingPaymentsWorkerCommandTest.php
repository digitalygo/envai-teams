<?php

declare(strict_types=1);

use App\Jobs\ProcessAutoRechargeJob;
use App\Jobs\ProcessStripeWebhookJob;
use App\Models\BillingAutoRechargeSetting;
use App\Models\BillingWebhookReceipt;
use App\Models\Company;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
    Queue::fake();
});

function armedSetting(Company $company): BillingAutoRechargeSetting
{
    return BillingAutoRechargeSetting::query()->create([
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
}

it('dispatches armed automatic episodes and failed webhook receipts', function (): void {
    $company = $this->billingCompany();
    $setting = armedSetting($company);
    $receipt = BillingWebhookReceipt::query()->create([
        'id' => 'bwr_'.(string) Str::ulid(),
        'event_id' => 'evt_failed',
        'event_type' => 'checkout.session.completed',
        'object_id' => 'cs_test_failed',
        'payload_hash' => hash('sha256', 'failed'),
        'state' => 'failed',
        'company_id' => (string) $company->getKey(),
        'topup_id' => null,
        'livemode' => false,
        'attempts' => 1,
        'last_error_code' => 'billing_stripe_unavailable',
        'received_at' => now(),
        'processed_at' => null,
    ]);

    $this->artisan('billing:payments-worker --auto-recharge')
        ->expectsOutput('automatic top-up jobs dispatched: 1')
        ->assertSuccessful();

    Queue::assertPushed(ProcessAutoRechargeJob::class, fn (ProcessAutoRechargeJob $job): bool => $job->companyId === (string) $company->getKey());

    $this->artisan('billing:payments-worker --reconcile --limit=5')
        ->expectsOutput('stripe webhook receipts requeued: 1')
        ->assertSuccessful();

    Queue::assertPushed(ProcessStripeWebhookJob::class, fn (ProcessStripeWebhookJob $job): bool => $job->receiptId === (string) $receipt->getKey());

    expect($setting->refresh()->state)->toBe(BillingAutoRechargeSetting::STATE_ARMED);
});

it('does nothing when payments are disabled', function (): void {
    $company = $this->billingCompany();
    armedSetting($company);
    config()->set('billing_payments.enabled', false);

    $this->artisan('billing:payments-worker')
        ->expectsOutput('billing payments are disabled')
        ->assertSuccessful();

    Queue::assertNothingPushed();
});
