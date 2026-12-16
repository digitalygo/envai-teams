<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\MediaStorageObject;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use Illuminate\Filesystem\LocalFilesystemAdapter;
use Illuminate\Support\Facades\DB;
use League\Flysystem\Local\LocalFilesystemAdapter as LocalAdapter;

final class MediaRemovalCoverage
{
    public function enabled(): bool
    {
        return app()->runningUnitTests() && config('envai.media.synthetic_writer_epoch') === true;
    }

    public function qualified(string $disk, object $storage): bool
    {
        return app()->runningUnitTests()
            && $storage === (config('envai.media.synthetic_single_put_disks', [])[$disk] ?? null)
            && $storage::class === LocalFilesystemAdapter::class
            && $storage->getAdapter()::class === LocalAdapter::class;
    }

    public function admitting(string $projectId): bool
    {
        $epoch = DB::table('media_writer_epochs')->where('project_id', $projectId)->first();
        if ($epoch === null && ! $this->enabled()) {
            return false;
        }

        if (! $this->enabled() || $epoch?->covered_from_birth !== true) {
            throw new RetentionWindowClosedException('The generation window is closed.');
        }

        return true;
    }

    public function matches(MediaStorageObject $journal, string $projectId): bool
    {
        if (! $this->admitting($projectId)) {
            return $journal->send_state === null;
        }

        return $journal->send_state !== null && DB::table('pending_media_removals')
            ->where('media_storage_object_id', $journal->getKey())
            ->where('project_id', $projectId)->exists();
    }

    public function clear(array $projectIds): bool
    {
        $epochs = DB::table('media_writer_epochs')->whereIn('project_id', $projectIds);
        if ($this->enabled() || $epochs->exists()) {
            if (! $this->enabled() || $epochs->where('covered_from_birth', true)->count() !== count($projectIds)) {
                return false;
            }
        }

        return DB::table('pending_media_removals')->whereIn('project_id', $projectIds)->doesntExist();
    }
}
