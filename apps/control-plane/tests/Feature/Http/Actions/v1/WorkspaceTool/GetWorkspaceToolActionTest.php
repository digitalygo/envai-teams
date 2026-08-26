<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Models\WorkspaceTool;

describe('Get Workspace Tool endpoint', function (): void {
    it('returns a tool addressed by name inside an owned workspace', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
            'description' => 'Fetch the weather for a city.',
            'timeout_seconds' => 45,
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $tool->getKey())
            ->assertJsonPath('data.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.user_id', $user->getKey())
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.kind', 'client')
            ->assertJsonPath('data.description', 'Fetch the weather for a city.')
            ->assertJsonPath('data.parameters.type', 'object')
            ->assertJsonPath('data.timeout_seconds', 45)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'workspace_id',
                    'user_id',
                    'name',
                    'kind',
                    'description',
                    'parameters',
                    'timeout_seconds',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('denies access to a tool through a sibling workspace of the same owner via scoped binding', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$otherWorkspace->getKey()}/tools/{$tool->name}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}")
            ->assertOk()
            ->assertJsonPath('data.id', $tool->getKey())
            ->assertJsonPath('data.workspace_id', $workspace->getKey());
    });

    it('resolves distinct tools by name inside the same workspace namespace', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $first = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);
        $second = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_stock_price',
        ]);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$first->name}")
            ->assertOk()
            ->assertJsonPath('data.id', $first->getKey());

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$second->name}")
            ->assertOk()
            ->assertJsonPath('data.id', $second->getKey());
    });

    it('returns 403 when the tool belongs to another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($intruder)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}");

        $response
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('returns 404 for a non-existent tool name', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools/does_not_exist");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces/wsp_doesnotexist/tools/get_weather');

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
