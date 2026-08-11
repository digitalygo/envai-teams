<?php

declare(strict_types=1);

namespace App\Actions\v1\Workspace;

use App\Http\Requests\v1\Workspace\IndexWorkspaceRequest;
use App\Http\Resources\v1\Workspace\WorkspaceCollection;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexWorkspaceAction
{
    use AsAction;

    public function handle(User $user): EloquentCollection
    {
        return Workspace::query()
            ->where('user_id', $user->getKey())
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexWorkspaceRequest $request): WorkspaceCollection
    {
        return new WorkspaceCollection($this->handle($request->user()));
    }
}
