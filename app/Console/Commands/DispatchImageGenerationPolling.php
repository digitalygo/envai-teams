<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Jobs\AI\PollImageGenerationRequest;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Console\Command;

final class DispatchImageGenerationPolling extends Command
{
    protected $signature = 'envai:dispatch-image-generation-polling';

    protected $description = 'Dispatch polling jobs for non-terminal image generation requests.';

    public function handle(): int
    {
        $records = ImageGenerationRequestRecord::query()
            ->whereIn('status', [
                GenerationStatus::Submitted->value,
                GenerationStatus::Queued->value,
                GenerationStatus::Processing->value,
            ])
            ->whereNotNull('next_poll_at')
            ->where('next_poll_at', '<=', now())
            ->limit(50)
            ->get();

        foreach ($records as $record) {
            PollImageGenerationRequest::dispatch((string) $record->getKey());
        }

        return self::SUCCESS;
    }
}
