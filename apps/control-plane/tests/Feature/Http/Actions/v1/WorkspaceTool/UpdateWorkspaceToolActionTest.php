<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Models\WorkspaceTool;

describe('Update Workspace Tool endpoint', function (): void {
    it('updates description, parameters and timeout_seconds', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
            'description' => 'Old description.',
            'parameters' => ['type' => 'object', 'properties' => ['city' => ['type' => 'string']]],
            'timeout_seconds' => 120,
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}", [
            'description' => 'New description.',
            'parameters' => ['type' => 'object', 'properties' => ['lat' => ['type' => 'number']]],
            'timeout_seconds' => 30,
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $tool->getKey())
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.kind', 'client')
            ->assertJsonPath('data.description', 'New description.')
            ->assertJsonPath('data.parameters.properties.lat.type', 'number')
            ->assertJsonPath('data.timeout_seconds', 30);

        $fresh = $tool->fresh();
        expect($fresh->description)->toBe('New description.')
            ->and($fresh->parameters['properties']['lat']['type'])->toBe('number')
            ->and($fresh->timeout_seconds)->toBe(30);
    });

    it('applies a partial update without touching the other fields', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
            'description' => 'Keep me.',
            'timeout_seconds' => 120,
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}", [
            'timeout_seconds' => 300,
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.timeout_seconds', 300)
            ->assertJsonPath('data.description', 'Keep me.')
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.kind', 'client');

        $fresh = $tool->fresh();
        expect($fresh->timeout_seconds)->toBe(300)
            ->and($fresh->description)->toBe('Keep me.')
            ->and($fresh->name)->toBe('get_weather')
            ->and($fresh->kind)->toBe('client');
    });

    it('clears the description when a null description is sent', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
            'description' => 'Remove me.',
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}", [
            'description' => null,
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.description', null);

        expect($tool->fresh()->description)->toBeNull();
    });

    it('rejects changing the name', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}", [
            'name' => 'get_forecast',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is prohibited.'])
            ->assertJsonMissingPath('data');

        expect($tool->fresh()->name)->toBe('get_weather');
    });

    it('rejects changing the kind', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}", [
            'kind' => 'server',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.kind', ['The kind field is prohibited.'])
            ->assertJsonMissingPath('data');

        expect($tool->fresh()->kind)->toBe('client');
    });

    it('rejects parameters without the object type', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}", [
            'parameters' => ['type' => 'array'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.parameters', ['The parameters.type must be object.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a timeout outside the allowed range', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}", [
            'timeout_seconds' => 601,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.timeout_seconds', ['The timeout seconds field must not be greater than 600.'])
            ->assertJsonMissingPath('data');
    });

    it('returns 403 when the tool belongs to another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($intruder)->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}", [
            'timeout_seconds' => 30,
        ]);

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');

        expect($tool->fresh()->timeout_seconds)->toBe(120);
    });

    it('returns 404 for a non-existent tool name', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/does_not_exist", [
            'timeout_seconds' => 30,
        ]);

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 404 for a tool in a sibling workspace via scoped binding', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$otherWorkspace->getKey()}/tools/{$tool->name}", [
            'timeout_seconds' => 30,
        ]);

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

        $response = $this->putJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}", [
            'timeout_seconds' => 30,
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
