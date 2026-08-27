<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\UserTool;

describe('Get User Tool endpoint', function (): void {
    it('returns a tool addressed by name for the authenticated user', function (): void {
        $user = User::factory()->create();
        $tool = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
            'description' => 'Fetch the weather for a city.',
            'timeout_seconds' => 45,
        ]);

        $response = $this->actingAs($user)->getJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $tool->getKey())
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.kind', 'client')
            ->assertJsonPath('data.description', 'Fetch the weather for a city.')
            ->assertJsonPath('data.parameters.type', 'object')
            ->assertJsonPath('data.timeout_seconds', 45)
            ->assertJsonMissingPath('data.workspace_id')
            ->assertJsonMissingPath('data.user_id')
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'name',
                    'kind',
                    'description',
                    'parameters',
                    'timeout_seconds',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('returns 404 for another user\'s identically-named tool without leaking it', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $tool = UserTool::factory()->create([
            'user_id' => $owner->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->actingAs($intruder)->getJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');

        expect(UserTool::query()->find($tool->getKey()))->not->toBeNull();
    });

    it('resolves distinct tools by name within the user scope', function (): void {
        $user = User::factory()->create();
        $first = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);
        $second = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_stock_price',
        ]);

        $this->actingAs($user)->getJson('/api/v1/tools/'.$first->name)
            ->assertOk()
            ->assertJsonPath('data.id', $first->getKey());

        $this->actingAs($user)->getJson('/api/v1/tools/'.$second->name)
            ->assertOk()
            ->assertJsonPath('data.id', $second->getKey());
    });

    it('returns 404 for a non-existent tool name', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->getJson('/api/v1/tools/does_not_exist');

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        $tool = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->getJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
