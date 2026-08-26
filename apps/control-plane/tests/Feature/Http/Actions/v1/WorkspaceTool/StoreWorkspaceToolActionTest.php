<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Models\WorkspaceTool;

describe('Store Workspace Tool endpoint', function (): void {
    it('creates a client tool owned by the authenticated user', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'description' => 'Fetch the weather for a city.',
            'parameters' => [
                'type' => 'object',
                'properties' => ['city' => ['type' => 'string']],
            ],
            'timeout_seconds' => 60,
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.user_id', $user->getKey())
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.kind', 'client')
            ->assertJsonPath('data.description', 'Fetch the weather for a city.')
            ->assertJsonPath('data.parameters.type', 'object')
            ->assertJsonPath('data.timeout_seconds', 60)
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

        expect($response->json('data.id'))->toStartWith('twl_');
        expect(WorkspaceTool::query()->where('workspace_id', $workspace->getKey())->count())->toBe(1);
    });

    it('applies the default timeout of 120 seconds when absent', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'convert_currency',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.timeout_seconds', 120)
            ->assertJsonPath('data.kind', 'client')
            ->assertJsonPath('data.description', null);

        $tool = WorkspaceTool::query()->where('workspace_id', $workspace->getKey())->sole();
        expect($tool->timeout_seconds)->toBe(120);
    });

    it('accepts an explicit kind client', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_stock_price',
            'kind' => 'client',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.kind', 'client');
    });

    it('rejects a tool without a name', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a name that does not match the lowercase snake format', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'Get-Weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field format is invalid.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a name longer than 255 characters', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => str_repeat('n', 256),
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', [
                'The name field must not be greater than 255 characters.',
                'The name field format is invalid.',
            ])
            ->assertJsonMissingPath('data');
    });

    it('rejects a reserved tool name', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'delegate_task',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name is a reserved tool name.'])
            ->assertJsonMissingPath('data');

        expect(WorkspaceTool::query()->count())->toBe(0);
    });

    it('rejects a name already registered in the same workspace', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name has already been taken.'])
            ->assertJsonMissingPath('data');

        expect(WorkspaceTool::query()->where('workspace_id', $workspace->getKey())->count())->toBe(1);
    });

    it('allows the same name in a different workspace', function (): void {
        $user = User::factory()->create();
        $firstWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $secondWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        WorkspaceTool::factory()->create([
            'workspace_id' => $firstWorkspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$secondWorkspace->getKey()}/tools", [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.workspace_id', $secondWorkspace->getKey());
    });

    it('rejects a kind other than client', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'kind' => 'server',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.kind', ['The selected kind is invalid.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects parameters without the object type', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'parameters' => ['type' => 'string'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.parameters', ['The parameters.type must be object.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects parameters missing the type key', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'parameters' => ['properties' => []],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.parameters', ['The parameters.type must be object.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects tools without parameters', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.parameters', ['The parameters field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a timeout below 1 second', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
            'timeout_seconds' => 0,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.timeout_seconds', ['The timeout seconds field must be at least 1.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a timeout above 600 seconds', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
            'timeout_seconds' => 601,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.timeout_seconds', ['The timeout seconds field must not be greater than 600.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects workspace_id and user_id in the payload', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.workspace_id', ['The workspace id field is prohibited.'])
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.'])
            ->assertJsonMissingPath('data');
    });

    it('returns 403 when the workspace is owned by another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        $response = $this->actingAs($intruder)->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/workspaces/wsp_doesnotexist/tools', [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->postJson("/api/v1/workspaces/{$workspace->getKey()}/tools", [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
