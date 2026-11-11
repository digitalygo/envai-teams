<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\Team;
use App\Models\User;
use Database\Seeders\DatabaseSeeder;
use Database\Seeders\DemoFixtureSeeder;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

function runDemoSeederInLocal(): void
{
    app()->detectEnvironment(fn (): string => 'local');

    app(DemoFixtureSeeder::class)->run();
}

function demoFixtureCounts(): array
{
    return [
        'users' => User::query()->count(),
        'companies' => Company::query()->count(),
        'company_memberships' => CompanyMembership::query()->count(),
        'projects' => Project::query()->count(),
        'project_memberships' => ProjectMembership::query()->count(),
        'agents' => AgentDefinition::query()->count(),
        'teams' => Team::query()->count(),
        'team_agents' => DB::table('team_agents')->count(),
    ];
}

describe('demo fixture seeder', function (): void {
    it('does nothing outside the local environment', function (): void {
        app()->detectEnvironment(fn (): string => 'testing');

        app(DemoFixtureSeeder::class)->run();

        expect(demoFixtureCounts())->toBe([
            'users' => 0,
            'companies' => 0,
            'company_memberships' => 0,
            'projects' => 0,
            'project_memberships' => 0,
            'agents' => 0,
            'teams' => 0,
            'team_agents' => 0,
        ]);
    });

    it('creates demo identity, company, project and legacy team fixtures locally', function (): void {
        runDemoSeederInLocal();

        $user = User::query()->where('email', 'demo@envai.local')->sole();
        $company = Company::query()->sole();
        $project = Project::query()->sole();
        $membership = CompanyMembership::query()->sole();
        $team = Team::query()->sole();

        expect($user->name)->toBe('Envai Demo')
            ->and($company->name)->toBe('Envai Demo Company')
            ->and($company->created_by_user_id)->toBe($user->getKey())
            ->and($project->company_id)->toBe($company->getKey())
            ->and($project->name)->toBe('Demo Project')
            ->and($membership->company_id)->toBe($company->getKey())
            ->and($membership->user_id)->toBe($user->getKey())
            ->and($membership->role->value)->toBe('admin')
            ->and(ProjectMembership::query()->count())->toBe(0)
            ->and($team->project_id)->toBe($project->getKey())
            ->and($team->orchestrator_id)->not->toBeNull()
            ->and(AgentDefinition::query()->findOrFail($team->orchestrator_id)->mode)->toBe('primary')
            ->and(AgentDefinition::query()->where('project_id', $project->getKey())->count())->toBe(4)
            ->and(DB::table('team_agents')->where('team_id', $team->getKey())->count())->toBe(3)
            ->and(Schema::hasColumn('teams', 'project_id'))->toBeTrue()
            ->and(Schema::hasColumn('agent_definitions', 'project_id'))->toBeTrue()
            ->and(Schema::hasColumn('teams', 'user_id'))->toBeFalse()
            ->and(Schema::hasColumn('agent_definitions', 'user_id'))->toBeFalse();
    });

    it('is idempotent and preserves existing fixture edits', function (): void {
        runDemoSeederInLocal();

        $team = Team::query()->sole();
        $team->name = 'Edited demo team';
        $team->save();
        $ids = [
            'user' => User::query()->value('id'),
            'company' => Company::query()->value('id'),
            'project' => Project::query()->value('id'),
            'team' => Team::query()->value('id'),
        ];

        runDemoSeederInLocal();

        expect(demoFixtureCounts())->toBe([
            'users' => 1,
            'companies' => 1,
            'company_memberships' => 1,
            'projects' => 1,
            'project_memberships' => 0,
            'agents' => 4,
            'teams' => 1,
            'team_agents' => 3,
        ])
            ->and(User::query()->value('id'))->toBe($ids['user'])
            ->and(Company::query()->value('id'))->toBe($ids['company'])
            ->and(Project::query()->value('id'))->toBe($ids['project'])
            ->and(Team::query()->value('id'))->toBe($ids['team'])
            ->and(Team::query()->sole()->name)->toBe('Edited demo team')
            ->and(DB::table('team_agents')->count())->toBe(3);
    });

    it('keeps known credentials out of non-local database seeding', function (): void {
        app()->detectEnvironment(fn (): string => 'testing');

        $this->seed(DatabaseSeeder::class);

        expect(User::query()->count())->toBe(0)
            ->and(DB::table('models')->count())->toBe(0)
            ->and(DB::table('models_defaults')->count())->toBe(0);
    });

    it('runs the explicit catalog and demo seeders through DatabaseSeeder locally', function (): void {
        app()->detectEnvironment(fn (): string => 'local');

        $this->seed(DatabaseSeeder::class);

        expect(User::query()->where('email', 'demo@envai.local')->exists())->toBeTrue()
            ->and(DB::table('models')->count())->toBe(5)
            ->and(DB::table('models_defaults')->count())->toBe(2);
    });
});
