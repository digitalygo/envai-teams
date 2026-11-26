<?php

declare(strict_types=1);

namespace App\Services\Billing\Integration;

use App\Models\AiInvocation;
use App\Models\ApiKey;
use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Models\ChatAttachment;
use App\Models\ConversionSource;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Models\UsageCostObservation;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Routing\RoutingDecisionData;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\BillingWalletService;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSnapshot;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Internal\BillingInternalService;
use App\Services\Billing\Internal\Quote\ConversionQuoteService;
use App\Services\Billing\Internal\Quote\ImageGenerationQuoteService;
use App\Services\Billing\Money;
use App\Services\Wiki\Conversion\ConversionOwner;
use Carbon\CarbonImmutable;
use Closure;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Facades\Storage;

final class BillingIntegrationService
{
    public function __construct(
        private readonly BillingConfig $config,
        private readonly BillingLedger $ledger,
        private readonly ImageGenerationQuoteService $imageQuotes,
        private readonly ConversionQuoteService $conversionQuotes,
    ) {}

    public function reserveImageGeneration(
        ImageGenerationRequestRecord $record,
        ImageGenerationRequestData $request,
        RoutingDecisionData $decision,
    ): ?ReservationSnapshot {
        if (! $this->config->enabled()) {
            return null;
        }

        $this->assertBillingSchemaAvailable();
        $project = Project::query()->with('company')->whereKey($record->project_id)->first();

        if ($project === null || $project->company === null) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $quote = $this->imageQuotes->quote($record, $request, $decision);
        $context = new ReservationContext(
            (string) $project->company_id,
            (string) $record->project_id,
            (string) $record->api_key_id,
            null,
            null,
            null,
            'media_generation',
            (string) $record->getKey(),
        );

        try {
            return $this->ledger->reserve(
                $context,
                new ReservationSource('media_generation', (string) $record->getKey(), null, null, null),
                $quote->maximumAmount,
                'media_generation:'.$record->getKey(),
            );
        } catch (BillingException $exception) {
            if ($exception->status !== 402) {
                throw $exception;
            }

            throw new BillingException($exception->errorCode, $exception->status, ['quote_max_amount' => $quote->maximumAmount]);
        }
    }

    public function assertImageGenerationReserved(ImageGenerationRequestRecord $record): void
    {
        if (! $this->config->enabled()) {
            return;
        }

        $this->assertBillingSchemaAvailable();
        $reservation = BillingReservation::query()
            ->where('image_generation_request_id', $record->getKey())
            ->whereIn('status', [BillingReservation::STATUS_HELD, BillingReservation::STATUS_UNKNOWN])
            ->first();

        if ($reservation === null) {
            throw new BillingException('billing_reservation_required', 503);
        }
    }

    public function reserveConversion(
        AiInvocation $invocation,
        FileConversionAttempt $attempt,
        FileConversionJob $claim,
    ): ?ReservationSnapshot {
        if (! $this->config->enabled()) {
            return null;
        }

        $this->assertBillingSchemaAvailable();
        $persistedInvocation = AiInvocation::query()->whereKey($invocation->getKey())->first();

        if ($persistedInvocation === null) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $callerIsMistralOcr = $invocation->provider === 'mistral' && $invocation->purpose === 'ocr';
        $persistedIsMistralOcr = $persistedInvocation->provider === 'mistral' && $persistedInvocation->purpose === 'ocr';

        if ($callerIsMistralOcr !== $persistedIsMistralOcr) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if ($persistedIsMistralOcr) {
            $persistedAttempt = FileConversionAttempt::query()->whereKey($attempt->getKey())->first();

            if ($persistedAttempt === null) {
                throw new BillingException('billing_source_mismatch', 409);
            }

            $this->assertMistralOcrCallerBinding($invocation, $attempt, $claim, $persistedInvocation, $persistedAttempt);
            $context = $this->conversionContext($persistedInvocation);
            $source = new ReservationSource(
                'ai_invocation',
                (string) $persistedInvocation->getKey(),
                (string) $persistedInvocation->owner_token,
                (string) $claim->claim_token,
                (int) $claim->fence,
            );

            return $this->ledger->admitMistralOcr($context, $source, 'invocation:'.$persistedInvocation->getKey());
        }

        $context = $this->conversionContext($invocation);
        $source = new ReservationSource(
            'ai_invocation',
            (string) $invocation->getKey(),
            (string) $invocation->owner_token,
            (string) $claim->claim_token,
            (int) $claim->fence,
        );
        $quote = $this->conversionQuotes->quote($invocation, $attempt->metadata);

        try {
            return $this->ledger->reserve(
                $context,
                $source,
                $quote->maximumAmount,
                'invocation:'.$invocation->getKey(),
            );
        } catch (BillingException $exception) {
            if ($exception->status !== 402) {
                throw $exception;
            }

            throw new BillingException($exception->errorCode, $exception->status, ['quote_max_amount' => $quote->maximumAmount]);
        }
    }

