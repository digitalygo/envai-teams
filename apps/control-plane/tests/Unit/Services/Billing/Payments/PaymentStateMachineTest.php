<?php

declare(strict_types=1);

use App\Models\BillingTopup;
use App\Services\Billing\Payments\PaymentStateMachine;

it('classifies creditability without letting a recoverable failure erase a late payment', function (): void {
    expect(PaymentStateMachine::canApplyCredit(BillingTopup::STATUS_PENDING))->toBeTrue()
        ->and(PaymentStateMachine::canApplyCredit(BillingTopup::STATUS_PROCESSING))->toBeTrue()
        ->and(PaymentStateMachine::canApplyCredit(BillingTopup::STATUS_REQUIRES_ACTION))->toBeTrue()
        ->and(PaymentStateMachine::canApplyCredit(BillingTopup::STATUS_UNKNOWN))->toBeTrue()
        ->and(PaymentStateMachine::canApplyCredit(BillingTopup::STATUS_CANCELLED))->toBeTrue()
        ->and(PaymentStateMachine::canApplyCredit(BillingTopup::STATUS_FAILED))->toBeFalse()
        ->and(PaymentStateMachine::canApplyCredit(BillingTopup::STATUS_EXPIRED))->toBeFalse()
        ->and(PaymentStateMachine::canApplyCredit(BillingTopup::STATUS_REVERSED))->toBeFalse();
});

it('maps provider outcomes to conservative local states', function (): void {
    expect(PaymentStateMachine::checkoutExpiredStatus())->toBe(BillingTopup::STATUS_CANCELLED)
        ->and(PaymentStateMachine::checkoutAsyncFailedStatus())->toBe(BillingTopup::STATUS_UNKNOWN)
        ->and(PaymentStateMachine::paymentFailedStatus())->toBe(BillingTopup::STATUS_UNKNOWN)
        ->and(PaymentStateMachine::paymentCanceledStatus())->toBe(BillingTopup::STATUS_FAILED);
});

it('only cancels an unsent queued automatic attempt', function (): void {
    $queued = new BillingTopup([
        'funding_source' => 'automatic',
        'status' => BillingTopup::STATUS_QUEUED,
        'stripe_checkout_session_id' => null,
        'stripe_payment_intent_id' => null,
    ]);
    $submitted = new BillingTopup([
        'funding_source' => 'automatic',
        'status' => BillingTopup::STATUS_SUBMITTING,
        'stripe_checkout_session_id' => null,
        'stripe_payment_intent_id' => 'pi_submitted',
    ]);
    $manual = new BillingTopup([
        'funding_source' => 'manual',
        'status' => BillingTopup::STATUS_QUEUED,
        'stripe_checkout_session_id' => null,
        'stripe_payment_intent_id' => null,
    ]);

    expect(PaymentStateMachine::canCancelQueued($queued))->toBeTrue()
        ->and(PaymentStateMachine::canCancelQueued($submitted))->toBeFalse()
        ->and(PaymentStateMachine::canCancelQueued($manual))->toBeFalse();
});

it('maps top-up statuses to truthful automatic setting states', function (): void {
    expect(PaymentStateMachine::settingStateFor(BillingTopup::STATUS_REQUIRES_ACTION))->toBe('pending')
        ->and(PaymentStateMachine::settingStateFor(BillingTopup::STATUS_PROCESSING))->toBe('pending')
        ->and(PaymentStateMachine::settingStateFor(BillingTopup::STATUS_UNKNOWN))->toBe('unknown')
        ->and(PaymentStateMachine::settingStateFor(BillingTopup::STATUS_SUBMITTING))->toBe('submitting')
        ->and(PaymentStateMachine::settingStateFor(BillingTopup::STATUS_PAID))->toBe('idle');
});
