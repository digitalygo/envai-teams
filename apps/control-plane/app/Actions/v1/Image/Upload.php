<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Exceptions\MediaPipelineException;
use App\Http\Requests\v1\Image\UploadRequest;
use App\Http\Resources\v1\Image\ImageUploadResource;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\AI\Lifecycle\ImageStorageDiskResolver;
use App\Services\Media\ManagedMediaObjectKey;
use App\Services\Media\MediaClock;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\StagedUploadService;
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use RuntimeException;
use Throwable;

final class Upload
{
    use AsAction;

    private const OBJECT_KIND = 'staged_upload';

    public function __construct(
        private readonly ImageStorageDiskResolver $diskResolver,
        private readonly StagedUploadService $stagedUploads,
        private readonly MediaObjectJournal $journal,
        private readonly MediaClock $clock,
        private readonly ProjectContext $projectContext,
        private readonly ProjectAccess $projectAccess,
    ) {}

    public function handle(UploadedFile $file, ProjectContext $context): ImageUploadRecord
    {
        $apiKeyId = $this->projectAccess->assertPaidBoundary($context);
        $projectId = $context->projectId();
        $actorUserId = $context->actorUserId();
        [$record, $journal] = $this->reserve($file, $projectId, $apiKeyId, $actorUserId);

        return $this->persist($file, $record, $journal);
    }

    public function asController(UploadRequest $request): ImageUploadResource
    {
        $file = $request->file('file');
        assert($file instanceof UploadedFile);

        $record = $this->handle($file, $this->projectContext);

        return new ImageUploadResource($record);
    }

    private function reserve(UploadedFile $file, string $projectId, string $apiKeyId, ?string $actorUserId): array
    {
        $size = (int) $file->getSize();
        $quotaBytes = (int) config('envai.images.upload_quota_bytes');
        $encrypted = $this->stagedUploads->enabled();
        $disk = $this->diskResolver->disk();
        $uploadId = (new ImageUploadRecord)->newUniqueId();
        $objectKey = $encrypted
            ? ManagedMediaObjectKey::upload($uploadId)
            : ManagedMediaObjectKey::uploadPlain($uploadId);
        $mimeType = $file->getMimeType() ?? 'application/octet-stream';
        $filename = $file->getClientOriginalName();

        return DB::transaction(function () use ($projectId, $apiKeyId, $actorUserId, $size, $quotaBytes, $encrypted, $disk, $uploadId, $objectKey, $mimeType, $filename): array {
            DB::select('select pg_advisory_xact_lock(hashtext(?)::bigint)', ['media-upload-quota:'.$projectId]);

            if ($this->activeQuotaBytes($projectId) + $size > $quotaBytes) {
                throw ValidationException::withMessages([
                    'file' => ['The upload storage quota has been exceeded.'],
                ]);
            }

            [$t0, $expiresAt] = $this->clock->deadline((int) config('envai.media.staging_seconds'));

            $record = new ImageUploadRecord;
            $record->id = $uploadId;
            $record->project_id = $projectId;
            $record->api_key_id = $apiKeyId;
            $record->created_by_user_id = $actorUserId;
            $record->disk = $disk;
            $record->file_path = $objectKey;
            $record->mime_type = $mimeType;
            $record->size = $size;
            $record->original_filename = $encrypted ? '' : $filename;
            $record->status = ImageUploadRecord::STATUS_UPLOADING;
            $record->expires_at = $expiresAt;
            $record->created_at = $t0;
            $record->save();

            $journal = $this->journal->reserve(self::OBJECT_KIND, $uploadId, null, $disk, $objectKey);

            return [$record, $journal];
        });
    }

    private function activeQuotaBytes(string $projectId): int
    {
        $now = $this->clock->now();

        return (int) ImageUploadRecord::query()
            ->where('project_id', $projectId)
            ->whereIn('status', [ImageUploadRecord::STATUS_UPLOADING, ImageUploadRecord::STATUS_READY])
            ->where(function ($query) use ($now, $projectId): void {
                $query->where(function ($query) use ($now): void {
                    $query->whereNull('request_id')->where('expires_at', '>', $now);
                })->orWhereHas('request', function ($query) use ($now, $projectId): void {
                    $query->where('project_id', $projectId)
                        ->where('expires_at', '>', $now);
                });
            })
            ->sum('size');
    }

