<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Project;
use App\Models\Team;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('Get Team endpoint', function (): void {
    it('returns a team of the authenticated project with members ordered by position', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
            'name' => 'Orchestrator',
        ]);
        $first = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Researcher',
        ]);
        $second = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Writer',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Support team',
            'description' => 'Handles support tickets',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            ['team_id' => $team->getKey(), 'project_id' => $project->getKey(), 'agent_definition_id' => $first->getKey(), 'position' => 1, 'role' => 'writer', 'created_at' => now(), 'updated_at' => now()],
            ['team_id' => $team->getKey(), 'project_id' => $project->getKey(), 'agent_definition_id' => $second->getKey(), 'position' => 0, 'role' => null, 'created_at' => now(), 'updated_at' => now()],
        ]);

        $response = $this->withToken($token)->getJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $team->getKey())
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.name', 'Support team')
            ->assertJsonPath('data.description', 'Handles support tickets')
            ->assertJsonPath('data.orchestrator_id', $orchestrator->getKey())
            ->assertJsonCount(2, 'data.members')
            ->assertJsonPath('data.members.0.agent_definition_id', $second->getKey())
            ->assertJsonPath('data.members.0.position', 0)
            ->assertJsonPath('data.members.0.name', 'Writer')
            ->assertJsonPath('data.members.1.agent_definition_id', $first->getKey())
            ->assertJsonPath('data.members.1.position', 1)
            ->assertJsonPath('data.members.1.role', 'writer')
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'project_id',
                    'name',
                    'description',
                    'orchestrator_id',
                    'members',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('returns 404 for a team of another project', function (): void {
        $owner = Project::factory()->create();
        $intruder = Project::factory()->create();
        $intruderToken = projectToken($intruder);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $owner->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $owner->getKey(),
            'name' => 'Secret team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->withToken($intruderToken)->getJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data')
            ->assertDontSee('Secret team');
    });

    it('returns 404 for a non-existent team', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/teams/team_doesnotexist');

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects a team route id with a foreign prefix', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/teams/agt_'.Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->getJson("/api/v1/teams/{$team->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
