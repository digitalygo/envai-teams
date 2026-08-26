<?php

declare(strict_types=1);

namespace App\Actions\v1\WorkspaceTool;

use App\Http\Requests\v1\WorkspaceTool\StoreWorkspaceToolRequest;
use App\Http\Resources\v1\WorkspaceTool\WorkspaceToolResource;
use App\Models\User;
use App\Models\Workspace;
use App\Models\WorkspaceTool;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreWorkspaceToolAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace, User $user): WorkspaceTool
    {
        $tool = new WorkspaceTool($data->only([
            'name',
            'kind',
            'description',
            'parameters',
            'timeout_seconds',
        ])->all());
        $tool->owner()->associate($user);
        $workspace->tools()->save($tool);

        return $tool;
    }

    public function asController(StoreWorkspaceToolRequest $request, Workspace $workspace): JsonResponse
    {
        $tool = $this->handle(collect($request->validated()), $workspace, $request->user());

        return (new WorkspaceToolResource($tool))
            ->response()
            ->setStatusCode(201);
    }
}
