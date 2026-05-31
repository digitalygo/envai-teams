<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\ImageGenerationRequestRecord;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Storage;

final class PruneExpiredArtifacts extends Command
{
    protected $signature = 'envai:prune-expired-artifacts';

    protected $description = 'Delete generated image files for records older than 24 hours.';

    public function handle(): int
    {
        $records = ImageGenerationRequestRecord::query()
            ->whereNotNull('expires_at')
            ->where('expires_at', '<=', now())
            ->whereNotNull('result_files')
            ->get();

        $deletedCount = 0;
        $failedCount = 0;

        foreach ($records as $record) {
            $files = is_array($record->result_files) ? $record->result_files : [];

            $remainingFiles = [];
            $anyFileRemaining = false;

            foreach ($files as $file) {
                if (! isset($file['disk'], $file['path'])) {
                    continue;
                }

                $diskName = $file['disk'];
                $path = $file['path'];

                if ($diskName === 'remote') {
                    $remainingFiles[] = $file;

                    continue;
                }

                $disk = Storage::disk($diskName);

                if (! $disk->exists($path)) {
                    continue;
                }

                $deleted = $disk->delete($path);

                if ($deleted) {
                    $deletedCount++;
                } else {
                    $failedCount++;

                    if (! $disk->exists($path)) {
                        continue;
                    }

                    $remainingFiles[] = $file;
                    $anyFileRemaining = true;

                    Log::warning('Failed to delete expired artifact, will retry on next run.', [
                        'record_id' => (string) $record->getKey(),
                        'disk' => $diskName,
                        'path' => $path,
                    ]);
                }
            }

            $resultPayload = is_array($record->result_payload) ? $record->result_payload : [];

            if ($remainingFiles === []) {
                if (isset($resultPayload['images']) && is_array($resultPayload['images'])) {
                    $resultPayload['images'] = array_map(function (array $image): array {
                        $image['source_url'] = null;

                        return $image;
                    }, $resultPayload['images']);
                }

                $record->update([
                    'result_files' => null,
                    'result_payload' => $resultPayload,
                    'expires_at' => null,
                ]);
            } elseif ($anyFileRemaining) {
                $record->update([
                    'result_files' => $remainingFiles,
                ]);
            }
        }

        $message = "Pruned {$deletedCount} artifact files across {$records->count()} records.";
        if ($failedCount > 0) {
            $message .= " Retained metadata for {$failedCount} failed deletions.";
        }
        $this->info($message);

        return self::SUCCESS;
    }
}
