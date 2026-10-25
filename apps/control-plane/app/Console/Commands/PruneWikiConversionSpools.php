<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\FileConversionAttempt;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\Storage;

final class PruneWikiConversionSpools extends Command
{
    protected $signature = 'wiki:prune-conversion-spools';

    protected $description = 'Remove expired terminal or orphan conversion transport payloads';

    public function handle(): int
    {
        $cutoff = now()->subSeconds((int) config('wiki_conversion.spool_retention_seconds', 86400))->getTimestamp();
        foreach (config('wiki_conversion.spool_disks', ['s3']) as $diskName) {
            $disk = Storage::disk($diskName);
            foreach ($disk->allFiles('wiki-conversion-spool') as $key) {
                if (preg_match('/^wiki-conversion-spool\/[^\/]+\/[^\/]+\/(wca_[a-zA-Z0-9]+)\/[a-f0-9]{64}\.json$/D', $key, $match) !== 1 || $disk->lastModified($key) > $cutoff) {
                    continue;
                }
                $attempt = FileConversionAttempt::query()->find($match[1]);
                if ($attempt !== null && ! in_array($attempt->status, ['completed', 'failed'], true)) {
                    ConvertWikiSource::dispatchDurably($attempt->conversion_job_id);

                    continue;
                }
                if ($disk->delete($key) && $attempt?->callback_storage_key === $key) {
                    $attempt->update(['callback_storage_key' => null]);
                }
            }
        }

        return self::SUCCESS;
    }
}
