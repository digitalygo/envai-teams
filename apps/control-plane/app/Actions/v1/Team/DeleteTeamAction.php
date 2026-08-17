<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\DeleteTeamRequest;
use App\Models\Team;
use Illuminate\Http\Response;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteTeamAction
{
    use AsAction;

    public function handle(Team $team): void
    {
        // team_id is mandatory on chats, so a team that still has chats cannot
        // be deleted without orphaning them. Reject with a clear validation
        // error instead of nulling team_id or cascading.
        if ($team->chats()->exists()) {
            throw ValidationException::withMessages([
                'team_id' => ['Cannot delete a team that still has chats. Reassign or delete them first.'],
            ]);
        }

        $team->delete();
    }

    public function asController(DeleteTeamRequest $request, Team $team): Response
    {
        $this->handle($team);

        return response()->noContent();
    }
}
