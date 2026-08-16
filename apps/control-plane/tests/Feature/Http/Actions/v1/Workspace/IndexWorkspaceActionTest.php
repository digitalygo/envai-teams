<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;

describe('Index Workspace endpoint', function (): void {
    it('lists only the workspaces owned by the authenticated user', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $own = Workspace::factory()->create(['user_id' => $user->getKey()]);
        Workspace::factory()->create(['user_id' => $other->getKey()]);

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $own->getKey())
            ->assertJsonPath('data.0.user_id', $user->getKey());
    });

    it('never exposes another owner workspace metadata or name in the list', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $own = Workspace::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'My workspace',
        ]);
        $secret = 'sk-secret-do-not-leak';
        Workspace::factory()->create([
            'user_id' => $other->getKey(),
            'name' => 'Secret workspace',
            'metadata' => ['api_key' => $secret],
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $own->getKey())
            ->assertJsonMissingPath('data.1')
            ->assertDontSee($secret)
            ->assertDontSee('Secret workspace');
    });

    it('returns workspaces ordered deterministically by created_at and id', function (): void {
        $user = User::factory()->create();
        $first = Workspace::factory()->create([
            'user_id' => $user->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = Workspace::factory()->create([
            'user_id' => $user->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $third = Workspace::factory()->create([
            'user_id' => $user->getKey(),
            'created_at' => '2026-01-03 00:00:00',
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.2.id', $third->getKey());
    });

    it('returns an empty collection when the user owns no workspaces', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/workspaces');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->getJson('/api/v1/workspaces');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
