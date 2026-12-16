<?php

declare(strict_types=1);

namespace App\Services\Cleanup;

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\MediaRemovalCoverage;
use App\Services\Media\StagedUploadService;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Throwable;

final class MediaProjectCleanup
{
    public function __construct(
        private readonly StagedUploadService $stagedUploads,
        private readonly GenerationPurgeService $generations,
        private readonly MediaRemovalCoverage $coverage,
    ) {}

    public function usesSharedPurge(string $projectId): bool
    {
        return $this->coverage->enabled() || DB::table('media_writer_epochs')->where('project_id', $projectId)->exists();
    }

    public function purge(string $projectId): void
    {
        if ($this->usesSharedPurge($projectId)) {
            $this->generations->purgeExpiredRequests(projectId: $projectId);
            $this->generations->purgeExpiredUploads(projectId: $projectId);

            return;
        }

        $this->purgeLegacy($projectId);
    }

    private function purgeLegacy(string $projectId): void
    {
        $deleteRequests = ImageGenerationRequestRecord::query()
            ->where('project_id', $projectId)
            ->whereRaw('expires_at <= clock_timestamp()')
            ->orderBy('id')
            ->pluck('id')->all();

        $uploadIds = ImageUploadRecord::query()
            ->where('project_id', $projectId)
            ->where(function ($query) use ($deleteRequests): void {
                $query->where(function ($unbound): void {
                    $unbound->whereNull('request_id')->whereRaw('expires_at <= clock_timestamp()');
                });

                if ($deleteRequests !== []) {
                    $query->orWhereIn('request_id', $deleteRequests);
                }
            })
            ->orderBy('id')
            ->pluck('id')->all();

        $journalIds = $this->journalQuery($deleteRequests, $uploadIds)
            ->orderBy('id')
            ->pluck('id')
            ->all();

        if ($journalIds !== [] && ! $this->eraseObjects($journalIds)) {
            throw new CleanupException('cleanup_media_unconfirmed');
        }

        DB::transaction(function () use ($projectId, $deleteRequests, $uploadIds): void {
            foreach ($deleteRequests as $requestId) {
                $this->generations->purgeExpiredRequest((string) $requestId, $projectId);
            }

            if ($uploadIds !== []) {
                ImageUploadRecord::query()
                    ->where('project_id', $projectId)
                    ->whereIn('id', $uploadIds)
                    ->whereNull('request_id')
                    ->whereRaw('expires_at <= clock_timestamp()')
                    ->delete();
            }

            if ($this->journalQuery($deleteRequests, $uploadIds)->exists()) {
                throw new CleanupException('cleanup_media_unconfirmed');
            }

            DB::afterCommit(function () use ($uploadIds): void {
                foreach ($uploadIds as $uploadId) {
                    try {
                        $this->stagedUploads->deleteStagingKey((string) $uploadId);
                    } catch (Throwable) {
                    }
                }
            });
        });

        $this->assertClear([$projectId]);
    }

    private function journalQuery(array $requestIds, array $uploadIds): Builder
    {
        if ($requestIds === [] && $uploadIds === []) {
            return MediaStorageObject::query()->whereRaw('1 = 0');
        }

        return MediaStorageObject::query()->where(function ($query) use ($requestIds, $uploadIds): void {
            if ($requestIds !== []) {
                $query->whereIn('request_id', $requestIds);
            }

            if ($uploadIds !== []) {
                if ($requestIds === []) {
                    $query->whereIn('scope_id', $uploadIds);
                } else {
                    $query->orWhereIn('scope_id', $uploadIds);
                }
            }
        });
    }

    private function eraseObjects(array $journalIds): bool
    {
        foreach (MediaStorageObject::query()->whereIn('id', $journalIds)->orderBy('id')->get() as $journal) {
            if ($journal->send_state !== null || DB::table('pending_media_removals')->where('media_storage_object_id', $journal->getKey())->exists()) {
                return false;
            }

            if ($journal->delete_state === MediaObjectJournal::STATE_PENDING
                && $journal->write_expires_at !== null
                && $journal->write_expires_at->isFuture()) {
                return false;
            }

            if (! $this->eraseObject($journal)) {
                return false;
            }

            MediaStorageObject::query()->whereKey($journal->getKey())->whereNull('send_state')->delete();
        }

        return MediaStorageObject::query()->whereIn('id', $journalIds)->doesntExist();
    }

    private function eraseObject(MediaStorageObject $journal): bool
    {
        try {
            $storage = Storage::disk($journal->disk);
            $storage->delete($journal->object_key);

            return $storage->exists($journal->object_key) === false;
        } catch (Throwable) {
            return false;
        }
    }

    public function assertClear(array $projectIds): void
    {
        if (ImageGenerationRequestRecord::query()->whereIn('project_id', $projectIds)->exists()
            || ImageUploadRecord::query()->whereIn('project_id', $projectIds)->exists()) {
            throw new CleanupException('cleanup_media_pending');
        }

        if (! $this->coverage->clear($projectIds)) {
            throw new CleanupException('cleanup_media_unconfirmed');
        }
    }
}
