<?php

declare(strict_types=1);

namespace App\Services\Cleanup;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Media\MediaBillingAggregateService;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\StagedUploadService;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Throwable;

final class MediaProjectCleanup
{
    public function __construct(
        private readonly StagedUploadService $stagedUploads,
        private readonly MediaBillingAggregateService $billing,
    ) {}

    public function purge(string $projectId): void
    {
        $requests = ImageGenerationRequestRecord::query()
            ->where('project_id', $projectId)
            ->orderBy('id')
            ->get();
        $deleteRequests = [];

        foreach ($requests as $request) {
            if ($request->expires_at->greaterThan(now())) {
                continue;
            }

            if (! $this->neverSubmitted($request)) {
                if ($this->terminal($request)) {
                    $this->billing->reconcile($request);
                } else {
                    $this->billing->captureUnknown($request);
                }
            }

            $deleteRequests[] = (string) $request->getKey();
        }

        $deleteUploads = ImageUploadRecord::query()
            ->where('project_id', $projectId)
            ->where(function ($query) use ($deleteRequests): void {
                $query->where(function ($unbound): void {
                    $unbound->whereNull('request_id')->where('expires_at', '<=', now());
                });

                if ($deleteRequests !== []) {
                    $query->orWhereIn('request_id', $deleteRequests);
                }
            })
            ->orderBy('id')
            ->get();

        $journalIds = $this->journalQuery($deleteRequests, $deleteUploads->modelKeys())
            ->orderBy('id')
            ->pluck('id')
            ->all();

        if ($journalIds !== [] && ! $this->eraseObjects($journalIds)) {
            throw new CleanupException('cleanup_media_unconfirmed');
        }

        DB::transaction(function () use ($deleteRequests, $deleteUploads): void {
            if ($deleteUploads->isNotEmpty()) {
                ImageUploadRecord::query()
                    ->whereIn('id', $deleteUploads->modelKeys())
                    ->orderBy('id')
                    ->lockForUpdate()
                    ->get();
            }

            if ($deleteRequests !== []) {
                ImageGenerationRequestRecord::query()
                    ->whereIn('id', $deleteRequests)
                    ->orderBy('id')
                    ->lockForUpdate()
                    ->get();
            }

            if ($deleteUploads->isNotEmpty()) {
                ImageUploadRecord::query()->whereIn('id', $deleteUploads->modelKeys())->delete();
            }

            ImageGenerationRequestRecord::query()->whereIn('id', $deleteRequests)->delete();
        });

        foreach ($deleteRequests as $requestId) {
            try {
                $this->stagedUploads->deleteGenerationKey($requestId);
            } catch (Throwable) {
            }
        }

        foreach ($deleteUploads->modelKeys() as $uploadId) {
            try {
                $this->stagedUploads->deleteStagingKey((string) $uploadId);
            } catch (Throwable) {
            }
        }

        $this->assertNoContentRemains($projectId);
    }

    private function terminal(ImageGenerationRequestRecord $request): bool
    {
        return $request->status instanceof GenerationStatus && $request->status->isTerminal();
    }

    private function neverSubmitted(ImageGenerationRequestRecord $request): bool
    {
        if ($request->status !== GenerationStatus::Accepted || $request->submitted_at !== null) {
            return false;
        }

        return ! ImageGenerationAttemptRecord::query()
            ->where('request_id', $request->getKey())
            ->whereNotNull('submitted_at')
            ->exists();
    }

    private function journalQuery(array $requestIds, array $uploadIds)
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
            if ($journal->delete_state === MediaObjectJournal::STATE_PENDING
                && $journal->write_expires_at !== null
                && $journal->write_expires_at->isFuture()) {
                return false;
            }

            if (! $this->eraseObject($journal)) {
                return false;
            }

            MediaStorageObject::query()->whereKey($journal->getKey())->delete();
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

    private function assertNoContentRemains(string $projectId): void
    {
        if (ImageGenerationRequestRecord::query()->where('project_id', $projectId)->exists()) {
            throw new CleanupException('cleanup_media_pending');
        }

        if (ImageUploadRecord::query()->where('project_id', $projectId)->exists()) {
            throw new CleanupException('cleanup_media_pending');
        }
    }
}
