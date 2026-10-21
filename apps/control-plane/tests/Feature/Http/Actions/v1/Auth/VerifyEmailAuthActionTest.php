<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Auth\Events\Verified;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\URL;

function signedVerificationUrl(User $user, ?DateTimeInterface $expiresAt = null): string
{
    return URL::temporarySignedRoute(
        'verification.verify',
        $expiresAt ?? now()->addMinutes(60),
        [
            'id' => $user->getKey(),
            'hash' => sha1((string) $user->getEmailForVerification()),
        ],
    );
}

describe('VerifyEmail Auth endpoint', function (): void {
    it('verifies the authenticated user from a signed email link', function (): void {
        Event::fake([Verified::class]);
        $user = User::factory()->unverified()->create();

        $this->actingAs($user)->get(signedVerificationUrl($user))
            ->assertOk()
            ->assertJsonPath('data.email_verified', true);

        expect($user->fresh()->email_verified_at)->not->toBeNull();
        Event::assertDispatched(Verified::class, fn (Verified $event): bool => $event->user->is($user));

        $audit = AuditEvent::query()->where('action', AuditLogger::ACTION_EMAIL_VERIFIED)->sole();

        expect($audit->result)->toBe('success')
            ->and($audit->actor_id)->toBe($user->getKey())
            ->and($audit->metadata)->toBe(['already_verified' => false]);
    });

    it('is idempotent for an already verified user without dispatching a second event', function (): void {
        Event::fake([Verified::class]);
        $user = User::factory()->create();

        $this->actingAs($user)->get(signedVerificationUrl($user))
            ->assertOk()
            ->assertJsonPath('data.email_verified', true);

        Event::assertNotDispatched(Verified::class);
        expect(AuditEvent::query()->sole()->metadata)->toBe(['already_verified' => true]);
    });

    it('rejects a valid link for another user without verifying either account', function (): void {
        $target = User::factory()->unverified()->create();
        $other = User::factory()->unverified()->create();

        $this->actingAs($other)->get(signedVerificationUrl($target))->assertForbidden();

        expect($target->fresh()->email_verified_at)->toBeNull()
            ->and($other->fresh()->email_verified_at)->toBeNull();
    });

    it('rejects a tampered signature, an expired link, and a changed email', function (): void {
        $user = User::factory()->unverified()->create();
        $url = signedVerificationUrl($user);

        $tampered = preg_replace('/signature=[^&]+/', 'signature=invalid', $url);
        expect($tampered)->not->toBe($url);
        $this->actingAs($user)->get($tampered)->assertForbidden();

        $expired = signedVerificationUrl($user, now()->subMinute());
        $this->actingAs($user)->get($expired)->assertForbidden();

        $oldUrl = signedVerificationUrl($user);
        $user->update(['email' => 'changed@example.com']);
        $this->actingAs($user)->get($oldUrl)->assertForbidden();

        expect($user->fresh()->email_verified_at)->toBeNull();
    });

    it('requires an authenticated session and rejects bearer credentials', function (): void {
        $user = User::factory()->unverified()->create();

        $this->get(signedVerificationUrl($user))->assertUnauthorized();

        $this->actingAs($user)->withToken('envai_sk_invalid')
            ->get(signedVerificationUrl($user))
            ->assertUnauthorized();
    });
});
