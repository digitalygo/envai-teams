<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Project;
use App\Models\Team;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('Delete Agent endpoint', function (): void {
    it('soft deletes an agent of the authenticated project and removes its member pivot rows', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'role' => null,
        ]);

        $response = $this->withToken($token)->deleteJson("/api/v1/agents/{$agent->getKey()}");

        $response->assertNoContent();

        expect(AgentDefinition::query()->find($agent->getKey()))->toBeNull();
        expect(AgentDefinition::withTrashed()->find($agent->getKey()))->not->toBeNull();
        expect(DB::table('team_agents')->where('agent_definition_id', $agent->getKey())->count())->toBe(0);
    });

    it('scrubs user-authored content from the tombstone while retaining metadata', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Secret agent',
            'description' => 'description-marker',
            'system_prompt' => 'system-prompt-marker',
            'config' => ['api_token' => 'config-marker'],
            'permissions' => ['permission-marker'],
            'tools_enabled' => [['name' => 'tool-marker']],
            'external_tools_enabled' => [['name' => 'external-marker']],
        ]);

        $this->withToken($token)->deleteJson("/api/v1/agents/{$agent->getKey()}")->assertNoContent();

        $tombstone = AgentDefinition::withTrashed()->findOrFail($agent->getKey());

        expect((string) $tombstone->name)->toBe('deleted-'.$agent->getKey())
            ->and($tombstone->description)->toBeNull()
            ->and($tombstone->system_prompt)->toBe('')
            ->and($tombstone->model)->toBeNull()
            ->and($tombstone->mode)->toBe('subagent')
            ->and($tombstone->tools_enabled)->toBe([])
            ->and($tombstone->external_tools_enabled)->toBe([])
            ->and($tombstone->permissions)->toBe([])
            ->and($tombstone->config)->toBe([])
            ->and($tombstone->can_write_knowledge)->toBeFalse()
            ->and($tombstone->can_write_skills)->toBeFalse()
            ->and($tombstone->project_id)->toBe($project->getKey())
            ->and($tombstone->created_by_user_id)->toBe($agent->created_by_user_id)
            ->and(json_encode($tombstone->getAttributes(), JSON_THROW_ON_ERROR))
            ->not->toContain('description-marker')
            ->not->toContain('system-prompt-marker')
            ->not->toContain('config-marker')
            ->not->toContain('permission-marker')
            ->not->toContain('tool-marker')
            ->not->toContain('external-marker');
    });

    it('returns 409 while the agent is the orchestrator of at least one team', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);

        $response = $this->withToken($token)->deleteJson("/api/v1/agents/{$agent->getKey()}");

        $response
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict')
            ->assertJsonMissingPath('data');

        expect(AgentDefinition::query()->find($agent->getKey()))->not->toBeNull();
    });

    it('returns 404 for an agent of another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $otherProject->getKey()]);

        $response = $this->withToken($token)->deleteJson("/api/v1/agents/{$agent->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect(AgentDefinition::query()->find($agent->getKey()))->not->toBeNull();
    });

    it('returns 404 for a non-existent agent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->deleteJson('/api/v1/agents/agt_doesnotexist');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('rejects an agent route id with a wrong prefix', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->deleteJson('/api/v1/agents/cht_'.Str::ulid());

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->deleteJson("/api/v1/agents/{$agent->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
