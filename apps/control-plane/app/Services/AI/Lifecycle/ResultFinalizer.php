<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Events\AI\ImageGenerationFinalized;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Data\Responses\StoredArtifactData;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\PreSubmissionConfigurationResult;
use App\Services\AI\Helpers\BinaryImageConverter;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Billing\Integration\BillingIntegrationService;
use App\Services\Media\MediaBillingAggregateService;
use App\Services\Media\MediaClock;
use Brick\Math\BigDecimal;
use Closure;
use Illuminate\Contracts\Events\Dispatcher;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use Throwable;

final class ResultFinalizer
{
    public function __construct(
        private readonly ArtifactStorageService $artifactStorageService,
        private readonly Dispatcher $events,
        private readonly BinaryImageConverter $binaryImageConverter,
        private readonly MediaClock $clock,
        private readonly ?MediaBillingAggregateService $billingAggregates = null,
        private readonly ?Closure $afterCommit = null,
    ) {}

    public function finalizeAttempt(
        ImageGenerationAttemptRecord $attempt,
        LifecycleUpdateData $update,
    ): ImageGenerationAttemptRecord {
        if (! $update->status->isTerminal()) {
            return $attempt;
        }

        if ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal()) {
            return $attempt;
        }

        $claim = $this->claimAttempt($attempt);

        if ($claim === null) {
            return $attempt->fresh() ?? $attempt;
        }

        [$lockedAttempt, $expiresAt] = $claim;
        $files = [];
        $payload = [];

        try {
            if ($update->response !== null) {
                $targetFormat = $lockedAttempt->request_payload['format'] ?? null;
                $files = $this->artifactStorageService->persistGeneratedImagesForAttempt($lockedAttempt, $update->response, $targetFormat, $expiresAt);
                $effectiveFormat = $targetFormat
                    ?? ($files !== [] ? $this->binaryImageConverter->formatFromMimeType($files[0]->mimeType) : null);

                $payload['result_payload'] = [
                    'model' => $lockedAttempt->canonical_model,
                    'provider' => $update->response->provider,
                    'prompt' => $update->response->prompt,
                    'images' => $this->buildResultImages($update->response->images, $files),
                    'dimensions' => $update->response->dimensions?->toArray(),
                    'aspect_ratio' => $update->response->aspectRatio,
                    'format' => $effectiveFormat,
                    'quality' => $update->response->quality,
                    'warnings' => $update->response->warnings,
                ];
                $payload['result_files'] = $this->resultFileDescriptors($files);
            }

            if ($update->failure !== null) {
                $payload['error_payload'] = [
                    'code' => $update->failure->code,
                    'message' => $update->failure->message,
                    'meta' => $update->failure->meta,
                ];
                $payload['error_code'] = $update->failure->code;
            }
        } catch (Throwable $e) {
            $this->artifactStorageService->deleteStored($files);

            throw $e;
        }

        $published = false;

        try {
            $published = $this->publishAttempt($attempt, $update, $payload);
        } catch (Throwable $e) {
            $this->artifactStorageService->deleteStored($files);

            throw $e;
        }

        if (! $published) {
            $this->artifactStorageService->deleteStored($files);
        }

