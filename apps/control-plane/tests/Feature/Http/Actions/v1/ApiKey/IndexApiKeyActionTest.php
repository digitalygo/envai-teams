<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Services\Auth\ApiKeyService;

describe('Index ApiKey endpoint', function (): void {
    it('lists only the caller keys without the token field', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        app(ApiKeyService::class)->create($user, 'first');
        app(ApiKeyService::class)->create($user, 'second');
        app(ApiKeyService::class)->create($other, 'foreign');

        $response = $this->actingAs($user)->getJson('/api/v1/api-keys');

        $response
            ->assertOk()
            ->assertJsonCount(2, 'data');

        expect(collect($response->json('data'))->pluck('name'))->toContain('first')->toContain('second')->not->toContain('foreign');
        expect(collect($response->json('data'))->pluck('token')->filter())->toBeEmpty();
        expect($response->getContent())->not->toContain('token_hash');
        expect(collect($response->json('data'))->pluck('id')->every(fn (string $id): bool => str_starts_with($id, 'key_')))->toBeTrue();
    });

    it('is accessible with a bearer api key', function (): void {
        $user = User::factory()->create();
        [, $token] = app(ApiKeyService::class)->create($user, 'CI token');

        $response = $this->withToken($token)->getJson('/api/v1/api-keys');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.name', 'CI token');
    });

    it('works on the workspaces surface with a bearer api key', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Product analytics',
        ]);
        [, $token] = app(ApiKeyService::class)->create($user, 'CI token');

        $response = $this->withToken($token)->getJson('/api/v1/workspaces');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $workspace->id)
            ->assertJsonPath('data.0.name', 'Product analytics');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $this->getJson('/api/v1/api-keys')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
