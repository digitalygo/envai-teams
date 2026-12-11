<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\Hash;
use Tests\Support\InteractsWithHumanSession;

uses(InteractsWithHumanSession::class);

describe('DestroySession Auth endpoint', function (): void {
    it('invalidates the real session and csrf token on logout', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);
        $this->bootstrapHumanSession();

        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();

        $sessionId = $this->humanSessionId();
        $csrfToken = $this->humanCsrfToken();

        $this->deleteWithHumanCsrf('/api/v1/auth/session')
            ->assertNoContent();

        expect($this->humanSessionId())->not->toBe($sessionId)
            ->and($this->humanCsrfToken())->not->toBe($csrfToken);

        $this->assertDatabaseMissing('sessions', ['id' => $sessionId]);
        $this->getWithHumanSession('/api/v1/auth/me')->assertUnauthorized();

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_LOGOUT)->sole();

        expect($event->result)->toBe('success')
            ->and($event->actor_id)->toBe($user->getKey())
            ->and($event->target_id)->toBe($user->getKey());
    });

    it('rejects a guest and a bearer credential without session fallback', function (): void {
        $user = User::factory()->create();

        $this->deleteJson('/api/v1/auth/session')->assertUnauthorized();

        $this->actingAs($user)->withToken('envai_sk_invalid')
            ->deleteJson('/api/v1/auth/session')
            ->assertUnauthorized();
    });
});
