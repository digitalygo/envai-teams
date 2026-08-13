<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\GetTeamRequest;
use App\Http\Resources\v1\Team\TeamResource;
use App\Models\Team;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetTeamAction
{
    use AsAction;

    public function handle(Team $team): Team
    {
        return $team->load('members');
    }

    public function asController(GetTeamRequest $request, Team $team): TeamResource
    {
        return new TeamResource($this->handle($team));
    }
}
