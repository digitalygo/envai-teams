<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\Hash;
use Tests\Support\InteractsWithHumanSession;

uses(InteractsWithHumanSession::class);

describe('Login Auth endpoint', function (): void {
    it('logs in with a real session, rotates the session id, and reaches me', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $user = User::factory()->unverified()->create(['password' => Hash::make('correct-password')]);
        $this->bootstrapHumanSession();
        $oldSession = $this->humanSessionId();
        $oldToken = $this->humanCsrfToken();

        $response = $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => mb_strtoupper($user->email),
            'password' => 'correct-password',
        ]);

        $response->assertOk()
            ->assertJsonPath('data.id', $user->getKey())
            ->assertJsonPath('data.email', $user->email)
            ->assertJsonPath('data.email_verified', false)
            ->assertJsonPath('data.is_super_admin', false);

        expect($this->humanSessionId())->not->toBe($oldSession)
            ->and($this->humanCsrfToken())->not->toBe($oldToken);

        $this->assertDatabaseMissing('sessions', ['id' => $oldSession]);

        $this->getWithHumanSession('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.id', $user->getKey());

    });

    it('does not fall back to a cookie session when a bearer is presented', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);
        $this->bootstrapHumanSession();

        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();

        $this->withToken('envai_sk_invalid')->getJson('/api/v1/auth/me')
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('rejects a bearer on the public login route even with a valid session', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);
        $this->bootstrapHumanSession();

        $this->withToken('envai_sk_invalid')->postJson('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertUnauthorized();
    });

    it('rejects authorization header variants when a valid super admin cookie is present', function (string $authorization): void {
        $this->useDatabaseSessionsWithCsrf();
        $user = User::factory()->superAdmin()->create(['password' => Hash::make('correct-password')]);
        $this->bootstrapHumanSession();

        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();

        $this->getWithHumanSession('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.is_super_admin', true);

        $this->withHeader('Authorization', $authorization)
            ->getJson('/api/v1/auth/me')
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    })->with([
        'bare bearer' => 'Bearer',
        'trailing whitespace' => 'Bearer ',
        'leading whitespace' => ' Bearer',
        'lowercase scheme' => 'bearer',
        'mixed case scheme' => 'bEaReR',
    ]);

    it('returns the same non-enumerating failure for an unknown email and a wrong password', function (): void {
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);

        $unknown = $this->postJson('/api/v1/auth/login', [
            'email' => 'missing@example.com',
            'password' => 'wrong-password',
        ]);

        $wrong = $this->postJson('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'wrong-password',
        ]);

        $unknown->assertUnauthorized();
        $wrong->assertUnauthorized();

        expect($unknown->json())->toBe($wrong->json())
            ->and($unknown->json('error.message'))->not->toContain('email');

        $events = AuditEvent::query()->where('action', AuditLogger::ACTION_LOGIN)->get();

        expect($events)->toHaveCount(2)
            ->and($events->pluck('metadata')->all())->each->toBe(['reason' => 'invalid_credentials'])
            ->and($events->pluck('actor_type')->unique()->all())->toBe(['anonymous']);
    });

    it('rate limits repeated failures with a normalized email and ip key', function (): void {
        $user = User::factory()->create([
            'email' => 'user@example.com',
            'password' => Hash::make('correct-password'),
        ]);

        foreach (['user@example.com', 'USER@example.com', 'User@Example.com', 'user@EXAMPLE.com', 'user@example.com'] as $email) {
            $this->postJson('/api/v1/auth/login', [
                'email' => $email,
                'password' => 'wrong-password',
            ])->assertUnauthorized();
        }

        $this->postJson('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'wrong-password',
        ])->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');
    });

    it('clears the failure counter after a successful login', function (): void {
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);

        for ($attempt = 0; $attempt < 4; $attempt++) {
            $this->postJson('/api/v1/auth/login', [
                'email' => $user->email,
                'password' => 'wrong-password',
            ])->assertUnauthorized();
        }

        $this->postJson('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();

        $this->postJson('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'wrong-password',
        ])->assertUnauthorized();
    });

    it('records a successful login audit without credential material', function (): void {
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);

        $this->postJson('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_LOGIN)->sole();

        expect($event->result)->toBe('success')
            ->and($event->actor_type)->toBe('user')
            ->and($event->actor_id)->toBe($user->getKey())
            ->and($event->target_id)->toBe($user->getKey())
            ->and($event->metadata)->toBeNull()
            ->and($event->toArray())->not->toHaveKeys(['password', 'email', 'token']);
    });

    it('rejects protected identity fields in the payload', function (string $field, mixed $value): void {
        $this->postJson('/api/v1/auth/login', [
            'email' => 'person@example.com',
            'password' => 'password',
            $field => $value,
        ])->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    })->with([
        'role' => ['role', 'admin'],
        'super admin' => ['is_super_admin', true],
        'user id' => ['user_id', 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'company id' => ['company_id', 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'audit actor' => ['actor_id', 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
    ]);

    it('validates the login payload', function (array $payload): void {
        $this->postJson('/api/v1/auth/login', $payload)
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    })->with([
        'missing email' => [['password' => 'password']],
        'invalid email' => [['email' => 'not-an-email', 'password' => 'password']],
        'missing password' => [['email' => 'person@example.com']],
    ]);
});

it('keeps login available for an existing disposable email identity', function (): void {
    $this->useDatabaseSessionsWithCsrf();
    $user = User::factory()->create(['email' => 'legacy@mailinator.com', 'password' => Hash::make('correct-password')]);
    $this->bootstrapHumanSession();

    $this->postWithHumanCsrf('/api/v1/auth/login', [
        'email' => $user->email, 'password' => 'correct-password',
    ])->assertOk()->assertJsonPath('data.id', $user->getKey());
});
