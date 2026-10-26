<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Auth\Notifications\VerifyEmail;
use Illuminate\Support\Facades\Notification;

describe('SendEmailVerificationNotification Auth endpoint', function (): void {
    it('sends a signed api verification url for an unverified user', function (): void {
        Notification::fake();
        $user = User::factory()->unverified()->create(['email' => 'person@example.com']);

        $this->actingAs($user)->postJson('/api/v1/auth/email/verification-notification')
            ->assertStatus(202)
            ->assertJsonPath('data.message', 'A verification link has been sent if the email address is not verified.');

        Notification::assertSentTo($user, VerifyEmail::class, function (VerifyEmail $notification) use ($user): bool {
            $url = $notification->toMail($user)->actionUrl;

            expect($url)->toContain('/api/v1/auth/email/verify/'.$user->getKey().'/'.sha1($user->email))
                ->and(parse_url($url, PHP_URL_QUERY))->toContain('expires=')
                ->and(parse_url($url, PHP_URL_QUERY))->toContain('signature=');

            return true;
        });

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_VERIFICATION_NOTIFICATION)->sole();

        expect($event->result)->toBe('success')
            ->and($event->actor_id)->toBe($user->getKey())
            ->and($event->metadata)->toBe(['already_verified' => false]);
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
