<?php

declare(strict_types=1);

use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Str;

describe('audit logger', function (): void {
    it('records server-generated request identifiers and allowlisted metadata', function (): void {
        $user = User::factory()->create();

        $event = app(AuditLogger::class)->record(
            AuditLogger::ACTION_LOGIN,
            AuditLogger::RESULT_SUCCESS,
            AuditLogger::ACTOR_USER,
            (string) $user->getKey(),
            'user',
            (string) $user->getKey(),
        );

        expect($event->request_id)->toBeString()
            ->and(Str::isUuid($event->request_id))->toBeTrue()
            ->and($event->actor_type)->toBe('user')
            ->and($event->actor_id)->toBe($user->getKey())
            ->and($event->metadata)->toBeNull();
    });

    it('records anonymous failures with a reason and no target', function (): void {
        $event = app(AuditLogger::class)->record(
            AuditLogger::ACTION_LOGIN,
            AuditLogger::RESULT_FAILURE,
            metadata: ['reason' => 'invalid_credentials'],
        );

        expect($event->actor_type)->toBe('anonymous')
            ->and($event->actor_id)->toBeNull()
            ->and($event->target_type)->toBeNull()
            ->and($event->target_id)->toBeNull()
            ->and($event->metadata)->toBe(['reason' => 'invalid_credentials']);
    });

    it('rejects actions, results, actors, targets, and metadata outside the allowlist', function (Closure $callback): void {
        expect($callback)->toThrow(InvalidArgumentException::class);
    })->with([
        'unknown action' => [fn () => app(AuditLogger::class)->record('auth.unknown', AuditLogger::RESULT_SUCCESS)],
        'unknown result' => [fn () => app(AuditLogger::class)->record(AuditLogger::ACTION_LOGIN, 'maybe')],
        'unknown actor' => [fn () => app(AuditLogger::class)->record(AuditLogger::ACTION_LOGIN, AuditLogger::RESULT_SUCCESS, 'robot')],
        'user without id' => [fn () => app(AuditLogger::class)->record(AuditLogger::ACTION_LOGIN, AuditLogger::RESULT_SUCCESS, AuditLogger::ACTOR_USER)],
        'anonymous with id' => [fn () => app(AuditLogger::class)->record(AuditLogger::ACTION_LOGIN, AuditLogger::RESULT_SUCCESS, AuditLogger::ACTOR_ANONYMOUS, 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV')],
        'target without type' => [fn () => app(AuditLogger::class)->record(AuditLogger::ACTION_LOGIN, AuditLogger::RESULT_SUCCESS, targetId: 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV')],
        'unknown target' => [fn () => app(AuditLogger::class)->record(AuditLogger::ACTION_LOGIN, AuditLogger::RESULT_SUCCESS, targetType: 'invoice', targetId: 'inv_01ARZ3NDEKTSV4RRFFQ69G5FAV')],
        'unknown metadata key' => [fn () => app(AuditLogger::class)->record(AuditLogger::ACTION_LOGIN, AuditLogger::RESULT_SUCCESS, metadata: ['email' => 'hidden@example.com'])],
        'nested metadata' => [fn () => app(AuditLogger::class)->record(AuditLogger::ACTION_LOGIN, AuditLogger::RESULT_SUCCESS, metadata: ['reason' => ['nested']])],
        'long metadata' => [fn () => app(AuditLogger::class)->record(AuditLogger::ACTION_LOGIN, AuditLogger::RESULT_SUCCESS, metadata: ['reason' => str_repeat('a', 129)])],
    ]);

    it('accepts an explicit request identifier', function (): void {
        $requestId = (string) Str::uuid();

        $event = app(AuditLogger::class)->record(
            AuditLogger::ACTION_LOGOUT,
            AuditLogger::RESULT_SUCCESS,
            AuditLogger::ACTOR_USER,
            (string) User::factory()->create()->getKey(),
            requestId: $requestId,
        );

        expect($event->request_id)->toBe($requestId);
    });
});
