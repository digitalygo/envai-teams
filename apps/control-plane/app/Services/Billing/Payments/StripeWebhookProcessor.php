<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Jobs\ProcessStripeWebhookJob;
use App\Models\BillingAutoRechargeSetting;
use App\Models\BillingTopup;
use App\Models\BillingWebhookReceipt;
use App\Models\Company;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingWalletService;
use App\Services\Billing\Payments\Data\CheckoutSessionData;
use App\Services\Billing\Payments\Data\PaymentIntentData;
use App\Services\Billing\Payments\Data\SetupIntentData;
use Illuminate\Support\Facades\DB;

final class StripeWebhookProcessor
{
    public function __construct(
        private readonly BillingConfig $billing,
        private readonly BillingPaymentsConfig $payments,
        private readonly StripeApi $stripe,
        private readonly TopupPaymentReconciler $reconciler,
        private readonly CompanyStripeCustomer $customers,
        private readonly BillingWalletService $wallets,
    ) {}

    public function process(string $receiptId): void
    {
        $receipt = DB::transaction(function () use ($receiptId): ?BillingWebhookReceipt {
            $receipt = BillingWebhookReceipt::query()->whereKey($receiptId)->lockForUpdate()->first();

            if ($receipt === null || in_array((string) $receipt->state, ['processed', 'ignored', 'processing'], true)) {
                return null;
            }

            $receipt->forceFill([
                'state' => 'processing',
                'attempts' => ((int) $receipt->attempts) + 1,
            ])->save();

            return $receipt;
        });

        if ($receipt === null) {
            return;
        }

        try {
            $outcome = $this->handle($receipt);

            $receipt->forceFill([
                'state' => ($outcome['ignored'] ?? false) === true ? 'ignored' : 'processed',
                'company_id' => $outcome['company_id'] ?? $receipt->company_id,
                'topup_id' => $outcome['topup_id'] ?? $receipt->topup_id,
                'last_error_code' => null,
                'processed_at' => now(),
            ])->save();
        } catch (BillingException $exception) {
            $receipt->forceFill([
                'state' => 'failed',
                'last_error_code' => $exception->errorCode,
            ])->save();

            if ($exception->status >= 500) {
                throw $exception;
            }
        } catch (\Throwable $exception) {
            $receipt->forceFill([
                'state' => 'failed',
                'last_error_code' => 'billing_webhook_processing_failed',
            ])->save();

            throw $exception;
        }
    }

    public function retryFailed(int $limit): int
    {
        BillingWebhookReceipt::query()
            ->where('state', 'processing')
            ->where('updated_at', '<', now()->subMinutes(10))
            ->update([
                'state' => 'failed',
                'last_error_code' => 'billing_webhook_stale_processing',
            ]);

        $receipts = BillingWebhookReceipt::query()
            ->whereIn('state', ['failed', 'received'])
            ->where('attempts', '<', 10)
            ->orderBy('received_at')
            ->limit(max(1, $limit))
            ->get();

        foreach ($receipts as $receipt) {
            ProcessStripeWebhookJob::dispatch((string) $receipt->getKey())
                ->onQueue($this->payments->queue());
        }

        return $receipts->count();
    }

    private function handle(BillingWebhookReceipt $receipt): array
    {
        return match ((string) $receipt->event_type) {
            'checkout.session.completed',
            'checkout.session.async_payment_succeeded',
            'checkout.session.async_payment_failed',
            'checkout.session.expired' => $this->handleCheckoutSession($receipt),
            'payment_intent.succeeded',
            'payment_intent.processing',
            'payment_intent.requires_action',
            'payment_intent.payment_failed',
            'payment_intent.canceled' => $this->handlePaymentIntent($receipt),
            'charge.refunded' => $this->handleChargeRefunded($receipt),
            'refund.updated' => $this->handleRefundUpdated($receipt),
            'charge.dispute.closed' => $this->handleDisputeClosed($receipt),
            default => ['ignored' => true],
        };
    }

    private function handleCheckoutSession(BillingWebhookReceipt $receipt): array
    {
        $sessionId = $this->objectId($receipt);
        $session = CheckoutSessionData::fromArray($this->stripe->retrieveCheckoutSession($sessionId));

        if ($session->mode === 'setup') {
            return $this->handleSetupSession($session);
        }

        if ($session->mode !== 'payment') {
            return ['ignored' => true];
        }

        if ($session->livemode !== $this->billing->stripeLivemode()) {
            throw new BillingException('billing_topup_mode_mismatch', 409);
        }

        $topup = $this->findTopup($session->metadata, $session->id, $session->paymentIntentId);

        if ((string) $receipt->event_type === 'checkout.session.expired') {
            $this->reconciler->markStatus($topup, PaymentStateMachine::checkoutExpiredStatus(), 'checkout_expired');

            return $this->topupOutcome($topup);
        }

        if ((string) $receipt->event_type === 'checkout.session.async_payment_failed') {
            $this->reconciler->markStatus($topup, PaymentStateMachine::checkoutAsyncFailedStatus(), 'async_payment_failed');

            return $this->topupOutcome($topup);
        }

        if ($session->paymentStatus === 'paid') {
            $this->reconciler->creditFromCheckout($topup, $session);

            return $this->topupOutcome($topup);
        }

        if ($session->paymentStatus === 'unpaid') {
            $this->reconciler->markStatus($topup, BillingTopup::STATUS_PROCESSING, 'checkout_unpaid');

            return $this->topupOutcome($topup);
        }

        $this->reconciler->markStatus($topup, BillingTopup::STATUS_CANCELLED, 'payment_not_required');

        throw new BillingException('billing_payment_not_required', 409);
    }

