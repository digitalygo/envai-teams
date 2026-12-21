<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\User;
use App\Services\Billing\Data\AdmissionSnapshot;
use App\Services\Billing\Data\AutoRechargeSnapshot;
use App\Services\Billing\Data\MediaPurgeResult;
use App\Services\Billing\Data\NoticeRequest;
use App\Services\Billing\Data\NoticeSnapshot;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSnapshot;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Data\ResetSchedule;
use App\Services\Billing\Data\SettlementResult;
use App\Services\Billing\Data\SpendLimitSnapshot;
use App\Services\Billing\Data\TopupQuote;
use App\Services\Billing\Data\TopupSnapshot;
use App\Services\Billing\Data\VerifiedTopup;
use App\Services\Billing\Data\WalletSnapshot;
use Illuminate\Support\Facades\Log;

final class BillingLedger
{
    public function __construct(
        private readonly BillingWalletService $wallets,
        private readonly SpendLimitService $limits,
        private readonly BillingReservationService $reservations,
        private readonly BillingTopupService $topups,
        private readonly BillingNoticeService $notices,
        private readonly AutoRechargeService $autoRecharge,
        private readonly TopupPricing $pricing,
    ) {}

    public function walletSnapshot(string $companyId): WalletSnapshot
    {
        return $this->wallets->snapshot($companyId, $this->autoRecharge->snapshot($companyId));
    }

    public function autoRechargeSnapshot(string $companyId): AutoRechargeSnapshot
    {
        return $this->autoRecharge->snapshot($companyId);
    }

    public function getLimit(string $projectId, ?string $apiKeyId = null, ?User $viewer = null): SpendLimitSnapshot
    {
        return $this->limits->snapshot($projectId, $apiKeyId, $viewer);
    }

    public function setLimit(
        string $projectId,
        ?string $apiKeyId,
        ?string $amount,
        ?ResetSchedule $reset,
        User $actor,
    ): SpendLimitSnapshot {
        return $this->limits->setLimit($projectId, $apiKeyId, $amount, $reset, $actor);
    }

    public function checkAdmission(
        ReservationContext $context,
        ReservationSource $source,
        ?string $maxAmountEUR = null,
    ): AdmissionSnapshot {
        return $this->reservations->checkAdmission($context, $source, $maxAmountEUR);
    }

    public function checkContextAdmission(ReservationContext $context, ?string $maxAmountEUR = null): AdmissionSnapshot
    {
        return $this->reservations->checkContextAdmission($context, $maxAmountEUR);
    }

    public function reserve(
        ReservationContext $context,
        ReservationSource $source,
        string $maxAmountEUR,
        ?string $idempotencyKey = null,
    ): ReservationSnapshot {
        return $this->reservations->reserve($context, $source, $maxAmountEUR, $idempotencyKey);
    }

    public function admitMistralOcr(
        ReservationContext $context,
        ReservationSource $source,
        ?string $idempotencyKey = null,
    ): ReservationSnapshot {
        return $this->reservations->admitMistralOcr($context, $source, $idempotencyKey);
    }

    public function admitProtectedTurnMistralOcr(
        ReservationContext $context,
        ReservationSource $source,
        ?string $idempotencyKey = null,
    ): ReservationSnapshot {
        return $this->reservations->admitProtectedTurnMistralOcr($context, $source, $idempotencyKey);
    }

    public function recheckMistralOcrAdmission(
        ReservationContext $context,
        ReservationSource $source,
    ): void {
        $this->reservations->recheckMistralOcrAdmission($context, $source);
    }

    public function settle(
        string $reservationId,
        ?string $actualAmount = null,
        ?string $currency = null,
        ?string $observationId = null,
    ): SettlementResult {
        $result = $this->reservations->settle($reservationId, $actualAmount, $currency, $observationId);

        if ($result->reason === 'missing_pricing') {
            rescue(static function () use ($result): void {
                Log::warning('billing_settlement_pending', [
                    'reason' => $result->reason,
                    'reservation_id' => $result->reservation->id,
                ]);
            }, report: false);
        }

        return $result;
    }

    public function release(string $reservationId, string $reason): ReservationSnapshot
    {
        return $this->reservations->release($reservationId, $reason);
    }

    public function quoteTopup(string $creditAmount): TopupQuote
    {
        return $this->pricing->quote($creditAmount);
    }

    public function creditTopup(VerifiedTopup $verified): TopupSnapshot
    {
        return $this->topups->credit($verified);
    }

    public function reverseTopup(string $topupId, string $idempotencyKey, string $reason): TopupSnapshot
    {
        return $this->topups->reverse($topupId, $idempotencyKey, $reason);
    }

    public function recordNotice(NoticeRequest $request): NoticeSnapshot
    {
        return $this->notices->record($request);
    }

    public function markNoticeDispatched(string $noticeId): NoticeSnapshot
    {
        return $this->notices->markDispatched($noticeId);
    }

    public function markNoticeFailed(string $noticeId, string $errorCode): NoticeSnapshot
    {
        return $this->notices->markFailed($noticeId, $errorCode);
    }

    public function updateAutoRecharge(
        string $companyId,
        bool $enabled,
        ?string $amount,
        ?string $threshold,
        ?string $consentVersion,
        User $actor,
    ): AutoRechargeSnapshot {
        return $this->autoRecharge->update($companyId, $enabled, $amount, $threshold, $consentVersion, $actor);
    }

    public function absorbMediaGeneration(string $generationId, string $reason = 'media_purge'): MediaPurgeResult
    {
        return $this->reservations->absorbMediaGeneration($generationId, $reason);
    }
}
