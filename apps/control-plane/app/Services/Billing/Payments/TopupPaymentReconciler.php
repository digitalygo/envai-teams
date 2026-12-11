<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Models\BillingTopup;
use App\Models\BillingWallet;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\BillingWalletService;
use App\Services\Billing\Data\TopupSnapshot;
use App\Services\Billing\Data\VerifiedTopup;
use App\Services\Billing\Money;
use App\Services\Billing\Payments\Data\CheckoutSessionData;
use App\Services\Billing\Payments\Data\PaymentIntentData;
use Illuminate\Support\Facades\DB;

final class TopupPaymentReconciler
{
    public function __construct(
        private readonly BillingConfig $billing,
        private readonly BillingLedger $ledger,
        private readonly BillingWalletService $wallets,
        private readonly AutoRechargeStateWriter $autoRecharge,
    ) {}

    public function creditFromCheckout(BillingTopup $topup, CheckoutSessionData $session): TopupSnapshot
    {
        $this->assertLivemode($session->livemode);
        $this->assertCurrency($session->currency);
        $this->assertMetadata($topup, $session->metadata);
        $this->assertCustomer($topup, $session->customerId);
        $this->assertSessionMode($session);

        if ($session->paymentStatus !== 'paid') {
            throw new BillingException('billing_topup_not_paid', 409);
        }

        return $this->persistAndCredit(
            $topup,
            $session->amountSubtotal,
            $session->amountTax,
            $session->amountTotal,
            $session->paymentIntentId,
            $session->id,
            $session->customerId,
            $session->livemode,
            'stripe_tax_calculated',
        );
    }

    public function creditFromPaymentIntent(BillingTopup $topup, PaymentIntentData $intent): TopupSnapshot
    {
        $this->assertLivemode($intent->livemode);
        $this->assertCurrency($intent->currency);
        $this->assertMetadata($topup, $intent->metadata);
        $this->assertCustomer($topup, $intent->customerId);

        if ($intent->status !== 'succeeded' || $intent->amountReceived < $intent->amount) {
            throw new BillingException('billing_topup_not_paid', 409);
        }

        if ($topup->total_minor !== null && $topup->tax_minor !== null) {
            if ($intent->amount !== (int) $topup->total_minor) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            $subtotalMinor = (int) $topup->subtotal_minor;
            $taxMinor = (int) $topup->tax_minor;
            $totalMinor = (int) $topup->total_minor;
        } else {
            $subtotalMinor = $intent->subtotalMinor();
            $taxMinor = $intent->amountTax;
            $totalMinor = $intent->amount;
        }

        return $this->persistAndCredit(
            $topup,
            $subtotalMinor,
            $taxMinor,
            $totalMinor,
            $intent->id,
            null,
            $intent->customerId,
            $intent->livemode,
            'stripe_tax_calculated',
        );
    }

    public function markStatus(BillingTopup $topup, string $status, string $reason): void
    {
        DB::transaction(function () use ($topup, $status): void {
            $this->wallets->lockOrCreate((string) $topup->company_id);
            $locked = BillingTopup::query()->whereKey($topup->getKey())->lockForUpdate()->first();

            if ($locked === null) {
                throw new BillingException('billing_topup_not_found', 404);
            }

            if ($locked->credited_at !== null || $locked->reversed_at !== null) {
                return;
            }

            if (! in_array($status, [
                BillingTopup::STATUS_SUBMITTING,
                BillingTopup::STATUS_PENDING,
                BillingTopup::STATUS_REQUIRES_ACTION,
                BillingTopup::STATUS_PROCESSING,
                BillingTopup::STATUS_UNKNOWN,
                BillingTopup::STATUS_CANCELLED,
                BillingTopup::STATUS_FAILED,
                BillingTopup::STATUS_EXPIRED,
            ], true)) {
                throw new BillingException('billing_topup_invalid_status', 409);
            }

            if (($status === BillingTopup::STATUS_PROCESSING || $status === BillingTopup::STATUS_REQUIRES_ACTION)
                && $locked->stripe_checkout_session_id === null
                && $locked->stripe_payment_intent_id === null) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            $locked->forceFill([
                'status' => $status,
            ])->save();

            if ((string) $locked->funding_source === 'automatic') {
                match ($status) {
                    BillingTopup::STATUS_UNKNOWN => $this->autoRecharge->unknown((string) $locked->company_id),
                    BillingTopup::STATUS_PROCESSING, BillingTopup::STATUS_REQUIRES_ACTION => $this->autoRecharge->pending((string) $locked->company_id),
                    default => $this->autoRecharge->failed((string) $locked->company_id),
                };
            }
        });
    }

    public function reverseFull(BillingTopup $topup, string $objectId, string $reason): TopupSnapshot
    {
        if ($topup->credited_at === null) {
            throw new BillingException('billing_topup_not_credited', 409);
        }

        return $this->ledger->reverseTopup(
            (string) $topup->getKey(),
            'billing_reversal:'.$objectId,
            $reason,
        );
    }

