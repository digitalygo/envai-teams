<?php

declare(strict_types=1);

namespace Tests\Support;

use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

final class TenancyPiiMigration
{
    public static function compositeForeignKeys(): array
    {
        return [
            ['pii_dictionary_scopes', 'pii_dictionary_scopes_workspace_project_foreign', ['workspace_id', 'project_id'], 'workspaces'],
            ['pii_dictionary_scopes', 'pii_dictionary_scopes_chat_workspace_project_foreign', ['chat_id', 'workspace_id', 'project_id'], 'chats'],
            ['pii_dictionary_turns', 'pii_dictionary_turns_workspace_project_foreign', ['workspace_id', 'project_id'], 'workspaces'],
            ['pii_dictionary_turns', 'pii_dictionary_turns_chat_workspace_project_foreign', ['chat_id', 'workspace_id', 'project_id'], 'chats'],
            ['pii_dictionary_turns', 'pii_dictionary_turns_api_key_project_foreign', ['api_key_id', 'project_id'], 'api_keys'],
        ];
    }

    public static function compositeForeignKey(string $table, string $constraint): ?array
    {
        return collect(Schema::getForeignKeys($table))->first(
            static fn (array $foreignKey): bool => ($foreignKey['name'] ?? null) === $constraint,
        );
    }

    public static function expectConstraintsRemoved(): void
    {
        foreach (self::compositeForeignKeys() as [$table, $constraint]) {
            expect(self::compositeForeignKey($table, $constraint))->toBeNull()
                ->and(Schema::hasColumn($table, 'project_id'))->toBeFalse();
        }

        expect(Schema::hasColumn('pii_dictionary_scopes', 'user_id'))->toBeTrue()
            ->and(Schema::hasColumn('pii_dictionary_turns', 'api_key_id'))->toBeFalse()
            ->and(Schema::hasColumn('pii_dictionary_turns', 'user_id'))->toBeTrue();
    }

    public static function expectConstraintsRestored(): void
    {
        foreach (self::compositeForeignKeys() as [$table, $constraint, $columns, $foreignTable]) {
            $foreignKey = self::compositeForeignKey($table, $constraint);

            expect($foreignKey)->not->toBeNull()
                ->and($foreignKey['columns'])->toBe($columns)
                ->and($foreignKey['foreign_table'])->toBe($foreignTable)
                ->and(Schema::hasColumn($table, 'project_id'))->toBeTrue();
        }

        expect(Schema::hasColumn('pii_dictionary_scopes', 'user_id'))->toBeFalse()
            ->and(Schema::hasColumn('pii_dictionary_turns', 'api_key_id'))->toBeTrue()
            ->and(Schema::hasColumn('pii_dictionary_turns', 'user_id'))->toBeFalse();
    }

    public static function laterMigrationFiles(): array
    {
        return [
            '2026_10_25_000001_create_project_chat_crons_tables.php',
            '2026_11_06_000001_move_pii_dictionary_to_project_tenancy.php',
            '2026_11_08_000001_create_chat_protected_ocr_attempts.php',
            '2026_12_07_000001_add_prepared_artifact_to_chat_protected_ocr_attempts.php',
        ];
    }

    public static function withoutLaterMigrations(callable $callback): void
    {
        $laterMigrations = array_map(
            static fn (string $file): object => require database_path('migrations/'.$file),
            self::laterMigrationFiles(),
        );

        DB::transaction(function () use ($callback, $laterMigrations): void {
            foreach (array_reverse($laterMigrations) as $migration) {
                $migration->down();
            }

            $callback();

            foreach ($laterMigrations as $migration) {
                $migration->up();
            }
        });
    }
}
