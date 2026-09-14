<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use Illuminate\Support\Collection;

final class MediaObjectLockOrder
{
    private const string STAGED_UPLOAD_KIND = 'staged_upload';

    public function lockLinkedParent(MediaStorageObject $journal): void
    {
        if ($journal->object_kind === self::STAGED_UPLOAD_KIND && is_string($journal->scope_id) && $journal->scope_id !== '') {
            ImageUploadRecord::query()
                ->whereKey($journal->scope_id)
                ->lockForUpdate()
                ->first();

            return;
        }

        if (is_string($journal->request_id) && $journal->request_id !== '') {
            ImageGenerationRequestRecord::query()
                ->whereKey($journal->request_id)
                ->lockForUpdate()
                ->first();
        }
    }

    public function lockJournalForClaim(string $journalId): ?MediaStorageObject
    {
        return MediaStorageObject::query()
            ->whereKey($journalId)
            ->lock('for update skip locked')
            ->first();
    }

    public function lockStagedUploadJournalsForUploads(array $uploadIds): Collection
    {
        if ($uploadIds === []) {
            return collect();
        }

        $ids = $uploadIds;
        sort($ids, SORT_STRING);

        return MediaStorageObject::query()
            ->where('object_kind', self::STAGED_UPLOAD_KIND)
            ->whereIn('scope_id', $ids)
            ->orderBy('id')
            ->lockForUpdate()
            ->get()
            ->groupBy('scope_id');
    }
}
