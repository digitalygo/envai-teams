<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;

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

        $attempt = ImageGenerationAttemptRecord::query()->find($currentAttemptId);
        if ($attempt === null) {
            return;
        }

        if ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal()) {
            return;
        }

        if ($attempt->superseded_at !== null) {
            return;
        }

        $pair = $providerRegistry->resolveConcrete($attempt->model);
        $envelope = $pair->providerDriver->poll($record);

        $freshAttempt = ImageGenerationAttemptRecord::query()->find($currentAttemptId);
        if ($freshAttempt === null || $freshAttempt->superseded_at !== null) {
            return;
        }
        $attempt = $freshAttempt;

        $lifecycleUpdate = $pair->modelDriver->interpretLifecyclePayload($envelope->payload, $attempt->request);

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
}
