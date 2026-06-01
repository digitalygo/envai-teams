<?php

declare(strict_types=1);

namespace App\Actions\v1\ProviderWebhook;

use App\Http\Requests\v1\ProviderWebhook\HandleRequest;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class Handle
{
    use AsAction;

    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
        private readonly ProviderDispatcher $providerDispatcher,
        private readonly StateTransitionService $stateTransitionService,
        private readonly ResultFinalizer $resultFinalizer,
        private readonly FallbackOrchestrator $fallbackOrchestrator,
    ) {}

    public function handle(string $provider, HandleRequest $request): void
    {
        $envelope = $this->providerDispatcher->parseProviderWebhook($provider, $request);

        $attempt = null;
        $rejectCallbackMismatch = false;

        if ($envelope->callbackToken !== null && $envelope->callbackToken !== '' && $envelope->callbackToken !== '0') {
            $attempt = ImageGenerationAttemptRecord::query()
                ->where('callback_token', $envelope->callbackToken)
                ->where('provider', $provider)
                ->first();

            if ($attempt !== null && ! $this->callbackAttemptMatchesProviderIds($attempt, $envelope)) {
                $attempt = null;
                $rejectCallbackMismatch = true;
            }
        }

        if ($attempt === null && $envelope->providerJobId !== null && $envelope->providerJobId !== '' && $envelope->providerJobId !== '0') {
            $candidate = ImageGenerationAttemptRecord::query()
                ->where('provider_job_id', $envelope->providerJobId)
                ->where('provider', $provider)
                ->first();

            if ($candidate !== null && ! $rejectCallbackMismatch) {
                $attempt = $candidate;
            }
        }

        if ($attempt === null && ! $rejectCallbackMismatch && $envelope->providerRequestId !== null && $envelope->providerRequestId !== '' && $envelope->providerRequestId !== '0') {
            $candidate = ImageGenerationAttemptRecord::query()
                ->where('provider_request_id', $envelope->providerRequestId)
                ->where('provider', $provider)
                ->first();

            if ($candidate !== null) {
                $attempt = $candidate;
            }
        }

        if ($attempt !== null && $attempt->provider !== $provider) {
            $attempt = null;
        }

        $providerEvent = new ImageGenerationProviderEvent;
        $providerEvent->request_id = $attempt?->request_id;
        $providerEvent->attempt_id = $attempt?->getKey();
        $providerEvent->provider = $provider;
        $providerEvent->provider_event_id = $envelope->providerEventId;
        $providerEvent->provider_job_id = $envelope->providerJobId;
        $providerEvent->event_kind = 'webhook';
        $providerEvent->payload_hash = hash('sha256', json_encode($envelope->payload, JSON_THROW_ON_ERROR));
        $providerEvent->payload = $envelope->payload;
        $providerEvent->processed_at = now();
        $providerEvent->status = $attempt !== null ? ProviderEventStatus::Accepted->value : ProviderEventStatus::Unmatched->value;

        $duplicate = ImageGenerationProviderEvent::query()
            ->where('provider', $provider)
            ->where('attempt_id', $attempt?->getKey())
            ->where('payload_hash', $providerEvent->payload_hash)
            ->where('event_kind', 'webhook')
            ->exists();

        if ($duplicate) {
            $providerEvent->status = ProviderEventStatus::IgnoredDuplicate->value;
        }

        $providerEvent->save();

        if ($attempt === null || $duplicate) {
            return;
        }

        if ($attempt->superseded_at !== null) {
            return;
        }

        $pair = $this->providerRegistry->resolveConcrete($attempt->model);
        $lifecycleUpdate = $pair->modelDriver->interpretLifecyclePayload($envelope->payload, $attempt->request);

        $attempt = $this->stateTransitionService->applyAttemptLifecycleUpdate($attempt, $lifecycleUpdate, 'webhook');

        if ($lifecycleUpdate->status->isTerminal()) {
            $attempt = $this->resultFinalizer->finalizeAttempt($attempt, $lifecycleUpdate);

            $record = ImageGenerationRequestRecord::query()->find($attempt->request_id);
            if ($record !== null) {
                if ($lifecycleUpdate->status === GenerationStatus::Failed) {
                    $fallbackAttempt = $this->fallbackOrchestrator->executeFallback($attempt);
                    if ($fallbackAttempt === null) {
                        $this->resultFinalizer->finalizeRequestFromAttempt($record, $attempt);
                    }
                } else {
                    $this->resultFinalizer->finalizeRequestFromAttempt($record, $attempt);
                }
            }
        }
    }

    public function asController(string $provider, HandleRequest $request): JsonResponse
    {
        $this->handle($provider, $request);

        return response()->json(['status' => 'ok'], 200);
    }

    private function callbackAttemptMatchesProviderIds(
        ImageGenerationAttemptRecord $attempt,
        ProviderWebhookEnvelopeData $envelope,
    ): bool {
        $attemptJobId = $attempt->provider_job_id;
        $envelopeJobId = $envelope->providerJobId;

        if ($attemptJobId !== null && $attemptJobId !== '' && $attemptJobId !== '0'
            && $envelopeJobId !== null && $envelopeJobId !== '' && $envelopeJobId !== '0') {
            if ($attemptJobId !== $envelopeJobId) {
                return false;
            }
        }

        $attemptRequestId = $attempt->provider_request_id;
        $envelopeRequestId = $envelope->providerRequestId;

        if ($attemptRequestId !== null && $attemptRequestId !== '' && $attemptRequestId !== '0'
            && $envelopeRequestId !== null && $envelopeRequestId !== '' && $envelopeRequestId !== '0') {
            if ($attemptRequestId !== $envelopeRequestId) {
                return false;
            }
        }

        return true;
    }
}
