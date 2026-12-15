<?php

declare(strict_types=1);

namespace App\Jobs;

use App\Services\ChatAttachments\ProtectedOcrProviderInput;
use App\Services\ChatAttachments\ProtectedOcrWork;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Queue\Queueable;

final class RunProtectedOcr implements ShouldQueue
{
    use Queueable;

    public int $timeout = 600;

    public int $tries = 3;

    public int $backoff = ProtectedOcrProviderInput::SUBMISSION_WINDOW_SECONDS;

    public function __construct(public readonly string $attemptId)
    {
        $this->beforeCommit();
    }

    public function handle(ProtectedOcrWork $work): void
    {
        try {
            $work->run($this->attemptId);
        } catch (\Throwable) {
            throw new \RuntimeException('protected_ocr_worker_retry');
        }
    }
}
