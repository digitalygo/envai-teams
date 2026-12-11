<?php

declare(strict_types=1);

use App\Models\BillingAutoRechargeSetting;
use App\Models\BillingMediaAggregate;
use App\Models\BillingNotice;
use App\Models\BillingReservation;
use App\Models\BillingSpendLimit;
use App\Models\BillingSpendPeriod;
use App\Models\BillingTopup;
use App\Models\BillingTransaction;
use App\Models\BillingWallet;
use App\Models\BillingWebhookReceipt;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\Relations\HasOne;

it('uses dedicated opaque prefixes for every billing model', function (): void {
    expect(BillingWallet::prefix())->toBe('bwal')
        ->and(BillingTransaction::prefix())->toBe('btxn')
        ->and(BillingSpendLimit::prefix())->toBe('bsl')
        ->and(BillingSpendPeriod::prefix())->toBe('bsp')
        ->and(BillingReservation::prefix())->toBe('bres')
        ->and(BillingTopup::prefix())->toBe('btop')
        ->and(BillingAutoRechargeSetting::prefix())->toBe('bar')
        ->and(BillingWebhookReceipt::prefix())->toBe('bwr')
        ->and(BillingNotice::prefix())->toBe('evt')
        ->and(BillingMediaAggregate::prefix())->toBe('bma');
});

it('exposes billing model relationships without querying', function (): void {
    $wallet = (new BillingWallet)->forceFill(['id' => 'bwal_1', 'company_id' => 'cmp_1']);
    $transaction = (new BillingTransaction)->forceFill(['id' => 'btxn_1', 'wallet_id' => 'bwal_1']);
    $limit = (new BillingSpendLimit)->forceFill(['id' => 'bsl_1', 'project_id' => 'prj_1']);
    $period = (new BillingSpendPeriod)->forceFill(['id' => 'bsp_1', 'spend_limit_id' => 'bsl_1']);
    $reservation = (new BillingReservation)->forceFill(['id' => 'bres_1', 'project_period_id' => 'bsp_1']);
    $topup = (new BillingTopup)->forceFill(['id' => 'btop_1', 'company_id' => 'cmp_1']);
    $setting = (new BillingAutoRechargeSetting)->forceFill(['id' => 'bar_1', 'company_id' => 'cmp_1']);
    $receipt = (new BillingWebhookReceipt)->forceFill(['id' => 'bwr_1', 'company_id' => 'cmp_1']);
    $notice = (new BillingNotice)->forceFill(['id' => 'evt_1', 'company_id' => 'cmp_1']);
    $aggregate = (new BillingMediaAggregate)->forceFill(['id' => 'bma_1', 'company_id' => 'cmp_1']);

    expect($wallet->company())->toBeInstanceOf(BelongsTo::class)
        ->and($wallet->transactions())->toBeInstanceOf(HasMany::class)
        ->and($wallet->autoRechargeSetting())->toBeInstanceOf(HasOne::class)
        ->and($transaction->wallet())->toBeInstanceOf(BelongsTo::class)
        ->and($transaction->reservation())->toBeInstanceOf(BelongsTo::class)
        ->and($transaction->topup())->toBeInstanceOf(BelongsTo::class)
        ->and($limit->periods())->toBeInstanceOf(HasMany::class)
        ->and($period->spendLimit())->toBeInstanceOf(BelongsTo::class)
        ->and($reservation->projectPeriod())->toBeInstanceOf(BelongsTo::class)
        ->and($reservation->apiKeyPeriod())->toBeInstanceOf(BelongsTo::class)
        ->and($topup->autoRechargeSetting())->toBeInstanceOf(BelongsTo::class)
        ->and($setting->updatedBy())->toBeInstanceOf(BelongsTo::class)
        ->and($receipt->topup())->toBeInstanceOf(BelongsTo::class)
        ->and($notice->project())->toBeInstanceOf(BelongsTo::class)
        ->and($aggregate->apiKey())->toBeInstanceOf(BelongsTo::class);
});

it('casts billing amounts and timestamps exactly', function (): void {
    $wallet = (new BillingWallet)->forceFill([
        'balance_amount' => '0.003000000000',
        'reserved_amount' => '0.001000000000',
        'revision' => '2',
    ]);
    $topup = (new BillingTopup)->forceFill([
        'credit_minor' => '10000',
        'fee_bps' => '550',
        'auto_recharge_config_version' => '2',
        'auto_recharge_threshold' => '5.000000000000',
        'stripe_livemode' => false,
    ]);
    $reservation = (new BillingReservation)->forceFill([
        'max_amount' => '0.005000000000',
        'media_admission_day' => '2026-01-01',
        'fence' => '1',
    ]);

    expect($wallet->balance_amount)->toBe('0.003000000000')
        ->and($wallet->revision)->toBe(2)
        ->and($topup->credit_minor)->toBe(10000)
        ->and($topup->fee_bps)->toBe(550)
        ->and($topup->auto_recharge_config_version)->toBe(2)
        ->and($topup->auto_recharge_threshold)->toBe('5.000000000000')
        ->and($topup->stripe_livemode)->toBeFalse()
        ->and($reservation->max_amount)->toBe('0.005000000000')
        ->and($reservation->fence)->toBe(1)
        ->and($reservation->media_admission_day?->toDateString())->toBe('2026-01-01');
});

it('exposes the billing status constants used by the ledger', function (): void {
    expect(BillingReservation::STATUS_HELD)->toBe('held')
        ->and(BillingReservation::STATUS_SETTLED)->toBe('settled')
        ->and(BillingReservation::STATUS_UNKNOWN)->toBe('unknown')
        ->and(BillingReservation::STATUS_RELEASED)->toBe('released')
        ->and(BillingTopup::STATUS_PENDING)->toBe('pending')
        ->and(BillingTopup::STATUS_QUEUED)->toBe('queued')
        ->and(BillingTopup::STATUS_SUBMITTING)->toBe('submitting')
        ->and(BillingTopup::STATUS_REQUIRES_ACTION)->toBe('requires_action')
        ->and(BillingTopup::STATUS_UNKNOWN)->toBe('unknown')
        ->and(BillingTopup::STATUS_CANCELLED)->toBe('cancelled')
        ->and(BillingTopup::STATUS_PROCESSING)->toBe('processing')
        ->and(BillingTopup::STATUS_PAID)->toBe('paid')
        ->and(BillingTopup::STATUS_FAILED)->toBe('failed')
        ->and(BillingTopup::STATUS_EXPIRED)->toBe('expired')
        ->and(BillingTopup::STATUS_REVERSED)->toBe('reversed')
        ->and(BillingTopup::IN_FLIGHT_STATUSES)->toBe([
            'queued',
            'submitting',
            'pending',
            'requires_action',
            'processing',
            'unknown',
        ])
        ->and(BillingAutoRechargeSetting::STATE_ARMED)->toBe('armed')
        ->and(BillingWallet::FINANCIAL_STATE_NORMAL)->toBe('normal')
        ->and(BillingWallet::FINANCIAL_STATE_REVIEW_REQUIRED)->toBe('review_required');
});
