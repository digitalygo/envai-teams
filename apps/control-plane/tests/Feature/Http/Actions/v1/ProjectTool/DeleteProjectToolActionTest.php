<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\ProjectTool;

describe('Delete Project Tool endpoint', function (): void {
    it('deletes a tool of the authenticated project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
            'description' => 'description-marker',
            'parameters' => ['api_token' => 'parameters-marker'],
        ]);

        $response = $this->withToken($token)->deleteJson('/api/v1/tools/'.$tool->name);

        $response->assertNoContent();

        expect(ProjectTool::query()->find($tool->getKey()))->toBeNull();
        expect(ProjectTool::query()->where('project_id', $project->getKey())->count())->toBe(0);

        $tombstone = ProjectTool::withTrashed()->findOrFail($tool->getKey());

        expect((string) $tombstone->name)->toBe('deleted-'.$tool->getKey())
            ->and($tombstone->description)->toBeNull()
            ->and($tombstone->parameters)->toBe([])
            ->and($tombstone->kind)->toBe('client')
            ->and($tombstone->timeout_seconds)->toBe(120)
            ->and($tombstone->project_id)->toBe($project->getKey())
            ->and($tombstone->created_by_user_id)->toBe($tool->created_by_user_id)
            ->and(json_encode($tombstone->getAttributes(), JSON_THROW_ON_ERROR))
            ->not->toContain('description-marker')
            ->not->toContain('parameters-marker');
    });

    it('returns 404 for another project\'s identically-named tool without deleting it', function (): void {
        $owner = Project::factory()->create();
        $intruder = Project::factory()->create();
        $intruderToken = projectToken($intruder);
        $tool = ProjectTool::factory()->create([
            'project_id' => $owner->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($intruderToken)->deleteJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect(ProjectTool::query()->find($tool->getKey()))->not->toBeNull();
    });

    it('returns 404 for a non-existent tool name', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->deleteJson('/api/v1/tools/does_not_exist');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->deleteJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
