<?php

declare(strict_types=1);

namespace App\Actions\v1\ProviderWebhook;

use App\Exceptions\MediaPipelineException;
use App\Http\Requests\v1\ProviderWebhook\HandleRequest;
use App\Jobs\AI\ProcessProviderWebhookEvent;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\AI\ProviderDispatcher;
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
        private readonly ProviderDispatcher $providerDispatcher,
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

        if (! ProcessProviderWebhookEvent::hasDurableQueue()) {
            throw MediaPipelineException::retryable();
        }

        $persistedEventId = null;

        try {
            $this->beginProcessing($provider, $attempt, $envelope, $payloadHash, $persistedEventId);
        } catch (Throwable) {
            if ($persistedEventId !== null && $this->guard->activeRequest($requestId) !== null) {
                $this->markFailedProcessing($persistedEventId);
            }

            throw MediaPipelineException::retryable();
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
        ?string &$persistedEventId = null,
    ): ?ImageGenerationProviderEvent {
        $requestId = (string) $attempt->request_id;
        $attemptId = (string) $attempt->getKey();
        $payload = $this->eventRecorder->sanitize($envelope->payload);

        return DB::transaction(function () use ($provider, $requestId, $attemptId, $envelope, $payloadHash, $payload, &$persistedEventId): ?ImageGenerationProviderEvent {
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
                        ProviderEventStatus::Queued->value,
                        ProviderEventStatus::Processing->value,
                        ProviderEventStatus::FailedProcessing->value,
                    ])
                    ->update([
                        'status' => ProviderEventStatus::Queued->value,
                        'processed_at' => null,
                        'updated_at' => now(),
                    ]);

                if ($claimed !== 1) {
                    return null;
                }

                $event = $existing->refresh();
                $persistedEventId = (string) $event->getKey();
                $this->scheduleDispatch($persistedEventId);

                return $event;
            }

            try {
                $event = ImageGenerationProviderEvent::query()->create([
                    'request_id' => $requestId,
                    'attempt_id' => $attemptId,
                    'provider' => $provider,
                    'provider_event_id' => $envelope->providerEventId,
                    'provider_job_id' => $envelope->providerJobId,
                    'event_kind' => 'webhook',
                    'payload_hash' => $payloadHash,
                    'payload' => $payload,
                    'processed_at' => null,
                    'status' => ProviderEventStatus::Queued->value,
                ]);
            } catch (UniqueConstraintViolationException) {
                return null;
            }

            $persistedEventId = (string) $event->getKey();
            $this->scheduleDispatch($persistedEventId);

            return $event;
        });
    }

    private function scheduleDispatch(string $eventId): void
    {
        DB::afterCommit(static function () use ($eventId): void {
            if (! ProcessProviderWebhookEvent::dispatchDurably($eventId)) {
                throw new \RuntimeException('Durable queue connection is required.');
            }
        });
    }

    private function isRetryable(ImageGenerationProviderEvent $event): bool
    {
        if ($event->status === ProviderEventStatus::FailedProcessing->value) {
            return true;
        }

        if (! in_array($event->status, [
            ProviderEventStatus::Queued->value,
            ProviderEventStatus::Processing->value,
        ], true)) {
            return false;
        }

        return $event->updated_at !== null && $event->updated_at->lessThanOrEqualTo(now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS));
    }

    private function markFailedProcessing(string $eventId): void
    {
        ImageGenerationProviderEvent::query()
            ->whereKey($eventId)
            ->where('status', ProviderEventStatus::Queued->value)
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
