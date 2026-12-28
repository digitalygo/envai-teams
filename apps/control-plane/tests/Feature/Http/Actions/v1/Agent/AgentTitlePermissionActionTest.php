<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\Workspace;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Agent chat title permission contract', function (): void {
    it('round trips explicit booleans and preserves omitted and free form permission values', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $permissions = ['set_chat_title' => false, 'read' => true, 'custom_gate' => 'legacy'];
        $response = $this->withToken($token)->postJson('/api/v1/agents', [
            'name' => 'Explicit title opt-out',
            'system_prompt' => 'Fixture orchestrator',
            'mode' => 'primary',
            'permissions' => $permissions,
        ])->assertCreated()
            ->assertJsonPath('data.permissions.set_chat_title', false)
            ->assertJsonPath('data.permissions.read', true)
            ->assertJsonPath('data.permissions.custom_gate', 'legacy');

        $id = $response->json('data.id');
        $url = '/api/v1/agents/'.$id;

        expect(AgentDefinition::query()->findOrFail($id)->permissions['set_chat_title'])->toBeFalse();

        $this->withToken($token)->getJson($url)
            ->assertOk()
            ->assertJsonPath('data.permissions.set_chat_title', false)
            ->assertJsonPath('data.permissions.custom_gate', 'legacy');

        $this->withToken($token)->putJson($url, ['name' => 'Updated title opt-out'])
            ->assertOk()
            ->assertJsonPath('data.permissions.set_chat_title', false)
            ->assertJsonPath('data.permissions.read', true)
            ->assertJsonPath('data.permissions.custom_gate', 'legacy');

        foreach ([true, false] as $allowed) {
            $permissions['set_chat_title'] = $allowed;
            $this->withToken($token)->putJson($url, ['permissions' => $permissions])
                ->assertOk()
                ->assertJsonPath('data.permissions.set_chat_title', $allowed)
                ->assertJsonPath('data.permissions.custom_gate', 'legacy');

            expect(AgentDefinition::query()->findOrFail($id)->permissions['set_chat_title'])->toBe($allowed);

            $this->withToken($token)->getJson($url)
                ->assertOk()
                ->assertJsonPath('data.permissions.set_chat_title', $allowed);
        }

        $this->withToken($token)->putJson($url, ['permissions' => ['set_chat_title' => 'legacy']])
            ->assertOk()
            ->assertJsonPath('data.permissions.set_chat_title', 'legacy');

        $this->withToken($token)->getJson($url)
            ->assertOk()
            ->assertJsonPath('data.permissions.set_chat_title', 'legacy');

        $this->withToken($token)->putJson($url, ['permissions' => []])
            ->assertOk()
            ->assertJsonPath('data.permissions', [])
            ->assertJsonMissingPath('data.permissions.set_chat_title');

        $this->withToken($token)->getJson($url)
            ->assertOk()
            ->assertJsonMissingPath('data.permissions.set_chat_title');

        $this->withToken($token)->postJson('/api/v1/agents', [
            'name' => 'Unchanged default agent',
            'system_prompt' => 'Fixture orchestrator',
            'mode' => 'primary',
        ])->assertCreated()
            ->assertJsonPath('data.permissions', [])
            ->assertJsonMissingPath('data.permissions.set_chat_title');
    });

    it('keeps the native title tool name reserved for client registration even when opted out', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $this->withToken($token)->postJson('/api/v1/agents', [
            'name' => 'Opt-out with client tool request',
            'system_prompt' => 'Fixture orchestrator',
            'mode' => 'primary',
            'permissions' => ['set_chat_title' => false],
            'external_tools_enabled' => [['name' => 'set_chat_title']],
        ])->assertCreated()
            ->assertJsonPath('data.permissions.set_chat_title', false);

        $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'set_chat_title',
            'kind' => 'client',
            'parameters' => ['type' => 'object'],
        ])->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name is a reserved tool name.']);

        expect(ProjectTool::query()->where('project_id', $project->getKey())->count())->toBe(0);
    });

    it('allows authorized manual chat title changes independently of the orchestrator permission', function (bool $human): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);
        $this->assignProject($project, $user);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
            'permissions' => ['set_chat_title' => false],
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'project_id' => $project->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $url = '/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey();

        $caller = $human ? $this->actingAs($user) : $this->withToken(projectToken($project));
        $caller->putJson($url, ['title' => 'Manually renamed'])
            ->assertOk()
            ->assertJsonPath('data.title', 'Manually renamed')
            ->assertJsonPath('data.team_id', $team->getKey());

        expect($chat->fresh()->title)->toBe('Manually renamed')
            ->and($agent->fresh()->permissions['set_chat_title'])->toBeFalse();
    })->with(['project key' => [false], 'human session' => [true]]);
});