    private function persist(UploadedFile $file, ImageUploadRecord $record, MediaStorageObject $journal): ImageUploadRecord
    {
        $stagingKey = null;
        $objectStored = false;

        try {
            $content = file_get_contents($file->getRealPath());

            if ($content === false) {
                throw new RuntimeException("Failed to read uploaded image [{$record->file_path}].");
            }

            $storage = Storage::disk($record->disk);
            $update = [];

            if ($this->stagedUploads->enabled()) {
                $stagingKey = $this->stagedUploads->newDataKey();
                $this->stagedUploads->putStagingKey((string) $record->getKey(), $stagingKey, $record->expires_at);

                $encrypted = $this->stagedUploads->encrypt(
                    $content,
                    (string) $record->getKey(),
                    $record->file_path,
                    $file->getClientOriginalName(),
                    $stagingKey,
                );

                $objectStored = true;

                if ($storage->put($record->file_path, $encrypted['content']) === false) {
                    throw new RuntimeException("Failed to store encrypted image upload [{$record->file_path}].");
                }

                $update = [
                    'status' => ImageUploadRecord::STATUS_READY,
                    'encryption_envelope' => $encrypted['envelope'],
                ];
            } else {
                $objectStored = true;

                if ($storage->put($record->file_path, $content) === false) {
                    throw new RuntimeException("Failed to store image upload [{$record->file_path}].");
                }

                $update = ['status' => ImageUploadRecord::STATUS_READY];
            }

            if (! $this->publish($record, $journal, $update)) {
                throw new RuntimeException("Upload reservation [{$record->getKey()}] is no longer active.");
            }

            return $record->fresh() ?? $record;
        } catch (Throwable) {
            if ($stagingKey !== null) {
                $this->deleteKeyQuietly((string) $record->getKey());
            }

            $this->compensate($record, $journal, $objectStored);

            throw MediaPipelineException::unexpected();
        }
    }

    private function publish(ImageUploadRecord $record, MediaStorageObject $journal, array $update): bool
    {
        return (bool) DB::transaction(function () use ($record, $journal, $update): bool {
            $now = $this->clock->now();

            $updated = ImageUploadRecord::query()
                ->whereKey($record->getKey())
                ->where('status', ImageUploadRecord::STATUS_UPLOADING)
                ->whereNull('request_id')
                ->where('expires_at', '>', $now)
                ->update($update + ['updated_at' => $now]);

            if ($updated === 0) {
                return false;
            }

            $writeToken = (string) $journal->write_token;

            if ($writeToken === '' || ! $this->journal->markWritten($journal, $writeToken, $now)) {
                throw new RuntimeException("Upload journal entry for [{$record->getKey()}] lost its write lease.");
            }

            return true;
        });
    }

    private function compensate(ImageUploadRecord $record, MediaStorageObject $journal, bool $objectStored): void
    {
        try {
            ImageUploadRecord::query()->whereKey($record->getKey())->delete();
        } catch (Throwable) {
        }

        if (! $objectStored) {
            try {
                MediaStorageObject::query()->whereKey($journal->getKey())->delete();
            } catch (Throwable) {
            }

            return;
        }

        if ($this->deleteObjectIfConfirmed($record->disk, $record->file_path)) {
            try {
                MediaStorageObject::query()->whereKey($journal->getKey())->delete();
            } catch (Throwable) {
            }

            return;
        }

        try {
            $this->journal->retainDeleteIntent(
                self::OBJECT_KIND,
                (string) $record->getKey(),
                null,
                $record->disk,
                $record->file_path,
                'upload_compensation_failed',
            );
        } catch (Throwable) {
        }
    }

    private function deleteObjectIfConfirmed(string $disk, string $path): bool
    {
        try {
            $storage = Storage::disk($disk);

            if ($storage->delete($path) === true) {
                return true;
            }

            return $storage->exists($path) === false;
        } catch (Throwable) {
            return false;
        }
    }

    private function deleteKeyQuietly(string $uploadId): void
    {
        try {
            $this->stagedUploads->deleteStagingKey($uploadId);
        } catch (Throwable) {
        }
    }
}
