<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\LlmModel;
use App\Models\Project;
use App\Models\Team;
use Illuminate\Support\Str;

describe('Update Agent endpoint', function (): void {
    it('updates the agent name and leaves other fields untouched', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Old name',
            'mode' => 'subagent',
            'config' => ['temperature' => 0.5],
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", ['name' => 'New name']);

        $response
            ->assertOk()
            ->assertJsonPath('data.id', $agent->getKey())
            ->assertJsonPath('data.name', 'New name');

        $fresh = $agent->fresh();
        expect($fresh->name)->toBe('New name');
        expect($fresh->mode)->toBe('subagent');
        expect($fresh->config)->toBe(['temperature' => 0.5]);
    });

    it('replaces config and booleans when provided', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'config' => ['temperature' => 0.5],
            'can_write_knowledge' => false,
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'config' => ['top_p' => 0.9],
            'can_write_knowledge' => true,
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.config', ['top_p' => 0.9])
            ->assertJsonPath('data.can_write_knowledge', true);

        expect($agent->fresh()->config)->toBe(['top_p' => 0.9]);
    });

    it('clears tools_enabled when an empty array is sent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'tools_enabled' => [['name' => 'web_search']],
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", ['tools_enabled' => []]);

        $response
            ->assertOk()
            ->assertJsonPath('data.tools_enabled', []);

        expect($agent->fresh()->tools_enabled)->toBe([]);
    });

    it('accepts an available catalog model and a deprecated one', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $available = LlmModel::factory()->create();
        $deprecated = LlmModel::factory()->deprecated()->create();

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'model' => $available->getKey(),
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.model', $available->getKey());

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'model' => $deprecated->getKey(),
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.model', $deprecated->getKey());
    });

    it('rejects a model past its sunset date', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $removed = LlmModel::factory()->removed()->create();

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'model' => $removed->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model', ['The selected model is not available in the catalog.']);
    });

    it('rejects a decisions only model', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $decisions = LlmModel::factory()->create([
            'architecture' => ['output_modalities' => ['decisions']],
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'model' => $decisions->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model', ['The selected model is not available in the catalog.']);
    });

    it('rejects explicit null for each non-nullable field', function (string $field): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            $field => null,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors($field, 'error.details')
            ->assertJsonMissingPath('data');
    })->with([
        'name' => ['name'],
        'system_prompt' => ['system_prompt'],
        'mode' => ['mode'],
        'tools_enabled' => ['tools_enabled'],
        'external_tools_enabled' => ['external_tools_enabled'],
        'permissions' => ['permissions'],
        'config' => ['config'],
        'can_write_knowledge' => ['can_write_knowledge'],
        'can_write_skills' => ['can_write_skills'],
    ]);

    it('clears description and model with explicit null', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'description' => 'Old description',
            'model' => 'anthropic/claude-sonnet-4-5',
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'description' => null,
            'model' => null,
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.description', null)
            ->assertJsonPath('data.model', null);

        expect($agent->fresh()->description)->toBeNull()
            ->and($agent->fresh()->model)->toBeNull();
    });

    it('rejects a payload with no updatable fields', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect($response->json('error.details.name.0'))->toContain('required when none of');
    });

    it('rejects a duplicate name in the same project and keeps the current name', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Current name',
        ]);
        AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Taken name',
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'name' => 'Taken name',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name has already been taken.']);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'name' => 'Current name',
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.name', 'Current name');
    });

    it('allows a name already used by another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        AgentDefinition::factory()->create([
            'project_id' => $otherProject->getKey(),
            'name' => 'Shared name',
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'name' => 'Shared name',
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.name', 'Shared name');
    });

    it('rejects changing an in-use primary orchestrator to subagent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);
        Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'mode' => 'subagent',
        ]);

        $response
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict')
            ->assertJsonMissingPath('data');

        expect($agent->fresh()->mode)->toBe('primary');
    });

    it('allows changing a primary agent that does not orchestrate a team to subagent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'mode' => 'primary',
        ]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'mode' => 'subagent',
        ]);

        $response->assertOk()->assertJsonPath('data.mode', 'subagent');

        expect($agent->fresh()->mode)->toBe('subagent');
    });

    it('rejects config containing max_tokens at any nesting depth', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'config' => ['sampling' => ['limits' => ['max_tokens' => 1024]]],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.config', ['The config field must not contain the key "max_tokens" at any nesting depth.']);
    });

    it('rejects project_id, created_by_user_id and user_id in the payload', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", [
            'name' => 'New name',
            'project_id' => $otherProject->getKey(),
            'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.project_id', ['The project id field is prohibited.'])
            ->assertJsonPath('error.details.created_by_user_id', ['The created by user id field is prohibited.'])
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.'])
            ->assertJsonMissingPath('data');
    });

    it('returns 404 for an agent of another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $otherProject->getKey()]);

        $response = $this->withToken($token)->putJson("/api/v1/agents/{$agent->getKey()}", ['name' => 'Hijacked']);

        $response
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertJsonMissingPath('data');
    });

    it('returns 404 for a non-existent agent', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->putJson('/api/v1/agents/agt_doesnotexist', ['name' => 'New name']);

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('rejects an agent route id with a wrong prefix', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->putJson('/api/v1/agents/usr_'.Str::ulid(), ['name' => 'New name']);

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->putJson("/api/v1/agents/{$agent->getKey()}", ['name' => 'New name']);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
