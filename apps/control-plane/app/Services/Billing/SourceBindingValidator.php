<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\AiInvocation;
use App\Models\ApiKey;
use App\Models\BillingReservation;
use App\Models\ChatAttachment;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Models\UsageCostObservation;
use App\Models\WikiSource;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Data\SettlementEvidence;
use App\Services\Billing\Data\SourceBinding;
use App\Services\Billing\Internal\Quote\ConversionQuoteService;
use App\Services\Billing\Internal\SpriteSettlementTariff;
use App\Services\Wiki\Conversion\ConversionMemory;
use Brick\Math\BigInteger;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class SourceBindingValidator
{
    public const string MEDIA_CATEGORY = 'image_generation';

    private readonly FallbackBillingPolicy $fallbackPolicy;

    public function __construct(
        private readonly BillingConfig $config,
        private readonly SpriteSettlementTariff $spriteTariffs,
        private readonly ConversionQuoteService $conversionQuotes,
        ?FallbackBillingPolicy $fallbackPolicy = null,
    ) {
        $this->fallbackPolicy = $fallbackPolicy ?? new FallbackBillingPolicy;
    }

    public function assertReservable(ReservationContext $context, ReservationSource $source): SourceBinding
    {
        return $this->reservableBinding($context, $source, false);
    }

    private function reservableBinding(ReservationContext $context, ReservationSource $source, bool $forProtectedTurn): SourceBinding
    {
        $project = $this->project($context->projectId);
        $this->apiKey($context->projectId, $context->apiKeyId);

        if ((string) $project->company_id !== $context->companyId) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        return $source->isAiInvocation()
            ? $this->aiBinding($context, $source, $forProtectedTurn)
            : $this->mediaBinding($context, $source);
    }

    public function assertMistralOcrAdmission(ReservationContext $context, ReservationSource $source): SourceBinding
    {
        if ($source->ownerToken === null || $source->claimToken === null || $source->fence === null) {
            throw new BillingException('billing_source_unbound', 409);
        }

        $binding = $this->assertReservable($context, $source);
        $invocation = AiInvocation::query()->whereKey($source->sourceId)->first();

        if ($invocation === null
            || $invocation->provider !== 'mistral'
            || $invocation->purpose !== 'ocr'
            || $invocation->origin_type !== 'upload'
            || ! is_string($invocation->attempt_id)
            || $invocation->attempt_id === '') {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $attempt = FileConversionAttempt::query()
            ->whereKey($invocation->attempt_id)
            ->where('invocation_id', $invocation->getKey())
            ->where('provider', 'mistral')
            ->where('provider_account', (string) $invocation->provider_account)
            ->where('status', 'prepared')
            ->lockForUpdate()
            ->first();

        if ($attempt === null) {
            throw new BillingException('billing_source_unbound', 409);
        }

        $job = FileConversionJob::query()
            ->whereKey($invocation->logical_request_id)
            ->where('active_attempt_id', $attempt->getKey())
            ->lockForUpdate()
            ->first();

        if ($job === null) {
            throw new BillingException('billing_source_unbound', 409);
        }

        $this->assertUploadSourceActive($job, $invocation);
        $this->conversionQuotes->matchedTariff($invocation, $attempt->metadata['tariff'] ?? null);

        return new SourceBinding(
            $binding->companyId,
            $binding->projectId,
            $binding->apiKeyId,
            $binding->workspaceId,
            $binding->chatId,
            $binding->turnId,
            $binding->originType,
            $binding->originId,
            $binding->sourceKind,
            $binding->sourceId,
            null,
            null,
        );
    }

    public function assertProtectedTurnMistralOcrAdmission(ReservationContext $context, ReservationSource $source): SourceBinding
    {
        if (DB::transactionLevel() === 0) {
            throw new BillingException('billing_transaction_required', 409);
        }

        if ($source->ownerToken === null || $source->claimToken === null || $source->fence === null) {
            throw new BillingException('billing_source_unbound', 409);
        }

        if ($context->originType !== 'turn' || $context->turnId === null || $context->chatId === null || $context->workspaceId === null || $context->originId !== $context->turnId) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $binding = $this->reservableBinding($context, $source, true);
        $invocation = AiInvocation::query()->whereKey($source->sourceId)->lockForUpdate()->first();

        if ($invocation === null
            || $invocation->status !== 'prepared'
            || $invocation->provider !== 'mistral'
            || $invocation->purpose !== 'ocr'
            || $invocation->origin_type !== 'turn'
            || $invocation->origin_id !== $context->turnId
            || $invocation->requested_model !== 'mistral-ocr-4-1'
            || $invocation->provider_request_id !== null
            || $invocation->finished_at !== null
            || $invocation->error_code !== null
            || ! is_array($invocation->usage)
            || $invocation->usage !== []) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if (! is_string($invocation->attempt_id) || $invocation->attempt_id === '' || $invocation->attempt_id !== $invocation->logical_request_id) {
            throw new BillingException('billing_source_unbound', 409);
        }

        $attempt = DB::table('chat_protected_ocr_attempts')
            ->where('id', $invocation->attempt_id)
            ->lockForUpdate()
            ->first();

        if ($attempt === null) {
            throw new BillingException('billing_source_unbound', 409);
        }

        $this->assertProtectedAttemptIdentity($attempt, $invocation, $context);
        $databaseNow = $this->protectedDatabaseNow();
        $this->assertProtectedAttemptLive($attempt, $databaseNow);
        $proof = $this->protectedProof($invocation, $attempt);
        $this->conversionQuotes->matchedTariff($invocation, $invocation->metadata['tariff'] ?? null);
        $input = $this->protectedInput($attempt, $context, $databaseNow);
        $sourceRow = $this->protectedSource($attempt, $context, $proof, $databaseNow);
        $this->assertProtectedPin($input, $attempt);
        $this->assertProtectedTurnClaim($context, $source, $invocation, $databaseNow);
        $this->assertProtectedScope($context);

        if (UsageCostObservation::query()->where('invocation_id', $invocation->getKey())->exists()) {
            throw new BillingException('billing_source_unbound', 409);
        }

        return $binding;
    }

    public function settlementEvidence(BillingReservation $reservation, ?string $observationId): SettlementEvidence
    {
        return $reservation->source_kind === BillingReservation::SOURCE_AI_INVOCATION
            ? $this->aiSettlementEvidence($reservation, $observationId)
            : $this->mediaSettlementEvidence($reservation, $observationId);
    }

    public function assertReleaseProof(BillingReservation $reservation): void
    {
        if ($reservation->source_kind === BillingReservation::SOURCE_AI_INVOCATION) {
            $invocation = AiInvocation::query()->whereKey($reservation->invocation_id)->first();

            if ($invocation === null
                || $invocation->status !== 'cancelled'
                || $invocation->error_code !== 'provider_not_submitted'
                || $invocation->provider_request_id !== null
                || UsageCostObservation::query()->where('invocation_id', $invocation->getKey())->exists()) {
                throw new BillingException('billing_no_call_proof_missing', 409);
            }

            return;
        }

        $request = ImageGenerationRequestRecord::query()->whereKey($reservation->image_generation_request_id)->first();

        if ($request === null
            || $request->status !== GenerationStatus::Cancelled
            || $request->submitted_at !== null
            || $request->provider_request_id !== null
            || $request->provider_job_id !== null
            || $request->price_amount_micros !== null) {
            throw new BillingException('billing_no_call_proof_missing', 409);
        }

        $submitted = ImageGenerationAttemptRecord::query()
            ->where('request_id', $request->getKey())
            ->where(function ($query): void {
                $query->whereNotNull('submitted_at')
                    ->orWhereNotNull('provider_request_id')
                    ->orWhereNotNull('provider_job_id')
                    ->orWhereNotNull('price_amount_micros')
                    ->orWhereIn('status', ['submitted', 'queued', 'processing', 'succeeded']);
            })
            ->exists();

        if ($submitted) {
            throw new BillingException('billing_no_call_proof_missing', 409);
        }
    }

    private function aiBinding(ReservationContext $context, ReservationSource $source, bool $forProtectedTurn = false): SourceBinding
    {
        $invocation = AiInvocation::query()->whereKey($source->sourceId)->lockForUpdate()->first();

        if ($invocation === null || $invocation->project_id !== $context->projectId || $invocation->api_key_id !== $context->apiKeyId) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if (! $forProtectedTurn && $invocation->provider === 'mistral' && $invocation->purpose === 'ocr' && $invocation->origin_type === 'turn') {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if (! in_array($invocation->status, ['prepared', 'submitting', 'running'], true)) {
            throw new BillingException('billing_source_terminal', 409);
        }

        if ($source->ownerToken !== null) {
            if (! is_string($invocation->owner_token) || ! hash_equals($invocation->owner_token, $source->ownerToken)) {
                throw new BillingException('billing_source_mismatch', 409);
            }

            if (! $this->invocationLeaseLive($invocation)) {
                throw new BillingException('billing_source_unbound', 409);
            }
        } elseif ($invocation->owner_token !== null) {
            throw new BillingException('billing_source_unbound', 409);
        }

        if ($invocation->origin_type !== $context->originType || $invocation->origin_id !== $context->originId) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if ($context->workspaceId !== null && $invocation->workspace_id !== $context->workspaceId) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if ($invocation->origin_type === 'classification') {
            $this->assertContextBindings($context);
            $scope = DB::table('ai_usage_scopes')->where('origin_type', 'classification')->where('origin_id', $invocation->origin_id)
                ->where('project_id', $context->projectId)->where('api_key_id', $context->apiKeyId)
                ->where('workspace_id', $context->workspaceId)->where('chat_id', $context->chatId)
                ->where('status', 'open')->whereNull('close_requested_at')->lockForUpdate()->first();
            if ($scope === null || $source->claimToken !== null || $source->fence !== null || $context->turnId !== null) {
                throw new BillingException('billing_source_unbound', 409);
            }
        }

        if ($source->claimToken !== null) {
            $this->assertClaimProof($context, $source, $invocation);
        }

        return new SourceBinding(
            $context->companyId,
            (string) $invocation->project_id,
            (string) $invocation->api_key_id,
            $context->workspaceId,
            $context->chatId,
            $context->turnId,
            (string) $invocation->origin_type,
            (string) $invocation->origin_id,
            BillingReservation::SOURCE_AI_INVOCATION,
            (string) $invocation->getKey(),
            null,
            null,
        );
    }

    private function mediaBinding(ReservationContext $context, ReservationSource $source): SourceBinding
    {
        $request = ImageGenerationRequestRecord::query()->whereKey($source->sourceId)->lockForUpdate()->first();

        if ($request === null || $request->project_id !== $context->projectId || $request->api_key_id !== $context->apiKeyId) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if ($request->status->isTerminal()) {
            throw new BillingException('billing_source_terminal', 409);
        }

        if ($request->expires_at === null || CarbonImmutable::instance($request->expires_at)->lessThanOrEqualTo(CarbonImmutable::now('UTC'))) {
            throw new BillingException('billing_source_expired', 409);
        }

        if ($source->claimToken !== null) {
            throw new BillingException('billing_source_unbound', 409);
        }

        return new SourceBinding(
            $context->companyId,
            $context->projectId,
            $context->apiKeyId,
            $context->workspaceId,
            $context->chatId,
            $context->turnId,
            $context->originType,
            $context->originId,
            BillingReservation::SOURCE_MEDIA_GENERATION,
            (string) $request->getKey(),
            $request->created_at->copy()->utc()->toDateString(),
            self::MEDIA_CATEGORY,
        );
    }

    private function aiSettlementEvidence(BillingReservation $reservation, ?string $observationId): SettlementEvidence
    {
        $invocation = AiInvocation::query()->whereKey($reservation->invocation_id)->first();

        if ($invocation !== null) {
            $this->spriteTariffs->materialize($invocation);
        }

        $observation = UsageCostObservation::query()
            ->where('invocation_id', $reservation->invocation_id)
            ->orderByRaw("CASE provenance WHEN 'provider_reported' THEN 0 WHEN 'tariff_calculated' THEN 1 ELSE 2 END, observed_at DESC, id DESC")
            ->first();

        if ($observation === null) {
            if ($observationId !== null && $invocation?->provider === 'openrouter') {
                throw new BillingException('billing_settlement_mismatch', 409);
            }

            return SettlementEvidence::unknown(null, null, 'usage:'.$reservation->invocation_id.':none', 'unknown_cost');
        }

        if ($observationId !== null && $observationId !== (string) $observation->getKey()) {
            throw new BillingException('billing_settlement_mismatch', 409);
        }

        $id = (string) $observation->getKey();
        $key = 'usage:'.$id;
        $openRouter = $invocation?->provider === 'openrouter';
        if ($openRouter && $reservation->status === BillingReservation::STATUS_SETTLED
            && $reservation->settlement_source_id === $id && $reservation->settlement_key === $key) {
            return SettlementEvidence::known(
                Money::fromDecimal($reservation->settled_amount),
                $reservation->source_amount,
                $reservation->source_currency,
                $id,
                $key,
            );
        }

        $currency = is_string($observation->currency) ? strtoupper($observation->currency) : null;
        $amount = $observation->amount === null ? null : Money::fromDecimal((string) $observation->amount);
        $reason = match (true) {
            $observation->provenance === 'unknown', $amount === null, $currency === null => 'unknown_cost',
            $amount->isNegative() => 'negative_cost',
            ! $this->config->supportsProviderCostCurrency($currency) => 'unsupported_currency',
            $openRouter && $observation->provenance !== 'provider_reported' => 'unknown_cost',
            default => null,
        };

        $source = $reason === null ? $amount : null;
        $charge = $source;
        if ($openRouter && ! $source?->isZero()) {
            $catalog = ModelCatalogCharge::frozenAmount($invocation->metadata['billing_tariff'] ?? null, $observation->units);
            if ($catalog !== null && ($source === null || $catalog->compare($source) > 0)) {
                $charge = $catalog;
            }
            if ($charge === null && ModelCatalogCharge::hasCompleteUsage($observation->units)) {
                $reason = 'missing_pricing';
            }
        }

        return $charge === null
            ? SettlementEvidence::unknown($currency, $id, $key, $reason)
            : SettlementEvidence::known($charge, $source?->toDecimalString(), $currency, $id, $key);
    }

    private function mediaSettlementEvidence(BillingReservation $reservation, ?string $observationId): SettlementEvidence
    {
        $request = ImageGenerationRequestRecord::query()->whereKey($reservation->image_generation_request_id)->first();

        if ($request === null) {
            throw new BillingException('billing_settlement_mismatch', 409);
        }

        if ($observationId !== null && $this->fallbackPolicy->hasPolicyPin($request)) {
            throw new BillingException('billing_settlement_mismatch', 409);
        }
        if ($reservation->status === BillingReservation::STATUS_SETTLED) {
            $request->setRelation('attempts', $this->fallbackPolicy->postedAttempts($request));

            return $this->generationEvidence($request, $observationId);
        }

        $view = $this->fallbackPolicy->firstChargeView($request, $observationId);
        if ($view === null) {
            return SettlementEvidence::unknown(
                null,
                null,
                'media:'.$request->getKey().':all',
                'unknown_media_cost',
                $request->created_at->copy()->utc()->toDateString(),
                self::MEDIA_CATEGORY,
            );
        }

        if (array_key_exists(MediaChargeAttestation::KEY, $view->price_breakdown ?? [])
            || str_starts_with((string) $reservation->settlement_key, 'media-charge-v1:')) {
            $reservation->refresh();
            $amount = MediaChargeAttestation::verifiedAmount($view, $reservation);
            $day = $view->created_at->copy()->utc()->toDateString();
            $key = 'media:'.$view->getKey().':all';
            if ($amount === null) {
                return SettlementEvidence::unknown(null, null, $key, 'unknown_media_cost', $day, self::MEDIA_CATEGORY);
            }
            if ($observationId !== null && ($view->attempts()->count() !== 1 || ! $view->attempts()->whereKey($observationId)->exists())) {
                throw new BillingException('billing_settlement_mismatch', 409);
            }

            return SettlementEvidence::known(
                $amount, $amount->toDecimalString(), $view->price_breakdown[MediaChargeAttestation::KEY]['currency'],
                $observationId, $key, $day, self::MEDIA_CATEGORY,
            );
        }

        return $this->generationEvidence($view, $observationId);
    }

    public function generationEvidence(ImageGenerationRequestRecord $request, ?string $observationId = null): SettlementEvidence
    {
        $day = $request->created_at->copy()->utc()->toDateString();
        $hasPolicyPin = $this->fallbackPolicy->hasPolicyPin($request);

        if ($observationId !== null) {
            if ($hasPolicyPin) {
                throw new BillingException('billing_settlement_mismatch', 409);
            }

            $attempt = $request->attempts->find($observationId);

            if ($attempt === null) {
                throw new BillingException('billing_settlement_mismatch', 409);
            }

            return $this->attemptEvidence($attempt, 'media:'.$request->getKey().':'.$attempt->getKey(), $day);
        }

        if ($hasPolicyPin) {
            if (! $this->fallbackPolicy->hasValidPolicyPin($request)) {
                return SettlementEvidence::unknown(
                    null,
                    null,
                    'media:'.$request->getKey().':all',
                    'invalid_billing_policy',
                    $day,
                    self::MEDIA_CATEGORY,
                );
            }

            if ($request->status instanceof GenerationStatus && $request->status->isTerminal()) {
                $customerCharge = $this->fallbackPolicy->resolveCustomerCharge($request);

                if ($customerCharge !== null) {
                    $chargeAmount = Money::fromDecimal($customerCharge['amount']);

                    return SettlementEvidence::known(
                        $chargeAmount,
                        $chargeAmount->toDecimalString(),
                        $customerCharge['currency'],
                        null,
                        'media:'.$request->getKey().':policy:'.FallbackBillingPolicy::VERSION,
                        $day,
                        self::MEDIA_CATEGORY,
                    );
                }
            }
        }

        $attempts = $request->attempts;

        $submitted = $attempts->filter(fn (ImageGenerationAttemptRecord $attempt): bool => $this->wasSubmitted($attempt));
        $key = 'media:'.$request->getKey().':all';

        if ($submitted->isEmpty()) {
            return SettlementEvidence::unknown(null, null, $key, 'no_submitted_attempt', $day, self::MEDIA_CATEGORY);
        }

        $currencies = $submitted
            ->map(fn (ImageGenerationAttemptRecord $attempt): string => is_string($attempt->price_currency) ? strtoupper(trim($attempt->price_currency)) : '')
            ->filter(fn (string $currency): bool => $currency !== '')
            ->unique()
            ->values();

        $unsupported = $currencies->contains(fn (string $currency): bool => ! $this->config->supportsProviderCostCurrency($currency));

        if ($submitted->contains(fn (ImageGenerationAttemptRecord $attempt): bool => $attempt->price_amount_micros === null
            || ! is_string($attempt->price_currency)
            || trim($attempt->price_currency) === '')
            || $unsupported) {
            return SettlementEvidence::unknown(
                $currencies->count() === 1 ? (string) $currencies->first() : null,
                null,
                $key,
                'unknown_media_cost',
                $day,
                self::MEDIA_CATEGORY,
            );
        }

        $totalMicros = $submitted->reduce(
            fn (BigInteger $total, ImageGenerationAttemptRecord $attempt): BigInteger => $total->plus(BigInteger::of((string) $attempt->price_amount_micros)),
            BigInteger::zero(),
        );
        $amount = Money::fromMicros($totalMicros->toString());
        $currency = $currencies->count() === 1 ? (string) $currencies->first() : BillingConfig::CURRENCY;

        return SettlementEvidence::known(
            $amount,
            $amount->toDecimalString(),
            $currency,
            null,
            $key,
            $day,
            self::MEDIA_CATEGORY,
        );
    }

    private function attemptEvidence(
        ImageGenerationAttemptRecord $attempt,
        string $key,
        string $day,
    ): SettlementEvidence {
        $currency = is_string($attempt->price_currency) && trim($attempt->price_currency) !== ''
            ? strtoupper(trim($attempt->price_currency))
            : null;

        if ($attempt->price_amount_micros === null || $currency === null) {
            return SettlementEvidence::unknown($currency, (string) $attempt->getKey(), $key, 'unknown_media_cost', $day, self::MEDIA_CATEGORY);
        }

        $amount = Money::fromMicros((string) $attempt->price_amount_micros);

        if ($amount->isNegative()) {
            return SettlementEvidence::unknown($currency, (string) $attempt->getKey(), $key, 'negative_media_cost', $day, self::MEDIA_CATEGORY);
        }

        if (! $this->config->supportsProviderCostCurrency($currency)) {
            return SettlementEvidence::unknown($currency, (string) $attempt->getKey(), $key, 'unsupported_currency', $day, self::MEDIA_CATEGORY);
        }

        return SettlementEvidence::known(
            $amount,
            $amount->toDecimalString(),
            $currency,
            (string) $attempt->getKey(),
            $key,
            $day,
            self::MEDIA_CATEGORY,
        );
    }

    private function wasSubmitted(ImageGenerationAttemptRecord $attempt): bool
    {
        if ($attempt->submitted_at !== null || $attempt->getRawOriginal('provider_request_id') !== null || $attempt->getRawOriginal('provider_job_id') !== null) {
            return true;
        }

        return in_array($attempt->status, [GenerationStatus::Submitted, GenerationStatus::Queued, GenerationStatus::Processing, GenerationStatus::Succeeded], true);
    }

    private function assertClaimProof(ReservationContext $context, ReservationSource $source, AiInvocation $invocation): void
    {
        match ($context->originType) {
            'turn' => $this->assertTurnClaimProof($context, $source),
            'wiki_operation' => $this->assertWikiOperationClaimProof($context, $source, $invocation),
            'upload' => $this->assertUploadClaimProof($invocation, $source),
            default => throw new BillingException('billing_source_unbound', 409),
        };
    }

    private function assertTurnClaimProof(ReservationContext $context, ReservationSource $source): void
    {
        $journal = DB::table('execution_turn_journal')
            ->where('turn_id', $context->originId)
            ->where('project_id', $context->projectId)
            ->where('api_key_id', $context->apiKeyId)
            ->where('workspace_id', $context->workspaceId)
            ->where('chat_id', $context->chatId)
            ->where('status', 'running')
            ->lockForUpdate()
            ->first();

        if ($journal !== null && $journal->execution_kind === 'task' && ! DB::table('ai_usage_scopes')
            ->where('origin_type', 'turn')->where('origin_id', $context->originId)
            ->where('project_id', $context->projectId)->where('api_key_id', $context->apiKeyId)
            ->where('workspace_id', $context->workspaceId)->where('chat_id', $context->chatId)
            ->where('status', 'open')->whereNull('close_requested_at')->lockForUpdate()->exists()) {
            throw new BillingException('billing_source_unbound', 409);
        }

        if ($journal === null
            || $journal->claim_token !== $source->claimToken
            || (int) $journal->fence !== $source->fence
            || ! $this->leaseLive($journal->lease_expires_at)) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    private function assertWikiOperationClaimProof(ReservationContext $context, ReservationSource $source, AiInvocation $invocation): void
    {
        $operation = DB::table('wiki_operations')
            ->where('id', $context->originId)
            ->where('project_id', $context->projectId)
            ->where('api_key_id', $context->apiKeyId)
            ->where('workspace_id', $context->workspaceId)
            ->where('status', 'running')
            ->lockForUpdate()
            ->first();

        if ($operation === null
            || $operation->claim_token !== $source->claimToken
            || (int) $operation->fence !== $source->fence
            || ! $this->leaseLive($operation->lease_expires_at)) {
            throw new BillingException('billing_source_unbound', 409);
        }

        $attempt = DB::table('wiki_file_attempts')->where('id', $invocation->attempt_id)->first();

        if ($attempt !== null) {
            $live = DB::table('wiki_operation_files as files')
                ->join('wiki_file_attempts as attempts', 'attempts.id', '=', 'files.active_attempt_id')
                ->join('wiki_operations as operations', 'operations.id', '=', 'files.operation_id')
                ->where('attempts.id', $invocation->attempt_id)
                ->where('attempts.operation_id', $context->originId)
                ->where('attempts.phase', $invocation->phase)
                ->where('attempts.model', $invocation->requested_model)
                ->where('attempts.status', 'running')
                ->whereColumn('attempts.file_id', 'files.file_id')
                ->whereColumn('attempts.phase', 'files.phase')
                ->whereColumn('attempts.fence', 'files.attempt_fence')
                ->whereRaw('attempts.lease_expires_at > '.(DB::getDriverName() === 'pgsql' ? 'clock_timestamp()' : 'CURRENT_TIMESTAMP'))
                ->where('operations.project_id', $context->projectId)
                ->where('operations.api_key_id', $context->apiKeyId)
                ->where('operations.workspace_id', $context->workspaceId)
                ->where('operations.phase', $invocation->phase)
                ->where('operations.claim_token', $source->claimToken)
                ->where('operations.fence', $source->fence)
                ->where('operations.status', 'running')
                ->whereRaw('operations.lease_expires_at > '.(DB::getDriverName() === 'pgsql' ? 'clock_timestamp()' : 'CURRENT_TIMESTAMP'))
                ->lockForUpdate()
                ->first();

            if (! $live) {
                throw new BillingException('billing_source_unbound', 409);
            }
        }
    }

    private function assertUploadSourceActive(FileConversionJob $job, AiInvocation $invocation): void
    {
        $active = $job->chat_attachment_id !== null
            ? ChatAttachment::query()
                ->whereKey($job->chat_attachment_id)
                ->where('project_id', $invocation->project_id)
                ->where('workspace_id', $invocation->workspace_id)
                ->whereNull('withdrawn_at')
                ->whereNotIn('lifecycle', ['deleting', 'deleted'])
                ->where('expires_at', '>', now())
                ->exists()
            : WikiSource::query()
                ->whereKey($job->file_id)
                ->where('project_id', $invocation->project_id)
                ->where('workspace_id', $invocation->workspace_id)
                ->whereNull('withdrawn_at')
                ->whereNotIn('lifecycle', ['outbox', 'deleting', 'deleted'])
                ->exists();

        if (! $active) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    private function assertUploadClaimProof(AiInvocation $invocation, ReservationSource $source): void
    {
        $live = DB::table('file_conversion_attempts as attempts')
            ->join('file_conversion_jobs as jobs', 'jobs.id', '=', 'attempts.conversion_job_id')
            ->where('attempts.invocation_id', $invocation->getKey())
            ->where('attempts.id', $invocation->attempt_id)
            ->where('attempts.provider', $invocation->provider)
            ->where('attempts.provider_account', $invocation->provider_account)
            ->where(function ($query) use ($invocation): void {
                $query->where('jobs.file_id', $invocation->origin_id)
                    ->orWhere('jobs.chat_attachment_id', $invocation->origin_id);
            })
            ->where('jobs.status', 'running')
            ->where('jobs.invocation_id', $invocation->getKey())
            ->where('jobs.id', $invocation->logical_request_id)
            ->where('jobs.claim_token', $source->claimToken)
            ->where('jobs.fence', $source->fence)
            ->where('jobs.active_attempt_id', $invocation->attempt_id)
            ->whereRaw('jobs.lease_expires_at > '.(DB::getDriverName() === 'pgsql' ? 'clock_timestamp()' : 'CURRENT_TIMESTAMP'))
            ->whereIn('attempts.status', ['prepared', 'submitting', 'accepted'])
            ->lockForUpdate()
            ->first();

        if (! $live) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    private function invocationLeaseLive(AiInvocation $invocation): bool
    {
        return DB::table('ai_invocations')
            ->where('id', $invocation->getKey())
            ->whereRaw('lease_expires_at > '.(DB::getDriverName() === 'pgsql' ? 'clock_timestamp()' : 'CURRENT_TIMESTAMP'))
            ->exists();
    }

    private function leaseLive(mixed $leaseExpiresAt): bool
    {
        if (! is_string($leaseExpiresAt)) {
            return false;
        }

        $databaseNow = CarbonImmutable::parse(DB::scalar(
            DB::getDriverName() === 'pgsql' ? 'SELECT clock_timestamp()' : 'SELECT CURRENT_TIMESTAMP',
        ));

        return CarbonImmutable::parse($leaseExpiresAt)->greaterThan($databaseNow);
    }

    public function assertContextBindings(ReservationContext $context): string
    {
        $project = $this->project($context->projectId);
        $this->apiKey($context->projectId, $context->apiKeyId);

        if ((string) $project->company_id !== $context->companyId) {
            throw new BillingException('billing_context_mismatch', 409);
        }

        if ($context->workspaceId !== null) {
            $workspace = DB::table('workspaces')
                ->where('id', $context->workspaceId)
                ->where('project_id', $context->projectId)
                ->whereNull('deleted_at')
                ->exists();

            if (! $workspace) {
                throw new BillingException('billing_context_mismatch', 409);
            }
        }

        if ($context->chatId !== null) {
            $chat = DB::table('chats')
                ->where('id', $context->chatId)
                ->where('project_id', $context->projectId)
                ->where('workspace_id', $context->workspaceId)
                ->whereNull('deleted_at')
                ->exists();

            if (! $chat) {
                throw new BillingException('billing_context_mismatch', 409);
            }
        }

        return (string) $project->company_id;
    }

    private function assertProtectedAttemptIdentity(object $attempt, AiInvocation $invocation, ReservationContext $context): void
    {
        $same = (string) $attempt->project_id === (string) $invocation->project_id
            && (string) $attempt->api_key_id === (string) $invocation->api_key_id
            && (string) $attempt->workspace_id === (string) $invocation->workspace_id
            && (string) $attempt->chat_id === (string) $context->chatId
            && (string) $attempt->turn_id === (string) $context->turnId
            && (string) $attempt->turn_id === (string) $invocation->origin_id
            && (string) $attempt->id === (string) $invocation->attempt_id;

        if (! $same) {
            throw new BillingException('billing_source_mismatch', 409);
        }
    }

    private function assertProtectedAttemptLive(object $attempt, CarbonImmutable $databaseNow): void
    {
        if ((string) ($attempt->status ?? '') !== 'reserved'
            || ($attempt->submitted_at ?? null) !== null
            || ($attempt->completed_at ?? null) !== null
            || ($attempt->receipt_sealed ?? null) !== null
            || ($attempt->expires_at ?? null) === null) {
            throw new BillingException('billing_source_unbound', 409);
        }

        try {
            $expiresAt = CarbonImmutable::parse((string) $attempt->expires_at);
        } catch (\Throwable) {
            throw new BillingException('billing_source_unbound', 409);
        }

        if ($expiresAt->lessThanOrEqualTo($databaseNow)) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    private function protectedProof(AiInvocation $invocation, object $attempt): array
    {
        $metadata = is_array($invocation->metadata) ? $invocation->metadata : [];
        $proof = $metadata['protected_ocr'] ?? null;
        $attemptPages = $attempt->prepared_pages === null ? null : (int) $attempt->prepared_pages;

        if (! is_array($proof)
            || ($proof['attempt_id'] ?? null) !== (string) $attempt->id
            || ($proof['input_id'] ?? null) !== (string) $attempt->input_id
            || ($proof['attachment_id'] ?? null) !== (string) $attempt->attachment_id
            || ($proof['revision'] ?? null) !== (int) $attempt->revision
            || ($proof['original_sha256'] ?? null) !== (string) $attempt->original_sha256
            || ($proof['original_bytes'] ?? null) !== (int) $attempt->original_bytes
            || ($proof['source_format'] ?? null) !== (string) ($attempt->prepared_source_format ?? '')
            || ($proof['prepared_kind'] ?? null) !== (string) ($attempt->prepared_kind ?? '')
            || ($proof['prepared_sha256'] ?? null) !== (string) ($attempt->prepared_sha256 ?? '')
            || ($proof['prepared_bytes'] ?? null) !== (int) ($attempt->prepared_bytes ?? 0)
            || array_key_exists('prepared_pages', $proof) === false
            || $proof['prepared_pages'] !== $attemptPages) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $kind = (string) ($attempt->prepared_kind ?? '');
        $format = (string) ($attempt->prepared_source_format ?? '');

        if ($kind === 'direct') {
            if ($format !== 'pdf'
                || ! hash_equals((string) $attempt->original_sha256, (string) $attempt->prepared_sha256)
                || (int) $attempt->original_bytes !== (int) $attempt->prepared_bytes) {
                throw new BillingException('billing_source_mismatch', 409);
            }

            return $proof;
        }

        if ($kind === 'docx_pdf') {
            if ($format !== 'docx'
                || $attemptPages === null
                || $attemptPages < 1
                || hash_equals((string) $attempt->original_sha256, (string) $attempt->prepared_sha256)) {
                throw new BillingException('billing_source_mismatch', 409);
            }

            return $proof;
        }

        if ($kind === 'spreadsheet_pdf') {
            if (! in_array($format, ['csv', 'xlsx'], true)
                || $attemptPages === null
                || $attemptPages < 1
                || hash_equals((string) $attempt->original_sha256, (string) $attempt->prepared_sha256)) {
                throw new BillingException('billing_source_mismatch', 409);
            }

            return $proof;
        }

        throw new BillingException('billing_source_mismatch', 409);
    }

    private function protectedInput(object $attempt, ReservationContext $context, CarbonImmutable $databaseNow): object
    {
        $input = DB::table('chat_message_inputs')
            ->where('id', (string) $attempt->input_id)
            ->lockForUpdate()
            ->first();

        if ($input === null
            || (string) $input->project_id !== (string) $attempt->project_id
            || (string) $input->api_key_id !== (string) $attempt->api_key_id
            || (string) $input->workspace_id !== (string) $attempt->workspace_id
            || (string) $input->chat_id !== (string) $attempt->chat_id
            || (string) ($input->turn_id ?? '') !== (string) $attempt->turn_id
            || (string) ($input->turn_id ?? '') !== (string) $context->turnId
            || ($input->snapshot_state ?? 'ready') !== 'ready'
            || ($input->accepted_at ?? null) === null
            || ! is_numeric($input->retention_days ?? null)
            || (int) $input->retention_days < 0) {
            throw new BillingException('billing_source_unbound', 409);
        }

        try {
            $acceptedAt = CarbonImmutable::parse((string) $input->accepted_at);
        } catch (\Throwable) {
            throw new BillingException('billing_source_unbound', 409);
        }

        if ($acceptedAt->addDays((int) $input->retention_days)->lessThanOrEqualTo($databaseNow)) {
            throw new BillingException('billing_source_unbound', 409);
        }

        return $input;
    }

    private function protectedSource(object $attempt, ReservationContext $context, array $proof, CarbonImmutable $databaseNow): ChatAttachment
    {
        $source = ChatAttachment::query()
            ->whereKey((string) $attempt->attachment_id)
            ->lockForUpdate()
            ->first();

        if ($source === null
            || (string) $source->project_id !== (string) $attempt->project_id
            || (string) $source->chat_id !== (string) $attempt->chat_id
            || (string) $source->workspace_id !== (string) $attempt->workspace_id
            || (int) $source->source_revision !== (int) $attempt->revision
            || ! hash_equals((string) $source->original_sha256, (string) $attempt->original_sha256)
            || (int) $source->byte_size !== (int) $attempt->original_bytes
            || $source->lifecycle !== 'ready'
            || $source->withdrawn_at !== null
            || $source->expires_at === null
            || $source->expires_at->lessThanOrEqualTo($databaseNow)) {
            throw new BillingException('billing_source_unbound', 409);
        }

        $format = $source->metadata['format'] ?? null;
        $expectedMime = match ($format) {
            'pdf' => 'application/pdf',
            'docx' => 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
            'csv' => 'text/csv',
            'xlsx' => 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
            default => null,
        };

        if ($expectedMime === null || $format !== ($proof['source_format'] ?? null) || (string) $source->mime_type !== $expectedMime) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        return $source;
    }

    private function assertProtectedPin(object $input, object $attempt): void
    {
        $limit = ConversionMemory::limit((int) config('wiki_conversion.provider_response_max_bytes', 8388608), 32);
        $manifest = $this->protectedSnapshot($input->manifest ?? null, $limit);
        $private = $this->protectedSnapshot($input->private_files ?? '[]', $limit);
        $manifestHits = 0;
        $privateHits = 0;
        $manifestEntry = null;
        $privateEntry = null;

        foreach ($manifest as $entry) {
            if (is_array($entry) && ($entry['attachment_id'] ?? null) === (string) $attempt->attachment_id) {
                $manifestEntry = $entry;
                $manifestHits++;
            }
        }

        foreach ($private as $entry) {
            if (is_array($entry) && ($entry['attachment_id'] ?? null) === (string) $attempt->attachment_id) {
                $privateEntry = $entry;
                $privateHits++;
            }
        }

        if (! is_array($manifestEntry) || ! is_array($privateEntry) || $manifestHits !== 1 || $privateHits !== 1
            || ($manifestEntry['mode'] ?? null) !== 'ocr_text'
            || ($manifestEntry['revision'] ?? null) !== (int) $attempt->revision
            || ($manifestEntry['sha256'] ?? null) !== (string) $attempt->original_sha256
            || ($manifestEntry['bytes'] ?? null) !== (int) $attempt->original_bytes
            || ($privateEntry['sha256'] ?? null) !== (string) $attempt->original_sha256
            || ($privateEntry['bytes'] ?? null) !== (int) $attempt->original_bytes) {
            throw new BillingException('billing_source_mismatch', 409);
        }
    }

    private function protectedSnapshot(mixed $raw, int $limit): array
    {
        if (is_array($raw)) {
            $decoded = $raw;
        } elseif (is_string($raw)) {
            if ($raw === '' || strlen($raw) > $limit) {
                throw new BillingException('billing_source_unbound', 409);
            }

            try {
                $decoded = json_decode($raw, true, 64, JSON_THROW_ON_ERROR);
            } catch (\Throwable) {
                throw new BillingException('billing_source_unbound', 409);
            }
        } else {
            throw new BillingException('billing_source_unbound', 409);
        }

        if (! is_array($decoded) || ! array_is_list($decoded)) {
            throw new BillingException('billing_source_unbound', 409);
        }

        return $decoded;
    }

    private function assertProtectedTurnClaim(ReservationContext $context, ReservationSource $source, AiInvocation $invocation, CarbonImmutable $databaseNow): void
    {
        if (! is_string($invocation->owner_token) || ! hash_equals($invocation->owner_token, (string) $source->ownerToken)) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $journal = DB::table('execution_turn_journal')
            ->where('turn_id', $context->turnId)
            ->where('project_id', $context->projectId)
            ->where('api_key_id', $context->apiKeyId)
            ->where('workspace_id', $context->workspaceId)
            ->where('chat_id', $context->chatId)
            ->where('status', 'running')
            ->where('claim_token', $source->claimToken)
            ->where('fence', $source->fence)
            ->lockForUpdate()
            ->first();

        if ($journal === null || ($journal->lease_expires_at ?? null) === null) {
            throw new BillingException('billing_source_unbound', 409);
        }

        try {
            $leaseExpiresAt = CarbonImmutable::parse((string) $journal->lease_expires_at);
        } catch (\Throwable) {
            throw new BillingException('billing_source_unbound', 409);
        }

        if ($leaseExpiresAt->lessThanOrEqualTo($databaseNow)) {
            throw new BillingException('billing_source_unbound', 409);
        }

        $payload = $journal->completion_payload ?? null;
        if (is_string($payload)) {
            try {
                $payload = json_decode($payload, true, 64, JSON_THROW_ON_ERROR);
            } catch (\Throwable) {
                throw new BillingException('billing_source_unbound', 409);
            }
        }

        if (! is_array($payload) || ($payload['anonymize'] ?? null) !== true) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    private function assertProtectedScope(ReservationContext $context): void
    {
        $scope = DB::table('ai_usage_scopes')
            ->where('origin_type', 'turn')
            ->where('origin_id', $context->turnId)
            ->where('project_id', $context->projectId)
            ->where('api_key_id', $context->apiKeyId)
            ->where('workspace_id', $context->workspaceId)
            ->where('chat_id', $context->chatId)
            ->where('status', 'open')
            ->whereNull('close_requested_at')
            ->lockForUpdate()
            ->first();

        if ($scope === null) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    private function protectedDatabaseNow(): CarbonImmutable
    {
        return CarbonImmutable::parse(DB::scalar(DB::getDriverName() === 'pgsql' ? 'SELECT clock_timestamp()' : 'SELECT CURRENT_TIMESTAMP'));
    }

    private function project(string $projectId): Project
    {
        $project = Project::query()->with('company')->whereKey($projectId)->first();

        if ($project === null || $project->company === null) {
            throw new BillingException('billing_project_not_found', 404);
        }

        return $project;
    }

    private function apiKey(string $projectId, string $apiKeyId): ApiKey
    {
        $apiKey = ApiKey::query()
            ->whereKey($apiKeyId)
            ->where('project_id', $projectId)
            ->whereNull('revoked_at')
            ->where(function ($query): void {
                $query->whereNull('expires_at')->orWhere('expires_at', '>', now());
            })
            ->lockForUpdate()
            ->first();

        if ($apiKey === null) {
            throw new BillingException('billing_api_key_not_found', 404);
        }

        return $apiKey;
    }
}
