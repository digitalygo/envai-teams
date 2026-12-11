<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\Project;
use App\Models\Team;
use App\Models\TeamAgent;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;

describe('Team', function (): void {
    it('uses team_ prefix for its 31 character key', function (): void {
        $team = Team::factory()->create();

        expect($team->getKey())->toStartWith('team_');
        expect($team->getKey())->toHaveLength(31);
    });

    it('does not mass assign project_id, created_by_user_id, user_id or orchestrator_id', function (): void {
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        $team = new Team([
            'name' => 'Test team',
            'project_id' => $project->getKey(),
            'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'orchestrator_id' => $agent->getKey(),
        ]);

        expect($team->project_id)->toBeNull();
        expect($team->created_by_user_id)->toBeNull();
        expect($team->getAttributes())->not->toHaveKey('user_id');
        expect($team->orchestrator_id)->toBeNull();
    });

    it('does not mass assign project_id, team_id or agent_definition_id on the pivot', function (): void {
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        $member = new TeamAgent([
            'project_id' => $project->getKey(),
            'team_id' => 'team_missing',
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
        ]);

        expect($member->team_id)->toBeNull();
        expect($member->agent_definition_id)->toBeNull();
        expect($member->position)->toBe(1);
    });

    it('returns the project and the creator audit', function (): void {
        $project = Project::factory()->create();
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
        ]);

        expect($team->project->getKey())->toBe($project->getKey());
        expect($team->creator)->toBeNull();
    });

    it('returns the orchestrator agent definition of the same project', function (): void {
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);

        expect($team->orchestrator->getKey())->toBe($agent->getKey());
        expect($team->orchestrator)->toBeInstanceOf(AgentDefinition::class);
    });

    it('returns members with pivot position and role', function (): void {
        $project = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $researcher = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $writer = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $researcher->getKey(),
            'position' => 1,
            'role' => 'researcher',
            'created_at' => now(),
            'updated_at' => now(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $writer->getKey(),
            'position' => 2,
            'role' => null,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect($team->members)->toHaveCount(2);
        expect($team->members->first()->pivot)->toBeInstanceOf(TeamAgent::class);
        expect($team->members->first()->pivot->position)->toBeInt();

        $byPosition = $team->members->keyBy(fn (AgentDefinition $member): int => $member->pivot->position);
        expect($byPosition->get(1)->getKey())->toBe($researcher->getKey());
        expect($byPosition->get(1)->pivot->role)->toBe('researcher');
        expect($byPosition->get(2)->getKey())->toBe($writer->getKey());
        expect($byPosition->get(2)->pivot->role)->toBeNull();
    });

    it('returns its chats', function (): void {
        $project = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);

        expect($team->chats)->toHaveCount(1);
        expect($team->chats->first())->toBeInstanceOf(Chat::class);
    });

    it('soft deletes the team', function (): void {
        $team = Team::factory()->create();

        $team->delete();

        expect(Team::query()->find($team->getKey()))->toBeNull();
        expect(Team::withTrashed()->find($team->getKey()))->not->toBeNull();
    });
});
