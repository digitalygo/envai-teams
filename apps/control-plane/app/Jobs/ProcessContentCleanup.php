<?php

declare(strict_types=1);

namespace App\Jobs;

use App\Services\Cleanup\ContentCleanupService;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Queue\Queueable;

final class ProcessContentCleanup implements ShouldQueue
{
    use Queueable;

    public int $tries = 1;

    public function handle(ContentCleanupService $cleanup): void
    {
        $cleanup->processDue();
    }
}
