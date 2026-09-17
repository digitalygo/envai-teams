<?php

declare(strict_types=1);

use App\Filament\Resources\ApiKeys\Pages\ManageApiKeys;
use App\Models\ApiKey;
use App\Models\User;
use Livewire\Livewire;

describe('Api key admin list', function (): void {
    it('lists only the authenticated user own keys', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();

        $mine = ApiKey::factory()->count(2)->create(['user_id' => $user->getKey()]);
        $foreign = ApiKey::factory()->create(['user_id' => $other->getKey(), 'name' => 'foreign-key']);

        $this->actingAs($user);

        Livewire::test(ManageApiKeys::class)
            ->assertCanSeeTableRecords($mine)
            ->assertCanNotSeeTableRecords([$foreign])
            ->assertDontSee('foreign-key');
    });

    it('lists revoked and expired keys', function (): void {
        $user = User::factory()->create();

        $active = ApiKey::factory()->create(['user_id' => $user->getKey(), 'expires_at' => now()->addMonth()]);
        $expired = ApiKey::factory()->create(['user_id' => $user->getKey(), 'expires_at' => now()->subMonth()]);
        $revoked = ApiKey::factory()->revoked()->create(['user_id' => $user->getKey()]);

        $this->actingAs($user);

        Livewire::test(ManageApiKeys::class)
            ->assertCanSeeTableRecords([$active, $expired, $revoked]);
    });

    it('never renders the token hash, kid or plaintext token', function (): void {
        $user = User::factory()->create();
        $tokenHash = str_repeat('c', 64);
        $kid = 'sig_01JTESTKID';

        ApiKey::factory()->create([
            'user_id' => $user->getKey(),
            'token_hash' => $tokenHash,
            'kid' => $kid,
        ]);

        $this->actingAs($user);

        $component = Livewire::test(ManageApiKeys::class);

        $component->assertOk();
        $component->assertDontSee($tokenHash, escape: false);
        $component->assertDontSee($kid, escape: false);
        expect($component->html())->not->toContain($tokenHash);
        expect($component->html())->not->toContain($kid);
    });

    it('keeps the api keys api response fields unchanged', function (): void {
        $user = User::factory()->create();
        ApiKey::factory()->create(['user_id' => $user->getKey()]);

        $response = $this->actingAs($user)->getJson('/api/v1/api-keys');

        $response->assertOk();
        expect($response->json('data.0'))->toHaveKeys(['id', 'name', 'scopes', 'expires_at', 'revoked_at', 'created_at']);
        expect($response->json('data.0'))->not->toHaveKey('status');
    });
});
