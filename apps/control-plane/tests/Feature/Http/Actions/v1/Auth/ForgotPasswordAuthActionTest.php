<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Auth\Notifications\ResetPassword;
use Illuminate\Support\Facades\Notification;

describe('ForgotPassword Auth endpoint', function (): void {
    it('sends a reset link for an existing account', function (): void {
        Notification::fake();
        $user = User::factory()->create(['email' => 'person@example.com']);

        $this->postJson('/api/v1/auth/password/forgot', ['email' => 'PERSON@example.com'])
            ->assertStatus(202)
            ->assertJsonPath('data.message', 'If the email address exists, a password reset link has been sent.');

        Notification::assertSentTo($user, ResetPassword::class);
        expect(AuditEvent::query()->where('action', AuditLogger::ACTION_PASSWORD_FORGOT)->sole()->result)->toBe('success');
    });

    it('returns the same response for an unknown email without sending mail', function (): void {
        Notification::fake();
        User::factory()->create(['email' => 'person@example.com']);

        $known = $this->postJson('/api/v1/auth/password/forgot', ['email' => 'person@example.com']);
        $unknown = $this->postJson('/api/v1/auth/password/forgot', ['email' => 'missing@example.com']);

        $known->assertStatus(202);
        $unknown->assertStatus(202);

        expect($known->json())->toBe($unknown->json());
        Notification::assertSentTo(User::query()->sole(), ResetPassword::class);
        expect(AuditEvent::query()->where('action', AuditLogger::ACTION_PASSWORD_FORGOT)->count())->toBe(2)
            ->and(AuditEvent::query()->where('metadata->reason', 'invalid_user')->sole()->target_id)->toBeNull();
    });

    it('puts the reset secret in a fragment so it is not sent in query strings', function (): void {
        Notification::fake();
        config(['envai.auth.password_reset_url' => 'https://app.example.test/reset']);
        $user = User::factory()->create(['email' => 'person@example.com']);

        $this->postJson('/api/v1/auth/password/forgot', ['email' => $user->email])->assertStatus(202);

        Notification::assertSentTo($user, ResetPassword::class, function (ResetPassword $notification) use ($user): bool {
            $url = $notification->toMail($user)->actionUrl;

            expect($url)->toStartWith('https://app.example.test/reset#')
                ->and(parse_url($url, PHP_URL_QUERY))->toBeNull()
                ->and(parse_url($url, PHP_URL_FRAGMENT))->toContain('token=')
                ->and(parse_url($url, PHP_URL_FRAGMENT))->toContain('email=')
                ->and($url)->not->toContain('?token=');

            return true;
        });
    });

    it('rate limits password recovery attempts', function (): void {
        Notification::fake();
        $user = User::factory()->create(['email' => 'person@example.com']);

        for ($attempt = 0; $attempt < 5; $attempt++) {
            $this->postJson('/api/v1/auth/password/forgot', ['email' => $user->email])
                ->assertStatus(202);
        }

        $this->postJson('/api/v1/auth/password/forgot', ['email' => $user->email])
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');
    });

    it('validates the email payload', function (array $payload): void {
        $this->postJson('/api/v1/auth/password/forgot', $payload)
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    })->with([
        'missing email' => [[]],
        'invalid email' => [['email' => 'not-an-email']],
    ]);
});
