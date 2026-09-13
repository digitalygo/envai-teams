<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Jobs\AI\PollImageGenerationRequest;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationAttemptRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Console\Command;

final class DispatchImageGenerationPolling extends Command
{
    protected $signature = 'envai:dispatch-image-generation-polling';

    protected $description = 'Dispatch polling jobs for non-terminal image generation attempts.';

    public function handle(): int
    {
        $attempts = ImageGenerationAttemptRecord::query()
            ->whereIn('status', [
                GenerationStatus::Submitted->value,
                GenerationStatus::Queued->value,
                GenerationStatus::Processing->value,
            ])
            ->whereNotNull('next_poll_at')
            ->where('next_poll_at', '<=', now())
            ->whereNull('superseded_at')
            ->whereHas('request', fn ($query) => $query->whereRaw('image_generation_requests.expires_at > clock_timestamp()'))
            ->limit(50)
            ->get();

        foreach ($attempts as $attempt) {
            PollImageGenerationRequest::dispatch($attempt->request_id);
        }

        $recoveryAttempts = ImageGenerationAttemptRecord::query()
            ->where('status', GenerationStatus::Accepted->value)
            ->whereNotNull('next_poll_at')
            ->where('next_poll_at', '<=', now())
            ->whereNull('superseded_at')
            ->whereHas('request', fn ($query) => $query->whereRaw('image_generation_requests.expires_at > clock_timestamp()'))
            ->limit(50)
            ->get();

        foreach ($recoveryAttempts as $attempt) {
            SubmitSynchronousImageGeneration::dispatch($attempt->request_id, (string) $attempt->getKey());
        }

        return self::SUCCESS;
    }
}
