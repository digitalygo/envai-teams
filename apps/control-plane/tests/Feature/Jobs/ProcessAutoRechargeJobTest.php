<?php

declare(strict_types=1);

use App\Jobs\ProcessAutoRechargeJob;
use App\Models\BillingTopup;
use App\Models\BillingWallet;
use App\Services\Billing\Payments\AutoRechargePaymentService;
use Illuminate\Support\Facades\Http;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

it('delegates to the payment service without Stripe calls when payments are disabled', function (): void {
    $this->enablePayments();
    config()->set('billing_payments.enabled', false);

    $company = $this->billingCompany();
    $job = new ProcessAutoRechargeJob((string) $company->getKey());

    Http::fake();

    expect($job->backoff())->toBe([30, 120]);

    $job->handle(app(AutoRechargePaymentService::class));

    expect(BillingWallet::query()->count())->toBe(0)
        ->and(BillingTopup::query()->count())->toBe(0);

    Http::assertNothingSent();
});
