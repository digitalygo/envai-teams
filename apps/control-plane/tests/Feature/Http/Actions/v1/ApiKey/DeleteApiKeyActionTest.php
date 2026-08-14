<?php

declare(strict_types=1);

use App\Http\Requests\v1\ApiKey\DeleteApiKeyRequest;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use Illuminate\Support\Facades\Redis;
use Illuminate\Support\Facades\Route;

function deleteDenyListKey(): string
{
    return (string) config('envai.api_keys.deny_list.key');
}

beforeEach(function (): void {
    Redis::connection(config('envai.api_keys.deny_list.connection'))->del(deleteDenyListKey());
});

afterEach(function (): void {
    Redis::connection(config('envai.api_keys.deny_list.connection'))->del(deleteDenyListKey());
});

describe('Delete ApiKey endpoint', function (): void {
    it('revokes the key with 204 and keeps the row', function (): void {
        $user = User::factory()->create();
        [$apiKey] = app(ApiKeyService::class)->create($user, 'CI token');

        $response = $this->actingAs($user)->deleteJson("/api/v1/api-keys/{$apiKey->id}");

        $response->assertNoContent();
        expect($apiKey->fresh())->not->toBeNull();
        expect($apiKey->fresh()->revoked_at)->not->toBeNull();
        expect(Redis::connection(config('envai.api_keys.deny_list.connection'))->sismember(deleteDenyListKey(), $apiKey->id))->toBeTrue();
    });

    it('is idempotent on a second delete', function (): void {
        $user = User::factory()->create();
        [$apiKey] = app(ApiKeyService::class)->create($user, 'CI token');

        $this->actingAs($user)->deleteJson("/api/v1/api-keys/{$apiKey->id}")->assertNoContent();
        $revokedAt = $apiKey->fresh()->revoked_at;
        $this->actingAs($user)->deleteJson("/api/v1/api-keys/{$apiKey->id}")->assertNoContent();

        expect($apiKey->fresh()->revoked_at->toDateTimeString())->toBe($revokedAt->toDateTimeString());
        expect(Redis::connection(config('envai.api_keys.deny_list.connection'))->scard(deleteDenyListKey()))->toBe(1);
    });

    it('cannot revoke another user key', function (): void {
        $owner = User::factory()->create();
        $attacker = User::factory()->create();
        [$apiKey] = app(ApiKeyService::class)->create($owner, 'CI token');

        $response = $this->actingAs($attacker)->deleteJson("/api/v1/api-keys/{$apiKey->id}");

        $response
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'access_denied');
        expect($apiKey->fresh()->revoked_at)->toBeNull();
    });

    it('returns 404 for a missing key', function (): void {
        $user = User::factory()->create();

        $this->actingAs($user)->deleteJson('/api/v1/api-keys/key_01ARZ3NDEKTSV4RRFFQ69G5FAV')
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $user = User::factory()->create();
        [$apiKey] = app(ApiKeyService::class)->create($user, 'CI token');

        $this->deleteJson("/api/v1/api-keys/{$apiKey->id}")
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key of the same user', function (): void {
        $user = User::factory()->create();
        [$apiKey] = app(ApiKeyService::class)->create($user, 'target');
        [, $token] = app(ApiKeyService::class)->create($user, 'revoker');

        $response = $this->withToken($token)->deleteJson("/api/v1/api-keys/{$apiKey->id}");

        $response->assertNoContent();
        expect($apiKey->fresh()->revoked_at)->not->toBeNull();
    });

    it('denies authorization when the route parameter is not a resolved model', function (): void {
        $request = DeleteApiKeyRequest::create('/api/v1/api-keys/not-a-model', 'DELETE');
        $route = Route::get('/api/v1/api-keys/{apiKey}', fn () => null)->bind($request);
        $request->setRouteResolver(fn () => $route);

        expect($request->authorize())->toBeFalse();
    });
});
