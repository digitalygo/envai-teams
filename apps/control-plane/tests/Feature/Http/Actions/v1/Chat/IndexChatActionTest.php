<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;

describe('Index Chat endpoint', function (): void {
    it('lists only the chats of the requested workspace', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey()]);
        Chat::factory()->create(['workspace_id' => $otherWorkspace->getKey()]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $chat->getKey())
            ->assertJsonPath('data.0.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.0.user_id', $user->getKey());
    });

    it('isolates the chat namespace: returns both chats of the workspace with distinct ids and team_id values and excludes chats of other workspaces (completion history is not in scope)', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create(['user_id' => $user->getKey()]);

        $chatWithoutTeam = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'team_id' => null,
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $chatWithTeam = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $foreignChat = Chat::factory()->create([
            'workspace_id' => $otherWorkspace->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('data.0.id', $chatWithoutTeam->getKey())
            ->assertJsonPath('data.0.team_id', null)
            ->assertJsonPath('data.1.id', $chatWithTeam->getKey())
            ->assertJsonPath('data.1.team_id', $team->getKey())
            ->assertJsonPath('data.0.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.1.workspace_id', $workspace->getKey());

        expect(collect($response->json('data'))->pluck('id'))
            ->toHaveCount(2)
            ->not->toContain($foreignChat->getKey())
            ->toContain($chatWithoutTeam->getKey())
            ->toContain($chatWithTeam->getKey());
    });

    it('returns chats ordered deterministically by created_at and id', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $first = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $third = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'created_at' => '2026-01-03 00:00:00',
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.2.id', $third->getKey());
    });

    it('returns 403 when the workspace is owned by another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        $response = $this->actingAs($intruder)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces/wsp_doesnotexist/chats');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
