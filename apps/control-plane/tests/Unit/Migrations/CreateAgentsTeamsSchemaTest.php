<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\Project;
use App\Models\Team;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('agents and teams schema', function (): void {
    it('defaults agent definition jsonb and boolean columns at the database level', function (): void {
        $project = Project::factory()->create();
        $id = AgentDefinition::prefix().'_'.(string) Str::ulid();

        DB::table('agent_definitions')->insert([
            'id' => $id,
            'project_id' => $project->getKey(),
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

    it('rejects an agent definition referencing a missing project', function (): void {
        expect(fn () => AgentDefinition::factory()->create([
            'project_id' => 'prj_doesnotexist',
        ]))->toThrow(QueryException::class);
    });

    it('enforces unique (project_id, name) on agent_definitions', function (): void {
        $project = Project::factory()->create();
        AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Duplicate agent',
        ]);

        expect(fn () => AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Duplicate agent',
        ]))->toThrow(QueryException::class);
    });

    it('enforces unique (project_id, name) on teams', function (): void {
        $project = Project::factory()->create();
        Team::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Duplicate team',
        ]);

        expect(fn () => Team::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Duplicate team',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a team whose orchestrator belongs to another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $otherProject->getKey()]);

        expect(function () use ($project, $agent): void {
            DB::beginTransaction();
            Team::factory()->create([
                'project_id' => $project->getKey(),
                'orchestrator_id' => $agent->getKey(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();

        expect(Team::query()->count())->toBe(0);
    });

    it('rejects a team referencing a missing orchestrator', function (): void {
        $project = Project::factory()->create();

        expect(fn () => Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => 'agt_doesnotexist',
        ]))->toThrow(QueryException::class);
    });

    it('restricts hard deletion of an orchestrator referenced by a team', function (): void {
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);

        expect(function () use ($agent): void {
            DB::beginTransaction();

            try {
                $agent->forceDelete();
            } finally {
                DB::rollBack();
            }
        })->toThrow(QueryException::class);

        expect(Team::query()->find($team->getKey()))->not->toBeNull();
    });

    it('rejects a team member whose agent definition belongs to another project', function (): void {
        $project = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $otherProject = Project::factory()->create();
        $foreignAgent = AgentDefinition::factory()->create(['project_id' => $otherProject->getKey()]);

        expect(function () use ($team, $foreignAgent, $project): void {
            DB::beginTransaction();
            DB::table('team_agents')->insert([
                'team_id' => $team->getKey(),
                'project_id' => $project->getKey(),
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
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        expect(fn () => DB::table('team_agents')->insert([
            'team_id' => 'team_doesnotexist',
            'project_id' => $project->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]))->toThrow(QueryException::class);
    });

    it('enforces the composite primary key on team_agents', function (): void {
        $project = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(function () use ($team, $agent, $project): void {
            DB::beginTransaction();
            DB::table('team_agents')->insert([
                'team_id' => $team->getKey(),
                'project_id' => $project->getKey(),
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
        $project = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $first = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $second = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $first->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(function () use ($team, $second, $project): void {
            DB::beginTransaction();
            DB::table('team_agents')->insert([
                'team_id' => $team->getKey(),
                'project_id' => $project->getKey(),
                'agent_definition_id' => $second->getKey(),
                'position' => 1,
                'created_at' => now(),
                'updated_at' => now(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();
    });

    it('removes team_agents when the team row is removed by the delete action', function (): void {
        $project = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        DB::table('team_agents')->where('team_id', $team->getKey())->delete();
        $team->delete();

        expect(DB::table('team_agents')->count())->toBe(0);
    });

    it('removes team_agents when the member agent row is removed by the delete action', function (): void {
        $project = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        DB::table('team_agents')->insert([
            'team_id' => $team->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $agent->getKey(),
            'position' => 1,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        DB::table('team_agents')->where('agent_definition_id', $agent->getKey())->delete();
        $agent->delete();

        expect(DB::table('team_agents')->count())->toBe(0);
        expect(Team::query()->find($team->getKey()))->not->toBeNull();
    });

    it('rejects a chat referencing a team of another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $otherProject->getKey()]);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        expect(function () use ($team, $workspace, $project): void {
            DB::beginTransaction();
            Chat::factory()->create([
                'workspace_id' => $workspace->getKey(),
                'project_id' => $project->getKey(),
                'team_id' => $team->getKey(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();

        expect(Chat::query()->count())->toBe(0);
    });

    it('restricts hard deletion of a team while a chat references it', function (): void {
        $project = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);

        expect(function () use ($team): void {
            DB::beginTransaction();

            try {
                $team->forceDelete();
            } finally {
                DB::rollBack();
            }
        })->toThrow(QueryException::class);

        expect(Team::query()->find($team->getKey()))->not->toBeNull();
    });

    it('soft deletes a team when no chat references it', function (): void {
        $team = Team::factory()->create();

        $team->delete();

        expect(Team::query()->find($team->getKey()))->toBeNull();
        expect(Team::withTrashed()->find($team->getKey()))->not->toBeNull();
    });
});
