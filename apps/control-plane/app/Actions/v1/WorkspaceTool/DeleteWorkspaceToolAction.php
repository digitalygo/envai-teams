<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceTool;

use App\Http\Requests\v1\WorkspaceTool\DeleteWorkspaceToolRequest;
use App\Models\Workspace;
use App\Models\WorkspaceTool;
use Illuminate\Http\Response;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteWorkspaceToolAction
{
    use AsAction;

    public function handle(WorkspaceTool $tool): void
    {
        $tool->delete();
    }

    public function asController(DeleteWorkspaceToolRequest $request, Workspace $workspace, WorkspaceTool $tool): Response
    {
        $this->handle($tool);

        return response()->noContent();
    }
}
