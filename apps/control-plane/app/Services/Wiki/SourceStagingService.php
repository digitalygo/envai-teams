<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiCategoryEntry;
use App\Models\WikiSource;
use Illuminate\Support\Facades\DB;

final class SourceStagingService
{
    public function __construct(private WikiState $state, private CatalogService $catalog) {}

    public function withdraw(string $workspaceId, string $fileId): WikiSource
    {
        return DB::transaction(function () use ($workspaceId, $fileId): WikiSource {
            $state = $this->state->lock($workspaceId);
            $source = WikiSource::query()->where('workspace_id', $workspaceId)->whereKey($fileId)->lockForUpdate()->firstOrFail();
            if (in_array($source->lifecycle, ['outbox', 'deleting', 'deleted'], true)) {
                return $source;
            }
            $source->update(['lifecycle' => 'outbox', 'indexing_status' => 'withdrawn', 'withdrawn_at' => now(), 'source_revision' => $source->source_revision + 1]);
            WikiCategoryEntry::query()->where('workspace_id', $workspaceId)->where('type', 'raw')->where('target_id', $fileId)->delete();
            $this->catalog->removeEmptyCategories($workspaceId);
            $this->state->changed($state);

            return $source;
        });
    }
}
