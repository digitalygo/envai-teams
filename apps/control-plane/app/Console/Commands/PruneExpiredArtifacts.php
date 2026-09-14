<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Services\Media\GenerationPurgeService;
use Illuminate\Console\Command;

final class PruneExpiredArtifacts extends Command
{
    protected $signature = 'envai:prune-expired-artifacts';

    protected $description = 'Hard-delete expired generation graphs from PostgreSQL without contacting object storage.';

    public function handle(GenerationPurgeService $purge): int
    {
        $requests = $purge->purgeExpiredRequests();
        $uploads = $purge->purgeExpiredUploads();

        $this->info(sprintf(
            'Purged %d generation(s) and %d staged upload(s).',
            $requests,
            $uploads,
        ));

        return self::SUCCESS;
    }
}