    private function persistAndCredit(
        BillingTopup $topup,
        int $subtotalMinor,
        int $taxMinor,
        int $totalMinor,
        ?string $paymentIntentId,
        ?string $checkoutSessionId,
        ?string $customerId,
        bool $livemode,
        string $taxStatus,
    ): TopupSnapshot {
        if ($subtotalMinor <= 0 || $taxMinor < 0 || $totalMinor !== $subtotalMinor + $taxMinor) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        return DB::transaction(function () use (
            $topup,
            $subtotalMinor,
            $taxMinor,
            $totalMinor,
            $paymentIntentId,
            $checkoutSessionId,
            $customerId,
            $livemode,
            $taxStatus,
        ): TopupSnapshot {
            $this->wallets->lockOrCreate((string) $topup->company_id);
            $locked = BillingTopup::query()->whereKey($topup->getKey())->lockForUpdate()->first();

            if ($locked === null) {
                throw new BillingException('billing_topup_not_found', 404);
            }

            if ((string) $locked->company_id !== (string) $topup->company_id) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            if (! PaymentStateMachine::canApplyCredit((string) $locked->status)) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            if ((int) $locked->subtotal_minor !== $subtotalMinor) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            if ($locked->total_minor !== null && (int) $locked->total_minor !== $totalMinor) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            if ($paymentIntentId !== null
                && $locked->stripe_payment_intent_id !== null
                && (string) $locked->stripe_payment_intent_id !== $paymentIntentId) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            if ($checkoutSessionId !== null
                && $locked->stripe_checkout_session_id !== null
                && (string) $locked->stripe_checkout_session_id !== $checkoutSessionId) {
                throw new BillingException('billing_topup_conflict', 409);
            }

            if ($locked->credited_at !== null) {
                return TopupSnapshot::fromModel($locked);
            }

            $locked->forceFill([
                'tax_amount' => $this->minorToDecimal($taxMinor),
                'tax_minor' => $taxMinor,
                'total_amount' => $this->minorToDecimal($totalMinor),
                'total_minor' => $totalMinor,
                'tax_status' => $taxStatus,
                'tax_policy_version' => $locked->tax_policy_version ?? config('billing_payments.version'),
                'stripe_payment_intent_id' => $locked->stripe_payment_intent_id ?? $paymentIntentId,
                'stripe_checkout_session_id' => $locked->stripe_checkout_session_id ?? $checkoutSessionId,
                'stripe_customer_id' => $locked->stripe_customer_id ?? $customerId,
                'stripe_livemode' => $livemode,
            ])->save();

            $verified = new VerifiedTopup(
                (string) $locked->company_id,
                (string) $locked->currency,
                $this->decimal($locked->credit_amount),
                $this->decimal($locked->fee_amount),
                $this->decimal($locked->subtotal_amount),
                $this->minorToDecimal($taxMinor),
                $this->minorToDecimal($totalMinor),
                (int) $locked->credit_minor,
                (int) $locked->fee_minor,
                (int) $locked->subtotal_minor,
                $taxMinor,
                $totalMinor,
                (int) $locked->fee_bps,
                (string) $locked->fee_policy_version,
                $locked->tax_policy_version,
                (string) $locked->tax_status,
                $locked->stripe_checkout_session_id,
                $locked->stripe_payment_intent_id,
                $locked->stripe_customer_id,
                $locked->stripe_livemode,
                (string) $locked->idempotency_key,
                $locked->created_by_user_id,
                $locked->auto_recharge_setting_id,
                (string) $locked->funding_source,
                $locked->consent_version,
            );

            $snapshot = $this->ledger->creditTopup($verified);

            if ((string) $locked->funding_source === 'automatic') {
                $this->autoRecharge->settled((string) $locked->company_id);
            }

            return $snapshot;
        });
    }

    private function assertSessionMode(CheckoutSessionData $session): void
    {
        if ($session->mode !== 'payment') {
            throw new BillingException('billing_topup_conflict', 409);
        }
    }

    private function assertLivemode(bool $livemode): void
    {
        if ($livemode !== $this->billing->stripeLivemode()) {
            throw new BillingException('billing_topup_mode_mismatch', 409);
        }
    }

    private function assertCurrency(string $currency): void
    {
        if ($currency !== BillingConfig::CURRENCY) {
            throw new BillingException('billing_invalid_currency', 422);
        }
    }

    private function assertMetadata(BillingTopup $topup, array $metadata): void
    {
        $topupId = $metadata['topup_id'] ?? null;
        $companyId = $metadata['company_id'] ?? null;

        if ($topupId !== null && $topupId !== (string) $topup->getKey()) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        if ($companyId !== null && $companyId !== (string) $topup->company_id) {
            throw new BillingException('billing_topup_conflict', 409);
        }
    }

    private function assertCustomer(BillingTopup $topup, ?string $customerId): void
    {
        if ($customerId === null || $customerId === '') {
            throw new BillingException('billing_topup_customer_missing', 409);
        }

        if ($topup->stripe_customer_id !== null && $topup->stripe_customer_id !== $customerId) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        $wallet = BillingWallet::query()->where('company_id', $topup->company_id)->first();

        if ($wallet === null || $wallet->stripe_customer_id === null || $wallet->stripe_customer_id !== $customerId) {
            throw new BillingException('billing_topup_customer_mismatch', 409);
        }
    }

    private function decimal(mixed $value): string
    {
        return Money::fromDecimal((string) $value)->toDecimalString();
    }

    private function minorToDecimal(int $minor): string
    {
        return Money::fromMinorUnits($minor)->toDecimalString();
    }
}
