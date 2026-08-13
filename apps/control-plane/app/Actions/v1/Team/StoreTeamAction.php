<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\StoreTeamRequest;
use App\Http\Resources\v1\Team\TeamResource;
use App\Models\Team;
use App\Models\User;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreTeamAction
{
    use AsAction;

    public function handle(Collection $data, User $user): Team
    {
        return DB::transaction(function () use ($data, $user): Team {
            $team = new Team($data->only(['name', 'description'])->all());
            $team->forceFill($data->only(['orchestrator_id'])->all());
            $team->owner()->associate($user);
            $team->save();

            $this->insertMembers($team, $user->getKey(), $data->get('members', []));

            return $team->load('members');
        });
    }

    public function asController(StoreTeamRequest $request): JsonResponse
    {
        $team = $this->handle(collect($request->validated()), $request->user());

        return (new TeamResource($team))
            ->response()
            ->setStatusCode(201);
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
