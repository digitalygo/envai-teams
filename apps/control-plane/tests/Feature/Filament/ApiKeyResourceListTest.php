<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Project;
use App\Models\User;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Retired api key admin list', function (): void {
    it('retires the list surface and exposes no user key records', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $other = User::factory()->create();

        $mineProject = Project::factory()->create();
        $foreignProject = Project::factory()->create();
        $mine = ApiKey::factory()->count(2)->create(['project_id' => $mineProject->getKey()]);
        $foreign = ApiKey::factory()->create(['project_id' => $foreignProject->getKey(), 'name' => 'foreign-key']);

        $response = $this->actingAs($superAdmin)->get('/admin/api-keys');

        $response->assertNotFound();
        expect($response->getContent())->not->toContain('foreign-key')
            ->and(ApiKey::query()->count())->toBe(3)
            ->and($mine[0]->fresh())->not->toBeNull()
            ->and($foreign->fresh())->not->toBeNull();
    });

    it('does not list revoked and expired keys through a retired surface', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();

        $project = Project::factory()->create();
        $active = ApiKey::factory()->create(['project_id' => $project->getKey(), 'expires_at' => now()->addMonth()]);
        $expired = ApiKey::factory()->create(['project_id' => $project->getKey(), 'expires_at' => now()->subMonth()]);
        $revoked = ApiKey::factory()->revoked()->create(['project_id' => $project->getKey()]);

        $this->actingAs($superAdmin)->get('/admin/api-keys')->assertNotFound();

        expect($active->fresh())->not->toBeNull()
            ->and($expired->fresh())->not->toBeNull()
            ->and($revoked->fresh())->not->toBeNull();
    });

    it('never renders the token hash, kid, or plaintext token', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $tokenHash = str_repeat('c', 64);
        $kid = 'sig_01JTESTKID';

        ApiKey::factory()->create([
            'project_id' => Project::factory()->create()->getKey(),
            'token_hash' => $tokenHash,
            'kid' => $kid,
        ]);

        $response = $this->actingAs($superAdmin)->get('/admin/api-keys');

        $response->assertNotFound();
        expect($response->getContent())->not->toContain($tokenHash)
            ->and($response->getContent())->not->toContain($kid);
    });

    it('keeps the api keys api response fields unchanged', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        ApiKey::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->actingAs($user)
            ->withHeader('X-Envai-Project-Id', $project->getKey())
            ->getJson('/api/v1/api-keys');

        $response->assertOk();
        expect($response->json('data.0'))->toHaveKeys(['id', 'name', 'scopes', 'expires_at', 'revoked_at', 'created_at']);
        expect($response->json('data.0'))->not->toHaveKey('status');
    });
});
