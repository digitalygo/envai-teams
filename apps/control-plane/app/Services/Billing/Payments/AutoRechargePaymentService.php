<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Models\BillingAutoRechargeSetting;
use App\Models\BillingTopup;
use App\Models\BillingWallet;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingWalletService;
use App\Services\Billing\Data\TopupSnapshot;
use App\Services\Billing\Money;
use App\Services\Billing\Payments\Data\PaymentIntentData;
use App\Services\Billing\Payments\Data\TaxCalculationData;
use App\Services\Billing\TopupPricing;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class AutoRechargePaymentService
{
    public function __construct(
        private readonly BillingPaymentsConfig $payments,
        private readonly BillingWalletService $wallets,
        private readonly TopupPricing $pricing,
        private readonly StripeApi $stripe,
        private readonly TopupPaymentReconciler $reconciler,
    ) {}

    public function attempt(string $companyId): ?TopupSnapshot
    {
        if (! $this->payments->enabled()) {
            return null;
        }

        $this->payments->assertPaymentConfigured();

        $claim = $this->claim($companyId);

        if ($claim === null) {
            return null;
        }

        [$topup, $customerId, $paymentMethodId] = $claim;
        $topup = $topup->refresh();

        if ($topup->stripe_payment_intent_id !== null || $topup->stripe_checkout_session_id !== null) {
            return null;
        }

        if (! $this->hasTaxSnapshot($topup)) {
            try {
                $tax = $this->calculateTax($topup, $customerId);
            } catch (BillingException) {
                $this->reconciler->markStatus($topup, $this->failureStatus($topup), 'tax_calculation_failed');

                return null;
            }

            try {
                $this->persistTax($topup, $tax);
            } catch (BillingException) {
                $this->reconciler->markStatus($topup, $this->failureStatus($topup), 'tax_calculation_conflict');

                return null;
            }

            $topup = $topup->refresh();
        }

        if ((string) $topup->status === BillingTopup::STATUS_QUEUED) {
            if (! $this->authorize($topup)) {
                return null;
            }

            $topup = $topup->refresh();
        }

        if ($topup->stripe_payment_intent_id !== null || (string) $topup->status !== BillingTopup::STATUS_SUBMITTING) {
            return null;
        }

        if ($topup->total_minor === null
            || ! is_string($topup->tax_calculation_ref)
            || $topup->tax_calculation_ref === '') {
            $this->reconciler->markStatus($topup, BillingTopup::STATUS_CANCELLED, 'tax_calculation_missing');

            return null;
        }

        $params = [
            'amount' => (int) $topup->total_minor,
            'currency' => strtolower((string) $topup->currency),
            'customer' => $customerId,
            'payment_method' => $paymentMethodId,
            'off_session' => true,
            'confirm' => true,
            'payment_method_types' => $this->payments->autoRechargePaymentMethodTypes(),
            'hooks' => [
                'inputs' => [
                    'tax' => [
                        'calculation' => $topup->tax_calculation_ref,
                    ],
                ],
            ],
            'description' => 'Envai automatic top-up '.$topup->getKey(),
            'metadata' => [
                'company_id' => (string) $topup->company_id,
                'topup_id' => (string) $topup->getKey(),
                'funding_source' => 'automatic',
                'quote_version' => (string) $topup->fee_policy_version,
                'auto_recharge_config_version' => (string) $topup->auto_recharge_config_version,
            ],
        ];

        $threeDSecure = $this->payments->autoRechargeThreeDSecure();

        if ($threeDSecure !== null) {
            $params['payment_method_options'] = [
                'card' => [
                    'request_three_d_secure' => $threeDSecure,
                ],
            ];
        }

        try {
            $intent = PaymentIntentData::fromArray($this->stripe->createPaymentIntent(
                $params,
                'billing_auto_pi:'.$topup->getKey(),
            ));
        } catch (BillingException $exception) {
            $this->reconciler->markStatus(
                $topup,
                $exception->errorCode === 'billing_stripe_unavailable'
                    ? BillingTopup::STATUS_UNKNOWN
                    : BillingTopup::STATUS_CANCELLED,
                'automatic_payment_submission',
            );

            return null;
        }

        $this->recordIntent($topup, $intent);

        if ($intent->status === 'succeeded') {
            try {
                $authoritative = PaymentIntentData::fromArray($this->stripe->retrievePaymentIntent($intent->id));
            } catch (BillingException) {
                $this->reconciler->markStatus($topup, BillingTopup::STATUS_PROCESSING, 'authoritative_retrieve_pending');

                return null;
            }

            return $this->reconciler->creditFromPaymentIntent($topup->refresh(), $authoritative);
        }

        $status = match ($intent->status) {
            'processing' => BillingTopup::STATUS_PROCESSING,
            'requires_action' => BillingTopup::STATUS_REQUIRES_ACTION,
            'requires_payment_method', 'requires_confirmation', 'requires_capture' => PaymentStateMachine::paymentFailedStatus(),
            'canceled' => PaymentStateMachine::paymentCanceledStatus(),
            default => null,
        };

        if ($status !== null) {
            $this->reconciler->markStatus($topup, $status, 'automatic_payment_'.$intent->status);
        }

        return null;
    }

    public function cancelQueued(string $companyId): int
    {
        return DB::transaction(function () use ($companyId): int {
            $this->wallets->lockOrCreate($companyId);
            BillingAutoRechargeSetting::query()
                ->where('company_id', $companyId)
                ->lockForUpdate()
                ->first();

            return $this->cancelQueuedLocked($companyId);
        });
    }

    private function claim(string $companyId): ?array
    {
        return DB::transaction(function () use ($companyId): ?array {
            $wallet = $this->wallets->lockOrCreate($companyId);
            $setting = BillingAutoRechargeSetting::query()
                ->where('company_id', $companyId)
                ->lockForUpdate()
                ->first();

            if ($setting === null || ! $setting->enabled) {
                $this->cancelQueuedLocked($companyId);

                return null;
            }

            $inFlight = BillingTopup::query()
                ->where('company_id', $companyId)
                ->where('funding_source', 'automatic')
                ->whereIn('status', BillingTopup::IN_FLIGHT_STATUSES)
                ->lockForUpdate()
                ->first();

            if ($inFlight !== null) {
                return $this->resume($wallet, $setting, $inFlight);
            }

            if ((string) $setting->state === BillingAutoRechargeSetting::STATE_SUBMITTING) {
                $this->closeIdle($setting);

                return null;
            }

            if ((string) $setting->state !== BillingAutoRechargeSetting::STATE_ARMED || ! $setting->armed) {
                return null;
            }

            if ($this->wallets->requiresFinancialReview($wallet)) {
                $this->closeIdle($setting);

                return null;
            }

            $posted = Money::fromDecimal((string) $wallet->balance_amount);
            $threshold = Money::fromDecimal((string) $setting->threshold);

            if ($posted->compare($threshold) >= 0) {
                $this->closeIdle($setting);

                return null;
            }

            if ($wallet->stripe_customer_id === null || $wallet->stripe_payment_method_id === null) {
                $this->closeIdle($setting);

                return null;
            }

            if ($setting->episode_id === null) {
                $setting->forceFill([
                    'episode_id' => 'arep_'.(string) Str::ulid(),
                    'episode_opened_at' => now(),
                    'episode_closed_at' => null,
                ])->save();
            }

            $quote = $this->pricing->quote(Money::fromDecimal((string) $setting->amount)->toDecimalString());
            $topupId = 'btop_'.(string) Str::ulid();
            $topup = BillingTopup::query()->create([
                'id' => $topupId,
                'company_id' => $companyId,
                'created_by_user_id' => null,
                'auto_recharge_setting_id' => $setting->getKey(),
                'currency' => 'EUR',
                'credit_amount' => $quote->creditAmount,
                'fee_amount' => $quote->feeAmount,
                'subtotal_amount' => $quote->amountBeforeTax,
                'tax_amount' => null,
                'total_amount' => null,
                'credit_minor' => $quote->creditMinor,
                'fee_minor' => $quote->feeMinor,
                'subtotal_minor' => $quote->amountBeforeTaxMinor,
                'tax_minor' => null,
                'total_minor' => null,
                'fee_bps' => (int) config('billing.topup.fee_basis_points', 550),
                'fee_policy_version' => $quote->quoteVersion,
                'tax_policy_version' => $this->payments->version(),
                'tax_status' => 'stripe_tax_pending',
                'status' => BillingTopup::STATUS_QUEUED,
                'funding_source' => 'automatic',
                'auto_recharge_config_version' => (int) $setting->config_version,
                'auto_recharge_episode_id' => (string) $setting->episode_id,
                'auto_recharge_threshold' => $threshold->toDecimalString(),
                'tax_calculation_ref' => null,
                'submission_started_at' => now(),
                'stripe_checkout_session_id' => null,
                'stripe_payment_intent_id' => null,
                'stripe_customer_id' => $wallet->stripe_customer_id,
                'stripe_livemode' => config('billing.stripe.livemode', false) === true,
                'consent_version' => $setting->consent_version,
                'idempotency_key' => 'automatic_topup:'.$topupId,
            ]);

            return [$topup, (string) $wallet->stripe_customer_id, (string) $wallet->stripe_payment_method_id];
        });
    }

    private function resume(BillingWallet $wallet, BillingAutoRechargeSetting $setting, BillingTopup $topup): ?array
    {
        if ($topup->stripe_payment_intent_id !== null || $topup->stripe_checkout_session_id !== null) {
            return null;
        }

        if ((string) $topup->status === BillingTopup::STATUS_SUBMITTING) {
            if ($wallet->stripe_customer_id === null || $wallet->stripe_payment_method_id === null) {
                return null;
            }

            return [
                $topup,
                (string) ($topup->stripe_customer_id ?? $wallet->stripe_customer_id),
                (string) $wallet->stripe_payment_method_id,
            ];
        }

        if ((string) $topup->status !== BillingTopup::STATUS_QUEUED) {
            return null;
        }

        if ((string) $setting->state !== BillingAutoRechargeSetting::STATE_ARMED || ! $setting->armed) {
            $this->cancelQueuedRow($topup);

            return null;
        }

        if (! $this->snapshotIsCurrent($topup, $setting)) {
            $this->cancelQueuedRow($topup);

            return null;
        }

        if ($this->wallets->requiresFinancialReview($wallet)) {
            $this->cancelQueuedRow($topup);
            $this->closeIdle($setting);

            return null;
        }

        $submissionStartedAt = $topup->submission_started_at;

        if ($submissionStartedAt !== null
            && $submissionStartedAt->gt(now()->subSeconds($this->payments->autoRechargeSubmissionLeaseSeconds()))) {
            return null;
        }

        if ($wallet->stripe_customer_id === null || $wallet->stripe_payment_method_id === null) {
            $this->cancelQueuedRow($topup);
            $this->closeIdle($setting);

            return null;
        }

        $topup->forceFill(['submission_started_at' => now()])->save();

        return [
            $topup,
            (string) ($topup->stripe_customer_id ?? $wallet->stripe_customer_id),
            (string) $wallet->stripe_payment_method_id,
        ];
    }

    private function authorize(BillingTopup $topup): bool
    {
        return DB::transaction(function () use ($topup): bool {
            $wallet = $this->wallets->lockOrCreate((string) $topup->company_id);
            $setting = BillingAutoRechargeSetting::query()
                ->where('company_id', $topup->company_id)
                ->lockForUpdate()
                ->first();
            $locked = BillingTopup::query()->whereKey($topup->getKey())->lockForUpdate()->first();

            if ($locked === null) {
                return false;
            }

            if ((string) $locked->status === BillingTopup::STATUS_SUBMITTING) {
                return true;
            }

            if ((string) $locked->status !== BillingTopup::STATUS_QUEUED
                || $locked->stripe_payment_intent_id !== null
                || $locked->stripe_checkout_session_id !== null) {
                return false;
            }

            $denial = $this->authorizationDenial($wallet, $setting, $locked);

            if ($denial !== null) {
                $this->cancelQueuedRow($locked);

                if ($setting !== null
                    && $setting->enabled
                    && in_array($denial, ['financial_review_required', 'payment_method_unavailable', 'tax_calculation_missing', 'threshold_recovered'], true)) {
                    $this->closeIdle($setting);
                }

                return false;
            }

            assert($setting instanceof BillingAutoRechargeSetting);

            $locked->forceFill(['status' => BillingTopup::STATUS_SUBMITTING])->save();
            $setting->forceFill([
                'state' => BillingAutoRechargeSetting::STATE_SUBMITTING,
                'armed' => false,
                'armed_at' => null,
            ])->save();

            return true;
        });
    }

    private function authorizationDenial(
        BillingWallet $wallet,
        ?BillingAutoRechargeSetting $setting,
        BillingTopup $topup,
    ): ?string {
        if ($setting === null || ! $setting->enabled) {
            return 'disabled';
        }

        if ((string) $setting->state !== BillingAutoRechargeSetting::STATE_ARMED || ! $setting->armed) {
            return 'not_armed';
        }

        if (! $this->snapshotIsCurrent($topup, $setting)) {
            return 'snapshot_changed';
        }

        if ($this->wallets->requiresFinancialReview($wallet)) {
            return 'financial_review_required';
        }

        if ($wallet->stripe_customer_id === null
            || $wallet->stripe_payment_method_id === null
            || ($topup->stripe_customer_id !== null && $topup->stripe_customer_id !== $wallet->stripe_customer_id)) {
            return 'payment_method_unavailable';
        }

        if (! is_string($topup->tax_calculation_ref)
            || $topup->tax_calculation_ref === ''
            || $topup->total_minor === null) {
            return 'tax_calculation_missing';
        }

        $posted = Money::fromDecimal((string) $wallet->balance_amount);
        $threshold = Money::fromDecimal((string) $topup->auto_recharge_threshold);

        return $posted->compare($threshold) < 0 ? null : 'threshold_recovered';
    }

    private function snapshotIsCurrent(BillingTopup $topup, BillingAutoRechargeSetting $setting): bool
    {
        return $topup->auto_recharge_config_version !== null
            && (int) $topup->auto_recharge_config_version === (int) $setting->config_version
            && is_string($topup->auto_recharge_episode_id)
            && $topup->auto_recharge_episode_id !== ''
            && $topup->auto_recharge_episode_id === $setting->episode_id
            && is_string($topup->consent_version)
            && $topup->consent_version !== ''
            && $topup->consent_version === $setting->consent_version;
    }

    private function cancelQueuedLocked(string $companyId): int
    {
        $topups = BillingTopup::query()
            ->where('company_id', $companyId)
            ->where('funding_source', 'automatic')
            ->where('status', BillingTopup::STATUS_QUEUED)
            ->whereNull('stripe_checkout_session_id')
            ->whereNull('stripe_payment_intent_id')
            ->lockForUpdate()
            ->get();

        $cancelled = 0;

        foreach ($topups as $topup) {
            if (! PaymentStateMachine::canCancelQueued($topup)) {
                continue;
            }

            $topup->forceFill(['status' => BillingTopup::STATUS_CANCELLED])->save();
            $cancelled++;
        }

        return $cancelled;
    }

    private function cancelQueuedRow(BillingTopup $topup): void
    {
        if (PaymentStateMachine::canCancelQueued($topup)) {
            $topup->forceFill(['status' => BillingTopup::STATUS_CANCELLED])->save();
        }
    }

    private function calculateTax(BillingTopup $topup, string $customerId): TaxCalculationData
    {
        $calculation = TaxCalculationData::fromArray($this->stripe->createTaxCalculation([
            'currency' => strtolower((string) $topup->currency),
            'customer' => $customerId,
            'line_items' => [[
                'amount' => (int) $topup->subtotal_minor,
                'quantity' => 1,
                'reference' => (string) $topup->getKey(),
                'tax_behavior' => $this->payments->autoRechargeTaxBehavior(),
                'tax_code' => $this->payments->taxCode(),
            ]],
        ], 'billing_auto_tax:'.$topup->getKey()));

        if ($calculation->id === '') {
            throw new BillingException('billing_stripe_invalid_response', 502);
        }

        if ($calculation->currency !== 'EUR'
            || $calculation->amountTotal !== (int) $topup->subtotal_minor + $calculation->taxAmount) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        return $calculation;
    }

    private function persistTax(BillingTopup $topup, TaxCalculationData $tax): void
    {
        DB::transaction(function () use ($topup, $tax): void {
            $this->wallets->lockOrCreate((string) $topup->company_id);
            $locked = BillingTopup::query()->whereKey($topup->getKey())->lockForUpdate()->first();

            if ($locked === null || ! in_array((string) $locked->status, [
                BillingTopup::STATUS_QUEUED,
                BillingTopup::STATUS_SUBMITTING,
            ], true)) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            if ($locked->tax_calculation_ref !== null && $locked->tax_calculation_ref !== $tax->id) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            if ($locked->tax_minor !== null
                && ((int) $locked->tax_minor !== $tax->taxAmount || (int) $locked->total_minor !== $tax->amountTotal)) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            $locked->forceFill([
                'tax_amount' => Money::fromMinorUnits($tax->taxAmount)->toDecimalString(),
                'tax_minor' => $tax->taxAmount,
                'total_amount' => Money::fromMinorUnits($tax->amountTotal)->toDecimalString(),
                'total_minor' => $tax->amountTotal,
                'tax_calculation_ref' => $locked->tax_calculation_ref ?? $tax->id,
                'tax_status' => $tax->taxabilityReason ?? 'stripe_tax_calculated',
                'tax_policy_version' => $locked->tax_policy_version ?? $this->payments->version(),
            ])->save();
        });
    }

    private function recordIntent(BillingTopup $topup, PaymentIntentData $intent): void
    {
        DB::transaction(function () use ($topup, $intent): void {
            $this->wallets->lockOrCreate((string) $topup->company_id);
            $locked = BillingTopup::query()->whereKey($topup->getKey())->lockForUpdate()->first();

            if ($locked === null) {
                throw new BillingException('billing_topup_not_found', 404);
            }

            if ($locked->stripe_payment_intent_id !== null) {
                if ($locked->stripe_payment_intent_id !== $intent->id) {
                    throw new BillingException('billing_topup_conflict', 409);
                }

                return;
            }

            if ((string) $locked->status !== BillingTopup::STATUS_SUBMITTING) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            $locked->forceFill([
                'stripe_payment_intent_id' => $intent->id,
                'stripe_customer_id' => $locked->stripe_customer_id ?? $intent->customerId,
                'stripe_livemode' => $intent->livemode,
                'status' => BillingTopup::STATUS_PROCESSING,
            ])->save();
        });
    }

    private function hasTaxSnapshot(BillingTopup $topup): bool
    {
        return $topup->tax_minor !== null
            && $topup->total_minor !== null
            && is_string($topup->tax_calculation_ref)
            && $topup->tax_calculation_ref !== '';
    }

    private function failureStatus(BillingTopup $topup): string
    {
        return (string) $topup->status === BillingTopup::STATUS_SUBMITTING
            ? BillingTopup::STATUS_UNKNOWN
            : BillingTopup::STATUS_CANCELLED;
    }

    private function closeIdle(BillingAutoRechargeSetting $setting): void
    {
        if (! $setting->enabled || (string) $setting->state === BillingAutoRechargeSetting::STATE_DISABLED) {
            return;
        }

        $setting->forceFill([
            'state' => BillingAutoRechargeSetting::STATE_IDLE,
            'armed' => false,
            'armed_at' => null,
            'episode_closed_at' => $setting->episode_closed_at ?? now(),
        ])->save();
    }
}
