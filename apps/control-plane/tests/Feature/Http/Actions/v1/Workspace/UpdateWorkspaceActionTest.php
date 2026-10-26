<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\Workspace;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

function updateWorkspaceBearer(Project $project): string
{
    [, $token] = test()->projectKey($project);

    return $token;
}

describe('Update Workspace endpoint', function (): void {
    it('updates the workspace name', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Old name',
        ]);
        $token = updateWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->putJson("/api/v1/workspaces/{$workspace->getKey()}", ['name' => 'New name']);

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $workspace->getKey())
            ->assertJsonPath('data.name', 'New name');

        expect($workspace->fresh()->name)->toBe('New name');
    });

    it('updates the workspace metadata', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'metadata' => ['region' => 'eu'],
        ]);
        $token = updateWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->putJson("/api/v1/workspaces/{$workspace->getKey()}", ['metadata' => ['region' => 'us']]);

        $response
            ->assertOk()
            ->assertJsonPath('data.metadata', ['region' => 'us']);

        expect($workspace->fresh()->metadata)->toBe(['region' => 'us']);
    });

    it('rejects a payload without name or metadata', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $token = updateWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->putJson("/api/v1/workspaces/{$workspace->getKey()}", []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required when none of metadata are present.'])
            ->assertJsonPath('error.details.metadata', ['The metadata field is required when none of name are present.']);
    });

    it('rejects team_id, project_id, created_by_user_id and user_id in the payload', function (): void {
        $project = Project::factory()->create();
        $other = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $token = updateWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->putJson("/api/v1/workspaces/{$workspace->getKey()}", [
                'name' => 'New name',
                'team_id' => 'team_01ARZ3NDEKTSV4RRFFQ69G5FAV',
                'project_id' => $other->getKey(),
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

    it('returns 404 for a workspace of another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $otherProject->getKey()]);
        $token = updateWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->putJson("/api/v1/workspaces/{$workspace->getKey()}", ['name' => 'Hijacked']);

        $response->assertNotFound()->assertJsonPath('error.type', 'not_found');
        expect($workspace->fresh()->name)->not->toBe('Hijacked');
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $project = Project::factory()->create();
        $token = updateWorkspaceBearer($project);

        $response = $this->withHeader('Authorization', "Bearer {$token}")
            ->putJson('/api/v1/workspaces/wsp_doesnotexist', ['name' => 'New name']);

        $response->assertNotFound()->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->putJson("/api/v1/workspaces/{$workspace->getKey()}", ['name' => 'New name']);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
