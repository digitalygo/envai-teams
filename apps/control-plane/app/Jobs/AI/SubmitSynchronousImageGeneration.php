<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Exceptions\MediaPipelineException;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\PreSubmissionConfigurationResult;
use App\Services\AI\Exceptions\ProviderConfigurationException;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Exceptions\UploadRehydrationException;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\Helpers\ErrorNormalizer;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderReadinessService;
use App\Services\AI\ProviderRegistry;
use App\Services\Billing\BillingException;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Billing\Integration\BillingIntegrationService;
use App\Services\Media\Exceptions\MediaKeyStoreException;
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Throwable;

final class SubmitSynchronousImageGeneration implements ShouldQueue
{
    use Dispatchable;

    public function __construct(
        public string $requestId,
        public string $attemptId,
    ) {}

    public function handle(
        ProviderRegistry $providerRegistry,
        DtoRehydrationHelper $dtoRehydrationHelper,
        ResultFinalizer $resultFinalizer,
        FallbackOrchestrator $fallbackOrchestrator,
        StateTransitionService $stateTransitionService,
        ProviderEventRecorder $eventRecorder,
        ?GenerationRetentionGuard $guard = null,
        ?ProjectAccess $projectAccess = null,
    ): void {
        try {
            $this->execute($providerRegistry, $dtoRehydrationHelper, $resultFinalizer, $fallbackOrchestrator, $stateTransitionService, $eventRecorder, $guard, $projectAccess ?? app(ProjectAccess::class));
        } catch (MediaPipelineException $e) {
            throw $e;
        } catch (Throwable) {
            throw MediaPipelineException::unexpected();
        }
    }

    private function execute(
        ProviderRegistry $providerRegistry,
        DtoRehydrationHelper $dtoRehydrationHelper,
        ResultFinalizer $resultFinalizer,
        FallbackOrchestrator $fallbackOrchestrator,
        StateTransitionService $stateTransitionService,
        ProviderEventRecorder $eventRecorder,
        ?GenerationRetentionGuard $guard,
        ProjectAccess $projectAccess,
    ): void {
        $guard ??= app(GenerationRetentionGuard::class);

        if ($guard->activeRequest($this->requestId) === null) {
            return;
        }

        $record = ImageGenerationRequestRecord::query()->find($this->requestId);
        if ($record === null) {
            return;
        }

        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return;
        }

        if (! $this->hasActiveProjectKey($record, $projectAccess)) {
            return;
        }

        $currentAttemptId = $record->current_attempt_id;
        if ($currentAttemptId === null || $currentAttemptId === '' || $currentAttemptId === '0') {
            return;
        }

        if ($currentAttemptId !== $this->attemptId) {
            return;
        }

        $attempt = ImageGenerationAttemptRecord::query()->find($this->attemptId);
        if ($attempt === null) {
            return;
        }

