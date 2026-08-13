<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\User;

describe('Index Agent endpoint', function (): void {
    it('lists only the agents owned by the authenticated user', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $own = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'My agent',
            'system_prompt' => 'You are mine.',
        ]);
        AgentDefinition::factory()->create([
            'user_id' => $other->getKey(),
            'name' => 'Secret agent',
            'system_prompt' => 'You are secret.',
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/agents');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $own->getKey())
            ->assertJsonPath('data.0.user_id', $user->getKey())
            ->assertDontSee('Secret agent');
    });

    it('returns agents ordered deterministically by created_at and id', function (): void {
        $user = User::factory()->create();
        $first = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $third = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'created_at' => '2026-01-03 00:00:00',
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/agents');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.2.id', $third->getKey());
    });

    it('returns an empty collection when the user owns no agents', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/agents');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->getJson('/api/v1/agents');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
