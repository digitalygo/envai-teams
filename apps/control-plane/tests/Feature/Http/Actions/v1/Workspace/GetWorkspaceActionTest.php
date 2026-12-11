<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\Workspace;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

function workspaceBearer(Project $project): string
{
    [, $token] = test()->projectKey($project);

    return $token;
}

describe('Get Workspace endpoint', function (): void {
    it('returns a workspace of the authenticated project', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Product analytics',
            'metadata' => ['region' => 'eu'],
        ]);
        $token = workspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}");

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $workspace->getKey())
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.name', 'Product analytics')
            ->assertJsonPath('data.metadata', ['region' => 'eu'])
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'project_id',
                    'created_by_user_id',
                    'name',
                    'metadata',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('returns 404 for a workspace of another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $otherProject->getKey()]);
        $token = workspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('never exposes another project workspace metadata and name on get', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $secret = 'sk-secret-do-not-leak';
        $workspace = Workspace::factory()->create([
            'project_id' => $otherProject->getKey(),
            'name' => 'Secret workspace',
            'metadata' => ['api_key' => $secret],
        ]);
        $token = workspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}");

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data')
            ->assertDontSee($secret)
            ->assertDontSee('Secret workspace');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $project = Project::factory()->create();
        $token = workspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->getJson('/api/v1/workspaces/wsp_doesnotexist');

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects a workspace route id with a foreign chat_ prefix', function (): void {
        $project = Project::factory()->create();
        $token = workspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->getJson('/api/v1/workspaces/cht_'.Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('rejects a workspace route id with a wrong prefix', function (): void {
        $project = Project::factory()->create();
        $token = workspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->getJson('/api/v1/workspaces/usr_'.Str::ulid());

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->getJson("/api/v1/workspaces/{$workspace->getKey()}");

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