    private function handlePaymentIntent(BillingWebhookReceipt $receipt): array
    {
        $intent = PaymentIntentData::fromArray($this->stripe->retrievePaymentIntent($this->objectId($receipt)));

        if ($intent->livemode !== $this->billing->stripeLivemode()) {
            throw new BillingException('billing_topup_mode_mismatch', 409);
        }

        $topup = $this->findTopup($intent->metadata, null, $intent->id);

        if ($intent->status === 'succeeded') {
            $this->reconciler->creditFromPaymentIntent($topup, $intent);

            return $this->topupOutcome($topup);
        }

        $status = match ($intent->status) {
            'processing' => BillingTopup::STATUS_PROCESSING,
            'requires_action' => BillingTopup::STATUS_REQUIRES_ACTION,
            'requires_payment_method', 'requires_confirmation', 'requires_capture' => PaymentStateMachine::paymentFailedStatus(),
            'canceled' => PaymentStateMachine::paymentCanceledStatus(),
            default => null,
        };

        if ($status === null) {
            return ['ignored' => true];
        }

        $this->reconciler->markStatus($topup, $status, 'payment_intent_'.$intent->status);

        return $this->topupOutcome($topup);
    }

    private function handleSetupSession(CheckoutSessionData $session): array
    {
        if ((string) $session->status !== 'complete' || $session->setupIntentId === null) {
            return ['ignored' => true];
        }

        $intent = SetupIntentData::fromArray($this->stripe->retrieveSetupIntent($session->setupIntentId));
        $companyId = $session->metadata['company_id'] ?? $intent->metadata['company_id'] ?? null;
        $setupId = $session->metadata['setup_id'] ?? $intent->metadata['setup_id'] ?? null;

        if (! is_string($companyId) || $companyId === '' || $intent->status !== 'succeeded' || $intent->paymentMethodId === null) {
            return ['ignored' => true];
        }

        if ($intent->livemode !== $this->billing->stripeLivemode()) {
            throw new BillingException('billing_topup_mode_mismatch', 409);
        }

        $company = Company::query()->whereKey($companyId)->first();

        if ($company === null) {
            throw new BillingException('billing_company_not_found', 404);
        }

        DB::transaction(function () use ($companyId, $session, $intent, $setupId): void {
            $wallet = $this->wallets->lockOrCreate($companyId);

            if (! $this->customers->matches($wallet, $intent->customerId)) {
                throw new BillingException('billing_topup_customer_mismatch', 409);
            }

            $wallet->forceFill([
                'stripe_payment_method_id' => $intent->paymentMethodId,
                'payment_method_configured_at' => now(),
            ])->save();

            BillingAutoRechargeSetting::query()
                ->where('company_id', $companyId)
                ->lockForUpdate()
                ->first()
                ?->forceFill(['stripe_payment_method_id' => $intent->paymentMethodId])
                ->save();

            if (is_string($setupId) && $setupId !== '') {
                BillingWebhookReceipt::query()
                    ->where('event_id', 'billing_setup:'.$setupId)
                    ->update([
                        'object_id' => $session->id,
                        'company_id' => $companyId,
                        'livemode' => $intent->livemode,
                        'processed_at' => now(),
                    ]);
            }
        });

        return ['company_id' => $companyId];
    }

    private function handleChargeRefunded(BillingWebhookReceipt $receipt): array
    {
        $charge = $this->stripe->retrieveCharge($this->objectId($receipt));
        $this->assertLivemode($charge);
        $paymentIntentId = StripePayload::id($charge['payment_intent'] ?? null);

        if ($paymentIntentId === null) {
            return ['ignored' => true];
        }

        $topup = BillingTopup::query()->where('stripe_payment_intent_id', $paymentIntentId)->first();

        if ($topup === null) {
            return ['ignored' => true];
        }

        $this->assertChargeCurrency($charge, $topup);

        $amount = StripePayload::int($charge, 'amount') ?? 0;
        $refundedAmount = StripePayload::int($charge, 'amount_refunded') ?? 0;
        $refunded = StripePayload::bool($charge, 'refunded');

        if ($refunded && $refundedAmount >= $amount && $amount === (int) $topup->total_minor) {
            $this->reconciler->reverseFull($topup, (string) $receipt->object_id, 'refund');

            return $this->topupOutcome($topup);
        }

        $this->wallets->requireFinancialReview(
            (string) $topup->company_id,
            $refundedAmount > 0 && $amount === (int) $topup->total_minor ? 'refund_partial' : 'refund_mismatch',
        );

        return $this->topupOutcome($topup);
    }

