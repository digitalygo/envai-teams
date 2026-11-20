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
        $project = $this->project($context->projectId);
        $this->apiKey($context->projectId, $context->apiKeyId);

        if ((string) $project->company_id !== $context->companyId) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        return $source->isAiInvocation()
            ? $this->aiBinding($context, $source)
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

    private function aiBinding(ReservationContext $context, ReservationSource $source): SourceBinding
    {
        $invocation = AiInvocation::query()->whereKey($source->sourceId)->lockForUpdate()->first();

        if ($invocation === null || $invocation->project_id !== $context->projectId || $invocation->api_key_id !== $context->apiKeyId) {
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
            return SettlementEvidence::unknown(null, null, 'usage:'.$reservation->invocation_id.':none', 'unknown_cost');
        }

        if ($observationId !== null && $observationId !== (string) $observation->getKey()) {
            throw new BillingException('billing_settlement_mismatch', 409);
        }

        $key = 'usage:'.$observation->getKey();
        $currency = is_string($observation->currency) ? strtoupper($observation->currency) : null;
        $amount = $observation->amount === null ? null : Money::fromDecimal((string) $observation->amount);

        if ((string) $observation->provenance === 'unknown' || $amount === null || $currency === null) {
            return SettlementEvidence::unknown($currency, (string) $observation->getKey(), $key, 'unknown_cost');
        }

        if ($amount->isNegative()) {
            return SettlementEvidence::unknown($currency, (string) $observation->getKey(), $key, 'negative_cost');
        }

        if (! $this->config->supportsProviderCostCurrency($currency)) {
            return SettlementEvidence::unknown($currency, (string) $observation->getKey(), $key, 'unsupported_currency');
        }

        return SettlementEvidence::known(
            $amount,
            $amount->toDecimalString(),
            $currency,
            (string) $observation->getKey(),
            $key,
        );
    }

    private function mediaSettlementEvidence(BillingReservation $reservation, ?string $observationId): SettlementEvidence
    {
        $request = ImageGenerationRequestRecord::query()->whereKey($reservation->image_generation_request_id)->first();

        if ($request === null) {
            throw new BillingException('billing_settlement_mismatch', 409);
        }

        $day = $request->created_at->copy()->utc()->toDateString();
        $hasPolicyPin = $this->fallbackPolicy->hasPolicyPin($request);

        if ($observationId !== null) {
            if ($hasPolicyPin) {
                throw new BillingException('billing_settlement_mismatch', 409);
            }

            $attempt = ImageGenerationAttemptRecord::query()
                ->whereKey($observationId)
                ->where('request_id', $request->getKey())
                ->first();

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
                $this->fallbackPolicy->freezeIfEligible($request);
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

        $attempts = ImageGenerationAttemptRecord::query()
            ->where('request_id', $request->getKey())
            ->get();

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
        if ($attempt->submitted_at !== null || $attempt->provider_request_id !== null || $attempt->provider_job_id !== null) {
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
