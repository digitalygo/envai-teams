<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Exceptions\MediaPipelineException;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use App\Services\Media\Exceptions\MediaEncryptionException;
use App\Services\Media\Exceptions\MediaKeyStoreException;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Throwable;

final class PollImageGenerationRequest implements ShouldQueue
{
    use Dispatchable;

    public function __construct(
        public string $requestId,
    ) {}

    public function handle(
        ProviderRegistry $providerRegistry,
        ProviderDispatcher $providerDispatcher,
        StateTransitionService $stateTransitionService,
        ResultFinalizer $resultFinalizer,
        FallbackOrchestrator $fallbackOrchestrator,
        ProviderEventRecorder $eventRecorder,
        ?GenerationRetentionGuard $guard = null,
    ): void {
        try {
            $this->execute($providerRegistry, $providerDispatcher, $stateTransitionService, $resultFinalizer, $fallbackOrchestrator, $eventRecorder, $guard);
        } catch (MediaPipelineException $e) {
            throw $e;
        } catch (Throwable) {
            throw MediaPipelineException::retryable();
        }
    }

    private function execute(
        ProviderRegistry $providerRegistry,
        ProviderDispatcher $providerDispatcher,
        StateTransitionService $stateTransitionService,
        ResultFinalizer $resultFinalizer,
        FallbackOrchestrator $fallbackOrchestrator,
        ProviderEventRecorder $eventRecorder,
        ?GenerationRetentionGuard $guard = null,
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

        $currentAttemptId = $record->current_attempt_id;
        if ($currentAttemptId === null || $currentAttemptId === '' || $currentAttemptId === '0') {
            return;
        }

        $attempt = ImageGenerationAttemptRecord::query()->find($currentAttemptId);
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

        $pair = $providerRegistry->resolveConcrete($attempt->model);

        if (! $guard->isActive($record->expires_at)) {
            return;
        }

        try {
            $envelope = $pair->providerDriver->poll($record);
        } catch (RetentionWindowClosedException) {
            return;
        } catch (ProviderResponseException $e) {
            if (! $guard->isActive($record->expires_at)) {
                return;
            }

            $eventRecorder->recordPollingError(
                requestId: (string) $attempt->request_id,
                attemptId: (string) $attempt->getKey(),
                provider: $attempt->provider,
                providerRequestId: $attempt->provider_request_id,
                providerJobId: $attempt->provider_job_id,
                httpStatus: $e->statusCode,
                payload: $e->meta,
            );

            throw $e;
        } catch (ProviderTransportException $e) {
            if (! $guard->isActive($record->expires_at)) {
                return;
            }

            $eventRecorder->recordPollingError(
                requestId: (string) $attempt->request_id,
                attemptId: (string) $attempt->getKey(),
                provider: $attempt->provider,
                providerRequestId: $attempt->provider_request_id,
                providerJobId: $attempt->provider_job_id,
                httpStatus: 0,
                payload: $e->meta,
            );

            throw $e;
        }

        if (! $guard->isActive($record->expires_at)) {
            return;
        }

        $eventRecorder->recordPolling(
            requestId: (string) $attempt->request_id,
            attemptId: (string) $attempt->getKey(),
            provider: $attempt->provider,
            providerRequestId: $envelope->providerRequestId,
            providerJobId: $envelope->providerJobId,
            payload: $envelope->payload,
        );

        if (! $guard->isActive($record->expires_at)) {
            return;
        }

        $freshAttempt = ImageGenerationAttemptRecord::query()->find($currentAttemptId);
        if ($freshAttempt === null || $freshAttempt->superseded_at !== null) {
            return;
        }
        $attempt = $freshAttempt;

        $lifecycleUpdate = null;

        try {
            $lifecycleUpdate = $pair->modelDriver->interpretLifecyclePayload($envelope->payload, $attempt->request);
        } catch (MediaKeyStoreException|MediaEncryptionException) {
            return;
        }

        $attempt = $stateTransitionService->applyAttemptLifecycleUpdate($attempt, $lifecycleUpdate, 'polling');

        if ($lifecycleUpdate->status->isTerminal()) {
            $attempt = $resultFinalizer->finalizeAttempt($attempt, $lifecycleUpdate);

            $record = ImageGenerationRequestRecord::query()->find($attempt->request_id);
            if ($record !== null) {
                if ($lifecycleUpdate->status === GenerationStatus::Failed) {
                    $fallbackAttempt = $fallbackOrchestrator->executeFallback($attempt);
                    if ($fallbackAttempt === null) {
                        $resultFinalizer->finalizeRequestFromAttempt($record, $attempt);
                    }
                } else {
                    $resultFinalizer->finalizeRequestFromAttempt($record, $attempt);
                }
            }
        }
    }

    private function recoverTerminalAttempt(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
        ResultFinalizer $resultFinalizer,
        FallbackOrchestrator $fallbackOrchestrator,
    ): void {
        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return;
        }

        if ($attempt->superseded_at !== null) {
            return;
        }

        if ((string) $record->current_attempt_id !== (string) $attempt->getKey()) {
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
}
