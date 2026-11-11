<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\Workspace;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

function storeWorkspaceBearer(Project $project): string
{
    [, $token] = test()->projectKey($project);

    return $token;
}

describe('Store Workspace endpoint', function (): void {
    it('creates a workspace in the authenticated project', function (): void {
        $project = Project::factory()->create();
        $token = storeWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->postJson('/api/v1/workspaces', ['name' => 'Product analytics']);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'Product analytics')
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.created_by_user_id', null)
            ->assertJsonPath('data.metadata', [])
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

        expect($response->json('data.id'))->toStartWith('wsp_');
        expect(Workspace::query()->where('project_id', $project->getKey())->count())->toBe(1);
    });

    it('stores metadata when provided', function (): void {
        $project = Project::factory()->create();
        $token = storeWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->postJson('/api/v1/workspaces', [
                'name' => 'Product analytics',
                'metadata' => ['region' => 'eu'],
            ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.metadata', ['region' => 'eu']);
    });

    it('rejects a missing name', function (): void {
        $project = Project::factory()->create();
        $token = storeWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->postJson('/api/v1/workspaces', []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.']);
    });

    it('rejects a name longer than 255 characters', function (): void {
        $project = Project::factory()->create();
        $token = storeWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->postJson('/api/v1/workspaces', ['name' => str_repeat('a', 256)]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field must not be greater than 255 characters.']);
    });

    it('rejects metadata that is not an array', function (): void {
        $project = Project::factory()->create();
        $token = storeWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->postJson('/api/v1/workspaces', [
                'name' => 'Product analytics',
                'metadata' => 'not-an-array',
            ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.metadata', ['The metadata field must be an array.']);
    });

    it('rejects team_id, project_id, created_by_user_id and user_id in the payload', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $token = storeWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->postJson('/api/v1/workspaces', [
                'name' => 'Product analytics',
                'team_id' => 'team_01ARZ3NDEKTSV4RRFFQ69G5FAV',
                'project_id' => $otherProject->getKey(),
                'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
                'user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.team_id', ['The team id field is prohibited.'])
            ->assertJsonPath('error.details.project_id', ['The project id field is prohibited.'])
            ->assertJsonPath('error.details.created_by_user_id', ['The created by user id field is prohibited.'])
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.'])
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->postJson('/api/v1/workspaces', ['name' => 'Product analytics']);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('rejects a bearer whose project header names another project', function (): void {
        $project = Project::factory()->create();
        $other = Project::factory()->create();
        $token = storeWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->withHeader('X-Envai-Project-Id', $other->getKey())
            ->postJson('/api/v1/workspaces', ['name' => 'Product analytics']);

        $response->assertForbidden()->assertJsonMissingPath('data');
        expect(Workspace::query()->count())->toBe(0);
    });
});
