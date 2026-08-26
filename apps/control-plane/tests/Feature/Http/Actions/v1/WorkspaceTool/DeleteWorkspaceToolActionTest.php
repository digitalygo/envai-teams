<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Models\WorkspaceTool;

describe('Delete Workspace Tool endpoint', function (): void {
    it('deletes a tool owned by the authenticated user', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}");

        $response->assertNoContent();

        expect(WorkspaceTool::query()->find($tool->getKey()))->toBeNull();
        expect(WorkspaceTool::query()->where('workspace_id', $workspace->getKey())->count())->toBe(0);
    });

    it('returns 403 for a tool owned by another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($intruder)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}");

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');

        expect(WorkspaceTool::query()->find($tool->getKey()))->not->toBeNull();
    });

    it('returns 404 for a non-existent tool name', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/tools/does_not_exist");

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 404 for a tool in a sibling workspace via scoped binding', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$otherWorkspace->getKey()}/tools/{$tool->name}");

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');

        expect(WorkspaceTool::query()->find($tool->getKey()))->not->toBeNull();
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/tools/{$tool->name}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