    private function handleRefundUpdated(BillingWebhookReceipt $receipt): array
    {
        $refund = $this->stripe->retrieveRefund($this->objectId($receipt));
        $this->assertLivemode($refund);

        if (StripePayload::string($refund, 'status') !== 'succeeded') {
            return ['ignored' => true];
        }

        $paymentIntentId = StripePayload::id($refund['payment_intent'] ?? null);

        if ($paymentIntentId === null) {
            $chargeId = StripePayload::id($refund['charge'] ?? null);

            if ($chargeId !== null) {
                $charge = $this->stripe->retrieveCharge($chargeId);
                $paymentIntentId = StripePayload::id($charge['payment_intent'] ?? null);
            }
        }

        if ($paymentIntentId === null) {
            return ['ignored' => true];
        }

        $topup = BillingTopup::query()->where('stripe_payment_intent_id', $paymentIntentId)->first();

        if ($topup === null) {
            return ['ignored' => true];
        }

        if ((StripePayload::int($refund, 'amount') ?? 0) !== (int) $topup->total_minor
            || strtoupper((string) ($refund['currency'] ?? '')) !== (string) $topup->currency) {
            $this->wallets->requireFinancialReview((string) $topup->company_id, 'refund_partial');

            return $this->topupOutcome($topup);
        }

        $this->reconciler->reverseFull($topup, (string) $receipt->object_id, 'refund');

        return $this->topupOutcome($topup);
    }

    private function handleDisputeClosed(BillingWebhookReceipt $receipt): array
    {
        $dispute = $this->stripe->retrieveDispute($this->objectId($receipt));
        $this->assertLivemode($dispute);

        if (StripePayload::string($dispute, 'status') !== 'lost') {
            return ['ignored' => true];
        }

        $chargeId = StripePayload::id($dispute['charge'] ?? null);

        if ($chargeId === null) {
            return ['ignored' => true];
        }

        $charge = $this->stripe->retrieveCharge($chargeId);
        $paymentIntentId = StripePayload::id($charge['payment_intent'] ?? null);

        if ($paymentIntentId === null) {
            return ['ignored' => true];
        }

        $topup = BillingTopup::query()->where('stripe_payment_intent_id', $paymentIntentId)->first();

        if ($topup === null) {
            return ['ignored' => true];
        }

        if ((StripePayload::int($dispute, 'amount') ?? 0) !== (int) $topup->total_minor
            || strtoupper((string) ($dispute['currency'] ?? '')) !== (string) $topup->currency) {
            $this->wallets->requireFinancialReview((string) $topup->company_id, 'dispute_partial');

            return $this->topupOutcome($topup);
        }

        $this->reconciler->reverseFull($topup, (string) $receipt->object_id, 'dispute_lost');

        return $this->topupOutcome($topup);
    }

    private function findTopup(array $metadata, ?string $sessionId, ?string $paymentIntentId): BillingTopup
    {
        $candidates = [];
        $metadataTopupId = $metadata['topup_id'] ?? null;

        if (is_string($metadataTopupId) && $metadataTopupId !== '') {
            $candidates[] = BillingTopup::query()->whereKey($metadataTopupId)->first();
        }

        if ($sessionId !== null && $sessionId !== '') {
            $candidates[] = BillingTopup::query()->where('stripe_checkout_session_id', $sessionId)->first();
        }

        if ($paymentIntentId !== null && $paymentIntentId !== '') {
            $candidates[] = BillingTopup::query()->where('stripe_payment_intent_id', $paymentIntentId)->first();
        }

        $found = array_values(array_filter($candidates, fn (?BillingTopup $topup): bool => $topup !== null));

        if ($found === []) {
            throw new BillingException('billing_topup_not_found', 404);
        }

        $ids = array_unique(array_map(fn (BillingTopup $topup): string => (string) $topup->getKey(), $found));

        if (count($ids) > 1) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        $topup = $found[0];
        $companyId = $metadata['company_id'] ?? null;

        if (is_string($companyId) && $companyId !== '' && $companyId !== (string) $topup->company_id) {
            throw new BillingException('billing_topup_conflict', 409);
        }

        return $topup;
    }

    private function objectId(BillingWebhookReceipt $receipt): string
    {
        $objectId = $receipt->object_id;

        if (! is_string($objectId) || $objectId === '') {
            throw new BillingException('billing_webhook_payload_invalid', 400);
        }

        return $objectId;
    }

    private function assertLivemode(array $object): void
    {
        if (StripePayload::bool($object, 'livemode') !== $this->billing->stripeLivemode()) {
            throw new BillingException('billing_topup_mode_mismatch', 409);
        }
    }

    private function assertChargeCurrency(array $charge, BillingTopup $topup): void
    {
        if (strtoupper((string) ($charge['currency'] ?? '')) !== (string) $topup->currency) {
            throw new BillingException('billing_invalid_currency', 422);
        }
    }

    private function topupOutcome(BillingTopup $topup): array
    {
        return [
            'company_id' => (string) $topup->company_id,
            'topup_id' => (string) $topup->getKey(),
        ];
    }
}
