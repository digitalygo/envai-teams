<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiSource;
use App\Models\WikiUploadIntent;
use Illuminate\Database\Eloquent\ModelNotFoundException;

final class StagedOriginalGuard
{
    public static function assertVisible(WikiSource $source): void
    {
        if (self::visible($source)) {
            return;
        }

        throw (new ModelNotFoundException)->setModel(WikiSource::class, [$source->id]);
    }

    private static function visible(WikiSource $source): bool
    {
        return ($source->metadata['processing'] ?? null) === 'original'
            && $source->withdrawn_at === null
            && $source->deleted_at === null
            && ! in_array($source->lifecycle, ['deleting', 'deleted'], true)
            && WikiUploadIntent::query()
                ->where('file_id', $source->id)
                ->where('processing', 'original')
                ->where('status', 'accepted')
                ->exists();
    }
}
