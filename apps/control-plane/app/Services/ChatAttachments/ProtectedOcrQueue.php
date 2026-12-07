<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Services\Wiki\WikiException;
use DateTimeInterface;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Queue\DatabaseQueue;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Queue;

final class ProtectedOcrQueue
{
    public function push(ShouldQueue $job, ?DateTimeInterface $at = null): void
    {
        $queue = Queue::connection('protected-ocr');
        if (! $queue instanceof DatabaseQueue || $queue->getDatabase() !== DB::connection() || DB::transactionLevel() < 1) {
            throw new WikiException('protected_ocr_queue_unavailable', 503);
        }
        if ($at === null) {
            $queue->push($job);
        } else {
            $queue->later($at, $job);
        }
    }
}
