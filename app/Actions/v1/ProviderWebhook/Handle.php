<?php

declare(strict_types=1);

namespace App\Actions\v1\ProviderWebhook;

use App\Http\Requests\v1\ProviderWebhook\HandleRequest;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class Handle
{
    use AsAction;

    public function __construct(
        private readonly ProviderDispatcher $providerDispatcher,
        private readonly StateTransitionService $stateTransitionService,
        private readonly ResultFinalizer $resultFinalizer,
    ) {}

    public function handle(string $provider, HandleRequest $request): void
    {
        $envelope = $this->providerDispatcher->parseProviderWebhook($provider, $request);

        $record = null;
        $rejectCallbackMismatch = false;

        if ($envelope->callbackToken !== null && $envelope->callbackToken !== '' && $envelope->callbackToken !== '0') {
            $record = ImageGenerationRequestRecord::query()
                ->where('callback_token', $envelope->callbackToken)
                ->first();

            if ($record !== null && ! $this->callbackRecordMatchesProviderIds($record, $envelope)) {
                $record = null;
                $rejectCallbackMismatch = true;
            }
        }

        if ($record === null && ! $rejectCallbackMismatch && $envelope->providerJobId !== null && $envelope->providerJobId !== '' && $envelope->providerJobId !== '0') {
            $record = ImageGenerationRequestRecord::query()
                ->where('provider_job_id', $envelope->providerJobId)
                ->first();
        }

        if ($record === null && ! $rejectCallbackMismatch && $envelope->providerRequestId !== null && $envelope->providerRequestId !== '' && $envelope->providerRequestId !== '0') {
            $record = ImageGenerationRequestRecord::query()
                ->where('provider_request_id', $envelope->providerRequestId)
                ->first();
        }

        $providerEvent = new ImageGenerationProviderEvent;
        $providerEvent->request_id = $record?->getKey();
        $providerEvent->provider = $provider;
        $providerEvent->provider_event_id = $envelope->providerEventId;
        $providerEvent->provider_job_id = $envelope->providerJobId;
        $providerEvent->event_kind = 'webhook';
        $providerEvent->payload_hash = hash('sha256', json_encode($envelope->payload, JSON_THROW_ON_ERROR));
        $providerEvent->payload = $envelope->payload;
        $providerEvent->processed_at = now();
        $providerEvent->status = $record !== null ? ProviderEventStatus::Accepted->value : ProviderEventStatus::Unmatched->value;

        $duplicate = ImageGenerationProviderEvent::query()
            ->where('payload_hash', $providerEvent->payload_hash)
            ->where('event_kind', 'webhook')
            ->exists();

        if ($duplicate) {
            $providerEvent->status = ProviderEventStatus::IgnoredDuplicate->value;
        }

        $providerEvent->save();

        if ($record === null || $duplicate) {
            return;
        }

        $pair = $this->providerDispatcher->resolveRecord($record);
        $lifecycleUpdate = $pair->modelDriver->interpretLifecyclePayload($envelope->payload, $record);
        $this->stateTransitionService->applyLifecycleUpdate($record, $lifecycleUpdate, 'webhook');

        if ($lifecycleUpdate->status->isTerminal()) {
            $this->resultFinalizer->finalize($record, $lifecycleUpdate);
        }
    }

    private function callbackRecordMatchesProviderIds(
        ImageGenerationRequestRecord $record,
        ProviderWebhookEnvelopeData $envelope,
    ): bool {
        $recordJobId = $record->provider_job_id;
        $envelopeJobId = $envelope->providerJobId;

        if ($recordJobId !== null && $recordJobId !== '' && $recordJobId !== '0'
            && $envelopeJobId !== null && $envelopeJobId !== '' && $envelopeJobId !== '0') {
            if ($recordJobId !== $envelopeJobId) {
                return false;
            }
        }

        $recordRequestId = $record->provider_request_id;
        $envelopeRequestId = $envelope->providerRequestId;

        if ($recordRequestId !== null && $recordRequestId !== '' && $recordRequestId !== '0'
            && $envelopeRequestId !== null && $envelopeRequestId !== '' && $envelopeRequestId !== '0') {
            if ($recordRequestId !== $envelopeRequestId) {
                return false;
            }
        }

        return true;
    }

    public function asController(string $provider, HandleRequest $request): JsonResponse
    {
        $this->handle($provider, $request);

        return response()->json(['status' => 'ok'], 200);
    }
}
