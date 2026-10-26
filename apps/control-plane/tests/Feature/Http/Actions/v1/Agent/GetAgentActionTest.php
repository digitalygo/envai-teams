<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Project;
use Illuminate\Support\Str;

describe('Get Agent endpoint', function (): void {
    it('returns an agent of the authenticated project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Support agent',
            'description' => 'Handles support tickets',
            'system_prompt' => 'You are a support agent.',
            'model' => null,
            'mode' => 'subagent',
            'tools_enabled' => [['name' => 'web_search']],
            'external_tools_enabled' => [['name' => 'crm']],
            'permissions' => ['chat:read'],
            'can_write_knowledge' => true,
            'can_write_skills' => false,
            'config' => ['temperature' => 0.2],
        ]);

        $response = $this->withToken($token)->getJson("/api/v1/agents/{$agent->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $agent->getKey())
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.name', 'Support agent')
            ->assertJsonPath('data.description', 'Handles support tickets')
            ->assertJsonPath('data.system_prompt', 'You are a support agent.')
            ->assertJsonPath('data.model', null)
            ->assertJsonPath('data.mode', 'subagent')
            ->assertJsonPath('data.tools_enabled', [['name' => 'web_search']])
            ->assertJsonPath('data.external_tools_enabled', [['name' => 'crm']])
            ->assertJsonPath('data.permissions', ['chat:read'])
            ->assertJsonPath('data.can_write_knowledge', true)
            ->assertJsonPath('data.can_write_skills', false)
            ->assertJsonPath('data.config', ['temperature' => 0.2])
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'project_id',
                    'created_by_user_id',
                    'name',
                    'description',
                    'system_prompt',
                    'model',
                    'mode',
                    'tools_enabled',
                    'external_tools_enabled',
                    'permissions',
                    'can_write_knowledge',
                    'can_write_skills',
                    'config',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('returns 404 for an agent of another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $agent = AgentDefinition::factory()->create([
            'project_id' => $otherProject->getKey(),
            'name' => 'Secret agent',
            'system_prompt' => 'You are secret.',
        ]);

        $response = $this->withToken($token)->getJson("/api/v1/agents/{$agent->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data')
            ->assertDontSee('Secret agent');
    });

    it('returns 404 for a non-existent agent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/agents/agt_doesnotexist');

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects an agent route id with a foreign prefix', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/agents/team_'.Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects an agent route id with a wrong prefix', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/agents/usr_'.Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->getJson("/api/v1/agents/{$agent->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
