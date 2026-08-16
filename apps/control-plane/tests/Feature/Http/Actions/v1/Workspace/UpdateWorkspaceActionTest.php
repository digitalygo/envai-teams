<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;

describe('Update Workspace endpoint', function (): void {
    it('updates the workspace name', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Old name',
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}", [
            'name' => 'New name',
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $workspace->getKey())
            ->assertJsonPath('data.name', 'New name');

        expect($workspace->fresh()->name)->toBe('New name');
    });

    it('updates the workspace metadata', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create([
            'user_id' => $user->getKey(),
            'metadata' => ['region' => 'eu'],
        ]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}", [
            'metadata' => ['region' => 'us'],
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.metadata', ['region' => 'us']);

        expect($workspace->fresh()->metadata)->toBe(['region' => 'us']);
    });

    it('rejects a payload without name or metadata', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}", []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required when none of metadata are present.'])
            ->assertJsonPath('error.details.metadata', ['The metadata field is required when none of name are present.']);
    });

    it('rejects team_id and user_id in the payload', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}", [
            'name' => 'New name',
            'team_id' => 'team_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'user_id' => $other->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.team_id', ['The team id field is prohibited.'])
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.'])
            ->assertJsonMissingPath('data');
    });

    it('returns 403 for a workspace owned by another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        $response = $this->actingAs($intruder)->putJson("/api/v1/workspaces/{$workspace->getKey()}", [
            'name' => 'Hijacked',
        ]);

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->putJson('/api/v1/workspaces/wsp_doesnotexist', [
            'name' => 'New name',
        ]);

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->putJson("/api/v1/workspaces/{$workspace->getKey()}", [
            'name' => 'New name',
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
