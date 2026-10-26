<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Project;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use Illuminate\Support\Facades\Redis;

function reconcileDenyListKey(): string
{
    return (string) config('envai.api_keys.deny_list.key');
}

beforeEach(function (): void {
    Redis::connection(config('envai.api_keys.deny_list.connection'))->del(reconcileDenyListKey());
});

afterEach(function (): void {
    Redis::connection(config('envai.api_keys.deny_list.connection'))->del(reconcileDenyListKey());
});

describe('SyncApiKeyDenyList command', function (): void {
    it('adds revoked jtis and removes stale entries', function (): void {
        $user = User::factory()->create();
        $project = Project::factory()->create();
        [$revokedOne] = app(ApiKeyService::class)->createForProject($project, $user, 'revoked one');
        [$revokedTwo] = app(ApiKeyService::class)->createForProject($project, $user, 'revoked two');
        [$active] = app(ApiKeyService::class)->createForProject($project, $user, 'active');
        app(ApiKeyService::class)->revoke($revokedOne);
        app(ApiKeyService::class)->revoke($revokedTwo);

        $connection = Redis::connection(config('envai.api_keys.deny_list.connection'));
        $connection->del(reconcileDenyListKey());
        $connection->sadd(reconcileDenyListKey(), 'key_stale01ARZ3NDEKTSV4RRFFQ69G5', $active->id);

        $this->artisan('api-keys:sync-deny-list')
            ->assertSuccessful();

        expect($connection->smembers(reconcileDenyListKey()))->toContain($revokedOne->id)->toContain($revokedTwo->id);
        expect($connection->smembers(reconcileDenyListKey()))->not->toContain($active->id);
        expect($connection->smembers(reconcileDenyListKey()))->not->toContain('key_stale01ARZ3NDEKTSV4RRFFQ69G5');
        expect($connection->scard(reconcileDenyListKey()))->toBe(2);
    });

    it('removes entries whose api key row was deleted', function (): void {
        $user = User::factory()->create();
        $project = Project::factory()->create();
        [$revoked] = app(ApiKeyService::class)->createForProject($project, $user, 'revoked');
        app(ApiKeyService::class)->revoke($revoked);

        $connection = Redis::connection(config('envai.api_keys.deny_list.connection'));
        $connection->del(reconcileDenyListKey());
        $connection->sadd(reconcileDenyListKey(), $revoked->id);
        $revoked->delete();

        $this->artisan('api-keys:sync-deny-list')->assertSuccessful();

        expect($connection->smembers(reconcileDenyListKey()))->not->toContain($revoked->id);
        expect($connection->scard(reconcileDenyListKey()))->toBe(0);
    });

    it('is a no-op when the set is already in sync', function (): void {
        $user = User::factory()->create();
        $project = Project::factory()->create();
        [$revoked] = app(ApiKeyService::class)->createForProject($project, $user, 'revoked');
        app(ApiKeyService::class)->revoke($revoked);

        $connection = Redis::connection(config('envai.api_keys.deny_list.connection'));
        $connection->del(reconcileDenyListKey());
        $connection->sadd(reconcileDenyListKey(), $revoked->id);

        $this->artisan('api-keys:sync-deny-list')->assertSuccessful();

        expect($connection->smembers(reconcileDenyListKey()))->toBe([$revoked->id]);
    });

    it('ignores non-revoked keys entirely', function (): void {
        $user = User::factory()->create();
        $active = ApiKey::factory()->create([
            'project_id' => Project::factory()->create()->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        $this->artisan('api-keys:sync-deny-list')->assertSuccessful();

        expect(Redis::connection(config('envai.api_keys.deny_list.connection'))->smembers(reconcileDenyListKey()))->not->toContain($active->id);
    });
});
