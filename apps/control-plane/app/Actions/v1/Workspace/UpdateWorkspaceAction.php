<?php

declare(strict_types=1);

namespace App\Actions\v1\Workspace;

use App\Http\Requests\v1\Workspace\UpdateWorkspaceRequest;
use App\Http\Resources\v1\Workspace\WorkspaceResource;
use App\Models\Workspace;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateWorkspaceAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace): Workspace
    {
        $workspace->update($data->only(['name', 'metadata'])->all());

        return $workspace;
    }

    public function asController(UpdateWorkspaceRequest $request, Workspace $workspace): WorkspaceResource
    {
        return new WorkspaceResource($this->handle(collect($request->validated()), $workspace));
    }
}
