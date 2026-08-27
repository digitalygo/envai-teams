<?php

declare(strict_types=1);

namespace App\Actions\v1\UserTool;

use App\Http\Requests\v1\UserTool\IndexUserToolRequest;
use App\Http\Resources\v1\UserTool\UserToolCollection;
use App\Models\User;
use App\Models\UserTool;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexUserToolAction
{
    use AsAction;

    public function handle(User $user): EloquentCollection
    {
        return UserTool::query()
            ->where('user_id', $user->getKey())
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexUserToolRequest $request): UserToolCollection
    {
        return new UserToolCollection($this->handle($request->user()));
    }
}
