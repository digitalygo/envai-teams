<?php

declare(strict_types=1);

use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

function legacySeedMigration(string $file): object
{
    return require database_path('migrations/'.$file);
}

describe('seed migration remediation', function (): void {
    it('leaves catalog and demo tables empty after schema migrations', function (): void {
        expect(DB::table('models')->count())->toBe(0)
            ->and(DB::table('models_defaults')->count())->toBe(0)
            ->and(DB::table('users')->count())->toBe(0)
            ->and(DB::table('agent_definitions')->count())->toBe(0)
            ->and(DB::table('teams')->count())->toBe(0)
            ->and(DB::table('team_agents')->count())->toBe(0);
    });

    it('runs the legacy seed migrations as no-ops', function (): void {
        $teamSeed = legacySeedMigration('2026_08_23_000001_seed_default_team.php');
        $modelSeed = legacySeedMigration('2026_08_23_000002_seed_models.php');

        $teamSeed->up();
        $modelSeed->up();
        $teamSeed->down();
        $modelSeed->down();

        expect(DB::table('models')->count())->toBe(0)
            ->and(DB::table('models_defaults')->count())->toBe(0)
            ->and(DB::table('users')->count())->toBe(0)
            ->and(DB::table('agent_definitions')->count())->toBe(0)
            ->and(DB::table('teams')->count())->toBe(0)
            ->and(DB::table('team_agents')->count())->toBe(0);
    });

    it('keeps historical model DDL without catalog or default DML', function (): void {
        $models = file_get_contents(database_path('migrations/2026_08_11_000005_create_models_table.php'));
        $defaults = file_get_contents(database_path('migrations/2026_08_11_000006_create_models_defaults_table.php'));

        expect($models)->toContain("Schema::create('models'")
            ->and($models)->not->toContain('DB::table')
            ->and($defaults)->toContain("Schema::create('models_defaults'")
            ->and($defaults)->not->toContain('DB::table')
            ->and(Schema::hasTable('models'))->toBeTrue()
            ->and(Schema::hasTable('models_defaults'))->toBeTrue();
    });

    it('removes DML from every legacy catalog and demo seed migration', function (string $file): void {
        $source = file_get_contents(database_path('migrations/'.$file));

        expect($source)->not->toContain('DB::table')
            ->and($source)->not->toContain('->insert(')
            ->and($source)->not->toContain('->update(')
            ->and($source)->not->toContain('->delete(');
    })->with([
        '2026_08_23_000001_seed_default_team.php',
        '2026_08_23_000002_seed_models.php',
        '2026_08_11_000005_create_models_table.php',
        '2026_08_11_000006_create_models_defaults_table.php',
    ]);
});
