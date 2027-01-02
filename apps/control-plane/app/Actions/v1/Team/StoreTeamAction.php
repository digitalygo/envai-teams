<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\StoreTeamRequest;
use App\Http\Resources\v1\Team\TeamResource;
use App\Models\AgentDefinition;
use App\Models\Team;
use App\Rules\ClientTurnContextProfile;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;

final class StoreTeamAction
{
    use AsAction;

    public function handle(Collection $data, ProjectContext $context): Team
    {
        return DB::transaction(function () use ($data, $context): Team {
            $this->lockLiveAgents(
                $context->projectId(),
                (string) $data->get('orchestrator_id'),
                collect($data->get('members', []))->pluck('agent_definition_id')->all(),
            );

            $team = new Team($data->only(['name', 'description'])->all());
            $team->forceFill([
                ...$data->only(['orchestrator_id'])->all(),
                'project_id' => $context->projectId(),
                'created_by_user_id' => $context->actorUserId(),
            ]);
            $team->save();

            $this->insertMembers($team, $data->get('members', []));

            return $team->load('members');
        });
    }

    public function asController(StoreTeamRequest $request, ProjectContext $context): JsonResponse
    {
        $team = $this->handle(collect($request->validated()), $context);

        return (new TeamResource($team))
            ->response()
            ->setStatusCode(201);
    }

    private function lockLiveAgents(string $projectId, string $orchestratorId, array $memberIds): void
    {
        $ids = collect($memberIds)->push($orchestratorId)->unique()->values()->all();

        $agents = AgentDefinition::query()
            ->whereIn('id', $ids)
            ->where('project_id', $projectId)
            ->whereNull('deleted_at')
            ->orderBy('id')
            ->lockForUpdate()
            ->get()
            ->keyBy(fn (AgentDefinition $agent): string => (string) $agent->getKey());

        $orchestrator = $agents->get($orchestratorId);

        if (! $orchestrator instanceof AgentDefinition || $orchestrator->mode !== 'primary') {
            throw ValidationException::withMessages([
                'orchestrator_id' => ['The selected agent definition must be a primary agent of this project.'],
            ]);
        }

        if (ClientTurnContextProfile::present($orchestrator->config) && $memberIds !== []) {
            throw ValidationException::withMessages(['members' => 'A client turn context team must have no members.']);
        }

        foreach (array_values($memberIds) as $index => $memberId) {
            if (! $agents->has($memberId) || ClientTurnContextProfile::present($agents->get($memberId)->config)) {
                throw ValidationException::withMessages([
                    "members.{$index}.agent_definition_id" => ['The selected agent definition is invalid.'],
                ]);
            }
        }
    }

    /**
     * @param  array<int, array<string, mixed>>  $members
     */
    private function insertMembers(Team $team, array $members): void
    {
        $now = now();
        $rows = [];

        foreach (array_values($members) as $position => $member) {
            $rows[] = [
                'team_id' => $team->getKey(),
                'project_id' => $team->project_id,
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
