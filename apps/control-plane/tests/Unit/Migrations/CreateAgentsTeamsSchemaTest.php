<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('agents and teams schema', function (): void {
    it('defaults agent definition jsonb and boolean columns at the database level', function (): void {
        $user = User::factory()->create();
        $id = AgentDefinition::prefix().'_'.(string) Str::ulid();

        DB::table('agent_definitions')->insert([
            'id' => $id,
            'user_id' => $user->getKey(),
            'name' => 'Defaulted agent',
            'system_prompt' => 'You are a defaulted agent.',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $agent = AgentDefinition::query()->findOrFail($id);

        expect($agent->mode)->toBe('subagent');
        expect($agent->tools_enabled)->toBe([]);
        expect($agent->external_tools_enabled)->toBe([]);
        expect($agent->permissions)->toBe([]);
        expect($agent->config)->toBe([]);
        expect($agent->can_write_knowledge)->toBeFalse();
        expect($agent->can_write_skills)->toBeFalse();
    });

    it('rejects an agent definition referencing a missing user', function (): void {
        expect(fn () => AgentDefinition::factory()->create([
            'user_id' => 'usr_doesnotexist',
        ]))->toThrow(QueryException::class);
    });

    it('enforces unique (user_id, name) on agent_definitions', function (): void {
        $user = User::factory()->create();
        AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Duplicate agent',
        ]);

        expect(fn () => AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Duplicate agent',
        ]))->toThrow(QueryException::class);
    });

    it('enforces unique (user_id, name) on teams', function (): void {
        $user = User::factory()->create();
        Team::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Duplicate team',
        ]);

        expect(fn () => Team::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Duplicate team',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a team whose orchestrator belongs to another user', function (): void {
        $owner = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $owner->getKey()]);
        $other = User::factory()->create();

        expect(function () use ($other, $agent): void {
            DB::beginTransaction();
            Team::factory()->create([
                'user_id' => $other->getKey(),
                'orchestrator_id' => $agent->getKey(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();

        expect(Team::query()->count())->toBe(0);
    });

    it('rejects a team referencing a missing orchestrator', function (): void {
        $user = User::factory()->create();

        expect(fn () => Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => 'agt_doesnotexist',
        ]))->toThrow(QueryException::class);
    });

    it('cascades team deletion when the orchestrator agent definition is deleted', function (): void {
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        $team = Team::factory()->create([
            'user_id' => $user->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);

        $agent->delete();

        expect(Team::query()->find($team->getKey()))->toBeNull();
    });

    it('rejects a team member whose agent definition belongs to another user', function (): void {
        $user = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $other = User::factory()->create();
        $foreignAgent = AgentDefinition::factory()->create(['user_id' => $other->getKey()]);

        expect(function () use ($team, $foreignAgent, $user): void {
            DB::beginTransaction();
            DB::table('team_agents')->insert([
                'team_id' => $team->getKey(),
                'user_id' => $user->getKey(),
                'agent_definition_id' => $foreignAgent->getKey(),
                'position' => 1,
                'created_at' => now(),
                'updated_at' => now(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();

        expect(DB::table('team_agents')->count())->toBe(0);
    });

    it('rejects a team member referencing a missing team', function (): void {
        $user = User::factory()->create();
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);

        expect(fn () => DB::table('team_agents')->insert([
            'team_id' => 'team_doesnotexist',
            'user_id' => $user->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]))->toThrow(QueryException::class);
    });

    it('enforces the composite primary key on team_agents', function (): void {
        $user = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(function () use ($team, $agent, $user): void {
            DB::beginTransaction();
            DB::table('team_agents')->insert([
                'team_id' => $team->getKey(),
                'user_id' => $user->getKey(),
                'agent_definition_id' => $agent->getKey(),
                'position' => 2,
                'created_at' => now(),
                'updated_at' => now(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();
    });

    it('enforces unique (team_id, position) on team_agents', function (): void {
        $user = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $first = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        $second = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $first->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(function () use ($team, $second, $user): void {
            DB::beginTransaction();
            DB::table('team_agents')->insert([
                'team_id' => $team->getKey(),
                'user_id' => $user->getKey(),
                'agent_definition_id' => $second->getKey(),
                'position' => 1,
                'created_at' => now(),
                'updated_at' => now(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();
    });

    it('cascades team_agents when the team is deleted', function (): void {
        $user = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $team->delete();

        expect(DB::table('team_agents')->count())->toBe(0);
    });

    it('cascades team_agents when the member agent definition is deleted', function (): void {
        $user = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $agent = AgentDefinition::factory()->create(['user_id' => $user->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'user_id' => $user->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $agent->delete();

        expect(DB::table('team_agents')->count())->toBe(0);
        expect(Team::query()->find($team->getKey()))->not->toBeNull();
    });

    it('rejects a chat referencing a team owned by another user', function (): void {
        $owner = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $owner->getKey()]);
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $other->getKey()]);

        expect(function () use ($team, $other, $workspace): void {
            DB::beginTransaction();
            Chat::factory()->create([
                'workspace_id' => $workspace->getKey(),
                'user_id' => $other->getKey(),
                'team_id' => $team->getKey(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();

        expect(Chat::query()->count())->toBe(0);
    });

    it('restricts team deletion while a chat references it', function (): void {
        $user = User::factory()->create();
        $team = Team::factory()->create(['user_id' => $user->getKey()]);
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
            'team_id' => $team->getKey(),
        ]);

        expect(function () use ($team): void {
            DB::beginTransaction();
            $team->delete();
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();

        expect(Team::query()->find($team->getKey()))->not->toBeNull();
    });

    it('allows team deletion when no chat references it', function (): void {
        $team = Team::factory()->create();

        $team->delete();

        expect(Team::query()->find($team->getKey()))->toBeNull();
    });
});
