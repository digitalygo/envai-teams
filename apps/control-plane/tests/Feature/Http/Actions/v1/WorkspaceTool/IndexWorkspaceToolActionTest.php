<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Models\WorkspaceTool;

describe('Index Workspace Tool endpoint', function (): void {
    it('lists only the tools of the requested workspace', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);
        WorkspaceTool::factory()->create([
            'workspace_id' => $otherWorkspace->getKey(),
            'name' => 'get_stock_price',
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools");

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $tool->getKey())
            ->assertJsonPath('data.0.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.0.user_id', $user->getKey())
            ->assertJsonPath('data.0.name', 'get_weather')
            ->assertJsonPath('data.0.kind', 'client')
            ->assertJsonPath('data.0.timeout_seconds', 120);
    });

    it('excludes tools of other workspaces and orders by created_at then id', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $first = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_stock_price',
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $foreign = WorkspaceTool::factory()->create([
            'workspace_id' => $otherWorkspace->getKey(),
            'name' => 'get_forex',
            'created_at' => '2026-01-01 00:00:00',
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools");

        $response
            ->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.0.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.1.workspace_id', $workspace->getKey());

        expect(collect($response->json('data'))->pluck('id'))
            ->toHaveCount(2)
            ->not->toContain($foreign->getKey())
            ->toContain($first->getKey())
            ->toContain($second->getKey());
    });

    it('returns an empty list for a workspace without tools', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools");

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data');
    });

    it('returns 403 when the workspace is owned by another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        $response = $this->actingAs($intruder)->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools");

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces/wsp_doesnotexist/tools');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/tools");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
