<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\BillingTopup;
use App\Models\BillingWallet;
use App\Services\Billing\Data\TopupSnapshot;
use App\Services\Billing\Data\VerifiedTopup;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class BillingTopupService
{
    public function __construct(
        private readonly BillingConfig $config,
        private readonly BillingWalletService $wallets,
        private readonly TopupPricing $pricing,
    ) {}

    public function credit(VerifiedTopup $verified): TopupSnapshot
    {
        $this->config->assertCurrency($verified->currency);
        $credit = $this->validatedCredit($verified);
        $fee = $this->validatedFee($verified, $credit);

        if ($verified->stripeLivemode !== null && $verified->stripeLivemode !== $this->config->stripeLivemode()) {
            throw new BillingException('billing_topup_mode_mismatch', 409);
        }

        $existing = $this->findExisting($verified);

        if ($existing !== null && $existing->company_id !== $verified->companyId) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        if ($existing !== null) {
            $this->assertSameTopup($existing, $verified);
        }

        return DB::transaction(function () use ($verified, $credit, $fee): TopupSnapshot {
            $wallet = $this->wallets->lockOrCreate($verified->companyId);
            $existing = $this->findExisting($verified, true);

            if ($existing !== null) {
                if ($existing->company_id !== $verified->companyId) {
                    throw new BillingException('billing_topup_conflict', 409);
                }

                $this->assertSameTopup($existing, $verified);

                if ($existing->credited_at !== null) {
                    return TopupSnapshot::fromModel($existing);
                }

                if (in_array($existing->status, [BillingTopup::STATUS_FAILED, BillingTopup::STATUS_EXPIRED, BillingTopup::STATUS_REVERSED], true)) {
                    throw new BillingException('billing_topup_conflict', 409);
                }

                return $this->postCredit($wallet, $existing, $verified);
            }

            $now = CarbonImmutable::now('UTC');
            $topup = BillingTopup::query()->create([
                'company_id' => $verified->companyId,
                'created_by_user_id' => $verified->createdByUserId,
                'auto_recharge_setting_id' => $verified->autoRechargeSettingId,
                'currency' => BillingConfig::CURRENCY,
                'credit_amount' => $credit->toDecimalString(),
                'fee_amount' => $fee->toDecimalString(),
                'subtotal_amount' => $credit->add($fee)->toDecimalString(),
                'tax_amount' => $verified->taxAmount,
                'total_amount' => $verified->totalAmount,
                'credit_minor' => $verified->creditMinor,
                'fee_minor' => $verified->feeMinor,
                'subtotal_minor' => $verified->subtotalMinor,
                'tax_minor' => $verified->taxMinor,
                'total_minor' => $verified->totalMinor,
                'fee_bps' => $verified->feeBps,
                'fee_policy_version' => $verified->feePolicyVersion,
                'tax_policy_version' => $verified->taxPolicyVersion,
                'tax_status' => $verified->taxStatus,
                'status' => BillingTopup::STATUS_PAID,
                'funding_source' => $verified->fundingSource,
                'stripe_checkout_session_id' => $verified->stripeCheckoutSessionId,
                'stripe_payment_intent_id' => $verified->stripePaymentIntentId,
                'stripe_customer_id' => $verified->stripeCustomerId,
                'stripe_livemode' => $verified->stripeLivemode ?? $this->config->stripeLivemode(),
                'consent_version' => $verified->consentVersion,
                'idempotency_key' => $verified->idempotencyKey,
                'credited_at' => $now,
            ]);

            return $this->postCredit($wallet, $topup, $verified);
        });
    }

    public function reverse(string $topupId, string $idempotencyKey, string $reason): TopupSnapshot
    {
        if (trim($idempotencyKey) === '') {
            throw new BillingException('billing_topup_invalid', 422);
        }

        $topup = BillingTopup::query()->whereKey($topupId)->first();

        if ($topup === null) {
            throw new BillingException('billing_topup_not_found', 404);
        }

        return DB::transaction(function () use ($topup, $reason): TopupSnapshot {
            $wallet = $this->wallets->lockOrCreate((string) $topup->company_id);
            $locked = BillingTopup::query()->whereKey($topup->getKey())->lockForUpdate()->first();

            if ($locked === null) {
                throw new BillingException('billing_topup_not_found', 404);
            }

            if ($locked->reversed_at !== null) {
                return TopupSnapshot::fromModel($locked);
            }

            if ($locked->credited_at === null) {
                throw new BillingException('billing_topup_not_credited', 409);
            }

            $credit = Money::fromDecimal((string) $locked->credit_amount);
            $wallet = $this->wallets->apply($wallet, $credit->negate(), Money::zero());

            $this->wallets->postMovement(
                $wallet,
                'topup_reversal',
                $credit->negate(),
                'topup_reversal:'.$locked->getKey(),
                CarbonImmutable::now('UTC')->toIso8601String(),
                null,
                null,
                null,
                (string) $locked->getKey(),
                null,
                $credit,
                BillingConfig::CURRENCY,
                'billing_topup_reversal',
                (string) $locked->getKey(),
            );

            $locked->forceFill([
                'status' => BillingTopup::STATUS_REVERSED,
                'reversed_at' => CarbonImmutable::now('UTC'),
                'reversal_reason' => $reason,
            ])->save();

            return TopupSnapshot::fromModel($locked->refresh());
        });
    }

    private function postCredit(BillingWallet $wallet, BillingTopup $topup, VerifiedTopup $verified): TopupSnapshot
    {
        $credit = Money::fromDecimal((string) $topup->credit_amount);
        $topup->forceFill([
            'stripe_payment_intent_id' => $topup->stripe_payment_intent_id ?? $verified->stripePaymentIntentId,
            'stripe_checkout_session_id' => $topup->stripe_checkout_session_id ?? $verified->stripeCheckoutSessionId,
            'stripe_customer_id' => $topup->stripe_customer_id ?? $verified->stripeCustomerId,
        ])->save();
        $wallet = $this->wallets->apply($wallet, $credit, Money::zero());

        $this->wallets->postMovement(
            $wallet,
            'topup_credit',
            $credit,
            'topup_credit:'.$topup->getKey(),
            CarbonImmutable::now('UTC')->toIso8601String(),
            null,
            null,
            null,
            (string) $topup->getKey(),
            null,
            $credit,
            BillingConfig::CURRENCY,
            'billing_topup',
            (string) $topup->getKey(),
        );

        if ($topup->credited_at === null) {
            $topup->forceFill([
                'status' => BillingTopup::STATUS_PAID,
                'credited_at' => CarbonImmutable::now('UTC'),
            ])->save();
        }

        return TopupSnapshot::fromModel($topup->refresh());
    }

    private function findExisting(VerifiedTopup $verified, bool $lock = false): ?BillingTopup
    {
        $candidates = [];

        if ($verified->stripePaymentIntentId !== null && $verified->stripePaymentIntentId !== '') {
            $query = BillingTopup::query()->where('stripe_payment_intent_id', $verified->stripePaymentIntentId);
            $candidates[] = ($lock ? $query->lockForUpdate() : $query)->first();
        }

        if ($verified->stripeCheckoutSessionId !== null && $verified->stripeCheckoutSessionId !== '') {
            $query = BillingTopup::query()->where('stripe_checkout_session_id', $verified->stripeCheckoutSessionId);
            $candidates[] = ($lock ? $query->lockForUpdate() : $query)->first();
        }

        $query = BillingTopup::query()
            ->where('company_id', $verified->companyId)
            ->where('idempotency_key', $verified->idempotencyKey);
        $candidates[] = ($lock ? $query->lockForUpdate() : $query)->first();

        $found = array_values(array_filter($candidates, fn (?BillingTopup $topup): bool => $topup !== null));

        if ($found === []) {
            return null;
        }

        $ids = array_unique(array_map(fn (BillingTopup $topup): string => (string) $topup->getKey(), $found));

        if (count($ids) > 1) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        return $found[0];
    }

    private function validatedCredit(VerifiedTopup $verified): Money
    {
        $credit = Money::fromDecimal($verified->creditAmount);

        if (! $credit->isPositive()) {
            throw new BillingException('billing_topup_invalid', 422);
        }

        if ($credit->toMinorUnits($this->config->minorUnitScale()) !== $verified->creditMinor) {
            throw new BillingException('billing_topup_invalid', 422);
        }

        return $credit;
    }

    private function validatedFee(VerifiedTopup $verified, Money $credit): Money
    {
        if ($verified->feeBps < 0 || $verified->feeBps > 10000 || trim($verified->feePolicyVersion) === '' || trim($verified->taxStatus) === '') {
            throw new BillingException('billing_topup_invalid', 422);
        }

        $fee = Money::fromDecimal($verified->feeAmount);

        if ($fee->isNegative() || $fee->toMinorUnits($this->config->minorUnitScale()) !== $verified->feeMinor) {
            throw new BillingException('billing_topup_invalid', 422);
        }

        if ($fee->compare($this->pricing->fee($credit, $verified->feeBps)) !== 0) {
            throw new BillingException('billing_topup_invalid', 422);
        }

        $subtotal = Money::fromDecimal($verified->subtotalAmount);

        if ($subtotal->compare($credit->add($fee)) !== 0 || $subtotal->toMinorUnits($this->config->minorUnitScale()) !== $verified->subtotalMinor) {
            throw new BillingException('billing_topup_invalid', 422);
        }

        if ($verified->taxAmount === null) {
            if ($verified->taxMinor !== null || $verified->totalAmount !== null || $verified->totalMinor !== null) {
                throw new BillingException('billing_topup_invalid', 422);
            }

            return $fee;
        }

        $tax = Money::fromDecimal($verified->taxAmount);

        if ($tax->isNegative() || $verified->taxMinor === null || $tax->toMinorUnits($this->config->minorUnitScale()) !== $verified->taxMinor) {
            throw new BillingException('billing_topup_invalid', 422);
        }

        if ($verified->totalAmount === null || $verified->totalMinor === null) {
            throw new BillingException('billing_topup_invalid', 422);
        }

        $total = Money::fromDecimal($verified->totalAmount);

        if ($total->compare($subtotal->add($tax)) !== 0 || $total->toMinorUnits($this->config->minorUnitScale()) !== $verified->totalMinor) {
            throw new BillingException('billing_topup_invalid', 422);
        }

        return $fee;
    }

    private function assertSameTopup(BillingTopup $topup, VerifiedTopup $verified): void
    {
        $same = $topup->company_id === $verified->companyId
            && Money::fromDecimal((string) $topup->credit_amount)->compare(Money::fromDecimal($verified->creditAmount)) === 0
            && Money::fromDecimal((string) $topup->fee_amount)->compare(Money::fromDecimal($verified->feeAmount)) === 0
            && ($topup->stripe_payment_intent_id === null || $verified->stripePaymentIntentId === null || $topup->stripe_payment_intent_id === $verified->stripePaymentIntentId)
            && ($topup->stripe_checkout_session_id === null || $verified->stripeCheckoutSessionId === null || $topup->stripe_checkout_session_id === $verified->stripeCheckoutSessionId);

        if (! $same) {
            throw new BillingException('billing_topup_conflict', 409);
        }
    }
}
