<?php

declare(strict_types=1);

namespace App\Actions\v1\Workspace;

use App\Http\Requests\v1\Workspace\GetWorkspaceRequest;
use App\Http\Resources\v1\Workspace\WorkspaceResource;
use App\Models\Workspace;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetWorkspaceAction
{
    use AsAction;

    public function handle(Workspace $workspace): Workspace
    {
        return $workspace;
    }

    public function asController(GetWorkspaceRequest $request, Workspace $workspace): WorkspaceResource
    {
        return new WorkspaceResource($this->handle($workspace));
    }
}
