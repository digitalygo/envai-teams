<?php

declare(strict_types=1);

namespace App\Actions\v1\Workspace;

use App\Http\Requests\v1\Workspace\IndexWorkspaceRequest;
use App\Http\Resources\v1\Workspace\WorkspaceCollection;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexWorkspaceAction
{
    use AsAction;

    public function handle(ProjectContext $context): EloquentCollection
    {
        return Workspace::query()
            ->where('project_id', $context->projectId())
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexWorkspaceRequest $request, ProjectContext $context): WorkspaceCollection
    {
        return new WorkspaceCollection($this->handle($context));
    }
}
