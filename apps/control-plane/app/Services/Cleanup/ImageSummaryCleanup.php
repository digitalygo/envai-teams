<?php

declare(strict_types=1);

namespace App\Services\Cleanup;

use App\Models\ImageGenerationSummary;

final class ImageSummaryCleanup
{
    private const int BATCH_SIZE = 500;

    public function purgeProject(string $projectId, int $batchSize = self::BATCH_SIZE): int
    {
        $deleted = 0;

        do {
            $ids = ImageGenerationSummary::query()
                ->where('project_id', $projectId)
                ->orderBy('id')
                ->limit($batchSize)
                ->pluck('id');

            if ($ids->isEmpty()) {
                break;
            }

            $deleted += ImageGenerationSummary::query()
                ->where('project_id', $projectId)
                ->whereIn('id', $ids->all())
                ->delete();
        } while ($ids->count() === $batchSize);

        return $deleted;
    }
}
