<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Str;

describe('Get Workspace endpoint', function (): void {
    it('returns a workspace owned by the authenticated user', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Product analytics',
            'metadata' => ['region' => 'eu'],
        ]);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $workspace->getKey())
            ->assertJsonPath('data.user_id', $user->getKey())
            ->assertJsonPath('data.name', 'Product analytics')
            ->assertJsonPath('data.metadata', ['region' => 'eu'])
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'user_id',
                    'name',
                    'metadata',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('returns 403 for a workspace owned by another user', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        $response = $this->actingAs($intruder)->getJson("/api/v1/workspaces/{$workspace->getKey()}");

        $response
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied')
            ->assertJsonMissingPath('data');
    });

    it('never exposes another owner workspace metadata and name on get', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $secret = 'sk-secret-do-not-leak';
        $workspace = Workspace::factory()->create([
            'user_id' => $owner->getKey(),
            'name' => 'Secret workspace',
            'metadata' => ['api_key' => $secret],
        ]);

        $response = $this->actingAs($intruder)->getJson("/api/v1/workspaces/{$workspace->getKey()}");

        $response
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied')
            ->assertJsonMissingPath('data')
            ->assertDontSee($secret)
            ->assertDontSee('Secret workspace');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces/wsp_doesnotexist');

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects a workspace route id with a foreign chat_ prefix', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces/cht_'.Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects a workspace route id with a wrong prefix', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces/usr_'.Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
