<?php

declare(strict_types=1);

use App\Http\Requests\v1\ApiKey\DeleteApiKeyRequest;
use App\Models\Project;
use App\Models\User;
use Illuminate\Support\Facades\Redis;
use Illuminate\Support\Facades\Route;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithHumanSession::class);

function deleteDenyListKey(): string
{
    return (string) config('envai.api_keys.deny_list.key');
}

beforeEach(function (): void {
    Redis::connection(config('envai.api_keys.deny_list.connection'))->del(deleteDenyListKey());
    $this->useDatabaseSessionsWithCsrf();
    $this->bootstrapHumanSession();
});

afterEach(function (): void {
    Redis::connection(config('envai.api_keys.deny_list.connection'))->del(deleteDenyListKey());
});

describe('Delete ApiKey endpoint', function (): void {
    it('revokes the key with 204 and keeps the row', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        [$apiKey] = $this->projectKey($project, $user, 'CI token');
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->deleteWithHumanCsrf("/api/v1/api-keys/{$apiKey->id}");

        $response->assertNoContent();
        expect($apiKey->fresh())->not->toBeNull();
        expect($apiKey->fresh()->revoked_at)->not->toBeNull();
        expect(Redis::connection(config('envai.api_keys.deny_list.connection'))->sismember(deleteDenyListKey(), $apiKey->id))->toBeTrue();
    });

    it('is idempotent on a second delete', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        [$apiKey] = $this->projectKey($project, $user, 'CI token');
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->deleteWithHumanCsrf("/api/v1/api-keys/{$apiKey->id}")->assertNoContent();
        $revokedAt = $apiKey->fresh()->revoked_at;
        $this->deleteWithHumanCsrf("/api/v1/api-keys/{$apiKey->id}")->assertNoContent();

        expect($apiKey->fresh()->revoked_at->toDateTimeString())->toBe($revokedAt->toDateTimeString());
        expect(Redis::connection(config('envai.api_keys.deny_list.connection'))->scard(deleteDenyListKey()))->toBe(1);
    });

    it('cannot revoke another project key', function (): void {
        $owner = User::factory()->create();
        $ownerProject = $this->projectFor($owner);
        $attacker = User::factory()->create();
        $attackerProject = $this->projectFor($attacker, 'Attacker');
        [$apiKey] = $this->projectKey($ownerProject, $owner, 'CI token');
        $this->actingAs($attacker)->withHeader('X-Envai-Project-Id', $attackerProject->getKey());

        $response = $this->deleteWithHumanCsrf("/api/v1/api-keys/{$apiKey->id}");

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
        expect($apiKey->fresh()->revoked_at)->toBeNull();
    });

    it('returns 404 for a missing key', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->deleteWithHumanCsrf('/api/v1/api-keys/key_01ARZ3NDEKTSV4RRFFQ69G5FAV')
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        [$apiKey] = $this->projectKey($project);

        $this->deleteJson("/api/v1/api-keys/{$apiKey->id}")
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('rejects a bearer API key', function (): void {
        $project = Project::factory()->create();
        [$apiKey] = $this->projectKey($project, null, 'target');
        [, $token] = $this->projectKey($project, null, 'revoker');

        $response = $this->withToken($token)->deleteJson("/api/v1/api-keys/{$apiKey->id}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
        expect($apiKey->fresh()->revoked_at)->toBeNull();
    });

    it('lets a human with project access revoke a key they did not create', function (): void {
        $admin = User::factory()->create();
        $project = $this->projectFor($admin);
        $creator = User::factory()->create();
        [$apiKey] = $this->projectKey($project, $creator, 'Created by another member');
        $this->actingAs($admin)->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->deleteWithHumanCsrf("/api/v1/api-keys/{$apiKey->id}")->assertNoContent();

        expect($apiKey->fresh()->revoked_at)->not->toBeNull();
    });

    it('denies authorization when the route parameter is not a resolved model', function (): void {
        $request = DeleteApiKeyRequest::create('/api/v1/api-keys/not-a-model', 'DELETE');
        $route = Route::get('/api/v1/api-keys/{apiKey}', fn () => null)->bind($request);
        $request->setRouteResolver(fn () => $route);

        expect($request->authorize())->toBeFalse();
    });
});
