<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\BillingSpendLimit;
use App\Models\BillingSpendPeriod;
use App\Models\User;
use App\Services\Auth\SigningKeyService;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithHumanSession::class);

function decodeJwtPayload(string $jwt): array
{
    $payload = base64_decode(strtr(explode('.', $jwt)[1], '-_', '+/'), true);

    return json_decode((string) $payload, true);
}

beforeEach(function (): void {
    $this->useDatabaseSessionsWithCsrf();
    $this->bootstrapHumanSession();
});

describe('Store ApiKey endpoint', function (): void {
    it('creates a project key and returns the token exactly once', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', ['name' => 'CI token']);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'CI token')
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.created_by_user_id', $user->getKey())
            ->assertJsonPath('data.scopes', ['completions:write'])
            ->assertJsonPath('data.revoked_at', null)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'project_id',
                    'created_by_user_id',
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
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());
        $before = now();

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', ['name' => 'CI token']);

        $response->assertCreated();
        $expected = $before->timestamp + 30 * 86400;
        expect($response->json('data.expires_at'))->not->toBeNull();

        $jwt = substr((string) $response->json('data.token'), 35);
        $payload = decodeJwtPayload($jwt);
        expect($payload['exp'])->toBeGreaterThanOrEqual($expected - 5);
        expect($payload['exp'])->toBeLessThanOrEqual($expected + 5);

        $apiKey = ApiKey::query()->where('project_id', $project->getKey())->firstOrFail();
        expect($apiKey->expires_at->timestamp)->toBeGreaterThanOrEqual($expected - 5);
        expect($apiKey->expires_at->timestamp)->toBeLessThanOrEqual($expected + 5);
    });

    it('persists only the sha256 hash of the token', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', ['name' => 'CI token']);

        $token = $response->json('data.token');
        $apiKey = ApiKey::query()->where('project_id', $project->getKey())->firstOrFail();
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

    it('signs the token with the active signing key kid and project claims', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());
        $activeKid = app(SigningKeyService::class)->ensureActive()->id;

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', ['name' => 'CI token']);

        $jwt = substr((string) $response->json('data.token'), 35);
        $header = json_decode((string) base64_decode(strtr(explode('.', $jwt)[0], '-_', '+/'), true), true);
        expect($header['kid'])->toBe($activeKid);
        expect($header['alg'])->toBe('EdDSA');

        $payload = decodeJwtPayload($jwt);
        expect($payload['sub'])->toBe($project->getKey())
            ->and($payload['token_use'])->toBe('project_api_key')
            ->and($payload['iss'])->toBe('envai-teams')
            ->and($payload['aud'])->toBe('envai-project-api')
            ->and($payload['jti'])->toBe($response->json('data.id'));
    });

    it('defaults to the completions:write scope', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'CI token',
            'scopes' => ['completions:write'],
        ]);

        $response->assertJsonPath('data.scopes', ['completions:write']);
    });

    it('maps expiration presets to exp claims and expires_at', function (string $preset): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());
        $before = now();

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'CI token',
            'expires_at' => $preset,
        ]);

        $response->assertCreated();
        $jwt = substr((string) $response->json('data.token'), 35);
        $payload = decodeJwtPayload($jwt);
        $expected = $before->timestamp + match ($preset) {
            '1h' => 3600,
            '1d' => 86400,
            '7d' => 7 * 86400,
            '30d' => 30 * 86400,
            '90d' => 90 * 86400,
            '180d' => 180 * 86400,
            '1y' => 365 * 86400,
        };

        expect($payload['exp'])->toBeGreaterThanOrEqual($expected - 5);
        expect($payload['exp'])->toBeLessThanOrEqual($expected + 5);
        $stored = ApiKey::query()->where('project_id', $project->getKey())->sole();
        expect($stored->expires_at?->timestamp)->toBe($payload['exp']);
        expect(strtotime((string) $response->json('data.expires_at')))->toBe($payload['exp']);
    })->with([
        '1 hour' => ['1h'],
        '1 day' => ['1d'],
        '7 days' => ['7d'],
        '30 days' => ['30d'],
        '90 days' => ['90d'],
        '180 days' => ['180d'],
        '1 year' => ['1y'],
    ]);

    it('issues a one-hour chat key with scopes, exp, row expiry and a hashed token shown once', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());
        $before = now();

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Test chat',
            'expires_at' => '1h',
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'Test chat')
            ->assertJsonPath('data.scopes', ['completions:write'])
            ->assertJsonPath('data.revoked_at', null);

        $token = (string) $response->json('data.token');
        $jwt = substr($token, 35);
        $payload = decodeJwtPayload($jwt);
        $apiKey = ApiKey::query()->where('project_id', $project->getKey())->firstOrFail();

        expect($apiKey->expires_at)->not->toBeNull()
            ->and($payload['exp'])->toBe($apiKey->expires_at?->timestamp)
            ->and(strtotime((string) $response->json('data.expires_at')))->toBe($payload['exp'])
            ->and($payload['exp'])->toBeGreaterThanOrEqual($before->timestamp + 3600 - 5)
            ->and($payload['exp'])->toBeLessThanOrEqual($before->timestamp + 3600 + 5)
            ->and($payload['scopes'])->toBe(['completions:write'])
            ->and($apiKey->token_hash)->toBe(hash('sha256', $jwt))
            ->and(substr_count((string) $response->getContent(), $token))->toBe(1)
            ->and((string) $response->getContent())->not->toContain('token_hash')
            ->and(BillingSpendLimit::query()->where('api_key_id', $apiKey->getKey())->exists())->toBeFalse();
    });

    it('omits the exp claim for never and leaves expires_at null', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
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
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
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
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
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
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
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
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.details.name', ['The name field is required.']);
    });

    it('rejects a name longer than 255 characters', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', ['name' => str_repeat('a', 256)]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.details.name', ['The name field must not be greater than 255 characters.']);
    });

    it('rejects project_id, created_by_user_id and user_id in the payload', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $otherProject = $this->projectFor(User::factory()->create(), 'Other');
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'CI token',
            'project_id' => $otherProject->getKey(),
            'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.details.project_id', ['The project id field is prohibited.'])
            ->assertJsonPath('error.details.created_by_user_id', ['The created by user id field is prohibited.'])
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.']);
    });

    it('requires an explicit project header for a human session even with a cap', function (): void {
        $user = User::factory()->create();
        $this->projectFor($user);
        $this->actingAs($user);

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'CI token',
            'spend_limit' => ['amount' => '5.00', 'reset' => null],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.details.project_id', ['The X-Envai-Project-Id header is required.']);
        expect(ApiKey::query()->where('name', 'CI token')->exists())->toBeFalse();
    });

    it('rejects a bearer instead of a human session even with a cap', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        [, $token] = $this->projectKey($project);

        $response = $this->withToken($token)->postJson('/api/v1/api-keys', [
            'name' => 'CI token',
            'spend_limit' => ['amount' => '5.00', 'reset' => null],
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
        expect(ApiKey::query()->where('name', 'CI token')->exists())->toBeFalse();
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $this->postJson('/api/v1/api-keys', ['name' => 'CI token'])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});

describe('Store ApiKey initial spend limit', function (): void {
    beforeEach(function (): void {
        config()->set('billing.enabled', true);
    });

    it('creates an admin key with a zero lifetime cap atomically', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Zero cap',
            'spend_limit' => ['amount' => '0', 'reset' => null],
        ]);

        $response->assertCreated();
        $apiKey = ApiKey::query()->where('project_id', $project->getKey())->firstOrFail();
        $limit = BillingSpendLimit::query()->where('api_key_id', $apiKey->getKey())->firstOrFail();
        $period = BillingSpendPeriod::query()->where('spend_limit_id', $limit->getKey())->firstOrFail();
        $token = (string) $response->json('data.token');

        expect((string) $limit->amount)->toBe('0.000000000000')
            ->and($limit->reset_unit)->toBeNull()
            ->and($limit->activated_at)->not->toBeNull()
            ->and($limit->deactivated_at)->toBeNull()
            ->and($period->ends_at)->toBeNull()
            ->and((string) $period->spent_amount)->toBe('0.000000000000')
            ->and((string) $period->reserved_amount)->toBe('0.000000000000')
            ->and(substr_count((string) $response->getContent(), $token))->toBe(1);
    });

    it('creates an admin key with an exact decimal calendar cap', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());
        $anchor = now()->subDay()->startOfDay()->utc()->toIso8601String();

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Calendar cap',
            'spend_limit' => [
                'amount' => '12.345678901234',
                'reset' => [
                    'unit' => 'day',
                    'every' => 2,
                    'anchor_at' => $anchor,
                    'timezone' => 'Europe/Rome',
                ],
            ],
        ]);

        $response->assertCreated();
        $apiKey = ApiKey::query()->where('project_id', $project->getKey())->firstOrFail();
        $limit = BillingSpendLimit::query()->where('api_key_id', $apiKey->getKey())->firstOrFail();
        $period = BillingSpendPeriod::query()->where('spend_limit_id', $limit->getKey())->firstOrFail();

        expect((string) $limit->amount)->toBe('12.345678901234')
            ->and($limit->reset_unit)->toBe('day')
            ->and($limit->reset_every)->toBe(2)
            ->and($limit->reset_anchor_at?->timestamp)->toBe(strtotime($anchor))
            ->and($limit->reset_timezone)->toBe('Europe/Rome')
            ->and($period->ends_at)->not->toBeNull()
            ->and($period->ends_at?->timestamp)->toBeGreaterThan(now()->timestamp)
            ->and((int) $period->reset_version)->toBe((int) $limit->revision);
    });

    it('lets a super admin set a cap on a project without membership', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $superAdmin = User::factory()->superAdmin()->create();
        $this->actingAs($superAdmin)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Super admin cap',
            'spend_limit' => ['amount' => '5.50', 'reset' => null],
        ]);

        $response->assertCreated();
        $apiKey = ApiKey::query()->where('project_id', $project->getKey())->firstOrFail();
        $limit = BillingSpendLimit::query()->where('api_key_id', $apiKey->getKey())->firstOrFail();

        expect((string) $limit->amount)->toBe('5.500000000000')
            ->and($limit->project_id)->toBe($project->getKey());
    });

    it('lets an assigned user create a key without a cap unchanged', function (): void {
        $company = $this->createCompany();
        $user = $this->companyUser($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $user);
        config()->set('billing.enabled', false);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Assigned key',
            'expires_at' => '1h',
        ]);

        $response->assertCreated();
        $apiKey = ApiKey::query()->where('project_id', $project->getKey())->firstOrFail();

        expect($apiKey->creator?->getKey())->toBe($user->getKey())
            ->and(BillingSpendLimit::query()->where('api_key_id', $apiKey->getKey())->exists())->toBeFalse();
    });

    it('refuses any cap from an assigned user and creates no key', function (array $spendLimit): void {
        $company = $this->createCompany();
        $user = $this->companyUser($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Assigned cap',
            'spend_limit' => $spendLimit,
        ]);

        $response
            ->assertForbidden()
            ->assertJsonPath('error.code', 'billing_limit_forbidden');
        expect(ApiKey::query()->count())->toBe(0)
            ->and(BillingSpendLimit::query()->count())->toBe(0)
            ->and(BillingSpendPeriod::query()->count())->toBe(0)
            ->and((string) $response->getContent())->not->toContain('envai_sk_');
    })->with([
        'zero cap' => [['amount' => '0', 'reset' => null]],
        'null cap' => [['amount' => null, 'reset' => null]],
    ]);

    it('rejects a foreign project header before creating a capped key', function (): void {
        $user = User::factory()->create();
        $this->projectFor($user);
        $foreignProject = $this->projectFor(User::factory()->create(), 'Foreign');
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $foreignProject->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Foreign cap',
            'spend_limit' => ['amount' => '5.00', 'reset' => null],
        ]);

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');
        expect(ApiKey::query()->count())->toBe(0)
            ->and(BillingSpendLimit::query()->count())->toBe(0)
            ->and(BillingSpendPeriod::query()->count())->toBe(0);
    });

    it('rolls back the inserted key and leaves no cap when the amount is negative', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Negative cap',
            'spend_limit' => ['amount' => '-0.01', 'reset' => null],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'billing_error')
            ->assertJsonPath('error.code', 'billing_limit_invalid');
        expect(ApiKey::query()->count())->toBe(0)
            ->and(BillingSpendLimit::query()->count())->toBe(0)
            ->and(BillingSpendPeriod::query()->count())->toBe(0)
            ->and((string) $response->getContent())->not->toContain('envai_sk_')
            ->and((string) $response->getContent())->not->toContain('token_hash');
    });

    it('rolls back the inserted key and leaves no cap when the anchor is in the future', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Future anchor',
            'spend_limit' => [
                'amount' => '5.00',
                'reset' => [
                    'unit' => 'day',
                    'every' => 1,
                    'anchor_at' => now()->addDay()->utc()->toIso8601String(),
                    'timezone' => 'UTC',
                ],
            ],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'billing_limit_invalid');
        expect(ApiKey::query()->count())->toBe(0)
            ->and(BillingSpendLimit::query()->count())->toBe(0)
            ->and(BillingSpendPeriod::query()->count())->toBe(0)
            ->and((string) $response->getContent())->not->toContain('envai_sk_');
    });

    it('rolls back the inserted key and leaves no cap when billing is disabled', function (): void {
        config()->set('billing.enabled', false);
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Disabled cap',
            'spend_limit' => ['amount' => '5.00', 'reset' => null],
        ]);

        $response
            ->assertStatus(402)
            ->assertJsonPath('error.code', 'billing_disabled');
        expect(ApiKey::query()->count())->toBe(0)
            ->and(BillingSpendLimit::query()->count())->toBe(0)
            ->and(BillingSpendPeriod::query()->count())->toBe(0)
            ->and((string) $response->getContent())->not->toContain('envai_sk_');
    });

    it('rejects malformed spend limit payloads before creating a key', function (mixed $spendLimit): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Malformed cap',
            'spend_limit' => $spendLimit,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
        expect(ApiKey::query()->count())->toBe(0)
            ->and(BillingSpendLimit::query()->count())->toBe(0)
            ->and(BillingSpendPeriod::query()->count())->toBe(0)
            ->and((string) $response->getContent())->not->toContain('envai_sk_');
    })->with([
        'null object' => [null],
        'empty object' => [[]],
        'missing reset' => [['amount' => '5']],
        'missing amount' => [['reset' => null]],
        'unknown outer key' => [['amount' => '5', 'reset' => null, 'extra' => 'x']],
        'unknown reset key' => [[
            'amount' => '5',
            'reset' => [
                'unit' => 'day',
                'every' => 1,
                'anchor_at' => '2020-01-01T00:00:00+00:00',
                'timezone' => 'UTC',
                'extra' => 'x',
            ],
        ]],
        'invalid unit' => [[
            'amount' => '5',
            'reset' => [
                'unit' => 'year',
                'every' => 1,
                'anchor_at' => '2020-01-01T00:00:00+00:00',
                'timezone' => 'UTC',
            ],
        ]],
        'negative every' => [[
            'amount' => '5',
            'reset' => [
                'unit' => 'day',
                'every' => 0,
                'anchor_at' => '2020-01-01T00:00:00+00:00',
                'timezone' => 'UTC',
            ],
        ]],
        'invalid anchor' => [[
            'amount' => '5',
            'reset' => [
                'unit' => 'day',
                'every' => 1,
                'anchor_at' => 'not-a-date',
                'timezone' => 'UTC',
            ],
        ]],
        'invalid timezone' => [[
            'amount' => '5',
            'reset' => [
                'unit' => 'day',
                'every' => 1,
                'anchor_at' => '2020-01-01T00:00:00+00:00',
                'timezone' => 'Mars/Olympus',
            ],
        ]],
        'non string amount' => [['amount' => 5, 'reset' => null]],
        'too many decimals' => [['amount' => '1.1234567890123', 'reset' => null]],
    ]);

    it('rejects an invalid amount from an assigned user without creating a key', function (): void {
        $company = $this->createCompany();
        $user = $this->companyUser($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/api-keys', [
            'name' => 'Assigned invalid cap',
            'spend_limit' => ['amount' => 'not-a-number', 'reset' => null],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
        expect(ApiKey::query()->count())->toBe(0)
            ->and(BillingSpendLimit::query()->count())->toBe(0)
            ->and(BillingSpendPeriod::query()->count())->toBe(0);
    });
});
