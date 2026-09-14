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
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use App\Services\Media\ProviderIdentifierLookup;
use Illuminate\Database\UniqueConstraintViolationException;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Throwable;

final class Handle
{
    use AsAction;

    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
        private readonly ProviderDispatcher $providerDispatcher,
        private readonly StateTransitionService $stateTransitionService,
        private readonly ResultFinalizer $resultFinalizer,
        private readonly FallbackOrchestrator $fallbackOrchestrator,
        private readonly ProviderEventRecorder $eventRecorder,
        private readonly GenerationRetentionGuard $guard,
    ) {}

    public function handle(string $provider, HandleRequest $request): void
    {
        $envelope = $this->providerDispatcher->parseProviderWebhook($provider, $request);

        try {
            $attempt = $this->matchActiveAttempt($provider, $envelope);
        } catch (Throwable) {
            return;
        }

        if ($attempt === null) {
            return;
        }

        $requestId = (string) $attempt->request_id;

        $payloadHash = $this->eventRecorder->payloadHash($requestId, $envelope->payload);

        if ($payloadHash === null) {
            return;
        }

        $event = null;

        try {
            $event = $this->beginProcessing($provider, $attempt, $envelope, $payloadHash);
        } catch (Throwable) {
            return;
        }

        if ($event === null) {
            return;
        }

        $eventId = (string) $event->getKey();

        try {
            $this->process($provider, $attempt, $envelope);
        } catch (Throwable) {
            if ($this->guard->activeRequest($requestId) !== null) {
                $this->markFailedProcessing($eventId);
            }

            return;
        }

        if ($this->guard->activeRequest($requestId) !== null) {
            $this->markAccepted($eventId);
        }
    }

    public function asController(string $provider, HandleRequest $request): JsonResponse
    {
        $this->handle($provider, $request);

        return response()->json(['status' => 'ok'], 200);
    }

    private function beginProcessing(
        string $provider,
        ImageGenerationAttemptRecord $attempt,
        ProviderWebhookEnvelopeData $envelope,
        string $payloadHash,
    ): ?ImageGenerationProviderEvent {
        $requestId = (string) $attempt->request_id;
        $attemptId = (string) $attempt->getKey();
        $payload = $this->eventRecorder->sanitize($envelope->payload);

        return DB::transaction(function () use ($provider, $requestId, $attemptId, $envelope, $payloadHash, $payload): ?ImageGenerationProviderEvent {
            if ($this->guard->activeRequest($requestId, null, true) === null) {
                return null;
            }

            if ($this->guard->activeAttemptForRequest($requestId, $attemptId, true) === null) {
                return null;
            }

            $existing = ImageGenerationProviderEvent::query()
                ->where('request_id', $requestId)
                ->where('provider', $provider)
                ->where('attempt_id', $attemptId)
                ->where('payload_hash', $payloadHash)
                ->where('event_kind', 'webhook')
                ->lockForUpdate()
                ->first();

            if ($existing !== null) {
                if (! $this->isRetryable($existing)) {
                    return null;
                }

                $claimed = ImageGenerationProviderEvent::query()
                    ->whereKey($existing->getKey())
                    ->whereIn('status', [
                        ProviderEventStatus::Processing->value,
                        ProviderEventStatus::FailedProcessing->value,
                    ])
                    ->update([
                        'status' => ProviderEventStatus::Processing->value,
                        'processed_at' => null,
                        'updated_at' => now(),
                    ]);

                return $claimed === 1 ? $existing->refresh() : null;
            }

            try {
                return ImageGenerationProviderEvent::query()->create([
                    'request_id' => $requestId,
                    'attempt_id' => $attemptId,
                    'provider' => $provider,
                    'provider_event_id' => $envelope->providerEventId,
                    'provider_job_id' => $envelope->providerJobId,
                    'event_kind' => 'webhook',
                    'payload_hash' => $payloadHash,
                    'payload' => $payload,
                    'processed_at' => null,
                    'status' => ProviderEventStatus::Processing->value,
                ]);
            } catch (UniqueConstraintViolationException) {
                return null;
            }
        });
    }

    private function isRetryable(ImageGenerationProviderEvent $event): bool
    {
        if ($event->status === ProviderEventStatus::FailedProcessing->value) {
            return true;
        }

        if ($event->status !== ProviderEventStatus::Processing->value) {
            return false;
        }

        return $event->updated_at !== null && $event->updated_at->lessThanOrEqualTo(now()->subSeconds(60));
    }

    private function markAccepted(string $eventId): void
    {
        ImageGenerationProviderEvent::query()
            ->whereKey($eventId)
            ->where('status', ProviderEventStatus::Processing->value)
            ->update([
                'status' => ProviderEventStatus::Accepted->value,
                'processed_at' => now(),
                'updated_at' => now(),
            ]);
    }

    private function markFailedProcessing(string $eventId): void
    {
        ImageGenerationProviderEvent::query()
            ->whereKey($eventId)
            ->where('status', ProviderEventStatus::Processing->value)
            ->update([
                'status' => ProviderEventStatus::FailedProcessing->value,
                'processed_at' => now(),
                'updated_at' => now(),
            ]);
    }

    private function matchActiveAttempt(
        string $provider,
        ProviderWebhookEnvelopeData $envelope,
    ): ?ImageGenerationAttemptRecord {
        $attempt = null;
        $rejectCallbackMismatch = false;
        $callbackLookup = ProviderIdentifierLookup::hash($envelope->callbackToken);

        if ($callbackLookup !== null) {
            $attempt = ImageGenerationAttemptRecord::query()
                ->where('callback_token_lookup', $callbackLookup)
                ->where('provider', $provider)
                ->first();

            if ($attempt !== null && ! $this->callbackAttemptMatchesProviderIds($attempt, $envelope)) {
                $attempt = null;
                $rejectCallbackMismatch = true;
            }
        }

        $jobLookup = ProviderIdentifierLookup::hash($envelope->providerJobId);

        if ($attempt === null && ! $rejectCallbackMismatch && $jobLookup !== null) {
            $attempt = ImageGenerationAttemptRecord::query()
                ->where('provider_job_id_lookup', $jobLookup)
                ->where('provider', $provider)
                ->first();
        }

        $requestLookup = ProviderIdentifierLookup::hash($envelope->providerRequestId);

        if ($attempt === null && ! $rejectCallbackMismatch && $requestLookup !== null) {
            $attempt = ImageGenerationAttemptRecord::query()
                ->where('provider_request_id_lookup', $requestLookup)
                ->where('provider', $provider)
                ->first();
        }

        if ($attempt === null || $attempt->provider !== $provider) {
            return null;
        }

        if ($attempt->request_id === null || $attempt->request_id === '') {
            return null;
        }

        $active = $this->guard->activeAttemptForRequest((string) $attempt->request_id, (string) $attempt->getKey());

        if ($active === null || $active->superseded_at !== null) {
            return null;
        }

        if ($active->status instanceof GenerationStatus && $active->status->isTerminal()) {
            return null;
        }

        $request = ImageGenerationRequestRecord::query()
            ->select(['id', 'current_attempt_id'])
            ->whereKey($active->request_id)
            ->first();

        if ($request === null || (string) $request->current_attempt_id !== (string) $active->getKey()) {
            return null;
        }

        return $active;
    }

    private function process(
        string $provider,
        ImageGenerationAttemptRecord $attempt,
        ProviderWebhookEnvelopeData $envelope,
    ): void {
        $pair = $this->providerRegistry->resolveConcrete($attempt->model);
        $lifecycleUpdate = $pair->modelDriver->interpretLifecyclePayload($envelope->payload, $attempt->request);

        $attempt = $this->stateTransitionService->applyAttemptLifecycleUpdate($attempt, $lifecycleUpdate, 'webhook');

        if (! $lifecycleUpdate->status->isTerminal()) {
            return;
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
