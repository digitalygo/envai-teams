<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Exceptions\MediaPipelineException;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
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
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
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
        ?ProjectAccess $projectAccess = null,
    ): void {
        try {
            $this->execute($providerRegistry, $providerDispatcher, $stateTransitionService, $resultFinalizer, $fallbackOrchestrator, $eventRecorder, $guard, $projectAccess ?? app(ProjectAccess::class));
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

        $currentAttemptId = $record->current_attempt_id;
        if ($currentAttemptId === null || $currentAttemptId === '' || $currentAttemptId === '0') {
            return;
        }

        $attempt = ImageGenerationAttemptRecord::query()->where('request_id', $this->requestId)->find($currentAttemptId);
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
        if ($pair->providerDriver->key() !== $attempt->provider || $record->provider !== $attempt->provider) {
            return;
        }

        if (! $guard->isActive($record->expires_at) || ! $this->hasActiveProjectKey($record, $projectAccess)) {
            return;
        }

        try {
            if (! $this->hasActiveProjectKey($record, $projectAccess)) {
                return;
            }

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

        $polledAttempt = $attempt;
        $attempt = $this->correlatedAttempt($guard, $record, $polledAttempt, $envelope);
        if ($attempt === null) {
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

        $attempt = $this->correlatedAttempt($guard, $record, $polledAttempt, $envelope);
        if ($attempt === null) {
            return;
        }

        $lifecycleUpdate = null;

        try {
            $lifecycleUpdate = $pair->modelDriver->interpretLifecyclePayload($envelope->payload, $attempt->request);
        } catch (MediaKeyStoreException|MediaEncryptionException) {
            return;
        }

        $attempt = $stateTransitionService->applyAttemptLifecycleUpdate($attempt, $lifecycleUpdate, 'polling');

        if ($lifecycleUpdate->status->isTerminal()) {
            if ($envelope->syntheticFailure) {
                $lifecycleUpdate = $lifecycleUpdate->withProviderConfirmedFailure(false);
            } elseif ($lifecycleUpdate->providerConfirmedFailure) {
                $lifecycleUpdate = $lifecycleUpdate->withFailureCertaintyOrigin('provider_poll');
            }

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

    private function correlatedAttempt(
        GenerationRetentionGuard $guard,
        ImageGenerationRequestRecord $target,
        ImageGenerationAttemptRecord $polledAttempt,
        ProviderWebhookEnvelopeData $envelope,
    ): ?ImageGenerationAttemptRecord {
        if (! $guard->isActive($target->expires_at)) {
            return null;
        }

        $record = $guard->activeRequest($this->requestId, $target->project_id);
        if ($record === null || $record->current_attempt_id !== $polledAttempt->getKey()
            || $record->provider !== $polledAttempt->provider || $record->status->isTerminal()) {
            return null;
        }

        $attempt = $guard->activeAttemptForRequest($this->requestId, $record->current_attempt_id);
        if ($attempt === null || $attempt->provider !== $polledAttempt->provider
            || $attempt->model !== $polledAttempt->model || $attempt->status->isTerminal()) {
            return null;
        }

        $jobIds = array_filter([
            $target->provider_job_id,
            $polledAttempt->provider_job_id,
            $record->provider_job_id,
            $attempt->provider_job_id,
            $envelope->providerJobId,
        ]);

        return count(array_unique($jobIds)) > 1 ? null : $attempt;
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
