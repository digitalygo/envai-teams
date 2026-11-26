<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\User;
use App\Models\Workspace;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

function indexWorkspaceBearer(Project $project): string
{
    [, $token] = test()->projectKey($project);

    return $token;
}

describe('Index Workspace endpoint', function (): void {
    it('lists only the workspaces of the authenticated project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $own = Workspace::factory()->create(['project_id' => $project->getKey()]);
        Workspace::factory()->create(['project_id' => $otherProject->getKey()]);
        $token = indexWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")->getJson('/api/v1/workspaces');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $own->getKey())
            ->assertJsonPath('data.0.project_id', $project->getKey());
    });

    it('never exposes another project workspace metadata or name in the list', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $own = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'My workspace',
        ]);
        $secret = 'sk-secret-do-not-leak';
        Workspace::factory()->create([
            'project_id' => $otherProject->getKey(),
            'name' => 'Secret workspace',
            'metadata' => ['api_key' => $secret],
        ]);
        $token = indexWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")->getJson('/api/v1/workspaces');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $own->getKey())
            ->assertJsonMissingPath('data.1')
            ->assertDontSee($secret)
            ->assertDontSee('Secret workspace');
    });

    it('returns workspaces ordered deterministically by created_at and id', function (): void {
        $project = Project::factory()->create();
        $first = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $third = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'created_at' => '2026-01-03 00:00:00',
        ]);
        $token = indexWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")->getJson('/api/v1/workspaces');

        $response
            ->assertOk()
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey())
            ->assertJsonPath('data.2.id', $third->getKey());
    });

    it('returns an empty collection when the project owns no workspaces', function (): void {
        $project = Project::factory()->create();
        $token = indexWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")->getJson('/api/v1/workspaces');

        $response->assertOk()->assertJsonCount(0, 'data');
    });

    it('requires an explicit project header for a human session', function (): void {
        $user = User::factory()->create();
        $this->actingAs($user);

        $response = $this->getJson('/api/v1/workspaces');

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.project_id', ['The X-Envai-Project-Id header is required.']);
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->getJson('/api/v1/workspaces');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
