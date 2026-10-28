<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use App\Services\Auth\SigningKeyService;
use Illuminate\Support\Facades\Redis;

function apiKeyService(): ApiKeyService
{
    return app(ApiKeyService::class);
}

function denyListKey(): string
{
    return (string) config('envai.api_keys.deny_list.key');
}

beforeEach(function (): void {
    Redis::connection(config('envai.api_keys.deny_list.connection'))->del(denyListKey());
});

afterEach(function (): void {
    Redis::connection(config('envai.api_keys.deny_list.connection'))->del(denyListKey());
});

describe('ApiKeyService', function (): void {
    it('creates a project key with default scopes and no expiration', function (): void {
        $project = Project::factory()->create();
        $creator = User::factory()->create();
        $service = apiKeyService();

        [$apiKey, $token] = $service->createForProject($project, $creator, 'CI token');

        expect($apiKey->id)->toStartWith('key_');
        expect($apiKey->project_id)->toBe($project->getKey());
        expect($apiKey->created_by_user_id)->toBe($creator->getKey());
        expect($apiKey->name)->toBe('CI token');
        expect($apiKey->scopes)->toBe(['completions:write']);
        expect($apiKey->expires_at)->toBeNull();
        expect($apiKey->kid)->toBe(app(SigningKeyService::class)->ensureActive()->id);

        $jwt = substr($token, strlen((string) config('envai.api_keys.token_prefix')) + 26);
        expect($token)->toStartWith('envai_sk_');
        expect($token)->toBe('envai_sk_'.substr($apiKey->id, 4).$jwt);
        expect(explode('.', $jwt))->toHaveCount(3);
        expect($apiKey->fresh()->token_hash)->toBe(hash('sha256', $jwt));
        expect($apiKey->token_hash)->not->toBe($jwt);
    });

    it('creates a key without a human creator', function (): void {
        $project = Project::factory()->create();

        [$apiKey] = apiKeyService()->createForProject($project, null, 'Automation key');

        expect($apiKey->created_by_user_id)->toBeNull()
            ->and($apiKey->project_id)->toBe($project->getKey());
    });

    it('stores only the sha256 hash of the token', function (): void {
        $project = Project::factory()->create();

        [$apiKey, $token] = apiKeyService()->createForProject($project, null, 'CI token');

        $jwt = substr($token, strlen((string) config('envai.api_keys.token_prefix')) + 26);
        foreach ($apiKey->fresh()->getAttributes() as $value) {
            if ($value === null) {
                continue;
            }
            expect((string) $value)->not->toContain($token);
            expect((string) $value)->not->toContain($jwt);
        }
        expect($apiKey->fresh()->token_hash)->toBe(hash('sha256', $jwt));
    });

    it('honours custom scopes', function (): void {
        $project = Project::factory()->create();

        [$apiKey] = apiKeyService()->createForProject($project, null, 'CI token', ['completions:write']);

        expect($apiKey->scopes)->toBe(['completions:write']);
    });

    it('resolves every expiration preset to the matching expires_at', function (string $preset, int $seconds): void {
        $project = Project::factory()->create();
        $before = now();

        [$apiKey, $token] = apiKeyService()->createForProject($project, null, 'CI token', null, $preset);

        expect($apiKey->expires_at)->not->toBeNull();
        expect($apiKey->expires_at->timestamp)->toBeGreaterThanOrEqual($before->timestamp + $seconds - 5);
        expect($apiKey->expires_at->timestamp)->toBeLessThanOrEqual($before->timestamp + $seconds + 5);

        $jwt = substr($token, strlen((string) config('envai.api_keys.token_prefix')) + 26);
        $payload = json_decode((string) base64_decode(strtr(explode('.', $jwt)[1], '-_', '+/'), true), true);
        expect($payload['exp'])->toBe($apiKey->expires_at->timestamp);
    })->with([
        '1h' => ['1h', 3600],
        '30d' => ['30d', 30 * 86400],
        '90d' => ['90d', 90 * 86400],
        '1y' => ['1y', 365 * 86400],
    ]);

    it('maps never and null to no expiration and no exp claim', function (?string $preset): void {
        $project = Project::factory()->create();

        [$apiKey, $token] = apiKeyService()->createForProject($project, null, 'CI token', null, $preset);

        expect($apiKey->expires_at)->toBeNull();

        $jwt = substr($token, strlen((string) config('envai.api_keys.token_prefix')) + 26);
        $payload = json_decode((string) base64_decode(strtr(explode('.', $jwt)[1], '-_', '+/'), true), true);
        expect($payload)->not->toHaveKey('exp');
    })->with([
        'never' => ['never'],
        'null' => [null],
    ]);

    it('signs the configured typed claims and project subject', function (): void {
        $project = Project::factory()->create();

        [$apiKey, $token] = apiKeyService()->createForProject($project, null, 'CI token');

        $jwt = substr($token, strlen((string) config('envai.api_keys.token_prefix')) + 26);
        $payload = json_decode((string) base64_decode(strtr(explode('.', $jwt)[1], '-_', '+/'), true), true);

        expect($payload['sub'])->toBe($project->getKey())
            ->and($payload['jti'])->toBe($apiKey->getKey())
            ->and($payload['token_use'])->toBe('project_api_key')
            ->and($payload['iss'])->toBe('envai-teams')
            ->and($payload['aud'])->toBe('envai-project-api')
            ->and($payload['scopes'])->toBe(['completions:write'])
            ->and($payload)->not->toHaveKey('user_id');
    });

    it('revokes a key, stamps revoked_at and adds the jti to the denylist', function (): void {
        $project = Project::factory()->create();
        [$apiKey] = apiKeyService()->createForProject($project, null, 'CI token');

        $result = apiKeyService()->revoke($apiKey);

        expect($result->revoked_at)->not->toBeNull();
        expect($result->fresh()->revoked_at)->not->toBeNull();
        expect(Redis::connection(config('envai.api_keys.deny_list.connection'))->sismember(denyListKey(), $apiKey->id))->toBeTrue();
    });

    it('is idempotent when revoking twice', function (): void {
        $project = Project::factory()->create();
        [$apiKey] = apiKeyService()->createForProject($project, null, 'CI token');

        apiKeyService()->revoke($apiKey);
        $revokedAt = $apiKey->fresh()->revoked_at;
        apiKeyService()->revoke($apiKey->fresh());

        expect($apiKey->fresh()->revoked_at->toDateTimeString())->toBe($revokedAt->toDateTimeString());
        expect(Redis::connection(config('envai.api_keys.deny_list.connection'))->scard(denyListKey()))->toBe(1);
    });

    it('delegates jwks to the signing key service', function (): void {
        $service = apiKeyService();
        app(SigningKeyService::class)->ensureActive();

        $jwks = $service->jwks();

        expect($jwks)->toHaveCount(1);
        expect($jwks[0]['kty'])->toBe('OKP');
        expect($jwks[0]['kid'])->toBe(app(SigningKeyService::class)->ensureActive()->id);
    });

    it('does not expose a user-scoped create method', function (): void {
        expect(method_exists(ApiKeyService::class, 'create'))->toBeFalse();
    });
});
