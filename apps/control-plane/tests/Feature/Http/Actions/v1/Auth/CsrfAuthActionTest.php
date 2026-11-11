<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\Hash;
use Illuminate\Support\Facades\Notification;
use Illuminate\Support\Facades\Password;
use Tests\Support\InteractsWithHumanSession;

uses(InteractsWithHumanSession::class);

describe('Csrf Auth endpoint', function (): void {
    it('bootstraps a real database session and csrf token cookie', function (): void {
        $this->useDatabaseSessionsWithCsrf();

        $response = $this->bootstrapHumanSession();

        $response->assertOk()
            ->assertJsonStructure(['data' => ['csrf_token']]);

        expect($response->json('data.csrf_token'))->toBeString()->not->toBe('')
            ->and($response->getCookie('XSRF-TOKEN'))->not->toBeNull()
            ->and($response->getCookie((string) config('session.cookie')))->not->toBeNull()
            ->and($response->json('data.csrf_token'))->toBe($response->getCookie('XSRF-TOKEN')->getValue());

        $this->assertDatabaseCount('sessions', 1);
    });

    it('rotates the csrf token after a real login while the session rotates too', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);
        $this->bootstrapHumanSession();

        $initialToken = $this->humanCsrfToken();
        $initialSession = $this->humanSessionId();

        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();

        expect($this->humanCsrfToken())->not->toBe($initialToken)
            ->and($this->humanSessionId())->not->toBe($initialSession);
    });

    it('rejects missing, wrong, and stale csrf tokens before changing auth state', function (string $endpoint, string $tokenState): void {
        Notification::fake();
        $this->useDatabaseSessionsWithCsrf();

        $existingUser = User::factory()->create([
            'email' => 'existing@example.com',
            'password' => Hash::make('existing-password'),
        ]);
        $otherUser = User::factory()->create([
            'email' => 'other@example.com',
            'password' => Hash::make('other-password'),
        ]);
        $resetToken = $endpoint === 'reset' ? Password::broker()->createToken($existingUser) : null;

        $this->bootstrapHumanSession()->assertOk();
        $staleToken = (string) $this->humanCsrfToken();
        $mustRemainAuthenticated = $endpoint === 'logout' || $tokenState === 'stale';

        if ($mustRemainAuthenticated) {
            $this->postWithHumanCsrf('/api/v1/auth/login', [
                'email' => $existingUser->email,
                'password' => 'existing-password',
            ])->assertOk();

            expect($this->humanCsrfToken())->not->toBe($staleToken);
        }

        $sessionIdBefore = $this->humanSessionId();
        $csrfTokenBefore = $this->humanCsrfToken();
        $auditActions = [
            AuditLogger::ACTION_LOGIN,
            AuditLogger::ACTION_REGISTER,
            AuditLogger::ACTION_PASSWORD_RESET,
            AuditLogger::ACTION_LOGOUT,
        ];
        $auditCountBefore = AuditEvent::query()->whereIn('action', $auditActions)->count();
        $csrfToken = match ($tokenState) {
            'missing' => null,
            'wrong' => 'invalid-csrf-token',
            'stale' => $staleToken,
        };

        $response = match ($endpoint) {
            'login' => $this->postWithHumanCsrfToken('/api/v1/auth/login', [
                'email' => $otherUser->email,
                'password' => 'other-password',
            ], $csrfToken),
            'register' => $this->postWithHumanCsrfToken('/api/v1/auth/register', [
                'name' => 'New Person',
                'email' => 'new-person@example.com',
                'password' => 'new-person-password',
                'password_confirmation' => 'new-person-password',
                'company_name' => 'New Company',
            ], $csrfToken),
            'reset' => $this->postWithHumanCsrfToken('/api/v1/auth/password/reset', [
                'token' => (string) $resetToken,
                'email' => $existingUser->email,
                'password' => 'new-existing-password',
                'password_confirmation' => 'new-existing-password',
            ], $csrfToken),
            'logout' => $this->deleteWithHumanCsrfToken('/api/v1/auth/session', $csrfToken),
        };

        $response->assertStatus(419)
            ->assertJsonPath('error.type', 'csrf_token_mismatch');

        expect($this->humanSessionId())->toBe($sessionIdBefore)
            ->and($this->humanCsrfToken())->toBe($csrfTokenBefore)
            ->and(AuditEvent::query()->whereIn('action', $auditActions)->count())->toBe($auditCountBefore);

        if ($endpoint === 'register') {
            expect(User::query()->count())->toBe(2)
                ->and(Company::query()->count())->toBe(0)
                ->and(CompanyMembership::query()->count())->toBe(0);

            Notification::assertNothingSent();
        }

        if ($endpoint === 'reset') {
            expect(Hash::check('existing-password', (string) $existingUser->fresh()->password))->toBeTrue()
                ->and(Password::broker()->tokenExists($existingUser->fresh(), (string) $resetToken))->toBeTrue();
        }

        $this->app['auth']->forgetGuards();
        $me = $this->getWithHumanSession('/api/v1/auth/me');

        if ($mustRemainAuthenticated) {
            $me->assertOk()->assertJsonPath('data.id', $existingUser->getKey());
        } else {
            $me->assertUnauthorized();
        }
    })->with([
        'login with missing token' => ['login', 'missing'],
        'login with wrong token' => ['login', 'wrong'],
        'login with stale token' => ['login', 'stale'],
        'registration with missing token' => ['register', 'missing'],
        'registration with wrong token' => ['register', 'wrong'],
        'registration with stale token' => ['register', 'stale'],
        'password reset with missing token' => ['reset', 'missing'],
        'password reset with wrong token' => ['reset', 'wrong'],
        'password reset with stale token' => ['reset', 'stale'],
        'logout with missing token' => ['logout', 'missing'],
        'logout with wrong token' => ['logout', 'wrong'],
        'logout with stale token' => ['logout', 'stale'],
    ]);

    it('rejects a bearer credential instead of falling back to a cookie session', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $this->bootstrapHumanSession();

        $this->withToken('envai_sk_invalid')->getJson('/api/v1/auth/csrf')
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
