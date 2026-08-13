<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\UpdateTeamRequest;
use App\Http\Resources\v1\Team\TeamResource;
use App\Models\Team;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateTeamAction
{
    use AsAction;

    public function handle(Collection $data, Team $team): Team
    {
        return DB::transaction(function () use ($data, $team): Team {
            $team->forceFill($data->only(['name', 'description', 'orchestrator_id'])->all())->save();

            if ($data->has('members')) {
                DB::table('team_agents')->where('team_id', $team->getKey())->delete();

                $this->insertMembers($team, $team->user_id, $data->get('members', []));
            }

            return $team->load('members');
        });
    }

    public function asController(UpdateTeamRequest $request, Team $team): TeamResource
    {
        return new TeamResource($this->handle(collect($request->validated()), $team));
    }

    /**
     * @param  array<int, array<string, mixed>>  $members
     */
    private function insertMembers(Team $team, string $userId, array $members): void
    {
        $now = now();
        $rows = [];

        foreach (array_values($members) as $position => $member) {
            $rows[] = [
                'team_id' => $team->getKey(),
                'user_id' => $userId,
                'agent_definition_id' => $member['agent_definition_id'],
                'position' => $position,
                'role' => $member['role'] ?? null,
                'created_at' => $now,
                'updated_at' => $now,
            ];
        }

        if ($rows !== []) {
            DB::table('team_agents')->insert($rows);
        }
    }
}
