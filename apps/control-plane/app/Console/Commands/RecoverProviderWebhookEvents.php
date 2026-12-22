<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Jobs\AI\ProcessProviderWebhookEvent;
use App\Models\ImageGenerationProviderEvent;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use Illuminate\Console\Command;

final class RecoverProviderWebhookEvents extends Command
{
    protected $signature = 'envai:recover-provider-webhook-events';

    protected $description = 'Dispatch queued, failed, or stale provider webhook events for active generations.';

    public function handle(): int
    {
        if (! ProcessProviderWebhookEvent::hasDurableQueue()) {
            $this->error('async_queue_required');

            return self::FAILURE;
        }

        $staleThreshold = now()->subSeconds(ProcessProviderWebhookEvent::PROCESSING_LEASE_SECONDS);

        $eventIds = ImageGenerationProviderEvent::query()
            ->where('event_kind', 'webhook')
            ->where(function ($query) use ($staleThreshold): void {
                $query
                    ->where('status', ProviderEventStatus::FailedProcessing->value)
                    ->orWhere(function ($sub) use ($staleThreshold): void {
                        $sub->whereIn('status', [
                            ProviderEventStatus::Queued->value,
                            ProviderEventStatus::Processing->value,
                        ])->where('updated_at', '<=', $staleThreshold);
                    });
            })
            ->whereExists(function ($sub): void {
                $sub->selectRaw('1')
                    ->from('image_generation_requests')
                    ->join('image_generation_attempts', 'image_generation_attempts.id', '=', 'image_generation_requests.current_attempt_id')
                    ->whereColumn('image_generation_requests.id', 'image_generation_provider_events.request_id')
                    ->whereColumn('image_generation_attempts.id', 'image_generation_provider_events.attempt_id')
                    ->whereRaw('image_generation_requests.expires_at > clock_timestamp()')
                    ->whereNotIn('image_generation_requests.status', [
                        GenerationStatus::Succeeded->value,
                        GenerationStatus::Failed->value,
                        GenerationStatus::Cancelled->value,
                    ])
                    ->whereNull('image_generation_attempts.superseded_at')
                    ->whereNotIn('image_generation_attempts.status', [
                        GenerationStatus::Succeeded->value,
                        GenerationStatus::Failed->value,
                        GenerationStatus::Cancelled->value,
                    ]);
            })
            ->orderBy('updated_at')
            ->limit(50)
            ->pluck('id');

        foreach ($eventIds as $eventId) {
            ProcessProviderWebhookEvent::dispatchDurably((string) $eventId);
        }

        return self::SUCCESS;
    }
}
