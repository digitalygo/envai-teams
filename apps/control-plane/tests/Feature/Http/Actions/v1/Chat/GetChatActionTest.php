<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Str;

describe('Get Chat endpoint', function (): void {
    it('returns a chat inside an owned workspace', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $chat->getKey())
            ->assertJsonPath('data.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.user_id', $user->getKey())
            ->assertJsonPath('data.team_id', $team->getKey())
            ->assertJsonPath('data.title', null)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'workspace_id',
                    'user_id',
                    'team_id',
                    'title',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('returns the persisted title string for a titled chat', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $chat->title = 'Roadmap recap';
        $chat->save();

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.title', 'Roadmap recap');
    });

    it('denies access to a chat through a sibling workspace of the same owner via scoped binding (chat namespace isolation, not completion history)', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$otherWorkspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}")
            ->assertOk()
            ->assertJsonPath('data.id', $chat->getKey())
            ->assertJsonPath('data.workspace_id', $workspace->getKey());
    });

    it('returns 403 when the chat belongs to another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey()]);

        $response = $this->actingAs($intruder)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('returns the correct chat detail per chat id inside the same workspace namespace (no completion history in scope)', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $firstTeam = Team::factory()->create(['user_id' => $user->getKey()]);
        $secondTeam = Team::factory()->create(['user_id' => $user->getKey()]);
        $firstChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'team_id' => $firstTeam->getKey(),
        ]);
        $secondChat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'team_id' => $secondTeam->getKey(),
        ]);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$firstChat->getKey()}")
            ->assertOk()
            ->assertJsonPath('data.id', $firstChat->getKey())
            ->assertJsonPath('data.team_id', $firstTeam->getKey());

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$secondChat->getKey()}")
            ->assertOk()
            ->assertJsonPath('data.id', $secondChat->getKey())
            ->assertJsonPath('data.team_id', $secondTeam->getKey());
    });

    it('returns 404 for a non-existent chat', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/cht_doesnotexist");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects a chat route id with a foreign wsp_ prefix', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/wsp_".Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey()]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}/chats/{$chat->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
