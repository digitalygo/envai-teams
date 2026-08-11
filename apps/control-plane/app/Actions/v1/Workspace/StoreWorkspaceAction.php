<?php

declare(strict_types=1);

namespace App\Actions\v1\Workspace;

use App\Http\Requests\v1\Workspace\StoreWorkspaceRequest;
use App\Http\Resources\v1\Workspace\WorkspaceResource;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreWorkspaceAction
{
    use AsAction;

    public function handle(Collection $data, User $user): Workspace
    {
        $workspace = new Workspace($data->only(['name', 'metadata'])->all());
        $workspace->owner()->associate($user);
        $workspace->save();

        return $workspace;
    }

    public function asController(StoreWorkspaceRequest $request): JsonResponse
    {
        $workspace = $this->handle(collect($request->validated()), $request->user());

        return (new WorkspaceResource($workspace))
            ->response()
            ->setStatusCode(201);
    }
}
