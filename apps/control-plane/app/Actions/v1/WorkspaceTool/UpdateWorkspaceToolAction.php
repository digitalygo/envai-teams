<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceTool;

use App\Http\Requests\v1\WorkspaceTool\UpdateWorkspaceToolRequest;
use App\Http\Resources\v1\WorkspaceTool\WorkspaceToolResource;
use App\Models\Workspace;
use App\Models\WorkspaceTool;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateWorkspaceToolAction
{
    use AsAction;

    public function handle(Collection $data, WorkspaceTool $tool): WorkspaceTool
    {
        $tool->update($data->only([
            'description',
            'parameters',
            'timeout_seconds',
        ])->all());

        return $tool;
    }

    public function asController(UpdateWorkspaceToolRequest $request, Workspace $workspace, WorkspaceTool $tool): WorkspaceToolResource
    {
        return new WorkspaceToolResource($this->handle(collect($request->validated()), $tool));
    }
}
