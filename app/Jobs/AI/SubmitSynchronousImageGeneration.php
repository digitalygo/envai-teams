<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Exceptions\UploadRehydrationException;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\Helpers\ErrorNormalizer;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderRegistry;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Support\Facades\DB;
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
    ): void {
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

        $claimed = DB::transaction(function () use ($record): bool {
            $lockedRequest = ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->lockForUpdate()
                ->first();

            if ($lockedRequest === null) {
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
                $attempt->effective_payload ?? [],
                $record->allowed_providers,
            );

            $normalized = $pair->modelDriver->normalizeRequest($dto);
            $payload = $pair->modelDriver->buildProviderPayload($normalized);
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
            $submission = $pair->providerDriver->submit($record, $pair->modelDriver, $payload);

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
        } catch (ProviderResponseException $e) {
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

        if ($submission->status === GenerationStatus::Succeeded) {
            $rawResponse = $submission->meta['_raw_response_preserved'] ?? $submission->meta['raw_response'] ?? null;
            if (is_array($rawResponse)) {
                $lifecycle = $pair->modelDriver->interpretLifecyclePayload($rawResponse, $record);

                if ($lifecycle->status->isTerminal()) {
                    $attempt = $resultFinalizer->finalizeAttempt($attempt, $lifecycle);
                    $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
                } else {
                    ImageGenerationAttemptRecord::query()
                        ->whereKey($attempt->getKey())
                        ->whereNotIn('status', ['succeeded', 'failed', 'cancelled'])
                        ->update([
                            'provider_request_id' => $submission->providerRequestId,
                            'provider_job_id' => $submission->providerJobId,
                            'submitted_at' => now(),
                            'status' => $lifecycle->status->value,
                            'next_poll_at' => now()->addSeconds(60),
                        ]);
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
            );
            $attempt = $resultFinalizer->finalizeAttempt($attempt, $lifecycle);

            $fallbackAttempt = $fallbackOrchestrator->executeFallback($attempt->fresh() ?? $attempt);
            if ($fallbackAttempt === null) {
                $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
            }

            return;
        }

        $attempt = $stateTransitionService->applyAttemptSubmission($attempt, $submission);
        $stateTransitionService->projectAttemptToRequest($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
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

        $lifecycle = new LifecycleUpdateData(
            status: GenerationStatus::Failed,
            failure: $failure,
        );

        $attempt = $resultFinalizer->finalizeAttempt($attempt, $lifecycle);
        $fallbackAttempt = $fallbackOrchestrator->executeFallback($attempt->fresh() ?? $attempt);

        if ($fallbackAttempt !== null) {
            return;
        }

        $resultFinalizer->finalizeRequestFromAttempt($record->fresh() ?? $record, $attempt->fresh() ?? $attempt);
    }
}
