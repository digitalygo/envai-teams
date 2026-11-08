<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Models\BillingTopup;

final class PaymentStateMachine
{
    public static function isInFlight(string $status): bool
    {
        return in_array($status, BillingTopup::IN_FLIGHT_STATUSES, true);
    }

    public static function canApplyCredit(string $status): bool
    {
        return ! in_array($status, [
            BillingTopup::STATUS_FAILED,
            BillingTopup::STATUS_EXPIRED,
            BillingTopup::STATUS_REVERSED,
        ], true);
    }

    public static function isRecoverable(string $status): bool
    {
        return in_array($status, [
            BillingTopup::STATUS_PENDING,
            BillingTopup::STATUS_REQUIRES_ACTION,
            BillingTopup::STATUS_PROCESSING,
            BillingTopup::STATUS_UNKNOWN,
        ], true);
    }

    public static function checkoutExpiredStatus(): string
    {
        return BillingTopup::STATUS_CANCELLED;
    }

    public static function checkoutAsyncFailedStatus(): string
    {
        return BillingTopup::STATUS_UNKNOWN;
    }

    public static function paymentFailedStatus(): string
    {
        return BillingTopup::STATUS_UNKNOWN;
    }

    public static function paymentCanceledStatus(): string
    {
        return BillingTopup::STATUS_FAILED;
    }

    public static function canCancelQueued(BillingTopup $topup): bool
    {
        return (string) $topup->funding_source === 'automatic'
            && (string) $topup->status === BillingTopup::STATUS_QUEUED
            && $topup->stripe_checkout_session_id === null
            && $topup->stripe_payment_intent_id === null;
    }

    public static function settingStateFor(string $topupStatus): string
    {
        return match ($topupStatus) {
            BillingTopup::STATUS_REQUIRES_ACTION => 'pending',
            BillingTopup::STATUS_PROCESSING => 'pending',
            BillingTopup::STATUS_UNKNOWN => 'unknown',
            BillingTopup::STATUS_SUBMITTING => 'submitting',
            default => 'idle',
        };
    }
}
