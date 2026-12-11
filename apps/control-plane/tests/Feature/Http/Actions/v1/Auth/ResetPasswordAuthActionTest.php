<?php

declare(strict_types=1);

use App\Auth\ApiKeyGuard;
use App\Models\AuditEvent;
use App\Models\Project;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Auth\ApiKeyService;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\File;
use Illuminate\Support\Facades\Hash;
use Illuminate\Support\Facades\Notification;
use Illuminate\Support\Facades\Password;
use Illuminate\Support\Str;
use Tests\Support\ConcurrentDatabaseWorker;
use Tests\Support\InteractsWithHumanSession;

uses(InteractsWithHumanSession::class);

describe('ResetPassword Auth endpoint', function (): void {
    it('resets the password, invalidates prior sessions and remember tokens, and keeps api keys valid', function (): void {
        config(['session.driver' => 'database']);
        $user = User::factory()->create([
            'password' => Hash::make('old-password'),
            'remember_token' => Str::random(60),
        ]);
        $oldRememberToken = $user->remember_token;
        $project = Project::factory()->create();
        [$apiKey, $apiKeyToken] = app(ApiKeyService::class)->createForProject($project, $user, 'existing key');

        DB::table('sessions')->insert([
            'id' => 'existing-human-session',
            'user_id' => $user->getKey(),
            'ip_address' => '127.0.0.1',
            'user_agent' => 'test',
            'payload' => 'payload',
            'last_activity' => now()->timestamp,
        ]);

        $token = Password::broker()->createToken($user);

        $this->postJson('/api/v1/auth/password/reset', [
            'token' => $token,
            'email' => mb_strtoupper($user->email),
            'password' => 'new-correct-password',
            'password_confirmation' => 'new-correct-password',
        ])->assertOk()
            ->assertJsonPath('data.message', 'The password has been reset.');

        $user->refresh();

        expect(Hash::check('new-correct-password', (string) $user->password))->toBeTrue()
            ->and(Hash::check('old-password', (string) $user->password))->toBeFalse()
            ->and($user->remember_token)->not->toBe($oldRememberToken)
            ->and(DB::table('sessions')->where('user_id', $user->getKey())->count())->toBe(0)
            ->and($apiKey->fresh())->not->toBeNull()
            ->and($apiKey->fresh()->revoked_at)->toBeNull()
            ->and(app(ApiKeyGuard::class)->verify($apiKeyToken)?->projectId())->toBe($project->getKey())
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_PASSWORD_RESET)->sole()->result)->toBe('success');
    });

    it('invalidates a file-backed session on its first protected request after reset when the default guard is api-key', function (string $authenticationFlow): void {
        config(['auth.defaults.guard' => 'api-key']);
        Auth::forgetGuards();
        $this->useHumanSessionDriver('file');
        $sessionPath = storage_path('framework/testing-sessions/'.Str::uuid());
        File::ensureDirectoryExists($sessionPath, 0700);
        config(['session.files' => $sessionPath]);
        $this->beforeApplicationDestroyed(static fn () => File::deleteDirectory($sessionPath));
        Notification::fake();

        $this->bootstrapHumanSession();

        if ($authenticationFlow === 'registration') {
            $this->postWithHumanCsrf('/api/v1/auth/register', [
                'name' => 'Session Person',
                'email' => 'session.person@example.com',
                'password' => 'old-password',
                'password_confirmation' => 'old-password',
                'company_name' => 'Session Company',
            ])->assertCreated();

            $user = User::query()->where('email', 'session.person@example.com')->sole();

            $this->getWithHumanSession('/api/v1/auth/me')->assertUnauthorized();
        } else {
            $user = User::factory()->create(['password' => Hash::make('old-password')]);
        }

        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'old-password',
        ])->assertOk();

        expect(Auth::getDefaultDriver())->toBe('api-key');

        $sessionId = $this->humanSessionId();
        $token = Password::broker()->createToken($user);
        expect($sessionId)->not->toBeNull();

        $this->postWithHumanCsrf('/api/v1/auth/password/reset', [
            'token' => $token,
            'email' => $user->email,
            'password' => 'new-correct-password',
            'password_confirmation' => 'new-correct-password',
        ])->assertOk();

        Auth::forgetGuards();

        $this->withCookie((string) config('session.cookie'), (string) $sessionId)
            ->getJson('/api/v1/auth/me')
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    })->with([
        'login' => 'login',
        'registration then login' => 'registration',
    ]);

    it('allows only one concurrent password reset token consumption', function (): void {
        $connection = DB::connection();
        $connection->commit();

        $user = User::factory()->create(['password' => Hash::make('old-password')]);
        $token = Password::broker()->createToken($user);
        $workers = [];
        $startedAt = now()->subSecond();

        try {
            $connection->beginTransaction();
            User::query()->whereKey($user->getKey())->lockForUpdate()->firstOrFail();

            foreach (['first-new-password', 'second-new-password'] as $password) {
                $workers[] = ConcurrentDatabaseWorker::start([
                    'operation' => 'reset',
                    'data' => [
                        'token' => $token,
                        'email' => $user->email,
                        'password' => $password,
                    ],
                ]);
            }

            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();

            foreach ($workers as $worker) {
                $worker->wait();
            }

            $workerResults = array_count_values(array_map(
                static fn (ConcurrentDatabaseWorker $worker): ?string => $worker->result(),
                $workers,
            ));
            ksort($workerResults);

            expect(array_map(static fn (ConcurrentDatabaseWorker $worker): ?int => $worker->exitCode(), $workers))
                ->toBe([0, 0])
                ->and($workerResults)
                ->toBe(['invalid-token' => 1, 'success' => 1])
                ->and(Hash::check('first-new-password', (string) $user->fresh()->password)
                    || Hash::check('second-new-password', (string) $user->fresh()->password))->toBeTrue()
                ->and(Password::broker()->tokenExists($user->fresh(), $token))->toBeFalse();
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            DB::table('audit_events')
                ->where('action', AuditLogger::ACTION_PASSWORD_RESET)
                ->where(function ($query) use ($user, $startedAt): void {
                    $query->where('target_id', $user->getKey())
                        ->orWhere(function ($failure) use ($startedAt): void {
                            $failure->where('result', AuditLogger::RESULT_FAILURE)
                                ->whereRaw("metadata->>'reason' = ?", ['invalid_token'])
                                ->where('created_at', '>=', $startedAt);
                        });
                })
                ->delete();
            DB::table('password_reset_tokens')->where('email', $user->email)->delete();
            DB::table('sessions')->where('user_id', $user->getKey())->delete();
            DB::table('users')->where('id', $user->getKey())->delete();
            $connection->beginTransaction();
        }
    });

    it('rejects a replayed reset token', function (): void {
        $user = User::factory()->create();
        $token = Password::broker()->createToken($user);

        $payload = [
            'token' => $token,
            'email' => $user->email,
            'password' => 'new-correct-password',
            'password_confirmation' => 'new-correct-password',
        ];

        $this->postJson('/api/v1/auth/password/reset', $payload)->assertOk();
        $this->postJson('/api/v1/auth/password/reset', $payload)->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'This password reset token is invalid.');
    });

    it('rejects an expired reset token', function (): void {
        $user = User::factory()->create();
        $token = Password::broker()->createToken($user);

        DB::table('password_reset_tokens')
            ->where('email', $user->email)
            ->update(['created_at' => now()->subMinutes(61)]);

        $this->postJson('/api/v1/auth/password/reset', [
            'token' => $token,
            'email' => $user->email,
            'password' => 'new-correct-password',
            'password_confirmation' => 'new-correct-password',
        ])->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'This password reset token is invalid.');

        expect(Hash::check('password', (string) $user->fresh()->password))->toBeTrue();
    });

    it('returns the same failure for an unknown email and an invalid token', function (): void {
        $user = User::factory()->create();
        $token = Password::broker()->createToken($user);

        $unknown = $this->postJson('/api/v1/auth/password/reset', [
            'token' => str_repeat('a', 64),
            'email' => 'missing@example.com',
            'password' => 'new-correct-password',
            'password_confirmation' => 'new-correct-password',
        ]);

        $invalid = $this->postJson('/api/v1/auth/password/reset', [
            'token' => str_repeat('a', 64),
            'email' => $user->email,
            'password' => 'new-correct-password',
            'password_confirmation' => 'new-correct-password',
        ]);

        $unknown->assertStatus(422);
        $invalid->assertStatus(422);

        expect($unknown->json())->toBe($invalid->json())
            ->and($unknown->json('error.details.token.0'))->toBe('This password reset token is invalid.')
            ->and($token)->not->toBe(str_repeat('a', 64));
    });

    it('rate limits reset attempts by ip', function (): void {
        $user = User::factory()->create();
        $token = Password::broker()->createToken($user);

        for ($attempt = 0; $attempt < 10; $attempt++) {
            $this->postJson('/api/v1/auth/password/reset', [
                'token' => $token,
                'email' => $user->email,
                'password' => 'new-correct-password',
                'password_confirmation' => 'new-correct-password',
            ])->assertStatus($attempt === 0 ? 200 : 422);
        }

        $this->postJson('/api/v1/auth/password/reset', [
            'token' => $token,
            'email' => $user->email,
            'password' => 'new-correct-password',
            'password_confirmation' => 'new-correct-password',
        ])->assertStatus(429);
    });

    it('validates the reset payload', function (array $payload): void {
        $this->postJson('/api/v1/auth/password/reset', $payload)
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    })->with([
        'missing token' => [['email' => 'person@example.com', 'password' => 'new-password', 'password_confirmation' => 'new-password']],
        'invalid email' => [['token' => 'token', 'email' => 'not-an-email', 'password' => 'new-password', 'password_confirmation' => 'new-password']],
        'short password' => [['token' => 'token', 'email' => 'person@example.com', 'password' => 'short', 'password_confirmation' => 'short']],
        'missing confirmation' => [['token' => 'token', 'email' => 'person@example.com', 'password' => 'new-password']],
    ]);
});
