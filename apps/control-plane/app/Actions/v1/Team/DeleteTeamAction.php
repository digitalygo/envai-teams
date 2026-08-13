<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\DeleteTeamRequest;
use App\Models\Team;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteTeamAction
{
    use AsAction;

    public function handle(Team $team): void
    {
        DB::transaction(function () use ($team): void {
            $team->chats()->update(['team_id' => null]);
            $team->delete();
        });
    }

    public function asController(DeleteTeamRequest $request, Team $team): Response
    {
        $this->handle($team);

        return response()->noContent();
    }
}
