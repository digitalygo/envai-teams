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
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\AI\ProviderDispatcher;
use App\Services\Media\Exceptions\MediaKeyNotFoundException;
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
            $this->ingest($provider, $envelope);
        } catch (Throwable) {
            throw MediaPipelineException::retryable();
        }
    }

    public function asController(string $provider, HandleRequest $request): JsonResponse
    {
        $this->handle($provider, $request);

        return response()->json(['status' => 'ok'], 200);
    }

    private function ingest(string $provider, ProviderWebhookEnvelopeData $envelope): void
    {
        foreach ([
            'callback_token_lookup' => $envelope->callbackToken,
            'provider_job_id_lookup' => $envelope->providerJobId,
            'provider_request_id_lookup' => $envelope->providerRequestId,
        ] as $column => $identifier) {
            $lookup = ProviderIdentifierLookup::hash($identifier);
            if ($lookup === null) {
                continue;
            }

            $candidate = ImageGenerationAttemptRecord::query()
                ->where($column, $lookup)
                ->where('provider', $provider)
                ->first(['id', 'request_id']);

            if ($candidate === null) {
                continue;
            }

            $requestId = (string) $candidate->request_id;
            $attemptId = (string) $candidate->getKey();
            $insertConflict = false;
            $record = function (ImageGenerationRequestRecord $request) use ($provider, $attemptId, $column, $lookup, $envelope, &$insertConflict): void {
                if ($request->current_attempt_id !== $attemptId || $request->status->isTerminal()) {
                    return;
                }

                $attempt = ImageGenerationAttemptRecord::query()
                    ->whereKey($attemptId)
                    ->where('request_id', $request->getKey())
                    ->where('provider', $provider)
                    ->where($column, $lookup)
                    ->whereNull('superseded_at')
                    ->lockForUpdate()
                    ->first();

                if ($attempt === null || $attempt->status->isTerminal() || ! $this->guard->isActive($request->expires_at)) {
                    return;
                }

                try {
                    if ($column === 'callback_token_lookup' && ! $this->callbackAttemptMatchesProviderIds($attempt, $envelope)) {
                        return;
                    }
                } catch (MediaKeyNotFoundException) {
                    return;
                }

                $this->recordEvent($attempt, $envelope, $insertConflict);
            };

            try {
                $this->guard->transactionally($requestId, $record);
            } catch (UniqueConstraintViolationException) {
                if (! $insertConflict) {
                    throw MediaPipelineException::retryable();
                }

                $this->guard->transactionally($requestId, $record);
            }

            return;
        }
    }

    private function callbackAttemptMatchesProviderIds(
        ImageGenerationAttemptRecord $attempt,
        ProviderWebhookEnvelopeData $envelope,
    ): bool {
        foreach ([
            'provider_job_id' => $envelope->providerJobId,
            'provider_request_id' => $envelope->providerRequestId,
        ] as $column => $identifier) {
            if (in_array($identifier, [null, '', '0'], true)) {
                continue;
            }

            $storedLookup = $attempt->getRawOriginal($column.'_lookup');
            if ($storedLookup !== null && ! hash_equals($storedLookup, ProviderIdentifierLookup::hash($identifier))) {
                return false;
            }

            $stored = $attempt->$column;
            if (! in_array($stored, [null, '', '0'], true) && $stored !== $identifier) {
                return false;
            }
        }

        return true;
    }

    private function recordEvent(
        ImageGenerationAttemptRecord $attempt,
        ProviderWebhookEnvelopeData $envelope,
        bool &$insertConflict,
    ): void {
        $requestId = (string) $attempt->request_id;
        $attemptId = (string) $attempt->getKey();
        $payload = $this->eventRecorder->sanitize($envelope->payload);

        try {
            $payloadHash = $this->eventRecorder->webhookPayloadHash($requestId, $payload);
        } catch (MediaKeyNotFoundException) {
            return;
        }

        $existing = ImageGenerationProviderEvent::query()
            ->where('request_id', $requestId)
            ->where('provider', $attempt->provider)
            ->where('attempt_id', $attemptId)
            ->where('payload_hash', $payloadHash)
            ->where('event_kind', 'webhook')
            ->lockForUpdate()
            ->first();

        if ($existing !== null && ($insertConflict || ! $this->isRetryable($existing))) {
            return;
        }

        if ($insertConflict || ! ProcessProviderWebhookEvent::hasDurableQueue()) {
            throw MediaPipelineException::retryable();
        }

        if ($existing !== null) {
            $event = $existing;
            $event->status = ProviderEventStatus::Queued->value;
            $event->processed_at = null;
            $event->updated_at = now();
        } else {
            try {
                $event = new ImageGenerationProviderEvent([
                    'request_id' => $requestId,
                    'attempt_id' => $attemptId,
                    'provider' => $attempt->provider,
                    'provider_event_id' => $envelope->providerEventId,
                    'provider_job_id' => $envelope->providerJobId,
                    'event_kind' => 'webhook',
                    'payload_hash' => $payloadHash,
                    'payload' => $payload,
                    'processed_at' => null,
                    'status' => ProviderEventStatus::Queued->value,
                ]);
            } catch (MediaKeyNotFoundException) {
                return;
            }
        }

        try {
            if (! $event->save()) {
                throw MediaPipelineException::retryable();
            }
        } catch (UniqueConstraintViolationException $exception) {
            $insertConflict = $existing === null;

            throw $exception;
        }

        $this->scheduleDispatch($requestId, (string) $event->getKey());
    }

    private function scheduleDispatch(string $requestId, string $eventId): void
    {
        DB::afterCommit(function () use ($requestId, $eventId): void {
            try {
                if ($this->guard->activeRequest($requestId) === null) {
                    return;
                }
            } catch (Throwable) {
                throw MediaPipelineException::retryable();
            }

            if (rescue(static fn (): bool => ProcessProviderWebhookEvent::dispatchDurably($eventId), false, report: false)) {
                return;
            }

            rescue(function () use ($requestId, $eventId): void {
                if ($this->guard->activeRequest($requestId) !== null) {
                    $this->markFailedProcessing($eventId);
                }
            }, report: false);

            throw MediaPipelineException::retryable();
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
}
