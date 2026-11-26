<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiWorkspaceState;
use App\Models\Workspace;
use App\Services\Tenancy\TenantMutationGuard;

final class WikiState
{
    public function lock(string $workspaceId): WikiWorkspaceState
    {
        $projectId = Workspace::query()->whereKey($workspaceId)->value('project_id');

        if (is_string($projectId) && $projectId !== '') {
            app(TenantMutationGuard::class)->lockProject($projectId);
        }

        Workspace::query()
            ->whereKey($workspaceId)
            ->whereHas('project', fn ($query) => $query->whereNull('deleted_at')->whereHas('company', fn ($company) => $company->whereNull('deleted_at')))
            ->lockForUpdate()
            ->firstOrFail();
        WikiWorkspaceState::query()->firstOrCreate(['workspace_id' => $workspaceId]);

        return WikiWorkspaceState::query()->whereKey($workspaceId)->lockForUpdate()->firstOrFail();
    }

    public function lockTerminal(string $workspaceId): WikiWorkspaceState
    {
        Workspace::withTrashed()->whereKey($workspaceId)->lockForUpdate()->firstOrFail();
        WikiWorkspaceState::query()->firstOrCreate(['workspace_id' => $workspaceId]);

        return WikiWorkspaceState::query()->whereKey($workspaceId)->lockForUpdate()->firstOrFail();
    }

    public function changed(WikiWorkspaceState $state): void
    {
        $state->increment('catalog_revision');
    }
}
