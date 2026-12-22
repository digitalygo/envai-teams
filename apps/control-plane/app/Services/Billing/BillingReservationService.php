<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\BillingReservation;
use App\Models\BillingSpendLimit;
use App\Models\BillingSpendPeriod;
use App\Models\BillingWallet;
use App\Models\ImageGenerationRequestRecord;
use App\Services\Billing\Data\AdmissionSnapshot;
use App\Services\Billing\Data\MediaPurgeResult;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSnapshot;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Data\SettlementEvidence;
use App\Services\Billing\Data\SettlementResult;
use App\Services\Billing\Data\SourceBinding;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class BillingReservationService
{
    public function __construct(
        private readonly BillingConfig $config,
        private readonly BillingWalletService $wallets,
        private readonly SpendLimitService $limits,
        private readonly SourceBindingValidator $sources,
        private readonly BillingMediaAggregateService $media,
    ) {}

    public function checkAdmission(
        ReservationContext $context,
        ReservationSource $source,
        ?string $maxAmountEUR = null,
    ): AdmissionSnapshot {
        $max = $maxAmountEUR === null ? null : Money::fromDecimal($maxAmountEUR);

        if ($max !== null && ! $max->isPositive()) {
            throw new BillingException('billing_invalid_amount', 422);
        }

        if (! $this->config->enabled()) {
            return new AdmissionSnapshot(false, 'billing_disabled', 'company', Money::zero()->toDecimalString(), null, null);
        }

        $binding = $this->sources->assertReservable($context, $source);

        return $this->admissionDecision($binding->companyId, $binding->projectId, $binding->apiKeyId, $max);
    }

    public function checkContextAdmission(ReservationContext $context, ?string $maxAmountEUR = null): AdmissionSnapshot
    {
        $max = $maxAmountEUR === null ? null : Money::fromDecimal($maxAmountEUR);

        if ($max !== null && ! $max->isPositive()) {
            throw new BillingException('billing_invalid_amount', 422);
        }

        if (! $this->config->enabled()) {
            return new AdmissionSnapshot(false, 'billing_disabled', 'company', Money::zero()->toDecimalString(), null, null);
        }

        $companyId = $this->sources->assertContextBindings($context);

        return $this->admissionDecision($companyId, $context->projectId, $context->apiKeyId, $max);
    }

    private function admissionDecision(string $companyId, string $projectId, string $apiKeyId, ?Money $max): AdmissionSnapshot
    {
        $wallet = BillingWallet::query()->where('company_id', $companyId)->first();
        $available = $wallet === null
            ? Money::zero()
            : Money::fromDecimal((string) $wallet->balance_amount)->subtract(Money::fromDecimal((string) $wallet->reserved_amount));
        $projectRemaining = $this->limits->remaining($projectId, null);
        $apiKeyRemaining = $this->limits->remaining($projectId, $apiKeyId);

        if ($wallet !== null && $this->wallets->requiresFinancialReview($wallet)) {
            return new AdmissionSnapshot(false, 'billing_financial_review_required', 'company', $available->toDecimalString(), null, null);
        }

        if ($max !== null) {
            if ($available->compare($max) < 0) {
                return new AdmissionSnapshot(false, 'billing_wallet_insufficient', 'company', $available->toDecimalString(), $projectRemaining?->toDecimalString(), $apiKeyRemaining?->toDecimalString());
            }

            if ($projectRemaining !== null && $projectRemaining->compare($max) < 0) {
                return new AdmissionSnapshot(false, 'billing_project_limit_reached', 'project', $available->toDecimalString(), $projectRemaining->toDecimalString(), $apiKeyRemaining?->toDecimalString());
            }

            if ($apiKeyRemaining !== null && $apiKeyRemaining->compare($max) < 0) {
                return new AdmissionSnapshot(false, 'billing_api_key_limit_reached', 'api_key', $available->toDecimalString(), $projectRemaining?->toDecimalString(), $apiKeyRemaining->toDecimalString());
            }

            return new AdmissionSnapshot(true, null, null, $available->toDecimalString(), $projectRemaining?->toDecimalString(), $apiKeyRemaining?->toDecimalString());
        }

        if (! $available->isPositive()) {
            return new AdmissionSnapshot(false, 'billing_wallet_insufficient', 'company', $available->toDecimalString(), $projectRemaining?->toDecimalString(), $apiKeyRemaining?->toDecimalString());
        }

        if ($projectRemaining !== null && ! $projectRemaining->isPositive()) {
            return new AdmissionSnapshot(false, 'billing_project_limit_reached', 'project', $available->toDecimalString(), $projectRemaining->toDecimalString(), $apiKeyRemaining?->toDecimalString());
        }

        if ($apiKeyRemaining !== null && ! $apiKeyRemaining->isPositive()) {
            return new AdmissionSnapshot(false, 'billing_api_key_limit_reached', 'api_key', $available->toDecimalString(), $projectRemaining?->toDecimalString(), $apiKeyRemaining->toDecimalString());
        }

        return new AdmissionSnapshot(true, null, null, $available->toDecimalString(), $projectRemaining?->toDecimalString(), $apiKeyRemaining?->toDecimalString());
    }

    public function reserve(
        ReservationContext $context,
        ReservationSource $source,
        string $maxAmountEUR,
        ?string $idempotencyKey = null,
    ): ReservationSnapshot {
        $this->config->assertEnabled();
        $max = Money::fromDecimal($maxAmountEUR);

        if (! $max->isPositive()) {
            throw new BillingException('billing_invalid_amount', 422);
        }

        $key = $idempotencyKey ?? 'reserve:'.$source->kind.':'.$source->sourceId;

        if (trim($key) === '') {
            throw new BillingException('billing_reservation_conflict', 422);
        }

        return DB::transaction(function () use ($context, $source, $max, $key): ReservationSnapshot {
            $binding = $this->sources->assertReservable($context, $source);
            $wallet = $this->wallets->lockOrCreate($binding->companyId);
            $existing = BillingReservation::query()
                ->where('company_id', $binding->companyId)
                ->where('idempotency_key', $key)
                ->first();

            if ($existing !== null) {
                $this->assertSameReservation($existing, $binding, $max);

                return ReservationSnapshot::fromModel($existing);
            }

            if ($this->wallets->requiresFinancialReview($wallet)) {
                throw new BillingException('billing_financial_review_required', 403);
            }

            $bySource = BillingReservation::query()
                ->where('source_kind', $source->kind)
                ->where('source_id', $source->sourceId)
                ->first();

            if ($bySource !== null) {
                throw new BillingException('billing_reservation_conflict', 409);
            }

            $now = CarbonImmutable::now('UTC');
            $projectLimit = $this->limits->lockLimit($binding->projectId, null);
            $apiKeyLimit = $this->limits->lockLimit($binding->projectId, $binding->apiKeyId);
            $projectPeriod = $projectLimit === null ? null : $this->limits->reservationPeriod($projectLimit, $now);
            $apiKeyPeriod = $apiKeyLimit === null ? null : $this->limits->reservationPeriod($apiKeyLimit, $now);

            if ($this->wallets->available($wallet)->compare($max) < 0) {
                throw new BillingException('billing_wallet_insufficient', 402);
            }

            if ($projectLimit !== null && $projectPeriod !== null) {
                $this->limits->assertCapacity($projectLimit, $projectPeriod, $max, 'project');
            }

            if ($apiKeyLimit !== null && $apiKeyPeriod !== null) {
                $this->limits->assertCapacity($apiKeyLimit, $apiKeyPeriod, $max, 'api_key');
            }

            $reservation = $this->createReservation(
                $binding,
                $source,
                $key,
                $max->toDecimalString(),
                BillingReservation::ADMISSION_MODE_RESERVED,
                $projectPeriod,
                $apiKeyPeriod,
                $now,
            );

            $this->wallets->apply($wallet, Money::zero(), $max);

            if ($projectPeriod !== null) {
                $this->limits->hold($projectPeriod, $max);
            }

            if ($apiKeyPeriod !== null) {
                $this->limits->hold($apiKeyPeriod, $max);
            }

            return ReservationSnapshot::fromModel($reservation);
        });
    }

    public function admitMistralOcr(
        ReservationContext $context,
        ReservationSource $source,
        ?string $idempotencyKey = null,
    ): ReservationSnapshot {
        $this->config->assertEnabled();
        $key = $idempotencyKey ?? 'reserve:'.$source->kind.':'.$source->sourceId;

        if (trim($key) === '') {
            throw new BillingException('billing_reservation_conflict', 422);
        }

        return DB::transaction(function () use ($context, $source, $key): ReservationSnapshot {
            $binding = $this->sources->assertMistralOcrAdmission($context, $source);
            $wallet = $this->wallets->lockOrCreate($binding->companyId);
            $existing = $this->replayMistralOcrReservation($binding, $source, $key);

            if ($existing !== null) {
                return ReservationSnapshot::fromModel($existing);
            }

            $now = CarbonImmutable::now('UTC');
            $projectLimit = $this->limits->lockLimit($binding->projectId, null);
            $apiKeyLimit = $this->limits->lockLimit($binding->projectId, $binding->apiKeyId);
            $projectPeriod = $projectLimit === null ? null : $this->limits->reservationPeriod($projectLimit, $now);
            $apiKeyPeriod = $apiKeyLimit === null ? null : $this->limits->reservationPeriod($apiKeyLimit, $now);

            $this->assertNoHoldCapacity($wallet, $projectLimit, $projectPeriod, $apiKeyLimit, $apiKeyPeriod);

            $reservation = $this->createReservation(
                $binding,
                $source,
                $key,
                Money::zero()->toDecimalString(),
                BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD,
                $projectPeriod,
                $apiKeyPeriod,
                $now,
            );

            return ReservationSnapshot::fromModel($reservation);
        });
    }

    public function admitProtectedTurnMistralOcr(
        ReservationContext $context,
        ReservationSource $source,
        ?string $idempotencyKey = null,
    ): ReservationSnapshot {
        if (DB::transactionLevel() === 0) {
            throw new BillingException('billing_transaction_required', 409);
        }

        $this->config->assertEnabled();
        $key = $idempotencyKey ?? 'reserve:'.$source->kind.':'.$source->sourceId;

        if (trim($key) === '') {
            throw new BillingException('billing_reservation_conflict', 422);
        }

        return DB::transaction(function () use ($context, $source, $key): ReservationSnapshot {
            $binding = $this->sources->assertProtectedTurnMistralOcrAdmission($context, $source);
            $wallet = $this->wallets->lockOrCreate($binding->companyId);
            $existing = BillingReservation::query()
                ->where('company_id', $binding->companyId)
                ->where('idempotency_key', $key)
                ->first();

            if ($existing !== null) {
                throw new BillingException('billing_reservation_conflict', 409);
            }

            $bySource = BillingReservation::query()
                ->where('source_kind', $binding->sourceKind)
                ->where('source_id', $binding->sourceId)
                ->first();

            if ($bySource !== null) {
                throw new BillingException('billing_reservation_conflict', 409);
            }

            $now = CarbonImmutable::now('UTC');
            $projectLimit = $this->limits->lockLimit($binding->projectId, null);
            $apiKeyLimit = $this->limits->lockLimit($binding->projectId, $binding->apiKeyId);
            $projectPeriod = $projectLimit === null ? null : $this->limits->reservationPeriod($projectLimit, $now);
            $apiKeyPeriod = $apiKeyLimit === null ? null : $this->limits->reservationPeriod($apiKeyLimit, $now);

            $this->assertNoHoldCapacity($wallet, $projectLimit, $projectPeriod, $apiKeyLimit, $apiKeyPeriod);

            $reservation = $this->createReservation(
                $binding,
                $source,
                $key,
                Money::zero()->toDecimalString(),
                BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD,
                $projectPeriod,
                $apiKeyPeriod,
                $now,
            );

            return ReservationSnapshot::fromModel($reservation);
        });
    }

    public function recheckMistralOcrAdmission(
        ReservationContext $context,
        ReservationSource $source,
    ): void {
        $this->config->assertEnabled();

        DB::transaction(function () use ($context, $source): void {
            $binding = $this->sources->assertMistralOcrAdmission($context, $source);
            $wallet = $this->wallets->lockOrCreate($binding->companyId);
            $reservation = BillingReservation::query()
                ->where('source_kind', $source->kind)
                ->where('source_id', $source->sourceId)
                ->lockForUpdate()
                ->first();

            if ($reservation === null) {
                throw new BillingException('billing_reservation_required', 503);
            }

            $this->assertMistralOcrReservationIdentity($reservation, $binding, $source);

            if ($reservation->status !== BillingReservation::STATUS_HELD) {
                throw new BillingException('billing_reservation_required', 503);
            }

            if ((string) ($reservation->admission_mode ?? BillingReservation::ADMISSION_MODE_RESERVED) !== BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD) {
                return;
            }

            $now = CarbonImmutable::now('UTC');
            $projectLimit = $this->limits->lockLimit($binding->projectId, null);
            $apiKeyLimit = $this->limits->lockLimit($binding->projectId, $binding->apiKeyId);
            $projectPeriod = $projectLimit === null ? null : $this->limits->reservationPeriod($projectLimit, $now);
            $apiKeyPeriod = $apiKeyLimit === null ? null : $this->limits->reservationPeriod($apiKeyLimit, $now);

            $this->assertNoHoldCapacity($wallet, $projectLimit, $projectPeriod, $apiKeyLimit, $apiKeyPeriod);
        });
    }

    public function settle(
        string $reservationId,
        ?string $actualAmount = null,
        ?string $currency = null,
        ?string $observationId = null,
    ): SettlementResult {
        $reservation = BillingReservation::query()->whereKey($reservationId)->first();

        if ($reservation === null) {
            throw new BillingException('billing_reservation_not_found', 404);
        }

        return DB::transaction(function () use ($reservation, $actualAmount, $currency, $observationId): SettlementResult {
            $this->lockLiveMedia($reservation);
            $wallet = $this->wallets->lockOrCreate((string) $reservation->company_id);
            $locked = BillingReservation::query()->whereKey($reservation->getKey())->lockForUpdate()->first();

            if ($locked === null) {
                throw new BillingException('billing_reservation_not_found', 404);
            }

            $this->lockLiveMedia($locked);
            $evidence = $this->sources->settlementEvidence($locked, $observationId);
            $this->lockLiveMedia($locked);
            $this->assertDeclaredSourceMatches($evidence, $actualAmount, $currency);

            if ($locked->status === BillingReservation::STATUS_RELEASED) {
                throw new BillingException('billing_reservation_released', 409);
            }

            $isMedia = $locked->source_kind === BillingReservation::SOURCE_MEDIA_GENERATION;
            $previousState = (string) ($locked->media_aggregate_state ?? '');
            $previousAggregated = Money::fromDecimal((string) $locked->media_aggregated_amount);

            if ($locked->status === BillingReservation::STATUS_SETTLED) {
                if (! $evidence->known) {
                    throw new BillingException('billing_settlement_regression', 409);
                }

                $previous = Money::fromDecimal((string) $locked->settled_amount);
                $delta = $evidence->amount->subtract($previous);
                $now = CarbonImmutable::now('UTC');

                if (! $delta->isZero()) {
                    $wallet = $this->wallets->apply($wallet, $delta->negate(), Money::zero());
                    $this->applyPeriodAmounts($locked, Money::zero(), $delta);
                    $this->postConsumption($wallet, $locked, $delta, $evidence, 'consumption_adjustment');
                }

                $locked->forceFill([
                    'settled_amount' => $evidence->amount->toDecimalString(),
                    'settlement_source_id' => $evidence->observationId,
                    'settlement_key' => $evidence->observationKey,
                    'source_amount' => $evidence->sourceAmount,
                    'source_currency' => $evidence->sourceCurrency,
                    'settled_at' => $locked->settled_at ?? $now,
                ])->save();

                if ($isMedia) {
                    $this->media->apply($locked, true, $evidence->amount, $previousState, $previousAggregated);
                }

                return SettlementResult::make(
                    ReservationSnapshot::fromModel($locked->refresh()),
                    $delta,
                    Money::zero(),
                    false,
                    $evidence->sourceAmount,
                    $evidence->sourceCurrency,
                    null,
                );
            }

            if (! $evidence->known) {
                $locked->forceFill([
                    'status' => BillingReservation::STATUS_UNKNOWN,
                    'settlement_source_id' => null,
                    'settlement_key' => $evidence->observationKey,
                    'source_amount' => null,
                    'source_currency' => $evidence->sourceCurrency,
                    'unknown_at' => $locked->unknown_at ?? CarbonImmutable::now('UTC'),
                ])->save();

                if ($isMedia) {
                    $this->media->apply($locked, false, Money::zero(), $previousState, $previousAggregated);
                }

                return SettlementResult::make(
                    ReservationSnapshot::fromModel($locked->refresh()),
                    Money::zero(),
                    Money::zero(),
                    true,
                    null,
                    $evidence->sourceCurrency,
                    $evidence->reason,
                );
            }

            $release = in_array($locked->status, [BillingReservation::STATUS_HELD, BillingReservation::STATUS_UNKNOWN], true)
                ? Money::fromDecimal((string) $locked->max_amount)
                : Money::zero();
            $now = CarbonImmutable::now('UTC');

            if (! $evidence->amount->isZero() || ! $release->isZero()) {
                $wallet = $this->wallets->apply($wallet, $evidence->amount->negate(), $release->negate());
            }

            $this->applyPeriodAmounts($locked, $release, $evidence->amount);
            $this->postConsumption($wallet, $locked, $evidence->amount, $evidence, 'consumption');

            $locked->forceFill([
                'status' => BillingReservation::STATUS_SETTLED,
                'settled_amount' => $evidence->amount->toDecimalString(),
                'settlement_source_id' => $evidence->observationId,
                'settlement_key' => $evidence->observationKey,
                'source_amount' => $evidence->sourceAmount,
                'source_currency' => $evidence->sourceCurrency,
                'settled_at' => $now,
            ])->save();

            if ($isMedia) {
                $this->media->apply($locked, true, $evidence->amount, $previousState, $previousAggregated);
            }

            return SettlementResult::make(
                ReservationSnapshot::fromModel($locked->refresh()),
                $evidence->amount,
                $release,
                false,
                $evidence->sourceAmount,
                $evidence->sourceCurrency,
                null,
            );
        });
    }

    public function release(string $reservationId, string $reason): ReservationSnapshot
    {
        $reservation = BillingReservation::query()->whereKey($reservationId)->first();

        if ($reservation === null) {
            throw new BillingException('billing_reservation_not_found', 404);
        }

        return DB::transaction(function () use ($reservation, $reason): ReservationSnapshot {
            $this->lockLiveMedia($reservation);
            $wallet = $this->wallets->lockOrCreate((string) $reservation->company_id);
            $locked = BillingReservation::query()->whereKey($reservation->getKey())->lockForUpdate()->first();

            if ($locked === null) {
                throw new BillingException('billing_reservation_not_found', 404);
            }

            if ($locked->status === BillingReservation::STATUS_RELEASED) {
                return ReservationSnapshot::fromModel($locked);
            }

            if ($locked->status === BillingReservation::STATUS_SETTLED) {
                throw new BillingException('billing_reservation_settled', 409);
            }

            $this->lockLiveMedia($locked);
            $this->sources->assertReleaseProof($locked);
            $max = Money::fromDecimal((string) $locked->max_amount);

            if (! $max->isZero()) {
                $this->wallets->apply($wallet, Money::zero(), $max->negate());
                $this->applyPeriodAmounts($locked, $max, Money::zero());
            }

            if ($locked->source_kind === BillingReservation::SOURCE_MEDIA_GENERATION) {
                $this->media->release($locked);
            }

            $locked->forceFill([
                'status' => BillingReservation::STATUS_RELEASED,
                'released_at' => CarbonImmutable::now('UTC'),
                'release_reason' => $reason,
            ])->save();

            return ReservationSnapshot::fromModel($locked->refresh());
        });
    }

    public function absorbMediaGeneration(string $generationId, string $reason = 'media_purge'): MediaPurgeResult
    {
        return DB::transaction(fn (): MediaPurgeResult => $this->absorbLockedGeneration($generationId));
    }

    private function lockLiveMedia(BillingReservation $reservation): void
    {
        if ($reservation->source_kind !== BillingReservation::SOURCE_MEDIA_GENERATION) {
            return;
        }

        $request = ImageGenerationRequestRecord::query()->whereKey($reservation->image_generation_request_id)
            ->where('id', $reservation->source_id)->where('project_id', $reservation->project_id)
            ->where('api_key_id', $reservation->api_key_id)->whereRaw('expires_at > clock_timestamp()')
            ->lockForUpdate()->first(['id']);
        if ($request === null) {
            throw new BillingException('billing_source_expired', 409);
        }
    }

    private function absorbLockedGeneration(string $generationId): MediaPurgeResult
    {
        $request = ImageGenerationRequestRecord::query()->whereKey($generationId)->lockForUpdate()
            ->first(['id', 'project_id', 'api_key_id', 'created_at', 'expires_at', 'price_breakdown']);
        if ($request === null) {
            return new MediaPurgeResult(0, Money::zero()->toDecimalString(), 0, Money::zero()->toDecimalString());
        }

        $reservationIds = BillingReservation::query()
            ->where('image_generation_request_id', $generationId)
            ->orderBy('id')
            ->pluck('id');

        $absorbed = 0;
        $priced = Money::zero();
        $unknown = 0;
        $held = Money::zero();

        foreach ($reservationIds as $reservationId) {
            $current = BillingReservation::query()->whereKey($reservationId)->first();

            if ($current === null) {
                continue;
            }

            $wallet = $this->wallets->lockOrCreate((string) $current->company_id);
            $locked = BillingReservation::query()->whereKey($reservationId)->lockForUpdate()->first();

            if ($locked === null) {
                continue;
            }

            if ($locked->status === BillingReservation::STATUS_HELD && $locked->media_aggregate_state === null) {
                $amount = MediaChargeAttestation::verifiedAmount($request, $locked);
                if ($amount === null) {
                    $this->media->applyLegacyUnknown($locked);
                } else {
                    $release = Money::fromDecimal((string) $locked->max_amount);
                    $this->wallets->apply($wallet, $amount->negate(), $release->negate());
                    $this->applyPeriodAmounts($locked, $release, $amount);
                    $this->media->applyLegacyPriced($locked, $amount);
                }
            }

            if ($locked->status === BillingReservation::STATUS_SETTLED && $locked->media_aggregate_state === null) {
                $this->media->applyLegacyPriced($locked, Money::fromDecimal((string) $locked->settled_amount));
            }

            if ($locked->status === BillingReservation::STATUS_UNKNOWN && $locked->media_aggregate_state === null) {
                $this->media->applyLegacyUnknown($locked);
            }

            if ($locked->media_aggregate_state === 'priced') {
                $priced = $priced->add(Money::fromDecimal((string) $locked->media_aggregated_amount));
            }

            if ($locked->media_aggregate_state === 'unknown') {
                $unknown++;
                $held = $held->add(Money::fromDecimal((string) $locked->max_amount));
            }

            $locked->delete();
            $absorbed++;
        }

        return new MediaPurgeResult(
            $absorbed,
            $priced->toDecimalString(),
            $unknown,
            $held->toDecimalString(),
        );
    }

    private function assertSameReservation(
        BillingReservation $reservation,
        SourceBinding $binding,
        Money $max,
    ): void {
        $same = $reservation->source_kind === $binding->sourceKind
            && $reservation->source_id === $binding->sourceId
            && $reservation->project_id === $binding->projectId
            && $reservation->api_key_id === $binding->apiKeyId
            && (string) ($reservation->admission_mode ?? BillingReservation::ADMISSION_MODE_RESERVED) === BillingReservation::ADMISSION_MODE_RESERVED
            && Money::fromDecimal((string) $reservation->max_amount)->compare($max) === 0;

        if (! $same) {
            throw new BillingException('billing_reservation_conflict', 409);
        }
    }

    private function createReservation(
        SourceBinding $binding,
        ReservationSource $source,
        string $key,
        string $maxAmount,
        string $admissionMode,
        ?BillingSpendPeriod $projectPeriod,
        ?BillingSpendPeriod $apiKeyPeriod,
        CarbonImmutable $now,
    ): BillingReservation {
        return BillingReservation::query()->create([
            'company_id' => $binding->companyId,
            'project_id' => $binding->projectId,
            'api_key_id' => $binding->apiKeyId,
            'workspace_id' => $binding->workspaceId,
            'chat_id' => $binding->chatId,
            'turn_id' => $binding->turnId,
            'origin_type' => $binding->originType,
            'origin_id' => $binding->originId,
            'source_kind' => $binding->sourceKind,
            'source_id' => $binding->sourceId,
            'invocation_id' => $source->isAiInvocation() ? $source->sourceId : null,
            'image_generation_request_id' => $source->isMediaGeneration() ? $source->sourceId : null,
            'owner_token' => $source->ownerToken,
            'claim_token' => $source->claimToken,
            'fence' => $source->fence,
            'project_period_id' => $projectPeriod?->getKey(),
            'api_key_period_id' => $apiKeyPeriod?->getKey(),
            'currency' => BillingConfig::CURRENCY,
            'max_amount' => $maxAmount,
            'status' => BillingReservation::STATUS_HELD,
            'admission_mode' => $admissionMode,
            'media_aggregated_amount' => Money::zero()->toDecimalString(),
            'media_admission_day' => $binding->mediaAdmissionDay,
            'media_category' => $binding->mediaCategory,
            'idempotency_key' => $key,
            'held_at' => $now,
        ]);
    }

    private function replayMistralOcrReservation(
        SourceBinding $binding,
        ReservationSource $source,
        string $key,
    ): ?BillingReservation {
        $existing = BillingReservation::query()
            ->where('company_id', $binding->companyId)
            ->where('idempotency_key', $key)
            ->first();

        if ($existing !== null) {
            $this->assertMistralOcrReservationIdentity($existing, $binding, $source);

            return $existing;
        }

        $bySource = BillingReservation::query()
            ->where('source_kind', $binding->sourceKind)
            ->where('source_id', $binding->sourceId)
            ->first();

        if ($bySource !== null) {
            $this->assertMistralOcrReservationIdentity($bySource, $binding, $source);

            return $bySource;
        }

        return null;
    }

    private function assertMistralOcrReservationIdentity(
        BillingReservation $reservation,
        SourceBinding $binding,
        ReservationSource $source,
    ): void {
        $mode = (string) ($reservation->admission_mode ?? BillingReservation::ADMISSION_MODE_RESERVED);
        $amount = Money::fromDecimal((string) $reservation->max_amount);
        $validMode = match ($mode) {
            BillingReservation::ADMISSION_MODE_RESERVED => $amount->isPositive(),
            BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD => $amount->isZero(),
            default => false,
        };

        $same = $reservation->company_id === $binding->companyId
            && $reservation->project_id === $binding->projectId
            && $reservation->api_key_id === $binding->apiKeyId
            && $reservation->workspace_id === $binding->workspaceId
            && $reservation->chat_id === $binding->chatId
            && $reservation->turn_id === $binding->turnId
            && $reservation->origin_type === $binding->originType
            && $reservation->origin_id === $binding->originId
            && $reservation->source_kind === $binding->sourceKind
            && $reservation->source_id === $binding->sourceId
            && $reservation->invocation_id === $source->sourceId
            && $reservation->image_generation_request_id === null
            && $reservation->owner_token === $source->ownerToken
            && $reservation->claim_token === $source->claimToken
            && (int) $reservation->fence === $source->fence
            && $reservation->currency === BillingConfig::CURRENCY
            && $validMode;

        if (! $same) {
            throw new BillingException('billing_reservation_conflict', 409);
        }
    }

    private function assertNoHoldCapacity(
        BillingWallet $wallet,
        ?BillingSpendLimit $projectLimit,
        ?BillingSpendPeriod $projectPeriod,
        ?BillingSpendLimit $apiKeyLimit,
        ?BillingSpendPeriod $apiKeyPeriod,
    ): void {
        if ($this->wallets->requiresFinancialReview($wallet)) {
            throw new BillingException('billing_financial_review_required', 403);
        }

        if (! $this->wallets->available($wallet)->isPositive()) {
            throw new BillingException('billing_wallet_insufficient', 402);
        }

        if ($projectLimit !== null && $projectPeriod !== null) {
            $this->limits->assertPositiveCapacity($projectLimit, $projectPeriod, 'project');
        }

        if ($apiKeyLimit !== null && $apiKeyPeriod !== null) {
            $this->limits->assertPositiveCapacity($apiKeyLimit, $apiKeyPeriod, 'api_key');
        }
    }

    private function assertDeclaredSourceMatches(
        SettlementEvidence $evidence,
        ?string $actualAmount,
        ?string $currency,
    ): void {
        if ($actualAmount !== null) {
            if (! $evidence->known || Money::fromDecimal($actualAmount)->compare($evidence->amount) !== 0) {
                throw new BillingException('billing_settlement_mismatch', 409);
            }
        }

        if ($currency !== null) {
            $currency = strtoupper($currency);

            if ($evidence->sourceCurrency !== null
                && $currency !== $evidence->sourceCurrency
                && $currency !== BillingConfig::CURRENCY) {
                throw new BillingException('billing_settlement_mismatch', 409);
            }
        }
    }

    private function applyPeriodAmounts(
        BillingReservation $reservation,
        Money $release,
        Money $spent,
    ): void {
        foreach (array_filter([$reservation->project_period_id, $reservation->api_key_period_id]) as $periodId) {
            $period = BillingSpendPeriod::query()->whereKey($periodId)->lockForUpdate()->first();

            if ($period === null) {
                throw new BillingException('billing_spend_period_inconsistent', 409);
            }

            if (! $release->isZero()) {
                $this->limits->releaseHold($period, $release);
            }

            if (! $spent->isZero()) {
                $this->limits->addSpent($period, $spent);
            }
        }
    }

    private function postConsumption(
        BillingWallet $wallet,
        BillingReservation $reservation,
        Money $delta,
        SettlementEvidence $evidence,
        string $kind,
    ): void {
        if ($reservation->source_kind === BillingReservation::SOURCE_MEDIA_GENERATION || $delta->isZero()) {
            return;
        }

        $this->wallets->postMovement(
            $wallet,
            $kind,
            $delta->negate(),
            'settle:'.$reservation->getKey().':'.$evidence->observationKey,
            CarbonImmutable::now('UTC')->toIso8601String(),
            (string) $reservation->project_id,
            (string) $reservation->api_key_id,
            (string) $reservation->getKey(),
            null,
            $evidence->observationId,
            $evidence->sourceAmount === null ? null : Money::fromDecimal($evidence->sourceAmount),
            $evidence->sourceCurrency,
            'usage_cost_observation',
            $evidence->observationId,
        );
    }
}
