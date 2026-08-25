<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceTool;

use App\Http\Requests\v1\WorkspaceTool\GetWorkspaceToolRequest;
use App\Http\Resources\v1\WorkspaceTool\WorkspaceToolResource;
use App\Models\Workspace;
use App\Models\WorkspaceTool;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetWorkspaceToolAction
{
    use AsAction;

    public function handle(WorkspaceTool $tool): WorkspaceTool
    {
        return $tool;
    }

    public function asController(GetWorkspaceToolRequest $request, Workspace $workspace, WorkspaceTool $tool): WorkspaceToolResource
    {
        return new WorkspaceToolResource($this->handle($tool));
    }
}
