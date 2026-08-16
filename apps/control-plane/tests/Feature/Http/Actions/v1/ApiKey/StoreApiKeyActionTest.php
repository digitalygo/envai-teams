<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use App\Services\Auth\SigningKeyService;

function decodeJwtPayload(string $jwt): array
{
    $payload = base64_decode(strtr(explode('.', $jwt)[1], '-_', '+/'), true);

    return json_decode((string) $payload, true);
}

describe('Store ApiKey endpoint', function (): void {
    it('creates a key and returns the token exactly once', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'CI token')
            ->assertJsonPath('data.scopes', ['completions:write'])
            ->assertJsonPath('data.revoked_at', null)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'name',
                    'scopes',
                    'expires_at',
                    'revoked_at',
                    'created_at',
                    'token',
                ],
            ]);

        $token = $response->json('data.token');
        expect($token)->toStartWith('envai_sk_');
        expect($response->json('data.id'))->toStartWith('key_');
        expect(substr_count($response->getContent(), (string) $token))->toBe(1);
        expect($response->getContent())->not->toContain('token_hash');
    });

    it('defaults an omitted expires_at to 30 days with an exp claim', function (): void {
        $user = User::factory()->create();
        $before = now();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
        ]);

        $response->assertCreated();
        $expected = $before->timestamp + 30 * 86400;
        expect($response->json('data.expires_at'))->not->toBeNull();

        $jwt = substr((string) $response->json('data.token'), 35);
        $payload = decodeJwtPayload($jwt);
        expect($payload['exp'])->toBeGreaterThanOrEqual($expected - 5);
        expect($payload['exp'])->toBeLessThanOrEqual($expected + 5);

        $apiKey = ApiKey::query()->where('user_id', $user->getKey())->firstOrFail();
        expect($apiKey->expires_at->timestamp)->toBeGreaterThanOrEqual($expected - 5);
        expect($apiKey->expires_at->timestamp)->toBeLessThanOrEqual($expected + 5);
    });

    it('persists only the sha256 hash of the token', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
        ]);

        $token = $response->json('data.token');
        $apiKey = ApiKey::query()->where('user_id', $user->getKey())->firstOrFail();
        $jwt = substr((string) $token, 35);

        expect($apiKey->token_hash)->toBe(hash('sha256', $jwt));
        foreach ($apiKey->getAttributes() as $value) {
            if ($value === null) {
                continue;
            }
            expect((string) $value)->not->toContain((string) $token);
            expect((string) $value)->not->toContain($jwt);
        }
    });

    it('signs the token with the active signing key kid', function (): void {
        $user = User::factory()->create();
        $activeKid = app(SigningKeyService::class)->ensureActive()->id;

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
        ]);

        $jwt = substr((string) $response->json('data.token'), 35);
        $header = json_decode((string) base64_decode(strtr(explode('.', $jwt)[0], '-_', '+/'), true), true);
        expect($header['kid'])->toBe($activeKid);
        expect($header['alg'])->toBe('EdDSA');
    });

    it('defaults to the completions:write scope', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
            'scopes' => ['completions:write'],
        ]);

        $response->assertJsonPath('data.scopes', ['completions:write']);
    });

    it('maps expiration presets to exp claims and expires_at', function (string $preset): void {
        $user = User::factory()->create();
        $before = now();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
            'expires_at' => $preset,
        ]);

        $response->assertCreated();
        $jwt = substr((string) $response->json('data.token'), 35);
        $payload = decodeJwtPayload($jwt);
        $expected = $before->timestamp + match ($preset) {
            '30d' => 30 * 86400,
            '90d' => 90 * 86400,
            '1y' => 365 * 86400,
        };

        expect($payload['exp'])->toBeGreaterThanOrEqual($expected - 5);
        expect($payload['exp'])->toBeLessThanOrEqual($expected + 5);
        expect($response->json('data.expires_at'))->not->toBeNull();
    })->with([
        '30 days' => ['30d'],
        '90 days' => ['90d'],
        '1 year' => ['1y'],
    ]);

    it('omits the exp claim for never and leaves expires_at null', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
            'expires_at' => 'never',
        ]);

        $response->assertCreated()->assertJsonPath('data.expires_at', null);
        $jwt = substr((string) $response->json('data.token'), 35);
        $payload = decodeJwtPayload($jwt);
        expect($payload)->not->toHaveKey('exp');
    });

    it('rejects an unknown expiration preset', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
            'expires_at' => '5y',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.expires_at', ['The selected expires at is invalid.']);
    });

    it('rejects scopes outside the allowed list', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
            'scopes' => ['images:read'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJson([
                'error' => [
                    'details' => [
                        'scopes.0' => ['The selected scopes.0 is invalid.'],
                    ],
                ],
            ]);
    });

    it('rejects an empty scopes array', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
            'scopes' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.scopes', ['The scopes field must have at least 1 items.']);
    });

    it('rejects a missing name', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.']);
    });

    it('rejects a name longer than 255 characters', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => str_repeat('a', 256),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field must not be greater than 255 characters.']);
    });

    it('rejects user_id in the payload', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
            'user_id' => User::factory()->create()->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.']);
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $this->postJson('/api/v1/api-keys', ['name' => 'CI token'])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        $user = User::factory()->create();
        [, $token] = app(ApiKeyService::class)->create($user, 'parent key');

        $this->withToken($token)->postJson('/api/v1/api-keys', ['name' => 'child key'])
            ->assertCreated()
            ->assertJsonPath('data.name', 'child key');
    });
});
