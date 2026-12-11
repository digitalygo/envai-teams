<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\ProjectTool;

describe('Get Project Tool endpoint', function (): void {
    it('returns a tool addressed by name for the authenticated project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
            'description' => 'Fetch the weather for a city.',
            'timeout_seconds' => 45,
        ]);

        $response = $this->withToken($token)->getJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $tool->getKey())
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.kind', 'client')
            ->assertJsonPath('data.description', 'Fetch the weather for a city.')
            ->assertJsonPath('data.parameters.type', 'object')
            ->assertJsonPath('data.timeout_seconds', 45)
            ->assertJsonMissingPath('data.workspace_id')
            ->assertJsonMissingPath('data.user_id')
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'name',
                    'kind',
                    'description',
                    'parameters',
                    'timeout_seconds',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('returns 404 for another project\'s identically-named tool without leaking it', function (): void {
        $owner = Project::factory()->create();
        $intruder = Project::factory()->create();
        $intruderToken = projectToken($intruder);
        $tool = ProjectTool::factory()->create([
            'project_id' => $owner->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($intruderToken)->getJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');

        expect(ProjectTool::query()->find($tool->getKey()))->not->toBeNull();
    });

    it('resolves distinct tools by name within the project scope', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $first = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);
        $second = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_stock_price',
        ]);

        $this->withToken($token)->getJson('/api/v1/tools/'.$first->name)
            ->assertOk()
            ->assertJsonPath('data.id', $first->getKey());

        $this->withToken($token)->getJson('/api/v1/tools/'.$second->name)
            ->assertOk()
            ->assertJsonPath('data.id', $second->getKey());
    });

    it('returns 404 for a non-existent tool name', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/tools/does_not_exist');

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->getJson('/api/v1/tools/'.$tool->name);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
