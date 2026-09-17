<?php

declare(strict_types=1);

use App\Filament\Resources\ApiKeys\Pages\ManageApiKeys;
use App\Models\ApiKey;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use Filament\Actions\Exceptions\ActionNotResolvableException;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Redis;
use Livewire\Livewire;

describe('Api key admin revoke', function (): void {
    beforeEach(function (): void {
        Carbon::setTestNow('2026-09-17 12:00:00');
        Redis::connection(config('envai.api_keys.deny_list.connection'))->del((string) config('envai.api_keys.deny_list.key'));
    });

    afterEach(function (): void {
        Carbon::setTestNow();
        Redis::connection(config('envai.api_keys.deny_list.connection'))->del((string) config('envai.api_keys.deny_list.key'));
    });

    it('revokes an active key through the service and keeps the row', function (): void {
        $user = User::factory()->create();
        [$apiKey] = app(ApiKeyService::class)->create($user, 'CI token');
        $this->actingAs($user);

        Livewire::test(ManageApiKeys::class)
            ->callTableAction('revoke', $apiKey->getKey());

        expect($apiKey->fresh())->not->toBeNull();
        expect($apiKey->fresh()->revoked_at)->not->toBeNull();
        expect(Redis::connection(config('envai.api_keys.deny_list.connection'))->sismember((string) config('envai.api_keys.deny_list.key'), $apiKey->id))->toBeTrue();
    });

    it('only offers the revoke action for active keys', function (): void {
        $user = User::factory()->create();
        $active = ApiKey::factory()->create(['user_id' => $user->getKey(), 'expires_at' => now()->addMonth()]);
        $expired = ApiKey::factory()->create(['user_id' => $user->getKey(), 'expires_at' => now()->subMonth()]);
        $revoked = ApiKey::factory()->revoked()->create(['user_id' => $user->getKey()]);
        $this->actingAs($user);

        Livewire::test(ManageApiKeys::class)
            ->assertTableActionVisible('revoke', $active)
            ->assertTableActionHidden('revoke', $expired)
            ->assertTableActionHidden('revoke', $revoked);
    });

    it('exposes no generic edit or delete action', function (): void {
        $user = User::factory()->create();
        ApiKey::factory()->create(['user_id' => $user->getKey()]);
        $this->actingAs($user);

        Livewire::test(ManageApiKeys::class)
            ->assertTableActionDoesNotExist('edit')
            ->assertTableActionDoesNotExist('delete');
    });

    it('denies revoking another user key with no mutation', function (): void {
        $owner = User::factory()->create();
        $attacker = User::factory()->create();
        ApiKey::factory()->create(['user_id' => $attacker->getKey()]);
        [$apiKey] = app(ApiKeyService::class)->create($owner, 'CI token');
        $this->actingAs($attacker);

        expect(fn () => Livewire::test(ManageApiKeys::class)->callTableAction('revoke', $apiKey->getKey()))
            ->toThrow(ActionNotResolvableException::class, "Record [{$apiKey->getKey()}] no longer exists.");

        expect($apiKey->fresh()->revoked_at)->toBeNull();
    });
});