        return $attempt->fresh() ?? $attempt;
    }

    public function finalizePreSubmissionCancellation(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
        NormalizedFailureData $failure,
        bool $claimed = false,
    ): PreSubmissionConfigurationResult {
        $attemptId = (string) $attempt->getKey();
        $completedAt = $this->clock->now();
        $errorPayload = [
            'code' => $failure->code,
            'message' => $failure->message,
            'meta' => $failure->meta,
        ];
        $result = PreSubmissionConfigurationResult::NoOp;

        app(BillingIntegrationService::class)->releaseMediaGenerationBeforeSubmission(
            (string) $record->getKey(),
            function () use ($record, $attemptId, $claimed, $completedAt, $errorPayload, &$result): bool {
                $lockedRequest = ImageGenerationRequestRecord::query()
                    ->whereKey($record->getKey())
                    ->lockForUpdate()
                    ->first();

                if ($lockedRequest === null
                    || $lockedRequest->current_attempt_id !== $attemptId
                    || ($lockedRequest->status instanceof GenerationStatus && $lockedRequest->status->isTerminal())
                    || ! $this->clock->isActive($lockedRequest->expires_at)) {
                    return false;
                }

                $lockedAttempt = ImageGenerationAttemptRecord::query()
                    ->whereKey($attemptId)
                    ->where('request_id', $lockedRequest->getKey())
                    ->lockForUpdate()
                    ->first();

                if ($lockedAttempt === null || $lockedAttempt->superseded_at !== null || ($lockedAttempt->status instanceof GenerationStatus && $lockedAttempt->status->isTerminal())) {
                    return false;
                }

                $attemptHasProviderEvidence = $lockedAttempt->provider_request_id !== null
                    || $lockedAttempt->provider_job_id !== null
                    || $lockedAttempt->price_amount_micros !== null;
                $currentClaimMatches = $lockedAttempt->status === GenerationStatus::Submitted
                    && $lockedAttempt->submitted_at !== null
                    && ! $attemptHasProviderEvidence;
                $currentAttemptWasNotClaimed = $lockedAttempt->status === GenerationStatus::Accepted
                    && $lockedAttempt->submitted_at === null
                    && ! $attemptHasProviderEvidence;

                if (($claimed && ! $currentClaimMatches) || (! $claimed && ! $currentAttemptWasNotClaimed)) {
                    return false;
                }

                $previouslySubmitted = ImageGenerationAttemptRecord::query()
                    ->where('request_id', $lockedRequest->getKey())
                    ->where('id', '!=', $attemptId)
                    ->where(function ($query): void {
                        $query->whereNotNull('submitted_at')
                            ->orWhereNotNull('provider_request_id')
                            ->orWhereNotNull('provider_job_id')
                            ->orWhereNotNull('price_amount_micros')
                            ->orWhereIn('status', ['submitted', 'queued', 'processing', 'succeeded']);
                    })
                    ->exists();

                if ($previouslySubmitted) {
                    $lockedAttempt->forceFill([
                        'status' => GenerationStatus::Failed->value,
                        'submitted_at' => null,
                        'completed_at' => $completedAt,
                        'next_poll_at' => null,
                        'error_code' => $errorPayload['code'],
                        'error_payload' => $errorPayload,
                    ])->save();
                    $result = PreSubmissionConfigurationResult::CurrentAttemptFailed;

                    return false;
                }

                if ($lockedRequest->status !== GenerationStatus::Accepted
                    || $lockedRequest->submitted_at !== null
                    || $lockedRequest->provider_request_id !== null
                    || $lockedRequest->provider_job_id !== null
                    || $lockedRequest->price_amount_micros !== null) {
                    return false;
                }

                $lockedAttempt->forceFill([
                    'status' => GenerationStatus::Cancelled->value,
                    'submitted_at' => null,
                    'completed_at' => $completedAt,
                    'next_poll_at' => null,
                    'error_code' => $errorPayload['code'],
                    'error_payload' => $errorPayload,
                ])->save();

                $lockedRequest->forceFill([
                    'status' => GenerationStatus::Cancelled,
                    'completed_at' => $completedAt,
                    'next_poll_at' => null,
                    'error_code' => $errorPayload['code'],
                    'error_payload' => $errorPayload,
                ])->save();

                ($this->billingAggregates ?? app(MediaBillingAggregateService::class))->clearContribution($lockedRequest);
                $this->ensureDeliveryObligation($lockedRequest);
                $result = PreSubmissionConfigurationResult::Cancelled;

                return true;
            },
        );

        if ($result === PreSubmissionConfigurationResult::Cancelled) {
            $notify = fn () => $this->events->dispatch(new ImageGenerationFinalized(
                requestId: (string) $record->getKey(),
                status: GenerationStatus::Cancelled,
            ));

            if ($this->afterCommit !== null) {
                ($this->afterCommit)($notify);
            } else {
                DB::afterCommit($notify);
            }
        }

        return $result;
    }

    private function claimAttempt(ImageGenerationAttemptRecord $attempt): ?array
    {
        return DB::transaction(function () use ($attempt): ?array {
            $lockedRequest = ImageGenerationRequestRecord::query()
                ->whereKey($attempt->request_id)
                ->lockForUpdate()
                ->first();

            if ($lockedRequest === null) {
                return null;
            }

            $expiresAt = $this->requestDeadline($lockedRequest->expires_at);

            if ($expiresAt === null) {
                return null;
            }

            $locked = ImageGenerationAttemptRecord::query()
                ->whereKey($attempt->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return null;
            }

            if ($locked->status instanceof GenerationStatus && $locked->status->isTerminal()) {
                return null;
            }

            if (! $this->clock->isActive($expiresAt)) {
                return null;
            }

            return [$locked, $expiresAt];
        });
    }

    private function publishAttempt(
        ImageGenerationAttemptRecord $attempt,
        LifecycleUpdateData $update,
        array $payload,
    ): bool {
        return DB::transaction(function () use ($attempt, $update, $payload): bool {
            $lockedRequest = ImageGenerationRequestRecord::query()
                ->whereKey($attempt->request_id)
                ->lockForUpdate()
                ->first();

            if ($lockedRequest === null) {
                return false;
            }

            if ($this->requestDeadline($lockedRequest->expires_at) === null) {
                return false;
            }

            $locked = ImageGenerationAttemptRecord::query()
                ->whereKey($attempt->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return false;
            }

            if ($locked->status instanceof GenerationStatus && $locked->status->isTerminal()) {
                return false;
            }

            $completedAt = $this->clock->now();

            $payload['status'] = $update->status->value;
            $payload['completed_at'] = $completedAt;
            $payload['next_poll_at'] = null;

            if ($locked->submitted_at !== null) {
                $payload['latency_ms'] = (int) $locked->submitted_at->diffInMilliseconds($completedAt);
            }

            if (! $this->clock->isActive($lockedRequest->expires_at)) {
                return false;
            }

            $existingBreakdown = is_array($locked->price_breakdown) ? $locked->price_breakdown : [];
            $existingPolicyMarker = is_array($existingBreakdown[FallbackBillingPolicy::POLICY_KEY] ?? null)
                ? $existingBreakdown[FallbackBillingPolicy::POLICY_KEY]
                : [];
            $priorPriceRejected = ($existingPolicyMarker['price_evidence_rejected'] ?? false) === true;
            $isExplicitProviderPrice = $update->price !== null && $update->price->source === 'provider';
            $effectivePriceRejected = $update->priceEvidenceRejected
                || ($priorPriceRejected && ! $isExplicitProviderPrice);

            if ($effectivePriceRejected) {
                $payload['price_amount_micros'] = null;
                $payload['price_currency'] = null;
                $payload['price_source'] = null;
            } elseif ($update->price !== null) {
                $payload['price_amount_micros'] = $update->price->amountMicros;
                $payload['price_currency'] = $update->price->currency;
                $payload['price_source'] = $update->price->source;
                $payload['price_breakdown'] = $update->price->breakdown;
            }

            $shouldMergePolicyMarker = $effectivePriceRejected
                || ($update->status === GenerationStatus::Failed && $update->providerConfirmedFailure)
                || $update->priceObservation !== null
                || $existingPolicyMarker !== [];

            if ($shouldMergePolicyMarker) {
                if (array_key_exists('price_breakdown', $payload) && is_array($payload['price_breakdown'])) {
                    $baseBreakdown = $payload['price_breakdown'];
                    if ($existingPolicyMarker !== []) {
                        $baseBreakdown[FallbackBillingPolicy::POLICY_KEY] = $existingPolicyMarker;
                    }
                } else {
                    $baseBreakdown = $existingBreakdown;
                }

                $mergedBreakdown = FallbackBillingPolicy::mergeAttemptMarker(
                    $baseBreakdown,
                    priceObservation: $update->priceObservation,
                    priceEvidenceRejected: $effectivePriceRejected,
                    providerConfirmedFailure: $update->status === GenerationStatus::Failed && $update->providerConfirmedFailure,
                    certaintyOrigin: $update->failureCertaintyOrigin ?? 'provider_confirmed_failure',
                    clearRejectedOnSettledPrice: $isExplicitProviderPrice && ! $update->priceEvidenceRejected,
                );
                if ($mergedBreakdown !== []) {
                    $payload['price_breakdown'] = $mergedBreakdown;
                }
            }

            $locked->update($payload);
            ($this->billingAggregates ?? app(MediaBillingAggregateService::class))->reconcile($lockedRequest);

            return true;
        });
    }

    public function finalizeRequestFromAttempt(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
    ): ImageGenerationRequestRecord {
        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return $record;
        }

        if ($attempt->superseded_at !== null) {
            return $record;
        }

        if (! $attempt->status instanceof GenerationStatus || ! $attempt->status->isTerminal()) {
            return $record;
        }

        $attemptId = (string) $attempt->getKey();
        if ($record->current_attempt_id !== null && $record->current_attempt_id !== $attemptId) {
            return $record;
        }

        $rowsUpdated = 0;

        DB::transaction(function () use ($record, $attempt, $attemptId, &$rowsUpdated): void {
            $locked = ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return;
            }

            if ($this->requestDeadline($locked->expires_at) === null) {
                return;
            }

            if ($locked->current_attempt_id !== $attemptId) {
                return;
            }

            if ($locked->status instanceof GenerationStatus && $locked->status->isTerminal()) {
                return;
            }

            $payload = [
                'status' => $attempt->status->value,
                'provider' => $attempt->provider,
                'provider_driver' => $attempt->provider_driver,
                'model_driver' => $attempt->model_driver,
                'provider_request_id' => $attempt->provider_request_id,
                'provider_job_id' => $attempt->provider_job_id,
                'completed_at' => now(),
                'next_poll_at' => null,
            ];

            if ($attempt->result_payload !== null) {
                $payload['result_payload'] = $attempt->result_payload;
                $payload['result_files'] = $attempt->result_files;
            }

            if ($attempt->error_payload !== null) {
                $payload['error_payload'] = $attempt->error_payload;
                $payload['error_code'] = $attempt->error_code;
            }

            $existingPolicy = is_array($locked->price_breakdown[FallbackBillingPolicy::POLICY_KEY] ?? null)
                ? $locked->price_breakdown[FallbackBillingPolicy::POLICY_KEY]
                : null;

            if ($attempt->price_amount_micros !== null) {
                $payload['price_amount_micros'] = $attempt->price_amount_micros;
                $payload['price_currency'] = $attempt->price_currency;
                $payload['price_source'] = $attempt->price_source;
                $breakdown = is_array($attempt->price_breakdown) ? $attempt->price_breakdown : [];
                unset($breakdown[FallbackBillingPolicy::POLICY_KEY]);
                if ($existingPolicy !== null) {
                    $breakdown[FallbackBillingPolicy::POLICY_KEY] = $existingPolicy;
                }
                $payload['price_breakdown'] = $breakdown === [] ? null : $breakdown;
            }

            $pricedAttempts = ImageGenerationAttemptRecord::query()
                ->where('request_id', (string) $locked->getKey())
                ->whereNotNull('price_amount_micros')
                ->get(['price_amount_micros', 'price_currency']);

            $attemptsTotal = ImageGenerationAttemptRecord::query()
                ->where('request_id', (string) $locked->getKey())
                ->count();

            $totalMicros = DB::table('image_generation_attempts')
                ->where('request_id', (string) $locked->getKey())
                ->selectRaw('CAST(SUM(price_amount_micros) AS TEXT) AS total_micros')
                ->first()?->total_micros;

            $payload['usage'] = [
                'schema_version' => 1,
                'attempts_total' => $attemptsTotal,
                'attempts_priced' => $pricedAttempts->count(),
            ];

            $allPricedInUsd = $pricedAttempts->count() === $attemptsTotal
                && $pricedAttempts->isNotEmpty()
                && $pricedAttempts->every(fn (ImageGenerationAttemptRecord $pricedAttempt): bool => $pricedAttempt->price_currency === 'USD');
            $costUsd = is_string($totalMicros) ? MediaBillingAggregateService::decimalFromMicros($totalMicros) : null;

            if ($allPricedInUsd && $costUsd !== null && $this->fitsCostUsdColumn($costUsd)) {
                $payload['cost_usd'] = $costUsd;
            } else {
                $payload['cost_usd'] = null;
            }

            if ($locked->submitted_at !== null) {
                $payload['duration_ms'] = (int) $locked->submitted_at->diffInMilliseconds(now());
            }

            if (! $this->clock->isActive($locked->expires_at)) {
                return;
            }

            $locked->update($payload);
            ($this->billingAggregates ?? app(MediaBillingAggregateService::class))->reconcile($locked);
            $this->ensureDeliveryObligation($locked);
            $rowsUpdated = 1;
        });

        $record->refresh();

        if ($rowsUpdated > 0) {
            $this->events->dispatch(new ImageGenerationFinalized(
                requestId: (string) $record->getKey(),
                status: $attempt->status,
            ));
        }

        return $record;
    }

    /**
     * @deprecated Use attempt-level methods instead
     */
    public function finalize(
        ImageGenerationRequestRecord $record,
        LifecycleUpdateData $update,
    ): ImageGenerationRequestRecord {
        if (! $update->status->isTerminal()) {
            return $record;
        }

        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return $record;
        }

        $claim = DB::transaction(function () use ($record): ?array {
            $locked = ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return null;
            }

            if ($locked->status instanceof GenerationStatus && $locked->status->isTerminal()) {
                return null;
            }

            $expiresAt = $this->requestDeadline($locked->expires_at);

            if ($expiresAt === null) {
                return null;
            }

            return [$locked, $expiresAt];
        });

        if ($claim === null) {
            return $record->refresh();
        }

        [$locked, $expiresAt] = $claim;
        $files = [];
        $payload = [];

        try {
            if ($update->response !== null) {
                $targetFormat = $locked->request_payload['format'] ?? null;
                $files = $this->artifactStorageService->persistGeneratedImages($locked, $update->response, $targetFormat, $expiresAt);
                $effectiveFormat = $targetFormat
                    ?? ($files !== [] ? $this->binaryImageConverter->formatFromMimeType($files[0]->mimeType) : null);

                $payload['result_payload'] = [
                    'model' => $update->response->model,
                    'provider' => $update->response->provider,
                    'prompt' => $update->response->prompt,
                    'images' => $this->buildResultImages($update->response->images, $files),
                    'dimensions' => $update->response->dimensions?->toArray(),
                    'aspect_ratio' => $update->response->aspectRatio,
                    'format' => $effectiveFormat,
                    'quality' => $update->response->quality,
                    'warnings' => $update->response->warnings,
                ];
                $payload['result_files'] = $this->resultFileDescriptors($files);

                if ($update->price !== null) {
                    $payload['price_amount_micros'] = $update->price->amountMicros;
                    $payload['price_currency'] = $update->price->currency;
                    $payload['price_source'] = $update->price->source;
                    $payload['price_breakdown'] = $update->price->breakdown;
                }
            }

            if ($update->failure !== null) {
                $payload['error_payload'] = [
                    'code' => $update->failure->code,
                    'message' => $update->failure->message,
                    'meta' => $update->failure->meta,
                ];
                $payload['error_code'] = $update->failure->code;
            }
        } catch (Throwable $e) {
            $this->artifactStorageService->deleteStored($files);

            throw $e;
        }

        $didFinalize = false;

        try {
            $didFinalize = $this->publishRequest($record, $update, $payload);
        } catch (Throwable $e) {
            $this->artifactStorageService->deleteStored($files);

            throw $e;
        }

        if (! $didFinalize) {
            $this->artifactStorageService->deleteStored($files);

            return $record->refresh();
        }

        $this->events->dispatch(new ImageGenerationFinalized(
            requestId: (string) $record->getKey(),
            status: $update->status,
        ));

        return $record->refresh();
    }

    private function publishRequest(
        ImageGenerationRequestRecord $record,
        LifecycleUpdateData $update,
        array $payload,
    ): bool {
        return DB::transaction(function () use ($record, $update, $payload): bool {
            $locked = ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return false;
            }

            if ($locked->status instanceof GenerationStatus && $locked->status->isTerminal()) {
                return false;
            }

            if ($this->requestDeadline($locked->expires_at) === null) {
                return false;
            }

            $payload['status'] = $update->status->value;
            $payload['completed_at'] = now();
            $payload['next_poll_at'] = null;

            if (! $this->clock->isActive($locked->expires_at)) {
                return false;
            }

            $locked->update($payload);
            ($this->billingAggregates ?? app(MediaBillingAggregateService::class))->reconcile($locked);
            $this->ensureDeliveryObligation($locked);

            return true;
        });
    }

    private function fitsCostUsdColumn(string $costUsd): bool
    {
        $amount = BigDecimal::of($costUsd);

        return $amount->compareTo(BigDecimal::zero()) >= 0
            && $amount->compareTo(BigDecimal::of('100000000')) < 0;
    }

    private function ensureDeliveryObligation(ImageGenerationRequestRecord $request): void
    {
        $webhookUrl = $request->webhook_url;

        if ($webhookUrl === null || $webhookUrl === '' || $webhookUrl === '0') {
            return;
        }

        ImageGenerationDeliveryEvent::query()->firstOrCreate(
            [
                'request_id' => (string) $request->getKey(),
                'event_name' => 'image_generation_finalized',
            ],
            [
                'target_url' => $webhookUrl,
                'payload' => [],
                'attempt_count' => 0,
                'status' => ClientWebhookDeliveryStatus::Pending,
            ],
        );
    }

    private function resultFileDescriptors(array $files): array
    {
        return array_map(fn (StoredArtifactData $f): array => array_filter([
            'artifact_id' => $f->artifactId,
            'disk' => $f->disk,
            'object_key' => $f->objectKey,
            'mime_type' => $f->mimeType,
            'size' => $f->size,
            'envelope' => $f->envelope,
            'wrapped_key' => $f->wrappedKey,
            'download_url' => $f->downloadUrl,
        ], fn ($v): bool => $v !== null), $files);
    }

    private function requestDeadline(?Carbon $expiresAt): ?Carbon
    {
        if (! $this->clock->isActive($expiresAt)) {
            return null;
        }

        assert($expiresAt !== null);

        return $expiresAt;
    }

    /**
     * @param  GeneratedImageData[]  $images
     * @param  StoredArtifactData[]  $files
     * @return array<int, array<string, mixed>>
     */
    private function buildResultImages(array $images, array $files): array
    {
        return array_map(function (GeneratedImageData $img, int $index) use ($files): array {
            $file = $files[$index] ?? null;
            $actualMimeType = $file?->mimeType ?? $img->mimeType;
            $actualFormat = $this->binaryImageConverter->formatFromMimeType($actualMimeType);
            $localUrl = $file?->downloadUrl;

            return [
                'provider_asset_id' => $img->providerAssetId,
                'mime_type' => $actualMimeType,
                'source_url' => $localUrl ?? $img->sourceUrl,
                'format' => $actualFormat,
            ];
        }, $images, array_keys($images));
    }
}
