<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\DeleteTeamRequest;
use App\Models\Chat;
use App\Models\Team;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;

final class DeleteTeamAction
{
    use AsAction;

    public function handle(Team $team): void
    {
        DB::transaction(function () use ($team): void {
            $live = Team::query()
                ->whereKey($team->getKey())
                ->whereNull('deleted_at')
                ->lockForUpdate()
                ->firstOrFail();

            $hasChats = Chat::query()
                ->where('team_id', $live->getKey())
                ->orderBy('id')
                ->lockForUpdate()
                ->first() !== null;

            if ($hasChats) {
                throw new ConflictHttpException('Cannot delete a team that still has chats. Reassign or delete them first.');
            }

            DB::table('team_agents')->where('team_id', $live->getKey())->delete();

            $live->forceFill([
                'name' => 'deleted-'.$live->getKey(),
                'description' => null,
            ])->save();

            $live->delete();
        });
    }

    public function asController(DeleteTeamRequest $request, Team $team): Response
    {
        $this->handle($team);

        return response()->noContent();
    }
}
