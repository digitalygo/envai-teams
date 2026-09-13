<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Services\Media\MediaObjectReclaimer;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\Log;

final class ReclaimMediaStorageObjects extends Command
{
    private const int REPEATED_FAILURE_THRESHOLD = 3;

    protected $signature = 'envai:reclaim-media-objects {--limit=}';

    protected $description = 'Reclaim managed storage objects recorded in the content-free journal.';

    public function handle(MediaObjectReclaimer $reclaimer): int
    {
        $limit = (int) ($this->option('limit') ?: config('envai.media.journal_reclaim_batch', 50));
        $reclaimed = $reclaimer->reclaim(max(1, $limit));

        $this->reportBacklog($reclaimer);

        $this->info(sprintf('Reclaimed %d media object(s).', $reclaimed));

        return self::SUCCESS;
    }

    private function reportBacklog(MediaObjectReclaimer $reclaimer): void
    {
        $backlog = $reclaimer->backlog(self::REPEATED_FAILURE_THRESHOLD);

        if ($backlog['total'] === 0) {
            return;
        }

        Log::warning('Media object reclamation backlog detected.', [
            'deletion_backlog' => $backlog['total'],
            'oldest_overdue_bucket' => $this->overdueBucket($backlog['oldest_overdue_seconds']),
            'repeated_failures' => $backlog['repeated_failures'],
        ]);
    }

    private function overdueBucket(int $ageSeconds): string
    {
        if ($ageSeconds >= 86_400) {
            return '24h_plus';
        }

        if ($ageSeconds >= 3_600) {
            return '1h_to_24h';
        }

        if ($ageSeconds >= 300) {
            return '5m_to_1h';
        }

        return 'under_5m';
    }
}
