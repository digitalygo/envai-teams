<?php

declare(strict_types=1);

use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

function tenancyMigration(string $file): object
{
    return require database_path('migrations/'.$file);
}

function withoutProjectChatCronMigration(callable $callback): void
{
    $migration = tenancyMigration('2026_10_25_000001_create_project_chat_crons_tables.php');

    DB::transaction(function () use ($callback, $migration): void {
        $migration->down();
        $callback();
        $migration->up();
    });
}

function coreCutoverMigrationFiles(): array
{
    return [
        '2026_10_20_000001_move_core_resources_to_projects.php',
        '2026_10_20_000002_add_project_provenance_to_runtime_records.php',
        '2026_10_20_000003_add_project_scope_to_media_and_cleanup.php',
        '2026_10_20_000004_convert_user_tools_to_project_tools.php',
        '2026_10_20_000007_tighten_project_tenancy.php',
        '2026_10_27_000001_create_project_skills_table.php',
        '2026_10_30_000001_create_billing_tables.php',
        '2026_10_30_000002_add_billing_payment_snapshots_and_wallet_financial_state.php',
    ];
}

function coreCutoverMigrations(): array
{
    return array_map(tenancyMigration(...), coreCutoverMigrationFiles());
}

function tenancyMigrationFiles(): array
{
    return [
        '2026_10_19_000001_create_companies_table.php',
        '2026_10_19_000002_create_company_memberships_table.php',
        '2026_10_19_000003_create_projects_table.php',
        '2026_10_19_000004_create_project_memberships_table.php',
        '2026_10_19_000005_create_company_invitations_table.php',
        '2026_10_19_000006_add_super_admin_and_email_normalization_to_users_table.php',
    ];
}

describe('company and project migration rollback', function (): void {
    it('rolls back and reapplies every tenancy migration', function (): void {
        withoutProjectChatCronMigration(function (): void {
            $migrations = array_map(tenancyMigration(...), tenancyMigrationFiles());
            $cutover = coreCutoverMigrations();

            foreach (array_reverse($cutover) as $migration) {
                $migration->down();
            }

            foreach (array_reverse($migrations) as $migration) {
                $migration->down();
            }

            expect(Schema::hasTable('companies'))->toBeFalse()
                ->and(Schema::hasTable('company_memberships'))->toBeFalse()
                ->and(Schema::hasTable('projects'))->toBeFalse()
                ->and(Schema::hasTable('project_skills'))->toBeFalse()
                ->and(Schema::hasTable('project_memberships'))->toBeFalse()
                ->and(Schema::hasTable('company_invitations'))->toBeFalse()
                ->and(Schema::hasColumn('users', 'is_super_admin'))->toBeFalse();

            foreach ($migrations as $migration) {
                $migration->up();
            }

            foreach ($cutover as $migration) {
                $migration->up();
            }

            expect(Schema::hasTable('companies'))->toBeTrue()
                ->and(Schema::hasTable('company_memberships'))->toBeTrue()
                ->and(Schema::hasTable('projects'))->toBeTrue()
                ->and(Schema::hasTable('project_skills'))->toBeTrue()
                ->and(Schema::hasTable('project_memberships'))->toBeTrue()
                ->and(Schema::hasTable('company_invitations'))->toBeTrue()
                ->and(Schema::hasColumn('users', 'is_super_admin'))->toBeTrue()
                ->and(Schema::hasIndex('users', 'users_email_normalized_unique'))->toBeTrue();
        });
    });
});
