<?php

declare(strict_types=1);

namespace App\Jobs;

use App\Services\ChatAttachments\ProtectedOcrWork;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Queue\Queueable;

final class CleanupProtectedOcr implements ShouldQueue
{
    use Queueable;

    public int $timeout = 180;

    public int $backoff = 300;

    public int $tries = 0;

    public function __construct(public readonly string $attemptId)
    {
        $this->beforeCommit();
    }

    public function handle(ProtectedOcrWork $work): void
    {
        try {
            if (! $work->cleanup($this->attemptId)) {
                $this->release(60);
            }
        } catch (\Throwable) {
            throw new \RuntimeException('protected_ocr_cleanup_retry');
        }
    }
}
