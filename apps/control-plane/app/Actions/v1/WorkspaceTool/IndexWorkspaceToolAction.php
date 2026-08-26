<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceTool;

use App\Http\Requests\v1\WorkspaceTool\IndexWorkspaceToolRequest;
use App\Http\Resources\v1\WorkspaceTool\WorkspaceToolCollection;
use App\Models\Workspace;
use App\Models\WorkspaceTool;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexWorkspaceToolAction
{
    use AsAction;

    public function handle(Workspace $workspace): EloquentCollection
    {
        return WorkspaceTool::query()
            ->where('workspace_id', $workspace->getKey())
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexWorkspaceToolRequest $request, Workspace $workspace): WorkspaceToolCollection
    {
        return new WorkspaceToolCollection($this->handle($workspace));
    }
}
