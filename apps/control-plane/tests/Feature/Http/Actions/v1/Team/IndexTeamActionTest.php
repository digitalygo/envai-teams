<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Project;
use App\Models\Team;
use Illuminate\Support\Facades\DB;

describe('Index Team endpoint', function (): void {
    it('lists only the teams of the authenticated project with members included', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $other = Project::factory()->create();
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $member = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Researcher',
        ]);
        $own = Team::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'My team',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $foreignOrchestrator = AgentDefinition::factory()->create([
            'project_id' => $other->getKey(),
            'mode' => 'primary',
        ]);
        Team::factory()->create([
            'project_id' => $other->getKey(),
            'name' => 'Secret team',
            'orchestrator_id' => $foreignOrchestrator->getKey(),
        ]);
        DB::table('team_agents')->insert([
            'team_id' => $own->getKey(),
            'project_id' => $project->getKey(),
            'agent_definition_id' => $member->getKey(),
            'position' => 0,
            'role' => 'research',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        $response = $this->withToken($token)->getJson('/api/v1/teams');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $own->getKey())
            ->assertJsonPath('data.0.project_id', $project->getKey())
            ->assertJsonPath('data.0.members.0.agent_definition_id', $member->getKey())
            ->assertJsonPath('data.0.members.0.position', 0)
            ->assertDontSee('Secret team');
    });

    it('returns teams ordered deterministically by created_at and id', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $orchestrator = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        $first = Team::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-01 00:00:00',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $second = Team::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-02 00:00:00',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);
        $third = Team::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-03 00:00:00',
            'orchestrator_id' => $orchestrator->getKey(),
        ]);

        $response = $this->withToken($token)->getJson('/api/v1/teams');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.2.id', $third->getKey());
    });

    it('returns an empty collection when the user owns no teams', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/teams');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->getJson('/api/v1/teams');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
