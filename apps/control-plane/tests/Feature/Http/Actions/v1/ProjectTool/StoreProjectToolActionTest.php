<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\ProjectTool;

describe('Store Project Tool endpoint', function (): void {
    it('creates a client tool of the authenticated project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'description' => 'Fetch the weather for a city.',
            'parameters' => [
                'type' => 'object',
                'properties' => ['city' => ['type' => 'string']],
            ],
            'timeout_seconds' => 60,
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.kind', 'client')
            ->assertJsonPath('data.description', 'Fetch the weather for a city.')
            ->assertJsonPath('data.parameters.type', 'object')
            ->assertJsonPath('data.timeout_seconds', 60)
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

        expect($response->json('data.id'))->toStartWith('twl_');
        expect(ProjectTool::query()->where('project_id', $project->getKey())->count())->toBe(1);
    });

    it('applies the default timeout of 120 seconds when absent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'convert_currency',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.timeout_seconds', 120)
            ->assertJsonPath('data.kind', 'client')
            ->assertJsonPath('data.description', null);

        $tool = ProjectTool::query()->where('project_id', $project->getKey())->sole();
        expect($tool->timeout_seconds)->toBe(120);
    });

    it('accepts an explicit kind client', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_stock_price',
            'kind' => 'client',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.kind', 'client');
    });

    it('rejects a tool without a name', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a name that does not match the lowercase snake format', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'Get-Weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field format is invalid.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a name longer than 255 characters', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => str_repeat('n', 256),
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', [
                'The name field must not be greater than 255 characters.',
                'The name field format is invalid.',
            ])
            ->assertJsonMissingPath('data');
    });

    it('rejects a reserved tool name', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'delegate_task',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name is a reserved tool name.'])
            ->assertJsonMissingPath('data');

        expect(ProjectTool::query()->count())->toBe(0);
    });

    it('rejects the reserved set_chat_title tool name', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'set_chat_title',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name is a reserved tool name.'])
            ->assertJsonMissingPath('data');

        expect(ProjectTool::query()->count())->toBe(0);
    });

    it('rejects a reserved utility tool name', function (string $name): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => $name,
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name is a reserved tool name.'])
            ->assertJsonMissingPath('data');

        expect(ProjectTool::query()->count())->toBe(0);
    })->with(['cron', 'delete_file']);

    it('rejects a name already registered by the same user', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name has already been taken.'])
            ->assertJsonMissingPath('data');

        expect(ProjectTool::query()->where('project_id', $project->getKey())->count())->toBe(1);
    });

    it('allows the same name in a different project', function (): void {
        $first = Project::factory()->create();
        $second = Project::factory()->create();
        $token = projectToken($second);
        ProjectTool::factory()->create([
            'project_id' => $first->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonMissingPath('data.user_id');

        expect(ProjectTool::query()->where('name', 'get_weather')->count())->toBe(2);
    });

    it('rejects a kind other than client', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'kind' => 'server',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.kind', ['The selected kind is invalid.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects parameters without the object type', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'parameters' => ['type' => 'string'],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.parameters', ['The parameters.type must be object.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects parameters missing the type key', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'parameters' => ['properties' => []],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.parameters', ['The parameters.type must be object.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects tools without parameters', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.parameters', ['The parameters field is required.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a timeout below 1 second', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
            'timeout_seconds' => 0,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.timeout_seconds', ['The timeout seconds field must be at least 1.'])
            ->assertJsonMissingPath('data');
    });

    it('rejects a timeout above 600 seconds', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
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

        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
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

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->postJson('/api/v1/tools', [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
