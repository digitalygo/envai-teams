<?php

declare(strict_types=1);

namespace App\Actions\v1\Team;

use App\Http\Requests\v1\Team\UpdateTeamRequest;
use App\Http\Resources\v1\Team\TeamResource;
use App\Models\AgentDefinition;
use App\Models\Team;
use App\Rules\ClientTurnContextProfile;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateTeamAction
{
    use AsAction;

    public function handle(Collection $data, Team $team): Team
    {
        return DB::transaction(function () use ($data, $team): Team {
            $live = Team::query()
                ->whereKey($team->getKey())
                ->whereNull('deleted_at')
                ->lockForUpdate()
                ->firstOrFail();

            $orchestratorId = (string) $data->get('orchestrator_id', $live->orchestrator_id);
            $members = $data->has('members') ? $data->get('members', []) : [];
            $memberIds = $data->has('members')
                ? collect($members)->pluck('agent_definition_id')->all()
                : DB::table('team_agents')->where('team_id', $live->getKey())->orderBy('position')->pluck('agent_definition_id')->all();

            $this->lockLiveAgents((string) $live->project_id, $orchestratorId, $memberIds);

            $live->forceFill($data->only(['name', 'description', 'orchestrator_id'])->all())->save();

            if ($data->has('members')) {
                DB::table('team_agents')->where('team_id', $live->getKey())->delete();

                $this->insertMembers($live, $members);
            }

            return $live->load('members');
        });
    }

    public function asController(UpdateTeamRequest $request, Team $team): TeamResource
    {
        return new TeamResource($this->handle(collect($request->validated()), $team));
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
