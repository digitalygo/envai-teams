<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\UserTool;

describe('Delete User Tool endpoint', function (): void {
    it('deletes a tool owned by the authenticated user', function (): void {
        $user = User::factory()->create();
        $tool = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($user)->deleteJson('/api/v1/tools/'.$tool->name);

        $response->assertNoContent();

        expect(UserTool::query()->find($tool->getKey()))->toBeNull();
        expect(UserTool::query()->where('user_id', $user->getKey())->count())->toBe(0);
    });

    it('returns 404 for another user\'s identically-named tool without deleting it', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $tool = UserTool::factory()->create([
            'user_id' => $owner->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($intruder)->deleteJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect(UserTool::query()->find($tool->getKey()))->not->toBeNull();
    });

    it('returns 404 for a non-existent tool name', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->deleteJson('/api/v1/tools/does_not_exist');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $tool = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->deleteJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
