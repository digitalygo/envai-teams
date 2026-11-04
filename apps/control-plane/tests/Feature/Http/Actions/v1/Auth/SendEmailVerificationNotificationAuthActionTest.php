<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Auth\Notifications\VerifyEmail;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Notification;

describe('SendEmailVerificationNotification Auth endpoint', function (): void {
    it('sends a signed api verification url wrapped in the console landing fragment', function (): void {
        Notification::fake();
        config([
            'mail.from.address' => 'sender@example.test',
            'mail.from.name' => 'Configured Sender',
        ]);
        $user = User::factory()->unverified()->create(['email' => 'person@example.com']);

        $this->actingAs($user)->postJson('/api/v1/auth/email/verification-notification')
            ->assertStatus(202)
            ->assertJsonPath('data.message', 'A verification link has been sent if the email address is not verified.');

        Notification::assertSentTo($user, VerifyEmail::class, function (VerifyEmail $notification) use ($user): bool {
            $mail = $notification->toMail($user);
            $landingPrefix = url('/console/verify-email/').'#verification_url=';
            $landingUrl = $mail->viewData['verificationUrl'] ?? null;

            expect($mail->subject)->toBe('Verify your email for Envai Teams')
                ->and($mail->from)->toBe(['sender@example.test', 'Envai Teams'])
                ->and($mail->markdown)->toBeNull()
                ->and($mail->view)->toBe([
                    'html' => 'emails.auth.verify-email',
                    'text' => 'emails.auth.verify-email-text',
                ])
                ->and($landingUrl)->toBeString()
                ->and($landingUrl)->toStartWith($landingPrefix)
                ->and($landingUrl)->not->toContain('?');

            $signedUrl = rawurldecode(substr((string) $landingUrl, strlen($landingPrefix)));

            expect($signedUrl)
                ->toStartWith(url('/api/v1/auth/email/verify/'.$user->getKey().'/'.sha1((string) $user->email)))
                ->toContain('expires=')
                ->toContain('signature=');

            parse_str((string) parse_url($signedUrl, PHP_URL_QUERY), $query);
            $expiresAt = Carbon::createFromTimestamp((int) ($query['expires'] ?? 0));

            expect($expiresAt->between(now()->addMinutes(59), now()->addMinutes(61)))->toBeTrue();

            return true;
        });

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_VERIFICATION_NOTIFICATION)->sole();

        expect($event->result)->toBe('success')
            ->and($event->actor_id)->toBe($user->getKey())
            ->and($event->metadata)->toBe(['already_verified' => false]);
    });

    it('renders branded html and text views with the landing link, expiry, fallback, and escaping', function (): void {
        Notification::fake();
        $user = User::factory()->unverified()->create();

        $this->actingAs($user)->postJson('/api/v1/auth/email/verification-notification')
            ->assertStatus(202);

        $mail = null;

        Notification::assertSentTo($user, VerifyEmail::class, function (VerifyEmail $notification) use ($user, &$mail): bool {
            $mail = $notification->toMail($user);

            return true;
        });

        expect($mail)->not->toBeNull();

        $landingUrl = (string) $mail->viewData['verificationUrl'];
        $html = view((string) $mail->view['html'], $mail->viewData)->render();
        $text = view((string) $mail->view['text'], $mail->viewData)->render();

        expect($html)->toContain('Welcome to Envai Teams')
            ->toContain('Verify email address')
            ->toContain('This link expires in 60 minutes.')
            ->toContain('If you did not create an Envai Teams account')
            ->toContain('E</td>')
            ->toContain('#f5833f')
            ->toContain('href="'.e($landingUrl).'"')
            ->not->toContain('<img')
            ->not->toContain('src="http');

        expect($text)->toContain('Welcome to Envai Teams')
            ->toContain('Verify email address:')
            ->toContain($landingUrl)
            ->toContain('This link expires in 60 minutes.')
            ->toContain('If you did not create an Envai Teams account');

        $maliciousUrl = 'https://example.test/verify?next=<script>alert("x")</script>&token=unsafe';
        $escaped = view('emails.auth.verify-email', ['verificationUrl' => $maliciousUrl])->render();

        expect($escaped)->toContain('&lt;script&gt;')
            ->toContain('&quot;x&quot;')
            ->not->toContain('<script>');
    });

    it('does not send a notification for an already verified user', function (): void {
        Notification::fake();
        $user = User::factory()->create();

        $this->actingAs($user)->postJson('/api/v1/auth/email/verification-notification')
            ->assertStatus(202);

        Notification::assertNothingSent();
        expect(AuditEvent::query()->sole()->metadata)->toBe(['already_verified' => true]);
    });

    it('throttles verification notification resends per authenticated user', function (): void {
        Notification::fake();
        $user = User::factory()->unverified()->create();

        for ($attempt = 0; $attempt < 5; $attempt++) {
            $this->actingAs($user)
                ->postJson('/api/v1/auth/email/verification-notification')
                ->assertStatus(202);
        }

        $this->actingAs($user)
            ->postJson('/api/v1/auth/email/verification-notification')
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');

        Notification::assertSentToTimes($user, VerifyEmail::class, 5);

        $failure = AuditEvent::query()
            ->where('action', AuditLogger::ACTION_VERIFICATION_NOTIFICATION)
            ->where('actor_id', $user->getKey())
            ->where('result', AuditLogger::RESULT_FAILURE)
            ->sole();

        expect($failure->metadata)->toBe(['reason' => 'throttled']);

        $otherUser = User::factory()->unverified()->create();

        $this->actingAs($otherUser)
            ->postJson('/api/v1/auth/email/verification-notification')
            ->assertStatus(202);

        Notification::assertSentToTimes($otherUser, VerifyEmail::class, 1);
    });

    it('rejects guests, unauthenticated sessions, and bearer credentials', function (): void {
        $user = User::factory()->create();

        $this->postJson('/api/v1/auth/email/verification-notification')->assertUnauthorized();

        $this->actingAs($user)->withToken('envai_sk_invalid')
            ->postJson('/api/v1/auth/email/verification-notification')
            ->assertUnauthorized();
    });
});
