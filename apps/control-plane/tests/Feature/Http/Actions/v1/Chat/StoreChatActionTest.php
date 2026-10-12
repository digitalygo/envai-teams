<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;

describe('Store Chat endpoint', function (): void {
    it('rejects a chat without a team', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('team_id', 'error.details')
            ->assertJsonMissingPath('data');

        expect(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(0);
    });

    it('preserves a canonical 31 character team_id on chat creation', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        expect(strlen($team->getKey()))->toBe(31);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => $team->getKey(),
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.team_id', $team->getKey());

        $chat = Chat::query()->where('workspace_id', $workspace->getKey())->sole();
        expect($chat->team_id)->toBe($team->getKey());
    });

    it('returns a null title on creation and ignores a client supplied title', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => $team->getKey(),
            'title' => 'Client supplied title',
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.title', null)
            ->assertJsonStructure(['data' => ['title']]);

        $chat = Chat::query()->where('workspace_id', $workspace->getKey())->sole();
        expect($chat->title)->toBeNull();
    });

    it('rejects a team_id longer than 31 characters', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => str_repeat('t', 32),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.team_id', ['The team id field must not be greater than 31 characters.']);
    });

    it('rejects a non-string team_id', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => 123,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.team_id', ['The team id field must be a string.']);
    });

    it('rejects a team_id owned by another user', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $foreignTeam = Team::factory()->create(['user_id' => $other->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => $foreignTeam->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('team_id', 'error.details')
            ->assertJsonMissingPath('data');
    });

    it('rejects a nonexistent team_id', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => 'team_doesnotexist',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('team_id', 'error.details')
            ->assertJsonMissingPath('data');
    });

    it('rejects workspace_id and user_id in the payload', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'workspace_id' => $workspace->getKey(),
            'user_id' => $other->getKey(),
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

        $response = $this->actingAs($intruder)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", []);

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/workspaces/wsp_doesnotexist/chats', []);

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", []);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
