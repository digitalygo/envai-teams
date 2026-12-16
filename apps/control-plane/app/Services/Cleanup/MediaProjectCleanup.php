<?php

declare(strict_types=1);

namespace App\Services\Cleanup;

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\MediaRemovalCoverage;

final class MediaProjectCleanup
{
    public function __construct(
        private readonly GenerationPurgeService $generations,
        private readonly MediaRemovalCoverage $coverage,
    ) {}

    public function purge(string $projectId): void
    {
        $this->generations->purgeExpiredRequests(projectId: $projectId);
        $this->generations->purgeExpiredUploads(projectId: $projectId);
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
