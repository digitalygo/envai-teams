<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\ProjectTool;

function piiToolParameters(): array
{
    return [
        'type' => 'object',
        'properties' => [
            'name' => ['type' => 'string'],
            'limit' => ['type' => 'integer'],
            'rows' => ['type' => ['array', 'null'], 'items' => [
                'type' => 'object',
                'properties' => ['person' => ['type' => 'string']],
            ]],
        ],
    ];
}

describe('Project tool field-level PII policy', function (): void {
    it('persists policy separately from provider schema and keeps default none', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $policy = ['input' => ['/name' => 'required', '/limit' => 'none', '/rows/*/person' => 'optional'], 'output' => ['/response' => 'optional']];
        $response = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'pii_fixture',
            'parameters' => piiToolParameters(),
            'pii' => $policy,
        ])->assertCreated()
            ->assertJsonPath('data.pii.input./name', 'required')
            ->assertJsonPath('data.pii.input./limit', 'none')
            ->assertJsonPath('data.pii.output./response', 'optional')
            ->assertJsonMissingPath('data.parameters.pii');

        $tool = ProjectTool::query()->whereKey($response->json('data.id'))->sole();
        expect($tool->pii)->toEqual($policy)
            ->and($tool->parameters)->toEqual(piiToolParameters());

        $legacy = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'pii_default_fixture',
            'parameters' => ['type' => 'object'],
        ])->assertCreated();
        expect(json_decode($legacy->getContent())->data->pii)->toEqual((object) []);
    });

    it('preserves omitted policy on update and clears only an explicitly empty object', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'pii_update_fixture',
            'parameters' => piiToolParameters(),
            'pii' => ['input' => ['/name' => 'required']],
        ]);
        $path = '/api/v1/tools/'.$tool->name;
        $this->withToken($token)->putJson($path, ['description' => 'Keep policy'])
            ->assertOk()->assertJsonPath('data.pii.input./name', 'required');
        $this->withToken($token)->putJson($path, [
            'parameters' => ['type' => 'object', 'properties' => ['limit' => ['type' => 'integer']]],
        ])->assertStatus(422);
        expect($tool->fresh()->pii)->toBe(['input' => ['/name' => 'required']]);
        $cleared = $this->withToken($token)->putJson($path, ['pii' => (object) []])->assertOk();
        expect(json_decode($cleared->getContent())->data->pii)->toEqual((object) [])
            ->and($tool->fresh()->pii)->toBe([]);
    });

    it('persists canonical JSON objects for empty policy maps on create and update', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $created = $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'pii_empty_maps_fixture',
            'parameters' => piiToolParameters(),
            'pii' => ['input' => (object) [], 'output' => ['/response' => 'required']],
        ])->assertCreated();
        $tool = ProjectTool::query()->findOrFail($created->json('data.id'));
        $stored = json_decode($tool->getRawOriginal('pii'), false, 512, JSON_THROW_ON_ERROR);
        expect($stored)->toBeInstanceOf(stdClass::class)
            ->and($stored->input)->toEqual((object) [])
            ->and($stored->output->{'/response'})->toBe('required');
        $path = '/api/v1/tools/'.$tool->name;
        $this->withToken($token)->putJson($path, ['pii' => ['input' => ['/name' => 'required'], 'output' => (object) []]])->assertOk();
        $stored = json_decode($tool->fresh()->getRawOriginal('pii'), false, 512, JSON_THROW_ON_ERROR);
        expect($stored->input->{'/name'})->toBe('required')
            ->and($stored->output)->toEqual((object) []);
        $this->withToken($token)->putJson($path, ['pii' => (object) []])->assertOk();
        expect(json_decode($tool->fresh()->getRawOriginal('pii'), false, 512, JSON_THROW_ON_ERROR))->toEqual((object) []);
    });

    it('rejects invalid or ambiguous declarations without storing a tool', function (mixed $policy): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $this->withToken($token)->postJson('/api/v1/tools', [
            'name' => 'pii_bad_fixture',
            'parameters' => piiToolParameters(),
            'pii' => $policy,
        ])->assertStatus(422);
        expect(ProjectTool::query()->where('project_id', $project->getKey())->count())->toBe(0);
    })->with([
        'null' => [null],
        'unknown mode' => [['input' => ['/name' => 'sometimes']]],
        'unknown input field' => [['input' => ['/missing' => 'required']]],
        'invalid escape' => [['output' => ['/bad~2field' => 'required']]],
        'overlapping paths' => [['output' => ['/response' => 'none', '/response/name' => 'required']]],
        'unknown direction' => [['request' => ['/name' => 'required']]],
        'non-empty input list' => [['input' => ['required']]],
        'non-empty output list' => [['output' => ['required']]],
    ]);

    it('does not let another project change the registered policy', function (): void {
        $project = Project::factory()->create();
        $other = Project::factory()->create();
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'pii_scoped_fixture',
            'parameters' => piiToolParameters(),
            'pii' => ['input' => ['/name' => 'required']],
        ]);
        $this->withToken(projectToken($other))->putJson('/api/v1/tools/'.$tool->name, ['pii' => (object) []])->assertNotFound();
        expect($tool->fresh()->pii)->toBe(['input' => ['/name' => 'required']]);
    });
});
