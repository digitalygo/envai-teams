<?php

declare(strict_types=1);

use Database\Seeders\DatabaseSeeder;
use Database\Seeders\DemoTeamSeeder;
use Illuminate\Support\Facades\DB;

function demoTeamSeedTableCounts(): array
{
    return [
        'users' => DB::table('users')->count(),
        'companies' => DB::table('companies')->count(),
        'company_memberships' => DB::table('company_memberships')->count(),
        'projects' => DB::table('projects')->count(),
        'agent_definitions' => DB::table('agent_definitions')->count(),
        'teams' => DB::table('teams')->count(),
        'team_agents' => DB::table('team_agents')->count(),
    ];
}

function demoTeamSeedMigration(): object
{
    return require database_path('migrations/2026_08_23_000001_seed_default_team.php');
}

function runDemoTeamSeeder(): void
{
    (new DemoTeamSeeder)->run();
}

it('does not seed demo rows outside the local environment', function (string $environment): void {
    $this->app['env'] = $environment;

    $before = demoTeamSeedTableCounts();

    runDemoTeamSeeder();

    expect(demoTeamSeedTableCounts())->toBe($before)
        ->and(DB::table('users')->where('id', DemoTeamSeeder::USER_ID)->exists())->toBeFalse()
        ->and(DB::table('teams')->where('id', DemoTeamSeeder::TEAM_ID)->exists())->toBeFalse();
})->with(['production', 'staging', 'testing', 'build']);

it('seeds the project-aware demo fixture idempotently in the local environment', function (): void {
    $this->app['env'] = 'local';

    runDemoTeamSeeder();
    $first = demoTeamSeedTableCounts();

    runDemoTeamSeeder();

    expect($first)->toBe([
        'users' => 1,
        'companies' => 1,
        'company_memberships' => 1,
        'projects' => 1,
        'agent_definitions' => 4,
        'teams' => 1,
        'team_agents' => 3,
    ])->and(demoTeamSeedTableCounts())->toBe($first)
        ->and(DB::table('users')->where('id', DemoTeamSeeder::USER_ID)->value('email'))->toBe('demo@envai.local')
        ->and(DB::table('agent_definitions')->whereIn('id', [
            DemoTeamSeeder::ORCHESTRATOR_ID,
            DemoTeamSeeder::WIKI_AGENT_ID,
            DemoTeamSeeder::SKILLS_AGENT_ID,
            DemoTeamSeeder::RESEARCHER_ID,
        ])->count())->toBe(4)
        ->and(DB::table('teams')->where('id', DemoTeamSeeder::TEAM_ID)->value('name'))->toBe('Demo Team')
        ->and(DB::table('teams')->where('id', DemoTeamSeeder::TEAM_ID)->value('project_id'))->toBe(DB::table('projects')->value('id'))
        ->and(DB::table('team_agents')->where('team_id', DemoTeamSeeder::TEAM_ID)->count())->toBe(3);
});

it('preserves existing demo and unrelated project rows when the local seeder runs again', function (): void {
    $this->app['env'] = 'local';

    runDemoTeamSeeder();

    DB::table('teams')->where('id', DemoTeamSeeder::TEAM_ID)->update(['name' => 'Local Demo Renamed']);
    $projectId = DB::table('teams')->where('id', DemoTeamSeeder::TEAM_ID)->value('project_id');

    DB::table('teams')->insert([
        'id' => 'team_01M0SEED000000000000000099',
        'project_id' => $projectId,
        'created_by_user_id' => null,
        'name' => 'Unrelated Local Team',
        'description' => 'Preserve this row',
        'orchestrator_id' => DemoTeamSeeder::ORCHESTRATOR_ID,
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    runDemoTeamSeeder();

    expect(DB::table('teams')->where('id', DemoTeamSeeder::TEAM_ID)->value('name'))->toBe('Local Demo Renamed')
        ->and(DB::table('teams')->where('id', 'team_01M0SEED000000000000000099')->exists())->toBeTrue()
        ->and(DB::table('users')->count())->toBe(1)
        ->and(DB::table('companies')->count())->toBe(1)
        ->and(DB::table('projects')->count())->toBe(1)
        ->and(DB::table('agent_definitions')->count())->toBe(4)
        ->and(DB::table('teams')->count())->toBe(2)
        ->and(DB::table('team_agents')->count())->toBe(3);
});

it('keeps the historical demo migration inert in every environment', function (string $environment): void {
    $this->app['env'] = 'local';
    runDemoTeamSeeder();
    $populated = demoTeamSeedTableCounts();

    $this->app['env'] = $environment;
    $migration = demoTeamSeedMigration();
    $migration->up();

    expect(demoTeamSeedTableCounts())->toBe($populated);

    $migration->down();

    expect(demoTeamSeedTableCounts())->toBe($populated)
        ->and(DB::table('users')->where('id', DemoTeamSeeder::USER_ID)->exists())->toBeTrue()
        ->and(DB::table('teams')->where('id', DemoTeamSeeder::TEAM_ID)->exists())->toBeTrue()
        ->and(DB::table('team_agents')->where('team_id', DemoTeamSeeder::TEAM_ID)->count())->toBe(3);
})->with(['local', 'production', 'staging', 'testing', 'build']);

it('does not insert demo rows through the historical migration on an empty database', function (string $environment): void {
    $this->app['env'] = $environment;
    $migration = demoTeamSeedMigration();

    $migration->up();
    $migration->down();

    expect(demoTeamSeedTableCounts())->toBe([
        'users' => 0,
        'companies' => 0,
        'company_memberships' => 0,
        'projects' => 0,
        'agent_definitions' => 0,
        'teams' => 0,
        'team_agents' => 0,
    ]);
})->with(['local', 'production', 'staging', 'testing', 'build']);

it('keeps the default database seeder local-only', function (string $environment, int $expectedUsers): void {
    $this->app['env'] = $environment;

    (new DatabaseSeeder)->run();

    expect(DB::table('users')->count())->toBe($expectedUsers);

    if ($expectedUsers === 1) {
        expect(DB::table('users')->value('email'))->toBe('demo@envai.local')
            ->and(DB::table('companies')->count())->toBe(1)
            ->and(DB::table('projects')->count())->toBe(1)
            ->and(DB::table('teams')->count())->toBe(1);
    }
})->with([
    'local' => ['local', 1],
    'production' => ['production', 0],
    'staging' => ['staging', 0],
    'testing' => ['testing', 0],
    'build' => ['build', 0],
]);
