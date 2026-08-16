<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\AgentDefinition;
use App\Models\Team;
use App\Models\User;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\App;
use Illuminate\Support\Facades\DB;

final class DevTeamDefault extends Command
{
    protected $signature = 'dev:team-default';

    protected $description = 'Create the platform default team with one orchestrator and two subagents. Local and testing environments only.';

    public function handle(): int
    {
        if (! App::environment(['local', 'testing'])) {
            $this->error('This command can only run in the local or testing environment.');

            return self::FAILURE;
        }

        [$team, $orchestrator, $researcher, $coder] = DB::transaction(function (): array {
            $user = $this->findOrCreatePlatformUser();
            $orchestrator = $this->findOrCreateAgent($user, 'orchestrator', 'primary', 'Coordinates the team and delegates tasks to the subagents.');
            $researcher = $this->findOrCreateAgent($user, 'researcher', 'subagent', 'Researches topics and reports findings to the orchestrator.');
            $coder = $this->findOrCreateAgent($user, 'coder', 'subagent', 'Implements code changes and reports results to the orchestrator.');
            $team = $this->findOrCreateTeam($user, $orchestrator);
            $this->ensureMembers($team, $user, $researcher, $coder);

            return [$team, $orchestrator, $researcher, $coder];
        });

        if ($team->wasRecentlyCreated) {
            $this->info('Platform default team created.');
        } else {
            $this->info('Platform default team already exists.');
        }

        $this->table(['field', 'value'], [
            ['team id', $team->getKey()],
            ['team name', $team->name],
            ['alias', (string) config('envai.default_team_alias')],
            ['orchestrator id', $orchestrator->getKey()],
            ['orchestrator name', $orchestrator->name],
            ['researcher id', $researcher->getKey()],
            ['researcher name', $researcher->name],
            ['coder id', $coder->getKey()],
            ['coder name', $coder->name],
        ]);

        return self::SUCCESS;
    }

    private function findOrCreatePlatformUser(): User
    {
        $user = User::query()->where('email', 'platform-default@example.com')->first();

        if ($user !== null) {
            return $user;
        }

        return User::factory()->create([
            'name' => 'Platform default',
            'email' => 'platform-default@example.com',
        ]);
    }

    private function findOrCreateAgent(User $user, string $name, string $mode, string $systemPrompt): AgentDefinition
    {
        $agent = AgentDefinition::query()
            ->where('user_id', $user->getKey())
            ->where('name', $name)
            ->first();

        if ($agent !== null) {
            return $agent;
        }

        $agent = new AgentDefinition([
            'name' => $name,
            'mode' => $mode,
            'system_prompt' => $systemPrompt,
        ]);
        $agent->owner()->associate($user);
        $agent->save();

        return $agent;
    }

    private function findOrCreateTeam(User $user, AgentDefinition $orchestrator): Team
    {
        $team = Team::query()
            ->where('user_id', $user->getKey())
            ->where('name', (string) config('envai.default_team.display_name'))
            ->first();

        if ($team !== null) {
            return $team;
        }

        $team = new Team([
            'name' => (string) config('envai.default_team.display_name'),
            'description' => 'Default team for local and testing.',
        ]);
        $team->forceFill(['orchestrator_id' => $orchestrator->getKey()]);
        $team->owner()->associate($user);
        $team->save();

        return $team;
    }

    private function ensureMembers(Team $team, User $user, AgentDefinition $researcher, AgentDefinition $coder): void
    {
        $now = now();

        foreach ([
            ['agent' => $researcher, 'position' => 0],
            ['agent' => $coder, 'position' => 1],
        ] as $member) {
            $exists = DB::table('team_agents')
                ->where('team_id', $team->getKey())
                ->where('agent_definition_id', $member['agent']->getKey())
                ->exists();

            if ($exists) {
                continue;
            }

            DB::table('team_agents')->insert([
                'team_id' => $team->getKey(),
                'user_id' => $user->getKey(),
                'agent_definition_id' => $member['agent']->getKey(),
                'position' => $member['position'],
                'role' => 'leaf',
                'created_at' => $now,
                'updated_at' => $now,
            ]);
        }
    }
}
