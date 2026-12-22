<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\ProviderRegistry;

final readonly class ProviderWebhookProcessor
{
    public function __construct(
        private ProviderRegistry $providerRegistry,
        private StateTransitionService $stateTransitionService,
        private ResultFinalizer $resultFinalizer,
        private FallbackOrchestrator $fallbackOrchestrator,
    ) {}

    public function process(ImageGenerationAttemptRecord $attempt, array $payload): void
    {
        $pair = $this->providerRegistry->resolveConcrete($attempt->model);
        $lifecycleUpdate = $pair->modelDriver->interpretLifecyclePayload($payload, $attempt->request);

        $attempt = $this->stateTransitionService->applyAttemptLifecycleUpdate($attempt, $lifecycleUpdate, 'webhook');

        if (! $lifecycleUpdate->status->isTerminal()) {
            return;
        }

        if ($lifecycleUpdate->providerConfirmedFailure) {
            $lifecycleUpdate = $lifecycleUpdate->withFailureCertaintyOrigin('provider_webhook');
        }

        $attempt = $this->resultFinalizer->finalizeAttempt($attempt, $lifecycleUpdate);

        $record = ImageGenerationRequestRecord::query()->find($attempt->request_id);
        if ($record === null) {
            return;
        }

        if ($lifecycleUpdate->status === GenerationStatus::Failed) {
            $fallbackAttempt = $this->fallbackOrchestrator->executeFallback($attempt);
            if ($fallbackAttempt === null) {
                $this->resultFinalizer->finalizeRequestFromAttempt($record, $attempt);
            }

            return;
        }

        $this->resultFinalizer->finalizeRequestFromAttempt($record, $attempt);
    }
}
