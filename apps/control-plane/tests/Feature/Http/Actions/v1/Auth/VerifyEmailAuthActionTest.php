<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Auth\Events\Verified;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Hash;
use Illuminate\Support\Facades\URL;
use Tests\Support\InteractsWithHumanSession;

uses(InteractsWithHumanSession::class);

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
    it('verifies the target user from a signed email link without a session', function (): void {
        Event::fake([Verified::class]);
        $user = User::factory()->unverified()->create();

        $this->getJson(signedVerificationUrl($user))
            ->assertOk()
            ->assertExactJson(['data' => ['email_verified' => true]]);

        expect($user->fresh()->email_verified_at)->not->toBeNull();
        Event::assertDispatched(Verified::class, fn (Verified $event): bool => $event->user->is($user));

        $audit = AuditEvent::query()->where('action', AuditLogger::ACTION_EMAIL_VERIFIED)->sole();

        expect($audit->result)->toBe('success')
            ->and($audit->actor_id)->toBe($user->getKey())
            ->and($audit->metadata)->toBe(['already_verified' => false]);
    });

    it('replays a guest verification idempotently without dispatching a second event', function (): void {
        Event::fake([Verified::class]);
        $user = User::factory()->unverified()->create();
        $url = signedVerificationUrl($user);

        $this->getJson($url)->assertOk()->assertExactJson(['data' => ['email_verified' => true]]);
        $this->getJson($url)->assertOk()->assertExactJson(['data' => ['email_verified' => true]]);

        Event::assertDispatchedTimes(Verified::class, 1);

        $metadata = AuditEvent::query()
            ->where('action', AuditLogger::ACTION_EMAIL_VERIFIED)
            ->get()
            ->pluck('metadata')
            ->all();

        expect($metadata)->toHaveCount(2)
            ->and($metadata)->toContain(['already_verified' => false])
            ->and($metadata)->toContain(['already_verified' => true]);
    });

    it('keeps an existing other-user session unchanged', function (): void {
        Event::fake([Verified::class]);
        $this->useDatabaseSessionsWithCsrf();
        $other = User::factory()->create(['password' => Hash::make('correct-password')]);
        $target = User::factory()->unverified()->create();
        $this->bootstrapHumanSession();

        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $other->email,
            'password' => 'correct-password',
        ])->assertOk();

        $sessionId = $this->humanSessionId();
        $csrfToken = $this->humanCsrfToken();

        $this->getWithHumanSession(signedVerificationUrl($target))
            ->assertOk()
            ->assertExactJson(['data' => ['email_verified' => true]]);

        expect($this->humanSessionId())->toBe($sessionId)
            ->and($this->humanCsrfToken())->toBe($csrfToken)
            ->and($target->fresh()->email_verified_at)->not->toBeNull();

        $this->getWithHumanSession('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.id', $other->getKey());

        Event::assertDispatched(Verified::class, fn (Verified $event): bool => $event->user->is($target));
    });

    it('rejects tampered, missing, and expired signatures with a forbidden response', function (): void {
        $user = User::factory()->unverified()->create();
        $url = signedVerificationUrl($user);
        $tampered = (string) preg_replace('/signature=[^&]+/', 'signature=invalid', $url);
        $missing = (string) preg_replace('/&signature=[^&]+/', '', $url);
        $expired = signedVerificationUrl($user, now()->subMinute());

        expect($tampered)->not->toBe($url)
            ->and($missing)->not->toBe($url);

        foreach ([$tampered, $missing, $expired] as $invalidUrl) {
            $this->getJson($invalidUrl)
                ->assertForbidden()
                ->assertJsonPath('error.type', 'access_denied');
        }

        expect($user->fresh()->email_verified_at)->toBeNull();
        expect(AuditEvent::query()->count())->toBe(0);
    });

    it('returns the same generic forbidden response for a changed email, a mismatch, and an unknown user', function (): void {
        $changed = User::factory()->unverified()->create(['email' => 'original@example.com']);
        $oldUrl = signedVerificationUrl($changed);
        $changed->update(['email' => 'changed@example.com']);

        $mismatchTarget = User::factory()->unverified()->create(['email' => 'target@example.com']);
        $other = User::factory()->unverified()->create(['email' => 'other@example.com']);
        $mismatchUrl = URL::temporarySignedRoute(
            'verification.verify',
            now()->addMinutes(60),
            [
                'id' => $mismatchTarget->getKey(),
                'hash' => sha1((string) $other->getEmailForVerification()),
            ],
        );
        $unknownUrl = URL::temporarySignedRoute(
            'verification.verify',
            now()->addMinutes(60),
            [
                'id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
                'hash' => sha1('missing@example.com'),
            ],
        );

        $responses = [
            $this->getJson($oldUrl),
            $this->getJson($mismatchUrl),
            $this->getJson($unknownUrl),
        ];

        foreach ($responses as $response) {
            $response->assertForbidden()->assertExactJson([
                'error' => [
                    'type' => 'access_denied',
                    'message' => 'You do not have permission to access this resource.',
                ],
            ]);
        }

        expect($responses[0]->json())->toBe($responses[1]->json())
            ->and($responses[1]->json())->toBe($responses[2]->json())
            ->and($changed->fresh()->email_verified_at)->toBeNull()
            ->and($mismatchTarget->fresh()->email_verified_at)->toBeNull()
            ->and($other->fresh()->email_verified_at)->toBeNull()
            ->and(AuditEvent::query()->count())->toBe(0);
    });

    it('rejects bearer credentials even with a valid signature', function (): void {
        $user = User::factory()->unverified()->create();

        $this->withToken('envai_sk_invalid')
            ->getJson(signedVerificationUrl($user))
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');

        expect($user->fresh()->email_verified_at)->toBeNull();
    });

    it('does not expose identity or account data in the success response', function (): void {
        $user = User::factory()->unverified()->create([
            'name' => 'Private Person',
            'email' => 'private@example.com',
        ]);

        $response = $this->getJson(signedVerificationUrl($user))
            ->assertOk()
            ->assertExactJson(['data' => ['email_verified' => true]]);

        expect($response->getContent())
            ->not->toContain($user->getKey())
            ->not->toContain('Private Person')
            ->not->toContain('private@example.com');
    });
});
