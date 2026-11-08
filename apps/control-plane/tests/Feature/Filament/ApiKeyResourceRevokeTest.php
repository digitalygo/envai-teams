<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Project;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Redis;

function retiredDenyListKey(): string
{
    return (string) config('envai.api_keys.deny_list.key');
}

describe('Retired api key admin revoke', function (): void {
    beforeEach(function (): void {
        Carbon::setTestNow('2026-09-17 12:00:00');
        Redis::connection(config('envai.api_keys.deny_list.connection'))->del(retiredDenyListKey());
    });

    afterEach(function (): void {
        Carbon::setTestNow();
        Redis::connection(config('envai.api_keys.deny_list.connection'))->del(retiredDenyListKey());
    });

    it('does not revoke an active key through the retired page', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $project = Project::factory()->create();
        [$apiKey] = app(ApiKeyService::class)->createForProject($project, $superAdmin, 'CI token');

        $this->actingAs($superAdmin)->get('/admin/api-keys')->assertNotFound();
        $this->actingAs($superAdmin)->delete('/admin/api-keys/'.$apiKey->getKey())->assertNotFound();

        expect($apiKey->fresh())->not->toBeNull()
            ->and($apiKey->fresh()->revoked_at)->toBeNull()
            ->and(Redis::connection(config('envai.api_keys.deny_list.connection'))->sismember(retiredDenyListKey(), $apiKey->id))->toBeFalse();
    });

    it('does not offer a revoke action because the resource is retired', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $apiKey = ApiKey::factory()->create(['project_id' => Project::factory()->create()->getKey(), 'expires_at' => now()->addMonth()]);

        expect(class_exists('App\\Filament\\Resources\\ApiKeys\\ApiKeyResource'))->toBeFalse()
            ->and(class_exists('App\\Filament\\Resources\\ApiKeys\\Pages\\ManageApiKeys'))->toBeFalse()
            ->and($apiKey->fresh()->revoked_at)->toBeNull();
    });

    it('exposes no generic edit or delete action through the retired surface', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $apiKey = ApiKey::factory()->create(['project_id' => Project::factory()->create()->getKey()]);

        $this->actingAs($superAdmin)->put('/admin/api-keys/'.$apiKey->getKey(), ['name' => 'changed'])->assertNotFound();
        $this->actingAs($superAdmin)->delete('/admin/api-keys/'.$apiKey->getKey())->assertNotFound();

        expect($apiKey->fresh()->name)->not->toBe('changed')
            ->and($apiKey->fresh())->not->toBeNull();
    });

    it('denies revoking another user key with no mutation', function (): void {
        $owner = User::factory()->create();
        $attacker = User::factory()->superAdmin()->create();
        $attackerProject = Project::factory()->create();
        $ownerProject = Project::factory()->create();
        $attackerKey = ApiKey::factory()->create(['project_id' => $attackerProject->getKey()]);
        [$apiKey] = app(ApiKeyService::class)->createForProject($ownerProject, $owner, 'CI token');

        $this->actingAs($attacker)->delete('/admin/api-keys/'.$apiKey->getKey())->assertNotFound();

        expect($apiKey->fresh()->revoked_at)->toBeNull()
            ->and($attackerKey->fresh()->revoked_at)->toBeNull()
            ->and(Redis::connection(config('envai.api_keys.deny_list.connection'))->smembers(retiredDenyListKey()))->toBe([]);
    });
});
