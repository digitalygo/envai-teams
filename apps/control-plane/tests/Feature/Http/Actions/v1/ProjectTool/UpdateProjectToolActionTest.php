<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\ProjectTool;

describe('Update Project Tool endpoint', function (): void {
    it('updates description, parameters and timeout_seconds', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
            'description' => 'Old description.',
            'parameters' => ['type' => 'object', 'properties' => ['city' => ['type' => 'string']]],
            'timeout_seconds' => 120,
        ]);

        $response = $this->withToken($token)->putJson('/api/v1/tools/'.$tool->name, [
            'description' => 'New description.',
            'parameters' => ['type' => 'object', 'properties' => ['lat' => ['type' => 'number']]],
            'timeout_seconds' => 30,
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $tool->getKey())
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.kind', 'client')
            ->assertJsonPath('data.description', 'New description.')
            ->assertJsonPath('data.parameters.properties.lat.type', 'number')
            ->assertJsonPath('data.timeout_seconds', 30)
            ->assertJsonMissingPath('data.workspace_id')
            ->assertJsonMissingPath('data.user_id');

        $fresh = $tool->fresh();
        expect($fresh->description)->toBe('New description.')
            ->and($fresh->parameters['properties']['lat']['type'])->toBe('number')
            ->and($fresh->timeout_seconds)->toBe(30);
    });

    it('applies a partial update without touching the other fields', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
            'description' => 'Keep me.',
            'timeout_seconds' => 120,
        ]);

        $response = $this->withToken($token)->putJson('/api/v1/tools/'.$tool->name, [
            'timeout_seconds' => 300,
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.timeout_seconds', 300)
            ->assertJsonPath('data.description', 'Keep me.')
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.kind', 'client');

        $fresh = $tool->fresh();
        expect($fresh->timeout_seconds)->toBe(300)
            ->and($fresh->description)->toBe('Keep me.')
            ->and($fresh->name)->toBe('get_weather')
            ->and($fresh->kind)->toBe('client');
    });

    it('clears the description when a null description is sent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
            'description' => 'Remove me.',
        ]);

        $response = $this->withToken($token)->putJson('/api/v1/tools/'.$tool->name, [
            'description' => null,
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.description', null);

        expect($tool->fresh()->description)->toBeNull();
    });

    it('rejects changing the name', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($token)->putJson('/api/v1/tools/'.$tool->name, [
            'name' => 'get_forecast',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is prohibited.'])
            ->assertJsonMissingPath('data');

        expect($tool->fresh()->name)->toBe('get_weather');
    });

    it('rejects changing the kind', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($token)->putJson('/api/v1/tools/'.$tool->name, [
            'kind' => 'server',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.kind', ['The kind field is prohibited.'])
            ->assertJsonMissingPath('data');

        expect($tool->fresh()->kind)->toBe('client');
    });

    it('rejects parameters without the object type', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($token)->putJson('/api/v1/tools/'.$tool->name, [
            'parameters' => ['type' => 'array'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.parameters', ['The parameters.type must be object.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a timeout outside the allowed range', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($token)->putJson('/api/v1/tools/'.$tool->name, [
            'timeout_seconds' => 601,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.timeout_seconds', ['The timeout seconds field must not be greater than 600.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects workspace_id, project_id, created_by_user_id and user_id in the payload', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($token)->putJson('/api/v1/tools/'.$tool->name, [
            'timeout_seconds' => 30,
            'workspace_id' => 'wsp_doesnotexist',
            'project_id' => $project->getKey(),
            'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.workspace_id', ['The workspace id field is prohibited.'])
            ->assertJsonPath('error.details.project_id', ['The project id field is prohibited.'])
            ->assertJsonPath('error.details.created_by_user_id', ['The created by user id field is prohibited.'])
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.'])
            ->assertJsonMissingPath('data');
    });

    it('returns 404 for another project\'s identically-named tool without modifying it', function (): void {
        $owner = Project::factory()->create();
        $intruder = Project::factory()->create();
        $intruderToken = projectToken($intruder);
        $tool = ProjectTool::factory()->create([
            'project_id' => $owner->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($intruderToken)->putJson('/api/v1/tools/'.$tool->name, [
            'timeout_seconds' => 30,
        ]);

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');

        expect($tool->fresh()->timeout_seconds)->toBe(120);
    });

    it('returns 404 for a non-existent tool name', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->putJson('/api/v1/tools/does_not_exist', [
            'timeout_seconds' => 30,
        ]);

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

        $response = $this->putJson('/api/v1/tools/'.$tool->name, [
            'timeout_seconds' => 30,
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
