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
            ->assertJsonPath('data.0.user_id', $user->getKey())
            ->assertJsonPath('data.0.title', null);
    });

    it('returns null and string titles for the listed chats', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $titled = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $titled->title = 'Sprint planning';
        $titled->save();

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats");

        $response
            ->assertOk()
            ->assertJsonPath('data.0.title', null)
            ->assertJsonPath('data.1.title', 'Sprint planning')
            ->assertJsonStructure(['data' => [['title']]]);
    });

    it('isolates the chat namespace: returns both chats of the workspace with distinct ids and team_id values and excludes chats of other workspaces (completion history is not in scope)', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $firstTeam = Team::factory()->create(['user_id' => $user->getKey()]);
        $secondTeam = Team::factory()->create(['user_id' => $user->getKey()]);

        $firstChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'team_id' => $firstTeam->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $secondChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'team_id' => $secondTeam->getKey(),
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
            ->assertJsonPath('data.0.id', $firstChat->getKey())
            ->assertJsonPath('data.0.team_id', $firstTeam->getKey())
            ->assertJsonPath('data.1.id', $secondChat->getKey())
            ->assertJsonPath('data.1.team_id', $secondTeam->getKey())
            ->assertJsonPath('data.0.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.1.workspace_id', $workspace->getKey());

        expect(collect($response->json('data'))->pluck('id'))
            ->toHaveCount(2)
            ->not->toContain($foreignChat->getKey())
            ->toContain($firstChat->getKey())
            ->toContain($secondChat->getKey());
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
