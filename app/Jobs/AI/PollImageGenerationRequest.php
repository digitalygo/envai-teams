<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;

final class PollImageGenerationRequest implements ShouldQueue
{
    use Dispatchable;

    public function __construct(
        public string $requestId,
    ) {}

    public function handle(
        ProviderDispatcher $providerDispatcher,
        StateTransitionService $stateTransitionService,
        ResultFinalizer $resultFinalizer,
    ): void {
        $record = ImageGenerationRequestRecord::query()->find($this->requestId);
        if ($record === null) {
            return;
        }

        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return;
        }

        $envelope = $providerDispatcher->poll($record);

        $pair = $providerDispatcher->resolveRecord($record);
        $lifecycleUpdate = $pair->modelDriver->interpretLifecyclePayload($envelope->payload, $record);

        $stateTransitionService->applyLifecycleUpdate($record, $lifecycleUpdate, 'polling');

        if ($lifecycleUpdate->status->isTerminal()) {
            $resultFinalizer->finalize($record, $lifecycleUpdate);
        }
    }
}
