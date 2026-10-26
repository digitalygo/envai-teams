<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

function auditColumn(string $column): ?array
{
    return collect(Schema::getColumns('audit_events'))->firstWhere('name', $column);
}

function auditMigration(): object
{
    return require database_path('migrations/2026_10_19_000007_create_audit_events_table.php');
}

describe('audit events schema', function (): void {
    it('creates content-free audit columns with opaque actor and scope identifiers', function (): void {
        expect(Schema::hasTable('audit_events'))->toBeTrue();

        $columns = collect(Schema::getColumns('audit_events'))->keyBy('name');

        expect($columns->keys()->all())->toBe([
            'id',
            'actor_type',
            'actor_id',
            'company_id',
            'project_id',
            'action',
            'target_type',
            'target_id',
            'result',
            'request_id',
            'metadata',
            'created_at',
            'updated_at',
        ])
            ->and($columns['id']['type'])->toBe('character varying(30)')
            ->and($columns['actor_type']['nullable'])->toBeFalse()
            ->and($columns['actor_id']['nullable'])->toBeTrue()
            ->and($columns['company_id']['nullable'])->toBeTrue()
            ->and($columns['project_id']['nullable'])->toBeTrue()
            ->and($columns['action']['nullable'])->toBeFalse()
            ->and($columns['target_type']['nullable'])->toBeTrue()
            ->and($columns['target_id']['nullable'])->toBeTrue()
            ->and($columns['result']['nullable'])->toBeFalse()
            ->and($columns['request_id']['nullable'])->toBeFalse()
            ->and($columns['metadata']['type'])->toBe('jsonb');
    });

    it('has no foreign keys that could cascade or null audit identity', function (): void {
        $foreignKeys = collect(Schema::getForeignKeys('audit_events'));

        expect($foreignKeys)->toBeEmpty();

        $user = User::factory()->create();
        $event = AuditEvent::query()->create([
            'actor_type' => 'user',
            'actor_id' => $user->getKey(),
            'action' => 'auth.login',
            'result' => 'success',
            'request_id' => (string) Str::uuid(),
        ]);

        $user->delete();

        expect(AuditEvent::query()->find($event->getKey()))->not->toBeNull()
            ->and($event->fresh()->actor_id)->toBe($user->getKey());
    });

    it('rejects actor types and results outside the database allowlists', function (string $column, string $value): void {
        expect(fn (): bool => DB::table('audit_events')->insert([
            'id' => 'aud_'.(string) Str::ulid(),
            'actor_type' => $column === 'actor_type' ? $value : 'anonymous',
            'actor_id' => null,
            'action' => 'auth.login',
            'result' => $column === 'result' ? $value : 'success',
            'request_id' => (string) Str::uuid(),
            'created_at' => now(),
            'updated_at' => now(),
        ]))->toThrow(QueryException::class);
    })->with([
        'actor type' => ['actor_type', 'robot'],
        'result' => ['result', 'unknown'],
    ]);

    it('requires actor identity for human and key actors and forbids it for anonymous actors', function (): void {
        expect(fn (): bool => DB::table('audit_events')->insert([
            'id' => 'aud_'.(string) Str::ulid(),
            'actor_type' => 'user',
            'actor_id' => null,
            'action' => 'auth.login',
            'result' => 'success',
            'request_id' => (string) Str::uuid(),
            'created_at' => now(),
            'updated_at' => now(),
        ]))->toThrow(QueryException::class);

        expect(fn (): bool => DB::table('audit_events')->insert([
            'id' => 'aud_'.(string) Str::ulid(),
            'actor_type' => 'anonymous',
            'actor_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'action' => 'auth.login',
            'result' => 'failure',
            'request_id' => (string) Str::uuid(),
            'created_at' => now(),
            'updated_at' => now(),
        ]))->toThrow(QueryException::class);
    });

    it('requires audit metadata to be a json object', function (): void {
        expect(fn (): bool => DB::table('audit_events')->insert([
            'id' => 'aud_'.(string) Str::ulid(),
            'actor_type' => 'anonymous',
            'actor_id' => null,
            'action' => 'auth.password.forgot',
            'result' => 'failure',
            'request_id' => (string) Str::uuid(),
            'metadata' => json_encode(['safe'], JSON_THROW_ON_ERROR),
            'created_at' => now(),
            'updated_at' => now(),
        ]))->toThrow(QueryException::class);
    });

    it('rolls back and reapplies the audit schema', function (): void {
        $migration = auditMigration();
        $migration->down();

        expect(Schema::hasTable('audit_events'))->toBeFalse();

        $migration->up();

        expect(Schema::hasTable('audit_events'))->toBeTrue()
            ->and(auditColumn('metadata')['type'])->toBe('jsonb');
    });
});
