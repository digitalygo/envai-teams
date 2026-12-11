<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use Illuminate\Support\Str;

describe('audit event model', function (): void {
    it('uses a prefixed identifier and casts metadata to an array', function (): void {
        $event = AuditEvent::query()->create([
            'actor_type' => 'user',
            'actor_id' => User::factory()->create()->getKey(),
            'action' => 'auth.login',
            'result' => 'success',
            'request_id' => (string) Str::uuid(),
            'metadata' => ['reason' => 'safe'],
        ]);

        expect($event->getKey())->toStartWith('aud_')
            ->and(strlen($event->getKey()))->toBe(30)
            ->and($event->metadata)->toBe(['reason' => 'safe'])
            ->and($event->created_at)->toBeInstanceOf(DateTimeInterface::class)
            ->and($event->updated_at)->toBeInstanceOf(DateTimeInterface::class);
    });

    it('keeps metadata null when no content-free metadata is supplied', function (): void {
        $event = AuditEvent::query()->create([
            'actor_type' => 'anonymous',
            'action' => 'auth.login',
            'result' => 'failure',
            'request_id' => (string) Str::uuid(),
        ]);

        expect($event->fresh()->metadata)->toBeNull();
    });

    it('does not expose password, token, or email fields in its serialized shape', function (): void {
        $event = AuditEvent::query()->create([
            'actor_type' => 'system',
            'action' => 'identity.super_admin.granted',
            'target_type' => 'user',
            'target_id' => User::factory()->create()->getKey(),
            'result' => 'success',
            'request_id' => (string) Str::uuid(),
            'metadata' => ['granted' => true],
        ]);

        expect($event->toArray())->not->toHaveKeys(['password', 'token', 'email', 'token_hash', 'actor_email']);
    });
});
