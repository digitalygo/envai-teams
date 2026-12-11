<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Project;
use App\Models\Team;
use App\Models\User;
use Illuminate\Support\Facades\DB;

describe('AgentDefinition', function (): void {
    it('uses agt_ prefix for its key', function (): void {
        $agent = AgentDefinition::factory()->create();

        expect($agent->getKey())->toStartWith('agt_');
    });

    it('does not mass assign project_id, created_by_user_id or user_id', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();

        $agent = new AgentDefinition([
            'name' => 'Test agent',
            'system_prompt' => 'You are a test agent.',
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect($agent->project_id)->toBeNull();
        expect($agent->created_by_user_id)->toBeNull();
        expect($agent->getAttributes())->not->toHaveKey('user_id');
    });

    it('defaults mode and jsonb fields on new models', function (): void {
        $agent = new AgentDefinition([
            'name' => 'Test agent',
            'system_prompt' => 'You are a test agent.',
        ]);

        expect($agent->mode)->toBe('subagent');
        expect($agent->tools_enabled)->toBe([]);
        expect($agent->external_tools_enabled)->toBe([]);
        expect($agent->permissions)->toBe([]);
        expect($agent->config)->toBe([]);
        expect($agent->can_write_knowledge)->toBeFalse();
        expect($agent->can_write_skills)->toBeFalse();
    });

    it('casts jsonb fields to arrays', function (): void {
        $agent = AgentDefinition::factory()->create([
            'tools_enabled' => ['web_search'],
            'external_tools_enabled' => ['zapier'],
            'permissions' => ['depth' => 2],
            'config' => ['temperature' => 0.5],
        ]);

        $fresh = $agent->fresh();

        expect($fresh->tools_enabled)->toBe(['web_search']);
        expect($fresh->external_tools_enabled)->toBe(['zapier']);
        expect($fresh->permissions)->toBe(['depth' => 2]);
        expect($fresh->config)->toBe(['temperature' => 0.5]);
    });

    it('casts can_write flags to booleans', function (): void {
        $agent = AgentDefinition::factory()->create([
            'can_write_knowledge' => true,
            'can_write_skills' => true,
        ]);

        $fresh = $agent->fresh();

        expect($fresh->can_write_knowledge)->toBeTrue();
        expect($fresh->can_write_skills)->toBeTrue();
    });

    it('returns the project and the creator audit', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        expect($agent->project->getKey())->toBe($project->getKey());
        expect($agent->creator->getKey())->toBe($user->getKey());
        expect($agent->creator)->toBeInstanceOf(User::class);
    });

    it('keeps the agent when the creator is deleted', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        $user->delete();

        expect($agent->fresh())->not->toBeNull();
        expect($agent->fresh()->created_by_user_id)->toBeNull();
    });

    it('returns the teams it belongs to', function (): void {
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect($agent->teams)->toHaveCount(1);
        expect($agent->teams->first()->getKey())->toBe($team->getKey());
    });

    it('returns the teams it orchestrates', function (): void {
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);

        expect($agent->orchestratedTeams)->toHaveCount(1);
        expect($agent->orchestratedTeams->first()->getKey())->toBe($team->getKey());
    });

    it('soft deletes the agent', function (): void {
        $agent = AgentDefinition::factory()->create();

        $agent->delete();

        expect(AgentDefinition::query()->find($agent->getKey()))->toBeNull();
        expect(AgentDefinition::withTrashed()->find($agent->getKey()))->not->toBeNull();
    });
});