        if ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal()) {
            $this->recoverTerminalAttempt($record, $attempt, $resultFinalizer, $fallbackOrchestrator);

            return;
        }

        if ($attempt->superseded_at !== null) {
            return;
        }

        if ($attempt->submitted_at === null) {
            try {
                app(ProviderReadinessService::class)->assertReady((string) $attempt->provider);
            } catch (ProviderConfigurationException $exception) {
                $failure = new NormalizedFailureData(
                    code: $exception->errorCode(),
                    message: $exception->getMessage(),
                    meta: ['error_type' => $exception->errorCode()],
                );

                $result = $this->finalizeUnsubmittedConfigurationFailure($record, $attempt, $failure, $resultFinalizer);

                if ($result === PreSubmissionConfigurationResult::CurrentAttemptFailed) {
                    $attempt = $attempt->fresh() ?? $attempt;
                    $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt);
                }

                return;
            }

            try {
                app(BillingIntegrationService::class)->assertImageGenerationReserved($record);
            } catch (BillingException $exception) {
                $failure = new NormalizedFailureData(
                    code: $exception->errorCode,
                    message: 'Billing admission is unavailable for this generation.',
                );
                $attempt = $resultFinalizer->finalizeAttempt(
                    $attempt,
                    new LifecycleUpdateData(status: GenerationStatus::Failed, failure: $failure),
                );
                $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);

                return;
            }
        }

        $claimed = DB::transaction(function () use ($record, $guard): bool {
            $lockedRequest = ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->lockForUpdate()
                ->first();

            if ($lockedRequest === null) {
                return false;
            }

            if (! $guard->isActive($lockedRequest->expires_at)) {
                return false;
            }

            if ($lockedRequest->current_attempt_id !== $this->attemptId) {
                return false;
            }

            $lockedAttempt = ImageGenerationAttemptRecord::query()
                ->whereKey($this->attemptId)
                ->lockForUpdate()
                ->first();

            if ($lockedAttempt === null) {
                return false;
            }

            if ($lockedAttempt->status !== GenerationStatus::Accepted) {
                return false;
            }

            if ($lockedAttempt->superseded_at !== null) {
                return false;
            }

            if ($lockedAttempt->submitted_at !== null) {
                return false;
            }

            $lockedAttempt->update([
                'submitted_at' => now(),
                'status' => GenerationStatus::Submitted->value,
                'next_poll_at' => now()->addSeconds(130),
            ]);

            return true;
        });

        if (! $claimed) {
            $attempt->refresh();

            if ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal()) {
                $this->recoverTerminalAttempt($record, $attempt, $resultFinalizer, $fallbackOrchestrator);

                return;
            }

            if ($this->isStaleClaim($attempt)) {
                $this->recoverStaleClaim($record, $attempt, $resultFinalizer);
            }

            return;
        }

        $pair = $providerRegistry->resolveConcrete($attempt->model);

        try {
            $dto = $dtoRehydrationHelper->buildDto(
                $attempt->canonical_model,
                $attempt->request_payload ?? [],
                $attempt->request_payload ?? [],
                $record->allowed_providers,
                (string) $attempt->request_id,
            );

            $normalized = $pair->modelDriver->normalizeRequest($dto);
            $payload = $pair->modelDriver->buildProviderPayload($normalized);
        } catch (MediaKeyStoreException) {
            return;
        } catch (UploadRehydrationException $e) {
            $this->finalizeRehydrationFailure($record, $attempt, $e, $resultFinalizer);

            return;
        } catch (ProviderResponseException $e) {
            $this->finalizeRehydrationFailure($record, $attempt, $e, $resultFinalizer);

            return;
        } catch (Throwable $e) {
            $this->finalizeRehydrationFailure($record, $attempt, $e, $resultFinalizer);

            return;
        }

        try {
            if (! $guard->isActive($record->expires_at)) {
                return;
            }

            if (! $this->hasActiveProjectKey($record, $projectAccess)) {
                $this->releaseUnsubmittedClaim();

                return;
            }

            $submission = $pair->providerDriver->submit($record, $pair->modelDriver, $payload);

            if (! $guard->isActive($record->expires_at)) {
                return;
            }

            $eventPayload = $submission->meta;
            unset($eventPayload['_raw_response_preserved']);

            $eventRecorder->recordSubmitAck(
                requestId: (string) $record->getKey(),
                attemptId: (string) $attempt->getKey(),
                provider: $attempt->provider,
                providerRequestId: $submission->providerRequestId,
                providerJobId: $submission->providerJobId,
                payload: $eventPayload,
            );
        } catch (ProviderConfigurationException $e) {
            if (! $guard->isActive($record->expires_at)) {
                return;
            }

            $failure = new NormalizedFailureData(
                code: $e->errorCode(),
                message: $e->getMessage(),
                meta: ['error_type' => $e->errorCode()],
            );
            $result = $this->finalizeUnsubmittedConfigurationFailure($record, $attempt, $failure, $resultFinalizer, true);

            if ($result === PreSubmissionConfigurationResult::CurrentAttemptFailed) {
                $attempt = $attempt->fresh() ?? $attempt;
                $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt);
            }

            return;
        } catch (ProviderResponseException $e) {
            if (! $guard->isActive($record->expires_at)) {
                return;
            }

            $eventRecorder->recordSubmitError(
                requestId: (string) $record->getKey(),
                attemptId: (string) $attempt->getKey(),
                provider: $attempt->provider,
                providerRequestId: $attempt->provider_request_id,
                providerJobId: $attempt->provider_job_id,
                httpStatus: $e->statusCode,
                payload: $e->meta,
            );

            $this->finalizeProviderException($record, $attempt, $e, $resultFinalizer, $fallbackOrchestrator);

            return;
        } catch (ProviderTransportException $e) {
            if (! $guard->isActive($record->expires_at)) {
                return;
            }

            $eventRecorder->recordSubmitError(
                requestId: (string) $record->getKey(),
                attemptId: (string) $attempt->getKey(),
                provider: $attempt->provider,
                providerRequestId: $attempt->provider_request_id,
                providerJobId: $attempt->provider_job_id,
                httpStatus: 0,
                payload: $e->meta,
            );

            $this->finalizeProviderException($record, $attempt, $e, $resultFinalizer, $fallbackOrchestrator);

            return;
        }

        if (! $guard->isActive($record->expires_at)) {
            return;
        }

        if ($submission->status === GenerationStatus::Succeeded) {
            $rawResponse = $submission->meta['_raw_response_preserved'] ?? $submission->meta['raw_response'] ?? null;
            if (is_array($rawResponse)) {
                $lifecycle = $pair->modelDriver->interpretLifecyclePayload($rawResponse, $record);

                if ($lifecycle->status->isTerminal()) {
                    if ($lifecycle->providerConfirmedFailure) {
                        $lifecycle = $lifecycle->withFailureCertaintyOrigin('provider_submit_status');
                    }
                    $attempt = $resultFinalizer->finalizeAttempt($attempt, $lifecycle);
                    $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
                } else {
                    $attempt->refresh();

                    if (! ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal())) {
                        $attempt->provider_request_id = $submission->providerRequestId;
                        $attempt->provider_job_id = $submission->providerJobId;
                        $attempt->submitted_at = now();
                        $attempt->status = $lifecycle->status;
                        $attempt->next_poll_at = now()->addSeconds(60);
                        if ($submission->priceObservation !== null || $submission->priceEvidenceRejected) {
                            $attempt->price_breakdown = FallbackBillingPolicy::mergeAttemptMarker(
                                $attempt->price_breakdown,
                                priceObservation: $submission->priceObservation,
                                priceEvidenceRejected: $submission->priceEvidenceRejected,
                            );
                        }
                        if ($lifecycle->priceObservation !== null || $lifecycle->priceEvidenceRejected) {
                            $attempt->price_breakdown = FallbackBillingPolicy::mergeAttemptMarker(
                                $attempt->price_breakdown,
                                priceObservation: $lifecycle->priceObservation,
                                priceEvidenceRejected: $lifecycle->priceEvidenceRejected,
                            );
                        }
                        $attempt->save();
                    }

                    $stateTransitionService->projectAttemptToRequest(
                        $record->fresh() ?? $record,
                        $attempt->fresh() ?? $attempt,
                    );
                }
            }

            return;
        }

        if ($submission->status === GenerationStatus::Failed) {
            $failure = ErrorNormalizer::fromFailedSubmission($submission);

            $lifecycle = new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: $failure,
                price: $submission->price,
                providerConfirmedFailure: $submission->providerConfirmedFailure,
                failureCertaintyOrigin: $submission->providerConfirmedFailure ? 'provider_submit_status' : null,
                priceEvidenceRejected: $submission->priceEvidenceRejected,
                priceObservation: $submission->priceObservation,
            );
            $attempt = $resultFinalizer->finalizeAttempt($attempt, $lifecycle);

            $fallbackAttempt = $fallbackOrchestrator->executeFallback($attempt->fresh() ?? $attempt);
            if ($fallbackAttempt === null) {
                $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
            }

            return;
        }

        if ($submission->status->isTerminal()) {
            $attempt = $stateTransitionService->applyAttemptSubmission($attempt, $submission);
            $attempt = $resultFinalizer->finalizeAttempt(
                $attempt->fresh() ?? $attempt,
                new LifecycleUpdateData(status: $submission->status),
            );
            $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);

            return;
        }

        $attempt = $stateTransitionService->applyAttemptSubmission($attempt, $submission);
        $stateTransitionService->projectAttemptToRequest($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
    }

    private function finalizeUnsubmittedConfigurationFailure(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
        NormalizedFailureData $failure,
        ResultFinalizer $resultFinalizer,
        bool $claimed = false,
    ): PreSubmissionConfigurationResult {
        return $resultFinalizer->finalizePreSubmissionCancellation($record, $attempt, $failure, $claimed);
    }

    private function hasActiveProjectKey(ImageGenerationRequestRecord $record, ProjectAccess $projectAccess): bool
    {
        if (! is_string($record->project_id) || $record->project_id === '' || ! is_string($record->api_key_id) || $record->api_key_id === '') {
            return false;
        }

        try {
            $projectAccess->assertPaidBoundary(ProjectContext::forJob(
                $record->project_id,
                $record->api_key_id,
                $record->created_by_user_id,
            ));

            return true;
        } catch (AuthenticationException|AccessDeniedHttpException) {
            return false;
        }
    }

    private function releaseUnsubmittedClaim(): void
    {
        DB::transaction(function (): void {
            ImageGenerationAttemptRecord::query()
                ->whereKey($this->attemptId)
                ->where('request_id', $this->requestId)
                ->where('status', GenerationStatus::Submitted->value)
                ->whereNull('superseded_at')
                ->update([
                    'status' => GenerationStatus::Accepted->value,
                    'submitted_at' => null,
                    'next_poll_at' => null,
                    'updated_at' => now(),
                ]);
        });
    }

    private function recoverTerminalAttempt(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
        ResultFinalizer $resultFinalizer,
        FallbackOrchestrator $fallbackOrchestrator,
    ): void {
        if (! $attempt->status instanceof GenerationStatus || ! $attempt->status->isTerminal()) {
            return;
        }

        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return;
        }

        if ($attempt->superseded_at !== null) {
            return;
        }

        if ($record->current_attempt_id !== $this->attemptId) {
            return;
        }

        if ($attempt->status === GenerationStatus::Failed) {
            $fallbackAttempt = $fallbackOrchestrator->executeFallback($attempt->fresh() ?? $attempt);
            if ($fallbackAttempt === null) {
                $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
            }

            return;
        }

        $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
    }

    private function isStaleClaim(ImageGenerationAttemptRecord $attempt): bool
    {
        if ($attempt->status !== GenerationStatus::Submitted) {
            return false;
        }

        if ($attempt->submitted_at === null) {
            return false;
        }

        if ($attempt->next_poll_at === null) {
            return false;
        }

        return $attempt->next_poll_at->isPast();
    }

    private function recoverStaleClaim(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
        ResultFinalizer $resultFinalizer,
    ): void {
        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return;
        }

        if ($attempt->superseded_at !== null) {
            return;
        }

        if ($record->current_attempt_id !== $this->attemptId) {
            return;
        }

        $failure = new NormalizedFailureData(
            code: 'provider_worker_timeout',
            message: 'The generation worker timed out before completing the submission.',
        );

        $lifecycle = new LifecycleUpdateData(
            status: GenerationStatus::Failed,
            failure: $failure,
        );

        $attempt = $resultFinalizer->finalizeAttempt($attempt, $lifecycle);
        $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
    }

    private function finalizeRehydrationFailure(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
        UploadRehydrationException|ProviderResponseException|Throwable $e,
        ResultFinalizer $resultFinalizer,
    ): void {
        if ($e instanceof UploadRehydrationException) {
            $code = $e->reasonCode;
            $message = $e->getMessage();
            $meta = [];
        } elseif ($e instanceof ProviderResponseException) {
            $code = 'provider_validation_error';
            $message = $e->getMessage();
            $meta = [];
            $allowedKeys = ['field', 'model', 'error_type'];
            foreach ($allowedKeys as $key) {
                if (array_key_exists($key, $e->meta)) {
                    $meta[$key] = $e->meta[$key];
                }
            }
        } else {
            $code = 'internal_rehydration_error';
            $message = 'Failed to rebuild generation request data for queued submission.';
            $meta = [];
        }

        $failure = new NormalizedFailureData(
            code: $code,
            message: $message,
            meta: $meta,
        );

        $lifecycle = new LifecycleUpdateData(
            status: GenerationStatus::Failed,
            failure: $failure,
        );

        $attempt = $resultFinalizer->finalizeAttempt($attempt, $lifecycle);
        $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
    }

    private function finalizeProviderException(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
        ProviderResponseException|ProviderTransportException $e,
        ResultFinalizer $resultFinalizer,
        FallbackOrchestrator $fallbackOrchestrator,
    ): void {
        $failure = ErrorNormalizer::fromException($e);
        $isTrustedExplicit4xx = $e instanceof ProviderResponseException
            && $e->statusCode >= 400
            && $e->statusCode < 500
            && $e->statusCode !== 408;

        $lifecycle = new LifecycleUpdateData(
            status: GenerationStatus::Failed,
            failure: $failure,
            providerConfirmedFailure: $isTrustedExplicit4xx,
            failureCertaintyOrigin: $isTrustedExplicit4xx ? 'provider_submit_4xx' : null,
            priceEvidenceRejected: $e instanceof ProviderResponseException ? $e->priceEvidenceRejected : false,
            priceObservation: $e instanceof ProviderResponseException ? $e->priceObservation : null,
        );

        $attempt = $resultFinalizer->finalizeAttempt($attempt, $lifecycle);
        $fallbackAttempt = $fallbackOrchestrator->executeFallback($attempt->fresh() ?? $attempt);

        if ($fallbackAttempt !== null) {
            return;
        }

        $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
    }
}
