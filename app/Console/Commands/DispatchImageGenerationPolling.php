<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Jobs\AI\PollImageGenerationRequest;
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
            ->limit(50)
            ->get();

        foreach ($attempts as $attempt) {
            PollImageGenerationRequest::dispatch($attempt->request_id);
        }

        return self::SUCCESS;
    }
}
