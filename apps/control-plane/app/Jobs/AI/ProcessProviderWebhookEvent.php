<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Exceptions\MediaPipelineException;
use App\Models\ImageGenerationProviderEvent;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\AI\Lifecycle\ProviderWebhookProcessor;
use App\Services\Media\Exceptions\MediaEncryptionException;
use App\Services\Media\Exceptions\MediaKeyStoreException;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Foundation\Queue\Queueable;
use Illuminate\Queue\Middleware\WithoutOverlapping;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use Throwable;

final class ProcessProviderWebhookEvent implements ShouldQueue
{
    use Dispatchable, Queueable;

    public const int TIMEOUT_SECONDS = 180;

    public const int PROCESSING_LEASE_SECONDS = 240;

    public int $tries = 1;

    public int $timeout = 180;

    public function __construct(public readonly string $eventId) {}

    public function middleware(): array
    {
        return [
            (new WithoutOverlapping($this->eventId))
                ->expireAfter(self::PROCESSING_LEASE_SECONDS)
                ->dontRelease(),
        ];
    }

    public static function hasDurableQueue(): bool
    {
        $connection = config('queue.default');

        return is_string($connection)
            && in_array(config('queue.connections.'.$connection.'.driver'), ['database', 'redis', 'sqs', 'beanstalkd'], true);
    }

    public static function dispatchDurably(string $eventId): bool
    {
        if (! self::hasDurableQueue()) {
            return false;
        }

        self::dispatch($eventId)
            ->onConnection((string) config('queue.default'))
            ->afterCommit();

        return true;
    }

    public function handle(
        ProviderWebhookProcessor $processor,
        ?GenerationRetentionGuard $guard = null,
    ): void {
        try {
            $this->execute($processor, $guard ?? app(GenerationRetentionGuard::class));
        } catch (MediaPipelineException $e) {
            throw $e;
        } catch (Throwable) {
            throw MediaPipelineException::retryable();
        }
    }

    private function execute(
        ProviderWebhookProcessor $processor,
        GenerationRetentionGuard $guard,
    ): void {
        $claimed = $this->claimEvent($guard);

        if ($claimed === null) {
            return;
        }

        [$attempt, $event, $claimTimestamp] = $claimed;
        $requestId = (string) $attempt->request_id;

        try {
            $payload = $event->payload;
        } catch (MediaKeyStoreException|MediaEncryptionException) {
            if ($guard->activeRequest($requestId) !== null) {
                $this->markFailedProcessing($claimTimestamp);
            }

            return;
        }

        if (! is_array($payload)) {
            if ($guard->activeRequest($requestId) !== null) {
                $this->markFailedProcessing($claimTimestamp);
            }

            return;
        }

        try {
            $processor->process($attempt, $payload);
        } catch (Throwable $e) {
            if ($guard->activeRequest($requestId) !== null) {
                $this->markFailedProcessing($claimTimestamp);
            }

            throw $e;
        }

        if ($guard->activeRequest($requestId) !== null) {
            $this->markAccepted($claimTimestamp);
        }
    }

    private function claimEvent(GenerationRetentionGuard $guard): ?array
    {
        $probe = ImageGenerationProviderEvent::query()
            ->select(['id', 'request_id', 'attempt_id', 'provider', 'event_kind'])
            ->find($this->eventId);

        if ($probe === null || $probe->event_kind !== 'webhook') {
            return null;
        }

        $requestId = $probe->request_id;
        $attemptId = $probe->attempt_id;

        if (! is_string($requestId) || $requestId === '' || ! is_string($attemptId) || $attemptId === '') {
            return null;
        }

        return DB::transaction(function () use ($guard, $requestId, $attemptId): ?array {
            $request = $guard->activeRequest($requestId, null, true);
            if ($request === null) {
                return null;
            }

            $attempt = $guard->activeAttemptForRequest($requestId, $attemptId, true);
            if ($attempt === null) {
                return null;
            }

            if ((string) $request->current_attempt_id !== (string) $attempt->getKey()) {
                return null;
            }

            $event = ImageGenerationProviderEvent::query()
                ->lockForUpdate()
                ->find($this->eventId);

            if ($event === null || $event->event_kind !== 'webhook') {
                return null;
            }

            if ((string) $event->request_id !== $requestId || (string) $event->attempt_id !== $attemptId) {
                return null;
            }

            if ((string) $event->provider !== (string) $attempt->provider) {
                return null;
            }

            if ($request->provider !== null && $request->provider !== '' && (string) $event->provider !== (string) $request->provider) {
                return null;
            }

            if (! $this->isClaimable($event)) {
                return null;
            }

            if (($request->status instanceof GenerationStatus && $request->status->isTerminal())
                || ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal())) {
                $now = now();
                ImageGenerationProviderEvent::query()
                    ->whereKey($this->eventId)
                    ->update([
                        'status' => ProviderEventStatus::IgnoredDuplicate->value,
                        'processed_at' => $now,
                        'updated_at' => $now,
                    ]);

                return null;
            }

            $claimTimestamp = now();
            ImageGenerationProviderEvent::query()
                ->whereKey($this->eventId)
                ->update([
                    'status' => ProviderEventStatus::Processing->value,
                    'processed_at' => null,
                    'updated_at' => $claimTimestamp,
                ]);

            return [$attempt, $event->refresh(), $claimTimestamp];
        });
    }

    private function isClaimable(ImageGenerationProviderEvent $event): bool
    {
        if (in_array($event->status, [
            ProviderEventStatus::Queued->value,
            ProviderEventStatus::FailedProcessing->value,
        ], true)) {
            return true;
        }

        if ($event->status !== ProviderEventStatus::Processing->value) {
            return false;
        }

        return $event->updated_at !== null && $event->updated_at->lessThanOrEqualTo(now()->subSeconds(self::PROCESSING_LEASE_SECONDS));
    }

    private function markAccepted(Carbon $claimTimestamp): void
    {
        ImageGenerationProviderEvent::query()
            ->whereKey($this->eventId)
            ->where('status', ProviderEventStatus::Processing->value)
            ->where('updated_at', $claimTimestamp)
            ->update([
                'status' => ProviderEventStatus::Accepted->value,
                'processed_at' => now(),
                'updated_at' => now(),
            ]);
    }

    private function markFailedProcessing(Carbon $claimTimestamp): void
    {
        ImageGenerationProviderEvent::query()
            ->whereKey($this->eventId)
            ->where('status', ProviderEventStatus::Processing->value)
            ->where('updated_at', $claimTimestamp)
            ->update([
                'status' => ProviderEventStatus::FailedProcessing->value,
                'processed_at' => now(),
                'updated_at' => now(),
            ]);
    }
}
