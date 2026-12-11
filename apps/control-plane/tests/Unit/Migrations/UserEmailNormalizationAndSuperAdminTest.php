<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

function userEmailMigration(): object
{
    return require database_path('migrations/2026_10_19_000006_add_super_admin_and_email_normalization_to_users_table.php');
}

function userRow(string $email): array
{
    return [
        'id' => 'usr_'.(string) Str::ulid(),
        'name' => 'Legacy duplicate',
        'email' => $email,
        'password' => 'hashed',
        'created_at' => now(),
        'updated_at' => now(),
    ];
}

describe('user email normalization and super admin schema', function (): void {
    it('adds a non-null super admin boolean defaulting to false', function (): void {
        $column = collect(Schema::getColumns('users'))->firstWhere('name', 'is_super_admin');

        expect($column)->not->toBeNull()
            ->and($column['type'])->toBe('boolean')
            ->and($column['nullable'])->toBeFalse()
            ->and($column['default'])->toBe('false');
    });

    it('normalizes email writes and casts the super admin flag', function (): void {
        $user = User::factory()->create([
            'email' => '  Mixed.Case@Example.COM ',
        ]);

        expect($user->fresh()->email)->toBe('mixed.case@example.com')
            ->and($user->is_super_admin)->toBeFalse()
            ->and($user->getFillable())->not->toContain('is_super_admin');

        $user->fill(['is_super_admin' => true]);

        expect($user->is_super_admin)->toBeFalse();
    });

    it('exposes the super admin factory state', function (): void {
        $user = User::factory()->superAdmin()->create();

        expect($user->fresh()->is_super_admin)->toBeTrue();
    });

    it('enforces case-insensitive uniqueness at the database level', function (): void {
        DB::table('users')->insert(userRow('Direct@Example.COM'));

        expect(fn (): int => DB::transaction(fn (): int => DB::table('users')->insert(userRow('direct@example.com'))))
            ->toThrow(QueryException::class);

        expect(DB::table('users')->whereRaw('lower(btrim(email)) = ?', ['direct@example.com'])->count())->toBe(1);
    });

    it('fails before changing schema when legacy emails normalize to duplicates', function (): void {
        $migration = userEmailMigration();
        $migration->down();

        DB::table('users')->insert([
            userRow('Duplicate@Example.COM'),
            userRow('duplicate@example.com'),
        ]);

        try {
            $migration->up();

            $this->fail('The migration accepted duplicate normalized emails.');
        } catch (RuntimeException $exception) {
            expect($exception->getMessage())->toContain('duplicate normalized email addresses');
        }

        expect(Schema::hasColumn('users', 'is_super_admin'))->toBeFalse()
            ->and(DB::table('users')->whereRaw('lower(btrim(email)) = ?', ['duplicate@example.com'])->count())->toBe(2)
            ->and(DB::table('users')->where('email', 'Duplicate@Example.COM')->exists())->toBeTrue()
            ->and(DB::table('users')->where('email', 'duplicate@example.com')->exists())->toBeTrue();
    });
});
