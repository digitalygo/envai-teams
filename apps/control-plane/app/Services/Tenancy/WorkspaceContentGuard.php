<?php

declare(strict_types=1);

namespace App\Services\Tenancy;

use App\Models\Project;
use App\Models\Workspace;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Support\Facades\DB;

final class WorkspaceContentGuard
{
    public function __construct(private readonly TenantLocks $locks) {}

    public function run(string $workspaceId, callable $work): mixed
    {
        return DB::transaction(function () use ($workspaceId, $work): mixed {
            $projectId = Workspace::query()->whereKey($workspaceId)->value('project_id');

            if (! is_string($projectId) || $projectId === ''
                || ! $this->locks->lockLiveProjectForContent($projectId)
                || ! $this->locks->lockLiveWorkspaceForContent($projectId, $workspaceId)) {
                throw new ModelNotFoundException;
            }

            $this->locks->lockWorkspaceContentShared($workspaceId);

            $live = Project::query()
                ->whereKey($projectId)
                ->whereNull('deleted_at')
                ->whereHas('company', static fn ($company) => $company->whereNull('deleted_at'))
                ->exists()
                && Workspace::query()->whereKey($workspaceId)->where('project_id', $projectId)->exists();

            if (! $live) {
                throw new ModelNotFoundException;
            }

            return $work();
        });
    }
}
