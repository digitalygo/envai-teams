<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Storage;
use Throwable;

final class PruneExpiredArtifacts extends Command
{
    protected $signature = 'envai:prune-expired-artifacts';

    protected $description = 'Delete generated image files and expired uploads older than 24 hours.';

    public function handle(): int
    {
        $deletedCount = 0;
        $failedCount = 0;

        $this->pruneGenerationArtifacts($deletedCount, $failedCount);
        $this->pruneExpiredUploads($deletedCount, $failedCount);

        $message = "Pruned {$deletedCount} artifact files.";
        if ($failedCount > 0) {
            $message .= " Retained metadata for {$failedCount} failed deletions.";
        }
        $this->info($message);

        return self::SUCCESS;
    }

    private function pruneGenerationArtifacts(int &$deletedCount, int &$failedCount): void
    {
        $records = ImageGenerationRequestRecord::query()
            ->whereNotNull('expires_at')
            ->where('expires_at', '<=', now())
            ->whereNotNull('result_files')
            ->get();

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

                try {
                    $disk = Storage::disk($diskName);
                    $exists = $disk->exists($path);
                } catch (Throwable) {
                    $failedCount++;
                    $remainingFiles[] = $file;
                    $anyFileRemaining = true;

                    Log::warning('Failed to reach expired artifact, will retry on next run.', [
                        'record_id' => (string) $record->getKey(),
                        'disk' => $diskName,
                        'path' => $path,
                    ]);

                    continue;
                }

                if (! $exists) {
                    continue;
                }

                try {
                    $deleted = $disk->delete($path);
                } catch (Throwable) {
                    $deleted = false;
                }

                if ($deleted) {
                    $deletedCount++;
                } else {
                    $failedCount++;

                    try {
                        $stillExists = $disk->exists($path);
                    } catch (Throwable) {
                        $stillExists = true;
                    }

                    if (! $stillExists) {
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
    }

    private function pruneExpiredUploads(int &$deletedCount, int &$failedCount): void
    {
        $uploads = ImageUploadRecord::query()
            ->where('expires_at', '<=', now())
            ->get();

        foreach ($uploads as $upload) {
            try {
                $disk = Storage::disk($upload->disk);
                $exists = $disk->exists($upload->file_path);
            } catch (Throwable) {
                $failedCount++;

                Log::warning('Failed to reach expired upload file.', [
                    'upload_id' => (string) $upload->getKey(),
                    'disk' => $upload->disk,
                    'path' => $upload->file_path,
                ]);

                continue;
            }

            if (! $exists) {
                $upload->delete();

                continue;
            }

            try {
                $deleted = $disk->delete($upload->file_path);
            } catch (Throwable) {
                $deleted = false;
            }

            if ($deleted) {
                $deletedCount++;
                $upload->delete();
            } else {
                $failedCount++;

                Log::warning('Failed to delete expired upload file.', [
                    'upload_id' => (string) $upload->getKey(),
                    'disk' => $upload->disk,
                    'path' => $upload->file_path,
                ]);
            }
        }
    }
}
