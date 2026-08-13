<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\IndexTeamRequest;
use App\Http\Resources\v1\Team\TeamCollection;
use App\Models\Team;
use App\Models\User;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexTeamAction
{
    use AsAction;

    public function handle(User $user): EloquentCollection
    {
        return Team::query()
            ->where('user_id', $user->getKey())
            ->with('members')
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexTeamRequest $request): TeamCollection
    {
        return new TeamCollection($this->handle($request->user()));
    }
}
