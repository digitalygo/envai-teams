<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\LlmModel;
use App\Models\User;

describe('Store Agent endpoint', function (): void {
    it('creates an agent owned by the authenticated user', function (): void {
        $user = User::factory()->create();
        $payload = [
            'name' => 'Support agent',
            'description' => 'Handles support tickets',
            'system_prompt' => 'You are a support agent.',
            'model' => null,
            'mode' => 'subagent',
            'tools_enabled' => [['name' => 'web_search']],
            'external_tools_enabled' => [['name' => 'crm']],
            'permissions' => ['chat:read', 'memory:write'],
            'can_write_knowledge' => true,
            'can_write_skills' => false,
            'config' => ['temperature' => 0.2],
        ];

        $response = $this->actingAs($user)->postJson('/api/v1/agents', $payload);

        $response
            ->assertCreated()
            ->assertJsonPath('data.user_id', $user->getKey())
            ->assertJsonPath('data.name', 'Support agent')
            ->assertJsonPath('data.description', 'Handles support tickets')
            ->assertJsonPath('data.system_prompt', 'You are a support agent.')
            ->assertJsonPath('data.model', null)
            ->assertJsonPath('data.mode', 'subagent')
            ->assertJsonPath('data.tools_enabled', [['name' => 'web_search']])
            ->assertJsonPath('data.external_tools_enabled', [['name' => 'crm']])
            ->assertJsonPath('data.permissions', ['chat:read', 'memory:write'])
            ->assertJsonPath('data.can_write_knowledge', true)
            ->assertJsonPath('data.can_write_skills', false)
            ->assertJsonPath('data.config', ['temperature' => 0.2])
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'user_id',
                    'name',
                    'description',
                    'system_prompt',
                    'model',
                    'mode',
                    'tools_enabled',
                    'external_tools_enabled',
                    'permissions',
                    'can_write_knowledge',
                    'can_write_skills',
                    'config',
                    'created_at',
                    'updated_at',
                ],
            ]);

        expect($response->json('data.id'))->toStartWith('agt_');
        expect(AgentDefinition::query()->where('user_id', $user->getKey())->count())->toBe(1);
    });

    it('applies default false for write booleans when absent', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Default agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'primary',
            'tools_enabled' => [['name' => 'web_search']],
            'external_tools_enabled' => [['name' => 'crm']],
            'permissions' => ['chat:read'],
            'config' => ['temperature' => 0.2],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.can_write_knowledge', false)
            ->assertJsonPath('data.can_write_skills', false)
            ->assertJsonPath('data.mode', 'primary');
    });

    it('creates an agent with only the required fields and applies database defaults', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Minimal agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'primary',
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'Minimal agent')
            ->assertJsonPath('data.description', null)
            ->assertJsonPath('data.model', null)
            ->assertJsonPath('data.tools_enabled', [])
            ->assertJsonPath('data.external_tools_enabled', [])
            ->assertJsonPath('data.permissions', [])
            ->assertJsonPath('data.config', [])
            ->assertJsonPath('data.can_write_knowledge', false)
            ->assertJsonPath('data.can_write_skills', false);

        $fresh = AgentDefinition::query()->where('user_id', $user->getKey())->firstOrFail();
        expect($fresh->tools_enabled)->toBe([])
            ->and($fresh->external_tools_enabled)->toBe([])
            ->and($fresh->permissions)->toBe([])
            ->and($fresh->config)->toBe([]);
    });

    it('creates an agent with explicit empty arrays for jsonb fields', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Empty arrays agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.tools_enabled', [])
            ->assertJsonPath('data.external_tools_enabled', [])
            ->assertJsonPath('data.permissions', [])
            ->assertJsonPath('data.config', []);

        $fresh = AgentDefinition::query()->where('user_id', $user->getKey())->firstOrFail();
        expect($fresh->tools_enabled)->toBe([])
            ->and($fresh->external_tools_enabled)->toBe([])
            ->and($fresh->permissions)->toBe([])
            ->and($fresh->config)->toBe([]);
    });

    it('accepts a deprecated but still available catalog model', function (): void {
        $user = User::factory()->create();
        $model = LlmModel::factory()->deprecated()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Deprecated model agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'model' => $model->getKey(),
            'tools_enabled' => [['name' => 'web_search']],
            'external_tools_enabled' => [['name' => 'crm']],
            'permissions' => ['chat:read'],
            'config' => ['temperature' => 0.2],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.model', $model->getKey());
    });

    it('rejects explicit null for each jsonb field', function (string $field): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Null jsonb agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            $field => null,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors($field, 'error.details')
            ->assertJsonMissingPath('data');
    })->with([
        'tools_enabled' => ['tools_enabled'],
        'external_tools_enabled' => ['external_tools_enabled'],
        'permissions' => ['permissions'],
        'config' => ['config'],
    ]);

    it('accepts explicit null for description and model', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Nullable agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'description' => null,
            'model' => null,
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.description', null)
            ->assertJsonPath('data.model', null);
    });

    it('rejects missing required fields', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field is required.'])
            ->assertJsonPath('error.details.system_prompt', ['The system prompt field is required.'])
            ->assertJsonPath('error.details.mode', ['The mode field is required.'])
            ->assertJsonMissingPath('error.details.tools_enabled')
            ->assertJsonMissingPath('error.details.external_tools_enabled')
            ->assertJsonMissingPath('error.details.permissions')
            ->assertJsonMissingPath('error.details.config')
            ->assertJsonMissingPath('data');
    });

    it('rejects a name longer than 255 characters', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => str_repeat('a', 256),
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name field must not be greater than 255 characters.']);
    });

    it('rejects a duplicate name for the same owner', function (): void {
        $user = User::factory()->create();
        AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'Support agent',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Support agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.name', ['The name has already been taken.']);
    });

    it('allows a name already used by another owner', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();
        AgentDefinition::factory()->create([
            'user_id' => $other->getKey(),
            'name' => 'Support agent',
        ]);

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Support agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => [['name' => 'web_search']],
            'external_tools_enabled' => [['name' => 'crm']],
            'permissions' => ['chat:read'],
            'config' => ['temperature' => 0.2],
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.name', 'Support agent');
    });

    it('rejects an invalid mode', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Invalid mode agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'orchestrator',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.mode', ['The selected mode is invalid.']);
    });

    it('rejects a model that is not in the catalog', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Unknown model agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'model' => 'anthropic/claude-nonexistent',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model', ['The selected model is not available in the catalog.']);
    });

    it('rejects a model past its sunset date', function (): void {
        $user = User::factory()->create();
        $model = LlmModel::factory()->removed()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Removed model agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'model' => $model->getKey(),
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model', ['The selected model is not available in the catalog.']);
    });

    it('rejects a model that is unavailable upstream', function (): void {
        $user = User::factory()->create();
        $model = LlmModel::factory()->create(['upstream_available' => false]);

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Upstream gone model agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'model' => $model->getKey(),
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.model', ['The selected model is not available in the catalog.']);
    });

    it('rejects tools_enabled that is not an array', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Bad tools agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => 'web_search',
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.tools_enabled', ['The tools enabled field must be an array.']);
    });

    it('rejects a tool entry without a name', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Nameless tool agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => [['args' => ['query' => 'x']]],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('tools_enabled.0.name', 'error.details');

        expect($response->json('error.details')['tools_enabled.0.name'])
            ->toBe(['The tools_enabled.0.name field is required.']);
    });

    it('rejects a non-array tool entry', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'String tool agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => ['web_search'],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('tools_enabled.0', 'error.details');

        expect($response->json('error.details')['tools_enabled.0'])
            ->toBe(['The tools_enabled.0 field must be an array.']);
    });

    it('rejects config containing max_tokens at the top level', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Max tokens agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => ['max_tokens' => 4096],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.config', ['The config field must not contain the key "max_tokens" at any nesting depth.']);
    });

    it('rejects config containing max_tokens nested two levels deep', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Nested max tokens agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => ['sampling' => ['limits' => ['max_tokens' => 1024]]],
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.config', ['The config field must not contain the key "max_tokens" at any nesting depth.']);
    });

    it('rejects user_id in the payload', function (): void {
        $user = User::factory()->create();
        $other = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/agents', [
            'name' => 'Ownership agent',
            'system_prompt' => 'You are an agent.',
            'mode' => 'subagent',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'config' => [],
            'user_id' => $other->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.'])
            ->assertJsonMissingPath('data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $response = $this->postJson('/api/v1/agents', [
            'name' => 'Anon agent',
        ]);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
