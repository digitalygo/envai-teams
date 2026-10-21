<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Project;
use App\Models\User;

describe('Index Agent endpoint', function (): void {
    it('lists only the agents of the authenticated project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $own = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'My agent',
            'system_prompt' => 'You are mine.',
        ]);
        AgentDefinition::factory()->create([
            'project_id' => $otherProject->getKey(),
            'name' => 'Secret agent',
            'system_prompt' => 'You are secret.',
        ]);

        $response = $this->withToken($token)->getJson('/api/v1/agents');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $own->getKey())
            ->assertJsonPath('data.0.project_id', $project->getKey())
            ->assertDontSee('Secret agent');
    });

    it('returns agents ordered deterministically by created_at and id', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $first = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $third = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-03 00:00:00',
        ]);

        $response = $this->withToken($token)->getJson('/api/v1/agents');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.2.id', $third->getKey());
    });

    it('returns an empty collection when the project owns no agents', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/agents');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data');
    });

    it('requires an explicit project header for a human session', function (): void {
        $this->actingAs(User::factory()->create());

        $response = $this->getJson('/api/v1/agents');

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.project_id', ['The X-Envai-Project-Id header is required.']);
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->getJson('/api/v1/agents');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
