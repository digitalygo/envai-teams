<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;

describe('Store Workspace endpoint', function (): void {
    it('creates a workspace owned by the authenticated user', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/workspaces', [
            'name' => 'Product analytics',
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'Product analytics')
            ->assertJsonPath('data.user_id', $user->getKey())
            ->assertJsonPath('data.metadata', [])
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

        expect($response->json('data.id'))->toStartWith('wsp_');
        expect(Workspace::query()->where('user_id', $user->getKey())->count())->toBe(1);
    });

    it('stores metadata when provided', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/workspaces', [
            'name' => 'Product analytics',
            'metadata' => ['region' => 'eu'],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.metadata', ['region' => 'eu']);
    });

    it('rejects a missing name', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/workspaces', []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.']);
    });

    it('rejects a name longer than 255 characters', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/workspaces', [
            'name' => str_repeat('a', 256),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field must not be greater than 255 characters.']);
    });

    it('rejects metadata that is not an array', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/workspaces', [
            'name' => 'Product analytics',
            'metadata' => 'not-an-array',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.metadata', ['The metadata field must be an array.']);
    });

    it('rejects team_id and user_id in the payload', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/workspaces', [
            'name' => 'Product analytics',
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

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->postJson('/api/v1/workspaces', [
            'name' => 'Product analytics',
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