    public function refreshPreparedMistralOcrOwnership(
        ConversionSource $source,
        FileConversionJob $previous,
        FileConversionJob $claim,
        CarbonImmutable $databaseNow,
    ): void {
        if (! $this->config->enabled() || ! Schema::hasTable('billing_reservations')) {
            return;
        }

        if (DB::transactionLevel() === 0) {
            throw new \LogicException('Mistral OCR ownership refresh requires an active transaction.');
        }

        $persistedClaim = FileConversionJob::query()->whereKey($claim->getKey())->lockForUpdate()->first();

        if ($persistedClaim === null
            || $persistedClaim->status !== 'running'
            || $persistedClaim->status !== $claim->status
            || $persistedClaim->claim_token === null
            || $persistedClaim->claim_token !== $claim->claim_token
            || $persistedClaim->claim_token === $previous->claim_token
            || $persistedClaim->fence !== $claim->fence
            || $persistedClaim->fence !== $previous->fence + 1
            || $persistedClaim->lease_expires_at === null
            || $claim->lease_expires_at === null
            || ! $persistedClaim->lease_expires_at->equalTo($claim->lease_expires_at)
            || ! $persistedClaim->lease_expires_at->greaterThan($databaseNow)
            || $persistedClaim->active_attempt_id !== $claim->active_attempt_id
            || $persistedClaim->invocation_id !== $claim->invocation_id
            || $persistedClaim->file_id !== $claim->file_id
            || $persistedClaim->chat_attachment_id !== $claim->chat_attachment_id) {
            return;
        }

        $claim = $persistedClaim;

        if ((string) $previous->getKey() !== (string) $claim->getKey()
            || $previous->claim_token === null
            || $previous->fence < 1
            || $previous->lease_expires_at === null
            || $previous->lease_expires_at->greaterThan($databaseNow)
            || $claim->claim_token === null
            || $claim->claim_token === $previous->claim_token
            || $claim->fence !== $previous->fence + 1
            || $claim->status !== 'running'
            || $claim->lease_expires_at === null
            || ! $claim->lease_expires_at->greaterThan($databaseNow)
            || $source->project_id === null
            || $source->api_key_id === null
            || $source->workspace_id === null
            || $source->withdrawn_at !== null
            || $source->deleted_at !== null
            || ($source instanceof ChatAttachment && ($source->lifecycle === 'deleting' || $source->lifecycle === 'deleted' || ! $source->expires_at?->greaterThan($databaseNow)))
            || ($source instanceof WikiSource && in_array($source->lifecycle, ['outbox', 'deleting', 'deleted'], true))) {
            return;
        }

        $ownsSource = $source instanceof ChatAttachment
            ? $claim->file_id === null && $claim->chat_attachment_id === $source->getKey()
            : $claim->chat_attachment_id === null && $claim->file_id === $source->getKey();

        if (! $ownsSource || $claim->active_attempt_id === null || $claim->invocation_id === null) {
            return;
        }

        $attempt = FileConversionAttempt::query()->whereKey($claim->active_attempt_id)->lockForUpdate()->first();

        if ($attempt === null || $attempt->status !== 'prepared' || $attempt->provider !== 'mistral' || $attempt->conversion_job_id !== $claim->getKey() || $attempt->invocation_id === null || $attempt->invocation_id !== $claim->invocation_id) {
            return;
        }

        $invocation = AiInvocation::query()->whereKey($attempt->invocation_id)->lockForUpdate()->first();

        if ($invocation === null
            || $invocation->status !== 'prepared'
            || $invocation->provider !== 'mistral'
            || $invocation->purpose !== 'ocr'
            || $invocation->requested_model !== 'mistral-ocr-4-1'
            || $invocation->origin_type !== 'upload'
            || $invocation->origin_id !== ConversionOwner::scopeId($source)
            || $invocation->project_id !== $source->project_id
            || $invocation->api_key_id !== $source->api_key_id
            || $invocation->workspace_id !== $source->workspace_id
            || $invocation->logical_request_id !== $claim->getKey()
            || $invocation->attempt_id !== $attempt->getKey()
            || $invocation->owner_token !== $previous->claim_token
            || $invocation->lease_expires_at === null
            || $invocation->lease_expires_at->greaterThan($databaseNow)
            || $attempt->provider_account !== $invocation->provider_account
            || $claim->active_attempt_id !== $attempt->getKey()) {
            return;
        }

        if ($invocation->provider_request_id !== null
            || $invocation->resolved_model !== null
            || $invocation->finished_at !== null
            || $invocation->error_code !== null
            || ! is_array($invocation->usage)
            || $invocation->usage !== []
            || $claim->provider_request_id !== null
            || $claim->transcription_id !== null
            || $claim->output_handle !== null
            || $claim->output_revision !== null
            || $claim->output_checksum !== null
            || isset($claim->metadata['result'])
            || isset($claim->metadata['result_sha256'])
            || $attempt->request_id !== null
            || $attempt->transcription_id !== null
            || $attempt->callback_storage_key !== null
            || $attempt->callback_sha256 !== null
            || $attempt->callback_received_at !== null
            || $attempt->output_handle !== null
            || $attempt->output_revision !== null
            || $attempt->output_checksum !== null
            || isset($attempt->metadata['provider_request_id'])
            || isset($attempt->metadata['result'])
            || UsageCostObservation::query()->where('invocation_id', $invocation->getKey())->exists()) {
            return;
        }

        $spoolPrefix = 'wiki-conversion-spool/'.$source->workspace_id.'/'.$source->getKey().'/'.$attempt->getKey();

        if (Storage::disk($source->storage_disk)->files($spoolPrefix) !== []) {
            return;
        }

        $project = Project::query()->with('company')->whereKey($source->project_id)->first();
        $workspaceExists = Workspace::query()->whereKey($source->workspace_id)->where('project_id', $source->project_id)->whereNull('deleted_at')->exists();
        $keyExists = ApiKey::query()->whereKey($source->api_key_id)->where('project_id', $source->project_id)->exists();
        $chatId = $source instanceof ChatAttachment ? (string) $source->chat_id : null;
        $scope = DB::table('ai_usage_scopes')
            ->where('origin_type', 'upload')
            ->where('origin_id', $invocation->origin_id)
            ->where('project_id', $source->project_id)
            ->where('api_key_id', $source->api_key_id)
            ->where('workspace_id', $source->workspace_id)
            ->where('status', 'open')
            ->whereNull('close_requested_at')
            ->first();

        if ($project === null
            || $project->company === null
            || $project->deleted_at !== null
            || $project->company->deleted_at !== null
            || ! $workspaceExists
            || ! $keyExists
            || $scope === null
            || $scope->chat_id !== $chatId) {
            return;
        }

        $wallet = BillingWallet::query()->where('company_id', $project->company_id)->lockForUpdate()->first();

        if ($wallet === null) {
            return;
        }

        $reservation = BillingReservation::query()
            ->where('source_kind', BillingReservation::SOURCE_AI_INVOCATION)
            ->where('source_id', $invocation->getKey())
            ->lockForUpdate()
            ->first();

        if ($reservation === null) {
            return;
        }

        $mode = (string) ($reservation->admission_mode ?? BillingReservation::ADMISSION_MODE_RESERVED);
        $amount = Money::fromDecimal((string) $reservation->max_amount);
        $validAdmission = match ($mode) {
            BillingReservation::ADMISSION_MODE_RESERVED => $amount->isPositive(),
            BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD => $amount->isZero(),
            default => false,
        };
        $reservationMatches = $reservation->status === BillingReservation::STATUS_HELD
            && $reservation->company_id === (string) $project->company_id
            && $reservation->project_id === (string) $source->project_id
            && $reservation->api_key_id === (string) $source->api_key_id
            && $reservation->workspace_id === (string) $source->workspace_id
            && $reservation->chat_id === $chatId
            && $reservation->turn_id === null
            && $reservation->origin_type === 'upload'
            && $reservation->origin_id === $invocation->origin_id
            && $reservation->source_kind === BillingReservation::SOURCE_AI_INVOCATION
            && $reservation->source_id === (string) $invocation->getKey()
            && $reservation->invocation_id === (string) $invocation->getKey()
            && $reservation->image_generation_request_id === null
            && $reservation->owner_token === $previous->claim_token
            && $reservation->claim_token === $previous->claim_token
            && (int) $reservation->fence === $previous->fence
            && $reservation->currency === BillingConfig::CURRENCY
            && $reservation->idempotency_key === 'invocation:'.$invocation->getKey()
            && $validAdmission;

        if (! $reservationMatches) {
            return;
        }

        $updatedInvocation = DB::table('ai_invocations')->where('id', $invocation->getKey())->update([
            'owner_token' => $claim->claim_token,
            'lease_expires_at' => $claim->lease_expires_at,
        ]);
        $updatedReservation = DB::table('billing_reservations')->where('id', $reservation->getKey())->update([
            'owner_token' => $claim->claim_token,
            'claim_token' => $claim->claim_token,
            'fence' => $claim->fence,
        ]);

        if ($updatedInvocation !== 1 || $updatedReservation !== 1) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    public function assertConversionSubmissionAdmission(
        FileConversionAttempt $attempt,
        FileConversionJob $claim,
    ): void {
        if (! $this->config->enabled()) {
            return;
        }

        $this->assertBillingSchemaAvailable();
        $persistedAttempt = FileConversionAttempt::query()->whereKey($attempt->getKey())->first();

        if ($persistedAttempt === null) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $invocation = AiInvocation::query()->whereKey($persistedAttempt->invocation_id)->first();

        if ($invocation === null) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if ($invocation->provider !== 'mistral' || $invocation->purpose !== 'ocr') {
            return;
        }

        $this->assertMistralOcrCallerBinding($invocation, $attempt, $claim, $invocation, $persistedAttempt);

        $this->ledger->recheckMistralOcrAdmission(
            $this->conversionContext($invocation),
            new ReservationSource(
                'ai_invocation',
                (string) $invocation->getKey(),
                (string) $invocation->owner_token,
                (string) $claim->claim_token,
                (int) $claim->fence,
            ),
        );
    }

    private function assertMistralOcrCallerBinding(
        AiInvocation $invocation,
        FileConversionAttempt $attempt,
        FileConversionJob $claim,
        AiInvocation $persistedInvocation,
        FileConversionAttempt $persistedAttempt,
    ): void {
        foreach ([
            'provider',
            'purpose',
            'project_id',
            'api_key_id',
            'workspace_id',
            'origin_type',
            'origin_id',
            'provider_account',
            'requested_model',
            'logical_request_id',
            'attempt_id',
            'owner_token',
        ] as $field) {
            if ($invocation->{$field} !== $persistedInvocation->{$field}) {
                throw new BillingException('billing_source_mismatch', 409);
            }
        }

        if ($persistedAttempt->status !== 'prepared'
            || $persistedAttempt->provider !== 'mistral'
            || $persistedAttempt->conversion_job_id !== $persistedInvocation->logical_request_id
            || $persistedInvocation->attempt_id !== $persistedAttempt->getKey()
            || (string) $claim->getKey() !== (string) $persistedInvocation->logical_request_id
            || $attempt->invocation_id !== $persistedAttempt->invocation_id
            || $attempt->provider !== $persistedAttempt->provider
            || $attempt->provider_account !== $persistedAttempt->provider_account
            || $attempt->conversion_job_id !== $persistedAttempt->conversion_job_id
            || $attempt->getKey() !== $persistedAttempt->getKey()) {
            throw new BillingException('billing_source_mismatch', 409);
        }
    }

    private function conversionContext(AiInvocation $invocation): ReservationContext
    {
        $project = Project::query()->with('company')->whereKey($invocation->project_id)->first();
        $scope = DB::table('ai_usage_scopes')
            ->where('origin_type', $invocation->origin_type)
            ->where('origin_id', $invocation->origin_id)
            ->where('project_id', $invocation->project_id)
            ->where('api_key_id', $invocation->api_key_id)
            ->where('workspace_id', $invocation->workspace_id)
            ->first();

        if ($project === null || $project->company === null || $scope === null) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        return new ReservationContext(
            (string) $project->company_id,
            (string) $invocation->project_id,
            (string) $invocation->api_key_id,
            (string) $invocation->workspace_id,
            is_string($scope->chat_id) ? $scope->chat_id : null,
            null,
            (string) $invocation->origin_type,
            (string) $invocation->origin_id,
        );
    }

    public function settleAiInvocation(string $invocationId): void
    {
        if (! Schema::hasTable('billing_reservations')) {
            return;
        }

        $reservation = BillingReservation::query()
            ->where('invocation_id', $invocationId)
            ->first();

        if ($reservation === null || $reservation->status === BillingReservation::STATUS_RELEASED) {
            return;
        }

        $result = $this->ledger->settle((string) $reservation->getKey());

        if (! $result->unknown) {
            app(BillingInternalService::class)->thresholdNotices($result->reservation);
        }
    }

    public function releaseInvocationNoCall(string $invocationId): void
    {
        if (! Schema::hasTable('billing_reservations')) {
            return;
        }

        $reservation = BillingReservation::query()
            ->where('invocation_id', $invocationId)
            ->first();

        if ($reservation === null || $reservation->status === BillingReservation::STATUS_RELEASED) {
            return;
        }

        $this->ledger->release((string) $reservation->getKey(), 'provider_not_submitted');
    }

    public function releaseMediaGenerationBeforeSubmission(string $generationId, Closure $finalizeCancellation): bool
    {
        return DB::transaction(function () use ($generationId, $finalizeCancellation): bool {
            if (! Schema::hasTable('billing_reservations')) {
                return $finalizeCancellation();
            }

            $reservation = BillingReservation::query()
                ->where('image_generation_request_id', $generationId)
                ->first();

            if ($reservation === null) {
                return $finalizeCancellation();
            }

            app(BillingWalletService::class)->lockOrCreate((string) $reservation->company_id);

            $lockedReservation = BillingReservation::query()
                ->whereKey($reservation->getKey())
                ->lockForUpdate()
                ->first();

            if ($lockedReservation === null) {
                return $finalizeCancellation();
            }

            $cancelled = $finalizeCancellation();

            if (! $cancelled) {
                return false;
            }

            if ($lockedReservation->status !== BillingReservation::STATUS_RELEASED) {
                $this->ledger->release((string) $lockedReservation->getKey(), 'provider_not_submitted');
            }

            return true;
        });
    }

    public function settleMediaGeneration(string $generationId): void
    {
        if (! Schema::hasTable('billing_reservations')) {
            return;
        }

        $reservation = BillingReservation::query()
            ->where('image_generation_request_id', $generationId)
            ->first();

        if ($reservation === null || $reservation->status === BillingReservation::STATUS_RELEASED) {
            return;
        }

        $result = $this->ledger->settle((string) $reservation->getKey());

        if (! $result->unknown) {
            app(BillingInternalService::class)->thresholdNotices($result->reservation);
        }
    }

    private function assertBillingSchemaAvailable(): void
    {
        if (! Schema::hasTable('billing_reservations')) {
            throw new BillingException('billing_service_unavailable', 503);
        }
    }

    public function recordDenial(
        BillingException $exception,
        string $projectId,
        string $apiKeyId,
        ?string $workspaceId,
        ?string $chatId,
        ?string $turnId,
        ?string $maxAmount = null,
    ): BillingException {
        return app(BillingInternalService::class)->recordDenial(
            $exception,
            $projectId,
            $apiKeyId,
            $workspaceId,
            $chatId,
            $turnId,
            $maxAmount,
        );
    }
}
