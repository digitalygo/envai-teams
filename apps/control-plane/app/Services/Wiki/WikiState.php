<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiWorkspaceState;
use App\Models\Workspace;

final class WikiState
{
    public function lock(string $workspaceId): WikiWorkspaceState
    {
        Workspace::query()->whereKey($workspaceId)->lockForUpdate()->firstOrFail();
        WikiWorkspaceState::query()->firstOrCreate(['workspace_id' => $workspaceId]);

        return WikiWorkspaceState::query()->whereKey($workspaceId)->lockForUpdate()->firstOrFail();
    }

    public function changed(WikiWorkspaceState $state): void
    {
        $state->increment('catalog_revision');
    }
}
