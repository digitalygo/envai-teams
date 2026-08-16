<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Team;
use App\Models\User;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;

beforeEach(function (): void {
    app()->detectEnvironment(fn () => 'testing');
});

afterEach(function (): void {
    app()->detectEnvironment(fn () => 'testing');
});

describe('DevTeamDefault command', function (): void {
    it('refuses to run outside the local or testing environment', function (): void {
        app()->detectEnvironment(fn () => 'production');

        $this->artisan('dev:team-default')
            ->expectsOutput('This command can only run in the local or testing environment.')
            ->assertExitCode(1);

        expect(User::query()->count())->toBe(0);
        expect(AgentDefinition::query()->count())->toBe(0);
        expect(Team::query()->count())->toBe(0);
        expect(DB::table('team_agents')->count())->toBe(0);
    });

    it('creates the platform user, agents and default team on first run', function (): void {
        $exitCode = Artisan::call('dev:team-default');

        expect($exitCode)->toBe(0);
        expect(User::query()->count())->toBe(1);

        $user = User::query()->firstOrFail();
        expect($user->email)->toBe('platform-default@example.com');
        expect($user->name)->toBe('Platform default');

        expect(AgentDefinition::query()->count())->toBe(3);
        expect(AgentDefinition::query()->where('user_id', $user->getKey())->pluck('name')->sort()->values()->all())
            ->toBe(['coder', 'orchestrator', 'researcher']);

        $orchestrator = AgentDefinition::query()->where('name', 'orchestrator')->firstOrFail();
        $researcher = AgentDefinition::query()->where('name', 'researcher')->firstOrFail();
        $coder = AgentDefinition::query()->where('name', 'coder')->firstOrFail();

        expect($orchestrator->mode)->toBe('primary');
        expect($researcher->mode)->toBe('subagent');
        expect($coder->mode)->toBe('subagent');
        expect($orchestrator->system_prompt)->not->toBeEmpty();
        expect($researcher->system_prompt)->not->toBeEmpty();
        expect($coder->system_prompt)->not->toBeEmpty();

        $team = Team::query()->firstOrFail();
        expect($team->name)->toBe('Envai default team');
        expect($team->description)->not->toBeNull();
        expect($team->user_id)->toBe($user->getKey());
        expect($team->orchestrator_id)->toBe($orchestrator->getKey());

        $members = DB::table('team_agents')->orderBy('position')->get();
        expect($members)->toHaveCount(2);
        expect($members[0]->position)->toBe(0);
        expect($members[1]->position)->toBe(1);
        expect($members[0]->agent_definition_id)->toBe($researcher->getKey());
        expect($members[1]->agent_definition_id)->toBe($coder->getKey());
        expect($members->pluck('role')->all())->toBe(['leaf', 'leaf']);
    });

    it('is idempotent on re-run and reports the existing team', function (): void {
        Artisan::call('dev:team-default');

        $team = Team::query()->firstOrFail();
        $agentIds = AgentDefinition::query()->orderBy('id')->pluck('id')->all();
        $memberAgentIds = DB::table('team_agents')->orderBy('position')->pluck('agent_definition_id')->all();

        $exitCode = Artisan::call('dev:team-default');

        expect($exitCode)->toBe(0);
        expect(User::query()->count())->toBe(1);
        expect(AgentDefinition::query()->count())->toBe(3);
        expect(Team::query()->count())->toBe(1);
        expect(DB::table('team_agents')->count())->toBe(2);
        expect(Team::query()->firstOrFail()->getKey())->toBe($team->getKey());
        expect(AgentDefinition::query()->orderBy('id')->pluck('id')->all())->toBe($agentIds);
        expect(DB::table('team_agents')->orderBy('position')->pluck('agent_definition_id')->all())
            ->toBe($memberAgentIds);

        $output = Artisan::output();
        expect($output)->toContain('Platform default team already exists.');
        expect($output)->toContain($team->getKey());
    });

    it('prints the team id, alias, orchestrator id and subagent ids', function (): void {
        Artisan::call('dev:team-default');

        $team = Team::query()->firstOrFail();
        $orchestrator = AgentDefinition::query()->where('name', 'orchestrator')->firstOrFail();
        $researcher = AgentDefinition::query()->where('name', 'researcher')->firstOrFail();
        $coder = AgentDefinition::query()->where('name', 'coder')->firstOrFail();

        $output = Artisan::output();

        expect($output)->toContain($team->getKey());
        expect($output)->toContain('envai-team-default');
        expect($output)->toContain($orchestrator->getKey());
        expect($output)->toContain($researcher->getKey());
        expect($output)->toContain($coder->getKey());
    });
});
