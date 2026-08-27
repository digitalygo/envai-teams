<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\UserTool;

describe('Index User Tool endpoint', function (): void {
    it('lists only the tools of the authenticated user', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        $tool = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);
        UserTool::factory()->create([
            'user_id' => $other->getKey(),
            'name' => 'get_stock_price',
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/tools');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $tool->getKey())
            ->assertJsonPath('data.0.name', 'get_weather')
            ->assertJsonPath('data.0.kind', 'client')
            ->assertJsonPath('data.0.timeout_seconds', 120)
            ->assertJsonMissingPath('data.0.workspace_id')
            ->assertJsonMissingPath('data.0.user_id');
    });

    it('excludes tools of other users and orders by created_at then id', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();

        $first = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_stock_price',
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $foreign = UserTool::factory()->create([
            'user_id' => $other->getKey(),
            'name' => 'get_forex',
            'created_at' => '2026-01-01 00:00:00',
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/tools');

        $response
            ->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey());

        expect(collect($response->json('data'))->pluck('id'))
            ->toHaveCount(2)
            ->not->toContain($foreign->getKey())
            ->toContain($first->getKey())
            ->toContain($second->getKey());
    });

    it('returns an empty list for a user without tools', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/tools');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->getJson('/api/v1/tools');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
